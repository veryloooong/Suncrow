package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/postex"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

const (
	c2StubListenerJobID = "job-101"
	c2PayloadMarker     = "payload-binary-marker-7f3a"
)

type c2ControlStubAdapter struct {
	stubC2Adapter

	mu            sync.Mutex
	listenerSpec  postex.C2ListenerSpec
	payloadSpec   postex.C2PayloadSpec
	generatedData []byte
	startCalls    int
	payloadCalls  int
	runCalls      int
	stoppedJobs   []string
	deletedBuilds []string
}

func (a *c2ControlStubAdapter) StartListener(_ context.Context, _ postex.C2Target, spec postex.C2ListenerSpec) (db.C2ListenerSnapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.startCalls++
	a.listenerSpec = spec
	return db.C2ListenerSnapshot{
		ExternalJobID: c2StubListenerJobID,
		Name:          "stub-" + spec.Protocol,
		Description:   "stub listener",
		Protocol:      spec.Protocol,
		Port:          spec.Port,
		Domains:       append([]string(nil), spec.Domains...),
		Host:          spec.Host,
	}, nil
}

func (a *c2ControlStubAdapter) StopListener(_ context.Context, _ postex.C2Target, externalJobID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stoppedJobs = append(a.stoppedJobs, externalJobID)
	return nil
}

func (a *c2ControlStubAdapter) GeneratePayload(_ context.Context, _ postex.C2Target, spec postex.C2PayloadSpec) (postex.C2GeneratedPayload, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.payloadCalls++
	a.payloadSpec = spec
	return postex.C2GeneratedPayload{
		Name:                  spec.Name,
		ImplantBuildID:        "build-" + spec.Name,
		Filename:              "implant-" + spec.Name + ".bin",
		Format:                spec.Format,
		OS:                    spec.OS,
		Arch:                  spec.Arch,
		IsBeacon:              spec.IsBeacon,
		BeaconIntervalSeconds: spec.BeaconIntervalSeconds,
		BeaconJitterPercent:   spec.BeaconJitterPercent,
		C2URL:                 spec.C2URL,
		Data:                  append([]byte(nil), a.generatedData...),
	}, nil
}

func (a *c2ControlStubAdapter) DeletePayloadBuild(_ context.Context, _ postex.C2Target, name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.deletedBuilds = append(a.deletedBuilds, name)
	return nil
}

func (a *c2ControlStubAdapter) Run(_ context.Context, _ postex.C2Target, _, _, _ string, _ postex.TaskSpec) (postex.C2RunOutcome, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.runCalls++
	return postex.C2RunOutcome{Done: true}, nil
}

func (a *c2ControlStubAdapter) snapshot() (postex.C2ListenerSpec, postex.C2PayloadSpec, int, int, int, []string, []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.listenerSpec, a.payloadSpec, a.startCalls, a.payloadCalls, a.runCalls,
		append([]string(nil), a.stoppedJobs...), append([]string(nil), a.deletedBuilds...)
}

func assertNoC2Secrets(t *testing.T, text string, payload []byte) {
	t.Helper()
	forbidden := []string{
		"storage_uri",
		"token-secret-9f",
		"cert-secret-9f",
		"key-secret-9f",
		"ca-secret-9f",
		c2PayloadMarker,
	}
	if len(payload) > 0 {
		forbidden = append(forbidden, string(payload), base64.StdEncoding.EncodeToString(payload))
	}
	for _, needle := range forbidden {
		if needle != "" && strings.Contains(text, needle) {
			t.Errorf("C2 output leaked %q in: %s", needle, text)
		}
	}
}

