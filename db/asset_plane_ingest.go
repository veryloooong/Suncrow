package db

import (
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/assetplane"
)

type AssetPlaneApplyResult struct {
	Created      int            `json:"created"`
	Updated      int            `json:"updated"`
	Stale        int            `json:"stale"`
	Deleted      int            `json:"deleted"`
	Observations int            `json:"observations"`
	Relations    int            `json:"relations"`
	Counts       map[string]int `json:"counts"`
}

func newEmptyApplyResult() *AssetPlaneApplyResult {
	return &AssetPlaneApplyResult{Counts: map[string]int{}}
}

type planeIngestTx struct {
	tx          *sql.Tx
	scopeID     int64
	plane       string
	sourceKind  string
	sourceID    string
	seenAt      time.Time
	result      *AssetPlaneApplyResult
	evidenceSet map[int64]bool
}

func newPlaneIngestTx(d *DB, scopeID int64, plane, sourceKind string, sourceID int64, seenAt time.Time) (*planeIngestTx, error) {
	if plane == AssetPlaneIntranet {
		if err := requireIntranetCompanyScope(d, scopeID); err != nil {
			return nil, err
		}
	}
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	if seenAt.IsZero() {
		seenAt = time.Now().UTC()
	}
	return &planeIngestTx{
		tx:          tx,
		scopeID:     scopeID,
		plane:       plane,
		sourceKind:  sourceKind,
		sourceID:    "source:" + strconv.FormatInt(sourceID, 10),
		seenAt:      seenAt.UTC(),
		result:      newEmptyApplyResult(),
		evidenceSet: map[int64]bool{},
	}, nil
}

func (p *planeIngestTx) upsertRef(kind, refKey, displayName string, firstSeen time.Time) (int64, error) {
	if firstSeen.IsZero() || firstSeen.After(p.seenAt) {
		firstSeen = p.seenAt
	}
	var id int64
	err := p.tx.QueryRow(`
INSERT INTO asset_refs(owner_scope_id, plane, kind, ref_key, local_id, display_name, first_seen, last_seen)
VALUES ($1,$2,$3,$4,NULL,$5,$6,$7)
ON CONFLICT (owner_scope_id, plane, kind, ref_key) DO UPDATE SET
    display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE asset_refs.display_name END,
    first_seen = LEAST(asset_refs.first_seen, EXCLUDED.first_seen),
    last_seen = GREATEST(asset_refs.last_seen, EXCLUDED.last_seen),
    updated_at = now()
RETURNING id`, p.scopeID, p.plane, kind, refKey, displayName, firstSeen, p.seenAt).Scan(&id)
	if err != nil {
		return 0, err
	}
	if _, err := p.tx.Exec(`UPDATE asset_refs SET local_id = COALESCE(local_id, id), updated_at = now() WHERE id = $1`, id); err != nil {
		return 0, err
	}
	p.bumpRefCount(id)
	return id, nil
}

func (p *planeIngestTx) bumpRefCount(id int64) {
	if !p.evidenceSet[id] {
		p.evidenceSet[id] = true
		p.result.Created++
	} else {
		p.result.Updated++
	}
}

func (p *planeIngestTx) touchRef(refID int64, displayName string, seenAt time.Time) error {
	if refID <= 0 {
		return nil
	}
	if seenAt.IsZero() || seenAt.After(p.seenAt) {
		seenAt = p.seenAt
	}
	if _, err := p.tx.Exec(`
UPDATE asset_refs
SET display_name = CASE WHEN $2 <> '' THEN $2 ELSE display_name END,
    last_seen = GREATEST(last_seen, $3),
    updated_at = now()
WHERE id = $1`, refID, strings.TrimSpace(displayName), seenAt); err != nil {
		return err
	}
	p.bumpRefCount(refID)
	return nil
}

func (p *planeIngestTx) observe(refID int64, method string, confidence float64, evidence map[string]any) error {
	if confidence <= 0 || confidence > 1 {
		confidence = 1
	}
	if evidence == nil {
		evidence = map[string]any{}
	}
	raw, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	_, err = p.tx.Exec(`
INSERT INTO asset_observations(owner_scope_id, asset_ref_id, source_kind, source_id, method,
                               confidence, first_seen, last_seen, evidence)
VALUES ($1,$2,$3,$4,$5,$6,$7,$7,$8::jsonb)
ON CONFLICT (asset_ref_id, source_kind, source_id, method) DO UPDATE SET
    confidence = EXCLUDED.confidence,
    last_seen = GREATEST(asset_observations.last_seen, EXCLUDED.last_seen),
    evidence = asset_observations.evidence || EXCLUDED.evidence`,
		p.scopeID, refID, p.sourceKind, p.sourceID, method, confidence, p.seenAt, string(raw))
	if err == nil {
		p.result.Observations++
	}
	return err
}

func (p *planeIngestTx) relate(fromRef, toRef int64, kind, direction string, confidence float64, state string, evidence map[string]any) error {
	return p.relateAs(fromRef, toRef, kind, direction, confidence, state, evidence, p.sourceKind, p.sourceID)
}

func (p *planeIngestTx) relateAs(
	fromRef, toRef int64,
	kind, direction string,
	confidence float64,
	state string,
	evidence map[string]any,
	sourceKind, sourceID string,
) error {
	if fromRef <= 0 || toRef <= 0 || fromRef == toRef {
		return nil
	}
	if direction != "undirected" {
		direction = "directed"
	} else if fromRef > toRef {
		fromRef, toRef = toRef, fromRef
	}
	if state != "inferred" && state != "candidate" {
		state = "observed"
	}
	if confidence <= 0 || confidence > 1 {
		confidence = 1
	}
	if evidence == nil {
		evidence = map[string]any{}
	}
	if sourceKind == "" {
		sourceKind = p.sourceKind
	}
	if sourceID == "" {
		sourceID = p.sourceID
	}
	raw, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	_, err = p.tx.Exec(`
INSERT INTO asset_relations(owner_scope_id, from_ref_id, to_ref_id, relation_kind, direction,
                            confidence, state, source_kind, source_id, evidence, first_seen, last_seen, confirmed_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11::timestamptz,$11::timestamptz,
        CASE WHEN $7 = 'observed' THEN $11::timestamptz ELSE NULL::timestamptz END)
ON CONFLICT (from_ref_id, to_ref_id, relation_kind, source_kind, source_id) DO UPDATE SET
    direction = EXCLUDED.direction,
    confidence = EXCLUDED.confidence,
    state = EXCLUDED.state,
    evidence = asset_relations.evidence || EXCLUDED.evidence,
    last_seen = GREATEST(asset_relations.last_seen, EXCLUDED.last_seen),
    confirmed_at = CASE WHEN EXCLUDED.state = 'observed' THEN EXCLUDED.last_seen ELSE asset_relations.confirmed_at END,
    updated_at = now()`,
		p.scopeID, fromRef, toRef, kind, direction, confidence, state, sourceKind, sourceID, string(raw), p.seenAt)
	if err == nil {
		p.result.Relations++
	}
	return err
}

const federationRelationSourceKind = "entra_federation"

func truthyValue(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		text := strings.TrimSpace(v)
		return strings.EqualFold(text, "true") || text == "1"
	case float64:
		return v != 0
	case json.Number:
		number, err := v.Float64()
		return err == nil && number != 0
	case int:
		return v != 0
	case int64:
		return v != 0
	default:
		return false
	}
}

// syncEntraFederationRelations reconciles explicit domain_auth configuration
// with on-prem AD domains in the same owner scope. A shared domain name alone
// never creates an edge; only a recorded domain_auth config can do that.
func (p *planeIngestTx) syncEntraFederationRelations() error {
	domainRows, err := p.tx.Query(`
SELECT ref_id, lower(rtrim(fqdn, '.'))
FROM ad_domains
WHERE owner_scope_id=$1
  AND status <> 'deleted'
  AND COALESCE(extra->>'is_trust','false') <> 'true'
  AND fqdn <> ''`, p.scopeID)
	if err != nil {
		return err
	}
	adDomains := map[string]int64{}
	for domainRows.Next() {
		var refID int64
		var fqdn string
		if err := domainRows.Scan(&refID, &fqdn); err != nil {
			domainRows.Close()
			return err
		}
		adDomains[normalizeADDomainFQDN(fqdn)] = refID
	}
	if err := domainRows.Err(); err != nil {
		domainRows.Close()
		return err
	}
	domainRows.Close()

	type federationConfigRow struct {
		tenantRef   int64
		tenantID    string
		identifier  string
		displayName string
		enabled     bool
		details     []byte
	}
	configRows, err := p.tx.Query(`
SELECT t.ref_id, t.tenant_id, c.identifier, c.display_name, c.enabled, c.details
FROM cloud_federation_configs c
JOIN cloud_tenants t
  ON t.ref_id = c.cloud_tenant_ref_id
 AND t.owner_scope_id = c.owner_scope_id
WHERE c.owner_scope_id=$1
  AND c.status='active'
  AND c.config_kind='domain_auth'
ORDER BY c.id`, p.scopeID)
	if err != nil {
		return err
	}
	configs := make([]federationConfigRow, 0)
	for configRows.Next() {
		var row federationConfigRow
		if err := configRows.Scan(&row.tenantRef, &row.tenantID, &row.identifier, &row.displayName, &row.enabled, &row.details); err != nil {
			configRows.Close()
			return err
		}
		configs = append(configs, row)
	}
	if err := configRows.Err(); err != nil {
		configRows.Close()
		return err
	}
	configRows.Close()

	seen := map[string]bool{}
	for _, config := range configs {
		fqdn := normalizeADDomainFQDN(config.identifier)
		domainRef := adDomains[fqdn]
		if domainRef <= 0 || config.tenantRef <= 0 || config.tenantID == "" {
			continue
		}
		details := map[string]any{}
		if len(config.details) > 0 {
			_ = json.Unmarshal(config.details, &details)
		}
		authType := firstText(
			stringValuePtr(details["authentication_type"]),
			stringValuePtr(details["authenticationType"]),
		)
		federated := strings.EqualFold(strings.TrimSpace(authType), "Federated") || truthyValue(details["federated"])
		kind, confidence, state := "domain_config", 0.5, "candidate"
		if federated {
			kind, confidence, state = "federates_with", 0.98, "observed"
		}
		evidence := map[string]any{
			"config_kind":         "domain_auth",
			"identifier":          fqdn,
			"authentication_type": authType,
			"federated":           federated,
			"enabled":             config.enabled,
			"display_name":        config.displayName,
			"tenant_id":           config.tenantID,
			"domain_fqdn":         fqdn,
		}
		if _, err := p.tx.Exec(`
DELETE FROM asset_relations
WHERE owner_scope_id=$1
  AND from_ref_id=$2
  AND to_ref_id=$3
  AND source_kind=$4
  AND source_id=$5
  AND relation_kind IN ('federates_with', 'domain_config')
  AND relation_kind <> $6`,
			p.scopeID, config.tenantRef, domainRef, federationRelationSourceKind, config.tenantID, kind); err != nil {
			return err
		}
		if err := p.relateAs(config.tenantRef, domainRef, kind, "directed", confidence, state, evidence,
			federationRelationSourceKind, config.tenantID); err != nil {
			return err
		}
		seen[fmt.Sprintf("%d:%d", config.tenantRef, domainRef)] = true
	}

	existingRows, err := p.tx.Query(`
SELECT id, from_ref_id, to_ref_id
FROM asset_relations
WHERE owner_scope_id=$1
  AND source_kind=$2
  AND relation_kind IN ('federates_with', 'domain_config')`,
		p.scopeID, federationRelationSourceKind)
	if err != nil {
		return err
	}
	staleIDs := make([]int64, 0)
	for existingRows.Next() {
		var id, fromRef, toRef int64
		if err := existingRows.Scan(&id, &fromRef, &toRef); err != nil {
			existingRows.Close()
			return err
		}
		if !seen[fmt.Sprintf("%d:%d", fromRef, toRef)] {
			staleIDs = append(staleIDs, id)
		}
	}
	if err := existingRows.Err(); err != nil {
		existingRows.Close()
		return err
	}
	existingRows.Close()
	for _, id := range staleIDs {
		if _, err := p.tx.Exec(`DELETE FROM asset_relations WHERE id=$1 AND owner_scope_id=$2`, id, p.scopeID); err != nil {
			return err
		}
	}
	return nil
}

