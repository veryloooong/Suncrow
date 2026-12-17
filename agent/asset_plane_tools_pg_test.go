package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

func TestAssetPlaneToolRedaction(t *testing.T) {
	input := map[string]any{
		"password": "plain-password-123",
		"evidence": map[string]any{"token": "observation-secret-321"},
		"nested": map[string]any{
			"client_secret": "secret-value-456",
			"api_key":       "api-key-654",
			"safe":          "visible-value",
			"note":          "Authorization: Bearer tok-value-789 client_secret=assign-secret-999",
		},
	}
	redacted, ok := redactAssetPlaneValue(input).(map[string]any)
	if !ok {
		t.Fatal("redacted value is not a map")
	}
	raw, err := json.Marshal(redacted)
	if err != nil {
		t.Fatal(err)
	}
	output := string(raw)
	for _, secret := range []string{
		"plain-password-123",
		"observation-secret-321",
		"secret-value-456",
		"api-key-654",
		"tok-value-789",
		"assign-secret-999",
	} {
		if strings.Contains(output, secret) {
			t.Fatalf("redacted output leaked %q: %s", secret, output)
		}
	}
	if !strings.Contains(output, "visible-value") {
		t.Fatalf("redacted output dropped safe value: %s", output)
	}
	if _, exists := redacted["password"]; exists {
		t.Fatalf("password key was not removed: %s", output)
	}
	if _, exists := redacted["evidence"]; exists {
		t.Fatalf("evidence was not removed: %s", output)
	}
	text := redactAssetPlaneText("dial failed: password=super-secret Bearer abc.def")
	if strings.Contains(text, "super-secret") || strings.Contains(text, "abc.def") {
		t.Fatalf("error text was not redacted: %s", text)
	}
}

func insertAgentPlaneHost(t *testing.T, d *db.DB, scopeID int64, key, name, extraJSON string) int64 {
	t.Helper()
	var refID int64
	if err := d.QueryRow(`
INSERT INTO asset_refs(owner_scope_id, plane, kind, ref_key, display_name)
VALUES ($1,'intranet','host',$2,$3) RETURNING id`, scopeID, key, name).Scan(&refID); err != nil {
		t.Fatalf("insert ref %s: %v", key, err)
	}
	if _, err := d.Exec(`UPDATE asset_refs SET local_id=id WHERE id=$1`, refID); err != nil {
		t.Fatalf("set ref local_id: %v", err)
	}
	if _, err := d.Exec(`
INSERT INTO intranet_hosts(ref_id, owner_scope_id, host_key, hostname, join_state, extra)
VALUES ($1,$2,$3,$4,'workgroup',$5::jsonb)`, refID, scopeID, key, name, extraJSON); err != nil {
		t.Fatalf("insert host %s: %v", name, err)
	}
	return refID
}

