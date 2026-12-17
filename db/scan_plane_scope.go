package db

import (
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/scan"
)

func ensureScanOwnerScopeTx(tx *sql.Tx, companyID int64) (int64, error) {
	if companyID <= 0 {
		return 0, ErrIntranetCompanyRequired
	}
	if _, err := tx.Exec(`
INSERT INTO asset_owner_scopes(kind, company_id)
VALUES ('company', $1)
ON CONFLICT DO NOTHING`, companyID); err != nil {
		return 0, err
	}
	var id int64
	err := tx.QueryRow(`
SELECT id FROM asset_owner_scopes WHERE kind='company' AND company_id=$1`, companyID).Scan(&id)
	return id, err
}

func validateScanNetworkScopeTx(tx *sql.Tx, ownerScopeID, scopeID int64) error {
	var exists bool
	if err := tx.QueryRow(`
SELECT EXISTS(
    SELECT 1 FROM network_scopes
    WHERE id=$1 AND owner_scope_id=$2 AND status <> 'archived'
)`, scopeID, ownerScopeID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("network_scope_id does not belong to this company or is archived")
	}
	return nil
}

func provisionalCIDRsForScanScope(scope scan.Scope) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(scope.CIDRs)+len(scope.IPs)+len(scope.URLs))
	add := func(raw string) {
		_, network, err := net.ParseCIDR(strings.TrimSpace(raw))
		if err != nil {
			return
		}
		value := network.String()
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	for _, cidr := range scope.CIDRs {
		add(cidr)
	}
	addHost := func(raw string) {
		ip := net.ParseIP(strings.Trim(strings.TrimSpace(raw), "[]"))
		if ip == nil {
			return
		}
		if v4 := ip.To4(); v4 != nil {
			add(v4.Mask(net.CIDRMask(24, 32)).String() + "/24")
			return
		}
		add(ip.Mask(net.CIDRMask(64, 128)).String() + "/64")
	}
	for _, ip := range scope.IPs {
		addHost(ip)
	}
	for _, rawURL := range scope.URLs {
		if parsed, err := url.Parse(strings.TrimSpace(rawURL)); err == nil {
			addHost(parsed.Hostname())
		}
	}
	sort.Strings(out)
	return out
}

func findContainingNetworkScopeTx(tx *sql.Tx, ownerScopeID int64, cidrs []string) (int64, bool, error) {
	if len(cidrs) == 0 {
		return 0, false, nil
	}
	var id int64
	err := tx.QueryRow(`
SELECT ns.id
FROM network_scopes ns
WHERE ns.owner_scope_id=$1
  AND ns.status <> 'archived'
  AND cardinality(ns.cidrs) > 0
  AND NOT EXISTS (
      SELECT 1
      FROM unnest($2::text[]) AS req(c)
      WHERE NOT EXISTS (
          SELECT 1
          FROM unnest(ns.cidrs) AS sc(b)
          WHERE req.c::cidr <<= sc.b::cidr
      )
  )
ORDER BY (
    SELECT COALESCE(max(masklen(sc.b::cidr)), 0)
    FROM unnest(ns.cidrs) AS sc(b)
) DESC, ns.id
LIMIT 1`, ownerScopeID, marshalStringArray(cidrs)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

func upsertProvisionalNetworkScopeTx(
	tx *sql.Tx,
	ownerScopeID int64,
	key, name string,
	cidrs []string,
	sourceKind, sourceRef string,
	seenAt time.Time,
) (int64, error) {
	if strings.TrimSpace(sourceKind) == "" {
		sourceKind = "internal_scan"
	}
	var id int64
	err := tx.QueryRow(`
INSERT INTO network_scopes(owner_scope_id, scope_key, name, scope_kind, cidrs, provisional, status,
                           source_kind, source_ref, first_seen, last_seen)
VALUES ($1,$2,$3,'scan_source',$4::text[],true,'needs_confirmation',$5,$6,$7,$7)
ON CONFLICT (owner_scope_id, scope_key) DO UPDATE SET
    name=CASE WHEN network_scopes.status='archived' THEN EXCLUDED.name ELSE network_scopes.name END,
    scope_kind=CASE WHEN network_scopes.status='archived' THEN 'scan_source' ELSE network_scopes.scope_kind END,
    cidrs=CASE WHEN network_scopes.status='archived' THEN EXCLUDED.cidrs ELSE network_scopes.cidrs END,
    provisional=CASE WHEN network_scopes.status='archived' THEN true ELSE network_scopes.provisional END,
    status=CASE WHEN network_scopes.status='archived' THEN 'needs_confirmation' ELSE network_scopes.status END,
    source_kind=CASE WHEN network_scopes.status='archived' THEN EXCLUDED.source_kind ELSE network_scopes.source_kind END,
    source_ref=CASE
        WHEN network_scopes.status='archived' THEN EXCLUDED.source_ref
        WHEN network_scopes.source_ref='' THEN EXCLUDED.source_ref
        ELSE network_scopes.source_ref
    END,
    last_seen=GREATEST(network_scopes.last_seen, EXCLUDED.last_seen),
    updated_at=now()
RETURNING id`,
		ownerScopeID, key, name, marshalStringArray(cidrs), sourceKind, sourceRef, seenAt).Scan(&id)
	return id, err
}

// ensureScanNetworkScopeTx binds a provisional network scope to an intranet
// scan job when the operator did not choose one. The scope stays marked
// needs_confirmation until an operator confirms or edits it.
func ensureScanNetworkScopeTx(tx *sql.Tx, ownerScopeID, jobID int64, jobName string, scope scan.Scope) (int64, error) {
	cidrs := canonicalNetworkCIDRs(provisionalCIDRsForScanScope(scope))
	sourceRef := fmt.Sprintf("scan_job:%d", jobID)
	now := time.Now().UTC()
	if len(cidrs) > 0 {
		if id, found, err := findContainingNetworkScopeTx(tx, ownerScopeID, cidrs); err != nil {
			return 0, err
		} else if found {
			if _, err := tx.Exec(`
UPDATE network_scopes
SET last_seen=GREATEST(last_seen,$2), updated_at=now()
WHERE id=$1`, id, now); err != nil {
				return 0, err
			}
			return id, nil
		}
	}
	name := strings.TrimSpace(jobName)
	if len(name) > 120 {
		name = name[:120]
	}
	var key, displayName string
	switch len(cidrs) {
	case 0:
		key = fmt.Sprintf("provisional:scan_job:%d", jobID)
		if name == "" {
			displayName = fmt.Sprintf("待确认内网范围 #%d", jobID)
		} else {
			displayName = "待确认内网范围 · " + name
		}
	case 1:
		key = "provisional:" + cidrs[0]
		displayName = "待确认网段 " + cidrs[0]
	default:
		key = networkScopeKey("待确认内网范围", cidrs)
		displayName = "待确认内网范围 · " + strings.Join(cidrs, ", ")
	}
	if len(displayName) > 200 {
		displayName = displayName[:200]
	}
	return upsertProvisionalNetworkScopeTx(
		tx, ownerScopeID, key, displayName, cidrs, "internal_scan", sourceRef, now,
	)
}
