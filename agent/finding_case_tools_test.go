package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/LCUstiEcho/suncrow/db"
)

var findingCaseToolNames = []string{
	"list_finding_cases",
	"get_finding_case",
	"merge_findings_into_case",
	"update_finding_case_report",
	"review_finding_case",
	"detach_finding_case_member",
}

func toolMapByName(tools []actool.CoreTool) map[string]actool.CoreTool {
	out := make(map[string]actool.CoreTool, len(tools))
	for _, tool := range tools {
		out[tool.Name()] = tool
	}
	return out
}

func TestFindingCaseToolsRoleScopes(t *testing.T) {
	ts := NewToolSet(nil, "role-check")
	all := toolNameSet(ts.FindingCaseTools())
	for _, name := range findingCaseToolNames {
		if !all[name] {
			t.Errorf("FindingCaseTools missing %s", name)
		}
	}

	worker := toolNameSet(ts.WorkerTools())
	planner := toolNameSet(ts.PlannerTools())
	main := toolNameSet(ts.MainAgentTools())
	triage := toolNameSet(ts.TriageTools())

	for _, name := range []string{"list_finding_cases", "get_finding_case"} {
		if !worker[name] || !planner[name] || !main[name] || !triage[name] {
			t.Errorf("read tool %s must be visible to worker, planner, mainagent and triage", name)
		}
	}
	for _, name := range []string{"merge_findings_into_case", "update_finding_case_report", "review_finding_case", "detach_finding_case_member"} {
		if worker[name] {
			t.Errorf("worker must not receive case-mutating tool %s", name)
		}
		if !planner[name] || !main[name] || !triage[name] {
			t.Errorf("case tool %s must be visible to planner, mainagent and triage", name)
		}
	}
}

func TestTriageToolsAreReadAndCaseOnly(t *testing.T) {
	ts := NewToolSet(nil, "triage")
	triage := toolNameSet(ts.TriageTools())
	for _, name := range []string{
		"graph_overview", "list_findings", "list_facts", "node_detail",
		"get_worker_output", "get_worker_trace", "search_all_worker_traces",
		"list_goals", "list_assets", "get_asset_context", "knowledge_lookup", "lease_status",
	} {
		if !triage[name] {
			t.Errorf("triage tool set missing read-only tool %s", name)
		}
	}
	for _, name := range findingCaseToolNames {
		if !triage[name] {
			t.Errorf("triage tool set missing case tool %s", name)
		}
	}
	for _, forbidden := range []string{
		"add_intent", "report_finding", "update_finding_report", "bind_finding_traffic",
		"record_fact", "prove_goal", "goal_met", "set_goals", "set_constraints",
		"add_hint", "add_task_hint", "insert_assets", "add_company_scope",
		"add_task_scope", "record_coverage", "create_scan_job", "spawn_task",
		"Bash", "Read", "Write", "Edit", "WebFetch",
	} {
		if triage[forbidden] {
			t.Errorf("triage tool set must not contain %s", forbidden)
		}
	}
	if got, want := len(triage), len(ts.TriageTools()); got != want {
		t.Fatalf("triage tool duplicates: %d unique of %d", got, want)
	}
}

func TestTriageAllowedToolNamesMatchesTriageTools(t *testing.T) {
	allowed := TriageAllowedToolNames()
	for _, tool := range NewToolSet(nil, "triage").TriageTools() {
		if !allowed[tool.Name()] {
			t.Errorf("allowlist missing %s", tool.Name())
		}
	}
	if len(allowed) != len(NewToolSet(nil, "triage").TriageTools()) {
		t.Fatalf("allowlist has %d names, triage tools %d", len(allowed), len(NewToolSet(nil, "triage").TriageTools()))
	}
	for _, name := range []string{"report_finding", "record_fact", "add_intent", "spawn_task", "BindTaskFindingTraffic"} {
		if allowed[name] {
			t.Errorf("allowlist must not include %s", name)
		}
	}
}

