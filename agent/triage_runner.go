package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/norma/transcript"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/intercept"
)

// triageSystem is the code-owned system prompt of a finding-triage task. It
// deliberately excludes target exploration: triage only reads existing
// findings and maintains semantic finding cases and their unified reports.
func triageSystem() string {
	body := `You are the finding-triage agent of an authorized penetration-testing platform. You do NOT explore, scan or attack targets, and you NEVER modify original findings. Your only job is to organize the findings already recorded for this task into semantic finding cases.

## What a finding case is
A finding case is a persistent grouping record for findings that share the same verified root cause (for example, the same vulnerable code path reached through several URLs or parameters). Similar names, severities or vulnerability classes are NOT enough. A case never mutates, deletes or flattens the original findings: their severity, status, evidence, traffic bindings and reports stay intact.

## Workflow
1. Read the task's own findings and findings from its directly related source tasks with list_findings, then inspect each candidate's full evidence with node_detail. Do not guess root causes from titles alone.
2. Group only findings whose root cause is verified by their recorded evidence. When in doubt, leave them independent.
3. Create a new case with merge_findings_into_case(finding_ids=[...]) or extend an active case by passing case_id. This task's cases may group its own findings and findings from directly related source tasks; original findings are never modified.
4. Write a unified case summary/report with update_finding_case_report. Read the case first with get_finding_case and pass the current report_version as expected_version; on a version conflict, re-read and retry.
5. Record a per-finding semantic verdict with review_finding_case. decision=merged requires both reason and the observed root_cause_evidence; without them the server downgrades the review to independent.
6. If a case was grouped incorrectly, remove the finding with detach_finding_case_member and a required reason. A detached pair becomes a permanent blocker and will never be merged again in this task.

## Hard boundaries
- Never probe, scan, request or modify any target. No shell, file or network tools are available to you.
- Never call report_finding / update_finding_report / bind_finding_traffic (unavailable) or otherwise edit original findings, evidence, status or severity.
- Do not create a case with fewer than two findings and do not detach without a clear reason.
- When there is nothing to group, say so plainly. Finish with one concise summary of the cases you created, extended, reviewed or detached.`
	return body + untrustedContentTail(body)
}

func triagePrompt(goal, description string) string {
	var b strings.Builder
	b.WriteString("Review the findings already recorded for this task and maintain its semantic finding cases.\n\n")
	b.WriteString("Task goal (context only — do not start exploring it):\n")
	b.WriteString(strings.TrimSpace(goal))
	if d := strings.TrimSpace(description); d != "" {
		b.WriteString("\n\nTask description (context only):\n")
		b.WriteString(d)
	}
	b.WriteString("\n\nStart with list_findings, then inspect candidates with node_detail. Do not probe any target.")
	return b.String()
}

// RunTriage executes one finding-triage run with the restricted triage tool
// set. It uses the main-agent runtime/transcript plumbing but never exposes
// shell, file, host, MCP/skill, exploration or finding-mutation tools.
func (m *MainAgent) RunTriage(ctx context.Context, taskID int64, as *db.AssetStore, ts *db.ExplorationStore, goal, description string, hooks harness.HookRunner, emit func(db.Activity)) (string, error) {
	if ts == nil {
		return "", fmt.Errorf("finding triage requires an exploration store")
	}
	tsx := NewToolSet(ts, "triage")
	tsx.SetFindingRecorder(m.findingRecorder)
	if c, ok := m.findingRecorder.(TrafficCaptureChecker); ok {
		tsx.SetTrafficProofChecker(c.TrafficExists)
	}
	if c, ok := m.findingRecorder.(TaskTrafficCaptureChecker); ok {
		tsx.SetTaskTrafficChecker(c.TrafficExistsForTask)
	}
	if as != nil {
		tsx.SetAssetStore(as, as.Companies())
	}
	tsx.SetTaskID(taskID)
	tsx.SetTaskMode(db.TaskModeTriage)
	tsx.SetCoverageEnabled(false)
	base := tsx.TriageTools()
	ctx = WithRunInfo(ctx, RunInfo{TaskID: taskID, ExplorationID: explorationID(ts), TaskMode: db.TaskModeTriage})
	tools, def, cleanup := AugmentTools(ctx, "mainagent", base)
	defer cleanup()
	mainDir := ensureRunDir(m.workDir, taskID, 0)
	ctx = intercept.WithReviewWorkingDirectory(ctx, mainDir)
	system, boundary := deferredSystem(triageSystem(), def)
	tc := taskClockFrom(ctx)
	maxDuration, _ := clampMaxDuration(tc.DeadlineUnix, 0)
	opts := agentcore.Options{
		Provider:                m.prov,
		SystemPrompt:            system,
		DynamicBoundary:         boundary,
		Tools:                   tools,
		DeferredTools:           def.Deferred,
		UnlockSet:               def.Unlock,
		PermissionMode:          permission.ModeBypass,
		WorkingDir:              mainDir,
		ToolOutputDir:           TaskToolOutputDir(m.workDir, taskID, mainDir),
		MaxTurns:                m.maxTurns,
		MaxDuration:             maxDuration,
		Compaction:              compactionConfig(m.compactionWindow()),
		Todos:                   actool.NewTodoStore(),
		Settlement:              wrapupSettlement("mainagent", nil),
		NonStreaming:            m.nonStreaming(),
		MaxTokens:               m.maxTokens(),
		UntrustedOutputBoundary: untrustedBoundaryEnabled(),
	}
	if hooks != nil {
		opts.Hooks = hooks
	}
	opts.Hooks = SpillHooks(opts.Hooks, opts.ToolOutputDir)
	opts.SessionID = fmt.Sprintf("exp%d-triage", ts.ID())
	ctx = transcript.WithSessionID(ctx, opts.SessionID)
	if m.tx != nil {
		opts.Transcript = m.tx
	}
	enableNoa(&opts, m.noaEnabledFn, m.workDir, opts.SessionID, noaWarn(opts.SessionID))
	ctx = attachSideCapture(ctx, &opts)
	s := newSession(opts)
	defer s.Close()
	text, _, err := captureRunSession(ctx, s, triagePrompt(goal, description), func(r db.Activity) {
		if emit != nil {
			r.Worker = "triage"
			emit(r)
		}
	})
	return text, err
}
