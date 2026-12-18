package db

import (
	"fmt"
	"testing"
	"time"
)

func TestAssetCollectionRoundTrip(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	suffix := time.Now().UnixNano()
	domain := fmt.Sprintf("collection-%d.example.com", suffix)
	as := d.Assets()
	assetID, err := as.UpsertRootDomain(UpsertRootDomainReq{Domain: domain})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM assets WHERE id=$1`, assetID)
	})

	ttl := 300
	if err := as.ReplaceAssetDNSRecords(assetID, "enrich", []AssetDNSRecord{
		{Name: domain, RecordType: "A", Value: "192.0.2.10", TTL: &ttl},
		{Name: domain, RecordType: "MX", Value: "10 mail.example.com"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := as.UpsertAssetCertificate(AssetCertificate{
		AssetID:           assetID,
		FingerprintSHA256: fmt.Sprintf("fingerprint-%d", suffix),
		Subject:           "CN=" + domain,
		Issuer:            "CN=Test CA",
		Serial:            "1",
		SANs:              []string{domain},
		NotBefore:         time.Now().Add(-time.Hour),
		NotAfter:          time.Now().Add(time.Hour),
		Source:            "tls",
	}); err != nil {
		t.Fatal(err)
	}
	status := 200
	if err := as.UpsertAssetHTTPDetail(AssetHTTPDetail{
		AssetID:         assetID,
		URL:             "https://" + domain,
		FinalURL:        "https://" + domain,
		StatusCode:      &status,
		ContentType:     "text/html",
		Server:          "nginx",
		Headers:         map[string]string{"server": "nginx"},
		SecurityHeaders: map[string]string{"x-frame-options": "DENY"},
		TLS:             map[string]any{"version": "TLS 1.3"},
		BodySHA256:      "abc",
		Source:          "enrich",
	}); err != nil {
		t.Fatal(err)
	}
	if err := as.UpsertAssetService(AssetServiceDetail{
		AssetID:     assetID,
		Port:        443,
		Protocol:    "tcp",
		ServiceName: "https",
		Product:     "nginx",
		Version:     "1.25",
		CPE:         []string{"cpe:/a:nginx:nginx:1.25"},
	}); err != nil {
		t.Fatal(err)
	}
	identities := []AssetIdentity{
		{
			Kind:   "asn",
			Key:    "origin",
			Value:  "64500",
			Data:   map[string]any{"prefix": "192.0.2.0/24"},
			Source: "team-cymru",
		},
		{
			Kind:   "organization",
			Key:    "asn:64500",
			Value:  "Example Network",
			Data:   map[string]any{"asn": "64500"},
			Source: "team-cymru",
		},
	}
	if err := as.ReplaceAssetIdentitySet(assetID, identities); err != nil {
		t.Fatal(err)
	}
	if err := as.UpsertAssetRelationship(AssetRelationship{
		FromAssetID: assetID,
		ToKey:       "cdn.example.net",
		Relation:    "cname_to",
		Source:      "dns",
	}); err != nil {
		t.Fatal(err)
	}

	collection, err := as.GetAssetCollection(assetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(collection.DNS) != 2 {
		t.Fatalf("dns = %+v", collection.DNS)
	}
	if len(collection.Certificates) != 1 || collection.Certificates[0].Issuer != "CN=Test CA" {
		t.Fatalf("certificates = %+v", collection.Certificates)
	}
	if collection.HTTP == nil || collection.HTTP.Server != "nginx" || collection.HTTP.StatusCode == nil {
		t.Fatalf("http = %+v", collection.HTTP)
	}
	if len(collection.Services) != 1 || collection.Services[0].Product != "nginx" {
		t.Fatalf("services = %+v", collection.Services)
	}
	if len(collection.Identities) != 2 {
		t.Fatalf("identities = %+v", collection.Identities)
	}
	if err := as.ReplaceAssetIdentitySet(assetID, identities); err != nil {
		t.Fatal(err)
	}
	collection, err = as.GetAssetCollection(assetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(collection.Identities) != 2 {
		t.Fatalf("identities after replace = %+v", collection.Identities)
	}
	if len(collection.Relationships) != 1 || collection.Relationships[0].Relation != "cname_to" {
		t.Fatalf("relationships = %+v", collection.Relationships)
	}

	// A second collection pass replaces only this source's DNS rows.
	if err := as.ReplaceAssetDNSRecords(assetID, "enrich", []AssetDNSRecord{
		{Name: domain, RecordType: "A", Value: "192.0.2.11"},
	}); err != nil {
		t.Fatal(err)
	}
	collection, err = as.GetAssetCollection(assetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(collection.DNS) != 1 || collection.DNS[0].Value != "192.0.2.11" {
		t.Fatalf("dns after replace = %+v", collection.DNS)
	}
}

func TestResolveAssetRelationships(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	suffix := time.Now().UnixNano()
	as := d.Assets()
	sourceDomain := fmt.Sprintf("rel-source-%d.example.com", suffix)
	sourceID, err := as.UpsertRootDomain(UpsertRootDomainReq{Domain: sourceDomain})
	if err != nil {
		t.Fatal(err)
	}
	targetDomain := fmt.Sprintf("rel-target-%d.example.com", suffix)
	targetID, err := as.UpsertSubdomain(UpsertSubdomainReq{Domain: targetDomain})
	if err != nil {
		t.Fatal(err)
	}
	serviceURL := fmt.Sprintf("https://rel-service-%d.example.com/", suffix)
	serviceID, err := as.UpsertHTTPService(UpsertHTTPServiceReq{URL: serviceURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM assets WHERE id = ANY($1::bigint[])`, []int64{sourceID, targetID, serviceID})
	})

	if err := as.UpsertAssetRelationship(AssetRelationship{
		FromAssetID: sourceID, ToKey: targetDomain, Relation: "cname_to", Source: "dns",
	}); err != nil {
		t.Fatal(err)
	}
	if err := as.UpsertAssetRelationship(AssetRelationship{
		FromAssetID: sourceID, ToKey: serviceURL, Relation: "redirects_to", Source: "http",
	}); err != nil {
		t.Fatal(err)
	}
	resolved, err := as.ResolveAssetRelationships(50)
	if err != nil {
		t.Fatal(err)
	}
	if resolved < 2 {
		t.Fatalf("resolved = %d, want at least 2", resolved)
	}
	rels, err := as.ListAssetRelationships(sourceID)
	if err != nil {
		t.Fatal(err)
	}
	linked := map[string]int64{}
	for _, rel := range rels {
		if rel.ToAssetID != nil {
			linked[rel.Relation] = *rel.ToAssetID
		}
	}
	if linked["cname_to"] != targetID {
		t.Fatalf("cname_to target = %v, want %d", linked["cname_to"], targetID)
	}
	if linked["redirects_to"] != serviceID {
		t.Fatalf("redirects_to target = %v, want %d", linked["redirects_to"], serviceID)
	}
}

