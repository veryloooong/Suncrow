package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPAllowedCIDRsParsing(t *testing.T) {
	p, configured, err := ParseMCPAllowedCIDRs("")
	if err != nil || configured || len(p) != 0 {
		t.Fatalf("empty: p=%v configured=%v err=%v", p, configured, err)
	}
	p, configured, err = ParseMCPAllowedCIDRs("10.0.0.0/8, 203.0.113.7")
	if err != nil || !configured || len(p) != 2 {
		t.Fatalf("valid: p=%v configured=%v err=%v", p, configured, err)
	}
	if _, _, err := ParseMCPAllowedCIDRs("not-a-cidr"); err == nil {
		t.Fatal("invalid allowlist accepted")
	}
}

func TestMCPSourceAllowlist(t *testing.T) {
	prefixes, configured, err := ParseMCPAllowedCIDRs("10.0.0.0/8")
	if err != nil || !configured {
		t.Fatal(err)
	}
	s := &Server{mcpAllowed: prefixes, mcpAllowConfigured: true}
	req := httptest.NewRequest(http.MethodPost, mcpServerPath, nil)
	req.RemoteAddr = "10.1.2.3:1234"
	if !s.mcpSourceAllowed(req) {
		t.Fatal("allowed direct client refused")
	}
	req.RemoteAddr = "192.0.2.10:1234"
	if s.mcpSourceAllowed(req) {
		t.Fatal("disallowed direct client accepted")
	}
	// An untrusted peer's X-Forwarded-For must not spoof its way into the list.
	req.RemoteAddr = "192.0.2.10:1234"
	req.Header.Set("X-Forwarded-For", "10.1.2.3")
	if s.mcpSourceAllowed(req) {
		t.Fatal("untrusted X-Forwarded-For was trusted")
	}
	// A trusted proxy's X-Forwarded-For is honored.
	s.trustedProxies = mustTrusted(t, "192.0.2.10/32")
	if !s.mcpSourceAllowed(req) {
		t.Fatal("trusted proxy X-Forwarded-For not honored")
	}
	// Unconfigured keeps existing behavior.
	s2 := &Server{}
	if !s2.mcpSourceAllowed(req) {
		t.Fatal("unconfigured allowlist should allow")
	}
}

func TestMCPDenyBySource(t *testing.T) {
	prefixes, _, _ := ParseMCPAllowedCIDRs("10.0.0.0/8")
	s := &Server{mcpAllowed: prefixes, mcpAllowConfigured: true}
	req := httptest.NewRequest(http.MethodPost, mcpServerPath, strings.NewReader(`{"jsonrpc":"2.0","method":"ping"}`))
	req.RemoteAddr = "192.0.2.10:1234"
	rec := httptest.NewRecorder()
	if !s.denyMCPBySource(rec, req) {
		t.Fatal("disallowed source not denied")
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}
