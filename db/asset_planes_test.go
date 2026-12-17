package db

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func assetPlaneTestRef(t *testing.T, d *DB, scopeID int64, plane, kind, key, name string) int64 {
	t.Helper()
	var id int64
	if err := d.QueryRow(`
		INSERT INTO asset_refs(owner_scope_id, plane, kind, ref_key, display_name)
		VALUES ($1,$2,$3,$4,$5)
		RETURNING id`, scopeID, plane, kind, key, name).Scan(&id); err != nil {
		t.Fatalf("insert ref %s/%s: %v", plane, kind, err)
	}
	if _, err := d.Exec(`UPDATE asset_refs SET local_id=id WHERE id=$1`, id); err != nil {
		t.Fatalf("set local_id: %v", err)
	}
	return id
}

func TestAssetPlaneReadModelAndOwnerScopes(t *testing.T) {
	d, err := Open(scratchDSN(t, "asset_planes"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()

	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Plane Test %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Companies().DeleteCompanyWithAssets(companyID, true) })
	scope, err := store.ResolveOwnerScope("", companyID, false)
	if err != nil {
		t.Fatalf("resolve company scope: %v", err)
	}
	unassigned, err := store.ResolveOwnerScope("unassigned", 0, false)
	if err != nil {
		t.Fatalf("resolve unassigned scope: %v", err)
	}
	allScope, err := store.ResolveOwnerScope("all", 0, false)
	if err != nil {
		t.Fatalf("resolve all scope: %v", err)
	}

	if _, err := d.Exec(`
		INSERT INTO network_scopes(owner_scope_id, scope_key, name, scope_kind, cidrs, source_kind, source_ref)
		VALUES ($1, $2, 'HQ', 'site', $3::text[], 'scan', 'scope-test')`,
		scope.ID, fmt.Sprintf("hq-%d", stamp), marshalStringArray([]string{"10.23.0.0/24"})); err != nil {
		t.Fatalf("insert network scope: %v", err)
	}
	var networkScopeID int64
	if err := d.QueryRow(`SELECT id FROM network_scopes WHERE owner_scope_id=$1 AND name='HQ' ORDER BY id DESC LIMIT 1`, scope.ID).Scan(&networkScopeID); err != nil {
		t.Fatal(err)
	}

	hostRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "host", "host-dc", "dc01.northstar.test")
	if _, err := d.Exec(`
		INSERT INTO intranet_hosts(ref_id, owner_scope_id, network_scope_id, host_key, hostname, fqdn,
			ip_addresses, mac_addresses, operating_system, join_state, critical_roles, last_seen)
		VALUES ($1,$2,$3,'host-dc','dc01','dc01.northstar.test',$4::text[],$5::text[],'Windows Server 2022','ad_domain',$6::text[],now())`,
		hostRef, scope.ID, networkScopeID, marshalStringArray([]string{"10.23.0.10"}),
		marshalStringArray([]string{"00:11:22:33:44:55"}),
		marshalStringArray([]string{"domain_controller"})); err != nil {
		t.Fatalf("insert host: %v", err)
	}
	workgroupRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "host", "host-workgroup", "LAB-01")
	if _, err := d.Exec(`
		INSERT INTO intranet_hosts(ref_id, owner_scope_id, network_scope_id, host_key, hostname, ip_addresses,
			operating_system, join_state, workgroup_name, last_seen, missing_fields)
		VALUES ($1,$2,$3,'host-workgroup','LAB-01',$4::text[],'Windows 11','workgroup','WORKGROUP',now(),$5::text[])`,
		workgroupRef, scope.ID, networkScopeID, marshalStringArray([]string{"10.23.0.20"}),
		marshalStringArray([]string{"shared"})); err != nil {
		t.Fatalf("insert workgroup host: %v", err)
	}

	forestRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "ad_forest", "forest-test", "northstar.test")
	if _, err := d.Exec(`
		INSERT INTO ad_forests(ref_id, owner_scope_id, forest_key, forest_root_sid, root_domain, name)
		VALUES ($1,$2,'forest-test','S-1-5-21-1-2-3','northstar.test','Northstar')`, forestRef, scope.ID); err != nil {
		t.Fatalf("insert forest: %v", err)
	}
	domainRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "ad_domain", "northstar.test", "NORTHSTAR.TEST")
	if _, err := d.Exec(`
		INSERT INTO ad_domains(ref_id, owner_scope_id, forest_ref_id, domain_key, domain_sid, fqdn, netbios)
		VALUES ($1,$2,$3,'northstar.test','S-1-5-21-1-2-3-1000','NORTHSTAR.TEST','NORTHSTAR')`,
		domainRef, scope.ID, forestRef); err != nil {
		t.Fatalf("insert domain: %v", err)
	}
	adIdentityRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "identity", "ad:alice", "NORTHSTAR\\alice")
	if _, err := d.Exec(`
		INSERT INTO intranet_identities(ref_id, owner_scope_id, identity_key, identity_source, ad_domain_ref_id,
			object_guid, sid, username, upn, display_name, subtype, roles, account_enabled)
		VALUES ($1,$2,'ad:alice','ad',$3,'11111111-1111-1111-1111-111111111111','S-1-5-21-1-2-3-1001',
			'alice','alice@northstar.test','Alice','user',$4::text[],true)`,
		adIdentityRef, scope.ID, domainRef, marshalStringArray([]string{"Domain Admins"})); err != nil {
		t.Fatalf("insert ad identity: %v", err)
	}
	localIdentityRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "identity", "local:lab-admin", "LAB-01\\Administrator")
	if _, err := d.Exec(`
		INSERT INTO intranet_identities(ref_id, owner_scope_id, identity_key, identity_source, host_ref_id,
			sid, username, display_name, subtype, is_admin, account_enabled)
		VALUES ($1,$2,'local:lab-admin','local',$3,'S-1-5-21-9-500','Administrator','Administrator','local_user',true,true)`,
		localIdentityRef, scope.ID, workgroupRef); err != nil {
		t.Fatalf("insert local identity: %v", err)
	}
	serviceRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "service", "dc01:tcp:445", "SMB 445")
	if _, err := d.Exec(`
		INSERT INTO intranet_services(ref_id, owner_scope_id, host_ref_id, service_key, sub_type, transport, port, protocol, service_name)
		VALUES ($1,$2,$3,'dc01:tcp:445','network_service','tcp',445,'smb','SMB')`,
		serviceRef, scope.ID, hostRef); err != nil {
		t.Fatalf("insert service: %v", err)
	}
	appRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "app", "app:intranet", "intranet.northstar.test")
	if _, err := d.Exec(`
		INSERT INTO intranet_apps(ref_id, owner_scope_id, app_key, name, url, host_ref_id, service_ref_id,
			tech_stack, auth_method)
		VALUES ($1,$2,'app:intranet','Intranet Portal','http://intranet.northstar.test',$3,$4,$5::text[],'sso')`,
		appRef, scope.ID, hostRef, serviceRef, marshalStringArray([]string{"Nginx", "Java"})); err != nil {
		t.Fatalf("insert app: %v", err)
	}
	endpointRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneIntranet, "endpoint", "app:intranet:POST:/api/login", "/api/login")
	if _, err := d.Exec(`
		INSERT INTO intranet_endpoints(ref_id, owner_scope_id, app_ref_id, endpoint_key, url, path, method, auth_method)
		VALUES ($1,$2,$3,'app:intranet:POST:/api/login','http://intranet.northstar.test/api/login','/api/login','POST','sso')`,
		endpointRef, scope.ID, appRef); err != nil {
		t.Fatalf("insert endpoint: %v", err)
	}
	if _, err := d.Exec(`
		INSERT INTO asset_observations(owner_scope_id, asset_ref_id, source_kind, source_id, method, confidence)
		VALUES ($1,$2,'internal_scan','scan-1','port-scan',0.95)`, scope.ID, hostRef); err != nil {
		t.Fatalf("insert observation: %v", err)
	}
	if _, err := d.Exec(`
		INSERT INTO asset_relations(owner_scope_id, from_ref_id, to_ref_id, relation_kind, state, source_kind, source_id)
		VALUES ($1,$2,$3,'hosts_app','observed','internal_scan','scan-1')`, scope.ID, hostRef, appRef); err != nil {
		t.Fatalf("insert relation: %v", err)
	}

	tenantRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneCloud, "aad_tenant", "tenant-1", "Northstar Group")
	if _, err := d.Exec(`
		INSERT INTO cloud_tenants(ref_id, owner_scope_id, tenant_id, display_name, verified_domains, sync_status)
		VALUES ($1,$2,'00000000-0000-0000-0000-000000000001','Northstar Group',$3::text[],'ready')`,
		tenantRef, scope.ID, marshalStringArray([]string{"northstar.test"})); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}
	cloudIdentityRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneCloud, "identity_principal", "tenant-1:user-1", "alice@northstar.test")
	if _, err := d.Exec(`
		INSERT INTO cloud_identities(ref_id, owner_scope_id, cloud_tenant_ref_id, object_id, identity_kind,
			origin, upn, display_name, roles, pim_state)
		VALUES ($1,$2,$3,'user-1','user','ad_synced','alice@northstar.test','Alice',$4::text[],'eligible')`,
		cloudIdentityRef, scope.ID, tenantRef, marshalStringArray([]string{"Global Administrator"})); err != nil {
		t.Fatalf("insert cloud identity: %v", err)
	}
	cloudAppRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneCloud, "app_sp", "tenant-1:app-1", "Payments API")
	if _, err := d.Exec(`
		INSERT INTO cloud_applications(ref_id, owner_scope_id, cloud_tenant_ref_id, app_id, display_name,
			registration_object_id, service_principal_id, consent_state, credential_status)
		VALUES ($1,$2,$3,'app-1','Payments API','reg-1','sp-1','admin_consented','expired')`,
		cloudAppRef, scope.ID, tenantRef); err != nil {
		t.Fatalf("insert cloud app: %v", err)
	}
	cloudDeviceRef := assetPlaneTestRef(t, d, scope.ID, AssetPlaneCloud, "device", "tenant-1:device-1", "LAPTOP-01")
	if _, err := d.Exec(`
		INSERT INTO cloud_devices(ref_id, owner_scope_id, cloud_tenant_ref_id, device_id, display_name,
			join_type, management_state, compliance_state)
		VALUES ($1,$2,$3,'device-1','LAPTOP-01','entra_hybrid','managed','compliant')`,
		cloudDeviceRef, scope.ID, tenantRef); err != nil {
		t.Fatalf("insert cloud device: %v", err)
	}

	overview, err := store.Overview(AssetPlaneIntranet, scope)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if overview.Counts["host"] != 2 || overview.Counts["domain_controller"] != 1 ||
		overview.Counts["ad_domain"] != 1 || overview.Counts["identity"] != 2 ||
		overview.Counts["ad_identity"] != 1 || overview.Counts["local_identity"] != 1 ||
		overview.Counts["service"] != 1 || overview.Counts["app"] != 1 || overview.Counts["endpoint"] != 1 {
		t.Fatalf("unexpected intranet counts: %#v", overview.Counts)
	}
	if overview.JoinStates["workgroup"] != 1 || overview.JoinStates["ad_domain"] != 1 {
		t.Fatalf("unexpected join states: %#v", overview.JoinStates)
	}
	if len(overview.Capabilities) == 0 {
		t.Fatal("expected synthesized capabilities")
	}
	if overview.MissingCount != 1 {
		t.Fatalf("missing count = %d, want 1", overview.MissingCount)
	}
	if len(overview.NetworkScopes) != 1 || overview.NetworkScopes[0].Name != "HQ" ||
		len(overview.NetworkScopes[0].CIDRs) != 1 || overview.NetworkScopes[0].CIDRs[0] != "10.23.0.0/24" {
		t.Fatalf("unexpected network scopes: %+v", overview.NetworkScopes)
	}

	hosts, err := store.ListItems(AssetPlaneFilter{Plane: AssetPlaneIntranet, Owner: scope, Type: "host", Query: "LAB-01"})
	if err != nil {
		t.Fatalf("list hosts: %v", err)
	}
	if hosts.Total != 1 || hosts.Items[0].RefID != workgroupRef || hosts.Items[0].JoinState != "workgroup" {
		t.Fatalf("unexpected host result: %+v", hosts)
	}
	facets, err := store.Facets(AssetPlaneFilter{Plane: AssetPlaneIntranet, Owner: scope, Type: "host"})
	if err != nil {
		t.Fatalf("facets: %v", err)
	}
	foundWorkgroup := false
	for _, group := range facets {
		if group.Key != "join_state" {
			continue
		}
		for _, value := range group.Values {
			if value.Value == "workgroup" && value.Count == 1 {
				foundWorkgroup = true
			}
		}
	}
	if !foundWorkgroup {
		t.Fatalf("join_state facet did not include workgroup: %+v", facets)
	}
	detail, err := store.Detail(AssetPlaneIntranet, scope, hostRef)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if detail.Item.RefID != hostRef || len(detail.Observations) != 1 || len(detail.Relations) != 1 {
		t.Fatalf("unexpected host detail: %+v", detail)
	}

	allUnassigned, err := store.ListItems(AssetPlaneFilter{Plane: AssetPlaneIntranet, Owner: unassigned})
	if err != nil {
		t.Fatalf("list unassigned: %v", err)
	}
	if allUnassigned.Total != 0 {
		t.Fatalf("unexpected unassigned list: %+v", allUnassigned)
	}
	allCompanies, err := store.ListItems(AssetPlaneFilter{Plane: AssetPlaneIntranet, Owner: allScope, Type: "host"})
	if err != nil {
		t.Fatalf("list all companies: %v", err)
	}
	for _, item := range allCompanies.Items {
		if item.RefID != hostRef && item.RefID != workgroupRef {
			t.Fatalf("all scope returned an unexpected host: %+v", item)
		}
	}
	allDetail, err := store.Detail(AssetPlaneIntranet, allScope, hostRef)
	if err != nil {
		t.Fatalf("detail under all scope: %v", err)
	}
	if allDetail.OwnerScope.Kind != "company" || allDetail.OwnerScope.CompanyID == nil ||
		*allDetail.OwnerScope.CompanyID != companyID {
		t.Fatalf("all-scope detail should expose the item's real owner, got %+v", allDetail.OwnerScope)
	}
	cloudOverview, err := store.Overview(AssetPlaneCloud, scope)
	if err != nil {
		t.Fatalf("cloud overview: %v", err)
	}
	if cloudOverview.Counts["aad_tenant"] != 1 || cloudOverview.Counts["identity_principal"] != 1 ||
		cloudOverview.Counts["app_sp"] != 1 || cloudOverview.Counts["device"] != 1 {
		t.Fatalf("unexpected cloud counts: %#v", cloudOverview.Counts)
	}
	cloudList, err := store.ListItems(AssetPlaneFilter{Plane: AssetPlaneCloud, Owner: scope})
	if err != nil {
		t.Fatalf("cloud list: %v", err)
	}
	if cloudList.Total != 4 {
		t.Fatalf("cloud total=%d want 4", cloudList.Total)
	}
	cloudDetail, err := store.Detail(AssetPlaneCloud, scope, cloudAppRef)
	if err != nil {
		t.Fatalf("cloud detail: %v", err)
	}
	if cloudDetail.Item.Kind != "app_sp" || cloudDetail.Fields["app_id"] != "app-1" {
		t.Fatalf("unexpected cloud detail: %+v", cloudDetail)
	}
	_ = cloudDeviceRef
	_ = cloudIdentityRef
	_ = adIdentityRef
	_ = localIdentityRef
	_ = endpointRef
}

