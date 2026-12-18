package agent

import (
	"strings"
	"testing"
)

func TestPassiveSignalsNewUpgradeAndRetry(t *testing.T) {
	p := &Planner{}
	lead := PassiveSignalSummary{
		Key:  "cors|api.example.test|GET|/api/profile||reflected_cross_origin",
		Host: "api.example.test", Severity: "medium", Kind: "cors_misconfig",
		Method: "GET", Template: "/api/profile", Context: "reflected_cross_origin",
		Detail: "foreign Origin reflected in Access-Control-Allow-Origin",
		Count:  2, SampleID: "1700000000-0001",
	}
	p.SetPassiveSignals(func(int64) []PassiveSignalSummary { return []PassiveSignalSummary{lead} })
	env := newDataEnvelope()
	block, shown := p.passiveSignalsBlock(42, env)
	if !strings.Contains(block, "cors_misconfig") || !strings.Contains(block, dataMarkerStem) || len(shown) != 1 {
		t.Fatalf("first round missing lead or envelope: block=%q shown=%d", block, len(shown))
	}
	// A round that failed before completing does not mark the leads seen.
	_, again := p.passiveSignalsBlock(42, env)
	if len(again) != 1 {
		t.Fatalf("unmarked lead should be retried, got %d", len(again))
	}
	p.markPassiveSignalsSeen(42, again)
	block2, shown2 := p.passiveSignalsBlock(42, env)
	if block2 != "" || len(shown2) != 0 {
		t.Fatalf("already-seen unchanged lead repeated: %q", block2)
	}
	upgraded := lead
	upgraded.Severity = "high"
	p.SetPassiveSignals(func(int64) []PassiveSignalSummary { return []PassiveSignalSummary{upgraded} })
	block3, shown3 := p.passiveSignalsBlock(42, env)
	if !strings.Contains(block3, "[high]") || len(shown3) != 1 {
		t.Fatalf("severity upgrade not re-shown: %q", block3)
	}
}

func TestPassiveSignalsRedactAndCap(t *testing.T) {
	var all []PassiveSignalSummary
	for i := 0; i < plannerMaxPassiveSignals+3; i++ {
		all = append(all, PassiveSignalSummary{
			Key: "k" + string(rune('a'+i)), Host: "api.example.test", Severity: "high",
			Kind: "secret_leak", Method: "GET", Template: "/x",
			Detail: "token=supersecretvalue AKIAABCDEFGHIJKLMNOP", SampleID: "id",
		})
	}
	env := newDataEnvelope()
	block, shown := renderPassiveSignals(all, env)
	if len(shown) != plannerMaxPassiveSignals {
		t.Fatalf("shown = %d, want %d", len(shown), plannerMaxPassiveSignals)
	}
	if strings.Contains(block, "supersecretvalue") || strings.Contains(block, "AKIAABCDEFGHIJKLMNOP") {
		t.Fatalf("secret leaked into rendered block: %q", block)
	}
	if !strings.Contains(block, "omitted") {
		t.Fatalf("omitted count missing: %q", block)
	}
}
