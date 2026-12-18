package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

// findingDTOStandaloneID must read FindingID only. Task-node DTOs carry the
// exploration node id in ID; falling back to it could attach an unrelated
// finding's case to a node whose id happens to collide with a standalone id.
func TestFindingDTOStandaloneIDNeverFallsBackToNodeID(t *testing.T) {
	cases := []struct {
		name string
		dto  FindingDTO
		want int64
	}{
		{"node id only", FindingDTO{ID: "42"}, 0},
		{"standalone id wins over node id", FindingDTO{ID: "42", FindingID: "99"}, 99},
		{"garbage", FindingDTO{FindingID: "not-a-number"}, 0},
		{"empty", FindingDTO{}, 0},
	}
	for _, tc := range cases {
		if got := findingDTOStandaloneID(tc.dto); got != tc.want {
			t.Errorf("%s: findingDTOStandaloneID=%d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestEngineTaskReadinessUsesOverride(t *testing.T) {
	e := &Engine{}
	triage := &Task{ID: "7", TaskMode: db.TaskModeTriage}
	goal := &Task{ID: "8", TaskMode: db.TaskModeGoal}
	if e.ReadyFor(triage) {
		t.Fatal("without a resolver or override a triage task must not be ready")
	}
	e.SetTaskReadiness(func(t *Task) bool {
		return t != nil && t.TaskMode == db.TaskModeTriage
	})
	if !e.ReadyFor(triage) {
		t.Fatal("task readiness override was not used")
	}
	if e.ReadyFor(goal) {
		t.Fatal("task readiness override must control non-triage tasks too")
	}
}

func TestStartTriageTaskReleasesRuntimeStateWithoutStore(t *testing.T) {
	e := &Engine{runtimes: map[string]*taskRuntime{}}
	s := &Server{ctx: context.Background(), engine: e}
	task := &Task{ID: "4242", TaskMode: db.TaskModeTriage}
	s.startTriageTask(task)
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.triageMu.Lock()
		running := s.triageRunning[task.ID]
		s.triageMu.Unlock()
		if !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("triage runtime state was not released after the run returned")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if e.Started(task.ID) {
		t.Fatal("engine started flag leaked after triage run")
	}
}

type findingCaseAPITest struct {
	t     *testing.T
	s     *Server
	h     http.Handler
	token string
}

func newFindingCaseAPITest(t *testing.T) *findingCaseAPITest {
	t.Helper()
	s, _, _ := trafficEvidenceServer(t)
	token, err := signJWT(s.jwtKey)
	if err != nil {
		t.Fatal(err)
	}
	return &findingCaseAPITest{t: t, s: s, h: s.Handler(), token: token}
}

func (h *findingCaseAPITest) do(token, method, path, body string) *httptest.ResponseRecorder {
	h.t.Helper()
	var rdr *strings.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

func (h *findingCaseAPITest) createTaskWithFindings(tag string, n int) (*Task, []int64) {
	h.t.Helper()
	task, err := h.s.m.CreateTaskWithOptions("finding-case-api "+tag, "group findings", db.TaskCreateOptions{})
	if err != nil {
		h.t.Fatal(err)
	}
	taskID := mustTaskID(h.t, task.ID)
	h.t.Cleanup(func() {
		_, _ = h.s.m.pg.Exec(`DELETE FROM audit_events WHERE target LIKE $1`, fmt.Sprintf("finding_case:%%"))
		_, _ = h.s.m.pg.DeleteFindingsByTask(taskID)
		_ = h.s.m.pg.DeleteTask(taskID)
	})
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		id, err := h.s.m.pg.AddFinding(taskID, 0, "sqli", fmt.Sprintf("API case %s %d", tag, i),
			db.SeverityHigh, fmt.Sprintf("summary %s %d", tag, i), fmt.Sprintf("evidence %s %d", tag, i), "worker", nil)
		if err != nil {
			h.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return task, ids
}

func decodeFindingCase(t *testing.T, rec *httptest.ResponseRecorder) db.FindingCase {
	t.Helper()
	var c db.FindingCase
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
		t.Fatalf("decode finding case: %v; body=%s", err, rec.Body.String())
	}
	return c
}

func TestFindingCaseAPICrudDecisionsAndDTOAttachment(t *testing.T) {
	h := newFindingCaseAPITest(t)
	task, ids := h.createTaskWithFindings("crud", 3)
	f1, f2, f3 := ids[0], ids[1], ids[2]

	rec := h.do(h.token, http.MethodPost, "/api/tasks/"+task.ID+"/finding-cases",
		fmt.Sprintf(`{"finding_ids":[%d,%d],"title":"Shared root cause","summary":"same unsafe query builder"}`, f1, f2))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create finding case: %d %s", rec.Code, rec.Body.String())
	}
	c := decodeFindingCase(t, rec)
	if c.ID <= 0 || c.State != db.FindingCaseActive || c.ReportVersion != 1 || len(c.Members) != 2 {
		t.Fatalf("unexpected created case: %+v", c)
	}
	if c.CreatedBy == "" {
		t.Fatal("created_by must record the acting user")
	}

	// Audit event recorded for the create.
	var audits int
	if err := h.s.m.pg.QueryRow(`SELECT count(*) FROM audit_events WHERE action='finding_case.create' AND target=$1`,
		fmt.Sprintf("finding_case:%d", c.ID)).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("create audit rows=%d, want 1", audits)
	}

	rec = h.do(h.token, http.MethodGet, "/api/tasks/"+task.ID+"/finding-cases", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list cases: %d %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		TaskID string           `json:"task_id"`
		Items  []db.FindingCase `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.TaskID != task.ID || len(listed.Items) != 1 || listed.Items[0].ID != c.ID {
		t.Fatalf("listed cases = %+v", listed)
	}

	rec = h.do(h.token, http.MethodGet, fmt.Sprintf("/api/exploration/finding-cases/%d", c.ID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get case: %d %s", rec.Code, rec.Body.String())
	}

	rec = h.do(h.token, http.MethodPost, fmt.Sprintf("/api/exploration/finding-cases/%d/merge", c.ID),
		fmt.Sprintf(`{"finding_ids":[%d]}`, f3))
	if rec.Code != http.StatusOK {
		t.Fatalf("merge case: %d %s", rec.Code, rec.Body.String())
	}
	if merged := decodeFindingCase(t, rec); len(merged.Members) != 3 {
		t.Fatalf("merged members=%d, want 3", len(merged.Members))
	}

	rec = h.do(h.token, http.MethodPatch, fmt.Sprintf("/api/exploration/finding-cases/%d/report", c.ID),
		fmt.Sprintf(`{"expected_version":%d,"report":"# Unified report","severity":"critical"}`, c.ReportVersion))
	if rec.Code != http.StatusOK {
		t.Fatalf("update report: %d %s", rec.Code, rec.Body.String())
	}
	updated := decodeFindingCase(t, rec)
	if updated.ReportVersion != 2 || updated.Report != "# Unified report" || updated.Severity != db.SeverityCritical {
		t.Fatalf("unexpected report update: %+v", updated)
	}
	rec = h.do(h.token, http.MethodPatch, fmt.Sprintf("/api/exploration/finding-cases/%d/report", c.ID),
		`{"expected_version":1,"report":"stale"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale report version status=%d, want 409; body=%s", rec.Code, rec.Body.String())
	}

	// A merged review without root-cause evidence is downgraded to independent.
	rec = h.do(h.token, http.MethodPost, fmt.Sprintf("/api/exploration/finding-cases/%d/review", c.ID),
		fmt.Sprintf(`{"finding_id":%d,"decision":"merged","reason":"looks similar"}`, f1))
	if rec.Code != http.StatusOK {
		t.Fatalf("review downgrade: %d %s", rec.Code, rec.Body.String())
	}
	var review db.FindingCaseReview
	if err := json.Unmarshal(rec.Body.Bytes(), &review); err != nil {
		t.Fatal(err)
	}
	if review.Decision != db.FindingCaseDecisionIndependent {
		t.Fatalf("review without root cause evidence = %q, want independent", review.Decision)
	}
	rec = h.do(h.token, http.MethodPost, fmt.Sprintf("/api/exploration/finding-cases/%d/review", c.ID),
		fmt.Sprintf(`{"finding_id":%d,"decision":"merged","reason":"same handler","root_cause_evidence":"both hit the same unsafe query builder with raw tenant input"}`, f1))
	if rec.Code != http.StatusOK {
		t.Fatalf("merged review: %d %s", rec.Code, rec.Body.String())
	}
	var mergedReview db.FindingCaseReview
	if err := json.Unmarshal(rec.Body.Bytes(), &mergedReview); err != nil {
		t.Fatal(err)
	}
	if mergedReview.Decision != db.FindingCaseDecisionMerged {
		t.Fatalf("review with root cause evidence = %q, want merged", mergedReview.Decision)
	}

	// DTO: detail endpoint and global list both expose finding_case_id.
	rec = h.do(h.token, http.MethodGet, fmt.Sprintf("/api/exploration/findings/%d", f1), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get finding: %d %s", rec.Code, rec.Body.String())
	}
	var dto FindingDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &dto); err != nil {
		t.Fatal(err)
	}
	if dto.FindingCaseID != strconv.FormatInt(c.ID, 10) {
		t.Fatalf("detail finding_case_id=%q, want %d", dto.FindingCaseID, c.ID)
	}

	rec = h.do(h.token, http.MethodGet, "/api/exploration/findings?q="+url.QueryEscape("summary crud 0"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list findings: %d %s", rec.Code, rec.Body.String())
	}
	var list []FindingDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	foundInList := false
	for _, d := range list {
		if d.FindingID == strconv.FormatInt(f1, 10) {
			foundInList = d.FindingCaseID == strconv.FormatInt(c.ID, 10)
		}
	}
	if !foundInList {
		t.Fatalf("global findings list missing finding_case_id for finding %d: %s", f1, rec.Body.String())
	}

	// MCP list/get expose the same case id.
	mcpArgs, _ := json.Marshal(map[string]any{"q": "summary crud 0"})
	mcpList, err := h.s.mcpListFindings(mcpArgs)
	if err != nil {
		t.Fatal(err)
	}
	mcpItems, _ := mcpList.(map[string]any)["items"].([]FindingDTO)
	mcpFound := false
	for _, d := range mcpItems {
		if d.FindingID == strconv.FormatInt(f1, 10) && d.FindingCaseID == strconv.FormatInt(c.ID, 10) {
			mcpFound = true
		}
	}
	if !mcpFound {
		t.Fatalf("mcp list findings did not expose finding_case_id: %+v", mcpList)
	}
	mcpGet, err := h.s.mcpGetFinding(json.RawMessage(fmt.Sprintf(`{"id":%d}`, f1)))
	if err != nil {
		t.Fatal(err)
	}
	if got := mcpGet.(FindingDTO).FindingCaseID; got != strconv.FormatInt(c.ID, 10) {
		t.Fatalf("mcp get finding_case_id=%q, want %d", got, c.ID)
	}

	// Detach one member: case stays active with the remaining pair.
	rec = h.do(h.token, http.MethodPost, fmt.Sprintf("/api/exploration/finding-cases/%d/detach", c.ID),
		fmt.Sprintf(`{"finding_id":%d,"reason":"different root cause"}`, f3))
	if rec.Code != http.StatusOK {
		t.Fatalf("detach f3: %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeFindingCase(t, rec); got.State != db.FindingCaseActive || len(got.Members) != 2 {
		t.Fatalf("after detach: %+v", got)
	}
	// Detach another: fewer than two remain -> dissolved.
	rec = h.do(h.token, http.MethodPost, fmt.Sprintf("/api/exploration/finding-cases/%d/detach", c.ID),
		fmt.Sprintf(`{"finding_id":%d,"reason":"independent"}`, f2))
	if rec.Code != http.StatusOK {
		t.Fatalf("detach f2: %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeFindingCase(t, rec); got.State != db.FindingCaseDissolved || len(got.Members) != 0 {
		t.Fatalf("after dissolving detach: %+v", got)
	}
	// Merging into a dissolved case is a conflict.
	rec = h.do(h.token, http.MethodPost, fmt.Sprintf("/api/exploration/finding-cases/%d/merge", c.ID),
		fmt.Sprintf(`{"finding_ids":[%d]}`, f1))
	if rec.Code != http.StatusConflict {
		t.Fatalf("merge dissolved case status=%d, want 409; body=%s", rec.Code, rec.Body.String())
	}

	// Input / lookup errors.
	if rec = h.do(h.token, http.MethodGet, "/api/exploration/finding-cases/not-a-number", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid case id status=%d, want 400", rec.Code)
	}
	if rec = h.do(h.token, http.MethodGet, "/api/exploration/finding-cases/999999999999", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing case status=%d, want 404", rec.Code)
	}
	rec = h.do(h.token, http.MethodPost, "/api/tasks/"+task.ID+"/finding-cases", `{"finding_ids":[1]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("single-finding case status=%d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	rec = h.do(h.token, http.MethodPatch, fmt.Sprintf("/api/exploration/finding-cases/%d/report", c.ID), `{"report":"x"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing expected_version status=%d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestFindingCaseAPIPermissions(t *testing.T) {
	h := newFindingCaseAPITest(t)
	task, ids := h.createTaskWithFindings("perm", 2)
	_, viewerToken := newChatBridgeLinkTestUser(t, h.s, db.UserRoleViewer)

	rec := h.do(viewerToken, http.MethodGet, "/api/tasks/"+task.ID+"/finding-cases", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer list cases: %d %s, want 200", rec.Code, rec.Body.String())
	}
	rec = h.do(viewerToken, http.MethodPost, "/api/tasks/"+task.ID+"/finding-cases",
		fmt.Sprintf(`{"finding_ids":[%d,%d]}`, ids[0], ids[1]))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create case: %d %s, want 403", rec.Code, rec.Body.String())
	}

	// Admin creates the case; a viewer may read it but may not mutate it.
	rec = h.do(h.token, http.MethodPost, "/api/tasks/"+task.ID+"/finding-cases",
		fmt.Sprintf(`{"finding_ids":[%d,%d]}`, ids[0], ids[1]))
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin create case: %d %s", rec.Code, rec.Body.String())
	}
	c := decodeFindingCase(t, rec)
	if rec = h.do(viewerToken, http.MethodGet, fmt.Sprintf("/api/exploration/finding-cases/%d", c.ID), ""); rec.Code != http.StatusOK {
		t.Fatalf("viewer get case: %d %s, want 200", rec.Code, rec.Body.String())
	}
	if rec = h.do(viewerToken, http.MethodPost, fmt.Sprintf("/api/exploration/finding-cases/%d/review", c.ID),
		fmt.Sprintf(`{"finding_id":%d,"decision":"independent"}`, ids[0])); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer review: %d %s, want 403", rec.Code, rec.Body.String())
	}
}