func TestAssetPlaneCapabilities(t *testing.T) {
	d, err := Open(scratchDSN(t, "asset_plane_caps"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Plane Caps %d", time.Now().UnixNano()), "")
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
		SourceKey:  "test-ad",
		Name:       "Test AD",
		Config: map[string]any{
			"url":     "ldaps://dc.northstar.test:636",
			"base_dn": "DC=northstar,DC=test",
		},
		Credentials: map[string]string{
			"bind_dn":  "CN=svc,DC=northstar,DC=test",
			"password": "test-password",
		},
	})
	if err != nil {
		t.Fatalf("save source: %v", err)
	}
	now := time.Now()
	if err := store.SetCapability(source.ID, "ad_directory", "ready", "", &now); err != nil {
		t.Fatalf("set capability: %v", err)
	}
	overview, err := store.Overview(AssetPlaneIntranet, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(overview.Sources) != 1 || overview.Sources[0].Name != "Test AD" {
		t.Fatalf("sources = %+v", overview.Sources)
	}
	states := map[string]string{}
	for _, capability := range overview.Capabilities {
		states[capability.Key] = capability.State
	}
	if states["ad_directory"] != "ready" || states["internal_scan"] != "not_configured" {
		t.Fatalf("capability states = %#v", states)
	}
}

func TestExternalAssetRefsStayInSync(t *testing.T) {
	d, err := Open(scratchDSN(t, "external_refs"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()

	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Ref Sync %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Companies().DeleteCompanyWithAssets(companyID, true) })
	scope, err := store.ResolveOwnerScope("", companyID, false)
	if err != nil {
		t.Fatal(err)
	}
	unassigned, err := store.ResolveOwnerScope("unassigned", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	domain := fmt.Sprintf("ref-sync-%d.test", stamp)
	var assetID int64
	if err := d.QueryRow(`INSERT INTO assets(type, company_id, domain) VALUES ('subdomain', $1, $2) RETURNING id`, companyID, domain).Scan(&assetID); err != nil {
		t.Fatalf("insert asset: %v", err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM assets WHERE id=$1`, assetID) })

	var refID, ownerID int64
	if err := d.QueryRow(`SELECT id, owner_scope_id FROM asset_refs WHERE plane='external' AND local_id=$1`, assetID).Scan(&refID, &ownerID); err != nil {
		t.Fatalf("external ref not created by trigger: %v", err)
	}
	if ownerID != scope.ID {
		t.Fatalf("external ref owner = %d, want %d", ownerID, scope.ID)
	}
	if _, err := d.Exec(`UPDATE assets SET company_id=NULL WHERE id=$1`, assetID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT owner_scope_id FROM asset_refs WHERE id=$1`, refID).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if ownerID != unassigned.ID {
		t.Fatalf("external ref owner after detach = %d, want unassigned %d", ownerID, unassigned.ID)
	}
	if _, err := d.Exec(`DELETE FROM assets WHERE id=$1`, assetID); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := d.QueryRow(`SELECT count(*) FROM asset_refs WHERE id=$1`, refID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatal("external ref was not removed with its asset")
	}
}

func TestAssetPlaneReassignOwnerMovesDependents(t *testing.T) {
	d, err := Open(scratchDSN(t, "reassign_owner"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := d.AssetPlanes()
	stamp := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Reassign Target %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Companies().DeleteCompanyWithAssets(companyID, true) })
	fromCompanyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Reassign Source %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Companies().DeleteCompanyWithAssets(fromCompanyID, true) })
	companyScope, err := store.ResolveOwnerScope("", companyID, false)
	if err != nil {
		t.Fatal(err)
	}
	fromScope, err := store.ResolveOwnerScope("", fromCompanyID, false)
	if err != nil {
		t.Fatal(err)
	}

	hostKey := fmt.Sprintf("host-%d", stamp)
	hostRef := assetPlaneTestRef(t, d, fromScope.ID, AssetPlaneIntranet, "host", hostKey, fmt.Sprintf("HOST-%d", stamp))
	if _, err := d.Exec(`
		INSERT INTO intranet_hosts(ref_id, owner_scope_id, host_key, hostname, ip_addresses, join_state)
		VALUES ($1,$2,$3,$4,$5::text[],'workgroup')`,
		hostRef, fromScope.ID, hostKey, fmt.Sprintf("HOST-%d", stamp), marshalStringArray([]string{"10.90.0.5"})); err != nil {
		t.Fatal(err)
	}
	identityRef := assetPlaneTestRef(t, d, fromScope.ID, AssetPlaneIntranet, "identity", "local:"+hostKey, "Administrator")
	if _, err := d.Exec(`
		INSERT INTO intranet_identities(ref_id, owner_scope_id, identity_key, identity_source, host_ref_id, username, subtype, is_admin)
		VALUES ($1,$2,$3,'local',$4,'Administrator','local_user',true)`,
		identityRef, fromScope.ID, "local:"+hostKey, hostRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
		INSERT INTO intranet_host_addresses(owner_scope_id, host_ref_id, ip_address, mac_address)
		VALUES ($1,$2,'10.90.0.5'::inet,'00:11:22:33:44:99')`, fromScope.ID, hostRef); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
		INSERT INTO asset_observations(owner_scope_id, asset_ref_id, source_kind, source_id, method)
		VALUES ($1,$2,'internal_scan','scan-a','port-scan')`, fromScope.ID, hostRef); err != nil {
		t.Fatal(err)
	}

	detail, err := store.ReassignOwner(AssetPlaneIntranet, fromScope, hostRef, companyScope, "tester")
	if err != nil {
		t.Fatalf("reassign: %v", err)
	}
	if detail.OwnerScope.Value != companyScope.Value || detail.Item.RefID != hostRef {
		t.Fatalf("unexpected detail after reassign: %+v", detail)
	}
	checks := []struct {
		name  string
		query string
	}{
		{"host", `SELECT owner_scope_id FROM intranet_hosts WHERE ref_id=$1`},
		{"identity ref", `SELECT owner_scope_id FROM asset_refs WHERE id=$1`},
		{"identity", `SELECT owner_scope_id FROM intranet_identities WHERE ref_id=$1`},
		{"address", `SELECT owner_scope_id FROM intranet_host_addresses WHERE host_ref_id=$1 LIMIT 1`},
		{"observation", `SELECT owner_scope_id FROM asset_observations WHERE asset_ref_id=$1 LIMIT 1`},
	}
	for _, check := range checks {
		var owner int64
		id := hostRef
		if check.name == "identity" || check.name == "identity ref" {
			id = identityRef
		}
		if err := d.QueryRow(check.query, id).Scan(&owner); err != nil {
			t.Fatalf("%s owner: %v", check.name, err)
		}
		if owner != companyScope.ID {
			t.Fatalf("%s owner = %d, want %d", check.name, owner, companyScope.ID)
		}
	}
	var audits int
	if err := d.QueryRow(`SELECT count(*) FROM asset_scope_audit WHERE entity_ref_id=$1 AND action='reassign' AND actor='tester'`, hostRef).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audit rows = %d, want 1", audits)
	}
	if _, err := store.Detail(AssetPlaneIntranet, companyScope, hostRef); err != nil {
		t.Fatalf("detail under new owner: %v", err)
	}
	if _, err := store.Detail(AssetPlaneIntranet, fromScope, hostRef); !errors.Is(err, ErrAssetPlaneNotFound) {
		t.Fatalf("detail under old owner error = %v, want not found", err)
	}

	// A duplicate in the target scope is refused instead of overwriting.
	var dupCompany int64
	dupCompany, _, err = d.Companies().UpsertCompany(fmt.Sprintf("Reassign Dup %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Companies().DeleteCompanyWithAssets(dupCompany, true) })
	dupScope, err := store.ResolveOwnerScope("", dupCompany, false)
	if err != nil {
		t.Fatal(err)
	}
	dupRef := assetPlaneTestRef(t, d, dupScope.ID, AssetPlaneIntranet, "host", hostKey, "existing")
	if _, err := d.Exec(`
		INSERT INTO intranet_hosts(ref_id, owner_scope_id, host_key, hostname, join_state)
		VALUES ($1,$2,$3,'EXISTING','standalone')`, dupRef, dupScope.ID, hostKey); err != nil {
		t.Fatal(err)
	}
	otherRef := assetPlaneTestRef(t, d, fromScope.ID, AssetPlaneIntranet, "host", "source-dup-"+hostKey, "OTHER")
	if _, err := d.Exec(`
		INSERT INTO intranet_hosts(ref_id, owner_scope_id, host_key, hostname, join_state)
		VALUES ($1,$2,$3,'OTHER','standalone')`, otherRef, fromScope.ID, hostKey); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReassignOwner(AssetPlaneIntranet, fromScope, otherRef, dupScope, "tester"); !errors.Is(err, ErrAssetPlaneOwnerConflict) {
		t.Fatalf("conflict error = %v, want ErrAssetPlaneOwnerConflict", err)
	}
	var owner int64
	if err := d.QueryRow(`SELECT owner_scope_id FROM asset_refs WHERE id=$1`, otherRef).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if owner != fromScope.ID {
		t.Fatalf("conflicting reassign changed owner to %d", owner)
	}
}
