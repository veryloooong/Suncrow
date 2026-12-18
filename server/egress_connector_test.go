package server

import (
	"bufio"
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/link"
)

func TestTaskTunnelDeadlineKeepsClockSkewGuard(t *testing.T) {
	now := time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC)
	got := taskTunnelDeadline(now, now.Add(15*time.Minute))
	want := now.Add(5*time.Minute - 30*time.Second)
	if !got.Equal(want) {
		t.Fatalf("deadline=%s, want %s", got, want)
	}
	if !got.Before(now.Add(5 * time.Minute)) {
		t.Fatalf("deadline %s leaves no margin below the agent ceiling", got)
	}
}

func TestTaskTunnelDeadlineHonorsEarlierExpiry(t *testing.T) {
	now := time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC)
	expiresAt := now.Add(2 * time.Minute)
	if got := taskTunnelDeadline(now, expiresAt); !got.Equal(expiresAt) {
		t.Fatalf("deadline=%s, want reservation expiry %s", got, expiresAt)
	}
}

func TestTaskTunnelDeadlineSurvivesAgentClockSkew(t *testing.T) {
	now := time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC)
	req := link.ProxyRequest{
		V:             1,
		Purpose:       link.ProxyPurposeTaskEgress,
		TaskID:        "386",
		EgressToken:   "sc_egress_0123456789abcdef",
		CompanyID:     1,
		ScopeRevision: 1,
		Scheme:        "http-connect",
		Host:          "172.31.0.20",
		Port:          8080,
		ScopeCIDRs:    []string{"172.31.0.20/32"},
		RequestID:     "deadline-skew-test",
		Deadline:      taskTunnelDeadline(now, now.Add(15*time.Minute)),
	}
	if err := req.ValidateTaskProxy(now.Add(-29 * time.Second)); err != nil {
		t.Fatalf("agent with 29s clock skew rejected the request: %v", err)
	}
	if err := req.ValidateTaskProxy(now.Add(-31 * time.Second)); err == nil {
		t.Fatal("agent with 31s clock skew accepted a deadline outside the guard")
	}
}

