package server

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

func createRoleAPIToken(t *testing.T, h *scanAPIHarness, role string) string {
	t.Helper()
	suffix := time.Now().UnixNano()
	user, err := h.s.m.pg.CreateUser(db.NewUser{
		Username: fmt.Sprintf("c2-api-%s-%d", role, suffix),
		Role:     role,
	})
	if err != nil {
		t.Fatal(err)
	}
	expiresAt := time.Now().Add(time.Hour)
	jti := fmt.Sprintf("c2-api-%s-%d", role, suffix)
	if _, err := h.s.m.pg.CreateSession(jti, user.ID, expiresAt, "", ""); err != nil {
		t.Fatal(err)
	}
	token, err := signUserJWT(h.s.jwtKey, user.ID, jti, expiresAt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = h.s.m.pg.Exec(`DELETE FROM user_sessions WHERE user_id=$1`, user.ID)
		_, _ = h.s.m.pg.Exec(`DELETE FROM users WHERE id=$1`, user.ID)
	})
	return token
}

func TestC2PayloadAPIDefaultBeaconDownloadAndDelete(t *testing.T) {
	h := newScanAPIHarness(t)
	enableAccessToolsC2(t, h)
	f := newAccessToolFixture(t, h, "admin", true)
	provider := f.createC2Provider(t)
	payloadBytes := append([]byte("api-payload-marker-c1"), 0x00, 0x01, 0xfe, 0xff)
	svc, _, err := h.s.accessPlane()
	if err != nil {
		t.Fatal(err)
	}
	stub := &c2ControlStubAdapter{generatedData: payloadBytes}
	svc.C2 = stub

	rec, out := h.do(http.MethodPost, fmt.Sprintf("/api/c2/providers/%d/payloads", provider.ID), h.token, map[string]any{
		"name":   "api-beacon",
		"os":     "linux",
		"arch":   "amd64",
		"c2_url": "http://127.0.0.1:9090",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create payload = %d %s", rec.Code, rec.Body.String())
	}
	assertNoC2Secrets(t, rec.Body.String(), payloadBytes)
	payloadID, ok := out["id"].(float64)
	if !ok || payloadID <= 0 {
		t.Fatalf("create payload response = %s", rec.Body.String())
	}
	if out["is_beacon"] != true {
		t.Fatalf("is_beacon = %v, want default true: %s", out["is_beacon"], rec.Body.String())
	}
	if interval, _ := out["beacon_interval_seconds"].(float64); interval != 60 {
		t.Fatalf("beacon_interval_seconds = %v, want 60: %s", out["beacon_interval_seconds"], rec.Body.String())
	}
	if out["source"] != "human" {
		t.Fatalf("source = %v, want human: %s", out["source"], rec.Body.String())
	}
	id := int64(payloadID)

	for _, path := range []string{
		fmt.Sprintf("/api/c2/payloads?company=%d", f.companyID),
		fmt.Sprintf("/api/c2/payloads/%d", id),
	} {
		rec, _ = h.do(http.MethodGet, path, h.token, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
		assertNoC2Secrets(t, rec.Body.String(), payloadBytes)
	}

	download, _ := h.do(http.MethodGet, fmt.Sprintf("/api/c2/payloads/%d/download", id), h.token, nil)
	if download.Code != http.StatusOK {
		t.Fatalf("download payload = %d %s", download.Code, download.Body.String())
	}
	if got := download.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	disposition := download.Header().Get("Content-Disposition")
	if !strings.HasPrefix(disposition, "attachment;") || !strings.Contains(disposition, "implant-api-beacon.bin") {
		t.Fatalf("Content-Disposition = %q", disposition)
	}
	if got := download.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := download.Header().Get("Content-Length"); got != fmt.Sprint(len(payloadBytes)) {
		t.Fatalf("Content-Length = %q, want %d", got, len(payloadBytes))
	}
	if !bytes.Equal(download.Body.Bytes(), payloadBytes) {
		t.Fatalf("download body = %x, want %x", download.Body.Bytes(), payloadBytes)
	}
	var downloadAudits int
	if err := h.s.m.pg.QueryRow(`
SELECT count(*) FROM audit_events
WHERE company_id=$1 AND action='c2.payload.downloaded' AND after->>'id'=$2`,
		f.companyID, fmt.Sprint(id)).Scan(&downloadAudits); err != nil {
		t.Fatal(err)
	}
	if downloadAudits != 1 {
		t.Fatalf("download audit rows = %d, want 1", downloadAudits)
	}

	operatorToken := createRoleAPIToken(t, h, db.UserRoleOperator)
	rec, _ = h.do(http.MethodDelete, fmt.Sprintf("/api/c2/payloads/%d", id), operatorToken, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator delete payload = %d %s, want 403", rec.Code, rec.Body.String())
	}
	rec, _ = h.do(http.MethodGet, fmt.Sprintf("/api/c2/payloads/%d", id), h.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("payload disappeared after forbidden delete: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = h.do(http.MethodDelete, fmt.Sprintf("/api/c2/payloads/%d", id), h.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin delete payload = %d %s", rec.Code, rec.Body.String())
	}
	assertNoC2Secrets(t, rec.Body.String(), payloadBytes)
	_, _, _, _, _, _, deletedBuilds := stub.snapshot()
	if len(deletedBuilds) != 1 || deletedBuilds[0] != "api-beacon" {
		t.Fatalf("deleted builds = %v", deletedBuilds)
	}
	var deleteAudits int
	if err := h.s.m.pg.QueryRow(`
SELECT count(*) FROM audit_events
WHERE company_id=$1 AND action='c2.payload.deleted' AND after->>'id'=$2`,
		f.companyID, fmt.Sprint(id)).Scan(&deleteAudits); err != nil {
		t.Fatal(err)
	}
	if deleteAudits != 1 {
		t.Fatalf("delete audit rows = %d, want 1", deleteAudits)
	}
}

func TestC2PayloadDownloadAdminDisabledIsConflictAndNonAdminIsHidden(t *testing.T) {
	h := newScanAPIHarness(t)
	enableAccessToolsC2(t, h)
	f := newAccessToolFixture(t, h, "admin", true)
	provider := f.createC2Provider(t)
	payloadBytes := []byte("disabled-download-marker")
	svc, _, err := h.s.accessPlane()
	if err != nil {
		t.Fatal(err)
	}
	stub := &c2ControlStubAdapter{generatedData: payloadBytes}
	svc.C2 = stub

	rec, out := h.do(http.MethodPost, fmt.Sprintf("/api/c2/providers/%d/payloads", provider.ID), h.token, map[string]any{
		"name":   "disabled-download",
		"os":     "linux",
		"arch":   "amd64",
		"c2_url": "http://127.0.0.1:9091",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create payload = %d %s", rec.Code, rec.Body.String())
	}
	payloadID := int64(out["id"].(float64))
	operatorToken := createRoleAPIToken(t, h, db.UserRoleOperator)

	before, err := h.s.m.pg.AccessPlaneConfig()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.s.m.pg.SetAccessPlaneConfig(before) })
	if err := h.s.m.pg.SetAccessPlaneConfig(db.AccessPlaneConfig{
		Enabled:           false,
		C2Enabled:         true,
		TaskEgressEnabled: false,
		PolicyEpoch:       before.PolicyEpoch,
	}); err != nil {
		t.Fatal(err)
	}

	rec, _ = h.do(http.MethodGet, fmt.Sprintf("/api/c2/payloads/%d/download", payloadID), operatorToken, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator download route while access disabled = %d %s, want 403", rec.Code, rec.Body.String())
	}
	rec, _ = h.do(http.MethodGet, fmt.Sprintf("/api/c2/payloads/%d/download", payloadID), h.token, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("admin download while access disabled = %d %s, want 409", rec.Code, rec.Body.String())
	}

	direct := withPrincipal(httptest.NewRequest(http.MethodGet,
		fmt.Sprintf("/api/c2/payloads/%d/download", payloadID), nil),
		&Principal{User: &db.User{Username: "c2-operator-only", Role: db.UserRoleOperator}})
	direct.SetPathValue("id", fmt.Sprint(payloadID))
	directRec := httptest.NewRecorder()
	h.s.downloadC2Payload(directRec, direct)
	if directRec.Code != http.StatusNotFound {
		t.Fatalf("non-admin handler download while access disabled = %d %s, want 404",
			directRec.Code, directRec.Body.String())
	}
	var audits int
	if err := h.s.m.pg.QueryRow(`
SELECT count(*) FROM audit_events
WHERE company_id=$1 AND action='c2.payload.downloaded' AND after->>'id'=$2`,
		f.companyID, fmt.Sprint(payloadID)).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 0 {
		t.Fatalf("disabled download wrote %d audit row(s), want 0", audits)
	}
}
