package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAssetHealthAndExportAPI(t *testing.T) {
	h := newScanAPIHarness(t)
	suffix := time.Now().UnixNano()
	domain := fmt.Sprintf("asset-export-%d.example.com", suffix)
	var id int64
	if err := h.s.m.pg.QueryRow(`
INSERT INTO assets(type, domain, url, service_type, status_code, page_title, favicon_mmh3)
VALUES ('service',$1,$2,'http',200,'Export fixture','12345') RETURNING id`, domain, "https://"+domain+"/").Scan(&id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = h.s.m.pg.Exec(`DELETE FROM assets WHERE id=$1`, id) })

	rec, out := h.do(http.MethodGet, "/api/assets/health?unassigned=1", h.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("health: %d %s", rec.Code, rec.Body.String())
	}
	if total, _ := out["http_total"].(float64); total < 1 {
		t.Fatalf("http_total = %v", out["http_total"])
	}
	if total, _ := out["structured_total"].(float64); total < 1 {
		t.Fatalf("structured_total = %v", out["structured_total"])
	}
	if total, _ := out["http_detail_total"].(float64); total < 1 {
		t.Fatalf("http_detail_total = %v", out["http_detail_total"])
	}

	rec, _ = h.do(http.MethodGet, "/api/assets/export?format=csv&type=service", h.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("csv export: %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/csv") {
		t.Fatalf("csv content type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), domain) || !strings.Contains(rec.Body.String(), "id,type,company_id") {
		t.Fatalf("csv body missing fixture: %s", rec.Body.String())
	}

	rec, _ = h.do(http.MethodGet, "/api/assets/export?format=json&type=service", h.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("json export: %d %s", rec.Code, rec.Body.String())
	}
	if !jsonBodyContains(rec.Body.String(), domain) {
		t.Fatalf("json body missing fixture: %s", rec.Body.String())
	}
}

func jsonBodyContains(body, needle string) bool {
	return strings.Contains(body, `"domain":"`+needle+`"`)
}