func TestCollectionBackfillCandidates(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	suffix := time.Now().UnixNano()
	as := d.Assets()
	completion := d.Completion()
	companyID, _, _, _, _, err := d.Companies().CreateCompanyWithScope(
		fmt.Sprintf("Backfill %d", suffix),
		"",
		[]ScopeInput{{Kind: "domain", Value: fmt.Sprintf("backfill-%d.example.com", suffix)}},
		"test",
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	domain := fmt.Sprintf("backfill-%d.example.com", suffix)
	dnsID, err := as.UpsertSubdomain(UpsertSubdomainReq{Domain: domain})
	if err != nil {
		t.Fatal(err)
	}
	serviceURL := fmt.Sprintf("https://backfill-svc-%d.example.com/", suffix)
	httpID, err := as.UpsertHTTPService(UpsertHTTPServiceReq{URL: serviceURL})
	if err != nil {
		t.Fatal(err)
	}
	orphanURL := fmt.Sprintf("https://backfill-orphan-%d.example.com/", suffix)
	orphanHTTPID, err := as.UpsertHTTPService(UpsertHTTPServiceReq{URL: orphanURL})
	if err != nil {
		t.Fatal(err)
	}
	ipID, err := as.UpsertIP(UpsertIPReq{IP: fmt.Sprintf("198.51.100.%d", suffix%200+10)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM assets WHERE id = ANY($1::bigint[])`, []int64{dnsID, httpID, orphanHTTPID, ipID})
		_, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, companyID)
	})
	task, err := d.CreateTask(fmt.Sprintf("backfill-http-%d", suffix), "backfill test", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	if _, err := d.Exec(`UPDATE assets SET task_ids=ARRAY[$2::bigint] WHERE id=$1`, httpID, task.ID); err != nil {
		t.Fatal(err)
	}

	domainIdentityID, err := as.UpsertRootDomain(UpsertRootDomainReq{
		Domain: fmt.Sprintf("rdap-backfill-%d.example.com", suffix),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM assets WHERE id=$1`, domainIdentityID)
	})
	if _, err := d.Exec(`
UPDATE assets SET company_id=$1, company_source='explicit'
WHERE id = ANY($2::bigint[])`,
		companyID, []int64{dnsID, httpID, orphanHTTPID, ipID, domainIdentityID}); err != nil {
		t.Fatal(err)
	}

	for _, item := range []struct {
		kind string
		id   int64
	}{{"dns", dnsID}, {"http", httpID}, {"http", orphanHTTPID}, {"identity", ipID}} {
		if err := completion.Reset(item.kind, item.id); err != nil {
			t.Fatal(err)
		}
		if err := completion.MarkDone(item.kind, item.id); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec(`
UPDATE asset_completion SET last_attempt_at=now() - interval '30 days'
WHERE asset_id=$1 AND kind=$2`, item.id, item.kind); err != nil {
			t.Fatal(err)
		}
	}

	dns, httpIDs, identity, discovery, err := as.CollectionBackfillCandidates(companyID, 50, 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !containsID(dns, dnsID) {
		t.Fatalf("dns candidates = %v, want %d", dns, dnsID)
	}
	if !containsID(httpIDs, httpID) {
		t.Fatalf("http candidates = %v, want %d", httpIDs, httpID)
	}
	if containsID(httpIDs, orphanHTTPID) {
		t.Fatalf("http candidates = %v, must exclude asset without a live task %d", httpIDs, orphanHTTPID)
	}
	if !containsID(identity, ipID) {
		t.Fatalf("identity candidates = %v, want %d", identity, ipID)
	}
	if !containsID(identity, domainIdentityID) {
		t.Fatalf("identity candidates = %v, want domain %d", identity, domainIdentityID)
	}
	if !containsID(discovery, domainIdentityID) {
		t.Fatalf("discovery candidates = %v, want root domain %d", discovery, domainIdentityID)
	}
}

func TestClaimIdentityIncludesDomains(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	suffix := time.Now().UnixNano()
	domain := fmt.Sprintf("rdap-claim-%d.example.com", suffix)
	id, err := d.Assets().UpsertSubdomain(UpsertSubdomainReq{Domain: domain})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM assets WHERE id=$1`, id)
	})
	if _, err := d.Exec(`
DELETE FROM asset_completion WHERE asset_id=$1 AND kind='identity'`, id); err != nil {
		t.Fatal(err)
	}
	candidates, err := d.Completion().ClaimIdentity(500, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range candidates {
		if item.AssetID == id {
			if item.Domain != domain {
				t.Fatalf("domain = %q, want %q", item.Domain, domain)
			}
			return
		}
	}
	t.Fatalf("asset %d (%s) was not claimed", id, domain)
}

func TestExternalDiscoveryProvenance(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	suffix := time.Now().UnixNano()
	root := fmt.Sprintf("discovery-%d.example.com", suffix)
	ctHost := "ct." + root
	pdnsHost := "pdns." + root
	pdnsIP := fmt.Sprintf("198.51.100.%d", suffix%200+10)
	as := d.Assets()
	ctID, err := as.WithSource(AssetProvenanceInput{
		SourceKind: AssetSourceCT,
		SourceRef:  "certificate-transparency:certspotter",
		Engine:     "certspotter",
		ExternalID: "cert-1",
	}).UpsertSubdomain(UpsertSubdomainReq{Domain: ctHost})
	if err != nil {
		t.Fatal(err)
	}
	pdnsID, err := as.WithSource(AssetProvenanceInput{
		SourceKind: AssetSourcePassiveDNS,
		SourceRef:  "passive-dns:hackertarget",
		Engine:     "hackertarget",
		ExternalID: pdnsHost,
	}).UpsertSubdomain(UpsertSubdomainReq{
		Domain: pdnsHost, RecordType: "A", RecordValue: []string{pdnsIP},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM assets WHERE domain = ANY($1::text[])`, []string{root, ctHost, pdnsHost})
		_, _ = d.Exec(`DELETE FROM assets WHERE ip = $1`, pdnsIP)
	})

	for _, item := range []struct {
		id   int64
		kind string
	}{{ctID, AssetSourceCT}, {pdnsID, AssetSourcePassiveDNS}} {
		rows, err := as.ListAssetProvenance(item.id)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range rows {
			if row.SourceKind == item.kind {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("asset %d provenance = %+v, want %s", item.id, rows, item.kind)
		}
	}
}

func containsID(ids []int64, want int64) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}