func (p *planeIngestTx) markUnseenStale(plane string, startedAt time.Time) (int, error) {
	if plane == AssetPlaneCloud {
		return p.markUnseenStaleKinds(plane, []string{"aad_tenant", "identity_principal", "app_sp", "device"}, startedAt)
	}
	return p.markUnseenStaleKinds(plane, []string{"host", "ad_domain", "ad_forest", "identity", "service", "app", "endpoint"}, startedAt)
}

func (p *planeIngestTx) markUnseenStaleKinds(plane string, kinds []string, startedAt time.Time) (int, error) {
	if startedAt.IsZero() {
		return 0, nil
	}
	wanted := map[string]bool{}
	for _, kind := range kinds {
		wanted[kind] = true
	}
	tables := []struct {
		kind  string
		table string
	}{
		{"host", "intranet_hosts"},
		{"ad_domain", "ad_domains"},
		{"ad_forest", "ad_forests"},
		{"identity", "intranet_identities"},
		{"service", "intranet_services"},
		{"app", "intranet_apps"},
		{"endpoint", "intranet_endpoints"},
		{"aad_tenant", "cloud_tenants"},
		{"identity_principal", "cloud_identities"},
		{"app_sp", "cloud_applications"},
		{"device", "cloud_devices"},
	}
	intranetKinds := map[string]bool{
		"host": true, "ad_domain": true, "ad_forest": true, "identity": true,
		"service": true, "app": true, "endpoint": true,
	}
	cloudKinds := map[string]bool{
		"aad_tenant": true, "identity_principal": true, "app_sp": true, "device": true,
	}
	total := 0
	for _, entry := range tables {
		if !wanted[entry.kind] {
			continue
		}
		if plane == AssetPlaneIntranet && !intranetKinds[entry.kind] {
			continue
		}
		if plane == AssetPlaneCloud && !cloudKinds[entry.kind] {
			continue
		}
		var res sql.Result
		var err error
		if entry.table == "cloud_tenants" {
			res, err = p.tx.Exec(`
UPDATE cloud_tenants c
SET sync_status = 'stale', updated_at = now()
WHERE c.owner_scope_id = $1
  AND c.ref_id IN (
      SELECT r.id FROM asset_refs r
      WHERE r.owner_scope_id = $1 AND r.plane = $2 AND r.kind = $3
        AND EXISTS (
            SELECT 1 FROM asset_observations o
            WHERE o.asset_ref_id = r.id AND o.source_kind = $4 AND o.source_id = $5
              AND o.last_seen < $6
        )
        AND NOT EXISTS (
            SELECT 1 FROM asset_observations recent
            WHERE recent.asset_ref_id = r.id AND recent.last_seen >= $6
        )
  )
  AND c.sync_status <> 'stale'`, p.scopeID, plane, entry.kind, p.sourceKind, p.sourceID, startedAt)
		} else {
			res, err = p.tx.Exec(`
UPDATE `+entry.table+` t
SET status = 'stale', updated_at = now()
WHERE t.owner_scope_id = $1 AND t.status = 'active'
  AND t.ref_id IN (
      SELECT r.id FROM asset_refs r
      WHERE r.owner_scope_id = $1 AND r.plane = $2 AND r.kind = $3
        AND EXISTS (
            SELECT 1 FROM asset_observations o
            WHERE o.asset_ref_id = r.id AND o.source_kind = $4 AND o.source_id = $5
              AND o.last_seen < $6
        )
        AND NOT EXISTS (
            SELECT 1 FROM asset_observations recent
            WHERE recent.asset_ref_id = r.id AND recent.last_seen >= $6
        )
  )`, p.scopeID, plane, entry.kind, p.sourceKind, p.sourceID, startedAt)
		}
		if err != nil {
			return total, err
		}
		affected, _ := res.RowsAffected()
		total += int(affected)
	}
	return total, nil
}

func mergeEvidenceJSON(existing any, extra map[string]any) string {
	merged := map[string]any{}
	if base, ok := existing.(map[string]any); ok {
		for key, value := range base {
			merged[key] = value
		}
	}
	for key, value := range extra {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		merged[key] = value
	}
	raw, _ := json.Marshal(merged)
	return string(raw)
}

func cleanStrings(values []string, maxItems int, maxLen int) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if maxLen > 0 && len(value) > maxLen {
			value = value[:maxLen]
		}
		key := strings.ToLower(value)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
		if maxItems > 0 && len(out) >= maxItems {
			break
		}
	}
	return out
}

func hostMissingFields(hostname, fqdn, osName string, ips, macs []string) []string {
	missing := make([]string, 0, 5)
	if len(ips) == 0 {
		missing = append(missing, "ip_addresses")
	}
	if len(macs) == 0 {
		missing = append(missing, "mac_addresses")
	}
	if strings.TrimSpace(fqdn) == "" && strings.TrimSpace(hostname) == "" {
		missing = append(missing, "fqdn")
	}
	if strings.TrimSpace(osName) == "" {
		missing = append(missing, "operating_system")
	}
	return missing
}

func (p *planeIngestTx) findExistingHostRef(hostKey, fqdn, objectGUID, objectSID string) (int64, string, string, error) {
	hostKey = strings.TrimSpace(hostKey)
	fqdn = strings.ToLower(strings.TrimSpace(fqdn))
	objectGUID = strings.TrimSpace(objectGUID)
	objectSID = normalizeADSID(objectSID)
	var refID int64
	var refKey string
	var existingKey string
	find := func(query string, args ...any) (bool, error) {
		err := p.tx.QueryRow(query, args...).Scan(&refID, &refKey, &existingKey)
		if err == nil {
			return true, nil
		}
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if objectGUID != "" {
		found, err := find(`
SELECT r.id, r.ref_key, h.host_key
FROM intranet_hosts h JOIN asset_refs r ON r.id = h.ref_id
WHERE h.owner_scope_id = $1 AND h.status <> 'deleted'
  AND lower(COALESCE(h.extra->'ad'->>'object_guid','')) = lower($2)
ORDER BY CASE WHEN h.status = 'active' THEN 0 ELSE 1 END, h.last_seen DESC, h.ref_id
LIMIT 1`, p.scopeID, objectGUID)
		if err != nil {
			return 0, "", "", err
		}
		if found {
			return refID, refKey, existingKey, nil
		}
	}
	if objectSID != "" {
		found, err := find(`
SELECT r.id, r.ref_key, h.host_key
FROM intranet_hosts h JOIN asset_refs r ON r.id = h.ref_id
WHERE h.owner_scope_id = $1 AND h.status <> 'deleted'
  AND upper(COALESCE(h.extra->'ad'->>'object_sid','')) = $2
ORDER BY CASE WHEN h.status = 'active' THEN 0 ELSE 1 END, h.last_seen DESC, h.ref_id
LIMIT 1`, p.scopeID, objectSID)
		if err != nil {
			return 0, "", "", err
		}
		if found {
			return refID, refKey, existingKey, nil
		}
	}
	if hostKey != "" {
		found, err := find(`
SELECT r.id, r.ref_key, h.host_key
FROM intranet_hosts h JOIN asset_refs r ON r.id = h.ref_id
WHERE h.owner_scope_id = $1 AND h.host_key = $2 AND h.status <> 'deleted'`, p.scopeID, hostKey)
		if err != nil {
			return 0, "", "", err
		}
		if found {
			return refID, refKey, existingKey, nil
		}
	}
	if fqdn != "" {
		found, err := find(`
SELECT r.id, r.ref_key, h.host_key
FROM intranet_hosts h JOIN asset_refs r ON r.id = h.ref_id
WHERE h.owner_scope_id = $1 AND lower(h.fqdn) = $2 AND h.status <> 'deleted'
ORDER BY CASE WHEN h.status = 'active' THEN 0 ELSE 1 END, h.last_seen DESC
LIMIT 1`, p.scopeID, fqdn)
		if err != nil {
			return 0, "", "", err
		}
		if found {
			return refID, refKey, existingKey, nil
		}
	}
	return 0, "", "", nil
}

func (p *planeIngestTx) recomputeHostMissing(refID int64) error {
	var hostname, fqdn, osName string
	var ips, macs string
	err := p.tx.QueryRow(`
SELECT COALESCE(hostname,''), COALESCE(fqdn,''), COALESCE(operating_system,''),
       array_to_json(COALESCE(ip_addresses,'{}'))::text,
       array_to_json(COALESCE(mac_addresses,'{}'))::text
FROM intranet_hosts WHERE ref_id = $1`, refID).Scan(&hostname, &fqdn, &osName, &ips, &macs)
	if err != nil {
		return err
	}
	missing := hostMissingFields(hostname, fqdn, osName, decodeJSONStringArray(ips), decodeJSONStringArray(macs))
	_, err = p.tx.Exec(`UPDATE intranet_hosts SET missing_fields = $2::text[], updated_at = now() WHERE ref_id = $1`,
		refID, marshalStringArray(missing))
	return err
}

func (p *planeIngestTx) upsertHostAddress(refID int64, networkScopeID *int64, ip, mac, sourceRef string) error {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return nil
	}
	var id int64
	err := p.tx.QueryRow(`
SELECT id FROM intranet_host_addresses
WHERE owner_scope_id = $1 AND host_ref_id = $2 AND ip_address = $3::inet AND valid_to IS NULL
ORDER BY id DESC LIMIT 1`, p.scopeID, refID, ip).Scan(&id)
	if err == nil {
		_, err = p.tx.Exec(`
UPDATE intranet_host_addresses
SET mac_address = CASE WHEN $2 <> '' THEN $2 ELSE mac_address END,
    network_scope_id = COALESCE(network_scope_id, $3),
    last_seen = GREATEST(last_seen, $4), updated_at = now()
WHERE id = $1`, id, strings.TrimSpace(mac), networkScopeID, p.seenAt)
		return err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = p.tx.Exec(`
INSERT INTO intranet_host_addresses(owner_scope_id, host_ref_id, network_scope_id, ip_address, mac_address,
                                    valid_from, source_kind, source_ref, first_seen, last_seen)
VALUES ($1,$2,$3,$4::inet,$5,$6,$7,$8,$6,$6)`,
		p.scopeID, refID, networkScopeID, ip, strings.TrimSpace(mac), p.seenAt, p.sourceKind, sourceRef)
	return err
}

func normalizeADKeyPart(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	replacer := strings.NewReplacer("\\", "-", "/", "-", ":", "-", " ", "-", "@", "-", ".", "-")
	return replacer.Replace(value)
}

func normalizeADDomainFQDN(value string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(value), "."))
}

