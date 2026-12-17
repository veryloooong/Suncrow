package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/LCUstiEcho/suncrow/agent"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/postex"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

// Access tools deliberately expose no connection/provider configuration. The
// model names an existing session or action; task_id, requester identity and
// credentials stay server-side.
func (s *Server) accessTools() []actool.CoreTool {
	return []actool.CoreTool{
		s.toolAccessList(),
		s.toolAccessGet(),
		s.toolAccessExec(),
		s.toolAccessC2Task(),
		s.toolAccessC2List(),
		s.toolAccessC2ListenerStart(),
		s.toolAccessC2ListenerStop(),
		s.toolAccessC2PayloadGenerate(),
		s.toolAccessC2PayloadDelete(),
		s.toolAccessC2PayloadStage(),
		s.toolAccessFileList(),
		s.toolAccessFileRead(),
		s.toolAccessFileWrite(),
		s.toolAccessUpload(),
		s.toolAccessDownload(),
	}
}

// accessToolBindings is also used by the one-time backfill for databases that
// already seeded the tools table before these tools existed.
var accessToolBindings = map[string][]string{
	"access_list":                {"auto", "worker", "pentest"},
	"access_get":                 {"auto", "worker", "pentest"},
	"access_exec":                {"worker", "pentest"},
	"access_c2_task":             {"worker", "pentest"},
	"access_c2_list":             {"auto", "worker", "pentest"},
	"access_c2_listener_start":   {"worker", "pentest"},
	"access_c2_listener_stop":    {"worker", "pentest"},
	"access_c2_payload_generate": {"worker", "pentest"},
	"access_c2_payload_delete":   {"worker", "pentest"},
	"access_c2_payload_stage":    {"worker", "pentest"},
	"access_file_list":           {"worker", "pentest"},
	"access_file_read":           {"worker", "pentest"},
	"access_download":            {"worker", "pentest"},
	"access_file_write":          {},
	"access_upload":              {},
}

const (
	accessToolBindingSeedKeyV1 = "access_tool_bindings_v1"
	accessToolBindingSeedKey   = "access_tool_bindings_v2"
	accessToolSchemaSeedKey    = "access_tool_schema_v2_c2_control"
)

var accessToolV2Keys = []string{
	"access_c2_list",
	"access_c2_listener_start",
	"access_c2_listener_stop",
	"access_c2_payload_generate",
	"access_c2_payload_delete",
	"access_c2_payload_stage",
}

func (s *Server) seedAccessTools() {
	tools := s.accessTools()
	for _, t := range tools {
		schema, _ := json.Marshal(t.InputSchema())
		agents, _ := json.Marshal(accessToolBindings[t.Name()])
		_ = s.m.PG().SeedTool(t.Name(), t.Description(), schema, agents)
	}
	if v, _, _ := s.m.PG().GetSetting(accessToolBindingSeedKeyV1); v != "done" {
		for key, agents := range accessToolBindings {
			for _, agentKey := range agents {
				_ = s.m.PG().AddAgentToToolBinding(agentKey, []string{key})
			}
		}
		_ = s.m.PG().SetSetting(accessToolBindingSeedKeyV1, "done")
	}
	if v, _, _ := s.m.PG().GetSetting(accessToolBindingSeedKey); v != "done" {
		for _, key := range accessToolV2Keys {
			for _, agentKey := range accessToolBindings[key] {
				_ = s.m.PG().AddAgentToToolBinding(agentKey, []string{key})
			}
		}
		_ = s.m.PG().SetSetting(accessToolBindingSeedKey, "done")
	}
	if v, _, _ := s.m.PG().GetSetting(accessToolSchemaSeedKey); v != "true" {
		for _, t := range tools {
			if t.Name() != "access_upload" {
				continue
			}
			schema, _ := json.Marshal(t.InputSchema())
			_ = s.m.PG().RefreshToolDefaults(t.Name(), t.Description(), schema)
		}
		_ = s.m.PG().SetSetting(accessToolSchemaSeedKey, "true")
	}
}

func accessTool(name, desc string, schema map[string]any, readOnly bool, run func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error)) actool.CoreTool {
	return actool.Build(actool.Spec{
		Name:        name,
		Description: desc + mcpUntrustedNote,
		Schema:      schema,
		ReadOnly: func(json.RawMessage) bool {
			return readOnly
		},
		Concurrent: func(json.RawMessage) bool {
			return readOnly
		},
		Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision {
			return permission.Allowed()
		},
		Run: run,
	})
}

