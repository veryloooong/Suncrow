package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
)

// TestTaskCategoryBatchRoute pins the contract of the batch move endpoint: it is
// registered ahead of the /api/tasks/{id}/... patterns, it validates the request
// before touching the database, and it reports unknown ids per task instead of
// failing the whole batch.
func TestTaskCategoryBatchRoute(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	defer m.Close()

	td := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	s := New(ctx, m, td, td, td)
	defer stopTestServer(t, s, cancel)
	h := s.Handler()
	token, err := signJWT(s.jwtKey)
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tasks/category/batch", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// category_id is required, and omitting it must not be read as "uncategorize".
	if rec := post(`{"task_ids":["1"]}`); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "category_id is required") {
		t.Fatalf("missing category_id: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// An empty selection is rejected before any database work.
	if rec := post(`{"task_ids":[],"category_id":null}`); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "task_ids count must be") {
		t.Fatalf("empty task_ids: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Unknown and malformed ids come back as per-task failures on a 200, so the
	// caller can tell exactly which selections went stale.
	rec := post(`{"task_ids":["999999999","abc","999999999"],"category_id":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		Items []struct {
			ID    string `json:"id"`
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		} `json:"items"`
		Category *struct {
			ID int64 `json:"id"`
		} `json:"category"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	// The duplicate id is collapsed, so two entries remain.
	if len(response.Items) != 2 {
		t.Fatalf("items=%+v, want 2 after de-duplication", response.Items)
	}
	if response.Items[0].ID != "999999999" || response.Items[0].OK || response.Items[0].Error != "task not found" {
		t.Fatalf("unknown id entry=%+v", response.Items[0])
	}
	if response.Items[1].ID != "abc" || response.Items[1].OK || response.Items[1].Error != "bad task id" {
		t.Fatalf("malformed id entry=%+v", response.Items[1])
	}
	if response.Category != nil {
		t.Fatalf("category=%+v, want null when clearing", response.Category)
	}
}

func systemCategoryIDs(t *testing.T, g *gateServer) map[string]float64 {
	t.Helper()
	code, body := g.do(t, http.MethodGet, "/api/task-categories", "")
	if code != http.StatusOK {
		t.Fatalf("list task categories: status=%d body=%v", code, body)
	}
	rawCategories, _ := body["categories"].([]any)
	out := map[string]float64{}
	for _, raw := range rawCategories {
		category, _ := raw.(map[string]any)
		key, _ := category["system_key"].(string)
		id, _ := category["id"].(float64)
		if key != "" && id > 0 {
			out[key] = id
		}
	}
	for _, definition := range db.DefaultTaskCategories {
		if out[definition.SystemKey] == 0 {
			t.Fatalf("system category %q missing from /api/task-categories: %v", definition.SystemKey, body)
		}
	}
	return out
}

func TestCreateTaskCategoryModesAPI(t *testing.T) {
	g := newGateServer(t)
	assetsID := int64(systemCategoryIDs(t, g)[db.TaskCategoryKeyAssetDiscovery])

	postTask := func(payload map[string]any) (int, map[string]any) {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return g.do(t, http.MethodPost, "/api/tasks", string(raw))
	}
	createAndCleanup := func(payload map[string]any) map[string]any {
		t.Helper()
		code, body := postTask(payload)
		if code != http.StatusCreated {
			t.Fatalf("create task: status=%d body=%v", code, body)
		}
		id, _ := body["id"].(string)
		if id == "" {
			t.Fatalf("created task missing id: %v", body)
		}
		g.cleanupTask(t, id)
		return body
	}

	autoBody := createAndCleanup(map[string]any{
		"description":   "对 acme.com 做子域枚举和端口扫描",
		"goal":          "整理资产发现结果",
		"category_mode": "auto",
	})
	if autoBody["category_source"] != db.TaskCategorySourceAuto ||
		autoBody["category_name"] != "资产发现" ||
		autoBody["category_classifier_version"] != taskCategoryClassifierVersion {
		t.Fatalf("auto categorized task=%v", autoBody)
	}
	if confidence, _ := autoBody["category_confidence"].(float64); confidence < 0.5 || confidence > 0.95 {
		t.Fatalf("auto confidence=%v body=%v", autoBody["category_confidence"], autoBody)
	}
	if reason, _ := autoBody["category_reason"].(string); !strings.Contains(reason, "命中") {
		t.Fatalf("auto reason=%q, want hit labels", reason)
	}

	manualBody := createAndCleanup(map[string]any{
		"description":   "手工归类任务",
		"goal":          "整理文档",
		"category_mode": "manual",
		"category_id":   assetsID,
	})
	if manualBody["category_source"] != db.TaskCategorySourceManual ||
		manualBody["category_name"] != "资产发现" || manualBody["category_confidence"] != nil ||
		manualBody["category_reason"] != nil {
		t.Fatalf("manual categorized task=%v", manualBody)
	}

	legacyManual := createAndCleanup(map[string]any{
		"description": "旧客户端手工分类",
		"goal":        "整理文档",
		"category_id": assetsID,
	})
	if legacyManual["category_source"] != db.TaskCategorySourceManual || legacyManual["category_name"] != "资产发现" {
		t.Fatalf("legacy manual task=%v", legacyManual)
	}

	legacyAuto := createAndCleanup(map[string]any{
		"description": "渗透测试",
		"goal":        "对 example.com 做渗透测试",
	})
	if legacyAuto["category_source"] != db.TaskCategorySourceUncategorized ||
		legacyAuto["category_id"] != nil || legacyAuto["category_reason"] != "未命中可靠分类规则" {
		t.Fatalf("legacy auto task=%v", legacyAuto)
	}

	noneBody := createAndCleanup(map[string]any{
		"description":   "子域枚举和端口扫描",
		"goal":          "资产发现",
		"category_mode": "none",
	})
	if noneBody["category_source"] != db.TaskCategorySourceUncategorized || noneBody["category_id"] != nil {
		t.Fatalf("none mode task=%v", noneBody)
	}

	for _, tc := range []struct {
		name    string
		payload map[string]any
		wantMsg string
	}{
		{
			name:    "manual without id",
			payload: map[string]any{"description": "任务", "goal": "目标", "category_mode": "manual"},
			wantMsg: "category_id is required in manual category mode",
		},
		{
			name:    "manual unknown id",
			payload: map[string]any{"description": "任务", "goal": "目标", "category_mode": "manual", "category_id": 999999999},
			wantMsg: "task category not found or invalid",
		},
		{
			name:    "auto with id",
			payload: map[string]any{"description": "任务", "goal": "目标", "category_mode": "auto", "category_id": assetsID},
			wantMsg: "category_id must be omitted in auto category mode",
		},
		{
			name:    "none with id",
			payload: map[string]any{"description": "任务", "goal": "目标", "category_mode": "none", "category_id": assetsID},
			wantMsg: "category_id must be omitted in none category mode",
		},
		{
			name:    "invalid mode",
			payload: map[string]any{"description": "任务", "goal": "目标", "category_mode": "sometimes"},
			wantMsg: "category_mode must be auto, manual, or none",
		},
	} {
		code, body := postTask(tc.payload)
		if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), tc.wantMsg) {
			t.Fatalf("%s: status=%d body=%v, want 400 containing %q", tc.name, code, body, tc.wantMsg)
		}
	}
}

func TestTaskCategoryLifecycleAPI(t *testing.T) {
	g := newGateServer(t)
	systemIDs := systemCategoryIDs(t, g)
	assetsID := int64(systemIDs[db.TaskCategoryKeyAssetDiscovery])

	code, body := g.do(t, http.MethodPost, "/api/task-categories", `{"name":"临时分类"}`)
	if code != http.StatusCreated {
		t.Fatalf("create custom category: status=%d body=%v", code, body)
	}
	customID := int64(body["id"].(float64))
	t.Cleanup(func() {
		_, _ = g.m.pg.DeleteTaskCategory(customID)
	})

	code, body = g.do(t, http.MethodDelete, fmt.Sprintf("/api/task-categories/%d", assetsID), "")
	if code != http.StatusConflict || !strings.Contains(fmt.Sprint(body["error"]), "system task category cannot be deleted") {
		t.Fatalf("delete system category: status=%d body=%v", code, body)
	}

	raw, _ := json.Marshal(map[string]any{
		"description":   "待移动分类任务",
		"goal":          "验证分类生命周期",
		"category_mode": "manual",
		"category_id":   customID,
	})
	code, taskBody := g.do(t, http.MethodPost, "/api/tasks", string(raw))
	if code != http.StatusCreated {
		t.Fatalf("create categorized task: status=%d body=%v", code, taskBody)
	}
	taskID := taskBody["id"].(string)
	g.cleanupTask(t, taskID)
	if taskBody["category_source"] != db.TaskCategorySourceManual || taskBody["category_name"] != "临时分类" {
		t.Fatalf("created task category=%v", taskBody)
	}

	code, taskBody = g.do(t, http.MethodPatch, "/api/tasks/"+taskID+"/category", `{}`)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(taskBody["error"]), "category_id is required") {
		t.Fatalf("patch missing category_id: status=%d body=%v", code, taskBody)
	}
	code, taskBody = g.do(t, http.MethodPatch, "/api/tasks/"+taskID+"/category", `{"category_id":null}`)
	if code != http.StatusOK || taskBody["category_source"] != db.TaskCategorySourceUncategorized || taskBody["category_id"] != nil {
		t.Fatalf("patch uncategorized: status=%d body=%v", code, taskBody)
	}

	batchRaw, _ := json.Marshal(map[string]any{"task_ids": []string{taskID}, "category_id": assetsID})
	code, batchBody := g.do(t, http.MethodPost, "/api/tasks/category/batch", string(batchRaw))
	if code != http.StatusOK {
		t.Fatalf("batch move: status=%d body=%v", code, batchBody)
	}
	items, _ := batchBody["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["ok"] != true {
		t.Fatalf("batch move items=%v", batchBody["items"])
	}
	code, taskBody = g.do(t, http.MethodGet, "/api/tasks/"+taskID, "")
	if code != http.StatusOK || taskBody["category_source"] != db.TaskCategorySourceManual || taskBody["category_name"] != "资产发现" {
		t.Fatalf("task after batch move: status=%d body=%v", code, taskBody)
	}

	code, taskBody = g.do(t, http.MethodPatch, "/api/tasks/"+taskID+"/category", fmt.Sprintf(`{"category_id":%d}`, customID))
	if code != http.StatusOK || taskBody["category_name"] != "临时分类" {
		t.Fatalf("patch custom category: status=%d body=%v", code, taskBody)
	}
	code, body = g.do(t, http.MethodDelete, fmt.Sprintf("/api/task-categories/%d", customID), "")
	if code != http.StatusOK {
		t.Fatalf("delete custom category: status=%d body=%v", code, body)
	}
	code, taskBody = g.do(t, http.MethodGet, "/api/tasks/"+taskID, "")
	if code != http.StatusOK || taskBody["category_source"] != db.TaskCategorySourceUncategorized ||
		taskBody["category_id"] != nil || taskBody["category_name"] != nil {
		t.Fatalf("task after custom category delete: status=%d body=%v", code, taskBody)
	}
}