func TestAssetPlaneToolsScopeAndRedactionPG(t *testing.T) {
	d := testDB(t)
	t.Cleanup(func() { _ = d.Close() })
	stamp := time.Now().UnixNano()

	companyA, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Agent plane A %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	companyB, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Agent plane B %d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Companies().DeleteCompanyWithAssets(companyA, true)
		_, _ = d.Companies().DeleteCompanyWithAssets(companyB, true)
	})

	task, err := d.CreateTaskWithOptions("asset plane tools", "test scope", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	multiTask, err := d.CreateTaskWithOptions("asset plane tools multi", "test multi scope", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(multiTask.ID) })
	unscopedTask, err := d.CreateTaskWithOptions("asset plane tools unscoped", "test unscoped", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(unscopedTask.ID) })

	scopeA, err := d.AssetPlanes().ResolveOwnerScope("", companyA, false)
	if err != nil {
		t.Fatal(err)
	}
	scopeB, err := d.AssetPlanes().ResolveOwnerScope("", companyB, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO task_scope(task_id, kind, company_id, approved_by_operator, source)
VALUES ($1,'company',$2,true,'manual'), ($1,'company',$3,false,'manual')`, task.ID, companyA, companyB); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO task_scope(task_id, kind, company_id, approved_by_operator, source)
VALUES ($1,'company',$2,true,'manual'), ($1,'company',$3,true,'manual')`, multiTask.ID, companyA, companyB); err != nil {
		t.Fatal(err)
	}

	refA := insertAgentPlaneHost(t, d, scopeA.ID, fmt.Sprintf("host-a-%d", stamp), "COMPANY-A-HOST", `{
		"password":"plain-password-123",
		"api_key":"api-key-654",
		"safe":"visible-value",
		"nested":{"client_secret":"secret-value-456"},
		"note":"Authorization: Bearer tok-value-789 client_secret=assign-secret-999"
	}`)
	refB := insertAgentPlaneHost(t, d, scopeB.ID, fmt.Sprintf("host-b-%d", stamp), "COMPANY-B-HOST", `{}`)
	if _, err := d.Exec(`
INSERT INTO asset_observations(owner_scope_id, asset_ref_id, source_kind, source_id, method, confidence, evidence)
VALUES ($1,$2,'internal_scan',$3,'port-scan',0.9,$4::jsonb)`,
		scopeA.ID, refA, fmt.Sprintf("obs-%d", stamp), `{"token":"observation-secret-321"}`); err != nil {
		t.Fatal(err)
	}

	tools := NewToolSet(nil, "worker")
	tools.SetTaskID(task.ID)
	tools.SetAssetStore(d.Assets(), d.Companies())

	out := callGuardTool(t, tools.getAssetPlaneOverview(), `{"plane":"intranet"}`)
	if out.IsError {
		t.Fatalf("overview failed: %s", out.Flatten())
	}
	var overview struct {
		OwnerScope db.AssetOwnerScope `json:"owner_scope"`
		Counts     map[string]int     `json:"counts"`
	}
	if err := json.Unmarshal([]byte(out.Flatten()), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if overview.OwnerScope.CompanyID == nil || *overview.OwnerScope.CompanyID != companyA {
		t.Fatalf("overview scope = %+v, want company %d", overview.OwnerScope, companyA)
	}
	if overview.Counts["host"] != 1 {
		t.Fatalf("overview host count = %d, want 1: %+v", overview.Counts["host"], overview.Counts)
	}

	out = callGuardTool(t, tools.getAssetPlaneOverview(), fmt.Sprintf(
		`{"plane":"intranet","company_id":%d}`, companyB))
	if !out.IsError || !strings.Contains(out.Flatten(), "outside this task's approved company scope") {
		t.Fatalf("unapproved company B was accepted: %s", out.Flatten())
	}

	out = callGuardTool(t, tools.searchAssetPlane(), `{"plane":"intranet"}`)
	if out.IsError {
		t.Fatalf("search failed: %s", out.Flatten())
	}
	var list struct {
		Total int                 `json:"total"`
		Items []db.AssetPlaneItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(out.Flatten()), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].RefID != refA {
		t.Fatalf("search leaked another scope: %+v", list)
	}
	if strings.Contains(out.Flatten(), "COMPANY-B-HOST") {
		t.Fatalf("search result leaked another scope: %s", out.Flatten())
	}

	out = callGuardTool(t, tools.searchAssetPlane(), fmt.Sprintf(
		`{"plane":"intranet","company_id":%d}`, companyB))
	if !out.IsError || !strings.Contains(out.Flatten(), "outside this task's approved company scope") {
		t.Fatalf("search with unapproved company B was accepted: %s", out.Flatten())
	}

	out = callGuardTool(t, tools.getAssetPlaneItem(), fmt.Sprintf(
		`{"plane":"intranet","ref_id":%d}`, refA))
	if out.IsError {
		t.Fatalf("detail failed: %s", out.Flatten())
	}
	detail := out.Flatten()
	for _, secret := range []string{
		"plain-password-123",
		"api-key-654",
		"secret-value-456",
		"tok-value-789",
		"assign-secret-999",
		"observation-secret-321",
	} {
		if strings.Contains(detail, secret) {
			t.Fatalf("detail leaked %q: %s", secret, detail)
		}
	}
	if !strings.Contains(detail, "visible-value") {
		t.Fatalf("detail lost safe extra field: %s", detail)
	}
	if strings.Contains(detail, `"evidence":`) {
		t.Fatalf("detail included observation evidence: %s", detail)
	}

	for _, refID := range []int64{refB} {
		out = callGuardTool(t, tools.getAssetPlaneItem(), fmt.Sprintf(
			`{"plane":"intranet","ref_id":%d}`, refID))
		if !out.IsError || strings.Contains(out.Flatten(), "COMPANY-B-HOST") {
			t.Fatalf("detail leaked ref %d: %s", refID, out.Flatten())
		}
	}

	out = callGuardTool(t, tools.getAssetPlaneItem(), fmt.Sprintf(
		`{"plane":"intranet","ref_id":%d,"company_id":%d}`, refB, companyB))
	if !out.IsError || !strings.Contains(out.Flatten(), "outside this task's approved company scope") {
		t.Fatalf("detail with unapproved company B was accepted: %s", out.Flatten())
	}

	multiTools := NewToolSet(nil, "worker")
	multiTools.SetTaskID(multiTask.ID)
	multiTools.SetAssetStore(d.Assets(), d.Companies())
	out = callGuardTool(t, multiTools.getAssetPlaneOverview(), `{"plane":"intranet"}`)
	if !out.IsError || !strings.Contains(out.Flatten(), "multiple approved companies") {
		t.Fatalf("multi-company task without company_id was accepted: %s", out.Flatten())
	}
	out = callGuardTool(t, multiTools.getAssetPlaneOverview(), fmt.Sprintf(
		`{"plane":"intranet","company_id":%d}`, companyB))
	if out.IsError {
		t.Fatalf("multi-company task explicit company B failed: %s", out.Flatten())
	}
	var explicit struct {
		OwnerScope db.AssetOwnerScope `json:"owner_scope"`
		Counts     map[string]int     `json:"counts"`
	}
	if err := json.Unmarshal([]byte(out.Flatten()), &explicit); err != nil {
		t.Fatalf("decode explicit overview: %v", err)
	}
	if explicit.OwnerScope.CompanyID == nil || *explicit.OwnerScope.CompanyID != companyB ||
		explicit.Counts["host"] != 1 {
		t.Fatalf("explicit company B overview = %+v", explicit)
	}

	unscoped := NewToolSet(nil, "worker")
	unscoped.SetTaskID(unscopedTask.ID)
	unscoped.SetAssetStore(d.Assets(), d.Companies())
	out = callGuardTool(t, unscoped.searchAssetPlane(), `{"plane":"intranet"}`)
	if !out.IsError || !strings.Contains(out.Flatten(), "no operator-approved company scope") {
		t.Fatalf("unscoped task read asset planes: %s", out.Flatten())
	}
}
