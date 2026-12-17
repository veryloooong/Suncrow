package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/LCUstiEcho/suncrow/agent"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/postex"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

type stubC2Adapter struct{}

func (stubC2Adapter) Test(context.Context, postex.C2Target) (postex.C2Health, error) {
	return postex.C2Health{Version: "test"}, nil
}

func (stubC2Adapter) Sync(context.Context, postex.C2Target) ([]db.C2SessionSnapshot, error) {
	return nil, nil
}

func (stubC2Adapter) SyncListeners(context.Context, postex.C2Target) ([]db.C2ListenerSnapshot, error) {
	return nil, nil
}

func (stubC2Adapter) StartListener(context.Context, postex.C2Target, postex.C2ListenerSpec) (db.C2ListenerSnapshot, error) {
	return db.C2ListenerSnapshot{}, nil
}

func (stubC2Adapter) StopListener(context.Context, postex.C2Target, string) error {
	return nil
}

func (stubC2Adapter) GeneratePayload(context.Context, postex.C2Target, postex.C2PayloadSpec) (postex.C2GeneratedPayload, error) {
	return postex.C2GeneratedPayload{}, nil
}

func (stubC2Adapter) DeletePayloadBuild(context.Context, postex.C2Target, string) error {
	return nil
}

func (stubC2Adapter) Run(context.Context, postex.C2Target, string, string, string, postex.TaskSpec) (postex.C2RunOutcome, error) {
	return postex.C2RunOutcome{Done: true, Stdout: []byte("ok")}, nil
}

func (stubC2Adapter) Poll(context.Context, postex.C2Target, string, string, string, string) (postex.C2RunOutcome, error) {
	return postex.C2RunOutcome{Done: true}, nil
}

func (stubC2Adapter) Cancel(context.Context, postex.C2Target, string, string, string) error {
	return nil
}

type accessToolFixture struct {
	h         *scanAPIHarness
	user      *db.User
	taskID    int64
	companyID int64
	assetID   int64
	host      string
}

func enableAccessToolsC2(t *testing.T, h *scanAPIHarness) {
	t.Helper()
	before, err := h.s.m.pg.AccessPlaneConfig()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.s.m.pg.SetAccessPlaneConfig(before) })
	if err := h.s.m.pg.SetAccessPlaneConfig(db.AccessPlaneConfig{
		Enabled: true, C2Enabled: true, TaskEgressEnabled: false, PolicyEpoch: before.PolicyEpoch,
	}); err != nil {
		t.Fatal(err)
	}
}

