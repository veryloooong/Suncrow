package db

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/assetplane"
)

func TestAssetPlaneDetailStructuredSections(t *testing.T) {
	d, err := Open(scratchDSN(t, "asset_structured_detail"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Structured Detail %d", time.Now().UnixNano()), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Companies().DeleteCompanyWithAssets(companyID, true) })
	scope, err := store.ResolveOwnerScope("", companyID, false)
	if err != nil {
		t.Fatal(err)
	}

	forestRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "ad_forest", "forest-structured", "lab.test")
	if _, err := d.Exec(`
INSERT INTO ad_forests(ref_id, owner_scope_id, forest_key, root_domain, name)
VALUES ($1,$2,'forest-structured','lab.test','LAB')`, forestRef, scope.ID); err != nil {
		t.Fatal(err)
	}
	domainRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "ad_domain", "lab.test", "LAB.TEST")
	if _, err := d.Exec(`
INSERT INTO ad_domains(ref_id, owner_scope_id, forest_ref_id, domain_key, fqdn, netbios)
VALUES ($1,$2,$3,'lab.test','LAB.TEST','LAB')`, domainRef, scope.ID, forestRef); err != nil {
		t.Fatal(err)
	}
	hostRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "host", "host-dc-1", "dc01.lab.test")
	if _, err := d.Exec(`
INSERT INTO intranet_hosts(ref_id, owner_scope_id, host_key, hostname, fqdn, join_state)
VALUES ($1,$2,'host-dc-1','dc01','dc01.lab.test','ad_domain')`, hostRef, scope.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := d.Exec(`
INSERT INTO ad_acl_entries(owner_scope_id, domain_ref_id, object_ref_id, trustee_ref_id, object_dn, object_name,
                           trustee_sid, trustee_name, access_type, access_mask, rights, inherited, status)
VALUES
    ($1,$2,NULL,NULL,'DC=lab,DC=test','LAB.TEST','S-1-5-21-1-2-3-512','Domain Admins','allow',268435456,ARRAY['GenericAll'],false,'active'),
    ($1,$2,$3,NULL,'CN=DC01,DC=lab,DC=test','DC01','S-1-5-21-1-2-3-1001','Alice','allow',131072,ARRAY['WriteDACL'],false,'active'),
    ($1,$2,NULL,$3,'CN=DC01,DC=lab,DC=test','DC01','S-1-5-21-1-2-3-1002','Bob','deny',32,ARRAY['WriteProperty'],true,'active'),
    ($1,$2,$3,NULL,'CN=DC01,DC=lab,DC=test','DC01','S-1-5-21-1-2-3-1003','Deleted','allow',1,ARRAY['CreateChild'],false,'deleted')`,
		scope.ID, domainRef, hostRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO adcs_authorities(owner_scope_id, domain_ref_id, authority_key, name, dns_host_name, certificate_templates)
VALUES ($1,$2,'lab-ca','LAB-CA','ca.lab.test',ARRAY['User']);`, scope.ID, domainRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO adcs_templates(owner_scope_id, domain_ref_id, template_key, name, display_name, indicators)
VALUES ($1,$2,'user-template','User','User',ARRAY['auto_enrollment']);`, scope.ID, domainRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO ad_ous(owner_scope_id, domain_ref_id, ou_key, name, dn, linked_gpo_dns)
VALUES ($1,$2,'ou-dc','Domain Controllers','OU=Domain Controllers,DC=lab,DC=test',ARRAY['CN=Default,CN=Policies,CN=System,DC=lab,DC=test']);`,
		scope.ID, domainRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO ad_gpos(owner_scope_id, domain_ref_id, gpo_key, display_name, dn, version)
VALUES ($1,$2,'gpo-default','Default Domain Policy','CN=Default,CN=Policies,CN=System,DC=lab,DC=test',1);`,
		scope.ID, domainRef); err != nil {
		t.Fatal(err)
	}

	domainDetail, err := store.Detail(AssetPlaneIntranet, scope, domainRef)
	if err != nil {
		t.Fatalf("domain detail: %v", err)
	}
	s := domainDetail.Structured
	if s == nil || len(s.ACLs) != 3 || len(s.ADCSAuthorities) != 1 || len(s.ADCSTemplates) != 1 ||
		len(s.OUs) != 1 || len(s.GPOs) != 1 {
		t.Fatalf("domain structured detail = %+v", s)
	}
	hostDetail, err := store.Detail(AssetPlaneIntranet, scope, hostRef)
	if err != nil {
		t.Fatalf("host detail: %v", err)
	}
	if hostDetail.Structured == nil || len(hostDetail.Structured.ACLs) != 2 {
		t.Fatalf("host structured detail = %+v", hostDetail.Structured)
	}

	tenantRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneCloud, "aad_tenant", "tenant-detail", "Detail Tenant")
	if _, err := d.Exec(`
INSERT INTO cloud_tenants(ref_id, owner_scope_id, tenant_id, display_name, sync_status)
VALUES ($1,$2,'tenant-detail','Detail Tenant','ready')`, tenantRef, scope.ID); err != nil {
		t.Fatal(err)
	}
	identityRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneCloud, "identity_principal", "tenant-detail:user-1", "alice@detail.test")
	if _, err := d.Exec(`
INSERT INTO cloud_identities(ref_id, owner_scope_id, cloud_tenant_ref_id, object_id, identity_kind, display_name)
VALUES ($1,$2,$3,'user-1','user','Alice')`, identityRef, scope.ID, tenantRef); err != nil {
		t.Fatal(err)
	}
	appRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneCloud, "app_sp", "tenant-detail:app-1", "Detail App")
	if _, err := d.Exec(`
INSERT INTO cloud_applications(ref_id, owner_scope_id, cloud_tenant_ref_id, app_id, display_name)
VALUES ($1,$2,$3,'app-1','Detail App')`, appRef, scope.ID, tenantRef); err != nil {
		t.Fatal(err)
	}
	deviceRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneCloud, "device", "tenant-detail:device-1", "DETAIL-PC")
	if _, err := d.Exec(`
INSERT INTO cloud_devices(ref_id, owner_scope_id, cloud_tenant_ref_id, device_id, display_name)
VALUES ($1,$2,$3,'device-1','DETAIL-PC')`, deviceRef, scope.ID, tenantRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO cloud_pim_assignments(owner_scope_id, cloud_tenant_ref_id, principal_ref_id, principal_object_id,
                                  principal_display, role_definition_id, role_name, assignment_type, scope)
VALUES ($1,$2,$3,'user-1','Alice','role-ga','Global Administrator','eligible','/')`,
		scope.ID, tenantRef, identityRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO cloud_conditional_access_policies(owner_scope_id, cloud_tenant_ref_id, policy_id, display_name, state)
VALUES ($1,$2,'ca-1','Require MFA','enabled')`, scope.ID, tenantRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO cloud_rbac_assignments(owner_scope_id, cloud_tenant_ref_id, assignment_key, principal_ref_id,
                                   principal_object_id, role_name, scope)
VALUES ($1,$2,'rbac-1',$3,'user-1','Contributor','/subscriptions/sub-1')`,
		scope.ID, tenantRef, identityRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO cloud_app_permission_grants(owner_scope_id, cloud_tenant_ref_id, app_ref_id, grant_key, grant_kind,
                                        resource_id, permission)
VALUES ($1,$2,$3,'grant-1','application','res-1','User.Read.All')`,
		scope.ID, tenantRef, appRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO cloud_federation_configs(owner_scope_id, cloud_tenant_ref_id, config_kind, identifier, display_name)
VALUES ($1,$2,'domain_auth','detail.test','detail.test')`, scope.ID, tenantRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO cloud_external_tenants(owner_scope_id, cloud_tenant_ref_id, external_tenant_id, display_name, status)
VALUES ($1,$2,'ext-1','Partner','active'), ($1,$2,'ext-2','Deleted Partner','deleted')`, scope.ID, tenantRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO cloud_intune_records(owner_scope_id, cloud_tenant_ref_id, device_ref_id, managed_device_id, device_name)
VALUES ($1,$2,$3,'managed-1','DETAIL-PC')`, scope.ID, tenantRef, deviceRef); err != nil {
		t.Fatal(err)
	}

	tenantDetail, err := store.Detail(AssetPlaneCloud, scope, tenantRef)
	if err != nil {
		t.Fatalf("tenant detail: %v", err)
	}
	cs := tenantDetail.Structured
	if cs == nil || len(cs.PIMAssignments) != 1 || len(cs.ConditionalAccessPolicies) != 1 ||
		len(cs.RBACAssignments) != 1 || len(cs.AppPermissionGrants) != 1 ||
		len(cs.FederationConfigs) != 1 || len(cs.ExternalTenants) != 1 || len(cs.IntuneRecords) != 1 {
		t.Fatalf("tenant structured detail = %+v", cs)
	}
	identityDetail, err := store.Detail(AssetPlaneCloud, scope, identityRef)
	if err != nil || identityDetail.Structured == nil ||
		len(identityDetail.Structured.PIMAssignments) != 1 || len(identityDetail.Structured.RBACAssignments) != 1 {
		t.Fatalf("identity structured detail = %+v err=%v", identityDetail, err)
	}
	appDetail, err := store.Detail(AssetPlaneCloud, scope, appRef)
	if err != nil || appDetail.Structured == nil || len(appDetail.Structured.AppPermissionGrants) != 1 {
		t.Fatalf("app structured detail = %+v err=%v", appDetail, err)
	}
	deviceDetail, err := store.Detail(AssetPlaneCloud, scope, deviceRef)
	if err != nil || deviceDetail.Structured == nil || len(deviceDetail.Structured.IntuneRecords) != 1 {
		t.Fatalf("device structured detail = %+v err=%v", deviceDetail, err)
	}
}

func TestEntraStructuredStaleHonorsIncrementalResources(t *testing.T) {
	d, err := Open(scratchDSN(t, "entra_structured_stale"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Structured Stale %d", time.Now().UnixNano()), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Companies().DeleteCompanyWithAssets(companyID, true) })
	scope, err := store.ResolveOwnerScope("", companyID, false)
	if err != nil {
		t.Fatal(err)
	}
	src := assetplane.SourceRuntime{ID: 42}
	t0 := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	allFull := map[string]bool{
		"users": true, "groups": true, "servicePrincipals": true, "applications": true, "devices": true,
	}
	capabilities := []assetplane.CapabilityResult{
		{Key: "entra_pim", State: "ready"},
		{Key: "entra_app_grants", State: "ready"},
		{Key: "entra_external_tenants", State: "ready"},
	}
	fullSnap := &assetplane.EntraSnapshot{
		TenantID:         "tenant-stale",
		DisplayName:      "Stale Tenant",
		CloudEnvironment: "global",
		Full:             true,
		Complete:         true,
		FullResources:    allFull,
		StartedAt:        t0,
		Identities: []assetplane.EntraIdentity{{
			ObjectID: "guest-1", IdentityKind: "user", Origin: "guest",
			UPN: "guest@partner.test", DisplayName: "Guest User",
		}},
		PIMAssignments: []assetplane.EntraPIMAssignment{{
			PrincipalID: "guest-1", PrincipalDisplay: "Guest User",
			RoleDefinitionID: "role-ga", RoleName: "Global Administrator",
			AssignmentType: "eligible", Scope: "/",
		}},
		AppGrants: []assetplane.EntraAppPermissionGrant{{
			GrantID: "grant-1", GrantKind: "application", AppID: "app-1",
			ResourceID: "res-1", Permission: "role-1",
		}},
		ExternalTenants: []assetplane.EntraExternalTenant{{
			TenantID: "ext-tenant-1", DisplayName: "Partner", DefaultDomain: "partner.test",
		}},
		Capabilities: capabilities,
	}
	if _, err := store.ApplyEntraSnapshot(scope.ID, src, fullSnap); err != nil {
		t.Fatalf("apply full snapshot: %v", err)
	}
	statusOf := func(table, keyColumn, key string) string {
		t.Helper()
		var status string
		query := `SELECT status FROM ` + table + ` WHERE owner_scope_id=$1 AND ` + keyColumn + `=$2 ORDER BY id DESC LIMIT 1`
		if err := d.QueryRow(query, scope.ID, key).Scan(&status); err != nil {
			t.Fatalf("read %s status: %v", table, err)
		}
		return status
	}
	if got := statusOf("cloud_pim_assignments", "role_definition_id", "role-ga"); got != "active" {
		t.Fatalf("initial PIM status = %q", got)
	}
	if got := statusOf("cloud_app_permission_grants", "grant_id", "grant-1"); got != "active" {
		t.Fatalf("initial grant status = %q", got)
	}
	if got := statusOf("cloud_external_tenants", "external_tenant_id", "ext-tenant-1"); got != "active" {
		t.Fatalf("initial external tenant status = %q", got)
	}

	incremental := &assetplane.EntraSnapshot{
		TenantID:         "tenant-stale",
		DisplayName:      "Stale Tenant",
		CloudEnvironment: "global",
		Full:             false,
		Complete:         true,
		FullResources: map[string]bool{
			"users": false, "groups": false, "servicePrincipals": false, "applications": false, "devices": false,
		},
		StartedAt:    t0.Add(time.Hour),
		Capabilities: capabilities,
	}
	if _, err := store.ApplyEntraSnapshot(scope.ID, src, incremental); err != nil {
		t.Fatalf("apply incremental snapshot: %v", err)
	}
	if got := statusOf("cloud_pim_assignments", "role_definition_id", "role-ga"); got != "stale" {
		t.Fatalf("PIM should stale when its independent full query is empty, got %q", got)
	}
	if got := statusOf("cloud_app_permission_grants", "grant_id", "grant-1"); got != "active" {
		t.Fatalf("grant must stay active during incremental service principal sync, got %q", got)
	}
	if got := statusOf("cloud_external_tenants", "external_tenant_id", "ext-tenant-1"); got != "active" {
		t.Fatalf("external tenant must stay active during incremental directory sync, got %q", got)
	}

	fullEmpty := &assetplane.EntraSnapshot{
		TenantID:         "tenant-stale",
		DisplayName:      "Stale Tenant",
		CloudEnvironment: "global",
		Full:             true,
		Complete:         true,
		FullResources:    allFull,
		StartedAt:        t0.Add(2 * time.Hour),
		Capabilities:     capabilities,
	}
	if _, err := store.ApplyEntraSnapshot(scope.ID, src, fullEmpty); err != nil {
		t.Fatalf("apply full empty snapshot: %v", err)
	}
	for _, check := range []struct {
		table, column, key string
	}{
		{"cloud_pim_assignments", "role_definition_id", "role-ga"},
		{"cloud_app_permission_grants", "grant_id", "grant-1"},
		{"cloud_external_tenants", "external_tenant_id", "ext-tenant-1"},
	} {
		if got := statusOf(check.table, check.column, check.key); got != "stale" {
			t.Fatalf("%s status after full sync = %q, want stale", check.table, got)
		}
	}
}

func TestExplorationAssetRefsAndTaskValidation(t *testing.T) {
	d, err := Open(scratchDSN(t, "exploration_asset_refs"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	companyA, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Refs A %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	companyB, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Refs B %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Companies().DeleteCompanyWithAssets(companyA, true)
		_, _ = d.Companies().DeleteCompanyWithAssets(companyB, true)
	})
	scopeA, _ := store.ResolveOwnerScope("", companyA, false)
	scopeB, _ := store.ResolveOwnerScope("", companyB, false)
	refA := assetPlaneTestRef(t, d, scopeA.ID, AssetPlaneIntranet, "host", fmt.Sprintf("host-a-%d", stamp), "HOST-A")
	refB := assetPlaneTestRef(t, d, scopeB.ID, AssetPlaneIntranet, "host", fmt.Sprintf("host-b-%d", stamp), "HOST-B")

	task, err := d.CreateTask("asset ref task", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	if _, err := d.Exec(`
INSERT INTO task_scope(task_id, kind, company_id, approved_by_operator, source)
VALUES ($1,'company',$2,true,'manual')`, task.ID, companyA); err != nil {
		t.Fatal(err)
	}
	if ids, err := d.ValidateTaskAssetRefIDs(task.ID, []int64{refA, refA}); err != nil || len(ids) != 1 || ids[0] != refA {
		t.Fatalf("valid task refs = %v err=%v", ids, err)
	}
	if _, err := d.ValidateTaskAssetRefIDs(task.ID, []int64{refB}); err == nil {
		t.Fatal("cross-company asset_ref_id must be rejected")
	}
	if _, err := d.Exec(`
INSERT INTO task_asset_refs(task_id, asset_ref_id, role, source_kind)
VALUES ($1,$2,'target','test')`, task.ID, refB); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ValidateTaskAssetRefIDs(task.ID, []int64{refB}); err != nil {
		t.Fatalf("explicit task asset ref should be accepted: %v", err)
	}
	if _, err := d.ValidateTaskAssetRefIDs(0, []int64{999999999999}); err == nil {
		t.Fatal("missing global asset_ref_id must be rejected")
	}

	expID, err := d.CreateExploration("asset refs", "goal")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM explorations WHERE id=$1`, expID) })
	es := d.Exploration(expID)
	factID, err := es.AddNodeWithAssetRefs(KindFact, map[string]any{"summary": "fact linked to ref"}, 0, "confirmed", "test", nil, []int64{refA})
	if err != nil {
		t.Fatalf("AddNodeWithAssetRefs: %v", err)
	}
	intentID, err := es.AddIntentWithAssetRefs(map[string]any{"summary": "intent linked to ref"}, 5, nil, []int64{refB}, "planner")
	if err != nil {
		t.Fatalf("AddIntentWithAssetRefs: %v", err)
	}
	hintID, err := es.AddNode(KindHint, map[string]any{"text": "plain hint"}, 0, "active", "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := es.AnchorAssetRef(hintID, refA); err != nil {
		t.Fatalf("AnchorAssetRef: %v", err)
	}
	refsA, err := es.AssetRefsByAssetRefID(refA)
	if err != nil || len(refsA) != 2 {
		t.Fatalf("refs by asset ref = %+v err=%v", refsA, err)
	}
	if refsA[0].Kind != KindHint || refsA[1].ID != factID || refsA[1].Summary != "fact linked to ref" {
		t.Fatalf("asset refs order/content = %+v", refsA)
	}
	refsB, err := es.AssetRefsByAssetRefID(refB)
	if err != nil || len(refsB) != 1 || refsB[0].ID != intentID || refsB[0].Kind != KindIntent {
		t.Fatalf("intent asset refs = %+v err=%v", refsB, err)
	}
	links, err := es.NodeAssetRefs([]int64{factID, intentID, hintID})
	if err != nil || len(links[factID]) != 1 || links[factID][0] != refA ||
		len(links[intentID]) != 1 || links[intentID][0] != refB ||
		len(links[hintID]) != 1 || links[hintID][0] != refA {
		t.Fatalf("node asset refs = %+v err=%v", links, err)
	}
	summaries, err := d.AssetRefSummaries([]int64{refA, refB})
	if err != nil || len(summaries) != 2 || summaries[0].RefID != refA || summaries[1].RefID != refB {
		t.Fatalf("asset ref summaries = %+v err=%v", summaries, err)
	}
	otherExp, err := d.CreateExploration("other", "goal")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM explorations WHERE id=$1`, otherExp) })
	if err := d.Exploration(otherExp).AnchorAssetRef(factID, refA); err == nil {
		t.Fatal("cross-exploration AnchorAssetRef must fail")
	}
	if _, err := es.AddNodeWithAssetRefs(KindFact, map[string]any{"summary": "bad ref"}, 0, "confirmed", "test", nil, []int64{999999999999}); err == nil {
		t.Fatal("missing asset_ref_id must fail node creation")
	}

	sourceTask, err := d.CreateTask("source refs", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	currentTask, err := d.CreateTaskWithOptions("current refs", "goal", TaskCreateOptions{SourceTaskIDs: []int64{sourceTask.ID}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = d.DeleteTask(currentTask.ID)
		_ = d.DeleteTask(sourceTask.ID)
	})
	sourceNode, err := d.Exploration(sourceTask.ExplorationID).AddNodeWithAssetRefs(
		KindFact, map[string]any{"summary": "source cross-plane fact"}, 0, "confirmed", "test", nil, []int64{refA},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exploration(currentTask.ExplorationID).AddNodeWithAssetRefs(
		KindFact, map[string]any{"summary": "current cross-plane fact"}, 0, "confirmed", "test", nil, []int64{refA},
	); err != nil {
		t.Fatal(err)
	}
	withSources, err := d.Exploration(currentTask.ExplorationID).AssetRefsWithSourcesByAssetRefID(refA)
	if err != nil || len(withSources) != 2 {
		t.Fatalf("refs with sources = %+v err=%v", withSources, err)
	}
	inheritedFound := false
	for _, ref := range withSources {
		if ref.Inherited && ref.SourceTaskID == sourceTask.ID && ref.Summary == "source cross-plane fact" {
			inheritedFound = true
		}
	}
	if !inheritedFound {
		t.Fatalf("missing inherited source reference: %+v", withSources)
	}
	scoped, err := d.Exploration(currentTask.ExplorationID).NodeAssetRefs([]int64{sourceNode})
	if err != nil || len(scoped) != 0 {
		t.Fatalf("source node leaked into current exploration node refs: %+v err=%v", scoped, err)
	}
}

func TestCompleteSourceSyncPreservesADCapabilityStates(t *testing.T) {
	d, err := Open(scratchDSN(t, "ad_sync_capability_states"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("AD Caps %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Companies().DeleteCompanyWithAssets(companyID, true) })
	scope, err := store.ResolveOwnerScope("", companyID, false)
	if err != nil {
		t.Fatal(err)
	}
	source, err := store.SaveSource(scope, AssetPlaneIntranet, 0, AssetPlaneSourceInput{
		SourceKind: "ad_directory",
		SourceKey:  fmt.Sprintf("ad-caps-%d", stamp),
		Name:       "AD Caps",
		Config: map[string]any{
			"url":          "ldaps://dc.lab.test:636",
			"base_dn":      "DC=lab,DC=test",
			"collect_acl":  false,
			"collect_adcs": true,
		},
		Credentials: map[string]string{
			"bind_dn":  "CN=svc,DC=lab,DC=test",
			"password": "test-password",
		},
	})
	if err != nil {
		t.Fatalf("save source: %v", err)
	}
	session, err := store.BeginSourceSync(scope, AssetPlaneIntranet, source.ID, "full")
	if err != nil {
		t.Fatalf("begin sync: %v", err)
	}
	_, err = store.CompleteSourceSync(session, "full", map[string]int{}, map[string]any{}, []assetplane.CapabilityResult{
		{Key: "ad_directory", State: "empty", Detail: map[string]any{"computers": 0, "users": 0, "groups": 0}},
		{Key: "ad_acl", State: "unsupported", LastError: "ACL collection disabled in source config"},
		{Key: "ad_adcs", State: "error", LastError: "CERTIFICATE_SERVICES lookup failed"},
		{Key: "ad_ou_gpo", State: "ready", Detail: map[string]any{"ous": 2, "gpos": 1}},
	}, time.Second)
	if err != nil {
		t.Fatalf("complete sync: %v", err)
	}
	detail, err := store.GetSourceDetail(scope, AssetPlaneIntranet, source.ID)
	if err != nil {
		t.Fatalf("load source detail: %v", err)
	}
	states := map[string]string{}
	lastErrors := map[string]string{}
	for _, capability := range detail.Capabilities {
		states[capability.Key] = capability.State
		lastErrors[capability.Key] = capability.LastError
	}
	if states["ad_directory"] != "empty" || states["ad_acl"] != "unsupported" ||
		states["ad_adcs"] != "error" || states["ad_ou_gpo"] != "ready" {
		t.Fatalf("capability states were not preserved: %#v", states)
	}
	if lastErrors["ad_adcs"] != "CERTIFICATE_SERVICES lookup failed" {
		t.Fatalf("capability error detail was lost: %#v", lastErrors)
	}
}

func TestRecordFindingLinksExplorationAssetRefs(t *testing.T) {
	d, err := Open(scratchDSN(t, "finding_asset_refs"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Finding Refs %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Companies().DeleteCompanyWithAssets(companyID, true) })
	scope, err := store.ResolveOwnerScope("", companyID, false)
	if err != nil {
		t.Fatal(err)
	}
	refID := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "host", fmt.Sprintf("finding-host-%d", stamp), "FINDING-HOST")
	task, err := d.CreateTask("finding ref task", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	if _, err := d.Exec(`
