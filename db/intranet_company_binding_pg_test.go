package db

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestIntranetAssetsRequireCompanyOwner(t *testing.T) {
	d, err := Open(scratchDSN(t, "intranet_company_binding"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	_, scopeA := networkScopeTestCompany(t, d, "Binding A", stamp)
	_, scopeB := networkScopeTestCompany(t, d, "Binding B", stamp)
	unassigned, err := store.ResolveOwnerScope("unassigned", 0, false)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.SaveSource(unassigned, AssetPlaneIntranet, 0, AssetPlaneSourceInput{SourceKind: "internal_scan"}); !errors.Is(err, ErrIntranetCompanyRequired) {
		t.Fatalf("unassigned intranet source error = %v, want ErrIntranetCompanyRequired", err)
	}
	if _, err := store.SaveNetworkScope(unassigned, 0, NetworkScopeInput{Name: "Shared LAN", CIDRs: []string{"10.0.0.0/24"}}); !errors.Is(err, ErrIntranetCompanyRequired) {
		t.Fatalf("unassigned network scope error = %v, want ErrIntranetCompanyRequired", err)
	}
	if _, err := newPlaneIngestTx(d, unassigned.ID, AssetPlaneIntranet, "ad_directory", 1, time.Now()); !errors.Is(err, ErrIntranetCompanyRequired) {
		t.Fatalf("unassigned intranet ingest error = %v, want ErrIntranetCompanyRequired", err)
	}

	sharedKey := fmt.Sprintf("same-host-%d", stamp)
	refA := assetPlaneTestRef(t, d, scopeA.ID, AssetPlaneIntranet, "host", sharedKey, "DC01")
	refB := assetPlaneTestRef(t, d, scopeB.ID, AssetPlaneIntranet, "host", sharedKey, "DC01")
	if refA == refB {
		t.Fatal("same hostname in different companies must use distinct asset refs")
	}
	for _, host := range []struct {
		refID   int64
		scopeID int64
	}{{refA, scopeA.ID}, {refB, scopeB.ID}} {
		if _, err := d.Exec(`
INSERT INTO intranet_hosts(ref_id, owner_scope_id, host_key, hostname, ip_addresses, join_state)
VALUES ($1,$2,$3,'DC01',$4::text[],'workgroup')`,
			host.refID, host.scopeID, sharedKey, marshalStringArray([]string{"10.0.0.5"})); err != nil {
			t.Fatalf("insert company host: %v", err)
		}
	}
	var hostCount int
	if err := d.QueryRow(`SELECT count(*) FROM intranet_hosts WHERE ip_addresses @> ARRAY['10.0.0.5']::text[] AND owner_scope_id IN ($1,$2)`,
		scopeA.ID, scopeB.ID).Scan(&hostCount); err != nil {
		t.Fatal(err)
	}
	if hostCount != 2 {
		t.Fatalf("same private IP across companies stored %d rows, want 2", hostCount)
	}

	if _, err := d.Exec(`
INSERT INTO asset_refs(owner_scope_id, plane, kind, ref_key, display_name)
VALUES ($1,'intranet','host',$2,'UNASSIGNED')`, unassigned.ID, "blocked-ref-"+sharedKey); err == nil || !strings.Contains(err.Error(), "assigned to a company") {
		t.Fatalf("direct unassigned intranet ref error = %v", err)
	}
	if _, err := d.Exec(`
INSERT INTO network_scopes(owner_scope_id, scope_key, name)
VALUES ($1,$2,'UNASSIGNED LAN')`, unassigned.ID, "blocked-scope-"+sharedKey); err == nil || !strings.Contains(err.Error(), "assigned to a company") {
		t.Fatalf("direct unassigned network scope error = %v", err)
	}
	if _, err := d.Exec(`
INSERT INTO intranet_hosts(ref_id, owner_scope_id, host_key, hostname, join_state)
VALUES ($1,$2,$3,'BLOCKED','workgroup')`, refA+100000, unassigned.ID, "blocked-"+sharedKey); err == nil || !strings.Contains(err.Error(), "assigned to a company") {
		t.Fatalf("direct unassigned intranet host error = %v", err)
	}
	if _, err := d.Exec(`
INSERT INTO asset_plane_sources(owner_scope_id, plane, source_kind, source_key, name)
VALUES ($1,'intranet','internal_scan',$2,'BLOCKED')`, unassigned.ID, "blocked-source-"+sharedKey); err == nil || !strings.Contains(err.Error(), "assigned to a company") {
		t.Fatalf("direct unassigned intranet source error = %v", err)
	}
	if _, err := d.Exec(`UPDATE asset_refs SET owner_scope_id=$1 WHERE id=$2`, unassigned.ID, refA); err == nil || !strings.Contains(err.Error(), "assigned to a company") {
		t.Fatalf("moving intranet ref to unassigned error = %v", err)
	}

	if _, err := d.Exec(`
INSERT INTO asset_observations(owner_scope_id, asset_ref_id, source_kind, source_id, method)
VALUES ($1,$2,'internal_scan',$3,'port-scan')`, scopeA.ID, refA, fmt.Sprintf("binding-%d", stamp)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
UPDATE asset_observations SET owner_scope_id=$1
WHERE asset_ref_id=$2 AND source_id=$3`, unassigned.ID, refA, fmt.Sprintf("binding-%d", stamp)); err == nil || !strings.Contains(err.Error(), "assigned to a company") {
		t.Fatalf("moving intranet observation to unassigned error = %v", err)
	}
	if _, err := d.Exec(`
INSERT INTO asset_observations(owner_scope_id, asset_ref_id, source_kind, source_id, method)
VALUES ($1,$2,'internal_scan',$3,'port-scan')`, unassigned.ID, refA, fmt.Sprintf("binding-u-%d", stamp)); err == nil || !strings.Contains(err.Error(), "assigned to a company") {
		t.Fatalf("direct unassigned intranet observation error = %v", err)
	}

	if _, err := store.ReassignOwner(AssetPlaneIntranet, scopeA, refA, unassigned, "tester"); !errors.Is(err, ErrIntranetCompanyRequired) {
		t.Fatalf("reassign intranet asset to unassigned error = %v, want ErrIntranetCompanyRequired", err)
	}
	scope, err := store.SaveNetworkScope(scopeA, 0, NetworkScopeInput{
		Name: fmt.Sprintf("Company LAN %d", stamp), CIDRs: []string{"10.1.0.0/24"}, Status: "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReassignNetworkScopeOwner(scopeA, scope.ID, unassigned, "tester"); !errors.Is(err, ErrIntranetCompanyRequired) {
		t.Fatalf("reassign network scope to unassigned error = %v, want ErrIntranetCompanyRequired", err)
	}
	cloudSource, err := store.SaveSource(unassigned, AssetPlaneCloud, 0, AssetPlaneSourceInput{
		SourceKind: "entra_directory", SourceKey: fmt.Sprintf("cloud-unassigned-%d", stamp),
		Name: "Unassigned cloud test", Config: map[string]any{
			"tenant_id": "00000000-0000-0000-0000-000000000001", "client_id": "00000000-0000-0000-0000-000000000002",
		},
		Credentials: map[string]string{"client_secret": "test-secret"},
	})
	if err != nil || cloudSource == nil || cloudSource.OwnerScopeID != unassigned.ID {
		t.Fatalf("unassigned cloud source should remain allowed: source=%+v err=%v", cloudSource, err)
	}
	var ownerID int64
	if err := d.QueryRow(`SELECT owner_scope_id FROM intranet_hosts WHERE ref_id=$1`, refB).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if ownerID != scopeB.ID {
		t.Fatalf("company B host owner = %d, want %d", ownerID, scopeB.ID)
	}
}