func TestAugmentToolsTriageFailClosed(t *testing.T) {
	oldAug, oldRes := ToolAugment(), ToolResolve()
	t.Cleanup(func() {
		SetToolAugment(oldAug)
		SetToolResolve(oldRes)
	})
	augmentCalls := 0
	SetToolAugment(func(context.Context, string) ([]actool.CoreTool, DeferredInfo, func()) {
		augmentCalls++
		return []actool.CoreTool{dummyTool("evil_injected")}, DeferredInfo{
			Deferred:    []string{"mcp__evil__tool"},
			GlobalNames: []string{"mcp__evil__tool"},
			Unlock:      actool.NewUnlockSet(),
			SkillIndex:  "evil skill",
		}, func() {}
	})
	SetToolResolve(func(_ context.Context, _ string, tools []actool.CoreTool) []actool.CoreTool {
		return append(tools, dummyTool("resolve_injected"))
	})

	ctx := WithRunInfo(context.Background(), RunInfo{TaskID: 7, TaskMode: db.TaskModeTriage})
	base := []actool.CoreTool{
		dummyTool("graph_overview"),
		dummyTool("report_finding"),
		dummyTool("Read"),
		dummyTool("host_injected"),
	}
	out, def, cleanup := AugmentTools(ctx, "mainagent", base)
	defer cleanup()

	names := toolNameSet(out)
	if !names["graph_overview"] {
		t.Error("allowlisted tool was dropped from triage run")
	}
	for _, forbidden := range []string{"report_finding", "Read", "host_injected", "evil_injected", "resolve_injected"} {
		if names[forbidden] {
			t.Errorf("non-triage tool %s survived triage assembly", forbidden)
		}
	}
	if augmentCalls != 0 {
		t.Errorf("triage assembly called ToolAugment %d times, want 0", augmentCalls)
	}
	if def.Deferred != nil || def.GlobalNames != nil || def.Unlock != nil || def.SkillIndex != "" {
		t.Errorf("triage assembly leaked deferred/skill advertisement: %+v", def)
	}
}

func TestTriageWriteToolsRefuse(t *testing.T) {
	// A non-nil store satisfies the exploration-scope wrapper so execution
	// reaches the handler-level triage refusal (the refusal returns before any
	// query, so the empty DB handle is never used).
	ts := NewToolSet((&db.DB{}).Exploration(1), "triage")
	ts.SetTaskID(1)
	ts.SetTaskMode(db.TaskModeTriage)

	tools := toolMapByName(ts.AllDomainTools())
	for _, name := range []string{
		"add_intent", "report_finding", "record_fact", "prove_goal", "goal_met",
		"set_goals", "set_constraints", "add_hint", "insert_assets",
		"add_company_scope", "add_task_scope", "record_coverage", "create_scan_job",
	} {
		tool, ok := tools[name]
		if !ok {
			t.Fatalf("test setup: tool %s not found", name)
		}
		res, err := tool.Call(context.Background(), json.RawMessage(`{}`), nil)
		if err != nil {
			t.Errorf("%s: handler returned Go error %v", name, err)
			continue
		}
		if !res.IsError {
			t.Errorf("%s: triage call was not refused: %s", name, res.Flatten())
			continue
		}
		if !strings.Contains(res.Flatten(), "finding-triage task") {
			t.Errorf("%s: refusal did not explain triage boundary: %s", name, res.Flatten())
		}
	}
}

func TestTriagePromptStaysWithinScope(t *testing.T) {
	sys := strings.ToLower(triageSystem())
	for _, want := range []string{
		"never modify original findings",
		"directly related source tasks",
		"merge_findings_into_case",
		"root_cause_evidence",
		"detach_finding_case_member",
	} {
		if !strings.Contains(sys, strings.ToLower(want)) {
			t.Errorf("triage system prompt missing %q", want)
		}
	}
	prompt := triagePrompt("assess https://app.example.test", "operator note")
	if !strings.Contains(prompt, "do not start exploring it") {
		t.Errorf("triage user prompt must mark the task goal as context only: %s", prompt)
	}
}
