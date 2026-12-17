package db

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/scan"
)

func networkScopeTestHost(
	t *testing.T,
	d *DB,
	ownerScopeID, networkScopeID int64,
	hostKey, ip string,
) int64 {
	t.Helper()
	refID := assetPlaneTestRef(t, d, ownerScopeID, AssetPlaneIntranet, "host", hostKey, hostKey)
	if _, err := d.Exec(`
INSERT INTO intranet_hosts(ref_id, owner_scope_id, network_scope_id, host_key, hostname, ip_addresses, join_state)
VALUES ($1,$2,$3,$4,$4,$5::text[],'workgroup')`,
		refID, ownerScopeID, networkScopeID, hostKey, marshalStringArray([]string{ip})); err != nil {
		t.Fatalf("insert host %s: %v", hostKey, err)
	}
	if _, err := d.Exec(`
INSERT INTO intranet_host_addresses(owner_scope_id, host_ref_id, network_scope_id, ip_address, mac_address)
VALUES ($1,$2,$3,$4::inet,'00:11:22:33:44:55')`,
		ownerScopeID, refID, networkScopeID, ip); err != nil {
		t.Fatalf("insert host address %s: %v", hostKey, err)
	}
	return refID
}

func networkScopeTestCompany(t *testing.T, d *DB, label string, stamp int64) (int64, AssetOwnerScope) {
	t.Helper()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("%s %d", label, stamp), "")
	if err != nil {
		t.Fatalf("create company: %v", err)
	}
	scope, err := d.AssetPlanes().ResolveOwnerScope("", companyID, false)
	if err != nil {
		t.Fatalf("resolve company scope: %v", err)
	}
	return companyID, scope
}