func normalizeADSID(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}

func adDomainStableKey(sid, fqdn string) string {
	if sid = normalizeADSID(sid); sid != "" {
		return "sid:" + sid
	}
	if fqdn = normalizeADDomainFQDN(fqdn); fqdn != "" {
		return "fqdn:" + fqdn
	}
	return ""
}

func adForestStableKey(sid, rootDomain string) string {
	if sid = normalizeADSID(sid); sid != "" {
		return "sid:" + sid
	}
	if rootDomain = normalizeADDomainFQDN(rootDomain); rootDomain != "" {
		return "fqdn:" + rootDomain
	}
	return ""
}

type adDomainRefMatch struct {
	RefID     int64
	RefKey    string
	DomainKey string
	FQDN      string
	SID       string
	TrustSID  string
}

func (p *planeIngestTx) findADDomainRef(sid, fqdn string) (adDomainRefMatch, bool, error) {
	var match adDomainRefMatch
	sid = normalizeADSID(sid)
	fqdn = normalizeADDomainFQDN(fqdn)
	if sid != "" {
		err := p.tx.QueryRow(`
SELECT d.ref_id, r.ref_key, d.domain_key, d.fqdn, d.domain_sid, COALESCE(d.extra->>'trust_sid','')
FROM ad_domains d JOIN asset_refs r ON r.id = d.ref_id
WHERE d.owner_scope_id = $1 AND d.status <> 'deleted'
  AND (upper(d.domain_sid) = $2 OR (d.domain_sid = '' AND upper(COALESCE(d.extra->>'trust_sid','')) = $2))
ORDER BY CASE WHEN d.status = 'active' THEN 0 ELSE 1 END, d.last_seen DESC, d.ref_id
LIMIT 1`, p.scopeID, sid).Scan(&match.RefID, &match.RefKey, &match.DomainKey, &match.FQDN, &match.SID, &match.TrustSID)
		if err == nil {
			return match, true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return adDomainRefMatch{}, false, err
		}
	}
	if fqdn == "" {
		return adDomainRefMatch{}, false, nil
	}
	err := p.tx.QueryRow(`
SELECT d.ref_id, r.ref_key, d.domain_key, d.fqdn, d.domain_sid, COALESCE(d.extra->>'trust_sid','')
FROM ad_domains d JOIN asset_refs r ON r.id = d.ref_id
WHERE d.owner_scope_id = $1 AND d.status <> 'deleted' AND lower(d.fqdn) = $2
  AND ($3 = '' OR d.domain_sid = '' OR upper(d.domain_sid) = $3)
ORDER BY CASE WHEN d.status = 'active' THEN 0 ELSE 1 END, d.last_seen DESC, d.ref_id
LIMIT 1`, p.scopeID, fqdn, sid).Scan(&match.RefID, &match.RefKey, &match.DomainKey, &match.FQDN, &match.SID, &match.TrustSID)
	if err == nil {
		return match, true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return adDomainRefMatch{}, false, nil
	}
	return adDomainRefMatch{}, false, err
}

type adForestRefMatch struct {
	RefID      int64
	RefKey     string
	ForestKey  string
	RootSID    string
	RootDomain string
}

func (p *planeIngestTx) findADForestRef(sid, rootDomain string) (adForestRefMatch, bool, error) {
	var match adForestRefMatch
	sid = normalizeADSID(sid)
	rootDomain = normalizeADDomainFQDN(rootDomain)
	if sid != "" {
		err := p.tx.QueryRow(`
SELECT f.ref_id, r.ref_key, f.forest_key, f.forest_root_sid, f.root_domain
FROM ad_forests f JOIN asset_refs r ON r.id = f.ref_id
WHERE f.owner_scope_id = $1 AND f.status <> 'deleted' AND upper(f.forest_root_sid) = $2
ORDER BY CASE WHEN f.status = 'active' THEN 0 ELSE 1 END, f.last_seen DESC, f.ref_id
LIMIT 1`, p.scopeID, sid).Scan(&match.RefID, &match.RefKey, &match.ForestKey, &match.RootSID, &match.RootDomain)
		if err == nil {
			return match, true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return adForestRefMatch{}, false, err
		}
	}
	if rootDomain == "" {
		return adForestRefMatch{}, false, nil
	}
	err := p.tx.QueryRow(`
SELECT f.ref_id, r.ref_key, f.forest_key, f.forest_root_sid, f.root_domain
FROM ad_forests f JOIN asset_refs r ON r.id = f.ref_id
WHERE f.owner_scope_id = $1 AND f.status <> 'deleted' AND lower(f.root_domain) = $2
  AND ($3 = '' OR f.forest_root_sid = '' OR upper(f.forest_root_sid) = $3)
ORDER BY CASE WHEN f.status = 'active' THEN 0 ELSE 1 END, f.last_seen DESC, f.ref_id
LIMIT 1`, p.scopeID, rootDomain, sid).Scan(&match.RefID, &match.RefKey, &match.ForestKey, &match.RootSID, &match.RootDomain)
	if err == nil {
		return match, true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return adForestRefMatch{}, false, nil
	}
	return adForestRefMatch{}, false, err
}

func (p *planeIngestTx) upsertADIdentityRef(domainRef int64, domainKey, subtype, objectGUID, objectSID, username, upn, display string, seenAt time.Time) (int64, string, error) {
	keyPart := firstText(objectGUID, objectSID, upn, username, display)
	if keyPart == "" || domainKey == "" {
		return 0, "", nil
	}
	identityKey := "ad:" + domainKey + ":" + subtype + ":" + normalizeADKeyPart(keyPart)
	guid := strings.TrimSpace(objectGUID)
	sid := normalizeADSID(objectSID)
	findByStable := func(column, value string) (int64, string, error) {
		var refID int64
		var existingKey string
		err := p.tx.QueryRow(`
SELECT ref_id, identity_key
FROM intranet_identities
WHERE owner_scope_id = $1 AND identity_source = 'ad' AND status <> 'deleted'
  AND ad_domain_ref_id = $2 AND lower(`+column+`) = lower($3)
ORDER BY CASE WHEN status = 'active' THEN 0 ELSE 1 END, last_seen DESC, ref_id
LIMIT 1`, p.scopeID, domainRef, value).Scan(&refID, &existingKey)
		if err == nil {
			return refID, existingKey, nil
		}
		if errors.Is(err, sql.ErrNoRows) {
			return 0, "", nil
		}
		return 0, "", err
	}
	var refID int64
	var existingKey string
	var err error
	if guid != "" {
		refID, existingKey, err = findByStable("object_guid", guid)
		if err != nil {
			return 0, "", err
		}
	}
	if refID == 0 && sid != "" {
		refID, existingKey, err = findByStable("sid", sid)
		if err != nil {
			return 0, "", err
		}
	}
	if refID == 0 {
		err = p.tx.QueryRow(`
SELECT ref_id, identity_key
FROM intranet_identities
WHERE owner_scope_id = $1 AND identity_source = 'ad' AND status <> 'deleted'
  AND ad_domain_ref_id = $2 AND identity_key = $3
ORDER BY CASE WHEN status = 'active' THEN 0 ELSE 1 END, last_seen DESC, ref_id
LIMIT 1`, p.scopeID, domainRef, identityKey).Scan(&refID, &existingKey)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, "", err
		}
		if errors.Is(err, sql.ErrNoRows) {
			refID = 0
		}
	}
	if refID == 0 && guid == "" && sid == "" && (strings.TrimSpace(username) != "" || strings.TrimSpace(upn) != "" || strings.TrimSpace(display) != "") {
		err = p.tx.QueryRow(`
SELECT ref_id, identity_key
FROM intranet_identities
WHERE owner_scope_id = $1 AND identity_source = 'ad' AND status <> 'deleted'
  AND ad_domain_ref_id = $2
  AND (
      ($3 <> '' AND lower(username) = lower($3))
      OR ($4 <> '' AND lower(upn) = lower($4))
      OR ($5 <> '' AND lower(display_name) = lower($5))
  )
ORDER BY CASE WHEN status = 'active' THEN 0 ELSE 1 END, last_seen DESC, ref_id
LIMIT 1`, p.scopeID, domainRef, strings.TrimSpace(username), strings.TrimSpace(upn), strings.TrimSpace(display)).
			Scan(&refID, &existingKey)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, "", err
		}
		if errors.Is(err, sql.ErrNoRows) {
			refID = 0
		}
	}
	if refID > 0 {
		if err := p.touchRef(refID, display, seenAt); err != nil {
			return 0, "", err
		}
		return refID, existingKey, nil
	}
	refID, err = p.upsertRef("identity", "intranet:identity:"+identityKey, display, seenAt)
	if err != nil {
		return 0, "", err
	}
	return refID, identityKey, nil
}

