package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
)

func infoIntent(id int64, summary string) *db.Node {
	return nodeWithSummary(id, summary)
}

func infoFactNode(t *testing.T, id int64, payload map[string]any) *db.Node {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &db.Node{ID: id, Kind: db.KindFact, State: "confirmed", Payload: raw}
}

func infoFindingNode(t *testing.T, id int64, payload map[string]any) *db.Node {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &db.Node{ID: id, Kind: db.KindFinding, State: "confirmed", Payload: raw}
}

func TestDetectInfoGainStagnationDirections(t *testing.T) {
	in := stagnationInput{
		Done: []*db.Node{
			infoIntent(10, "Enumerate endpoints on https://a.example.com/api/v1"),
			infoIntent(20, "Enumerate endpoints on https://a.example.com/api/v2"),
			infoIntent(30, "Enumerate endpoints on https://a.example.com/api/v3"),
		},
	}
	got := detectInfoGainStagnation(in)
	if got == nil {
		t.Fatal("expected stagnation directions")
	}
	dirs, _ := got["directions"].([]map[string]any)
	if len(dirs) != 1 || dirs[0]["action"] != "pivot" {
		t.Fatalf("unexpected directions: %+v", got)
	}

	// A verified fact on a different host does not disarm the direction.
	otherHost := infoFactNode(t, 25, map[string]any{
		"summary": "user profile visible on b.example.com", "outcome": "verified",
		"confidence": "observed", "provenance": factProvenanceRecorded,
	})
	in.Facts = []*db.Node{otherHost}
	if got := detectInfoGainStagnation(in); got == nil {
		t.Fatal("different-host fact must not disarm stagnation")
	}

	// A same-host verified fact after the first attempt is a gain and disarms it.
	sameHost := infoFactNode(t, 26, map[string]any{
		"summary": "enumerated endpoints on a.example.com", "outcome": "verified",
		"confidence": "observed", "provenance": factProvenanceRecorded,
		"observation_scope": map[string]any{"host": "a.example.com"},
	})
	in.Facts = []*db.Node{sameHost}
	if got := detectInfoGainStagnation(in); got != nil {
		t.Fatalf("same-host verified fact should disarm stagnation: %+v", got)
	}

	// Inferred or target-response facts are not gains.
	in.Facts = []*db.Node{infoFactNode(t, 27, map[string]any{
		"summary": "maybe endpoints on a.example.com", "outcome": "verified",
		"confidence": "inferred", "provenance": factProvenanceRecorded,
		"observation_scope": map[string]any{"host": "a.example.com"},
	})}
	if got := detectInfoGainStagnation(in); got == nil {
		t.Fatal("inferred fact must not disarm stagnation")
	}
}

func TestDetectInfoGainStagnationHostStreak(t *testing.T) {
	var done []*db.Node
	for i := 0; i < stagnationHostStreakMin; i++ {
		done = append(done, infoIntent(int64(100+i), "probe https://a.example.com/api/items?id=1"))
	}
	base := stagnationInput{Done: done, OverviewOK: true}

	got := detectInfoGainStagnation(base)
	if got == nil {
		t.Fatal("expected host streak")
	}
	hosts, _ := got["hosts"].([]map[string]any)
	if len(hosts) != 1 || hosts[0]["action"] != "verify_or_close" {
		t.Fatalf("expected verify_or_close without blockers: %+v", got)
	}

	withActive := base
	withActive.ActiveIntents = 1
	hosts = detectInfoGainStagnation(withActive)["hosts"].([]map[string]any)
	if hosts[0]["action"] != "pivot_surface" || !strings.Contains(strings.Join(stringsOf(hosts[0]["blocked_by"]), ","), "active_intents") {
		t.Fatalf("active intent must block verify_or_close: %+v", hosts[0])
	}
	withChain := base
	withChain.HasUnlockedChains = true
	hosts = detectInfoGainStagnation(withChain)["hosts"].([]map[string]any)
	if hosts[0]["action"] != "pivot_surface" {
		t.Fatalf("unlocked chain must block verify_or_close: %+v", hosts[0])
	}
	incomplete := base
	incomplete.OverviewOK = false
	hosts = detectInfoGainStagnation(incomplete)["hosts"].([]map[string]any)
	if hosts[0]["action"] != "pivot_surface" {
		t.Fatalf("incomplete overview must block verify_or_close: %+v", hosts[0])
	}
}

func stringsOf(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			s, _ := item.(string)
			out = append(out, s)
		}
		return out
	default:
		return nil
	}
}

func TestPerceiveUnlockedChainsRules(t *testing.T) {
	facts := []*db.Node{
		infoFactNode(t, 11, map[string]any{
			"summary": "verified read access to orders", "subtype": db.FactSubtypeCapability,
			"status": "held", "holder": "user_a", "verb": "read", "object": "orders",
			"precondition": "active session for tenant_a", "evidence": "GET /orders 200",
			"confidence": "observed", "verified": true, "proving_ids": []int64{5},
		}),
		infoFactNode(t, 12, map[string]any{
			"summary": "need to read billing invoices", "subtype": db.FactSubtypeCapability,
			"status": "required", "holder": "user_a", "verb": "read", "object": "invoices",
			"evidence": "goal requires invoice access", "confidence": "observed",
		}),
	}
	findings := []*db.Node{
		infoFindingNode(t, 21, map[string]any{
			"summary": "SSRF in url parameter on api.example.com", "vulnclass": "SSRF",
			"status": "confirmed",
		}),
		infoFindingNode(t, 22, map[string]any{
			"summary": "IDOR lets user_a read user_b orders on api.example.com", "vulnclass": "IDOR",
			"status": "confirmed",
		}),
	}
	chains := perceiveUnlockedChains(facts, findings, nil)
	if len(chains) == 0 || len(chains) > maxUnlockedChains {
		t.Fatalf("unexpected chain count: %d", len(chains))
	}
	rules := map[string]bool{}
	for _, c := range chains {
		rules[c.RuleID] = true
		if len(c.EvidenceIDs) == 0 || len(c.Prerequisites) == 0 || c.NextStep == "" || c.Provenance == "" {
			t.Fatalf("chain missing fields: %+v", c)
		}
		if strings.Contains(c.NextStep+c.Summary, "password") {
			t.Fatalf("chain leaked credential wording: %+v", c)
		}
	}
	for _, want := range []string{"capability_bridge", "capability_precondition", "ssrf_pivot", "object_access_matrix"} {
		if !rules[want] {
			t.Fatalf("missing rule %q in %+v", want, chains)
		}
	}

	// An open intent already covering SSRF on that host suppresses the chain.
	open := []*db.Node{nodeWithSummaryWithKind(99, db.KindIntent, "test SSRF pivot on api.example.com")}
	suppressed := perceiveUnlockedChains(facts, findings[:1], open)
	for _, c := range suppressed {
		if c.RuleID == "ssrf_pivot" {
			t.Fatalf("open intent should suppress ssrf_pivot: %+v", suppressed)
		}
	}
}

func nodeWithSummaryWithKind(id int64, kind, summary string) *db.Node {
	payload, _ := json.Marshal(map[string]any{"summary": summary})
	return &db.Node{ID: id, Kind: kind, State: "open", Payload: payload}
}
