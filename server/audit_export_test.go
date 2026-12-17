package server

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/LCUstiEcho/suncrow/db"
)

func TestAdminAuditCSVExport(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	defer m.Close()
	if m.pg == nil {
		db.SkipNoPG(t)
	}
	td := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	prevOut := setupTokenOut
	setupTokenOut = io.Discard
	defer func() { setupTokenOut = prevOut }()
	s := New(ctx, m, td, td, td)
	defer stopTestServer(t, s, cancel)
	h := s.Handler()

	username := fmt.Sprintf("audit-export-admin-%d", time.Now().UnixNano())
	hash, err := bcrypt.GenerateFromPassword([]byte("audit-export-pass-1"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := m.pg.CreateUser(db.NewUser{
		Username: username, PasswordHash: string(hash), Role: db.UserRoleAdmin,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.pg.Exec(`DELETE FROM users WHERE id=$1`, admin.ID) })
	login := doAPI(t, h, http.MethodPost, "/api/auth/login", "",
		fmt.Sprintf(`{"username":%q,"password":"audit-export-pass-1"}`, username))
	if login.Code != http.StatusOK {
		t.Fatalf("login = %d %s", login.Code, login.Body.String())
	}
	var loginOut struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &loginOut); err != nil || loginOut.Token == "" {
		t.Fatalf("login response = %s, %v", login.Body.String(), err)
	}
	token := loginOut.Token

	suffix := fmt.Sprint(time.Now().UnixNano())
	authTarget := "audit-auth-" + suffix
	formulaTarget := "=SUM(" + suffix + ")"
	truncTarget := "audit-trunc-" + suffix
	targets := []string{authTarget, formulaTarget, truncTarget}
	t.Cleanup(func() {
		for _, target := range targets {
			_, _ = m.pg.Exec(`DELETE FROM audit_events WHERE target=$1`, target)
		}
	})
	record := func(action, target, actor string, after map[string]any) {
		t.Helper()
		if err := m.pg.RecordUserAudit(nil, actor, action, target, nil, after, "203.0.113.9"); err != nil {
			t.Fatal(err)
		}
	}
	record("auth.login", authTarget, "alice", map[string]any{"result": "success", "method": "password"})
	record("auth.login_failed", authTarget, "anonymous", map[string]any{"result": "failure", "reason": "invalid_credentials"})
	record("user.update", formulaTarget, "admin", map[string]any{"role": "operator"})
	record("user.update", truncTarget, "admin", map[string]any{"role": "operator"})
	record("user.update", truncTarget, "admin", map[string]any{"role": "viewer"})

	authPath := "/api/admin/auth-audit/export?query=" + url.QueryEscape(authTarget) + "&result=success"
	authRec := doAPI(t, h, http.MethodGet, authPath, token, "")
	if authRec.Code != http.StatusOK {
		t.Fatalf("auth export = %d %s", authRec.Code, authRec.Body.String())
	}
	if got := authRec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Fatalf("auth export Content-Type = %q", got)
	}
	if got := authRec.Header().Get("Content-Disposition"); !strings.Contains(got, "suncrow-login-audit-") {
		t.Fatalf("auth export Content-Disposition = %q", got)
	}
	if authRec.Header().Get("X-SUNCROW-Audit-Truncated") != "" {
		t.Fatalf("auth export unexpectedly truncated")
	}
	authRows, err := csv.NewReader(strings.NewReader(authRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(authRows) < 2 {
		t.Fatalf("auth export rows = %v, want header and one login", authRows)
	}
	if authRec.Header().Get("X-SUNCROW-Audit-Exported") != strconv.Itoa(len(authRows)-1) {
		t.Fatalf("auth export count header = %q, rows = %d", authRec.Header().Get("X-SUNCROW-Audit-Exported"), len(authRows)-1)
	}
	for _, row := range authRows[1:] {
		if row[3] != "auth.login" || row[4] != authTarget {
			t.Fatalf("auth export row = %v, want auth.login for %q", row, authTarget)
		}
	}

	accountPath := "/api/admin/audit/export?scope=user&target=" + url.QueryEscape(formulaTarget)
	accountRec := doAPI(t, h, http.MethodGet, accountPath, token, "")
	if accountRec.Code != http.StatusOK {
		t.Fatalf("account export = %d %s", accountRec.Code, accountRec.Body.String())
	}
	accountRows, err := csv.NewReader(strings.NewReader(accountRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(accountRows) != 2 {
		t.Fatalf("account export rows = %v, want header and one user.update", accountRows)
	}
	if accountRows[1][3] != "user.update" || accountRows[1][4] != "'"+formulaTarget {
		t.Fatalf("formula target was not neutralised: %v", accountRows[1])
	}

	if bad := doAPI(t, h, http.MethodGet, "/api/admin/audit/export?scope=bogus", token, ""); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad scope export = %d %s, want 400", bad.Code, bad.Body.String())
	}

	oldMax := auditExportMaxRows
	auditExportMaxRows = 1
	truncRec := doAPI(t, h, http.MethodGet,
		"/api/admin/audit/export?scope=user&target="+url.QueryEscape(truncTarget), token, "")
	auditExportMaxRows = oldMax
	if truncRec.Code != http.StatusOK {
		t.Fatalf("truncated export = %d %s", truncRec.Code, truncRec.Body.String())
	}
	if truncRec.Header().Get("X-SUNCROW-Audit-Truncated") != "true" {
		t.Fatalf("truncated export header = %q", truncRec.Header().Get("X-SUNCROW-Audit-Truncated"))
	}
	truncRows, err := csv.NewReader(strings.NewReader(truncRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(truncRows) != 2 {
		t.Fatalf("truncated export rows = %d, want header + one row", len(truncRows))
	}
}