func TestSpawnTaskCategoryAssignment(t *testing.T) {
	g := newGateServer(t)
	ctx := context.Background()

	spawn := func(payload map[string]any) (string, bool) {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		res, err := g.s.toolSpawnTask().Call(ctx, json.RawMessage(raw), nil)
		if err != nil {
			t.Fatalf("spawn_task call error: %v", err)
		}
		return res.Flatten(), res.IsError
	}
	spawnedTask := func(payload map[string]any) (*Task, *taskLifecycleState) {
		t.Helper()
		text, isErr := spawn(payload)
		if isErr {
			t.Fatalf("spawn_task returned error: %s", text)
		}
		taskID := strings.TrimSpace(strings.TrimPrefix(text, "task created:"))
		if taskID == "" {
			t.Fatalf("unexpected spawn_task output: %q", text)
		}
		g.cleanupTask(t, taskID)
		task, ok := g.m.Task(taskID)
		if !ok || task == nil {
			t.Fatalf("spawned task %q missing from manager", taskID)
		}
		snapshot := task.lifecycleSnapshot()
		return task, &snapshot
	}

	_, state := spawnedTask(map[string]any{
		"description": "内网横向移动与提权",
		"goal":        "凭据窃取和权限维持",
	})
	if state.CategorySource != db.TaskCategorySourceAuto || state.CategoryName != "内网渗透" ||
		state.CategoryConfidence == nil || state.CategoryReason == "" ||
		state.CategoryClassifierVersion != taskCategoryClassifierVersion {
		t.Fatalf("auto spawned category=%+v", state)
	}

	_, state = spawnedTask(map[string]any{
		"description":   "复测任务",
		"goal":          "验证修复",
		"category_mode": "manual",
		"category_key":  " VULNERABILITY_TESTING ",
	})
	if state.CategorySource != db.TaskCategorySourceAgent || state.CategoryName != "漏洞测试" ||
		state.CategoryConfidence != nil || state.CategoryReason != "" || state.CategoryClassifierVersion != "" {
		t.Fatalf("manual spawned category=%+v", state)
	}

	_, state = spawnedTask(map[string]any{
		"description":   "普通渗透",
		"goal":          "对 example.com 做渗透测试",
		"category_mode": "auto",
	})
	if state.CategorySource != db.TaskCategorySourceUncategorized || state.CategoryID != nil ||
		state.CategoryReason != "未命中可靠分类规则" || state.CategoryClassifierVersion != taskCategoryClassifierVersion {
		t.Fatalf("uncategorized spawned category=%+v", state)
	}

	_, state = spawnedTask(map[string]any{
		"description":   "子域枚举",
		"goal":          "资产发现",
		"category_mode": "none",
	})
	if state.CategorySource != db.TaskCategorySourceUncategorized || state.CategoryID != nil ||
		state.CategoryReason != "" || state.CategoryClassifierVersion != "" {
		t.Fatalf("none spawned category=%+v", state)
	}

	for _, tc := range []struct {
		name    string
		payload map[string]any
		wantMsg string
	}{
		{
			name:    "auto with key",
			payload: map[string]any{"description": "子任务", "goal": "目标", "category_mode": "auto", "category_key": "internal_pentest"},
			wantMsg: "category_key must be omitted in auto category mode",
		},
		{
			name:    "manual without key",
			payload: map[string]any{"description": "子任务", "goal": "目标", "category_mode": "manual"},
			wantMsg: "category_key is required in manual category mode",
		},
		{
			name:    "none with key",
			payload: map[string]any{"description": "子任务", "goal": "目标", "category_mode": "none", "category_key": "internal_pentest"},
			wantMsg: "category_key must be omitted in none category mode",
		},
		{
			name:    "unknown key",
			payload: map[string]any{"description": "子任务", "goal": "目标", "category_mode": "manual", "category_key": "unknown"},
			wantMsg: "unknown task category_key",
		},
		{
			name:    "invalid mode",
			payload: map[string]any{"description": "子任务", "goal": "目标", "category_mode": "sometimes"},
			wantMsg: "category_mode must be auto, manual, or none",
		},
	} {
		text, isErr := spawn(tc.payload)
		if !isErr || !strings.Contains(text, tc.wantMsg) {
			t.Fatalf("%s: err=%v text=%q, want error containing %q", tc.name, isErr, text, tc.wantMsg)
		}
	}
}
