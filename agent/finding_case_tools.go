package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/LCUstiEcho/suncrow/db"
)

func (t *ToolSet) findingCaseDB() *db.DB {
	if t == nil || t.as == nil {
		return nil
	}
	return t.as.DB()
}

func (t *ToolSet) findingCaseReady() (*db.DB, error) {
	if t.taskID <= 0 {
		return nil, fmt.Errorf("finding cases require a task context")
	}
	d := t.findingCaseDB()
	if d == nil {
		return nil, fmt.Errorf("finding cases require the task database")
	}
	return d, nil
}

// FindingCaseTools exposes semantic finding-case management. Case tools only
// create opaque grouping records and unified reports; they never mutate the
// original findings, severity, status or evidence.
func (t *ToolSet) FindingCaseTools() []actool.CoreTool {
	list := t.readExpTool("list_finding_cases",
		"List semantic finding cases of this task (groups of findings a human or agent judged to share a root cause). Case tools never modify original findings.",
		obj(map[string]any{"limit": intp("maximum cases to return (default 50, max 200)")}),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			d, err := t.findingCaseReady()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var a struct {
				Limit int `json:"limit"`
			}
			_ = json.Unmarshal(in, &a)
			cases, err := d.ListFindingCases(t.taskID, a.Limit)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(map[string]any{"cases": cases})
		})

	get := t.readExpTool("get_finding_case",
		"Read one semantic finding case with its member findings, unified report and report_version, recent audit events and per-finding reviews.",
		obj(map[string]any{"case_id": idp("finding case id")}, "case_id"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			d, err := t.findingCaseReady()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var a struct {
				CaseID int64 `json:"case_id"`
			}
			if err := json.Unmarshal(in, &a); err != nil || a.CaseID <= 0 {
				return actool.Errorf("case_id is required"), nil
			}
			c, err := d.GetFindingCase(t.taskID, a.CaseID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(c)
		})

	merge := t.writeExpTool("merge_findings_into_case",
		"Create a semantic finding case (omit case_id, at least two finding_ids) or add findings to an active case (pass case_id). Findings must belong to this task or a directly related source task, and must share a verified root cause; similarity alone is not enough. A pair manually detached earlier is permanently blocked. Original findings are never modified.",
		obj(map[string]any{
			"case_id":     idp("optional: existing active case id to extend; omit to create a new case"),
			"finding_ids": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "same-task finding ids to group (at least two when creating)"},
			"title":       str("optional unified case title (creating a case; defaults from the first finding)"),
			"summary":     str("optional unified case summary"),
			"severity":    str("optional unified severity: critical | high | medium | low (defaults to the highest member severity)"),
		}, "finding_ids"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			d, err := t.findingCaseReady()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var a struct {
				CaseID     int64   `json:"case_id"`
				FindingIDs []int64 `json:"finding_ids"`
				Title      string  `json:"title"`
				Summary    string  `json:"summary"`
				Severity   string  `json:"severity"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if a.CaseID < 0 {
				return actool.Errorf("case_id must be positive when provided"), nil
			}
			var c *db.FindingCase
			if a.CaseID > 0 {
				c, err = d.MergeIntoFindingCase(t.taskID, a.CaseID, a.FindingIDs, t.worker)
			} else {
				c, err = d.CreateFindingCase(t.taskID, a.Title, a.Summary, a.Severity, t.worker, a.FindingIDs)
			}
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if t.notify != nil {
				t.notify()
			}
			return jsonResult(c)
		})

	updateReport := t.writeExpTool("update_finding_case_report",
		"Write the unified report fields of a finding case with optimistic version locking (pass the report_version you read as expected_version). A concurrent update is refused with a version conflict; re-read the case and retry. Original findings are never modified.",
		obj(map[string]any{
			"case_id":          idp("finding case id"),
			"expected_version": map[string]any{"type": "integer", "minimum": 1, "description": "report_version you read"},
			"title":            str("unified case title"),
			"summary":          str("unified case summary"),
			"severity":         str("unified severity: critical | high | medium | low"),
			"report":           str("unified Markdown report"),
		}, "case_id", "expected_version"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			d, err := t.findingCaseReady()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var a struct {
				CaseID          int64  `json:"case_id"`
				ExpectedVersion int64  `json:"expected_version"`
				Title           string `json:"title"`
				Summary         string `json:"summary"`
				Severity        string `json:"severity"`
				Report          string `json:"report"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if a.CaseID <= 0 || a.ExpectedVersion <= 0 {
				return actool.Errorf("case_id and expected_version are required"), nil
			}
			c, err := d.UpdateFindingCaseReport(t.taskID, a.CaseID, a.ExpectedVersion, a.Title, a.Summary, a.Severity, a.Report, t.worker)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if t.notify != nil {
				t.notify()
			}
			return jsonResult(c)
		})

	review := t.writeExpTool("review_finding_case",
		"Record a per-finding semantic review for a case member: decision merged or independent, with reason and the observed root_cause_evidence. The server validates each record; a merged decision without both reason and root-cause evidence is downgraded to independent.",
		obj(map[string]any{
			"case_id":             idp("finding case id"),
			"finding_id":          idp("member finding id"),
			"decision":            map[string]any{"type": "string", "enum": []string{"merged", "independent"}, "description": "semantic verdict for this finding"},
			"reason":              str("why this finding belongs to / is independent of the case"),
			"root_cause_evidence": str("observed evidence that the findings share (or differ in) root cause; required for decision=merged"),
		}, "case_id", "finding_id", "decision"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			d, err := t.findingCaseReady()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var a struct {
				CaseID            int64  `json:"case_id"`
				FindingID         int64  `json:"finding_id"`
				Decision          string `json:"decision"`
				Reason            string `json:"reason"`
				RootCauseEvidence string `json:"root_cause_evidence"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if a.CaseID <= 0 || a.FindingID <= 0 || strings.TrimSpace(a.Decision) == "" {
				return actool.Errorf("case_id, finding_id and decision are required"), nil
			}
			r, err := d.RecordFindingCaseReview(t.taskID, a.CaseID, a.FindingID, a.Decision, a.Reason, a.RootCauseEvidence, t.worker)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if t.notify != nil {
				t.notify()
			}
			return jsonResult(r)
		})

	detach := t.writeExpTool("detach_finding_case_member",
		"Remove one finding from a case with a required reason. The detached finding is permanently blocked from being merged with every remaining member in this task, and a case left with fewer than two members is dissolved (history retained). Original findings are never modified.",
		obj(map[string]any{
			"case_id":    idp("finding case id"),
			"finding_id": idp("member finding id to detach"),
			"reason":     str("required: why this finding is independent of the remaining members"),
		}, "case_id", "finding_id", "reason"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			d, err := t.findingCaseReady()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var a struct {
				CaseID    int64  `json:"case_id"`
				FindingID int64  `json:"finding_id"`
				Reason    string `json:"reason"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if strings.TrimSpace(a.Reason) == "" {
				return actool.Errorf("reason is required to detach a finding"), nil
			}
			c, err := d.DetachFindingFromCase(t.taskID, a.CaseID, a.FindingID, a.Reason, t.worker)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if t.notify != nil {
				t.notify()
			}
			return jsonResult(c)
		})

	return []actool.CoreTool{list, get, merge, updateReport, review, detach}
}

// findingCaseReadTools returns only the read-only finding-case tools
// (list_finding_cases, get_finding_case) for worker runs.
func (t *ToolSet) findingCaseReadTools() []actool.CoreTool {
	all := t.FindingCaseTools()
	return []actool.CoreTool{all[0], all[1]}
}

// TriageTools is the complete tool set of a finding-triage task: read-only
// inspection of the existing task graph/findings plus finding-case maintenance.
// It contains no shell, file, network, scan, intent, fact or finding-mutation
// tools.
func (t *ToolSet) TriageTools() []actool.CoreTool {
	tools := []actool.CoreTool{
		t.graphOverview(), t.listFindings(), t.listFacts(), t.nodeDetail(),
		t.getWorkerOutput(), t.getWorkerTrace(), t.searchAllWorkerTraces(),
		t.listGoals(), t.listAssets(), t.getAssetContext(), t.knowledgeLookup(),
		t.leaseStatus(),
	}
	return append(tools, t.FindingCaseTools()...)
}

// TriageAllowedToolNames is the fail-closed allowlist applied by AugmentTools
// to every triage-mode run (including MCP/skill/host extras and DB binding
// injection).
func TriageAllowedToolNames() map[string]bool {
	ts := NewToolSet(nil, "")
	out := make(map[string]bool)
	for _, tool := range ts.TriageTools() {
		out[tool.Name()] = true
	}
	return out
}