INSERT INTO task_scope(task_id, kind, company_id, approved_by_operator, source)
VALUES ($1,'company',$2,true,'manual')`, task.ID, companyID); err != nil {
		t.Fatal(err)
	}
	input := RecordFindingInput{
		TaskID: task.ID, ExplorationID: task.ExplorationID,
		VulnClass: "XSS", Name: "Reflected XSS", Severity: "high",
		Summary:     "finding linked to cross-plane host",
		Evidence:    "GET https://finding.example/search?q=1 returned 200 with reflected payload",
		Worker:      "test",
		AssetRefIDs: []int64{refID},
	}
	recorded, err := d.Exploration(task.ExplorationID).RecordFinding(t.Context(), input)
	if err != nil {
		t.Fatalf("record finding: %v", err)
	}
	links, err := d.Exploration(task.ExplorationID).NodeAssetRefs([]int64{recorded.NodeID})
	if err != nil || len(links[recorded.NodeID]) != 1 || links[recorded.NodeID][0] != refID {
		t.Fatalf("finding node asset refs = %#v err=%v", links, err)
	}
	related, err := d.Exploration(task.ExplorationID).AssetRefsByAssetRefID(refID)
	if err != nil || len(related) != 1 || related[0].ID != recorded.NodeID || related[0].Kind != KindFinding {
		t.Fatalf("finding refs by asset_ref_id = %#v err=%v", related, err)
	}
	finding, err := d.GetFinding(recorded.FindingID)
	if err != nil || len(finding.AssetRefs) != 1 || finding.AssetRefs[0].RefID != refID {
		t.Fatalf("finding asset refs = %#v err=%v", finding, err)
	}
	var rawPayload string
	if err := d.QueryRow(`SELECT payload::text FROM exploration_nodes WHERE id=$1`, recorded.NodeID).Scan(&rawPayload); err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(rawPayload), &payload); err != nil {
		t.Fatal(err)
	}
	rawIDs, ok := payload["asset_ref_ids"].([]any)
	if !ok || len(rawIDs) != 1 || rawIDs[0] != float64(refID) {
		t.Fatalf("finding payload asset_ref_ids = %#v", payload["asset_ref_ids"])
	}

	duplicate, err := d.Exploration(task.ExplorationID).RecordFinding(t.Context(), input)
	if err != nil {
		t.Fatalf("record duplicate finding: %v", err)
	}
	if duplicate.DuplicateOf != recorded.FindingID {
		t.Fatalf("duplicate_of=%d want %d", duplicate.DuplicateOf, recorded.FindingID)
	}
	duplicateFinding, err := d.GetFinding(duplicate.FindingID)
	if err != nil || len(duplicateFinding.AssetRefs) != 1 || duplicateFinding.AssetRefs[0].RefID != refID {
		t.Fatalf("duplicate finding asset refs = %#v err=%v", duplicateFinding, err)
	}
	duplicateLinks, err := d.Exploration(task.ExplorationID).NodeAssetRefs([]int64{duplicate.NodeID})
	if err != nil || len(duplicateLinks[duplicate.NodeID]) != 1 || duplicateLinks[duplicate.NodeID][0] != refID {
		t.Fatalf("duplicate node asset refs = %#v err=%v", duplicateLinks, err)
	}
}
