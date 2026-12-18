package db

import (
	"fmt"
	"testing"
	"time"
)

func TestAssetSourcePriorityMatchesGo(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	for kind, want := range assetSourcePriorities {
		var got int
		if err := d.QueryRow(`SELECT asset_source_priority($1)`, kind).Scan(&got); err != nil {
			t.Fatalf("asset_source_priority(%q): %v", kind, err)
		}
		if got != want {
			t.Errorf("asset_source_priority(%q) = %d, want Go value %d", kind, got, want)
		}
	}

	for source, want := range map[string]int{
		"enrich":      90,
		"httpx":       85,
		"fofa":        40,
		"hunter":      38,
		"import":      30,
		"passive_dns": 24,
		"manual":      100,
	} {
		var got int
		if err := d.QueryRow(`SELECT asset_collection_source_priority($1)`, source).Scan(&got); err != nil {
			t.Fatalf("asset_collection_source_priority(%q): %v", source, err)
		}
		if got != want {
			t.Errorf("asset_collection_source_priority(%q) = %d, want %d", source, got, want)
		}
	}
}

func TestRecordAssetProvenanceUsesUnifiedPriority(t *testing.T) {
	d, assets, _ := testSetup(t)
	defer d.Close()

	suffix := time.Now().UnixNano()
	id, err := assets.UpsertRootDomain(UpsertRootDomainReq{
		Domain: fmt.Sprintf("priority-%d.example.com", suffix),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer deleteAsset(d, id)

	steps := []struct {
		kind string
		ref  string
		want string
	}{
		{AssetSourceFOFA, "fofa:run:1", AssetSourceFOFA},
		{AssetSourceHunter, "hunter:run:1", AssetSourceFOFA},
		{AssetSourceICP, "icp:1", AssetSourceFOFA},
		{AssetSourceCollector, "collector:1", AssetSourceCollector},
		{AssetSourceTraffic, "traffic:1", AssetSourceTraffic},
		{AssetSourceAppStore, "appstore:1", AssetSourceTraffic},
		{AssetSourceScan, "scan_job:1/run:1", AssetSourceScan},
		{AssetSourceManual, "api", AssetSourceManual},
	}
	for _, step := range steps {
		if err := assets.RecordAssetProvenance(id, AssetProvenanceInput{
			SourceKind: step.kind,
			SourceRef:  step.ref,
		}); err != nil {
			t.Fatalf("record %s: %v", step.kind, err)
		}
		var gotKind, gotRef string
		if err := d.QueryRow(`SELECT primary_source_kind, primary_source_ref FROM assets WHERE id=$1`, id).
			Scan(&gotKind, &gotRef); err != nil {
			t.Fatal(err)
		}
		if gotKind != step.want {
			t.Fatalf("after %s primary_source_kind = %q, want %q", step.kind, gotKind, step.want)
		}
	}
}

func TestStructuredCollectionSourcePriority(t *testing.T) {
	d, assets, _ := testSetup(t)
	defer d.Close()

	suffix := time.Now().UnixNano()
	host := fmt.Sprintf("priority-collection-%d.test", suffix)
	url := "https://" + host + "/"
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM assets WHERE domain=$1 OR root_domain=$1 OR url=$2`, host, url)
	})

	scanStore := assets.WithSource(AssetProvenanceInput{
		SourceKind: AssetSourceScan,
		SourceRef:  "scan_job:1/run:1",
		Engine:     "httpx",
	})
	scanStatus, scanDetailStatus := 200, 200
	id, err := scanStore.UpsertHTTPService(UpsertHTTPServiceReq{
		URL:         url,
		StatusCode:  &scanStatus,
		PageTitle:   "scan-title",
		FaviconMMH3: "scan-fav",
		Product:     "nginx",
		Version:     "1.24",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := scanStore.UpsertAssetHTTPDetail(AssetHTTPDetail{
		AssetID:    id,
		URL:        url,
		FinalURL:   url,
		StatusCode: &scanDetailStatus,
		Server:     "nginx-scan",
		Source:     "httpx",
	}); err != nil {
		t.Fatal(err)
	}
	if err := scanStore.UpsertAssetService(AssetServiceDetail{
		AssetID: id, Port: 443, Protocol: "tcp", ServiceName: "https",
		Product: "nginx", Version: "1.24", Source: "httpx",
	}); err != nil {
		t.Fatal(err)
	}

	fofaStore := assets.WithSource(AssetProvenanceInput{
		SourceKind: AssetSourceFOFA,
		SourceRef:  "fofa:run:1",
		Engine:     "fofa",
	})
	fofaStatus := 404
	if _, err := fofaStore.UpsertHTTPService(UpsertHTTPServiceReq{
		URL:         url,
		StatusCode:  &fofaStatus,
		PageTitle:   "fofa-title",
		FaviconMMH3: "fofa-fav",
		Product:     "fofa-product",
		Version:     "9.9",
	}); err != nil {
		t.Fatal(err)
	}
	if err := fofaStore.UpsertAssetHTTPDetail(AssetHTTPDetail{
		AssetID:    id,
		URL:        url,
		FinalURL:   url,
		StatusCode: &fofaStatus,
		Server:     "fofa-server",
		Source:     "fofa",
	}); err != nil {
		t.Fatal(err)
	}
	if err := fofaStore.UpsertAssetService(AssetServiceDetail{
		AssetID: id, Port: 443, Protocol: "tcp", ServiceName: "https",
		Product: "fofa-product", Version: "9.9", Source: "fofa",
	}); err != nil {
		t.Fatal(err)
	}

	var status int
	var title, favicon, product, version, primaryKind string
	if err := d.QueryRow(`
SELECT status_code, page_title, favicon_mmh3, service_product, service_version, primary_source_kind
FROM assets WHERE id=$1`, id).Scan(&status, &title, &favicon, &product, &version, &primaryKind); err != nil {
		t.Fatal(err)
	}
	if status != 200 || title != "scan-title" || favicon != "scan-fav" {
		t.Fatalf("FOFA overrode scan summary: status=%d title=%q favicon=%q", status, title, favicon)
	}
	if product != "nginx" || version != "1.24" {
		t.Fatalf("FOFA overrode scan service summary: product=%q version=%q", product, version)
	}
	if primaryKind != AssetSourceScan {
		t.Fatalf("primary_source_kind = %q, want scan", primaryKind)
	}
	httpDetail, err := assets.GetAssetHTTPDetail(id)
	if err != nil {
		t.Fatal(err)
	}
	if httpDetail == nil || httpDetail.Server != "nginx-scan" || httpDetail.Source != "httpx" {
		t.Fatalf("FOFA overrode HTTP detail: %+v", httpDetail)
	}
	if httpDetail.StatusCode == nil || *httpDetail.StatusCode != 200 {
		t.Fatalf("HTTP detail status = %v, want 200", httpDetail.StatusCode)
	}
	services, err := assets.ListAssetServices(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(services) != 1 || services[0].Product != "nginx" || services[0].Version != "1.24" || services[0].Source != "httpx" {
		t.Fatalf("FOFA overrode service detail: %+v", services)
	}

	// A higher-priority direct probe may replace the scan-owned service row.
	if err := assets.UpsertAssetService(AssetServiceDetail{
		AssetID: id, Port: 443, Protocol: "tcp", ServiceName: "https",
		Product: "nginx", Version: "1.25", Source: "enrich",
	}); err != nil {
		t.Fatal(err)
	}
	services, err = assets.ListAssetServices(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(services) != 1 || services[0].Version != "1.25" || services[0].Source != "enrich" {
		t.Fatalf("enrich did not replace scan service: %+v", services)
	}

	// Manual data outranks scan; FOFA still cannot override it.
	manualStore := assets.WithSource(AssetProvenanceInput{SourceKind: AssetSourceManual, SourceRef: "api"})
	manualStatus := 201
	if _, err := manualStore.UpsertHTTPService(UpsertHTTPServiceReq{
		URL:        url,
		StatusCode: &manualStatus,
		PageTitle:  "manual-title",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fofaStore.UpsertHTTPService(UpsertHTTPServiceReq{
		URL:        url,
		StatusCode: &fofaStatus,
		PageTitle:  "fofa-again",
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT status_code, page_title, primary_source_kind FROM assets WHERE id=$1`, id).
		Scan(&status, &title, &primaryKind); err != nil {
		t.Fatal(err)
	}
	if status != 201 || title != "manual-title" || primaryKind != AssetSourceManual {
		t.Fatalf("manual precedence broken: status=%d title=%q source=%q", status, title, primaryKind)
	}

	// DNS rows are source-owned: FOFA cannot claim or overwrite enrich's copy.
	ttl := 600
	if err := assets.UpsertAssetDNSRecord(id, "enrich", AssetDNSRecord{
		Name: host, RecordType: "A", Value: "192.0.2.50",
	}); err != nil {
		t.Fatal(err)
	}
	if err := assets.UpsertAssetDNSRecord(id, "fofa", AssetDNSRecord{
		Name: host, RecordType: "A", Value: "192.0.2.50", TTL: &ttl,
	}); err != nil {
		t.Fatal(err)
	}
	dns, err := assets.ListAssetDNSRecords(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(dns) != 1 || dns[0].Source != "enrich" || dns[0].TTL != nil {
		t.Fatalf("FOFA overwrote enrich DNS record: %+v", dns)
	}
	if err := assets.UpsertAssetDNSRecord(id, "enrich", AssetDNSRecord{
		Name: host, RecordType: "A", Value: "192.0.2.50", TTL: &ttl,
	}); err != nil {
		t.Fatal(err)
	}
	dns, err = assets.ListAssetDNSRecords(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(dns) != 1 || dns[0].TTL == nil || *dns[0].TTL != 600 {
		t.Fatalf("enrich DNS update not applied: %+v", dns)
	}

	// Certificates follow the same rule.
	fingerprint := fmt.Sprintf("fp-%d", suffix)
	if err := assets.UpsertAssetCertificate(AssetCertificate{
		AssetID: id, FingerprintSHA256: fingerprint, Subject: "CN=" + host,
		Issuer: "Issuer FOFA", Source: "fofa",
	}); err != nil {
		t.Fatal(err)
	}
	if err := scanStore.UpsertAssetCertificate(AssetCertificate{
		AssetID: id, FingerprintSHA256: fingerprint, Subject: "CN=" + host,
		Issuer: "Issuer scan", Source: "httpx",
	}); err != nil {
		t.Fatal(err)
	}
	if err := fofaStore.UpsertAssetCertificate(AssetCertificate{
		AssetID: id, FingerprintSHA256: fingerprint, Subject: "CN=" + host,
		Issuer: "Issuer FOFA again", Source: "fofa",
	}); err != nil {
		t.Fatal(err)
	}
	certs, err := assets.ListAssetCertificates(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(certs) != 1 || certs[0].Issuer != "Issuer scan" || certs[0].Source != "httpx" {
		t.Fatalf("certificate precedence broken: %+v", certs)
	}
}