type accessToolHead struct {
	PostexSessionID int64  `json:"postex_session_id"`
	ActionID        int64  `json:"action_id"`
	Reason          string `json:"reason"`
	WaitSeconds     int    `json:"wait_seconds"`
}

func decodeAccessTool(in json.RawMessage, dst any) error {
	if len(in) == 0 {
		in = json.RawMessage(`{}`)
	}
	return json.Unmarshal(in, dst)
}

func (s *Server) accessToolTask(ctx context.Context) (agent.RunInfo, error) {
	ri := agent.RunInfoFrom(ctx)
	if ri.TaskID <= 0 {
		return ri, errors.New("access tools require a task run context")
	}
	return ri, nil
}

// accessToolInitiator resolves the task's recorded initiator and their live
// role from the database. The model cannot supply or widen this identity.
func (s *Server) accessToolInitiator(ctx context.Context, taskID int64) (*db.User, perm.Perm, error) {
	store := s.accessDB()
	if store == nil {
		return nil, 0, errors.New("access plane is not configured")
	}
	userID, err := store.TaskCreatedByUserID(ctx, taskID)
	if err != nil {
		return nil, 0, err
	}
	if userID <= 0 {
		return nil, 0, nil
	}
	user, err := store.GetUserByID(userID)
	if err != nil {
		return nil, 0, err
	}
	if user == nil || user.DisabledAt != nil {
		return nil, 0, errors.New("task initiator is disabled or no longer exists")
	}
	return user, perm.ForRole(user.Role), nil
}

// accessToolReadable keeps task/asset scoping intact for reads while denying
// disabled initiators and roles that no longer hold View. Tasks created by
// legacy/system paths (no initiator) remain limited to read-only scope checks.
func (s *Server) accessToolReadable(ctx context.Context, taskID int64) error {
	user, perms, err := s.accessToolInitiator(ctx, taskID)
	if err != nil {
		return err
	}
	if user != nil && !perms.Has(perm.View) {
		return errors.New("task initiator lacks View permission")
	}
	return nil
}

func accessToolRequireSystemAdminForC2Task(perms perm.Perm, taskType string) error {
	if taskType == "kill_implant" && !perms.Has(perm.SystemAdmin) {
		return errors.New("SystemAdmin permission is required for kill_implant")
	}
	return nil
}

// accessToolAuthorizeAction enforces the same split as the HTTP API: C2
// operations require C2Operate, while WebShell operations require Operate.
// Missing initiator attribution fails closed instead of silently granting.
func (s *Server) accessToolAuthorizeAction(ctx context.Context, taskID int64, session *db.PostexSession) (*db.User, perm.Perm, error) {
	user, perms, err := s.accessToolInitiator(ctx, taskID)
	if err != nil {
		return nil, 0, err
	}
	if user == nil {
		return nil, 0, errors.New("access actions require a task created by an authenticated user")
	}
	if session != nil && session.Kind == "c2" {
		if !perms.Has(perm.C2Operate) {
			return nil, 0, errors.New("C2Operate permission is required for C2 actions")
		}
	} else if !perms.Has(perm.Operate) {
		return nil, 0, errors.New("Operate permission is required for Access actions")
	}
	return user, perms, nil
}

func (s *Server) accessToolService() (*postex.Service, error) {
	svc, _, err := s.accessPlane()
	if err != nil {
		return nil, err
	}
	if svc.Artifacts == nil {
		return nil, errors.New("access artifact store is not configured")
	}
	return svc, nil
}

func (s *Server) accessToolConfig(ctx context.Context) (db.AccessPlaneConfig, error) {
	cfg, err := s.accessDB().AccessPlaneConfig()
	if err != nil {
		return cfg, err
	}
	if !cfg.Enabled {
		return cfg, postex.ErrAccessDisabled
	}
	return cfg, nil
}

// accessToolSession enforces task plus asset scope before any read or write.
func (s *Server) accessToolSession(ctx context.Context, taskID, sessionID int64) (*db.PostexSession, error) {
	if taskID <= 0 {
		return nil, errors.New("task_id is required from the run context")
	}
	if sessionID <= 0 {
		return nil, errors.New("postex_session_id is required")
	}
	if err := s.accessToolReadable(ctx, taskID); err != nil {
		return nil, err
	}
	cfg, err := s.accessToolConfig(ctx)
	if err != nil {
		return nil, err
	}
	session, err := s.accessDB().GetPostexSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if session.Kind == "c2" && !cfg.C2Enabled {
		return nil, postex.ErrC2Disabled
	}
	if session.AssetID == nil || *session.AssetID <= 0 {
		return nil, postex.ErrSessionNotExecutable
	}
	ok, err := s.accessDB().TaskCoversAsset(ctx, taskID, session.CompanyID, *session.AssetID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, postex.ErrTaskScope
	}
	return session, nil
}

