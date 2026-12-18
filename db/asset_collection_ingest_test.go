package db

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/scan"
	"github.com/LCUstiEcho/suncrow/scan/fofa"
	"github.com/LCUstiEcho/suncrow/scan/ingest"
)

func TestApplyObservationCollectionPersistsStructuredDetails(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	suffix := time.Now().UnixNano()
	host := fmt.Sprintf("collection-scan-%d.example.com", suffix)
	url := "https://" + host + "/"
	as := d.Assets()
	assetID, err := as.UpsertHTTPService(UpsertHTTPServiceReq{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM assets WHERE id=$1`, assetID) })

	status := 200
	payload := &scan.ObservationPayload{
		Asset: &ingest.Asset{
			Type:        "service",
			URL:         url,
			FinalURL:    url,
			StatusCode:  &status,
			WebServer:   "nginx/1.24",
			ContentType: "text/html; charset=utf-8",
			IP:          "203.0.113.77",
			Technologies: []string{
				"nginx",
			},
			ResponseHeaders: map[string][]string{
				"Server":           {"nginx/1.24"},
				"Content-Type":     {"text/html; charset=utf-8"},
				"X-Frame-Options":  {"DENY"},
				"Set-Cookie":       {"session=secret"},
				"X-Request-Secret": {"top-secret"},
			},
			DNSRecords: []ingest.DNSRecord{
				{Name: host, RecordType: "A", Value: "203.0.113.77"},
				{Name: host, RecordType: "CNAME", Value: "edge.example.net"},
			},
		},
		TLS: json.RawMessage(`{
			"version":"TLSv1.3",
			"cipher":"TLS_AES_128_GCM_SHA256",
			"subject_dn":"CN=` + host + `",
			"issuer_dn":"CN=Test CA",
			"serial":"42",
			"sans":["` + host + `"],
			"not_before":"2026-01-01T00:00:00Z",
			"not_after":"2027-01-01T00:00:00Z",
			"fingerprint_hash":{"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
		}`),
	}
	for i := 0; i < 2; i++ {
		if err := applyObservationCollectionTx(as, assetID, payload, "httpx", "scan"); err != nil {
			t.Fatal(err)
		}
	}

	collection, err := as.GetAssetCollection(assetID)
	if err != nil {
		t.Fatal(err)
	}
	if collection.HTTP == nil {
		t.Fatal("HTTP detail was not persisted")
	}
	if collection.HTTP.Server != "nginx/1.24" || collection.HTTP.ContentType != "text/html; charset=utf-8" {
		t.Fatalf("HTTP detail = %+v", collection.HTTP)
	}
	if got := collection.HTTP.Headers["set-cookie"]; got != "[redacted]" {
		t.Fatalf("set-cookie = %q, want redacted", got)
	}
	if got := collection.HTTP.Headers["x-request-secret"]; got != "[redacted]" {
		t.Fatalf("secret header = %q, want redacted", got)
	}
	if got := collection.HTTP.SecurityHeaders["x-frame-options"]; got != "DENY" {
		t.Fatalf("security headers = %+v", collection.HTTP.SecurityHeaders)
	}
	if got := collection.HTTP.TLS["version"]; got != "TLSv1.3" {
		t.Fatalf("TLS = %+v", collection.HTTP.TLS)
	}
	if len(collection.Certificates) != 1 || collection.Certificates[0].Issuer != "CN=Test CA" {
		t.Fatalf("certificates = %+v", collection.Certificates)
	}
	if len(collection.Services) != 1 {
		t.Fatalf("services = %+v", collection.Services)
	}
	svc := collection.Services[0]
	if svc.Port != 443 || svc.ServiceName != "https" || svc.Product != "nginx" || svc.Version != "1.24" {
		t.Fatalf("service detail = %+v", svc)
	}
	if len(collection.DNS) != 2 {
		t.Fatalf("dns records = %+v", collection.DNS)
	}
	foundCNAME := false
	for _, rel := range collection.Relationships {
		if rel.Relation == "cname_to" && rel.ToKey == "edge.example.net" {
			foundCNAME = true
		}
	}
	if !foundCNAME {
		t.Fatalf("relationships = %+v, missing cname_to", collection.Relationships)
	}
}

func TestClaimHTTPIncludesKnownStatusWithoutDetail(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	suffix := time.Now().UnixNano()
	host := fmt.Sprintf("claim-http-%d.example.com", suffix)
	url := "https://" + host + "/"
	as := d.Assets()
	assetID, err := as.UpsertHTTPService(UpsertHTTPServiceReq{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM asset_completion WHERE asset_id=$1`, assetID)
		_, _ = d.Exec(`DELETE FROM assets WHERE id=$1`, assetID)
	})
	task, err := d.CreateTask(fmt.Sprintf("claim-http-%d", suffix), "collection test", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	taskID := task.ID
	status := 200
	if _, err := d.Exec(`
UPDATE assets SET status_code=$2, task_ids=ARRAY[$3::bigint] WHERE id=$1`, assetID, status, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM asset_completion WHERE asset_id=$1 AND kind='http'`, assetID); err != nil {
		t.Fatal(err)
	}

	candidates, err := d.Completion().ClaimHTTP(500, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !containsID(candidateIDs(candidates), assetID) {
		t.Fatalf("asset %d with status but no HTTP detail was not claimed", assetID)
	}

	if err := as.UpsertAssetHTTPDetail(AssetHTTPDetail{
		AssetID: assetID, URL: url, FinalURL: url, StatusCode: &status,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
UPDATE asset_completion
SET state='done', next_attempt_at=now() + interval '1 hour'
WHERE asset_id=$1 AND kind='http'`, assetID); err != nil {
		t.Fatal(err)
	}
	candidates, err = d.Completion().ClaimHTTP(500, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if containsID(candidateIDs(candidates), assetID) {
		t.Fatalf("asset %d was claimed again even though HTTP detail exists", assetID)
	}
}

func candidateIDs(candidates []CompletionCandidate) []int64 {
	out := make([]int64, 0, len(candidates))
	for _, item := range candidates {
		out = append(out, item.AssetID)
	}
	return out
}

func TestFOFAImportMaterializesStructuredCollection(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("fofa-collection-%d", time.Now().UnixNano()), "")
	if err != nil {
		t.Fatal(err)
	}
	seed := time.Now().UnixNano()
	root := fmt.Sprintf("fofa-collection-%d.test", seed)
	host := "app." + root
	cname := "cdn." + root
	ip := fmt.Sprintf("203.0.113.%d", seed%200+1)
	url := "https://" + host
	defer func() {
		_, _ = d.Exec(`DELETE FROM asset_source_runs WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM assets WHERE domain IN ($1,$4) OR root_domain IN ($1,$4) OR url=$2 OR ip=$3`, host, url, ip, root)
		_, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, companyID)
	}()
	store := d.AssetSources()
	run, err := store.CreateRun(CreateAssetSourceRunReq{
		CompanyID: companyID, Query: `domain="` + root + `"`,
		Fields: []string{"host", "ip", "port", "protocol", "header", "cname", "cert", "product", "banner", "os", "jarm"},
		Page:   1, Size: 10, CreatedBy: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	certPEM := testCollectionCertificatePEM(t, host)
	if err := store.InsertRunItems(run.ID, []fofa.Item{
		{
			ExternalID: "collection-1",
			Host:       "https://" + host,
			IP:         ip,
			Port:       443,
			Protocol:   "https",
			Title:      "FOFA Collection",
			Server:     "fofa-nginx",
			Raw: map[string]string{
				"host":     "https://" + host,
				"domain":   root,
				"ip":       ip,
				"port":     "443",
				"protocol": "https",
				"server":   "fofa-nginx",
				"header": "HTTP/1.1 200 OK\r\nServer: fofa-nginx\r\nContent-Type: text/html\r\n" +
					"Content-Length: 321\r\nX-Frame-Options: DENY\r\nSet-Cookie: sid=secret\r\n",
				"cname":   cname,
				"cert":    certPEM,
				"product": "nginx",
				"banner":  "HTTP/1.0 200 OK",
				"os":      "Linux",
				"jarm":    "test-jarm",
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishRun(run.ID, 1, 1, 1, ""); err != nil {
		t.Fatal(err)
	}
	result, err := store.ImportRun(ImportAssetSourceRunReq{
		RunID: run.ID, CompanyID: companyID, ConfirmAuthorized: true, CreatedBy: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Imported != 1 || len(result.AssetIDs) != 1 {
		t.Fatalf("import result = %+v", result)
	}
	serviceID := result.AssetIDs[0]
	collection, err := d.Assets().GetAssetCollection(serviceID)
	if err != nil {
		t.Fatal(err)
	}
	if collection.HTTP == nil {
		t.Fatal("FOFA HTTP detail missing")
	}
	if collection.HTTP.Server != "fofa-nginx" || collection.HTTP.Headers["set-cookie"] != "[redacted]" {
		t.Fatalf("FOFA HTTP detail = %+v", collection.HTTP)
	}
	if collection.HTTP.SecurityHeaders["x-frame-options"] != "DENY" {
		t.Fatalf("FOFA security headers = %+v", collection.HTTP.SecurityHeaders)
	}
	if collection.HTTP.TLS["jarm"] != "test-jarm" {
		t.Fatalf("FOFA TLS = %+v", collection.HTTP.TLS)
	}
	if len(collection.Certificates) != 1 || collection.Certificates[0].Subject != "CN="+host {
		t.Fatalf("FOFA certificates = %+v", collection.Certificates)
	}
	if len(collection.Services) != 1 || collection.Services[0].Port != 443 {
		t.Fatalf("FOFA services = %+v", collection.Services)
	}
	svc := collection.Services[0]
	if svc.Product != "nginx" || svc.OS != "Linux" || svc.Banner == "" {
		t.Fatalf("FOFA service = %+v", svc)
	}

	var hostID int64
	if err := d.QueryRow(`SELECT id FROM assets WHERE type='subdomain' AND domain=$1`, host).Scan(&hostID); err != nil {
		t.Fatal(err)
	}
	hostCollection, err := d.Assets().GetAssetCollection(hostID)
	if err != nil {
		t.Fatal(err)
	}
	foundA, foundCNAME := false, false
	for _, record := range hostCollection.DNS {
		if record.RecordType == "A" && record.Value == ip {
			foundA = true
		}
		if record.RecordType == "CNAME" && record.Value == cname {
			foundCNAME = true
		}
	}
	if !foundA || !foundCNAME {
		t.Fatalf("FOFA DNS records = %+v", hostCollection.DNS)
	}
	if len(hostCollection.Relationships) == 0 || hostCollection.Relationships[0].Relation != "cname_to" {
		t.Fatalf("FOFA relationships = %+v", hostCollection.Relationships)
	}
	var materialized bool
	if err := d.QueryRow(`SELECT collection_materialized_at IS NOT NULL FROM asset_source_run_items WHERE run_id=$1`, run.ID).Scan(&materialized); err != nil {
		t.Fatal(err)
	}
	if !materialized {
		t.Fatal("source run item was not marked as materialized")
	}
}

func testCollectionCertificatePEM(t *testing.T, host string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}