func dnADDomainFQDN(dn string) string {
	parts := strings.Split(dn, ",")
	labels := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if len(part) < 3 || !strings.EqualFold(part[:3], "DC=") {
			continue
		}
		label := strings.TrimSpace(part[3:])
		label = strings.ReplaceAll(label, `\`, "")
		if label != "" {
			labels = append(labels, strings.ToLower(label))
		}
	}
	return strings.Join(labels, ".")
}

func adObjectDomainFQDN(explicit string, extra map[string]any, fallback string) string {
	if fqdn := normalizeADDomainFQDN(explicit); fqdn != "" {
		return fqdn
	}
	if extra != nil {
		if fqdn := normalizeADDomainFQDN(stringValuePtr(extra["domain_fqdn"])); fqdn != "" {
			return fqdn
		}
		if dn := strings.TrimSpace(stringValuePtr(extra["distinguished_name"])); dn != "" {
			if fqdn := dnADDomainFQDN(dn); fqdn != "" {
				return fqdn
			}
		}
	}
	return normalizeADDomainFQDN(fallback)
}

func firstText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (s *AssetPlaneStore) ApplyADSnapshot(scopeID int64, src assetplane.SourceRuntime, snap *assetplane.ADSnapshot) (*AssetPlaneApplyResult, error) {
	if snap == nil {
		return nil, errors.New("AD snapshot is required")
	}
	seenAt := snap.StartedAt
	if seenAt.IsZero() {
		seenAt = time.Now().UTC()
	}
	p, err := newPlaneIngestTx(s.db, scopeID, AssetPlaneIntranet, "ad_directory", src.ID, seenAt)
	if err != nil {
		return nil, err
	}
	defer p.tx.Rollback() //nolint:errcheck

	forest := snap.Forest
	rootDomain := ""
	if forest != nil {
		rootDomain = strings.ToLower(strings.TrimSpace(forest.RootDomain))
	}
	if rootDomain == "" {
		for _, domain := range snap.Domains {
			if !domain.IsTrust && strings.TrimSpace(domain.FQDN) != "" {
				rootDomain = strings.ToLower(strings.TrimSpace(domain.FQDN))
				break
			}
		}
	}
	var forestRef int64
	if forest != nil && rootDomain != "" {
		forestKey := adForestStableKey(forest.SID, rootDomain)
		forestName := firstText(forest.Name, rootDomain)
		match, found, err := p.findADForestRef(forest.SID, rootDomain)
		if err != nil {
			return nil, err
		}
		if found {
			forestRef = match.RefID
			if err := p.touchRef(forestRef, forestName, snap.StartedAt); err != nil {
				return nil, err
			}
		} else {
			forestRef, err = p.upsertRef("ad_forest", "intranet:ad_forest:"+forestKey, forestName, snap.StartedAt)
			if err != nil {
				return nil, err
			}
		}
		missing := []string{}
		if strings.TrimSpace(forest.SID) == "" {
			missing = append(missing, "forest_root_sid")
		}
		extra := mergeEvidenceJSON(nil, map[string]any{"root_domain": rootDomain})
		if _, err := p.tx.Exec(`
INSERT INTO ad_forests(ref_id, owner_scope_id, forest_key, forest_root_sid, root_domain, name,
                        status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,'active',$7::text[],$8::jsonb,$9,$9)
ON CONFLICT (ref_id) DO UPDATE SET
    forest_key = EXCLUDED.forest_key,
    forest_root_sid = CASE WHEN EXCLUDED.forest_root_sid <> '' THEN EXCLUDED.forest_root_sid ELSE ad_forests.forest_root_sid END,
    root_domain = EXCLUDED.root_domain,
    name = CASE WHEN EXCLUDED.name <> '' THEN EXCLUDED.name ELSE ad_forests.name END,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = ad_forests.extra || EXCLUDED.extra,
    last_seen = GREATEST(ad_forests.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			forestRef, p.scopeID, forestKey, forest.SID, rootDomain, forestName,
			marshalStringArray(missing), extra, snap.StartedAt); err != nil {
			return nil, err
		}
		if err := p.observe(forestRef, "ldap-forest", 0.99, map[string]any{"root_domain": rootDomain}); err != nil {
			return nil, err
		}
		p.result.Counts["ad_forest"]++
	}

	appliedDomains := make([]assetplane.ADDomain, 0, len(snap.Domains))
	appliedDomainIndex := map[string]int{}
	appliedDomainSID := map[string]int{}
	for pass := 0; pass < 2; pass++ {
		for _, domain := range snap.Domains {
			if (pass == 0 && domain.IsTrust) || (pass == 1 && !domain.IsTrust) {
				continue
			}
			fqdn := normalizeADDomainFQDN(domain.FQDN)
			if fqdn == "" {
				continue
			}
			if _, ok := appliedDomainIndex[fqdn]; ok {
				continue
			}
			sid := normalizeADSID(domain.SID)
			if sid != "" {
				if _, ok := appliedDomainSID[sid]; ok {
					continue
				}
			}
			appliedDomainIndex[fqdn] = len(appliedDomains)
			if sid != "" {
				appliedDomainSID[sid] = len(appliedDomains)
			}
			appliedDomains = append(appliedDomains, domain)
		}
	}

	domainByFQDN := map[string]int64{}
	domainKeyByRef := map[int64]string{}
	domainRefBySID := map[string]int64{}
	domainRefs := make([]struct {
		fqdn  string
		refID int64
		key   string
		trust bool
	}, 0, len(appliedDomains))
	for _, domain := range appliedDomains {
		fqdn := normalizeADDomainFQDN(domain.FQDN)
		if fqdn == "" {
			continue
		}
		rawSID := normalizeADSID(domain.SID)
		domainKey := adDomainStableKey(rawSID, fqdn)
		display := strings.ToUpper(domain.NetBIOS)
		if display == "" {
			display = fqdn
		}
		match, found, err := p.findADDomainRef(rawSID, fqdn)
		if err != nil {
			return nil, err
		}
		var refID int64
		if found {
			refID = match.RefID
			if err := p.touchRef(refID, display, snap.StartedAt); err != nil {
				return nil, err
			}
		} else {
			refID, err = p.upsertRef("ad_domain", "intranet:ad_domain:"+domainKey, display, snap.StartedAt)
			if err != nil {
				return nil, err
			}
		}
		missing := []string{}
		if rawSID == "" && !domain.IsTrust {
			missing = append(missing, "domain_sid")
		}
		domainSID := rawSID
		extraMap := map[string]any{
			"forest_root_domain": domain.ForestRootDomain,
			"is_trust":           domain.IsTrust,
		}
		if domain.IsTrust {
			if domainSID != "" {
				extraMap["trust_sid"] = domainSID
			}
			domainSID = ""
			extraMap["trust_direction"] = domain.TrustDirection
			extraMap["trust_type"] = domain.TrustType
			extraMap["trust_attributes"] = domain.TrustAttributes
		}
		for key, value := range domain.Extra {
			if value != nil {
				extraMap[key] = value
			}
		}
		extra := mergeEvidenceJSON(nil, extraMap)
		var forestTarget any
		if !domain.IsTrust && forestRef > 0 {
			forestTarget = forestRef
		}
		if _, err := p.tx.Exec(`
INSERT INTO ad_domains(ref_id, owner_scope_id, forest_ref_id, domain_key, domain_sid, fqdn, netbios,
                       status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7,'active',$8::text[],$9::jsonb,$10,$10)
ON CONFLICT (ref_id) DO UPDATE SET
    forest_ref_id = COALESCE(EXCLUDED.forest_ref_id, ad_domains.forest_ref_id),
    domain_key = EXCLUDED.domain_key,
    domain_sid = CASE WHEN EXCLUDED.domain_sid <> '' THEN EXCLUDED.domain_sid ELSE ad_domains.domain_sid END,
    fqdn = EXCLUDED.fqdn,
    netbios = CASE WHEN EXCLUDED.netbios <> '' THEN EXCLUDED.netbios ELSE ad_domains.netbios END,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = CASE
        WHEN EXCLUDED.extra->>'is_trust' = 'false' THEN (ad_domains.extra || EXCLUDED.extra) - 'trust_sid'
        ELSE ad_domains.extra || EXCLUDED.extra
    END,
    last_seen = GREATEST(ad_domains.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			refID, p.scopeID, forestTarget, domainKey, domainSID, fqdn, domain.NetBIOS,
			marshalStringArray(missing), extra, snap.StartedAt); err != nil {
			return nil, err
		}
		if err := p.observe(refID, "ldap-domain", 0.99, map[string]any{"fqdn": fqdn, "trust": domain.IsTrust}); err != nil {
			return nil, err
		}
		domainByFQDN[fqdn] = refID
		domainKeyByRef[refID] = domainKey
		if rawSID != "" {
			domainRefBySID[rawSID] = refID
		}
		domainRefs = append(domainRefs, struct {
			fqdn  string
			refID int64
			key   string
			trust bool
		}{fqdn: fqdn, refID: refID, key: domainKey, trust: domain.IsTrust})
		if !domain.IsTrust {
			p.result.Counts["ad_domain"]++
		}
	}
	mainDomainFQDN := ""
	mainDomainRef := int64(0)
	for _, entry := range domainRefs {
		if !entry.trust {
			mainDomainFQDN = entry.fqdn
			mainDomainRef = entry.refID
			break
		}
	}
	if mainDomainFQDN == "" && len(domainRefs) > 0 {
		mainDomainFQDN = domainRefs[0].fqdn
		mainDomainRef = domainRefs[0].refID
	}
	mainDomainKey := domainKeyByRef[mainDomainRef]
	ensureADDomainRef := func(rawFQDN string) (string, int64, string, error) {
		fqdn := normalizeADDomainFQDN(rawFQDN)
		if fqdn == "" {
			return mainDomainFQDN, mainDomainRef, mainDomainKey, nil
		}
		if refID := domainByFQDN[fqdn]; refID > 0 {
			return fqdn, refID, domainKeyByRef[refID], nil
		}
		domainKey := adDomainStableKey("", fqdn)
		var refID int64
		match, found, err := p.findADDomainRef("", fqdn)
		if err != nil {
			return "", 0, "", err
		}
		if found {
			refID = match.RefID
			if err := p.touchRef(refID, fqdn, snap.StartedAt); err != nil {
				return "", 0, "", err
			}
		} else {
			refID, err = p.upsertRef("ad_domain", "intranet:ad_domain:"+domainKey, fqdn, snap.StartedAt)
			if err != nil {
				return "", 0, "", err
			}
		}
		if _, err := p.tx.Exec(`
INSERT INTO ad_domains(ref_id, owner_scope_id, domain_key, fqdn, status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,'active',$5::text[],$6::jsonb,$7,$7)
ON CONFLICT (ref_id) DO UPDATE SET
    domain_key = EXCLUDED.domain_key,
    fqdn = EXCLUDED.fqdn,
    status = 'active',
    extra = ad_domains.extra || EXCLUDED.extra,
    last_seen = GREATEST(ad_domains.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			refID, p.scopeID, fqdn, fqdn, marshalStringArray([]string{"domain_sid"}),
			mergeEvidenceJSON(nil, map[string]any{
				"domain_fqdn":     fqdn,
				"discovered_from": "directory_object",
				"is_trust":        false,
			}), snap.StartedAt); err != nil {
			return "", 0, "", err
		}
		if err := p.observe(refID, "ldap-domain", 0.9, map[string]any{
			"fqdn": fqdn, "discovered_from": "directory_object",
		}); err != nil {
			return "", 0, "", err
		}
		domainByFQDN[fqdn] = refID
		domainKeyByRef[refID] = domainKey
		p.result.Counts["ad_domain"]++
		return fqdn, refID, domainKey, nil
	}
	if forestRef > 0 {
		for _, entry := range domainRefs {
			if entry.trust {
				continue
			}
			if err := p.relate(forestRef, entry.refID, "contains", "directed", 0.99, "observed", map[string]any{"domain": entry.fqdn}); err != nil {
				return nil, err
			}
		}
	}
	for _, domain := range snap.Domains {
		if !domain.IsTrust {
			continue
		}
		from := domainByFQDN[normalizeADDomainFQDN(stringValuePtr(domain.Extra["trusted_by"]))]
		to := domainByFQDN[normalizeADDomainFQDN(domain.FQDN)]
		if to == 0 {
			to = domainRefBySID[normalizeADSID(domain.SID)]
		}
		if from == 0 {
			from = mainDomainRef
		}
		if from > 0 && to > 0 {
			if err := p.relate(from, to, "trusts", "directed", 0.95, "observed", map[string]any{
				"direction": domain.TrustDirection, "type": domain.TrustType, "attributes": domain.TrustAttributes,
			}); err != nil {
				return nil, err
			}
		}
	}

	// Groups are identities with subtype=group and anchor membership relations.
	groupByDN := map[string]int64{}
	groupByName := map[string]int64{}
	refByGUID := map[string]int64{}
	refBySID := map[string]int64{}
	refByDN := map[string]int64{}
	for _, domain := range snap.Domains {
		if domain.IsTrust {
			continue
		}
		if baseDN := strings.TrimSpace(stringValuePtr(domain.Extra["base_dn"])); baseDN != "" {
			if refID := domainByFQDN[normalizeADDomainFQDN(domain.FQDN)]; refID > 0 {
				refByDN[strings.ToLower(baseDN)] = refID
			}
		}
	}
	for _, group := range snap.Groups {
		domainFQDN, domainRef, domainKey, err := ensureADDomainRef(adObjectDomainFQDN(group.DomainFQDN, group.Extra, mainDomainFQDN))
		if err != nil {
			return nil, err
		}
		if domainRef <= 0 {
			continue
		}
		display := firstText(group.DisplayName, group.SAMAccountName)
		refID, identityKey, err := p.upsertADIdentityRef(domainRef, domainKey, "group",
			group.ObjectGUID, group.ObjectSID, group.SAMAccountName, "", display, snap.StartedAt)
		if err != nil {
			return nil, err
		}
		if refID <= 0 {
			continue
		}
		extraMap := map[string]any{
			"distinguished_name": group.Extra["distinguished_name"],
			"group_type":         group.Extra["group_type"],
		}
		if group.Description != "" {
			extraMap["description"] = group.Description
		}
		extra := mergeEvidenceJSON(nil, extraMap)
		roles := []string{}
		if group.IsAdmin {
			roles = append(roles, "privileged_group")
		}
		missing := []string{}
		if group.ObjectSID == "" && group.ObjectGUID == "" {
			missing = append(missing, "directory_id")
		}
		if _, err := p.tx.Exec(`
INSERT INTO intranet_identities(ref_id, owner_scope_id, identity_key, identity_source, ad_domain_ref_id,
                               object_guid, sid, username, upn, display_name, subtype, account_enabled,
                               is_admin, roles, group_names, status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,'ad',$4,$5,$6,$7,'',$8,'group',true,$9,$10::text[],$11::text[],'active',$12::text[],$13::jsonb,$14,$14)
ON CONFLICT (ref_id) DO UPDATE SET
    ad_domain_ref_id = COALESCE(EXCLUDED.ad_domain_ref_id, intranet_identities.ad_domain_ref_id),
    object_guid = CASE WHEN EXCLUDED.object_guid <> '' THEN EXCLUDED.object_guid ELSE intranet_identities.object_guid END,
    sid = CASE WHEN EXCLUDED.sid <> '' THEN EXCLUDED.sid ELSE intranet_identities.sid END,
    username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE intranet_identities.username END,
    display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE intranet_identities.display_name END,
    subtype = 'group',
    is_admin = EXCLUDED.is_admin,
    roles = (SELECT ARRAY(SELECT DISTINCT unnest(intranet_identities.roles || EXCLUDED.roles))),
    group_names = EXCLUDED.group_names,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = intranet_identities.extra || EXCLUDED.extra,
    last_seen = GREATEST(intranet_identities.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			refID, p.scopeID, identityKey, nullableInt64(sql.NullInt64{Int64: domainRef, Valid: domainRef > 0}),
			group.ObjectGUID, group.ObjectSID, group.SAMAccountName, firstText(group.DisplayName, group.SAMAccountName),
			group.IsAdmin, marshalStringArray(roles), marshalStringArray([]string{firstText(group.DisplayName, group.SAMAccountName)}),
			marshalStringArray(missing), extra, snap.StartedAt); err != nil {
			return nil, err
		}
		if err := p.observe(refID, "ldap-group", 0.99, map[string]any{"display_name": group.DisplayName}); err != nil {
			return nil, err
		}
		if err := p.relate(domainRef, refID, "contains_identity", "directed", 0.99, "observed", map[string]any{"subtype": "group"}); err != nil {
			return nil, err
		}
		if dn, _ := group.Extra["distinguished_name"].(string); dn != "" {
			groupByDN[strings.ToLower(dn)] = refID
			refByDN[strings.ToLower(dn)] = refID
		}
		if group.ObjectGUID != "" {
			refByGUID[strings.ToLower(group.ObjectGUID)] = refID
		}
		if group.ObjectSID != "" {
			refBySID[strings.ToUpper(group.ObjectSID)] = refID
		}
		if group.DisplayName != "" {
			groupByName[domainFQDN+"\x00"+strings.ToLower(group.DisplayName)] = refID
		}
		p.result.Counts["ad_group"]++
	}

	// Computers become intranet hosts and merge with an existing scan host by
	// FQDN inside the same owner scope.
	hostByComputerDN := map[string]int64{}
	hostByFQDN := map[string]int64{}
	for _, computer := range snap.Computers {
		domainFQDN, domainRef, domainKey, err := ensureADDomainRef(adObjectDomainFQDN(computer.DomainFQDN, computer.Extra, mainDomainFQDN))
		if err != nil {
			return nil, err
		}
		if domainRef <= 0 {
			continue
		}
		hostKey := "ad:" + domainKey + ":" + normalizeADKeyPart(firstText(computer.ObjectGUID, computer.ObjectSID, computer.FQDN, computer.SAMAccountName, computer.Hostname))
		if strings.HasSuffix(hostKey, ":") {
			continue
		}
		existingRef, _, existingHostKey, err := p.findExistingHostRef(hostKey, computer.FQDN, computer.ObjectGUID, computer.ObjectSID)
		if err != nil {
			return nil, err
		}
		var refID int64
		if existingRef > 0 {
			refID = existingRef
			hostKey = existingHostKey
			err = p.touchRef(refID, firstText(computer.FQDN, computer.Hostname), snap.StartedAt)
		} else {
			refID, err = p.upsertRef("host", "intranet:host:"+hostKey, firstText(computer.FQDN, computer.Hostname), snap.StartedAt)
		}
		if err != nil {
			return nil, err
		}
		extraMap := map[string]any{
			"ad": map[string]any{
				"object_guid":            computer.ObjectGUID,
				"object_sid":             computer.ObjectSID,
				"sam_account":            computer.SAMAccountName,
				"uac":                    computer.UAC,
				"delegation":             computer.Delegation,
				"spns":                   computer.SPNs,
				"os_version":             computer.OperatingSystemVer,
				"when_changed":           computer.Extra["when_changed"],
				"allowed_to_delegate_to": computer.Extra["allowed_to_delegate_to"],
			},
		}
		extra := mergeEvidenceJSON(nil, extraMap)
		ips := cleanStrings(computer.IPAddresses, 64, 64)
		macs := cleanStrings(computer.MACAddresses, 64, 64)
		missing := hostMissingFields(computer.Hostname, computer.FQDN, computer.OperatingSystem, ips, macs)
		roles := cleanStrings(computer.Roles, 32, 64)
		if computer.IsDomainController {
			roles = cleanStrings(append(roles, "domain_controller"), 32, 64)
		}
		if _, err := p.tx.Exec(`
INSERT INTO intranet_hosts(ref_id, owner_scope_id, host_key, hostname, fqdn, ip_addresses, mac_addresses,
                           operating_system, join_state, workgroup_name, critical_roles, status,
                           missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6::text[],$7::text[],$8,'ad_domain','',$9::text[],'active',$10::text[],$11::jsonb,$12,$12)
ON CONFLICT (ref_id) DO UPDATE SET
    hostname = CASE WHEN EXCLUDED.hostname <> '' THEN EXCLUDED.hostname ELSE intranet_hosts.hostname END,
    fqdn = CASE WHEN EXCLUDED.fqdn <> '' THEN EXCLUDED.fqdn ELSE intranet_hosts.fqdn END,
    ip_addresses = (SELECT ARRAY(SELECT DISTINCT unnest(intranet_hosts.ip_addresses || EXCLUDED.ip_addresses))),
    mac_addresses = (SELECT ARRAY(SELECT DISTINCT unnest(intranet_hosts.mac_addresses || EXCLUDED.mac_addresses))),
    operating_system = CASE WHEN EXCLUDED.operating_system <> '' THEN EXCLUDED.operating_system ELSE intranet_hosts.operating_system END,
    join_state = CASE WHEN intranet_hosts.join_state = 'entra_hybrid' THEN 'entra_hybrid' ELSE 'ad_domain' END,
    critical_roles = (SELECT ARRAY(SELECT DISTINCT unnest(intranet_hosts.critical_roles || EXCLUDED.critical_roles))),
    status = 'active',
    extra = intranet_hosts.extra || EXCLUDED.extra,
    last_seen = GREATEST(intranet_hosts.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			refID, p.scopeID, hostKey, computer.Hostname, computer.FQDN, marshalStringArray(ips), marshalStringArray(macs),
			computer.OperatingSystem, marshalStringArray(roles), marshalStringArray(missing), extra, snap.StartedAt); err != nil {
			return nil, err
		}
		if err := p.recomputeHostMissing(refID); err != nil {
			return nil, err
		}
		if err := p.observe(refID, "ldap-computer", 0.99, map[string]any{
			"object_guid": computer.ObjectGUID, "object_sid": computer.ObjectSID, "domain_controller": computer.IsDomainController,
		}); err != nil {
			return nil, err
		}
		var hostScopeID sql.NullInt64
		_ = p.tx.QueryRow(`SELECT network_scope_id FROM intranet_hosts WHERE ref_id=$1`, refID).Scan(&hostScopeID)
		var scopePtr *int64
		if hostScopeID.Valid {
			value := hostScopeID.Int64
			scopePtr = &value
		}
		for _, ip := range ips {
			if err := p.upsertHostAddress(refID, scopePtr, ip, "", p.sourceID); err != nil {
				return nil, err
			}
		}
		if _, err := p.tx.Exec(`
INSERT INTO host_directory_bindings(owner_scope_id, host_ref_id, binding_kind, target_key, ad_domain_ref_id,
                                    confidence, source_kind, source_ref, first_seen, last_seen)
VALUES ($1,$2,'ad_domain',$3,$4,0.99,$5,$6,$7,$7)
ON CONFLICT (host_ref_id, binding_kind, target_key) DO UPDATE SET
    ad_domain_ref_id = EXCLUDED.ad_domain_ref_id,
    confidence = GREATEST(host_directory_bindings.confidence, EXCLUDED.confidence),
    last_seen = GREATEST(host_directory_bindings.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			p.scopeID, refID, domainFQDN, domainRef, p.sourceKind, p.sourceID, p.seenAt); err != nil {
			return nil, err
		}
		if err := p.relate(domainRef, refID, "contains_host", "directed", 0.99, "observed", map[string]any{"host_key": hostKey}); err != nil {
			return nil, err
		}
		if computer.IsDomainController {
			if err := p.relate(domainRef, refID, "has_domain_controller", "directed", 0.99, "observed", nil); err != nil {
				return nil, err
			}
		}
		if dn, _ := computer.Extra["distinguished_name"].(string); dn != "" {
			hostByComputerDN[strings.ToLower(dn)] = refID
			refByDN[strings.ToLower(dn)] = refID
		}
		if computer.ObjectGUID != "" {
			refByGUID[strings.ToLower(computer.ObjectGUID)] = refID
		}
		if computer.ObjectSID != "" {
			refBySID[strings.ToUpper(computer.ObjectSID)] = refID
		}
		if computer.FQDN != "" {
			hostByFQDN[strings.ToLower(computer.FQDN)] = refID
		}
		p.result.Counts["host"]++
	}

	// Users.
	userByDN := map[string]int64{}
	for _, user := range snap.Users {
		domainFQDN, domainRef, domainKey, err := ensureADDomainRef(adObjectDomainFQDN(user.DomainFQDN, user.Extra, mainDomainFQDN))
		if err != nil {
			return nil, err
		}
		if domainRef <= 0 {
			continue
		}
		displayName := firstText(user.DisplayName, user.UPN, user.SAMAccountName)
		refID, identityKey, err := p.upsertADIdentityRef(domainRef, domainKey, firstText(user.Subtype, "user"),
			user.ObjectGUID, user.ObjectSID, user.SAMAccountName, user.UPN, displayName, snap.StartedAt)
		if err != nil {
			return nil, err
		}
		if refID <= 0 {
			continue
		}
		extraMap := map[string]any{
			"distinguished_name":     user.Extra["distinguished_name"],
			"uac":                    user.UAC,
			"delegation":             user.Delegation,
			"spns":                   user.SPNs,
			"last_logon":             user.Extra["last_logon"],
			"pwd_last_set":           user.Extra["pwd_last_set"],
			"when_changed":           user.Extra["when_changed"],
			"allowed_to_delegate_to": user.Extra["allowed_to_delegate_to"],
			"email":                  user.Email,
			"title":                  user.Title,
			"department":             user.Department,
		}
		extra := mergeEvidenceJSON(nil, extraMap)
		missing := []string{}
		if user.ObjectGUID == "" && user.ObjectSID == "" {
			missing = append(missing, "object_id")
		}
		if user.UPN == "" {
			missing = append(missing, "upn")
		}
		if _, err := p.tx.Exec(`
INSERT INTO intranet_identities(ref_id, owner_scope_id, identity_key, identity_source, ad_domain_ref_id,
                               object_guid, sid, username, upn, display_name, subtype, account_enabled,
                               is_admin, roles, group_names, status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,'ad',$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::text[],$14::text[],'active',$15::text[],$16::jsonb,$17,$17)
ON CONFLICT (ref_id) DO UPDATE SET
    ad_domain_ref_id = COALESCE(EXCLUDED.ad_domain_ref_id, intranet_identities.ad_domain_ref_id),
    object_guid = CASE WHEN EXCLUDED.object_guid <> '' THEN EXCLUDED.object_guid ELSE intranet_identities.object_guid END,
    sid = CASE WHEN EXCLUDED.sid <> '' THEN EXCLUDED.sid ELSE intranet_identities.sid END,
    username = CASE WHEN EXCLUDED.username <> '' THEN EXCLUDED.username ELSE intranet_identities.username END,
    upn = CASE WHEN EXCLUDED.upn <> '' THEN EXCLUDED.upn ELSE intranet_identities.upn END,
    display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE intranet_identities.display_name END,
    subtype = EXCLUDED.subtype,
    account_enabled = EXCLUDED.account_enabled,
    is_admin = EXCLUDED.is_admin,
    roles = EXCLUDED.roles,
    group_names = EXCLUDED.group_names,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = intranet_identities.extra || EXCLUDED.extra,
    last_seen = GREATEST(intranet_identities.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			refID, p.scopeID, identityKey, nullableInt64(sql.NullInt64{Int64: domainRef, Valid: domainRef > 0}),
			user.ObjectGUID, user.ObjectSID, user.SAMAccountName, user.UPN, displayName, firstText(user.Subtype, "user"),
			user.AccountEnabled, user.IsAdmin, marshalStringArray(cleanStrings(user.Roles, 64, 128)),
			marshalStringArray(cleanStrings(user.GroupNames, 256, 256)), marshalStringArray(missing), extra, snap.StartedAt); err != nil {
			return nil, err
		}
		if err := p.observe(refID, "ldap-user", 0.99, map[string]any{"upn": user.UPN, "sam": user.SAMAccountName}); err != nil {
			return nil, err
		}
		if err := p.relate(domainRef, refID, "contains_identity", "directed", 0.99, "observed", map[string]any{"subtype": firstText(user.Subtype, "user")}); err != nil {
			return nil, err
		}
		for _, dn := range user.MemberOfDNs {
			groupRef := groupByDN[strings.ToLower(strings.TrimSpace(dn))]
			if groupRef == 0 {
				memberDomain := normalizeADDomainFQDN(dnADDomainFQDN(dn))
				if memberDomain == "" {
					memberDomain = domainFQDN
				}
				groupRef = groupByName[memberDomain+"\x00"+strings.ToLower(strings.TrimSpace(dnFirstCNText(dn)))]
			}
			if groupRef > 0 {
				if err := p.relate(refID, groupRef, "member_of", "directed", 0.95, "observed", map[string]any{"group_dn": dn}); err != nil {
					return nil, err
				}
			}
		}
		if dn, _ := user.Extra["distinguished_name"].(string); dn != "" {
			userByDN[strings.ToLower(dn)] = refID
			refByDN[strings.ToLower(dn)] = refID
		}
		if user.ObjectGUID != "" {
			refByGUID[strings.ToLower(user.ObjectGUID)] = refID
		}
		if user.ObjectSID != "" {
			refBySID[strings.ToUpper(user.ObjectSID)] = refID
		}
		p.result.Counts["ad_identity"]++
	}

	// Group member lists provide the inverse edge when memberOf was unavailable.
	for _, group := range snap.Groups {
		groupDN, _ := group.Extra["distinguished_name"].(string)
		groupRef := groupByDN[strings.ToLower(groupDN)]
		if groupRef == 0 {
			groupDomain := adObjectDomainFQDN(group.DomainFQDN, group.Extra, mainDomainFQDN)
			groupRef = groupByName[groupDomain+"\x00"+strings.ToLower(group.DisplayName)]
		}
		if groupRef == 0 {
			continue
		}
		for _, memberDN := range group.MemberDNs {
			key := strings.ToLower(strings.TrimSpace(memberDN))
			if ref := userByDN[key]; ref > 0 {
				if err := p.relate(ref, groupRef, "member_of", "directed", 0.95, "observed", map[string]any{"group_dn": groupDN}); err != nil {
					return nil, err
				}
				continue
			}
			if ref := hostByComputerDN[key]; ref > 0 {
				if err := p.relate(ref, groupRef, "member_of", "directed", 0.9, "inferred", map[string]any{"group_dn": groupDN}); err != nil {
					return nil, err
				}
			}
		}
	}
	_ = hostByFQDN

	if err := p.ingestADStructured(snap, domainByFQDN, mainDomainRef, refByGUID, refBySID, refByDN); err != nil {
		return nil, err
	}

	if snap.Full && snap.Complete {
		stale, err := p.markUnseenStale(AssetPlaneIntranet, snap.StartedAt)
		if err != nil {
			return nil, err
		}
		p.result.Stale = stale
	}
	if err := p.syncEntraFederationRelations(); err != nil {
		return nil, err
	}
	if err := p.tx.Commit(); err != nil {
		return nil, err
	}
	return p.result, nil
}

func dnFirstCNText(dn string) string {
	if idx := strings.IndexByte(dn, ','); idx >= 0 {
		dn = dn[:idx]
	}
	if idx := strings.IndexByte(dn, '='); idx >= 0 {
		return strings.TrimSpace(dn[idx+1:])
	}
	return strings.TrimSpace(dn)
}

func decodeEntraImmutableID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(decoded) != 16 {
		return strings.ToLower(raw)
	}
	d1 := binary.LittleEndian.Uint32(decoded[0:4])
	d2 := binary.LittleEndian.Uint16(decoded[4:6])
	d3 := binary.LittleEndian.Uint16(decoded[6:8])
	return fmt.Sprintf("%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		d1, d2, d3, decoded[8], decoded[9], decoded[10], decoded[11], decoded[12], decoded[13], decoded[14], decoded[15])
}

func (s *AssetPlaneStore) findADIdentityMaps(scopeID int64) (byGUID, bySID, byUPN map[string]int64, err error) {
	byGUID = map[string]int64{}
	bySID = map[string]int64{}
	byUPN = map[string]int64{}
	rows, err := s.db.Query(`
SELECT ref_id, COALESCE(lower(object_guid),''), COALESCE(lower(sid),''), COALESCE(lower(upn),'')
FROM intranet_identities
WHERE owner_scope_id=$1 AND identity_source='ad' AND status <> 'deleted'`, scopeID)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var refID int64
		var guid, sid, upn string
		if err := rows.Scan(&refID, &guid, &sid, &upn); err != nil {
			return nil, nil, nil, err
		}
		if guid != "" {
			byGUID[guid] = refID
		}
		if sid != "" {
			bySID[sid] = refID
		}
		if upn != "" {
			byUPN[upn] = refID
		}
	}
	return byGUID, bySID, byUPN, rows.Err()
}

func (s *AssetPlaneStore) findIntranetHostMaps(scopeID int64) (bySID, byName map[string]int64, err error) {
	bySID = map[string]int64{}
	byName = map[string]int64{}
	rows, err := s.db.Query(`
SELECT ref_id, COALESCE(lower(fqdn),''), COALESCE(lower(hostname),''),
       COALESCE(lower(extra->'ad'->>'object_sid'),'')
FROM intranet_hosts WHERE owner_scope_id=$1 AND status <> 'deleted'`, scopeID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var refID int64
		var fqdn, hostname, sid string
		if err := rows.Scan(&refID, &fqdn, &hostname, &sid); err != nil {
			return nil, nil, err
		}
		if sid != "" {
			bySID[sid] = refID
		}
		if fqdn != "" {
			byName[fqdn] = refID
		}
		if hostname != "" {
			if _, exists := byName[hostname]; !exists {
				byName[hostname] = refID
			}
		}
	}
	return bySID, byName, rows.Err()
}

func identityMissingFields(identity assetplane.EntraIdentity) []string {
	missing := make([]string, 0, 3)
	switch identity.IdentityKind {
	case "user":
		if identity.UPN == "" {
			missing = append(missing, "upn")
		}
		if identity.Origin == "ad_synced" && identity.OnPremisesImmutableID == "" && identity.OnPremisesSID == "" {
			missing = append(missing, "on_premises_link")
		}
	case "group":
		if identity.DisplayName == "" {
			missing = append(missing, "display_name")
		}
	case "managed_identity":
		if strings.TrimSpace(stringValuePtr(identity.Extra["app_id"])) == "" {
			missing = append(missing, "app_id")
		}
	}
	return missing
}

func stringValuePtr(v any) string {
	if v == nil {
		return ""
	}
	if text, ok := v.(string); ok {
		return text
	}
	return fmt.Sprint(v)
}

func (s *AssetPlaneStore) ApplyEntraSnapshot(scopeID int64, src assetplane.SourceRuntime, snap *assetplane.EntraSnapshot) (*AssetPlaneApplyResult, error) {
	if snap == nil {
		return nil, errors.New("Entra snapshot is required")
	}
	seenAt := snap.StartedAt
	if seenAt.IsZero() {
		seenAt = time.Now().UTC()
	}
	p, err := newPlaneIngestTx(s.db, scopeID, AssetPlaneCloud, "entra_directory", src.ID, seenAt)
	if err != nil {
		return nil, err
	}
	defer p.tx.Rollback() //nolint:errcheck

	tenantID := strings.TrimSpace(snap.TenantID)
	if tenantID == "" {
		return nil, errors.New("Entra snapshot tenant_id is required")
	}
	tenantRef, err := p.upsertRef("aad_tenant", "cloud:aad_tenant:"+tenantID, firstText(snap.DisplayName, tenantID), snap.StartedAt)
	if err != nil {
		return nil, err
	}
	extra := mergeEvidenceJSON(nil, map[string]any{"cloud_environment": snap.CloudEnvironment})
	if _, err := p.tx.Exec(`
INSERT INTO cloud_tenants(ref_id, owner_scope_id, tenant_id, display_name, verified_domains,
                          cloud_environment, service_provider, sync_status, extra,
                          first_seen, last_seen, last_sync_at)
VALUES ($1,$2,$3,$4,$5::text[],$6,'microsoft','ready',$7::jsonb,$8,$8,$8)
ON CONFLICT (ref_id) DO UPDATE SET
    display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE cloud_tenants.display_name END,
    verified_domains = EXCLUDED.verified_domains,
    cloud_environment = EXCLUDED.cloud_environment,
    sync_status = 'ready',
    extra = cloud_tenants.extra || EXCLUDED.extra,
    last_seen = GREATEST(cloud_tenants.last_seen, EXCLUDED.last_seen),
    last_sync_at = EXCLUDED.last_sync_at,
    updated_at = now()`,
		tenantRef, p.scopeID, tenantID, snap.DisplayName, marshalStringArray(cleanStrings(snap.VerifiedDomains, 256, 255)),
		firstText(snap.CloudEnvironment, "global"), extra, snap.StartedAt); err != nil {
		return nil, err
	}
	if err := p.observe(tenantRef, "graph-tenant", 0.99, map[string]any{"tenant_id": tenantID}); err != nil {
		return nil, err
	}
	p.result.Counts["aad_tenant"]++

	identityRefs := map[string]int64{}
	groupRefs := map[string]int64{}
	appRefs := map[string]int64{}
	spRefs := map[string]int64{}
	for _, identity := range snap.Identities {
		if strings.TrimSpace(identity.ObjectID) == "" {
			continue
		}
		kind := firstText(identity.IdentityKind, "user")
		refKey := "cloud:identity:" + tenantID + ":" + identity.ObjectID
		display := firstText(identity.DisplayName, identity.UPN, identity.ObjectID)
		refID, err := p.upsertRef("identity_principal", refKey, display, snap.StartedAt)
		if err != nil {
			return nil, err
		}
		identityRefs[identity.ObjectID] = refID
		if kind == "group" {
			groupRefs[identity.ObjectID] = refID
		}
		extraMap := map[string]any{}
		for key, value := range identity.Extra {
			if value != nil {
				extraMap[key] = value
			}
		}
		if identity.PIMState != "" {
			extraMap["pim_state"] = identity.PIMState
		}
		extra := mergeEvidenceJSON(nil, extraMap)
		missing := identityMissingFields(identity)
		var accountEnabled any
		if identity.AccountEnabled != nil {
			accountEnabled = *identity.AccountEnabled
		}
		if _, err := p.tx.Exec(`
INSERT INTO cloud_identities(ref_id, owner_scope_id, cloud_tenant_ref_id, object_id, identity_kind,
                            origin, upn, display_name, account_enabled, on_prem_immutable_id,
                            on_prem_sid, roles, groups, pim_state, external_access, status,
                            missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::text[],$13::text[],$14,$15,'active',$16::text[],$17::jsonb,$18,$18)
ON CONFLICT (ref_id) DO UPDATE SET
    cloud_tenant_ref_id = EXCLUDED.cloud_tenant_ref_id,
    identity_kind = EXCLUDED.identity_kind,
    origin = EXCLUDED.origin,
    upn = CASE WHEN EXCLUDED.upn <> '' THEN EXCLUDED.upn ELSE cloud_identities.upn END,
    display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE cloud_identities.display_name END,
    account_enabled = EXCLUDED.account_enabled,
    on_prem_immutable_id = EXCLUDED.on_prem_immutable_id,
    on_prem_sid = EXCLUDED.on_prem_sid,
    roles = EXCLUDED.roles,
    groups = EXCLUDED.groups,
    pim_state = EXCLUDED.pim_state,
    external_access = EXCLUDED.external_access,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = cloud_identities.extra || EXCLUDED.extra,
    last_seen = GREATEST(cloud_identities.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			refID, p.scopeID, tenantRef, identity.ObjectID, kind, firstText(identity.Origin, "cloud"),
			identity.UPN, identity.DisplayName, accountEnabled, identity.OnPremisesImmutableID,
			identity.OnPremisesSID, marshalStringArray(cleanStrings(identity.Roles, 128, 256)),
			marshalStringArray(cleanStrings(identity.Groups, 256, 256)), identity.PIMState,
			identity.ExternalAccess, marshalStringArray(missing), extra, snap.StartedAt); err != nil {
			return nil, err
		}
		if err := p.observe(refID, "graph-identity", 0.99, map[string]any{"object_id": identity.ObjectID, "kind": kind}); err != nil {
			return nil, err
		}
		if err := p.relate(tenantRef, refID, "contains", "directed", 0.99, "observed", map[string]any{"kind": kind}); err != nil {
			return nil, err
		}
		p.result.Counts["identity_principal"]++
	}

	adByGUID, adBySID, adByUPN, err := s.findADIdentityMaps(scopeID)
	if err != nil {
		return nil, err
	}
	for _, identity := range snap.Identities {
		refID := identityRefs[identity.ObjectID]
		if refID == 0 {
			continue
		}
		for _, groupID := range identity.GroupIDs {
			if groupRef := groupRefs[groupID]; groupRef > 0 {
				if err := p.relate(refID, groupRef, "member_of", "directed", 0.98, "observed", map[string]any{"group_id": groupID}); err != nil {
					return nil, err
				}
			}
		}
		adRef := int64(0)
		linkEvidence := map[string]any{
			"on_prem_immutable_id": identity.OnPremisesImmutableID,
			"on_prem_sid":          identity.OnPremisesSID,
		}
		if immutable := decodeEntraImmutableID(identity.OnPremisesImmutableID); immutable != "" {
			adRef = adByGUID[immutable]
		}
		if adRef == 0 && identity.OnPremisesSID != "" {
			adRef = adBySID[strings.ToLower(identity.OnPremisesSID)]
		}
		if adRef > 0 {
			if err := p.relate(refID, adRef, "synced_from", "directed", 0.98, "observed", linkEvidence); err != nil {
				return nil, err
			}
		} else if identity.Origin == "ad_synced" && identity.UPN != "" {
			if candidate := adByUPN[strings.ToLower(identity.UPN)]; candidate > 0 {
				if err := p.relate(refID, candidate, "candidate_synced_from", "directed", 0.5, "candidate", map[string]any{"upn": identity.UPN}); err != nil {
					return nil, err
				}
			}
		}
	}

	for _, app := range snap.Apps {
		appID := strings.TrimSpace(app.AppID)
		if appID == "" {
			continue
		}
		refKey := "cloud:app:" + tenantID + ":" + strings.ToLower(appID)
		refID, err := p.upsertRef("app_sp", refKey, firstText(app.DisplayName, appID), snap.StartedAt)
		if err != nil {
			return nil, err
		}
		appRefs[strings.ToLower(appID)] = refID
		if app.ServicePrincipalID != "" {
			spRefs[strings.ToLower(app.ServicePrincipalID)] = refID
		}
		permissions := app.PermissionsSummary
		if permissions == nil {
			permissions = map[string]any{}
		}
		permRaw, _ := json.Marshal(permissions)
		extraMap := make(map[string]any)
		for key, value := range app.Extra {
			if value != nil {
				extraMap[key] = value
			}
		}
		extra := mergeEvidenceJSON(nil, extraMap)
		missing := make([]string, 0, 4)
		if app.RegistrationObjectID == "" {
			missing = append(missing, "registration_object_id")
		}
		if app.ServicePrincipalID == "" {
			missing = append(missing, "service_principal_id")
		}
		if complete, ok := app.Extra["permission_grants_complete"].(bool); ok && !complete {
			missing = append(missing, "delegated_permissions")
		}
		if app.ExternalTenantCount == 0 {
			missing = append(missing, "external_tenant_count")
		}
		if _, err := p.tx.Exec(`
INSERT INTO cloud_applications(ref_id, owner_scope_id, cloud_tenant_ref_id, app_id, display_name,
                              registration_object_id, service_principal_id, home_tenant_id, app_sub_type,
                              publisher, owners, permissions_summary, consent_state, external_tenant_count,
                              credential_status, credential_expires_at, redirect_uris, status,
                              missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::text[],$12::jsonb,$13,$14,$15,$16,$17::text[],'active',$18::text[],$19::jsonb,$20,$20)
ON CONFLICT (ref_id) DO UPDATE SET
    cloud_tenant_ref_id = EXCLUDED.cloud_tenant_ref_id,
    app_id = EXCLUDED.app_id,
    display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE cloud_applications.display_name END,
    registration_object_id = EXCLUDED.registration_object_id,
    service_principal_id = EXCLUDED.service_principal_id,
    home_tenant_id = CASE WHEN EXCLUDED.home_tenant_id <> '' THEN EXCLUDED.home_tenant_id ELSE cloud_applications.home_tenant_id END,
    app_sub_type = EXCLUDED.app_sub_type,
    publisher = CASE WHEN EXCLUDED.publisher <> '' THEN EXCLUDED.publisher ELSE cloud_applications.publisher END,
    owners = EXCLUDED.owners,
    permissions_summary = EXCLUDED.permissions_summary,
    consent_state = EXCLUDED.consent_state,
    external_tenant_count = EXCLUDED.external_tenant_count,
    credential_status = EXCLUDED.credential_status,
    credential_expires_at = EXCLUDED.credential_expires_at,
    redirect_uris = EXCLUDED.redirect_uris,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = cloud_applications.extra || EXCLUDED.extra,
    last_seen = GREATEST(cloud_applications.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			refID, p.scopeID, tenantRef, appID, app.DisplayName, app.RegistrationObjectID,
			app.ServicePrincipalID, app.HomeTenantID, firstText(app.AppSubtype, "enterprise_app"),
			app.Publisher, marshalStringArray(cleanStrings(app.Owners, 128, 256)), string(permRaw),
			app.ConsentState, app.ExternalTenantCount, app.CredentialStatus, app.CredentialExpiresAt,
			marshalStringArray(cleanStrings(app.RedirectURIs, 128, 2048)), marshalStringArray(missing),
			extra, snap.StartedAt); err != nil {
			return nil, err
		}
		if err := p.observe(refID, "graph-application", 0.99, map[string]any{"app_id": appID}); err != nil {
			return nil, err
		}
		if err := p.relate(tenantRef, refID, "contains", "directed", 0.99, "observed", map[string]any{"kind": "app_sp"}); err != nil {
			return nil, err
		}
		p.result.Counts["app_sp"]++
	}

	hostBySID, hostByName, err := s.findIntranetHostMaps(scopeID)
	if err != nil {
		return nil, err
	}
	deviceRefsByDeviceID := map[string]int64{}
	deviceRefsByObjectID := map[string]int64{}
	for _, device := range snap.Devices {
		deviceID := strings.TrimSpace(device.DeviceID)
		if deviceID == "" {
			continue
		}
		refKey := "cloud:device:" + tenantID + ":" + strings.ToLower(deviceID)
		refID, err := p.upsertRef("device", refKey, firstText(device.DisplayName, device.Hostname, deviceID), snap.StartedAt)
		if err != nil {
			return nil, err
		}
		deviceRefsByDeviceID[strings.ToLower(deviceID)] = refID
		if objectID := stringValuePtr(device.Extra["object_id"]); objectID != "" {
			deviceRefsByObjectID[strings.ToLower(objectID)] = refID
		}
		extraMap := make(map[string]any)
		for key, value := range device.Extra {
			if value != nil {
				extraMap[key] = value
			}
		}
		if device.OnPremisesSID != "" {
			extraMap["on_prem_sid"] = device.OnPremisesSID
		}
		if len(device.AlternativeNames) > 0 {
			extraMap["alternative_names"] = device.AlternativeNames
		}
		extra := mergeEvidenceJSON(nil, extraMap)
		missing := make([]string, 0, 4)
		if device.ManagementState == "" {
			missing = append(missing, "management_state")
		}
		if device.ComplianceState == "" {
			missing = append(missing, "compliance_state")
		}
		if device.JoinType == "" || device.JoinType == "unknown" {
			missing = append(missing, "join_type")
		}
		if _, err := p.tx.Exec(`
INSERT INTO cloud_devices(ref_id, owner_scope_id, cloud_tenant_ref_id, device_id, display_name,
                         join_type, management_state, compliance_state, owner_display, hostname,
                         ip_addresses, status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::text[],'active',$12::text[],$13::jsonb,$14,$14)
ON CONFLICT (ref_id) DO UPDATE SET
    cloud_tenant_ref_id = EXCLUDED.cloud_tenant_ref_id,
    device_id = EXCLUDED.device_id,
    display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE cloud_devices.display_name END,
    join_type = EXCLUDED.join_type,
    management_state = CASE WHEN EXCLUDED.management_state <> '' THEN EXCLUDED.management_state ELSE cloud_devices.management_state END,
    compliance_state = CASE WHEN EXCLUDED.compliance_state <> '' THEN EXCLUDED.compliance_state ELSE cloud_devices.compliance_state END,
    owner_display = CASE WHEN EXCLUDED.owner_display <> '' THEN EXCLUDED.owner_display ELSE cloud_devices.owner_display END,
    hostname = CASE WHEN EXCLUDED.hostname <> '' THEN EXCLUDED.hostname ELSE cloud_devices.hostname END,
    ip_addresses = EXCLUDED.ip_addresses,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = cloud_devices.extra || EXCLUDED.extra,
    last_seen = GREATEST(cloud_devices.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			refID, p.scopeID, tenantRef, deviceID, device.DisplayName,
			firstText(device.JoinType, "unknown"), device.ManagementState, device.ComplianceState,
			device.OwnerDisplay, device.Hostname, marshalStringArray(cleanStrings(device.IPAddresses, 64, 64)),
			marshalStringArray(missing), extra, snap.StartedAt); err != nil {
			return nil, err
		}
		if err := p.observe(refID, "graph-device", 0.99, map[string]any{"device_id": deviceID}); err != nil {
			return nil, err
		}
		if err := p.relate(tenantRef, refID, "contains", "directed", 0.99, "observed", map[string]any{"kind": "device"}); err != nil {
			return nil, err
		}
		var hostRef int64
		confidence := 0.0
		state := "candidate"
		if device.OnPremisesSID != "" {
			hostRef = hostBySID[strings.ToLower(device.OnPremisesSID)]
			if hostRef > 0 {
				confidence, state = 0.95, "observed"
			}
		}
		if hostRef == 0 {
			for _, candidate := range []string{device.Hostname, device.DisplayName} {
				candidate = strings.ToLower(strings.TrimSpace(candidate))
				if candidate == "" {
					continue
				}
				if ref := hostByName[candidate]; ref > 0 {
					hostRef = ref
					break
				}
				if !strings.Contains(candidate, ".") {
					for name, ref := range hostByName {
						if strings.HasPrefix(name, candidate+".") {
							hostRef = ref
							break
						}
					}
				}
				if hostRef > 0 {
					break
				}
			}
			if hostRef > 0 {
				if device.OnPremisesSync || device.JoinType == "entra_hybrid" {
					confidence, state = 0.82, "inferred"
				} else {
					confidence, state = 0.5, "candidate"
				}
			}
		}
		if hostRef > 0 {
			if err := p.relate(refID, hostRef, "corresponds_to", "directed", confidence, state, map[string]any{
				"on_premises_sync": device.OnPremisesSync,
				"join_type":        device.JoinType,
				"on_prem_sid":      device.OnPremisesSID,
			}); err != nil {
				return nil, err
			}
			if state != "candidate" {
				bindingKind := device.JoinType
				switch bindingKind {
				case "entra_hybrid", "entra_joined", "entra_registered":
				default:
					bindingKind = "unknown"
				}
				if _, err := p.tx.Exec(`
INSERT INTO host_directory_bindings(owner_scope_id, host_ref_id, binding_kind, target_key, cloud_tenant_ref_id,
                                    confidence, source_kind, source_ref, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$9)
ON CONFLICT (host_ref_id, binding_kind, target_key) DO UPDATE SET
    cloud_tenant_ref_id = EXCLUDED.cloud_tenant_ref_id,
    confidence = GREATEST(host_directory_bindings.confidence, EXCLUDED.confidence),
    last_seen = GREATEST(host_directory_bindings.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
					p.scopeID, hostRef, bindingKind, tenantID, tenantRef, confidence, p.sourceKind, p.sourceID, snap.StartedAt); err != nil {
					return nil, err
				}
				if _, err := p.tx.Exec(`
UPDATE intranet_hosts
SET join_state = CASE
        WHEN join_state = 'ad_domain' AND $2 IN ('entra_joined','entra_registered') THEN 'ad_domain'
        WHEN $2 IN ('entra_hybrid','entra_joined','entra_registered') THEN $2
        ELSE join_state
    END,
    updated_at = now()
WHERE ref_id = $1`, hostRef, bindingKind); err != nil {
					return nil, err
				}
			}
		}
		p.result.Counts["device"]++
	}

	if err := p.ingestEntraStructured(snap, tenantRef, identityRefs, appRefs, spRefs, deviceRefsByDeviceID, deviceRefsByObjectID); err != nil {
		return nil, err
	}
	if err := p.syncEntraFederationRelations(); err != nil {
		return nil, err
	}

	for _, deleted := range snap.Deleted {
		if err := p.markDeletedCloud(tenantID, deleted); err != nil {
			return nil, err
		}
		p.result.Deleted++
	}
	if snap.Complete {
		kinds := make([]string, 0, 4)
		if len(snap.FullResources) == 0 {
			if snap.Full {
				kinds = append(kinds, "aad_tenant", "identity_principal", "app_sp", "device")
			}
		} else {
			if snap.FullResources["devices"] {
				kinds = append(kinds, "device")
			}
			if snap.FullResources["users"] && snap.FullResources["groups"] && snap.FullResources["servicePrincipals"] {
				kinds = append(kinds, "identity_principal")
			}
			if snap.FullResources["applications"] && snap.FullResources["servicePrincipals"] {
				kinds = append(kinds, "app_sp")
			}
			if snap.FullResources["users"] && snap.FullResources["groups"] && snap.FullResources["servicePrincipals"] &&
				snap.FullResources["applications"] && snap.FullResources["devices"] {
				kinds = append(kinds, "aad_tenant")
			}
		}
		if len(kinds) == 0 {
			return p.finish()
		}
		stale, err := p.markUnseenStaleKinds(AssetPlaneCloud, kinds, snap.StartedAt)
		if err != nil {
			return nil, err
		}
		p.result.Stale = stale
	}
	return p.finish()
}

func (p *planeIngestTx) finish() (*AssetPlaneApplyResult, error) {
	if err := p.tx.Commit(); err != nil {
		return nil, err
	}
	return p.result, nil
}

func (p *planeIngestTx) markDeletedCloud(tenantID string, deleted assetplane.EntityRef) error {
	var query string
	var arg any
	switch deleted.Kind {
	case "identity_principal":
		query = `UPDATE cloud_identities SET status='deleted', updated_at=now()
WHERE owner_scope_id=$1 AND status <> 'deleted'
  AND cloud_tenant_ref_id=(SELECT ref_id FROM cloud_tenants WHERE owner_scope_id=$1 AND tenant_id=$2)
  AND object_id=$3`
		arg = deleted.Key
		_, err := p.tx.Exec(query, p.scopeID, tenantID, arg)
		return err
	case "app_sp":
		switch deleted.KeyKind {
		case "registration_id":
			_, err := p.tx.Exec(`UPDATE cloud_applications SET status='deleted', updated_at=now()
WHERE owner_scope_id=$1 AND cloud_tenant_ref_id=(SELECT ref_id FROM cloud_tenants WHERE owner_scope_id=$1 AND tenant_id=$2)
  AND registration_object_id=$3`, p.scopeID, tenantID, deleted.Key)
			return err
		case "service_principal_id":
			_, err := p.tx.Exec(`UPDATE cloud_applications SET status='deleted', updated_at=now()
WHERE owner_scope_id=$1 AND cloud_tenant_ref_id=(SELECT ref_id FROM cloud_tenants WHERE owner_scope_id=$1 AND tenant_id=$2)
  AND service_principal_id=$3`, p.scopeID, tenantID, deleted.Key)
			return err
		default:
			_, err := p.tx.Exec(`UPDATE cloud_applications SET status='deleted', updated_at=now()
WHERE owner_scope_id=$1 AND cloud_tenant_ref_id=(SELECT ref_id FROM cloud_tenants WHERE owner_scope_id=$1 AND tenant_id=$2)
  AND (app_id=$3 OR registration_object_id=$3 OR service_principal_id=$3)`, p.scopeID, tenantID, deleted.Key)
			return err
		}
	case "device":
		if deleted.KeyKind == "object_id" {
			_, err := p.tx.Exec(`UPDATE cloud_devices SET status='deleted', updated_at=now()
WHERE owner_scope_id=$1 AND cloud_tenant_ref_id=(SELECT ref_id FROM cloud_tenants WHERE owner_scope_id=$1 AND tenant_id=$2)
  AND (device_id=$3 OR extra->>'object_id'=$3)`, p.scopeID, tenantID, deleted.Key)
			return err
		}
		_, err := p.tx.Exec(`UPDATE cloud_devices SET status='deleted', updated_at=now()
WHERE owner_scope_id=$1 AND cloud_tenant_ref_id=(SELECT ref_id FROM cloud_tenants WHERE owner_scope_id=$1 AND tenant_id=$2)
  AND device_id=$3`, p.scopeID, tenantID, deleted.Key)
		return err
	default:
		return nil
	}
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
