package agent

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// PassiveSignalSummary is one compact, deterministic vulnerability lead derived
// from recorded traffic on a declared scope host. It is not a finding.
type PassiveSignalSummary struct {
	Key         string
	Host        string
	Severity    string // high | medium | low | info
	Kind        string
	Method      string
	Template    string
	Param       string
	Context     string
	Detail      string
	Count       int
	SampleID    string
	Limitations string
}

// SetPassiveSignals wires the source of deterministic passive traffic signals
// shown to the planner each round. nil (the default) shows nothing.
func (p *Planner) SetPassiveSignals(fn func(taskID int64) []PassiveSignalSummary) {
	p.passiveSignals = fn
}

const passiveSignalsField = "passive_traffic_signals"

const plannerMaxPassiveSignals = 10

func passiveSeverityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "high":
		return 0
	case "medium":
		return 1
	case "low":
		return 2
	default:
		return 3
	}
}

func passiveSignalKey(s PassiveSignalSummary) string {
	if k := strings.TrimSpace(s.Key); k != "" {
		return k
	}
	return s.Kind + "|" + s.Host + "|" + s.Method + "|" + s.Template + "|" + s.Param + "|" + s.Context
}

// passiveSignalsBlock returns only NEW or severity-escalated high/medium leads
// for taskID since previous rounds, so the planner never sees the same leads
// repeated every round. It also returns the leads the block shows: the caller
// marks them seen only once the round completed, so a failed or retried round
// shows them again.
func (p *Planner) passiveSignalsBlock(taskID int64, env dataEnvelope) (string, []PassiveSignalSummary) {
	if p == nil || p.passiveSignals == nil || taskID <= 0 {
		return "", nil
	}
	all := p.passiveSignals(taskID)
	if len(all) == 0 {
		return "", nil
	}
	p.signalMu.Lock()
	seen := p.seenSignals[taskID]
	novel := make([]PassiveSignalSummary, 0, len(all))
	for _, s := range all {
		r := passiveSeverityRank(s.Severity)
		if r > 1 {
			continue
		}
		k := passiveSignalKey(s)
		if prevRank, ok := seen[k]; ok && prevRank <= r {
			continue
		}
		novel = append(novel, s)
	}
	p.signalMu.Unlock()
	block, shown := renderPassiveSignals(novel, env)
	return block, shown
}

func (p *Planner) markPassiveSignalsSeen(taskID int64, shown []PassiveSignalSummary) {
	if p == nil || len(shown) == 0 {
		return
	}
	p.signalMu.Lock()
	defer p.signalMu.Unlock()
	if p.seenSignals == nil {
		p.seenSignals = map[int64]map[string]int{}
	}
	seen := p.seenSignals[taskID]
	if seen == nil {
		seen = map[string]int{}
		p.seenSignals[taskID] = seen
	}
	for _, s := range shown {
		seen[passiveSignalKey(s)] = passiveSeverityRank(s.Severity)
	}
}

func cleanPassiveLine(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
	if maxLen > 0 && utf8.RuneCountInString(s) > maxLen {
		r := []rune(s)
		s = string(r[:maxLen]) + "…"
	}
	return s
}

var (
	passiveRedactTokenRes = []*regexp.Regexp{
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs)_[A-Za-z0-9]{36}\b|\bgithub_pat_[A-Za-z0-9_]{22,}\b`),
		regexp.MustCompile(`\b(?:sk|pk|rk)_(?:live|test)_[0-9A-Za-z_-]{12,}\b|\bsk-[A-Za-z0-9_-]{16,}\b`),
		regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{12,}\b`),
		regexp.MustCompile(`\bya29\.[A-Za-z0-9._-]{12,}\b`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]*\b`),
		regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`),
	}
	passiveRedactKVRe = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|api_?key|access_?key|auth_?token|refresh_?token|access_?token|session_?id|token|credential)=([^\s&;|,"')]+)`)
)

func redactPassiveText(s string) string {
	if s == "" {
		return ""
	}
	for _, re := range passiveRedactTokenRes {
		s = re.ReplaceAllString(s, "[REDACTED]")
	}
	return passiveRedactKVRe.ReplaceAllString(s, "$1=[REDACTED]")
}

// RenderPassiveSignals formats high- and medium-severity passive traffic leads
// inside a fresh untrusted data envelope.
func RenderPassiveSignals(signals []PassiveSignalSummary) string {
	block, _ := renderPassiveSignals(signals, newDataEnvelope())
	return block
}

func renderPassiveSignals(signals []PassiveSignalSummary, env dataEnvelope) (string, []PassiveSignalSummary) {
	var lines []string
	shown := make([]PassiveSignalSummary, 0, plannerMaxPassiveSignals)
	omitted := 0
	for _, s := range signals {
		sev := strings.ToLower(strings.TrimSpace(s.Severity))
		if sev != "high" && sev != "medium" {
			continue
		}
		if len(lines) >= plannerMaxPassiveSignals {
			omitted++
			continue
		}
		host := cleanPassiveLine(s.Host, 128)
		method := cleanPassiveLine(strings.ToUpper(s.Method), 16)
		tmpl := cleanPassiveLine(s.Template, 128)
		kind := cleanPassiveLine(s.Kind, 48)
		param := cleanPassiveLine(s.Param, 64)
		ctx := cleanPassiveLine(s.Context, 64)
		detail := cleanPassiveLine(s.Detail, 180)
		sample := cleanPassiveLine(s.SampleID, 80)
		limitation := cleanPassiveLine(s.Limitations, 160)

		parts := []string{fmt.Sprintf("[%s] %s", sev, kind)}
		if host != "" || tmpl != "" {
			parts = append(parts, strings.TrimSpace(method+" "+host+tmpl))
		}
		if param != "" {
			parts = append(parts, "param="+param)
		}
		if ctx != "" {
			parts = append(parts, "ctx="+ctx)
		}
		if detail != "" {
			parts = append(parts, detail)
		}
		if s.Count > 1 {
			parts = append(parts, fmt.Sprintf("x%d", s.Count))
		}
		if sample != "" {
			parts = append(parts, "exchange="+sample)
		}
		if limitation != "" {
			parts = append(parts, "limitation="+limitation)
		}
		lines = append(lines, redactPassiveText("- "+strings.Join(parts, " | ")))
		shown = append(shown, s)
	}
	if len(lines) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("\n\n[Passive traffic signals on declared scope hosts (new zero-request leads from already-recorded traffic; verify before reporting and inspect via traffic_get / traffic_signals or traffic_surface)]:\n")
	b.WriteString(env.wrap(passiveSignalsField, strings.Join(lines, "\n")))
	if omitted > 0 {
		fmt.Fprintf(&b, "\n(%d more high/medium passive signal(s) omitted; call traffic_signals on a host for the full list.)", omitted)
	}
	return b.String(), shown
}
