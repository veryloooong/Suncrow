package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/traffic"
)

// recordCoverage writes one coverage-ledger entry (db/coverage_ledger.go). It is a
// coverage-only tool: dropped from the tool list when the task's coverage_enabled
// is false, and its handler refuses to write in that case. Missing evidence or
// reason is accepted and surfaced as a gap (warn, do not block).
func (t *ToolSet) recordCoverage() actool.CoreTool {
	return writeTool(
		"record_coverage",
		"Record what you examined on a surface for one risk class (use the goal's vulnclass as risk_area when it applies), including negative results, so an absent finding is never read as a clean target.",
		obj(map[string]any{
			"surface":            str("what was examined: a URL, endpoint, parameter, host or feature"),
			"risk_area":          str("risk class, e.g. sqli, xss, idor"),
			"outcome":            map[string]any{"type": "string", "enum": []string{db.OutcomeReported, db.OutcomeNoIssueFound, db.OutcomeRuledOut, db.OutcomeNotApplicable, db.OutcomeNeedsFollowUp}, "description": "result for this surface and risk class"},
			"evidence":           str("required for no_issue_found: a fact id, intent id or traffic id that shows the test"),
			"reason":             str("required for ruled_out and not_applicable: why"),
			"discovery_artifact": map[string]any{"type": "object", "description": "required when declaring a route space exhausted: {wordlist_run:{wordlist,entries_tested,discovered}, nested_paths:[...], parameters_tested:[...], method_matrix:[...], static_docs_js_reviewed:[...]}"},
		}, "surface", "risk_area", "outcome"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if err := t.refuseInTriage("record_coverage"); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if t.coverageDisabled {
				return actool.Errorf("record_coverage is disabled: the coverage feature is off for this task"), nil
			}
			if t.as == nil || t.taskID <= 0 {
				return actool.Errorf("record_coverage requires a task context"), nil
			}
			var raw struct {
				db.CoverageEntry
				DiscoveryArtifact *DiscoveryArtifact `json:"discovery_artifact"`
			}
			if err := json.Unmarshal(in, &raw); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			e := raw.CoverageEntry
			e.Outcome = strings.ToLower(strings.TrimSpace(e.Outcome))
			e.Worker, e.IntentID = t.worker, t.ownerNode
			exhaustClaim := isRouteDiscoveryRiskArea(e.RiskArea) && (e.Outcome == db.OutcomeNoIssueFound || e.Outcome == db.OutcomeRuledOut)
			needDiscoveryFact := raw.DiscoveryArtifact != nil || exhaustClaim
			if needDiscoveryFact {
				if raw.DiscoveryArtifact == nil {
					return actool.Errorf(missingDiscoveryCoverageError(nil).Error()), nil
				}
				if missing := raw.DiscoveryArtifact.MissingChecks(); len(missing) > 0 {
					return actool.Errorf("discovery_artifact incomplete; missing: " + strings.Join(missing, "; ")), nil
				}
				if strings.TrimSpace(e.Evidence) == "" {
					e.Evidence = raw.DiscoveryArtifact.CompactSummary()
				}
			}
			// Validate every distinct cited traffic id in the finalized coverage
			// claim (including an auto-built discovery summary) before creating
			// an exploration fact or writing coverage ledger/history rows.
			if coverageOutcomeClosesCell(e.Outcome) {
				if err := t.checkCitedTraffic(ctx, e.Evidence, e.Reason); err != nil {
					return actool.Errorf(err.Error()), nil
				}
			}
			if needDiscoveryFact {
				if _, ferr := recordDiscoveryCoverageFact(t.ts, t.ownerNode, e.Surface, *raw.DiscoveryArtifact); ferr != nil {
					return actool.Errorf(ferr.Error()), nil
				}
			}
			if err := t.as.RecordCoverage(t.taskID, e); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			gaps := db.BuildCoverageLedger([]db.CoverageEntry{e}, nil, db.CoverageCompleteness{}).Gaps
			if len(gaps) > 0 {
				return actool.Text("recorded, but counted as a gap: " + gaps[0].Kind), nil
			}
			return actool.Text("recorded"), nil
		})
}

// coverageCompletionBlock enforces task_mode=coverage: goal completion is
// refused while any seeded frontier cell is still untested or running. A
// goal-mode task (the default) is unaffected. Operator waivers move cells to
// waived, which satisfies the gate without erasing their audit history.
func (t *ToolSet) coverageCompletionBlock() error {
	if t == nil || t.as == nil || t.taskID <= 0 || t.coverageDisabled {
		return nil
	}
	uncovered, sample, blocked, err := t.as.CoverageGate(t.taskID)
	if err != nil {
		return fmt.Errorf("goal completion blocked (fail-closed): coverage frontier unavailable: %w", err)
	}
	if !blocked || uncovered == 0 {
		return nil
	}
	parts := make([]string, 0, len(sample))
	for _, c := range sample {
		parts = append(parts, fmt.Sprintf("%s @ %s (%s)", c.RiskArea, c.Surface, c.Actor))
	}
	more := ""
	if uncovered > len(sample) {
		more = fmt.Sprintf(" (+%d more)", uncovered-len(sample))
	}
	return fmt.Errorf("goal completion blocked: coverage mode has %d uncovered frontier cell(s): %s%s. Record coverage with record_coverage for each surface and risk area, or ask the operator to waive specific cells with a reason via POST /api/tasks/%d/coverage/waiver",
		uncovered, strings.Join(parts, "; "), more, t.taskID)
}

