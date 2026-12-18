package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
)

func TestNormalizeFactObservationScope(t *testing.T) {
	status := 403
	scope, err := normalizeFactObservationScope(&FactObservationScope{
		Host: "API.Example.COM.", Path: " /api/admin?token=leak ", Method: " get ",
		Actor: "user_a", StatusCode: &status,
		UntestedDimensions: []string{"other_roles", "OTHER_ROLES", "", strings.Repeat("x", 200)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if scope.Host != "api.example.com" || scope.Method != "GET" || scope.Path != "/api/admin?token=leak" {
		t.Fatalf("unexpected normalized scope: %+v", scope)
	}
	if len(scope.UntestedDimensions) != 2 || scope.UntestedDimensions[0] != "other_roles" || len(scope.UntestedDimensions[1]) != factScopeMaxDimLen {
		t.Fatalf("untested dimensions not bounded/deduped: %+v", scope.UntestedDimensions)
	}
	bad := 99
	if _, err := normalizeFactObservationScope(&FactObservationScope{StatusCode: &bad}); err == nil {
		t.Fatal("status_code below 100 must be refused")
	}
	empty, err := normalizeFactObservationScope(&FactObservationScope{})
	if err != nil || empty != nil {
		t.Fatalf("empty scope should normalize to nil, got %+v err=%v", empty, err)
	}
}

func TestFactScopeWarningAndSafeDisplay(t *testing.T) {
	if got := factScopeWarning("negative", nil); !strings.Contains(got, "unscoped_negative") {
		t.Fatalf("expected unscoped_negative warning, got %q", got)
	}
	if got := factScopeWarning("negative", &FactObservationScope{Actor: "anon"}); !strings.Contains(got, "method not recorded") {
		t.Fatalf("expected method warning, got %q", got)
	}
	if got := factScopeWarning("negative", &FactObservationScope{Actor: "anon", Method: "GET"}); got != "" {
		t.Fatalf("fully scoped negative should not warn, got %q", got)
	}
	if got := factScopeWarning("verified", nil); got != "" {
		t.Fatalf("non-negative fact should not warn, got %q", got)
	}
	safe := sanitizeFactObservationScopeForDisplay(&FactObservationScope{
		Host:               "https://user:pass@api.example.com/path?token=x",
		Path:               "/api/admin?token=abc;jsessionid=123",
		Method:             "post",
		Actor:              "Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.sig",
		UntestedDimensions: []string{"session=abc123", "other_roles"},
	})
	if safe == nil {
		t.Fatal("scope should retain safe fields")
	}
	raw, _ := json.Marshal(safe)
	text := string(raw)
	for _, leak := range []string{"token=abc", "user:pass", "eyJhbGci", "session=abc123"} {
		if strings.Contains(text, leak) {
			t.Fatalf("display scope leaked %q: %s", leak, text)
		}
	}
	if safe.Host != "api.example.com" || safe.Path != "/api/admin" || safe.Method != "POST" {
		t.Fatalf("safe fields lost: %+v", safe)
	}
}

func TestDecodeRecordFactAcceptsObservationScope(t *testing.T) {
	raw := json.RawMessage(`{"facts":[{"summary":"GET /admin returned 403 for anon","outcome":"negative","observation_scope":{"host":"api.example.com","path":"/admin","method":"GET","actor":"anon","status_code":403,"untested_dimensions":["other_roles"]}}]}`)
	in, batch, err := decodeRecordFactInput(raw)
	if err != nil || !batch || len(in.Facts) != 1 {
		t.Fatalf("decode failed: batch=%v err=%v", batch, err)
	}
	scope := in.Facts[0].ObservationScope
	if scope == nil || scope.StatusCode == nil || *scope.StatusCode != 403 || scope.Actor != "anon" {
		t.Fatalf("scope not decoded: %+v", scope)
	}
	bad := json.RawMessage(`{"facts":[{"summary":"x","observation_scope":{"Host":"api.example.com"}}]}`)
	if _, _, err := decodeRecordFactInput(bad); err == nil || !strings.Contains(err.Error(), "unknown field observation_scope") {
		t.Fatalf("case-variant scope field must be refused, got %v", err)
	}
}

func TestCompactNodeAttachesScopeAndWarning(t *testing.T) {
	payload, _ := json.Marshal(map[string]any{
		"summary": "no login entry on /admin", "outcome": "negative",
		"observation_scope": map[string]any{"host": "api.example.com", "path": "/admin", "method": "GET", "status_code": 403},
	})
	n := &db.Node{ID: 7, Kind: db.KindFact, State: "confirmed", Payload: payload}
	m := compactFact(n)
	if m["outcome"] != "negative" {
		t.Fatalf("outcome missing: %+v", m)
	}
	if warn, _ := m["scope_warning"].(string); !strings.Contains(warn, "actor not recorded") {
		t.Fatalf("scope warning missing: %+v", m)
	}
	scope, ok := m["observation_scope"].(*FactObservationScope)
	if !ok || scope == nil || scope.Host != "api.example.com" {
		t.Fatalf("scope missing: %+v", m)
	}
}