func TestReassignOwnerMigratesNetworkScopeOwnership(t *testing.T) {
	d, err := Open(scratchDSN(t, "network_scope_reassign_owner"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	_, sourceScope := networkScopeTestCompany(t, d, "Scope Source", stamp)
	_, companyScope := networkScopeTestCompany(t, d, "Scope Reassign", stamp)
	shared, err := store.SaveNetworkScope(sourceScope, 0, NetworkScopeInput{
		Name:      fmt.Sprintf("Shared LAN %d", stamp),
		ScopeKind: "manual",
		CIDRs:     []string{"10.40.0.0/24"},
		Status:    "active",
	})
	if err != nil {
		t.Fatalf("create shared network scope: %v", err)
	}
	hostA := networkScopeTestHost(t, d, sourceScope.ID, shared.ID, fmt.Sprintf("host-a-%d", stamp), "10.40.0.10")
	hostB := networkScopeTestHost(t, d, sourceScope.ID, shared.ID, fmt.Sprintf("host-b-%d", stamp), "10.40.0.11")

	if _, err := store.ReassignOwner(AssetPlaneIntranet, sourceScope, hostA, companyScope, "tester"); err != nil {
		t.Fatalf("reassign host A: %v", err)
	}
	var aScopeID, bScopeID int64
	if err := d.QueryRow(`SELECT network_scope_id FROM intranet_hosts WHERE ref_id=$1`, hostA).Scan(&aScopeID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT network_scope_id FROM intranet_hosts WHERE ref_id=$1`, hostB).Scan(&bScopeID); err != nil {
		t.Fatal(err)
	}
	if aScopeID == shared.ID {
		t.Fatalf("host A kept source-only scope %d while another host still uses it", shared.ID)
	}
	if bScopeID != shared.ID {
		t.Fatalf("host B scope = %d, want original %d", bScopeID, shared.ID)
	}
	var targetOwner, sourceOwner int64
	var targetCIDRs, sourceStatus string
	if err := d.QueryRow(`
SELECT owner_scope_id, COALESCE(array_to_json(cidrs)::text, '[]')
FROM network_scopes WHERE id=$1`, aScopeID).Scan(&targetOwner, &targetCIDRs); err != nil {
		t.Fatal(err)
	}
	if targetOwner != companyScope.ID {
		t.Fatalf("migrated scope owner = %d, want %d", targetOwner, companyScope.ID)
	}
	cidrs := decodeJSONStringArray(targetCIDRs)
	if !sameNetworkCIDRs(cidrs, []string{"10.40.0.0/24"}) {
		t.Fatalf("migrated scope cidrs = %v", cidrs)
	}
	if err := d.QueryRow(`SELECT owner_scope_id, status FROM network_scopes WHERE id=$1`, shared.ID).Scan(&sourceOwner, &sourceStatus); err != nil {
		t.Fatal(err)
	}
	if sourceOwner != sourceScope.ID || sourceStatus == "archived" {
		t.Fatalf("shared source scope owner=%d status=%s, want active under source company", sourceOwner, sourceStatus)
	}
	var addressScopeID int64
	if err := d.QueryRow(`SELECT network_scope_id FROM intranet_host_addresses WHERE host_ref_id=$1`, hostA).Scan(&addressScopeID); err != nil {
		t.Fatal(err)
	}
	if addressScopeID != aScopeID {
		t.Fatalf("host A address scope = %d, want %d", addressScopeID, aScopeID)
	}

	if _, err := store.ReassignOwner(AssetPlaneIntranet, sourceScope, hostB, companyScope, "tester"); err != nil {
		t.Fatalf("reassign host B: %v", err)
	}
	if err := d.QueryRow(`SELECT network_scope_id FROM intranet_hosts WHERE ref_id=$1`, hostB).Scan(&bScopeID); err != nil {
		t.Fatal(err)
	}
	if bScopeID != aScopeID {
		t.Fatalf("host B scope = %d, want reused target scope %d", bScopeID, aScopeID)
	}
	if err := d.QueryRow(`SELECT status FROM network_scopes WHERE id=$1`, shared.ID).Scan(&sourceStatus); err != nil {
		t.Fatal(err)
	}
	if sourceStatus != "archived" {
		t.Fatalf("source scope status = %s, want archived after final host moved", sourceStatus)
	}
	targetScopes, err := store.ListNetworkScopes(companyScope, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(targetScopes) != 1 || targetScopes[0].ID != aScopeID {
		t.Fatalf("target scopes = %+v, want single scope %d", targetScopes, aScopeID)
	}
	sourceScopes, err := store.ListNetworkScopes(sourceScope, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(sourceScopes) != 0 {
		t.Fatalf("source company active scopes = %+v, want none", sourceScopes)
	}
}

func TestReassignOwnerTransfersUnusedNetworkScope(t *testing.T) {
	d, err := Open(scratchDSN(t, "network_scope_transfer_unused"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	_, sourceScope := networkScopeTestCompany(t, d, "Unused Source", stamp)
	_, companyScope := networkScopeTestCompany(t, d, "Unused Transfer", stamp)
	scope, err := store.SaveNetworkScope(sourceScope, 0, NetworkScopeInput{
		Name:      fmt.Sprintf("Solo LAN %d", stamp),
		ScopeKind: "manual",
		CIDRs:     []string{"10.41.0.0/24"},
		Status:    "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	host := networkScopeTestHost(t, d, sourceScope.ID, scope.ID, fmt.Sprintf("host-solo-%d", stamp), "10.41.0.5")
	if _, err := store.ReassignOwner(AssetPlaneIntranet, sourceScope, host, companyScope, "tester"); err != nil {
		t.Fatalf("reassign host: %v", err)
	}
	var hostScopeID, ownerID int64
	if err := d.QueryRow(`SELECT network_scope_id, owner_scope_id FROM intranet_hosts WHERE ref_id=$1`, host).Scan(&hostScopeID, &ownerID); err != nil {
		t.Fatal(err)
	}
	if hostScopeID != scope.ID || ownerID != companyScope.ID {
		t.Fatalf("host scope=%d owner=%d, want original scope %d under target %d", hostScopeID, ownerID, scope.ID, companyScope.ID)
	}
	if err := d.QueryRow(`SELECT owner_scope_id FROM network_scopes WHERE id=$1`, scope.ID).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if ownerID != companyScope.ID {
		t.Fatalf("scope owner = %d, want transferred target %d", ownerID, companyScope.ID)
	}
	var audits int
	if err := d.QueryRow(`
SELECT count(*) FROM asset_scope_audit
WHERE action='network_scope_reassign' AND from_owner_scope_id=$1 AND to_owner_scope_id=$2`,
		sourceScope.ID, companyScope.ID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("network scope reassign audits = %d, want 1", audits)
	}
}

func TestReassignNetworkScopeOwnerMovesHostsAndPreservesHistory(t *testing.T) {
	d, err := Open(scratchDSN(t, "network_scope_manual_reassign"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	_, sourceScope := networkScopeTestCompany(t, d, "Manual Scope Source", stamp)
	_, companyScope := networkScopeTestCompany(t, d, "Manual Scope Move", stamp)
	scope, err := store.SaveNetworkScope(sourceScope, 0, NetworkScopeInput{
		Name:      fmt.Sprintf("History LAN %d", stamp),
		ScopeKind: "manual",
		CIDRs:     []string{"10.42.0.0/24"},
		Status:    "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	hostA := networkScopeTestHost(t, d, sourceScope.ID, scope.ID, fmt.Sprintf("move-a-%d", stamp), "10.42.0.10")
	hostB := networkScopeTestHost(t, d, sourceScope.ID, scope.ID, fmt.Sprintf("move-b-%d", stamp), "10.42.0.11")
	var jobID int64
	if err := d.QueryRow(`
INSERT INTO scan_jobs(name, status, asset_plane, network_scope_id)
VALUES ($1, 'completed', 'intranet', $2)
RETURNING id`, fmt.Sprintf("history job %d", stamp), scope.ID).Scan(&jobID); err != nil {
		t.Fatalf("insert historical job: %v", err)
	}

	reassigned, err := store.ReassignNetworkScopeOwner(sourceScope, scope.ID, companyScope, "tester")
	if err != nil {
		t.Fatalf("reassign network scope: %v", err)
	}
	if reassigned.ID == scope.ID {
		t.Fatalf("scope with historical job should be cloned, not transferred in place")
	}
	var ownerID int64
	if err := d.QueryRow(`SELECT owner_scope_id FROM network_scopes WHERE id=$1`, reassigned.ID).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if ownerID != companyScope.ID {
		t.Fatalf("new scope owner = %d, want %d", ownerID, companyScope.ID)
	}
	for _, hostRef := range []int64{hostA, hostB} {
		var hostOwner, taskScope, addressOwner, addressScope int64
		if err := d.QueryRow(`
SELECT owner_scope_id, network_scope_id FROM intranet_hosts WHERE ref_id=$1`, hostRef).
			Scan(&hostOwner, &taskScope); err != nil {
			t.Fatal(err)
		}
		if hostOwner != companyScope.ID || taskScope != reassigned.ID {
			t.Fatalf("host %d owner=%d scope=%d, want owner=%d scope=%d", hostRef, hostOwner, taskScope, companyScope.ID, reassigned.ID)
		}
		if err := d.QueryRow(`
SELECT owner_scope_id, network_scope_id FROM intranet_host_addresses WHERE host_ref_id=$1`, hostRef).
			Scan(&addressOwner, &addressScope); err != nil {
			t.Fatal(err)
		}
		if addressOwner != companyScope.ID || addressScope != reassigned.ID {
			t.Fatalf("address %d owner=%d scope=%d, want owner=%d scope=%d", hostRef, addressOwner, addressScope, companyScope.ID, reassigned.ID)
		}
	}
	var oldStatus string
	var jobScopeID int64
	if err := d.QueryRow(`SELECT status FROM network_scopes WHERE id=$1`, scope.ID).Scan(&oldStatus); err != nil {
		t.Fatal(err)
	}
	if oldStatus != "archived" {
		t.Fatalf("source scope status = %s, want archived", oldStatus)
	}
	if err := d.QueryRow(`SELECT network_scope_id FROM scan_jobs WHERE id=$1`, jobID).Scan(&jobScopeID); err != nil {
		t.Fatal(err)
	}
	if jobScopeID != scope.ID {
		t.Fatalf("historical job scope = %d, want original %d", jobScopeID, scope.ID)
	}
	var scopeAudits, hostAudits int
	if err := d.QueryRow(`
SELECT count(*) FROM asset_scope_audit
WHERE action='network_scope_copy' AND from_owner_scope_id=$1 AND to_owner_scope_id=$2`,
		sourceScope.ID, companyScope.ID).Scan(&scopeAudits); err != nil {
		t.Fatal(err)
	}
	if scopeAudits != 1 {
		t.Fatalf("scope copy audits = %d, want 1", scopeAudits)
	}
	if err := d.QueryRow(`
SELECT count(*) FROM asset_scope_audit
WHERE action='reassign' AND from_owner_scope_id=$1 AND to_owner_scope_id=$2 AND entity_ref_id IN ($3,$4)`,
		sourceScope.ID, companyScope.ID, hostA, hostB).Scan(&hostAudits); err != nil {
		t.Fatal(err)
	}
	if hostAudits != 2 {
		t.Fatalf("host reassign audits = %d, want 2", hostAudits)
	}

	// Active jobs must block changing scope ownership.
	activeScope, err := store.SaveNetworkScope(sourceScope, 0, NetworkScopeInput{
		Name:      fmt.Sprintf("Active LAN %d", stamp),
		ScopeKind: "manual",
		CIDRs:     []string{"10.43.0.0/24"},
		Status:    "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	activeHost := networkScopeTestHost(t, d, sourceScope.ID, activeScope.ID, fmt.Sprintf("active-host-%d", stamp), "10.43.0.5")
	if _, err := d.Exec(`
INSERT INTO scan_jobs(name, status, asset_plane, network_scope_id)
VALUES ($1, 'running', 'intranet', $2)`, fmt.Sprintf("active job %d", stamp), activeScope.ID); err != nil {
		t.Fatalf("insert active job: %v", err)
	}
	if _, err := store.ReassignNetworkScopeOwner(sourceScope, activeScope.ID, companyScope, "tester"); !errors.Is(err, ErrAssetPlaneOwnerConflict) {
		t.Fatalf("active job reassign error = %v, want ErrAssetPlaneOwnerConflict", err)
	}
	var activeOwner int64
	if err := d.QueryRow(`SELECT owner_scope_id FROM intranet_hosts WHERE ref_id=$1`, activeHost).Scan(&activeOwner); err != nil {
		t.Fatal(err)
	}
	if activeOwner != sourceScope.ID {
		t.Fatalf("active job conflict changed host owner to %d", activeOwner)
	}
}

func TestReassignNetworkScopeOwnerMergesEquivalentTargetScope(t *testing.T) {
	d, err := Open(scratchDSN(t, "network_scope_merge_equivalent"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	_, sourceScope := networkScopeTestCompany(t, d, "Equivalent Source", stamp)
	_, companyScope := networkScopeTestCompany(t, d, "Equivalent Merge", stamp)
	source, err := store.SaveNetworkScope(sourceScope, 0, NetworkScopeInput{
		Name:      fmt.Sprintf("Source LAN %d", stamp),
		ScopeKind: "manual",
		CIDRs:     []string{"10.44.0.0/24"},
		Status:    "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	target, err := store.SaveNetworkScope(companyScope, 0, NetworkScopeInput{
		Name:      fmt.Sprintf("Target LAN %d", stamp),
		ScopeKind: "manual",
		CIDRs:     []string{"10.44.0.0/24"},
		Status:    "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	host := networkScopeTestHost(t, d, sourceScope.ID, source.ID, fmt.Sprintf("merge-host-%d", stamp), "10.44.0.20")

	reassigned, err := store.ReassignNetworkScopeOwner(sourceScope, source.ID, companyScope, "tester")
	if err != nil {
		t.Fatalf("reassign network scope: %v", err)
	}
	if reassigned.ID != target.ID {
		t.Fatalf("reassigned scope = %d, want merged target %d", reassigned.ID, target.ID)
	}
	var hostOwner, hostScope int64
	if err := d.QueryRow(`
SELECT owner_scope_id, network_scope_id FROM intranet_hosts WHERE ref_id=$1`, host).
		Scan(&hostOwner, &hostScope); err != nil {
		t.Fatal(err)
	}
	if hostOwner != companyScope.ID || hostScope != target.ID {
		t.Fatalf("host owner=%d scope=%d, want owner=%d scope=%d", hostOwner, hostScope, companyScope.ID, target.ID)
	}
	var sourceStatus string
	if err := d.QueryRow(`SELECT status FROM network_scopes WHERE id=$1`, source.ID).Scan(&sourceStatus); err != nil {
		t.Fatal(err)
	}
	if sourceStatus != "archived" {
		t.Fatalf("source status = %s, want archived", sourceStatus)
	}
	var mergeAudits int
	if err := d.QueryRow(`
SELECT count(*) FROM asset_scope_audit
WHERE action='network_scope_merge' AND from_owner_scope_id=$1 AND to_owner_scope_id=$2`,
		sourceScope.ID, companyScope.ID).Scan(&mergeAudits); err != nil {
		t.Fatal(err)
	}
	if mergeAudits != 1 {
		t.Fatalf("merge audits = %d, want 1", mergeAudits)
	}
}

func TestReassignNetworkScopeOwnerIgnoresDeletedSchedule(t *testing.T) {
	d, err := Open(scratchDSN(t, "network_scope_deleted_schedule"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	_, sourceScope := networkScopeTestCompany(t, d, "Deleted Schedule Source", stamp)
	_, companyScope := networkScopeTestCompany(t, d, "Deleted Schedule", stamp)
	scope, err := store.SaveNetworkScope(sourceScope, 0, NetworkScopeInput{
		Name:      fmt.Sprintf("Released LAN %d", stamp),
		ScopeKind: "manual",
		CIDRs:     []string{"10.45.0.0/24"},
		Status:    "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	var profileID, scheduleID int64
	if err := d.QueryRow(`
INSERT INTO scan_profiles(name, description, definition)
VALUES ($1, 'test', '{"stages":[]}'::jsonb)
RETURNING id`, fmt.Sprintf("scope-deleted-schedule-%d", stamp)).Scan(&profileID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`
INSERT INTO scan_schedules(name, profile_id, company_id, scope, cron_expr, timezone,
                          enabled, asset_plane, network_scope_id, deleted_at)
VALUES ($1,$2,NULL,'{}'::jsonb,'0 * * * *','UTC',false,'intranet',$3,now())
RETURNING id`, fmt.Sprintf("deleted schedule %d", stamp), profileID, scope.ID).Scan(&scheduleID); err != nil {
		t.Fatal(err)
	}
	reassigned, err := store.ReassignNetworkScopeOwner(sourceScope, scope.ID, companyScope, "tester")
	if err != nil {
		t.Fatalf("deleted schedule should not block reassign: %v", err)
	}
	if reassigned.ID != scope.ID {
		t.Fatalf("reassigned scope = %d, want transferred source scope %d", reassigned.ID, scope.ID)
	}
	var ownerID int64
	if err := d.QueryRow(`SELECT owner_scope_id FROM network_scopes WHERE id=$1`, scope.ID).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if ownerID != companyScope.ID {
		t.Fatalf("scope owner = %d, want %d", ownerID, companyScope.ID)
	}
}

func TestScanNetworkScopeAutoCreateAndDedupe(t *testing.T) {
	d, err := Open(scratchDSN(t, "network_scope_scan_dedupe"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	stamp := time.Now().UnixNano()
	companyID, companyScope := networkScopeTestCompany(t, d, "Scan Scope", stamp)
	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck
	companyOwner, err := ensureScanOwnerScopeTx(tx, companyID)
	if err != nil {
		t.Fatal(err)
	}
	if companyOwner != companyScope.ID {
		t.Fatalf("company owner = %d, want %d", companyOwner, companyScope.ID)
	}
	firstID, err := ensureScanNetworkScopeTx(tx, companyOwner, 9001, "scan one", scan.Scope{
		CIDRs: []string{"10.70.0.99/24"},
	})
	if err != nil {
		t.Fatalf("ensure first scan scope: %v", err)
	}
	secondID, err := ensureScanNetworkScopeTx(tx, companyOwner, 9002, "scan two", scan.Scope{
		IPs: []string{"10.70.0.77"},
	})
	if err != nil {
		t.Fatalf("ensure second scan scope: %v", err)
	}
	if secondID != firstID {
		t.Fatalf("same CIDR produced duplicate scopes %d and %d", firstID, secondID)
	}
	resolvedID, err := resolveNetworkScopeTx(tx, companyOwner, "10.70.0.21", "internal_scan", "scan_job:9003", "")
	if err != nil {
		t.Fatal(err)
	}
	if resolvedID != firstID {
		t.Fatalf("resolveNetworkScopeTx = %d, want %d", resolvedID, firstID)
	}
	jobScopeID := firstID
	observationScopeID, err := resolveScanObservationNetworkScopeTx(tx, companyOwner, 9003, &jobScopeID, "10.70.0.22")
	if err != nil {
		t.Fatal(err)
	}
	if observationScopeID != firstID {
		t.Fatalf("observation scope = %d, want %d", observationScopeID, firstID)
	}
	var key, scopeKind, status, sourceKind string
	var cidrsRaw string
	var provisional bool
	if err := tx.QueryRow(`
SELECT scope_key, scope_kind, status, source_kind, provisional, COALESCE(array_to_json(cidrs)::text, '[]')
FROM network_scopes WHERE id=$1`, firstID).
		Scan(&key, &scopeKind, &status, &sourceKind, &provisional, &cidrsRaw); err != nil {
		t.Fatal(err)
	}
	if key != "provisional:10.70.0.0/24" || scopeKind != "scan_source" || status != "needs_confirmation" ||
		sourceKind != "internal_scan" || !provisional {
		t.Fatalf("unexpected auto scope: key=%s kind=%s status=%s source=%s provisional=%v cidrs=%s",
			key, scopeKind, status, sourceKind, provisional, cidrsRaw)
	}
	if cidrs := decodeJSONStringArray(cidrsRaw); !sameNetworkCIDRs(cidrs, []string{"10.70.0.0/24"}) {
		t.Fatalf("auto scope cidrs = %v, want normalized 10.70.0.0/24", cidrs)
	}
	var scopeCount int
	if err := tx.QueryRow(`
SELECT count(*) FROM network_scopes
WHERE owner_scope_id=$1 AND cidrs @> ARRAY['10.70.0.0/24']::text[]`, companyOwner).Scan(&scopeCount); err != nil {
		t.Fatal(err)
	}
	if scopeCount != 1 {
		t.Fatalf("company duplicate scope count = %d, want 1", scopeCount)
	}

	if _, err := ensureScanOwnerScopeTx(tx, 0); !errors.Is(err, ErrIntranetCompanyRequired) {
		t.Fatalf("unassigned intranet scan owner error = %v, want ErrIntranetCompanyRequired", err)
	}

	placeholderID, err := ensureScanNetworkScopeTx(tx, companyOwner, 9006, "domain-only", scan.Scope{
		RootDomains: []string{"corp.example"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resolvedFromPlaceholder, err := resolveScanObservationNetworkScopeTx(
		tx, companyOwner, 9006, &placeholderID, "10.71.1.5",
	)
	if err != nil {
		t.Fatal(err)
	}
	if resolvedFromPlaceholder == placeholderID {
		t.Fatalf("IP observation was attached to empty-CIDR placeholder scope %d", placeholderID)
	}
	var resolvedCIDRs string
	if err := tx.QueryRow(`
SELECT COALESCE(array_to_json(cidrs)::text, '[]') FROM network_scopes WHERE id=$1`,
		resolvedFromPlaceholder).Scan(&resolvedCIDRs); err != nil {
		t.Fatal(err)
	}
	if cidrs := decodeJSONStringArray(resolvedCIDRs); !sameNetworkCIDRs(cidrs, []string{"10.71.1.0/24"}) {
		t.Fatalf("placeholder fallback scope cidrs = %v, want 10.71.1.0/24", cidrs)
	}
}

func TestScanNetworkScopeAutoCreateRevivesArchived(t *testing.T) {
	d, err := Open(scratchDSN(t, "network_scope_revive_archived"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	stamp := time.Now().UnixNano()
	companyID, _ := networkScopeTestCompany(t, d, "Archived Scan Scope", stamp)
	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck
	companyOwner, err := ensureScanOwnerScopeTx(tx, companyID)
	if err != nil {
		t.Fatal(err)
	}
	var archivedID int64
	if err := tx.QueryRow(`
INSERT INTO network_scopes(owner_scope_id, scope_key, name, scope_kind, cidrs, provisional, status,
                           source_kind, source_ref)
VALUES ($1,'provisional:10.72.0.0/24','archived scan scope','scan_source',
        ARRAY['10.72.0.0/24']::text[],true,'archived','internal_scan','scan_job:1')
RETURNING id`, companyOwner).Scan(&archivedID); err != nil {
		t.Fatal(err)
	}
	reusedID, err := ensureScanNetworkScopeTx(tx, companyOwner, 9007, "rescan", scan.Scope{
		IPs: []string{"10.72.0.42"},
	})
	if err != nil {
		t.Fatalf("ensure scan scope after archive: %v", err)
	}
	if reusedID != archivedID {
		t.Fatalf("reused scope = %d, want archived scope %d", reusedID, archivedID)
	}
	var status, sourceRef string
	var provisional bool
	if err := tx.QueryRow(`
SELECT status, provisional, source_ref FROM network_scopes WHERE id=$1`, reusedID).
		Scan(&status, &provisional, &sourceRef); err != nil {
		t.Fatal(err)
	}
	if status != "needs_confirmation" || !provisional || sourceRef != "scan_job:9007" {
		t.Fatalf("revived scope status=%s provisional=%v source_ref=%s", status, provisional, sourceRef)
	}
}