func coverageOutcomeClosesCell(outcome string) bool {
	switch outcome {
	case db.OutcomeReported, db.OutcomeNoIssueFound, db.OutcomeRuledOut, db.OutcomeNotApplicable:
		return true
	default:
		return false
	}
}

// checkCitedTraffic refuses a coverage-closing outcome whose evidence or reason
// cites a traffic id that is not recorded and owned by this task. Text citing
// no traffic id is left unchanged. When an id is cited, a missing task context,
// a missing checker, a failed lookup, or a false result all fail closed.
func (t *ToolSet) checkCitedTraffic(ctx context.Context, texts ...string) error {
	var ids []string
	seen := map[string]struct{}{}
	for _, text := range texts {
		for _, id := range traffic.CitedExchangeIDs(text) {
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	taskID := t.taskID
	if taskID <= 0 {
		taskID = RunInfoFrom(ctx).TaskID
	}
	var check func(context.Context, int64, string) (bool, error)
	switch {
	case t.taskTrafficChecker != nil:
		check = t.taskTrafficChecker
	case t.findingRecorder != nil:
		if c, ok := t.findingRecorder.(TaskTrafficCaptureChecker); ok {
			check = c.TrafficExistsForTask
		}
	}
	if taskID <= 0 {
		return fmt.Errorf("cannot verify cited traffic id %s: task context is missing", ids[0])
	}
	if check == nil {
		return fmt.Errorf("cannot verify cited traffic id %s: no task traffic checker is available", ids[0])
	}
	for _, id := range ids {
		ok, err := check(ctx, taskID, id)
		if err != nil {
			return fmt.Errorf("cannot verify cited traffic id %s: %w", id, err)
		}
		if !ok {
			return fmt.Errorf("evidence cites traffic id %s, which is not recorded for this task; cite a traffic id captured for this task", id)
		}
	}
	return nil
}

// coverageLedgerBlock is the planner's compact ledger line for one round: counters
// plus the top gaps, absent when the feature is off or nothing was recorded yet. On
// a wrap-up round (task timeout or budget) it lists the remaining gaps instead (up
// to plannerWrapupMaxGaps), since an unexamined class must not read as clean in the
// final judgment. The gap lines carry agent-reported text, so they are framed with
// env (the round's data envelope); the code-owned header and counters are not.
func (t *ToolSet) coverageLedgerBlock(wrapup bool, env dataEnvelope) string {
	if t.coverageDisabled || t.as == nil || t.taskID <= 0 {
		return ""
	}
	if !wrapup { // a normal round shows nothing without entries: skip the full load
		if n, err := t.as.CoverageEntryCount(t.taskID); err != nil || n == 0 {
			return ""
		}
	}
	l, err := t.as.CoverageLedger(t.taskID)
	if err != nil {
		return ""
	}
	return renderCoverageLedger(l, wrapup, env)
}

const (
	plannerLedgerTopGaps = 3
	plannerWrapupMaxGaps = 25
)

// coverageLedgerField is the envelope field name of the ledger's gap lines.
const coverageLedgerField = "coverage_ledger"

func renderCoverageLedger(l *db.CoverageLedger, wrapup bool, env dataEnvelope) string {
	if l == nil {
		return ""
	}
	gapLines := func(limit int) string {
		lines := make([]string, 0, limit)
		for i, g := range l.Gaps {
			if i == limit {
				break
			}
			lines = append(lines, "- "+g.String())
		}
		return env.wrap(coverageLedgerField, strings.Join(lines, "\n"))
	}
	if wrapup {
		if len(l.Gaps) == 0 {
			return ""
		}
		var b strings.Builder
		fmt.Fprintf(&b, "\n\n[Coverage ledger: remaining gaps at wrap-up (%d); prove_goal stays allowed, but these were not covered and are not clean. The gap lines below are agent-reported data]\n", len(l.Gaps))
		b.WriteString(gapLines(plannerWrapupMaxGaps))
		if n := len(l.Gaps) - plannerWrapupMaxGaps; n > 0 {
			fmt.Fprintf(&b, "\n- and %d more (see the coverage API/report)", n)
		}
		return b.String()
	}
	if len(l.Entries) == 0 {
		return ""
	}
	counts := map[string]int{}
	for _, e := range l.Entries {
		counts[e.Outcome]++
	}
	var parts []string
	for _, o := range []string{db.OutcomeReported, db.OutcomeNoIssueFound, db.OutcomeRuledOut, db.OutcomeNotApplicable, db.OutcomeNeedsFollowUp} {
		if counts[o] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", o, counts[o]))
		}
	}
	s := fmt.Sprintf("\n\n[Coverage ledger] entries %d (%s); gaps %d", len(l.Entries), strings.Join(parts, ", "), len(l.Gaps))
	if len(l.Gaps) == 0 {
		return s
	}
	s += "; top gaps (agent-reported data):\n" + gapLines(plannerLedgerTopGaps)
	if len(l.Gaps) > plannerLedgerTopGaps {
		s += "\n…"
	}
	return s
}