func TestReadSOCKS5Connect(t *testing.T) {
	raw := []byte{0x05, 0x01, 0x00, 0x05, 0x01, 0x00, 0x03, 0x0b}
	raw = append(raw, []byte("dc1.corp.io")...)
	raw = append(raw, 0x01, 0xbb)
	host, port, preserved, err := readSOCKS5Connect(bufio.NewReader(bytes.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if host != "dc1.corp.io" || port != 443 {
		t.Fatalf("host=%q port=%d", host, port)
	}
	if !bytes.Equal(preserved, raw) {
		t.Fatalf("preserved bytes were altered: %x", preserved)
	}
}

func TestReadSOCKS5ConnectRejectsBIND(t *testing.T) {
	raw := []byte{0x05, 0x01, 0x00, 0x05, 0x02, 0x00, 0x01, 10, 0, 0, 1, 0, 80}
	if _, _, _, err := readSOCKS5Connect(bufio.NewReader(bytes.NewReader(raw))); err == nil {
		t.Fatal("readSOCKS5Connect accepted BIND")
	}
}

func TestAbsoluteProxyAuthority(t *testing.T) {
	req := &http.Request{
		Method: http.MethodGet,
		URL:    mustParseURL(t, "http://dc1.corp.io:8080/api"),
		Host:   "dc1.corp.io:8080",
	}
	host, port, authority, err := absoluteProxyAuthority(req)
	if err != nil {
		t.Fatal(err)
	}
	if host != "dc1.corp.io" || port != 8080 || authority != "dc1.corp.io:8080" {
		t.Fatalf("host=%q port=%d authority=%q", host, port, authority)
	}
	req.Host = "evil.example"
	if _, _, _, err := absoluteProxyAuthority(req); err == nil {
		t.Fatal("absoluteProxyAuthority accepted a mismatched Host header")
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestSanitizeProxyRequest(t *testing.T) {
	req := &http.Request{
		Header: http.Header{
			"Proxy-Authorization": {"Basic secret"},
			"Proxy-Connection":    {"keep-alive"},
			"Connection":          {"Upgrade, X-Hop"},
			"Upgrade":             {"websocket"},
			"X-Hop":               {"drop"},
			"X-Keep":              {"keep"},
		},
	}
	sanitizeProxyRequest(req)
	if req.Header.Get("Proxy-Authorization") != "" || req.Header.Get("X-Hop") != "" {
		t.Fatalf("hop-by-hop headers were not removed: %+v", req.Header)
	}
	if req.Header.Get("Upgrade") != "websocket" {
		t.Fatalf("Upgrade header was removed: %+v", req.Header)
	}
	if req.Header.Get("X-Keep") != "keep" {
		t.Fatalf("end-to-end header was removed: %+v", req.Header)
	}
}

func TestSanitizeProxyRequestDropsUpgradeWithoutConnection(t *testing.T) {
	req := &http.Request{
		Header: http.Header{
			"Upgrade": {"websocket"},
		},
	}
	sanitizeProxyRequest(req)
	if req.Header.Get("Upgrade") != "" {
		t.Fatalf("Upgrade was forwarded without a Connection: Upgrade token: %+v", req.Header)
	}
}

func TestRequestWantsUpgrade(t *testing.T) {
	cases := []struct {
		name   string
		header http.Header
		want   bool
	}{
		{"valid", http.Header{"Connection": {"keep-alive, Upgrade"}, "Upgrade": {"websocket"}}, true},
		{"missing connection", http.Header{"Upgrade": {"websocket"}}, false},
		{"missing upgrade", http.Header{"Connection": {"Upgrade"}}, false},
		{"regular", http.Header{"Connection": {"close"}}, false},
	}
	for _, tc := range cases {
		if got := requestWantsUpgrade(&http.Request{Header: tc.header}); got != tc.want {
			t.Errorf("%s: requestWantsUpgrade = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestValidateProxyRequestFraming(t *testing.T) {
	req := &http.Request{Header: http.Header{"Content-Length": {"3"}}}
	if err := validateProxyRequestFraming(req); err != nil {
		t.Fatalf("single Content-Length was rejected: %v", err)
	}
	req.Header.Add("Content-Length", "4")
	if err := validateProxyRequestFraming(req); err == nil {
		t.Fatal("duplicate Content-Length was accepted")
	}
	req = &http.Request{
		Header:           http.Header{"Content-Length": {"3"}},
		TransferEncoding: []string{"chunked"},
	}
	if err := validateProxyRequestFraming(req); err == nil {
		t.Fatal("Content-Length plus Transfer-Encoding was accepted")
	}
}

func TestSplitEgressAuthority(t *testing.T) {
	cases := []struct {
		raw  string
		host string
		port int
	}{
		{"10.10.1.5", "10.10.1.5", 443},
		{"dc1.corp.io:8443", "dc1.corp.io", 8443},
		{"[fd00::1]:443", "fd00::1", 443},
		{"[fd00::1]", "fd00::1", 443},
		{"fd00::1", "fd00::1", 443},
	}
	for _, tc := range cases {
		host, port, err := splitEgressAuthority(tc.raw, 443)
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if host != tc.host || port != tc.port {
			t.Errorf("%s = %s:%d, want %s:%d", tc.raw, host, port, tc.host, tc.port)
		}
	}
	for _, raw := range []string{"dc1.corp.io:0", "dc1.corp.io:70000", "dc1.corp.io:http", "dc1.corp.io:443:extra"} {
		if _, _, err := splitEgressAuthority(raw, 443); err == nil {
			t.Errorf("%q was accepted as an authority", raw)
		}
	}
}

func TestAuthorizationScopeEntries(t *testing.T) {
	entries := authorizationScopeEntries(db.AuthorizationScope{
		Domains: []string{"corp.example"},
		CIDRs:   []string{"10.10.0.0/16"},
	})
	if len(entries) != 2 || entries[0].Kind != "domain" || entries[1].Kind != "cidr" {
		t.Fatalf("entries = %+v", entries)
	}
	if !db.ProxyScopeAllowsTarget(entries, "10.10.1.5") ||
		!db.ProxyScopeAllowsTarget(entries, "dc1.corp.example") ||
		db.ProxyScopeAllowsTarget(entries, "10.11.1.5") {
		t.Fatal("scope entries do not enforce domain/CIDR kinds")
	}
}

func TestWriteEgressHTTPError(t *testing.T) {
	var buf bytes.Buffer
	if err := writeEgressHTTPError(&buf, http.StatusForbidden, "blocked"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "403 Forbidden") || !strings.Contains(buf.String(), "blocked") {
		t.Fatalf("error response = %q", buf.String())
	}
}
