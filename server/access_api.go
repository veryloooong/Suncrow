package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/postex"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

func (s *Server) accessDB() *db.DB {
	if s == nil || s.m == nil {
		return nil
	}
	return s.m.pg
}

func (s *Server) accessPrincipal(r *http.Request) *Principal {
	return s.requestPrincipal(r)
}

func (s *Server) accessIsSystemAdmin(r *http.Request) bool {
	p := s.accessPrincipal(r)
	return p != nil && p.Permissions().Has(perm.SystemAdmin)
}

func (s *Server) accessActor(r *http.Request) (userID int64, username string) {
	p := s.accessPrincipal(r)
	if p != nil && p.User != nil {
		return p.User.ID, p.User.Username
	}
	return 0, s.approver(r)
}

func accessPathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	return id, err == nil && id > 0
}

func accessQueryInt64(r *http.Request, key string) int64 {
	id, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get(key)), 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}

func accessQueryInt(r *http.Request, key string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get(key)))
	if err != nil {
		return def
	}
	return n
}

func (s *Server) loadAccessConfig(w http.ResponseWriter) (db.AccessPlaneConfig, bool) {
	store := s.accessDB()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "access plane is not configured")
		return db.AccessPlaneConfig{}, false
	}
	cfg, err := store.AccessPlaneConfig()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return cfg, false
	}
	return cfg, true
}

// accessReadable implements the global switch: once access.enabled=false, a
// non-SystemAdmin cannot enumerate or open Access records. SystemAdmin keeps
// read-only history and configuration.
func (s *Server) accessReadable(w http.ResponseWriter, r *http.Request, cfg db.AccessPlaneConfig) bool {
	if cfg.Enabled || s.accessIsSystemAdmin(r) {
		return true
	}
	writeErr(w, http.StatusNotFound, "access plane is disabled")
	return false
}

func (s *Server) accessWritable(w http.ResponseWriter, cfg db.AccessPlaneConfig) bool {
	if cfg.Enabled {
		return true
	}
	writeErr(w, http.StatusConflict, "access plane is disabled")
	return false
}

func (s *Server) c2Readable(r *http.Request, cfg db.AccessPlaneConfig) bool {
	return cfg.C2Enabled || s.accessIsSystemAdmin(r)
}

func accessAuditUser(r *http.Request) (*int64, string) {
	p := principalFromContext(r)
	if p == nil || p.User == nil || p.User.ID <= 0 {
		return nil, ""
	}
	id := p.User.ID
	return &id, p.User.Username
}

func (s *Server) recordAccessAudit(r *http.Request, e db.AccessAuditEvent) {
	store := s.accessDB()
	if store == nil {
		return
	}
	if e.ActorType == "" {
		e.ActorType = "user"
	}
	if e.ActorUserID == nil {
		e.ActorUserID, _ = accessAuditUser(r)
	}
	if e.ActorID == "" {
		p := principalFromContext(r)
		if p != nil && p.User != nil {
			e.ActorID = strconv.FormatInt(p.User.ID, 10)
			if e.ActorID == "0" {
				e.ActorID = p.User.Username
			}
		}
	}
	e.RemoteAddr = r.RemoteAddr
	e.RequestID = r.Header.Get("X-Request-Id")
	_ = store.RecordAccessAudit(r.Context(), e)
}

type accessActionBody struct {
	Action           string `json:"action"`
	ProviderTaskType string `json:"provider_task_type"`
	TaskID           int64  `json:"task_id"`
	Command          string `json:"command"`
	Path             string `json:"path"`
	NewPath          string `json:"new_path"`
	ArtifactID       int64  `json:"artifact_id"`
	Pid              int    `json:"pid"`
	IntervalSeconds  int    `json:"interval_seconds"`
	JitterPercent    int    `json:"jitter_percent"`
	Reason           string `json:"reason"`
}