func newAccessToolFixture(t *testing.T, h *scanAPIHarness, role string, withInitiator bool) *accessToolFixture {
	t.Helper()
	suffix := time.Now().UnixNano()
	companyID, _, err := h.s.m.pg.Companies().UpsertCompany(fmt.Sprintf("Access Tool Fixture %d", suffix), "")
	if err != nil {
		t.Fatal(err)
	}
	host := fmt.Sprintf("access-%d.example.test", suffix)
	var assetID int64
	if err := h.s.m.pg.QueryRow(`
INSERT INTO assets(type, domain, root_domain, company_id)
VALUES ('subdomain',$2,'example.test',$1)
RETURNING id`, companyID, host).Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	var user *db.User
	var createdBy *int64
	if role != "" {
		user, err = h.s.m.pg.CreateUser(db.NewUser{
			Username: fmt.Sprintf("access-tool-%d", suffix),
			Role:     role,
		})
		if err != nil {
			t.Fatal(err)
		}
		if withInitiator {
			id := user.ID
			createdBy = &id
		}
	}
	task, err := h.s.m.pg.CreateTaskWithOptions("access tool fixture", "goal", db.TaskCreateOptions{
		CompanyIDs:      []int64{companyID},
		CreatedByUserID: createdBy,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(-time.Minute)
	if _, err := h.s.m.pg.Authorizations().Create(context.Background(), companyID, db.CompanyAuthorizationCreate{
		AuthorizedBy:     "tester",
		AuthorizationRef: fmt.Sprintf("access-tool-ref-%d", suffix),
		StartsAt:         now,
		EndsAt:           now.Add(24 * time.Hour),
	}, "tester"); err != nil {
		t.Fatal(err)
	}
	f := &accessToolFixture{h: h, user: user, taskID: task.ID, companyID: companyID, assetID: assetID, host: host}
	t.Cleanup(func() {
		d := h.s.m.pg
		_, _ = d.Exec(`DELETE FROM postex_artifacts WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM finding_postex_actions WHERE action_id IN (SELECT id FROM postex_actions WHERE company_id=$1)`, companyID)
		_, _ = d.Exec(`DELETE FROM postex_actions WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM intercept_pending WHERE tool_name LIKE 'access_%' AND task_id=$1`, fmt.Sprint(task.ID))
		_, _ = d.Exec(`DELETE FROM postex_sessions WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM webshell_connections WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM c2_payloads WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM c2_listeners WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM c2_providers WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM audit_events WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM tasks WHERE id=$1`, task.ID)
		_, _ = d.Exec(`DELETE FROM company_authorizations WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM assets WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM company_scope WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, companyID)
		if user != nil {
			_, _ = d.Exec(`DELETE FROM user_sessions WHERE user_id=$1`, user.ID)
			_, _ = d.Exec(`DELETE FROM users WHERE id=$1`, user.ID)
		}
	})
	return f
}

func (f *accessToolFixture) createC2Provider(t *testing.T) *db.C2Provider {
	t.Helper()
	suffix := time.Now().UnixNano()
	provider, err := f.h.s.m.pg.CreateC2Provider(context.Background(), db.C2ProviderInput{
		Name:       fmt.Sprintf("access-tool-sliver-%d", suffix),
		CompanyID:  f.companyID,
		Endpoint:   "grpc+tls://127.0.0.1:31337",
		Credential: json.RawMessage(`{"cert":"cert-secret-9f","key":"key-secret-9f","ca":"ca-secret-9f","token":"token-secret-9f"}`),
	}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.s.m.pg.Exec(`UPDATE c2_providers SET status='healthy' WHERE id=$1`, provider.ID); err != nil {
		t.Fatal(err)
	}
	provider.Status = "healthy"
	return provider
}

func (f *accessToolFixture) createC2SessionForProvider(t *testing.T, providerID int64) int64 {
	t.Helper()
	suffix := time.Now().UnixNano()
	var sessionID int64
	if err := f.h.s.m.pg.QueryRow(`
INSERT INTO postex_sessions
    (kind, session_kind, company_id, asset_id, attribution_status, attribution_method,
     c2_provider_id, external_id, status, hostname, target_host, target_host_source)
VALUES ('c2','beacon',$1,$2,'confirmed','identity_match',$3,$4,'active','target',$5,'hostname')
RETURNING id`, f.companyID, f.assetID, providerID, fmt.Sprintf("ext-%d", suffix), f.host).Scan(&sessionID); err != nil {
		t.Fatal(err)
	}
	return sessionID
}

func (f *accessToolFixture) createC2Session(t *testing.T) int64 {
	t.Helper()
	return f.createC2SessionForProvider(t, f.createC2Provider(t).ID)
}

func (f *accessToolFixture) createWebShellSession(t *testing.T) int64 {
	t.Helper()
	suffix := time.Now().UnixNano()
	var connectionID int64
	if err := f.h.s.m.pg.QueryRow(`
INSERT INTO webshell_connections(company_id, asset_id, name, url, status)
VALUES ($1,$2,$3,$4,'online')
RETURNING id`, f.companyID, f.assetID, fmt.Sprintf("access-tool-ws-%d", suffix), "http://"+f.host+"/shell.php").Scan(&connectionID); err != nil {
		t.Fatal(err)
	}
	var sessionID int64
	if err := f.h.s.m.pg.QueryRow(`
INSERT INTO postex_sessions
    (kind, session_kind, company_id, asset_id, attribution_status, attribution_method,
     webshell_connection_id, status, target_host, target_port, target_host_source)
VALUES ('webshell','http',$1,$2,'confirmed','identity_match',$3,'active',$4,80,'hostname')
RETURNING id`, f.companyID, f.assetID, connectionID, f.host).Scan(&sessionID); err != nil {
		t.Fatal(err)
	}
	return sessionID
}

func callAccessTool(t *testing.T, s *Server, taskID int64, tool actool.CoreTool, agentKey string, args map[string]any) actool.Result {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	ctx := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: taskID})
	res, err := tool.Call(ctx, raw, &actool.ToolContext{AgentID: agentKey})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestAccessC2ActionsRequireC2Operate(t *testing.T) {
	h := newScanAPIHarness(t)
	enableAccessToolsC2(t, h)
	f := newAccessToolFixture(t, h, "operator", true)
	sessionID := f.createC2Session(t)

	for _, tc := range []struct {
		name string
		tool actool.CoreTool
		args map[string]any
	}{
		{
			name: "access_c2_task",
			tool: h.s.toolAccessC2Task(),
			args: map[string]any{"postex_session_id": sessionID, "provider_task_type": "ps"},
		},
		{
			name: "access_exec",
			tool: h.s.toolAccessExec(),
			args: map[string]any{"postex_session_id": sessionID, "command": "whoami"},
		},
		{
			name: "access_file_list",
			tool: h.s.toolAccessFileList(),
			args: map[string]any{"postex_session_id": sessionID, "path": "."},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := callAccessTool(t, h.s, f.taskID, tc.tool, "worker", tc.args)
			if !res.IsError {
				t.Fatalf("%s allowed an operator to act on C2: %s", tc.name, accessToolText(t, res))
			}
			if text := accessToolText(t, res); !strings.Contains(text, "C2Operate") {
				t.Fatalf("%s error = %q, want C2Operate", tc.name, text)
			}
		})
	}

	if _, err := h.s.m.pg.Exec(`UPDATE users SET disabled_at=now() WHERE id=$1`, f.user.ID); err != nil {
		t.Fatal(err)
	}
	res := callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2Task(), "worker",
		map[string]any{"postex_session_id": sessionID, "provider_task_type": "pwd"})
	if !res.IsError || !strings.Contains(accessToolText(t, res), "disabled") {
		t.Fatalf("disabled initiator was not rejected: isError=%v text=%q", res.IsError, accessToolText(t, res))
	}
}

func TestAccessC2KillImplantRequiresSystemAdmin(t *testing.T) {
	if err := accessToolRequireSystemAdminForC2Task(perm.C2Operate, "kill_implant"); err == nil ||
		!strings.Contains(err.Error(), "SystemAdmin") {
		t.Fatalf("C2Operate without SystemAdmin was allowed to kill_implant: %v", err)
	}
	if err := accessToolRequireSystemAdminForC2Task(perm.C2Operate|perm.SystemAdmin, "kill_implant"); err != nil {
		t.Fatalf("SystemAdmin kill_implant was rejected: %v", err)
	}
	if err := accessToolRequireSystemAdminForC2Task(perm.C2Operate, "terminate_process"); err != nil {
		t.Fatalf("non-kill C2 task should not require SystemAdmin: %v", err)
	}
}

func TestAccessC2ActionRejectsTaskWithoutInitiator(t *testing.T) {
	h := newScanAPIHarness(t)
	enableAccessToolsC2(t, h)
	f := newAccessToolFixture(t, h, "admin", false)
	sessionID := f.createC2Session(t)

	res := callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2Task(), "worker",
		map[string]any{"postex_session_id": sessionID, "provider_task_type": "pwd"})
	if !res.IsError || !strings.Contains(accessToolText(t, res), "authenticated user") {
		t.Fatalf("task without initiator was not rejected: isError=%v text=%q", res.IsError, accessToolText(t, res))
	}
}

func TestAccessC2TaskRejectsWebShellSession(t *testing.T) {
	h := newScanAPIHarness(t)
	enableAccessToolsC2(t, h)
	f := newAccessToolFixture(t, h, "operator", true)
	sessionID := f.createWebShellSession(t)

	res := callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2Task(), "worker",
		map[string]any{"postex_session_id": sessionID, "provider_task_type": "pwd"})
	if !res.IsError || !strings.Contains(accessToolText(t, res), "requires a C2 session") {
		t.Fatalf("WebShell session was accepted by access_c2_task: isError=%v text=%q", res.IsError, accessToolText(t, res))
	}
}

func TestAccessC2TaskEnqueuesNativeTaskAndApproval(t *testing.T) {
	h := newScanAPIHarness(t)
	enableAccessToolsC2(t, h)
	f := newAccessToolFixture(t, h, "admin", true)
	sessionID := f.createC2Session(t)

	svc, _, err := h.s.accessPlane()
	if err != nil {
		t.Fatal(err)
	}
	svc.C2 = stubC2Adapter{}

	res := callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2Task(), "worker", map[string]any{
		"postex_session_id":  sessionID,
		"provider_task_type": "ps",
		"wait_seconds":       1,
	})
	if res.IsError {
		t.Fatalf("access_c2_task ps failed: %s", accessToolText(t, res))
	}
	var out struct {
		ActionID int64 `json:"action_id"`
	}
	if err := json.Unmarshal([]byte(accessToolText(t, res)), &out); err != nil {
		t.Fatal(err)
	}
	action, err := h.s.m.pg.GetPostexAction(context.Background(), out.ActionID)
	if err != nil {
		t.Fatal(err)
	}
	if action.Action != "task" || action.ProviderTaskType != "ps" || action.RiskTier != "L2" {
		t.Fatalf("queued action = %+v", action)
	}
	if action.Source != "ai" || action.ActorID != f.user.Username || action.TaskID == nil || *action.TaskID != f.taskID {
		t.Fatalf("action attribution = source:%q actor:%q task:%v", action.Source, action.ActorID, action.TaskID)
	}
	var actorUserID int64
	if err := h.s.m.pg.QueryRow(`
SELECT actor_user_id FROM audit_events
WHERE postex_action_id=$1 AND action='access.action.queued'`, action.ID).Scan(&actorUserID); err != nil {
		t.Fatal(err)
	}
	if actorUserID != f.user.ID {
		t.Fatalf("actor_user_id = %d, want %d", actorUserID, f.user.ID)
	}

	l5 := callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2Task(), "worker", map[string]any{
		"postex_session_id":  sessionID,
		"provider_task_type": "kill_implant",
		"reason":             "contain compromised host",
		"wait_seconds":       1,
	})
	if l5.IsError {
		t.Fatalf("access_c2_task kill_implant failed: %s", accessToolText(t, l5))
	}
	var l5Out struct {
		Status   string `json:"status"`
		RiskTier string `json:"risk_tier"`
		Approval *int64 `json:"approval_id"`
	}
	if err := json.Unmarshal([]byte(accessToolText(t, l5)), &l5Out); err != nil {
		t.Fatal(err)
	}
	if l5Out.Status != "awaiting_approval" || l5Out.RiskTier != "L5" || l5Out.Approval == nil {
		t.Fatalf("L5 result = %+v, want awaiting_approval with approval_id", l5Out)
	}
	pending, err := h.s.m.pg.GetInterceptPending(*l5Out.Approval)
	if err != nil {
		t.Fatal(err)
	}
	var approvalInput struct {
		Requester string `json:"requester"`
	}
	if err := json.Unmarshal(pending.ToolInput, &approvalInput); err != nil {
		t.Fatal(err)
	}
	if approvalInput.Requester != f.user.Username {
		t.Fatalf("approval requester = %q, want user %q", approvalInput.Requester, f.user.Username)
	}
}