func (s *Server) accessToolActor(ri agent.RunInfo, tc *actool.ToolContext, requester string) (actor, agentKey string) {
	agentKey = ""
	if tc != nil {
		agentKey = strings.TrimSpace(tc.AgentID)
	}
	if agentKey == "" {
		agentKey = "agent"
	}
	actor = strings.TrimSpace(requester)
	if actor == "" {
		actor = fmt.Sprintf("agent:%s:task-%d", agentKey, ri.TaskID)
	}
	return actor, agentKey
}

// accessToolIdempotency uses the model tool-call id, so retrying the same call
// does not duplicate a target action. A missing id falls back to random.
func accessToolIdempotency(tc *actool.ToolContext, tool string, in json.RawMessage, ri agent.RunInfo) string {
	seed := ""
	if tc != nil {
		seed = strings.TrimSpace(tc.ToolUseID)
	}
	if seed == "" {
		var b [16]byte
		if _, err := rand.Read(b[:]); err == nil {
			seed = hex.EncodeToString(b[:])
		} else {
			seed = fmt.Sprintf("%d", time.Now().UnixNano())
		}
	}
	sum := sha256.Sum256(append([]byte(fmt.Sprintf("%d:%d:%s:", ri.TaskID, ri.IntentID, tool)), in...))
	return fmt.Sprintf("%s:%x", seed, sum[:8])
}

func accessToolWaitSeconds(v int) time.Duration {
	if v <= 0 {
		v = 20
	}
	if v > 90 {
		v = 90
	}
	return time.Duration(v) * time.Second
}

func (s *Server) accessToolActionResult(ctx context.Context, svc *postex.Service, action *db.PostexAction, wait time.Duration) (actool.Result, error) {
	if action == nil {
		return actool.Errorf("access action was not created"), nil
	}
	waited, err := svc.WaitAction(ctx, action.ID, wait)
	if err != nil {
		return actool.Errorf("wait for access action: " + err.Error()), nil
	}
	out := map[string]any{
		"action_id":          waited.ID,
		"session_id":         waited.SessionID,
		"status":             waited.Status,
		"action":             waited.Action,
		"provider_task_type": waited.ProviderTaskType,
		"risk_tier":          waited.RiskTier,
		"risk_reason":        waited.RiskReason,
		"network_path":       waited.NetworkPath,
		"target_host":        waited.TargetHost,
		"command":            waited.Command,
		"exit_code":          waited.ExitCode,
		"output_preview":     waited.OutputPreview,
		"output_sha256":      waited.OutputSHA256,
		"output_bytes":       waited.OutputBytes,
		"truncated":          waited.OutputTruncated,
		"error":              waited.Error,
		"waiting":            !postex.ActionTerminal(waited.Status),
	}
	if waited.ApprovalID != nil {
		out["approval_id"] = *waited.ApprovalID
	}
	if waited.ExternalTaskID != "" {
		out["external_task_id"] = waited.ExternalTaskID
		out["next_poll_at"] = waited.NextPollAt
	}
	if waited.Status == "success" || waited.Status == "failed" {
		if items, err := s.accessDB().ListPostexArtifacts(ctx, waited.SessionID, 200); err == nil {
			for _, artifact := range items {
				if artifact.ActionID != nil && *artifact.ActionID == waited.ID {
					out["artifact_id"] = artifact.ID
					out["artifact_sha256"] = artifact.SHA256
					out["artifact_bytes"] = artifact.SizeBytes
					out["artifact_filename"] = artifact.Filename
					break
				}
			}
		}
	}
	return jsonResult(out)
}