type accessPreviewBody struct {
	SessionID        int64  `json:"session_id"`
	Action           string `json:"action"`
	ProviderTaskType string `json:"provider_task_type"`
	TaskID           int64  `json:"task_id"`
	Command          string `json:"command"`
	Path             string `json:"path"`
	NewPath          string `json:"new_path"`
	Pid              int    `json:"pid"`
	IntervalSeconds  int    `json:"interval_seconds"`
	JitterPercent    int    `json:"jitter_percent"`
	Reason           string `json:"reason"`
}

// POST /api/access/sessions/{id}/actions
func (s *Server) createAccessSessionAction(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) || !s.accessWritable(w, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var in accessActionBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if strings.TrimSpace(r.Header.Get("Idempotency-Key")) == "" {
		writeErr(w, http.StatusBadRequest, postex.ErrIdempotencyRequired.Error())
		return
	}
	svc, disp, err := s.accessPlane()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	userID, actor := s.accessActor(r)
	var uid *int64
	if userID > 0 {
		uid = &userID
	}
	session, err := s.accessDB().GetPostexSession(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	if session.Kind == "c2" && !s.accessCanC2Operate(r) {
		writeErr(w, http.StatusForbidden, "C2Operate is required")
		return
	}
	if session.Kind == "c2" && !cfg.C2Enabled {
		writeErr(w, http.StatusConflict, "C2 is disabled")
		return
	}
	var action *db.PostexAction
	switch {
	case session.Kind == "c2":
		action, err = svc.SendTask(r.Context(), postex.C2TaskRequest{
			SessionID:        id,
			TaskID:           in.TaskID,
			Action:           strings.TrimSpace(in.Action),
			ProviderTaskType: strings.TrimSpace(in.ProviderTaskType),
			Command:          in.Command,
			Path:             in.Path,
			Pid:              in.Pid,
			ArtifactID:       in.ArtifactID,
			IntervalSeconds:  in.IntervalSeconds,
			JitterPercent:    in.JitterPercent,
			Reason:           in.Reason,
			ActorID:          actor,
			ActorUserID:      uid,
			IdempotencyKey:   strings.TrimSpace(r.Header.Get("Idempotency-Key")),
			Source:           "human",
		})
	case strings.TrimSpace(in.Action) == "exec":
		action, err = svc.Exec(r.Context(), postex.ExecRequest{
			SessionID:      id,
			TaskID:         in.TaskID,
			Command:        in.Command,
			Reason:         in.Reason,
			ActorID:        actor,
			ActorUserID:    uid,
			IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key")),
			Source:         "human",
		})
	case strings.TrimSpace(in.Action) == "file_list", strings.TrimSpace(in.Action) == "file_read",
		strings.TrimSpace(in.Action) == "file_write", strings.TrimSpace(in.Action) == "file_delete",
		strings.TrimSpace(in.Action) == "file_mkdir", strings.TrimSpace(in.Action) == "file_rename",
		strings.TrimSpace(in.Action) == "upload", strings.TrimSpace(in.Action) == "download":
		action, err = svc.FileOp(r.Context(), postex.FileRequest{
			SessionID:      id,
			TaskID:         in.TaskID,
			Action:         strings.TrimSpace(in.Action),
			Path:           in.Path,
			NewPath:        in.NewPath,
			ArtifactID:     in.ArtifactID,
			Reason:         in.Reason,
			ActorID:        actor,
			ActorUserID:    uid,
			IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key")),
			Source:         "human",
		})
	default:
		writeErr(w, http.StatusUnprocessableEntity, "unsupported access action")
		return
	}
	if err != nil {
		writeAccessServiceError(w, err)
		return
	}
	disp.Notify()
	resp := map[string]any{
		"action_id":    action.ID,
		"status":       action.Status,
		"risk_tier":    action.RiskTier,
		"network_path": action.NetworkPath,
	}
	if action.ApprovalID != nil && *action.ApprovalID > 0 {
		resp["approval_id"] = *action.ApprovalID
	}
	writeJSON(w, http.StatusAccepted, resp)
}

// POST /api/access/actions/preview
func (s *Server) previewAccessAction(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	var in accessPreviewBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	svc, _, err := s.accessPlane()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	session, err := s.accessDB().GetPostexSession(r.Context(), in.SessionID)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	if session.Kind == "c2" && !s.accessCanC2Operate(r) {
		writeErr(w, http.StatusForbidden, "C2Operate is required")
		return
	}
	out, err := svc.Preview(r.Context(), postex.PreviewRequest{
		SessionID:        in.SessionID,
		TaskID:           in.TaskID,
		Action:           in.Action,
		ProviderTaskType: in.ProviderTaskType,
		Command:          in.Command,
		Path:             in.Path,
		NewPath:          in.NewPath,
	})
	if err != nil {
		writeAccessServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func writeAccessError(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		writeErr(w, http.StatusInternalServerError, "unknown access error")
	case errors.Is(err, db.ErrPostexSessionNotFound), errors.Is(err, db.ErrPostexActionNotFound),
		errors.Is(err, db.ErrWebShellConnectionNotFound), errors.Is(err, db.ErrC2ProviderNotFound),
		errors.Is(err, db.ErrPostexArtifactNotFound), errors.Is(err, db.ErrC2ListenerNotFound),
		errors.Is(err, db.ErrC2PayloadNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, db.ErrPostexNotC2), errors.Is(err, db.ErrWebShellConnectionInvalid),
		errors.Is(err, db.ErrC2ProviderInvalid), errors.Is(err, db.ErrAccessTargetMismatch),
		errors.Is(err, db.ErrTaskEgressDisabled), errors.Is(err, db.ErrAccessSecretInvalid),
		errors.Is(err, db.ErrPostexAttribution), errors.Is(err, db.ErrPostexAttachmentMismatch),
		errors.Is(err, db.ErrPostexAttributionManual), errors.Is(err, db.ErrPostexArtifactInvalid),
		errors.Is(err, db.ErrPostexNotWebShell), errors.Is(err, db.ErrC2ListenerInvalid),
		errors.Is(err, db.ErrC2PayloadInvalid):
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, db.ErrC2ProviderDisabled), errors.Is(err, db.ErrC2PayloadConflict):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrC2ProviderEnabled):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, postex.ErrCancelUnsupported):
		writeErr(w, http.StatusConflict, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

// GET /api/access/settings
func (s *Server) getAccessSettings(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

// GET /api/access/status exposes only the three UI gates. The settings
// endpoint stays SystemAdmin-only; every signed-in user needs the status to
// decide whether the Access group exists at all.
func (s *Server) accessStatus(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{
		"enabled":             cfg.Enabled,
		"c2_enabled":          cfg.C2Enabled,
		"task_egress_enabled": cfg.TaskEgressEnabled,
	})
}

// PUT /api/access/settings
func (s *Server) putAccessSettings(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok {
		return
	}
	var in struct {
		Enabled           *bool `json:"enabled"`
		C2Enabled         *bool `json:"c2_enabled"`
		TaskEgressEnabled *bool `json:"task_egress_enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	before := cfg
	if in.Enabled != nil {
		cfg.Enabled = *in.Enabled
	}
	if in.C2Enabled != nil {
		cfg.C2Enabled = *in.C2Enabled
	}
	if in.TaskEgressEnabled != nil {
		cfg.TaskEgressEnabled = *in.TaskEgressEnabled
	}
	if err := s.accessDB().SetAccessPlaneConfig(cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ctx := r.Context()
	if before.Enabled && !cfg.Enabled {
		_, _ = s.accessDB().DenyUnstartedAccessActions(ctx, "access disabled", "")
	}
	if before.C2Enabled && !cfg.C2Enabled {
		_, _ = s.accessDB().DenyUnstartedAccessActions(ctx, "C2 disabled", "c2")
		_, _ = s.accessDB().MarkC2SessionsOffline(ctx)
	}
	if before.TaskEgressEnabled && !cfg.TaskEgressEnabled {
		_, _ = s.accessDB().DenyUnstartedTaskEgressActions(ctx, "task egress disabled")
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		Action: "access.settings.updated",
		Target: "access",
		Before: before,
		After:  cfg,
	})
	writeJSON(w, http.StatusOK, cfg)
}

// POST /api/access/policy-epoch
func (s *Server) bumpAccessPolicyEpoch(w http.ResponseWriter, r *http.Request) {
	if s.accessDB() == nil {
		writeErr(w, http.StatusServiceUnavailable, "access plane is not configured")
		return
	}
	epoch, err := s.accessDB().BumpAccessPolicyEpoch()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	changed, _ := s.accessDB().DenyUnstartedAccessActions(r.Context(), "access policy epoch changed", "")
	_, _ = s.accessDB().DenyUnstartedTaskEgressActions(r.Context(), "access policy epoch changed")
	s.recordAccessAudit(r, db.AccessAuditEvent{
		Action: "access.policy_epoch.bumped",
		Target: "access",
		After: map[string]any{
			"policy_epoch":        epoch,
			"denied_action_count": changed,
		},
	})
	writeJSON(w, http.StatusOK, map[string]any{"policy_epoch": epoch, "denied_actions": changed})
}

// POST /api/access/emergency-stop
func (s *Server) emergencyStopAccess(w http.ResponseWriter, r *http.Request) {
	if s.accessDB() == nil {
		writeErr(w, http.StatusServiceUnavailable, "access plane is not configured")
		return
	}
	epoch, err := s.accessDB().StopAccessPlane()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	denied, _ := s.accessDB().DenyUnstartedAccessActions(r.Context(), "access emergency stop", "")
	_, _ = s.accessDB().DenyUnstartedTaskEgressActions(r.Context(), "access emergency stop")
	sessions, _ := s.accessDB().MarkC2SessionsOffline(r.Context())
	if svc, _, svcErr := s.accessPlane(); svcErr == nil {
		svc.CancelAll()
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		Action: "access.emergency_stop",
		Target: "access",
		After: map[string]any{
			"policy_epoch":        epoch,
			"denied_action_count": denied,
			"c2_sessions_offline": sessions,
		},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"status":              "stopped",
		"policy_epoch":        epoch,
		"denied_actions":      denied,
		"c2_sessions_offline": sessions,
	})
}

// POST /api/access/maintenance/gc removes expired artifact blobs. Rows and the
// action ledger stay readable.
func (s *Server) gcAccessArtifacts(w http.ResponseWriter, r *http.Request) {
	if s.accessDB() == nil {
		writeErr(w, http.StatusServiceUnavailable, "access plane is not configured")
		return
	}
	removed, err := s.purgeAccessArtifacts(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		Action: "access.artifacts.gc",
		Target: "access",
		After:  map[string]any{"removed": removed},
	})
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

// GET /api/access/overview
func (s *Server) accessOverview(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	counts, err := s.accessDB().AccessCounts(r.Context(), accessQueryInt64(r, "company"), s.c2Readable(r, cfg))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, counts)
}

// GET /api/access/sessions
func (s *Server) listAccessSessions(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	company := accessQueryInt64(r, "company")
	if company == 0 {
		company = accessQueryInt64(r, "company_id")
	}
	f := db.PostexSessionFilter{
		CompanyID:  company,
		Kind:       strings.TrimSpace(r.URL.Query().Get("kind")),
		Status:     strings.TrimSpace(r.URL.Query().Get("status")),
		TaskID:     accessQueryInt64(r, "task"),
		AssetID:    accessQueryInt64(r, "asset"),
		ProviderID: accessQueryInt64(r, "provider"),
		Query:      strings.TrimSpace(r.URL.Query().Get("q")),
		IncludeC2:  s.c2Readable(r, cfg),
		Limit:      accessQueryInt(r, "limit", 50),
		Offset:     accessQueryInt(r, "offset", 0),
	}
	sessions, err := s.accessDB().ListPostexSessions(r.Context(), f)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions": sessions,
		"count":    len(sessions),
		"limit":    f.Limit,
		"offset":   f.Offset,
	})
}

func (s *Server) visibleSession(w http.ResponseWriter, r *http.Request, cfg db.AccessPlaneConfig, id int64) (*db.PostexSession, bool) {
	session, err := s.accessDB().GetPostexSession(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return nil, false
	}
	if session.Kind == "c2" && !s.c2Readable(r, cfg) {
		writeErr(w, http.StatusNotFound, "C2 is disabled")
		return nil, false
	}
	return session, true
}

// GET /api/access/sessions/{id}
func (s *Server) getAccessSession(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid session id")
		return
	}
	session, ok := s.visibleSession(w, r, cfg, id)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, session)
}

// GET /api/access/sessions/{id}/actions
func (s *Server) listAccessSessionActions(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid session id")
		return
	}
	if _, ok := s.visibleSession(w, r, cfg, id); !ok {
		return
	}
	actions, err := s.accessDB().ListPostexActions(r.Context(), id, db.PostexActionFilter{
		Limit:  accessQueryInt(r, "limit", 50),
		Offset: accessQueryInt(r, "offset", 0),
	})
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"actions": actions, "count": len(actions)})
}

// GET /api/access/actions/{id}
func (s *Server) getAccessAction(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid action id")
		return
	}
	action, err := s.accessDB().GetPostexAction(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	if _, ok := s.visibleSession(w, r, cfg, action.SessionID); !ok {
		return
	}
	writeJSON(w, http.StatusOK, action)
}

// POST /api/access/sessions/{id}/attach (C2 only)
func (s *Server) attachAccessSession(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) || !s.accessWritable(w, cfg) {
		return
	}
	if !cfg.C2Enabled && !s.accessIsSystemAdmin(r) {
		writeErr(w, http.StatusNotFound, "C2 is disabled")
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var in struct {
		AssetID int64  `json:"asset_id"`
		Note    string `json:"note"`
		Manual  bool   `json:"manual"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if in.Manual && !s.accessIsSystemAdmin(r) {
		writeErr(w, http.StatusForbidden, "operator_attested attribution requires SystemAdmin")
		return
	}
	userID, username := s.accessActor(r)
	session, err := s.accessDB().AttachPostexSessionAsset(r.Context(), id, db.PostexAttributionInput{
		AssetID: in.AssetID,
		Note:    in.Note,
		Actor:   username,
		UserID:  userID,
		Manual:  in.Manual,
	})
	if err != nil {
		writeAccessError(w, err)
		return
	}
	assetID := in.AssetID
	sessionID := session.ID
	userRef, _ := accessAuditUser(r)
	s.recordAccessAudit(r, db.AccessAuditEvent{
		ActorUserID:     userRef,
		CompanyID:       &session.CompanyID,
		AssetID:         &assetID,
		PostexSessionID: &sessionID,
		Action:          "session.attached",
		Target:          session.TargetHost,
		After: map[string]any{
			"attribution_method":   session.AttributionMethod,
			"attribution_note":     session.AttributionNote,
			"attribution_revision": session.AttributionRevision,
			"manual":               in.Manual,
		},
	})
	writeJSON(w, http.StatusOK, session)
}

// POST /api/access/sessions/{id}/detach (C2 only)
func (s *Server) detachAccessSession(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) || !s.accessWritable(w, cfg) {
		return
	}
	if !cfg.C2Enabled && !s.accessIsSystemAdmin(r) {
		writeErr(w, http.StatusNotFound, "C2 is disabled")
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid session id")
		return
	}
	session, err := s.accessDB().DetachPostexSessionAsset(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	sessionID := session.ID
	userRef, _ := accessAuditUser(r)
	s.recordAccessAudit(r, db.AccessAuditEvent{
		ActorUserID:     userRef,
		CompanyID:       &session.CompanyID,
		PostexSessionID: &sessionID,
		Action:          "session.detached",
		Target:          session.TargetHost,
		After:           map[string]any{"attribution_revision": session.AttributionRevision},
	})
	writeJSON(w, http.StatusOK, session)
}
