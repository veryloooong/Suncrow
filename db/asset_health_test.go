package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestAssetHealthStructuredCoverageAndLiveTask(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	suffix := time.Now().UnixNano()
	root := fmt.Sprintf("health-%d.test", suffix)
	var companyID int64
	if err := d.QueryRow(`INSERT INTO companies(name, nkey) VALUES ($1, $1) RETURNING id`,
		fmt.Sprintf("health-co-%d", suffix)).Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM assets WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, companyID)
	})
	task, err := d.CreateTask(fmt.Sprintf("health-task-%d", suffix), "health test", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })

	insertAsset := func(query string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := d.QueryRow(query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	detailHost := "detail." + root
	noDetailHost := "missing." + root
	deadHost := "dead." + root
	liveDetailID := insertAsset(`
INSERT INTO assets(type, service_type, company_id, url, domain, root_domain, status_code, task_ids)
VALUES ('service','http',$1,$2,$3,$4,200,ARRAY[$5::bigint]) RETURNING id`,
		companyID, "https://"+detailHost+"/", detailHost, root, task.ID)
	insertAsset(`
INSERT INTO assets(type, service_type, company_id, url, domain, root_domain, status_code, task_ids, probe_attempts)
VALUES ('service','http',$1,$2,$3,$4,200,ARRAY[$5::bigint],3) RETURNING id`,
		companyID, "https://"+noDetailHost+"/", noDetailHost, root, task.ID)
	insertAsset(`
INSERT INTO assets(type, service_type, company_id, url, domain, root_domain, status_code, task_ids, probe_attempts)
VALUES ('service','http',$1,$2,$3,$4,200,ARRAY[999999999::bigint],3) RETURNING id`,
		companyID, "https://"+deadHost+"/", deadHost, root)
	domainID := insertAsset(`
INSERT INTO assets(type, company_id, domain, root_domain) VALUES ('root_domain',$1,$2,$2) RETURNING id`,
		companyID, root)
	ipID := insertAsset(`
INSERT INTO assets(type, company_id, ip) VALUES ('ip',$1,$2) RETURNING id`,
		companyID, fmt.Sprintf("198.51.100.%d", suffix%200+10))

	if _, err := d.Exec(`
INSERT INTO asset_http_details(asset_id, url, final_url, status_code, source)
VALUES($1,$2,$2,200,'enrich')`, liveDetailID, "https://"+detailHost+"/"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO asset_services(asset_id, ip, port, protocol, service_name, source)
VALUES($1,$2,22,'tcp','ssh','enrich')`, ipID, fmt.Sprintf("198.51.100.%d", suffix%200+10)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO asset_dns_records(asset_id, name, record_type, value, source)
VALUES($1,$2,'A','192.0.2.80','enrich')`, domainID, root); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		assetID int64
		kind    string
		key     string
	}{
		{domainID, "rdap", "registrar"},
		{ipID, "asn", "origin"},
	} {
		if _, err := d.Exec(`
INSERT INTO asset_identities(asset_id, kind, key, value, source)
VALUES($1,$2,$3,'fixture','test')`, item.assetID, item.kind, item.key); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Exec(`
INSERT INTO asset_relationships(from_asset_id, to_key, relation, source)
VALUES($1,'external.example','cname_to','dns')`, domainID); err != nil {
		t.Fatal(err)
	}

	health, err := d.Assets().Health(context.Background(), companyID, false)
	if err != nil {
		t.Fatal(err)
	}
	if health.ProbePending != 1 || health.ProbeBackoff != 1 {
		t.Fatalf("probe queue = pending %d backoff %d, want 1/1", health.ProbePending, health.ProbeBackoff)
	}
	if health.StructuredTotal != 5 || health.StructuredCovered != 3 {
		t.Fatalf("structured assets = %d/%d, want 3/5", health.StructuredCovered, health.StructuredTotal)
	}
	if health.HTTPDetailTotal != 3 || health.HTTPDetailCovered != 1 {
		t.Fatalf("http detail = %d/%d, want 1/3", health.HTTPDetailCovered, health.HTTPDetailTotal)
	}
	if health.DNSTotal != 4 || health.DNSCovered != 1 {
		t.Fatalf("dns = %d/%d, want 1/4", health.DNSCovered, health.DNSTotal)
	}
	if health.CertificateTotal != 3 || health.CertificateCovered != 0 {
		t.Fatalf("certificate = %d/%d, want 0/3", health.CertificateCovered, health.CertificateTotal)
	}
	if health.ServiceTotal != 4 || health.ServiceCovered != 1 {
		t.Fatalf("service = %d/%d, want 1/4", health.ServiceCovered, health.ServiceTotal)
	}
	if health.IdentityTotal != 2 || health.IdentityCovered != 2 {
		t.Fatalf("identity = %d/%d, want 2/2", health.IdentityCovered, health.IdentityTotal)
	}
	if health.RelationshipTotal != 4 || health.RelationshipCovered != 1 {
		t.Fatalf("relationship = %d/%d, want 1/4", health.RelationshipCovered, health.RelationshipTotal)
	}
}