func (s *Server) toolAccessList() actool.CoreTool {
	return accessTool("access_list",
		"List Access sessions visible to the current task (WebShell and C2). Filters are applied after task/asset scope; there is no cross-task enumeration. Returns session ids, kind, status, attribution, target and pending-action count.",
		objSchema(map[string]any{
			"kind":   strParam("optional: webshell or c2"),
			"status": strParam("optional session status, e.g. active, idle, offline"),
			"query":  strParam("optional hostname/username/target search"),
			"limit":  map[string]any{"type": "integer", "description": "max sessions (default 50, max 200)"},
		}),
		true,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var f struct {
				Kind   string `json:"kind"`
				Status string `json:"status"`
				Query  string `json:"query"`
				Limit  int    `json:"limit"`
			}
			if err := decodeAccessTool(in, &f); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			cfg, err := s.accessToolConfig(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if err := s.accessToolReadable(ctx, ri.TaskID); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if strings.EqualFold(strings.TrimSpace(f.Kind), "c2") && !cfg.C2Enabled {
				return actool.Errorf(postex.ErrC2Disabled.Error()), nil
			}
			limit := f.Limit
			if limit <= 0 || limit > 200 {
				limit = 50
			}
			items, err := s.accessDB().ListPostexSessions(ctx, db.PostexSessionFilter{
				Kind: f.Kind, Status: f.Status, Query: f.Query, IncludeC2: cfg.C2Enabled, Limit: 200,
			})
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			out := make([]map[string]any, 0, limit)
			for _, item := range items {
				if item.AssetID == nil || *item.AssetID <= 0 {
					continue
				}
				ok, err := s.accessDB().TaskCoversAsset(ctx, ri.TaskID, item.CompanyID, *item.AssetID)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				if !ok {
					continue
				}
				out = append(out, map[string]any{
					"postex_session_id":    item.ID,
					"kind":                 item.Kind,
					"session_kind":         item.SessionKind,
					"status":               item.Status,
					"company_id":           item.CompanyID,
					"company_name":         item.CompanyName,
					"asset_id":             item.AssetID,
					"asset_label":          item.AssetLabel,
					"attribution_status":   item.AttributionStatus,
					"attribution_method":   item.AttributionMethod,
					"target_host":          item.TargetHost,
					"hostname":             item.Hostname,
					"username":             item.Username,
					"os":                   item.OS,
					"c2_provider_name":     item.C2ProviderName,
					"last_seen_at":         item.LastSeenAt,
					"pending_action_count": item.PendingActionCount,
					"action_count":         item.ActionCount,
				})
				if len(out) >= limit {
					break
				}
			}
			return jsonResult(map[string]any{"sessions": out, "count": len(out), "task_id": ri.TaskID})
		})
}

func (s *Server) toolAccessGet() actool.CoreTool {
	return accessTool("access_get",
		"Read one Access session (recent actions included) or one action by action_id. Both lookups are constrained to the current task and its approved company/asset scope.",
		objSchema(map[string]any{
			"postex_session_id": map[string]any{"type": "integer", "description": "Access session id"},
			"action_id":         map[string]any{"type": "integer", "description": "optional Access action id instead of a session"},
			"action_limit":      map[string]any{"type": "integer", "description": "recent actions to include (default 20, max 100)"},
		}),
		true,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PostexSessionID int64 `json:"postex_session_id"`
				ActionID        int64 `json:"action_id"`
				ActionLimit     int   `json:"action_limit"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if req.ActionID > 0 {
				action, err := s.accessDB().GetPostexAction(ctx, req.ActionID)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				if _, err := s.accessToolSession(ctx, ri.TaskID, action.SessionID); err != nil {
					return actool.Errorf(err.Error()), nil
				}
				return jsonResult(map[string]any{"action": action, "task_id": ri.TaskID})
			}
			session, err := s.accessToolSession(ctx, ri.TaskID, req.PostexSessionID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			limit := req.ActionLimit
			if limit <= 0 || limit > 100 {
				limit = 20
			}
			actions, err := s.accessDB().ListPostexActions(ctx, session.ID, db.PostexActionFilter{Limit: limit})
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(map[string]any{"session": session, "actions": actions, "task_id": ri.TaskID})
		})
}

func (s *Server) toolAccessExec() actool.CoreTool {
	return accessTool("access_exec",
		"Execute one command on a WebShell or C2 session. The server injects task_id and applies risk classification, approval, authorization and the action ledger. L3+ waits for approval; wait_seconds caps how long this call blocks.",
		objSchema(map[string]any{
			"postex_session_id": map[string]any{"type": "integer", "description": "Access session id"},
			"command":           strParam("exact command to execute"),
			"reason":            strParam("why this command is needed (shown to an approver)"),
			"wait_seconds":      map[string]any{"type": "integer", "description": "wait for a terminal result (default 20, max 90)"},
		}, "postex_session_id", "command"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PostexSessionID int64  `json:"postex_session_id"`
				Command         string `json:"command"`
				Reason          string `json:"reason"`
				WaitSeconds     int    `json:"wait_seconds"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if strings.TrimSpace(req.Command) == "" {
				return actool.Errorf("command is required"), nil
			}
			session, err := s.accessToolSession(ctx, ri.TaskID, req.PostexSessionID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			user, _, err := s.accessToolAuthorizeAction(ctx, ri.TaskID, session)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			svc, err := s.accessToolService()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			actor, agentKey := s.accessToolActor(ri, tc, user.Username)
			key := accessToolIdempotency(tc, "access_exec", in, ri)
			var action *db.PostexAction
			if session.Kind == "c2" {
				action, err = svc.SendTask(ctx, postex.C2TaskRequest{
					SessionID: session.ID, TaskID: ri.TaskID, Action: "exec", Command: req.Command,
					Reason: req.Reason, ActorID: actor, ActorUserID: &user.ID, AgentKey: agentKey,
					IdempotencyKey: key, Source: "ai",
				})
			} else {
				action, err = svc.Exec(ctx, postex.ExecRequest{
					SessionID: session.ID, TaskID: ri.TaskID, Command: req.Command,
					Reason: req.Reason, ActorID: actor, ActorUserID: &user.ID, AgentKey: agentKey,
					IdempotencyKey: key, Source: "ai",
				})
			}
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if _, disp, derr := s.accessPlane(); derr == nil && disp != nil {
				disp.Notify()
			}
			return s.accessToolActionResult(ctx, svc, action, accessToolWaitSeconds(req.WaitSeconds))
		})
}