func TestAccessC2AIClosedLoop(t *testing.T) {
	h := newScanAPIHarness(t)
	enableAccessToolsC2(t, h)
	f := newAccessToolFixture(t, h, "admin", true)
	provider := f.createC2Provider(t)
	sessionID := f.createC2SessionForProvider(t, provider.ID)

	payloadBytes := append([]byte(c2PayloadMarker), 0x00, 0x01, 0xfe, 0xff)
	svc, _, err := h.s.accessPlane()
	if err != nil {
		t.Fatal(err)
	}
	stub := &c2ControlStubAdapter{generatedData: payloadBytes}
	svc.C2 = stub

	ctx := context.Background()
	res := callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2List(), "worker", map[string]any{
		"provider_id": provider.ID,
	})
	if res.IsError {
		t.Fatalf("access_c2_list failed: %s", accessToolText(t, res))
	}
	listText := accessToolText(t, res)
	assertNoC2Secrets(t, listText, nil)
	var listOut struct {
		Providers []map[string]any `json:"providers"`
		Listeners []map[string]any `json:"listeners"`
		Payloads  []map[string]any `json:"payloads"`
	}
	if err := json.Unmarshal([]byte(listText), &listOut); err != nil {
		t.Fatal(err)
	}
	if len(listOut.Providers) != 1 || len(listOut.Listeners) != 0 || len(listOut.Payloads) != 0 {
		t.Fatalf("initial C2 inventory = %s", listText)
	}

	res = callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2ListenerStart(), "worker", map[string]any{
		"provider_id": provider.ID,
		"protocol":    "http",
		"host":        "127.0.0.1",
		"port":        8080,
		"label":       "ai-http",
		"reason":      "exercise the AI listener flow",
	})
	if res.IsError {
		t.Fatalf("access_c2_listener_start failed: %s", accessToolText(t, res))
	}
	startText := accessToolText(t, res)
	assertNoC2Secrets(t, startText, nil)
	var startOut struct {
		Listener struct {
			ID       int64          `json:"id"`
			Status   string         `json:"status"`
			Protocol string         `json:"protocol"`
			Host     string         `json:"host"`
			Port     *int           `json:"port"`
			Spec     map[string]any `json:"spec"`
		} `json:"listener"`
	}
	if err := json.Unmarshal([]byte(startText), &startOut); err != nil {
		t.Fatal(err)
	}
	if startOut.Listener.ID <= 0 || startOut.Listener.Status != "online" ||
		startOut.Listener.Protocol != "http" || startOut.Listener.Host != "127.0.0.1" ||
		startOut.Listener.Port == nil || *startOut.Listener.Port != 8080 {
		t.Fatalf("started listener = %s", startText)
	}
	if enforced, _ := startOut.Listener.Spec["otp_enforced"].(bool); !enforced {
		t.Fatalf("HTTP listener did not record OTP enforcement: %s", startText)
	}
	listenerID := startOut.Listener.ID

	res = callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2PayloadGenerate(), "worker", map[string]any{
		"provider_id": provider.ID,
		"listener_id": listenerID,
		"name":        "agent-one",
		"os":          "windows",
		"arch":        "amd64",
		"reason":      "exercise the AI payload flow",
	})
	if res.IsError {
		t.Fatalf("access_c2_payload_generate failed: %s", accessToolText(t, res))
	}
	generateText := accessToolText(t, res)
	assertNoC2Secrets(t, generateText, payloadBytes)
	var generateOut struct {
		Payload struct {
			ID                    int64  `json:"id"`
			Name                  string `json:"name"`
			ListenerID            *int64 `json:"listener_id"`
			IsBeacon              bool   `json:"is_beacon"`
			BeaconIntervalSeconds int    `json:"beacon_interval_seconds"`
			C2URL                 string `json:"c2_url"`
			SizeBytes             int64  `json:"size_bytes"`
			SHA256                string `json:"sha256"`
		} `json:"payload"`
	}
	if err := json.Unmarshal([]byte(generateText), &generateOut); err != nil {
		t.Fatal(err)
	}
	payload := generateOut.Payload
	if payload.ID <= 0 || payload.Name != "agent-one" || payload.ListenerID == nil ||
		*payload.ListenerID != listenerID || !payload.IsBeacon || payload.BeaconIntervalSeconds != 60 ||
		!strings.HasPrefix(payload.C2URL, "http://127.0.0.1:8080") ||
		payload.SizeBytes != int64(len(payloadBytes)) {
		t.Fatalf("generated payload = %s", generateText)
	}

	listenerSpec, payloadSpec, starts, payloadCalls, _, _, _ := stub.snapshot()
	if starts != 1 || listenerSpec.Protocol != "http" || listenerSpec.Port != 8080 || listenerSpec.DisableOTP {
		t.Fatalf("listener adapter call = starts:%d spec:%+v", starts, listenerSpec)
	}
	if payloadCalls != 1 || !payloadSpec.IsBeacon || payloadSpec.C2URL != payload.C2URL ||
		payloadSpec.BeaconIntervalSeconds != 60 {
		t.Fatalf("payload adapter call = calls:%d spec:%+v", payloadCalls, payloadSpec)
	}

	saved, err := h.s.m.pg.GetC2Payload(ctx, payload.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Source != "ai" || saved.TaskID == nil || *saved.TaskID != f.taskID ||
		saved.CreatedByUserID == nil || *saved.CreatedByUserID != f.user.ID ||
		saved.CreatedBy != f.user.Username {
		t.Fatalf("payload attribution = %+v", saved)
	}
	opened, reader, err := svc.OpenC2Payload(ctx, payload.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, readErr := io.ReadAll(reader)
	_ = reader.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if opened.SHA256 != payload.SHA256 || !bytes.Equal(got, payloadBytes) {
		t.Fatalf("stored payload bytes/hash mismatch")
	}

	res = callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2List(), "worker", map[string]any{
		"provider_id": provider.ID,
	})
	if res.IsError {
		t.Fatalf("access_c2_list after generate failed: %s", accessToolText(t, res))
	}
	listText = accessToolText(t, res)
	assertNoC2Secrets(t, listText, payloadBytes)
	if err := json.Unmarshal([]byte(listText), &listOut); err != nil {
		t.Fatal(err)
	}
	if len(listOut.Listeners) != 1 || len(listOut.Payloads) != 1 {
		t.Fatalf("C2 inventory after generate = %s", listText)
	}

	res = callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2PayloadStage(), "worker", map[string]any{
		"postex_session_id": sessionID,
		"payload_id":        payload.ID,
		"path":              "/tmp/agent-one.bin",
		"reason":            "stage payload through the AI flow",
		"wait_seconds":      1,
	})
	if res.IsError {
		t.Fatalf("access_c2_payload_stage failed: %s", accessToolText(t, res))
	}
	stageText := accessToolText(t, res)
	assertNoC2Secrets(t, stageText, payloadBytes)
	var stageOut struct {
		ActionID   int64  `json:"action_id"`
		Status     string `json:"status"`
		RiskTier   string `json:"risk_tier"`
		Action     string `json:"action"`
		ApprovalID *int64 `json:"approval_id"`
		Waiting    bool   `json:"waiting"`
	}
	if err := json.Unmarshal([]byte(stageText), &stageOut); err != nil {
		t.Fatal(err)
	}
	if stageOut.ActionID <= 0 || stageOut.Status != "awaiting_approval" ||
		stageOut.RiskTier != "L4" || stageOut.Action != "upload" ||
		stageOut.ApprovalID == nil || !stageOut.Waiting {
		t.Fatalf("stage result = %s", stageText)
	}

	action, err := h.s.m.pg.GetPostexAction(ctx, stageOut.ActionID)
	if err != nil {
		t.Fatal(err)
	}
	if action.Status != "awaiting_approval" || action.RiskTier != "L4" ||
		action.Source != "ai" || action.TaskID == nil || *action.TaskID != f.taskID ||
		action.ActorID != f.user.Username || action.AgentKey != "worker" ||
		action.ApprovalID == nil {
		t.Fatalf("staged action = %+v", action)
	}
	rawRequest, _ := json.Marshal(action.Request)
	assertNoC2Secrets(t, string(rawRequest), payloadBytes)
	pending, err := h.s.m.pg.GetInterceptPending(*action.ApprovalID)
	if err != nil || pending == nil {
		t.Fatalf("pending approval = %+v, %v", pending, err)
	}
	if pending.Status != "pending" || pending.ToolName != "access_upload" ||
		pending.TaskID == nil || *pending.TaskID != fmt.Sprint(f.taskID) {
		t.Fatalf("pending approval = %+v", pending)
	}
	assertNoC2Secrets(t, string(pending.ToolInput), payloadBytes)
	var approvalInput map[string]any
	if err := json.Unmarshal(pending.ToolInput, &approvalInput); err != nil {
		t.Fatal(err)
	}
	if approvalInput["risk_tier"] != "L4" || approvalInput["action"] != "upload" ||
		approvalInput["requester"] != f.user.Username || approvalInput["session_id"] == nil {
		t.Fatalf("approval input = %s", pending.ToolInput)
	}
	var artifactCount int
	if err := h.s.m.pg.QueryRow(`
SELECT count(*) FROM postex_artifacts
WHERE action_id=$1 AND session_id=$2 AND company_id=$3 AND sha256=$4 AND deleted_at IS NULL`,
		action.ID, sessionID, f.companyID, payload.SHA256).Scan(&artifactCount); err != nil {
		t.Fatal(err)
	}
	if artifactCount != 1 {
		t.Fatalf("artifact rows for staged action = %d, want 1", artifactCount)
	}
	_, _, _, _, runCalls, _, _ := stub.snapshot()
	if runCalls != 0 {
		t.Fatalf("awaiting-approval upload executed %d provider run(s)", runCalls)
	}

	for _, actionName := range []string{"c2.listener.started", "c2.payload.generated", "c2.payload.staged"} {
		var count int
		if err := h.s.m.pg.QueryRow(`
SELECT count(*) FROM audit_events
WHERE company_id=$1 AND action=$2 AND actor_type='agent' AND actor_user_id=$3
  AND after->>'source'='ai' AND after->>'task_id'=$4`,
			f.companyID, actionName, f.user.ID, fmt.Sprint(f.taskID)).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("audit event %s count = %d, want 1", actionName, count)
		}
	}

	res = callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2ListenerStop(), "worker", map[string]any{
		"listener_id": listenerID,
		"reason":      "stop listener after the flow test",
	})
	if res.IsError {
		t.Fatalf("access_c2_listener_stop failed: %s", accessToolText(t, res))
	}
	assertNoC2Secrets(t, accessToolText(t, res), nil)
	res = callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2PayloadDelete(), "worker", map[string]any{
		"payload_id": payload.ID,
		"reason":     "delete payload after the flow test",
	})
	if res.IsError {
		t.Fatalf("access_c2_payload_delete failed: %s", accessToolText(t, res))
	}
	assertNoC2Secrets(t, accessToolText(t, res), payloadBytes)
	_, _, _, _, _, stoppedJobs, deletedBuilds := stub.snapshot()
	if len(stoppedJobs) != 1 || stoppedJobs[0] != c2StubListenerJobID {
		t.Fatalf("stopped listener jobs = %v", stoppedJobs)
	}
	if len(deletedBuilds) != 1 || deletedBuilds[0] != "agent-one" {
		t.Fatalf("deleted builds = %v", deletedBuilds)
	}
	var listenerStatus, stoppedBy string
	if err := h.s.m.pg.QueryRow(`SELECT status, stopped_by FROM c2_listeners WHERE id=$1`, listenerID).
		Scan(&listenerStatus, &stoppedBy); err != nil {
		t.Fatal(err)
	}
	if listenerStatus != "stopped" || stoppedBy != f.user.Username {
		t.Fatalf("listener after stop = status:%q stopped_by:%q", listenerStatus, stoppedBy)
	}
	var deleted bool
	var deletedBy string
	if err := h.s.m.pg.QueryRow(`SELECT deleted_at IS NOT NULL, deleted_by FROM c2_payloads WHERE id=$1`, payload.ID).
		Scan(&deleted, &deletedBy); err != nil {
		t.Fatal(err)
	}
	if !deleted || deletedBy != f.user.Username {
		t.Fatalf("payload after delete = deleted:%v deleted_by:%q", deleted, deletedBy)
	}
	for _, actionName := range []string{"c2.listener.stopped", "c2.payload.deleted"} {
		var count int
		if err := h.s.m.pg.QueryRow(`
SELECT count(*) FROM audit_events
WHERE company_id=$1 AND action=$2 AND actor_user_id=$3 AND after->>'task_id'=$4`,
			f.companyID, actionName, f.user.ID, fmt.Sprint(f.taskID)).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("audit event %s count = %d, want 1", actionName, count)
		}
	}

	rows, err := h.s.m.pg.Query(`
SELECT COALESCE(after::text, '') FROM audit_events WHERE company_id=$1 AND action LIKE 'c2.%'`, f.companyID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		assertNoC2Secrets(t, raw, payloadBytes)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestAccessC2ControlRejectsMissingPermissionsAndScope(t *testing.T) {
	t.Run("operator lacks C2Operate", func(t *testing.T) {
		h := newScanAPIHarness(t)
		enableAccessToolsC2(t, h)
		f := newAccessToolFixture(t, h, "operator", true)
		provider := f.createC2Provider(t)
		sessionID := f.createC2SessionForProvider(t, provider.ID)

		cases := []struct {
			name string
			res  actool.Result
		}{
			{"access_c2_list", callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2List(), "worker", map[string]any{})},
			{"access_c2_listener_start", callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2ListenerStart(), "worker", map[string]any{
				"provider_id": provider.ID, "protocol": "mtls",
			})},
			{"access_c2_payload_generate", callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2PayloadGenerate(), "worker", map[string]any{
				"provider_id": provider.ID, "name": "denied", "os": "linux", "arch": "amd64",
				"c2_url": "http://127.0.0.1:9090",
			})},
			{"access_c2_payload_stage", callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2PayloadStage(), "worker", map[string]any{
				"postex_session_id": sessionID, "payload_id": 99, "path": "/tmp/denied",
			})},
		}
		for _, tc := range cases {
			if !tc.res.IsError || !strings.Contains(accessToolText(t, tc.res), "C2Operate") {
				t.Errorf("%s without C2Operate = isError:%v text:%q", tc.name, tc.res.IsError, accessToolText(t, tc.res))
			}
		}
	})

	t.Run("task without initiator", func(t *testing.T) {
		h := newScanAPIHarness(t)
		enableAccessToolsC2(t, h)
		f := newAccessToolFixture(t, h, "admin", false)
		provider := f.createC2Provider(t)

		for name, res := range map[string]actool.Result{
			"list": callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2List(), "worker", map[string]any{}),
			"start": callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2ListenerStart(), "worker", map[string]any{
				"provider_id": provider.ID, "protocol": "mtls",
			}),
		} {
			if !res.IsError || !strings.Contains(accessToolText(t, res), "authenticated user") {
				t.Errorf("%s without initiator = isError:%v text:%q", name, res.IsError, accessToolText(t, res))
			}
		}
	})

	t.Run("task scope excludes provider company", func(t *testing.T) {
		h := newScanAPIHarness(t)
		enableAccessToolsC2(t, h)
		f := newAccessToolFixture(t, h, "admin", true)
		otherCompanyID, _, err := h.s.m.pg.Companies().UpsertCompany(
			fmt.Sprintf("Access Tool Other Company %d", time.Now().UnixNano()), "")
		if err != nil {
			t.Fatal(err)
		}
		provider, err := h.s.m.pg.CreateC2Provider(context.Background(), db.C2ProviderInput{
			Name:       fmt.Sprintf("outside-scope-sliver-%d", time.Now().UnixNano()),
			CompanyID:  otherCompanyID,
			Endpoint:   "grpc+tls://127.0.0.1:31338",
			Credential: json.RawMessage(`{"cert":"other-cert","key":"other-key","ca":"other-ca","token":"other-token"}`),
		}, "tester")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.s.m.pg.Exec(`UPDATE c2_providers SET status='healthy' WHERE id=$1`, provider.ID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			d := h.s.m.pg
			_, _ = d.Exec(`DELETE FROM c2_payloads WHERE company_id=$1`, otherCompanyID)
			_, _ = d.Exec(`DELETE FROM c2_listeners WHERE company_id=$1`, otherCompanyID)
			_, _ = d.Exec(`DELETE FROM c2_providers WHERE company_id=$1`, otherCompanyID)
			_, _ = d.Exec(`DELETE FROM audit_events WHERE company_id=$1`, otherCompanyID)
			_, _ = d.Exec(`DELETE FROM company_scope WHERE company_id=$1`, otherCompanyID)
			_, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, otherCompanyID)
		})
		svc, _, err := h.s.accessPlane()
		if err != nil {
			t.Fatal(err)
		}
		stub := &c2ControlStubAdapter{generatedData: []byte(c2PayloadMarker)}
		svc.C2 = stub

		cases := []struct {
			name string
			res  actool.Result
		}{
			{"access_c2_list", callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2List(), "worker", map[string]any{
				"provider_id": provider.ID,
			})},
			{"access_c2_listener_start", callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2ListenerStart(), "worker", map[string]any{
				"provider_id": provider.ID, "protocol": "mtls",
			})},
			{"access_c2_payload_generate", callAccessTool(t, h.s, f.taskID, h.s.toolAccessC2PayloadGenerate(), "worker", map[string]any{
				"provider_id": provider.ID, "name": "outside", "os": "linux", "arch": "amd64",
				"c2_url": "http://127.0.0.1:9090",
			})},
		}
		for _, tc := range cases {
			if !tc.res.IsError || !strings.Contains(accessToolText(t, tc.res), "task scope does not cover") {
				t.Errorf("%s outside company scope = isError:%v text:%q", tc.name, tc.res.IsError, accessToolText(t, tc.res))
			}
		}
		_, _, starts, payloadCalls, _, _, _ := stub.snapshot()
		if starts != 0 || payloadCalls != 0 {
			t.Fatalf("out-of-scope provider was called: starts=%d payloads=%d", starts, payloadCalls)
		}
	})
}

func TestAccessC2DestructiveToolsRequireSystemAdmin(t *testing.T) {
	if err := accessToolRequireC2SystemAdmin(perm.C2Operate, "stop a C2 listener"); err == nil ||
		!strings.Contains(err.Error(), "SystemAdmin") {
		t.Fatalf("C2Operate without SystemAdmin was allowed to stop a listener: %v", err)
	}
	if err := accessToolRequireC2SystemAdmin(perm.C2Operate, "delete a C2 payload"); err == nil ||
		!strings.Contains(err.Error(), "SystemAdmin") {
		t.Fatalf("C2Operate without SystemAdmin was allowed to delete a payload: %v", err)
	}
	if err := accessToolRequireC2SystemAdmin(perm.C2Operate|perm.SystemAdmin, "stop a C2 listener"); err != nil {
		t.Fatalf("SystemAdmin listener stop was rejected: %v", err)
	}
	if err := accessToolRequireC2SystemAdmin(perm.C2Operate|perm.SystemAdmin, "delete a C2 payload"); err != nil {
		t.Fatalf("SystemAdmin payload delete was rejected: %v", err)
	}
}
