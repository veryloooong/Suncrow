package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/scan"
)

func TestScanJobsReadOnlyAPI(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = m.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	td := t.TempDir()
	s := New(ctx, m, td, td, td)
	defer stopTestServer(t, s, cancel)
	h := s.Handler()
	tok, err := signJWT(s.jwtKey)
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}

	suffix := time.Now().UnixNano()
	var companyID, profileID, manualJobID int64
	if err := m.pg.QueryRow(`INSERT INTO companies(name,nkey) VALUES($1,$2) RETURNING id`,
		fmt.Sprintf("scan-api-%d", suffix), fmt.Sprintf("scan-api-%d", suffix)).Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.pg.Exec(`DELETE FROM companies WHERE id=$1`, companyID) })
	if err := m.pg.QueryRow(`INSERT INTO scan_profiles(name,definition) VALUES($1,'{"stages":[]}'::jsonb) RETURNING id`,
		fmt.Sprintf("scan-api-profile-%d", suffix)).Scan(&profileID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.pg.Exec(`DELETE FROM scan_profiles WHERE id=$1`, profileID) })
	if err := m.pg.QueryRow(`
INSERT INTO scan_jobs(name,company_id,profile_id,status,origin,target_source,scope_snapshot)
VALUES($1,$2,$3,'queued','manual','manual','{"root_domains":["example.com"]}'::jsonb)
RETURNING id`,
		fmt.Sprintf("scan-api-job-%d", suffix), companyID, profileID).Scan(&manualJobID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.pg.Exec(`DELETE FROM scan_jobs WHERE id=$1`, manualJobID) })

	var stepID int64
	if err := m.pg.QueryRow(`INSERT INTO scan_steps(job_id,stage,ordinal,state) VALUES($1,'discovery',1,'pending') RETURNING id`, manualJobID).Scan(&stepID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.pg.Exec(`
INSERT INTO scan_work_items(job_id,step_id,engine,input_key,inputs)
VALUES($1,$2,'subfinder','example.com','{"domain":"example.com"}'::jsonb)`, manualJobID, stepID); err != nil {
		t.Fatal(err)
	}

	do := func(path, token string) (*httptest.ResponseRecorder, map[string]any) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	rec, out := do(fmt.Sprintf("/api/scan/jobs?origin=manual&company_id=%d&limit=1", companyID), tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("list scan jobs: %d %s", rec.Code, rec.Body.String())
	}
	if total, _ := out["total"].(float64); total != 1 {
		t.Fatalf("total = %v, body=%s", out["total"], rec.Body.String())
	}
	jobs, _ := out["jobs"].([]any)
	if len(jobs) != 1 {
		t.Fatalf("jobs = %v", out["jobs"])
	}
	first, _ := jobs[0].(map[string]any)
	if first["name"] != fmt.Sprintf("scan-api-job-%d", suffix) || first["origin"] != scan.OriginManual {
		t.Fatalf("job = %v", first)
	}

	rec, out = do(fmt.Sprintf("/api/scan/jobs/%d", manualJobID), tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("get scan job: %d %s", rec.Code, rec.Body.String())
	}
	job, _ := out["job"].(map[string]any)
	if job == nil || job["id"].(float64) != float64(manualJobID) {
		t.Fatalf("job detail = %v", out)
	}
	if steps, _ := out["steps"].([]any); len(steps) != 1 {
		t.Fatalf("steps = %v", out["steps"])
	}
	if items, _ := out["work_items"].([]any); len(items) != 1 {
		t.Fatalf("work_items = %v", out["work_items"])
	}

	rec, out = do(fmt.Sprintf("/api/scan/jobs/%d/steps", manualJobID), tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("get scan job steps: %d %s", rec.Code, rec.Body.String())
	}
	if steps, _ := out["steps"].([]any); len(steps) != 1 {
		t.Fatalf("steps endpoint = %v", out["steps"])
	}
	rec, out = do(fmt.Sprintf("/api/scan/jobs/%d/work-items", manualJobID), tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("get scan job work items: %d %s", rec.Code, rec.Body.String())
	}
	if items, _ := out["work_items"].([]any); len(items) != 1 {
		t.Fatalf("work-items endpoint = %v", out["work_items"])
	}

	if rec, _ = do("/api/scan/jobs?origin=invalid", tok); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid origin status = %d", rec.Code)
	}
	if rec, _ = do(fmt.Sprintf("/api/scan/jobs/%d", manualJobID+999999), tok); rec.Code != http.StatusNotFound {
		t.Fatalf("missing job status = %d", rec.Code)
	}
	if rec, _ = do(fmt.Sprintf("/api/scan/jobs/%d/steps", manualJobID+999999), tok); rec.Code != http.StatusNotFound {
		t.Fatalf("missing job steps status = %d", rec.Code)
	}
	if rec, _ = do("/api/scan/jobs", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d", rec.Code)
	}
}