func (s *Server) toolAccessC2Task() actool.CoreTool {
	return accessTool("access_c2_task",
		"Run a native C2 provider task on an existing C2 session (ps, pwd, cd, terminate_process, kill_implant, reconfigure). Server enforces C2Operate, risk classification, approval and the action ledger; L3+ waits for approval. Use ps/pwd for read-only process/directory queries, cd with path, terminate_process with pid, reconfigure with interval_seconds and jitter_percent. WebShell sessions must use access_exec or the file tools.",
		objSchema(map[string]any{
			"postex_session_id": map[string]any{"type": "integer", "description": "C2 Access session id"},
			"provider_task_type": map[string]any{
				"type":        "string",
				"enum":        []string{"ps", "pwd", "cd", "terminate_process", "kill_implant", "reconfigure"},
				"description": "native C2 task type",
			},
			"path":             strParam("directory path; required for cd"),
			"pid":              map[string]any{"type": "integer", "description": "process id; required for terminate_process"},
			"interval_seconds": map[string]any{"type": "integer", "description": "beacon interval seconds; required for reconfigure"},
			"jitter_percent":   map[string]any{"type": "integer", "description": "beacon jitter 0-100; required for reconfigure"},
			"reason":           strParam("why this operation is needed (shown to an approver)"),
			"wait_seconds":     map[string]any{"type": "integer", "description": "wait for a terminal result (default 20, max 90)"},
		}, "postex_session_id", "provider_task_type"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PostexSessionID  int64  `json:"postex_session_id"`
				ProviderTaskType string `json:"provider_task_type"`
				Path             string `json:"path"`
				Pid              int    `json:"pid"`
				IntervalSeconds  int    `json:"interval_seconds"`
				JitterPercent    int    `json:"jitter_percent"`
				Reason           string `json:"reason"`
				WaitSeconds      int    `json:"wait_seconds"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			taskType := strings.TrimSpace(req.ProviderTaskType)
			switch taskType {
			case "ps", "pwd", "cd", "terminate_process", "kill_implant", "reconfigure":
			default:
				return actool.Errorf(fmt.Sprintf("unsupported provider_task_type %q", taskType)), nil
			}
			switch taskType {
			case "cd":
				if strings.TrimSpace(req.Path) == "" {
					return actool.Errorf("path is required for cd"), nil
				}
			case "terminate_process":
				if req.Pid <= 0 {
					return actool.Errorf("pid is required for terminate_process"), nil
				}
			case "reconfigure":
				if req.IntervalSeconds <= 0 {
					return actool.Errorf("interval_seconds must be positive for reconfigure"), nil
				}
				if req.JitterPercent < 0 || req.JitterPercent > 100 {
					return actool.Errorf("jitter_percent must be between 0 and 100"), nil
				}
			}
			session, err := s.accessToolSession(ctx, ri.TaskID, req.PostexSessionID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if session.Kind != "c2" {
				return actool.Errorf("access_c2_task requires a C2 session; use access_exec or the file tools for WebShell"), nil
			}
			user, perms, err := s.accessToolAuthorizeAction(ctx, ri.TaskID, session)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if err := accessToolRequireSystemAdminForC2Task(perms, taskType); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			svc, err := s.accessToolService()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			actor, agentKey := s.accessToolActor(ri, tc, user.Username)
			key := accessToolIdempotency(tc, "access_c2_task", in, ri)
			action, err := svc.SendTask(ctx, postex.C2TaskRequest{
				SessionID: session.ID, TaskID: ri.TaskID, Action: "task",
				ProviderTaskType: taskType, Path: req.Path, Pid: req.Pid,
				IntervalSeconds: req.IntervalSeconds, JitterPercent: req.JitterPercent,
				Reason: req.Reason, ActorID: actor, ActorUserID: &user.ID, AgentKey: agentKey,
				IdempotencyKey: key, Source: "ai",
			})
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if _, disp, derr := s.accessPlane(); derr == nil && disp != nil {
				disp.Notify()
			}
			return s.accessToolActionResult(ctx, svc, action, accessToolWaitSeconds(req.WaitSeconds))
		})
}

func (s *Server) accessToolFileRequest(ctx context.Context, ri agent.RunInfo, tc *actool.ToolContext, session *db.PostexSession, action, path, newPath, reason string, artifactID int64, wait int) (actool.Result, error) {
	user, _, err := s.accessToolAuthorizeAction(ctx, ri.TaskID, session)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	svc, err := s.accessToolService()
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	actor, agentKey := s.accessToolActor(ri, tc, user.Username)
	canonical := fmt.Sprintf("%s\x00%s\x00%d", path, newPath, artifactID)
	key := accessToolIdempotency(tc, "access_"+action, []byte(canonical), ri)
	var out *db.PostexAction
	switch session.Kind {
	case "c2":
		c2Action := action
		switch action {
		case "file_list":
			c2Action = "file_list"
		case "download":
			c2Action = "download"
		case "upload":
			c2Action = "upload"
		default:
			return actool.Errorf("C2 does not support " + action + "; use access_exec for target-side utilities"), nil
		}
		out, err = svc.SendTask(ctx, postex.C2TaskRequest{
			SessionID: session.ID, TaskID: ri.TaskID, Action: c2Action, Path: path,
			ArtifactID: artifactID, Reason: reason, ActorID: actor, ActorUserID: &user.ID, AgentKey: agentKey,
			IdempotencyKey: key, Source: "ai",
		})
	default:
		out, err = svc.FileOp(ctx, postex.FileRequest{
			SessionID: session.ID, TaskID: ri.TaskID, Action: action, Path: path, NewPath: newPath,
			ArtifactID: artifactID, Reason: reason, ActorID: actor, ActorUserID: &user.ID, AgentKey: agentKey,
			IdempotencyKey: key, Source: "ai",
		})
	}
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	if _, disp, derr := s.accessPlane(); derr == nil && disp != nil {
		disp.Notify()
	}
	return s.accessToolActionResult(ctx, svc, out, accessToolWaitSeconds(wait))
}

func (s *Server) toolAccessFileList() actool.CoreTool {
	return accessTool("access_file_list",
		"List a remote directory on a WebShell or C2 session. Returns the action result and any output artifact.",
		objSchema(map[string]any{
			"postex_session_id": map[string]any{"type": "integer", "description": "Access session id"},
			"path":              strParam("directory path (default .)"),
			"reason":            strParam("why this read is needed"),
			"wait_seconds":      map[string]any{"type": "integer", "description": "wait for a terminal result (default 20, max 90)"},
		}, "postex_session_id"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PostexSessionID int64  `json:"postex_session_id"`
				Path            string `json:"path"`
				Reason          string `json:"reason"`
				WaitSeconds     int    `json:"wait_seconds"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			session, err := s.accessToolSession(ctx, ri.TaskID, req.PostexSessionID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return s.accessToolFileRequest(ctx, ri, tc, session, "file_list", req.Path, "", req.Reason, 0, req.WaitSeconds)
		})
}

func (s *Server) toolAccessFileRead() actool.CoreTool {
	return accessTool("access_file_read",
		"Read one remote file on a WebShell session. Content is stored as an artifact and a bounded preview is returned. C2 does not expose a native file-read RPC; use access_exec if a target-side utility is required.",
		objSchema(map[string]any{
			"postex_session_id": map[string]any{"type": "integer", "description": "Access session id"},
			"path":              strParam("file path"),
			"reason":            strParam("why this read is needed (shown to an approver)"),
			"wait_seconds":      map[string]any{"type": "integer", "description": "wait for a terminal result (default 20, max 90)"},
		}, "postex_session_id", "path"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PostexSessionID int64  `json:"postex_session_id"`
				Path            string `json:"path"`
				Reason          string `json:"reason"`
				WaitSeconds     int    `json:"wait_seconds"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if strings.TrimSpace(req.Path) == "" {
				return actool.Errorf("path is required"), nil
			}
			session, err := s.accessToolSession(ctx, ri.TaskID, req.PostexSessionID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if session.Kind == "c2" {
				return actool.Errorf("C2 does not support native file_read; use access_exec"), nil
			}
			return s.accessToolFileRequest(ctx, ri, tc, session, "file_read", req.Path, "", req.Reason, 0, req.WaitSeconds)
		})
}

func (s *Server) accessToolWriteArtifact(ctx context.Context, session *db.PostexSession, filename string, data []byte) (*db.PostexArtifact, error) {
	svc, err := s.accessToolService()
	if err != nil {
		return nil, err
	}
	if len(data) > int(postex.MaxArtifactBytes) {
		return nil, fmt.Errorf("content exceeds %d bytes", postex.MaxArtifactBytes)
	}
	return svc.Artifacts.Put(ctx, session.CompanyID, session.ID, "upload", filename, "application/octet-stream", bytes.NewReader(data))
}

func decodeAccessToolContent(content, contentBase64, encoding string) ([]byte, error) {
	if strings.TrimSpace(contentBase64) != "" {
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(contentBase64))
		if err != nil {
			return nil, fmt.Errorf("invalid content_base64: %w", err)
		}
		return data, nil
	}
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "", "utf8", "utf-8", "text":
		return []byte(content), nil
	case "base64":
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(content))
		if err != nil {
			return nil, fmt.Errorf("invalid base64 content: %w", err)
		}
		return data, nil
	default:
		return nil, fmt.Errorf("unsupported encoding %q", encoding)
	}
}

func (s *Server) toolAccessFileWrite() actool.CoreTool {
	return accessTool("access_file_write",
		"Write a remote file on a WebShell session (L4 approval). Content is accepted as UTF-8 text or base64 and stored as an artifact first. Administrators must explicitly bind this tool.",
		objSchema(map[string]any{
			"postex_session_id": map[string]any{"type": "integer", "description": "Access session id"},
			"path":              strParam("destination file path"),
			"content":           strParam("UTF-8 content, or base64 when encoding=base64"),
			"content_base64":    strParam("base64 content (alternative to content)"),
			"encoding":          strParam("utf8 (default) or base64"),
			"reason":            strParam("why this write is needed (shown to an approver)"),
			"wait_seconds":      map[string]any{"type": "integer", "description": "wait for a terminal result (default 20, max 90)"},
		}, "postex_session_id", "path"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PostexSessionID int64  `json:"postex_session_id"`
				Path            string `json:"path"`
				Content         string `json:"content"`
				ContentBase64   string `json:"content_base64"`
				Encoding        string `json:"encoding"`
				Reason          string `json:"reason"`
				WaitSeconds     int    `json:"wait_seconds"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if strings.TrimSpace(req.Path) == "" {
				return actool.Errorf("path is required"), nil
			}
			session, err := s.accessToolSession(ctx, ri.TaskID, req.PostexSessionID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if session.Kind == "c2" {
				return actool.Errorf("C2 does not support file_write; use access_upload"), nil
			}
			data, err := decodeAccessToolContent(req.Content, req.ContentBase64, req.Encoding)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			artifact, err := s.accessToolWriteArtifact(ctx, session, targetBaseNameForTool(req.Path), data)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return s.accessToolFileRequest(ctx, ri, tc, session, "file_write", req.Path, "", req.Reason, artifact.ID, req.WaitSeconds)
		})
}

func targetBaseNameForTool(path string) string {
	path = strings.TrimSpace(strings.ReplaceAll(path, `\`, "/"))
	if i := strings.LastIndex(path, "/"); i >= 0 && i+1 < len(path) {
		return path[i+1:]
	}
	if path == "" {
		return "upload.bin"
	}
	return path
}

func (s *Server) toolAccessUpload() actool.CoreTool {
	return accessTool("access_upload",
		"Upload bytes to a WebShell or C2 session. Provide UTF-8 content / base64 content, an existing artifact_id, or payload_id to stage a generated C2 payload. L4 approval; administrators must explicitly bind this tool.",
		objSchema(map[string]any{
			"postex_session_id": map[string]any{"type": "integer", "description": "Access session id"},
			"path":              strParam("destination path on the target"),
			"content":           strParam("UTF-8 content, or base64 when encoding=base64"),
			"content_base64":    strParam("base64 content (alternative to content)"),
			"encoding":          strParam("utf8 (default) or base64"),
			"filename":          strParam("artifact filename (optional)"),
			"artifact_id":       map[string]any{"type": "integer", "description": "optional previously uploaded artifact id"},
			"payload_id":        map[string]any{"type": "integer", "description": "optional generated C2 payload id to stage for upload"},
			"reason":            strParam("why this upload is needed (shown to an approver)"),
			"wait_seconds":      map[string]any{"type": "integer", "description": "wait for a terminal result (default 20, max 90)"},
		}, "postex_session_id", "path"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PostexSessionID int64  `json:"postex_session_id"`
				Path            string `json:"path"`
				Content         string `json:"content"`
				ContentBase64   string `json:"content_base64"`
				Encoding        string `json:"encoding"`
				Filename        string `json:"filename"`
				ArtifactID      int64  `json:"artifact_id"`
				PayloadID       int64  `json:"payload_id"`
				Reason          string `json:"reason"`
				WaitSeconds     int    `json:"wait_seconds"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if strings.TrimSpace(req.Path) == "" {
				return actool.Errorf("path is required"), nil
			}
			session, err := s.accessToolSession(ctx, ri.TaskID, req.PostexSessionID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			artifactID := req.ArtifactID
			if req.PayloadID > 0 {
				if artifactID > 0 || req.Content != "" || req.ContentBase64 != "" {
					return actool.Errorf("payload_id cannot be combined with artifact_id or inline content"), nil
				}
				artifact, payload, user, err := s.accessToolStagePayloadArtifact(ctx, ri.TaskID, session, req.PayloadID)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				artifactID = artifact.ID
				actor, agentKey := s.accessToolActor(ri, tc, user.Username)
				s.recordAccessToolAudit(ctx, "c2.payload.staged", payload.Name, ri.TaskID, user.ID, actor, agentKey, session.CompanyID, map[string]any{
					"payload_id":  payload.ID,
					"artifact_id": artifact.ID,
					"session_id":  session.ID,
					"path":        req.Path,
					"reason":      strings.TrimSpace(req.Reason),
				})
			} else if artifactID <= 0 {
				data, err := decodeAccessToolContent(req.Content, req.ContentBase64, req.Encoding)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				name := strings.TrimSpace(req.Filename)
				if name == "" {
					name = targetBaseNameForTool(req.Path)
				}
				artifact, err := s.accessToolWriteArtifact(ctx, session, name, data)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				artifactID = artifact.ID
			} else {
				artifact, err := s.accessDB().GetPostexArtifact(ctx, artifactID)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				if artifact.SessionID != session.ID || artifact.CompanyID != session.CompanyID || artifact.DeletedAt != nil {
					return actool.Errorf("artifact does not belong to this session"), nil
				}
			}
			return s.accessToolFileRequest(ctx, ri, tc, session, "upload", req.Path, "", req.Reason, artifactID, req.WaitSeconds)
		})
}

func (s *Server) toolAccessDownload() actool.CoreTool {
	return accessTool("access_download",
		"Download one remote file from a WebShell or C2 session. The result is stored as an artifact; the tool returns its artifact_id, hash, size and a bounded text preview when the provider supplies one.",
		objSchema(map[string]any{
			"postex_session_id": map[string]any{"type": "integer", "description": "Access session id"},
			"path":              strParam("remote file path"),
			"reason":            strParam("why this download is needed (shown to an approver)"),
			"wait_seconds":      map[string]any{"type": "integer", "description": "wait for a terminal result (default 20, max 90)"},
		}, "postex_session_id", "path"),
		false,
		func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
			ri, err := s.accessToolTask(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var req struct {
				PostexSessionID int64  `json:"postex_session_id"`
				Path            string `json:"path"`
				Reason          string `json:"reason"`
				WaitSeconds     int    `json:"wait_seconds"`
			}
			if err := decodeAccessTool(in, &req); err != nil {
				return actool.Errorf("invalid arguments: " + err.Error()), nil
			}
			if strings.TrimSpace(req.Path) == "" {
				return actool.Errorf("path is required"), nil
			}
			session, err := s.accessToolSession(ctx, ri.TaskID, req.PostexSessionID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return s.accessToolFileRequest(ctx, ri, tc, session, "download", req.Path, "", req.Reason, 0, req.WaitSeconds)
		})
}