func TestScanJobAssetDiffAPI(t *testing.T) {
	h := newScanAPIHarness(t)
	suffix := time.Now().UnixNano()
	baseJobID, baseRunID := createAPIScanDiffJob(t, h.s.m.pg, fmt.Sprintf("api-diff-base-%d", suffix))
	currentJobID, currentRunID := createAPIScanDiffJob(t, h.s.m.pg, fmt.Sprintf("api-diff-current-%d", suffix))
	now := time.Now().UTC()

	insertObservation := func(jobID, runID int64, key, hash, data string) {
		t.Helper()
		if _, err := h.s.m.pg.Exec(`
INSERT INTO scan_observations(job_id,run_id,kind,asset_key,observed_at,data,record_hash)
VALUES($1,$2,'service',$3,$4,$5::jsonb,$6)`,
			jobID, runID, key, now, data, hash); err != nil {
			t.Fatal(err)
		}
	}
	insertObservation(baseJobID, baseRunID, "same.example", "api-base-same", `{"v":1}`)
	insertObservation(currentJobID, currentRunID, "same.example", "api-current-same", `{"v":1}`)
	insertObservation(baseJobID, baseRunID, "removed.example", "api-base-removed", `{"v":2}`)
	insertObservation(currentJobID, currentRunID, "added.example", "api-current-added", `{"v":3}`)
	insertObservation(baseJobID, baseRunID, "changed.example", "api-base-changed", `{"v":4}`)
	insertObservation(currentJobID, currentRunID, "changed.example", "api-current-changed", `{"v":5}`)

	rec, out := h.do(http.MethodGet, fmt.Sprintf("/api/scan/jobs/%d/diff?base=%d", currentJobID, baseJobID), h.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("diff: %d %s", rec.Code, rec.Body.String())
	}
	diff, _ := out["diff"].(map[string]any)
	if diff == nil || diff["added"].(float64) != 1 || diff["changed"].(float64) != 1 || diff["removed"].(float64) != 1 {
		t.Fatalf("diff = %v", out["diff"])
	}
	if items, _ := diff["items"].([]any); len(items) != 3 {
		t.Fatalf("diff items = %v", diff["items"])
	}
	changedItem := func() map[string]any {
		for _, raw := range diff["items"].([]any) {
			item, _ := raw.(map[string]any)
			if item["asset_key"] == "changed.example" {
				return item
			}
		}
		return nil
	}()
	if changedItem == nil {
		t.Fatalf("changed item missing: %v", diff["items"])
	}
	changes, _ := changedItem["changes"].([]any)
	if len(changes) != 1 || changedItem["changes_total"].(float64) != 1 {
		t.Fatalf("field changes = %v", changedItem)
	}
	change, _ := changes[0].(map[string]any)
	if change["field"] != "v" || change["before"] != "4" || change["after"] != "5" {
		t.Fatalf("field change = %v", changes[0])
	}

	rec, out = h.do(http.MethodGet, fmt.Sprintf("/api/scan/jobs/%d/diff?base=%d&change=added", currentJobID, baseJobID), h.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered diff: %d %s", rec.Code, rec.Body.String())
	}
	diff, _ = out["diff"].(map[string]any)
	if diff["matched"].(float64) != 1 || len(diff["items"].([]any)) != 1 {
		t.Fatalf("added filter = %v", diff)
	}

	rec, out = h.do(http.MethodGet, fmt.Sprintf("/api/scan/jobs/%d/diff?base=%d&field=v", currentJobID, baseJobID), h.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("field-filtered diff: %d %s", rec.Code, rec.Body.String())
	}
	diff, _ = out["diff"].(map[string]any)
	if diff["matched"].(float64) != 1 || len(diff["items"].([]any)) != 1 {
		t.Fatalf("field filter = %v", diff)
	}
	if fields, _ := diff["fields"].([]any); len(fields) != 1 || fields[0] != "v" {
		t.Fatalf("diff field list = %v", diff["fields"])
	}

	if rec, _ = h.do(http.MethodGet, fmt.Sprintf("/api/scan/jobs/%d/diff", currentJobID), h.token, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing base = %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ = h.do(http.MethodGet, fmt.Sprintf("/api/scan/jobs/%d/diff?base=%d", currentJobID, currentJobID), h.token, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("same base = %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ = h.do(http.MethodGet, fmt.Sprintf("/api/scan/jobs/%d/diff?base=%d", currentJobID, currentJobID+baseJobID+999999), h.token, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown base = %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ = h.do(http.MethodGet, fmt.Sprintf("/api/scan/jobs/%d/diff?base=%d&change=invalid", currentJobID, baseJobID), h.token, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid change filter = %d %s", rec.Code, rec.Body.String())
	}
}

func createAPIScanDiffJob(t *testing.T, d *db.DB, name string) (jobID, runID int64) {
	t.Helper()
	if err := d.QueryRow(`
INSERT INTO scan_jobs(name,status,origin,target_source,scope_snapshot)
VALUES($1,'completed','manual','manual','{"root_domains":["example.com"]}'::jsonb)
RETURNING id`, name).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM scan_jobs WHERE id=$1`, jobID) })

	var stepID, workItemID int64
	if err := d.QueryRow(`INSERT INTO scan_steps(job_id,stage,ordinal,state) VALUES($1,'websites',1,'done') RETURNING id`, jobID).
		Scan(&stepID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`
INSERT INTO scan_work_items(job_id,step_id,engine,input_key,state)
VALUES($1,$2,'httpx',$3,'succeeded')
RETURNING id`, jobID, stepID, name).Scan(&workItemID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`
INSERT INTO scan_runs(work_item_id,node_instance_id,lease_epoch,engine,status)
VALUES($1,'api-diff-test',1,'httpx','succeeded')
RETURNING id`, workItemID).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	return jobID, runID
}
