package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/postex"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

func (s *Server) accessCanC2Operate(r *http.Request) bool {
	p := s.accessPrincipal(r)
	return p != nil && (p.Permissions().Has(perm.C2Operate) || p.Permissions().Has(perm.SystemAdmin))
}

func (s *Server) accessActionVisible(w http.ResponseWriter, r *http.Request, cfg db.AccessPlaneConfig, id int64) (*db.PostexAction, bool) {
	action, err := s.accessDB().GetPostexAction(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return nil, false
	}
	if _, ok := s.visibleSession(w, r, cfg, action.SessionID); !ok {
		return nil, false
	}
	return action, true
}

// POST /api/access/actions/{id}/cancel
func (s *Server) cancelAccessAction(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) || !s.accessWritable(w, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid action id")
		return
	}
	action, ok := s.accessActionVisible(w, r, cfg, id)
	if !ok {
		return
	}
	session, _ := s.accessDB().GetPostexSession(r.Context(), action.SessionID)
	if session != nil && session.Kind == "c2" && !s.accessCanC2Operate(r) {
		writeErr(w, http.StatusForbidden, "C2Operate is required")
		return
	}
	if session != nil && session.Kind == "c2" && session.SessionKind != "beacon" &&
		(action.Status == "dispatching" || action.Status == "running") {
		writeErr(w, http.StatusConflict, postex.ErrCancelUnsupported.Error())
		return
	}
	_, actor := s.accessActor(r)
	updated, err := s.accessDB().CancelPostexAction(r.Context(), id, actor)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	if updated.Status == "cancelling" {
		if svc, _, svcErr := s.accessPlane(); svcErr == nil {
			svc.CancelAction(id)
			if session != nil && session.Kind == "c2" && session.SessionKind == "beacon" {
				if err := svc.CancelC2Task(r.Context(), updated); err != nil {
					// The action stays cancelling; the poll path keeps reconciling.
					s.recordAccessAudit(r, db.AccessAuditEvent{
						CompanyID:       &updated.CompanyID,
						AssetID:         &updated.AssetID,
						PostexSessionID: &updated.SessionID,
						PostexActionID:  &updated.ID,
						Action:          "access.action.cancel_failed",
						Target:          updated.TargetHost,
						After:           map[string]any{"error": err.Error()},
						NetworkPath:     updated.NetworkPath,
						RiskTier:        updated.RiskTier,
					})
				}
			}
		}
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID:       &updated.CompanyID,
		AssetID:         &updated.AssetID,
		PostexSessionID: &updated.SessionID,
		PostexActionID:  &updated.ID,
		Action:          "access.action.cancel_requested",
		Target:          updated.TargetHost,
		After:           map[string]any{"status": updated.Status},
		NetworkPath:     updated.NetworkPath,
		RiskTier:        updated.RiskTier,
	})
	writeJSON(w, http.StatusOK, updated)
}

// POST /api/access/actions/{id}/resolve-unknown
func (s *Server) resolveUnknownAccessAction(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid action id")
		return
	}
	var in struct {
		Resolution string `json:"resolution"`
		Note       string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	action, ok := s.accessActionVisible(w, r, cfg, id)
	if !ok {
		return
	}
	_, actor := s.accessActor(r)
	if action.Source != "system" && strings.TrimSpace(action.ActorID) != "" && action.ActorID == actor {
		writeErr(w, http.StatusForbidden, "requester cannot resolve their own unknown action")
		return
	}
	updated, err := s.accessDB().ResolvePostexActionUnknown(r.Context(), id, in.Resolution, actor, in.Note)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID:       &updated.CompanyID,
		AssetID:         &updated.AssetID,
		PostexSessionID: &updated.SessionID,
		PostexActionID:  &updated.ID,
		Action:          "access.action.unknown_resolved",
		Target:          updated.TargetHost,
		After:           map[string]any{"status": updated.Status, "note": in.Note},
		NetworkPath:     updated.NetworkPath,
		RiskTier:        updated.RiskTier,
	})
	writeJSON(w, http.StatusOK, updated)
}

// POST /api/access/sessions/{id}/close
func (s *Server) closeAccessSession(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) || !s.accessWritable(w, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var in struct {
		Force bool `json:"force"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in)
	if in.Force && !s.accessIsSystemAdmin(r) {
		writeErr(w, http.StatusForbidden, "force close requires SystemAdmin")
		return
	}
	session, ok := s.visibleSession(w, r, cfg, id)
	if !ok {
		return
	}
	if session.Kind != "webshell" {
		writeErr(w, http.StatusUnprocessableEntity, "C2 has no close; create a kill_implant action")
		return
	}
	out, err := s.accessDB().CloseWebshellSession(r.Context(), id, in.Force)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	if in.Force {
		if svc, _, svcErr := s.accessPlane(); svcErr == nil {
			svc.CancelSession(id)
		}
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID:       &out.CompanyID,
		AssetID:         out.AssetID,
		PostexSessionID: &out.ID,
		Action:          "session.closed",
		Target:          out.TargetHost,
		After:           map[string]any{"status": out.Status, "force": in.Force},
		NetworkPath:     "direct",
	})
	writeJSON(w, http.StatusOK, out)
}

// POST /api/access/sessions/{id}/kill (C2 only)
func (s *Server) killAccessSession(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) || !s.accessWritable(w, cfg) {
		return
	}
	if !cfg.C2Enabled {
		writeErr(w, http.StatusConflict, "C2 is disabled")
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var in struct {
		TaskID int64  `json:"task_id"`
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	session, ok := s.visibleSession(w, r, cfg, id)
	if !ok {
		return
	}
	if session.Kind != "c2" {
		writeErr(w, http.StatusUnprocessableEntity, "kill is only available for C2 sessions")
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
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		key = fmt.Sprintf("kill-implant-%d-%d", id, time.Now().UnixNano())
	}
	action, err := svc.SendTask(r.Context(), postex.C2TaskRequest{
		SessionID:        id,
		TaskID:           in.TaskID,
		Action:           "task",
		ProviderTaskType: "kill_implant",
		Reason:           in.Reason,
		ActorID:          actor,
		ActorUserID:      uid,
		IdempotencyKey:   key,
		Source:           "human",
	})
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

// POST /api/access/artifacts
func (s *Server) uploadAccessArtifact(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) || !s.accessWritable(w, cfg) {
		return
	}
	sessionID := accessQueryInt64(r, "session")
	companyID := accessQueryInt64(r, "company")
	if sessionID <= 0 {
		writeErr(w, http.StatusBadRequest, "session is required")
		return
	}
	session, ok := s.visibleSession(w, r, cfg, sessionID)
	if !ok {
		return
	}
	if companyID > 0 && companyID != session.CompanyID {
		writeErr(w, http.StatusUnprocessableEntity, "company does not match the session")
		return
	}
	if r.ContentLength > postex.MaxArtifactBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "artifact is too large")
		return
	}
	svc, _, err := s.accessPlane()
	if err != nil || svc.Artifacts == nil {
		writeErr(w, http.StatusServiceUnavailable, "artifact store is not configured")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if kind == "" {
		kind = "upload"
	}
	filename := strings.TrimSpace(r.URL.Query().Get("filename"))
	if filename == "" {
		filename = "upload.bin"
	}
	contentType := strings.TrimSpace(r.Header.Get("Content-Type"))
	artifact, err := svc.Artifacts.Put(r.Context(), session.CompanyID, session.ID, kind, filename, contentType,
		io.LimitReader(r.Body, postex.MaxArtifactBytes+1))
	if err != nil {
		writeAccessError(w, err)
		return
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID:       &artifact.CompanyID,
		PostexSessionID: &artifact.SessionID,
		Action:          "access.artifact.uploaded",
		Target:          filename,
		After: map[string]any{
			"artifact_id": artifact.ID,
			"sha256":      artifact.SHA256,
			"size_bytes":  artifact.SizeBytes,
			"kind":        artifact.Kind,
		},
	})
	writeJSON(w, http.StatusCreated, artifact)
}

// GET /api/access/artifacts/{id}
func (s *Server) getAccessArtifact(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid artifact id")
		return
	}
	artifact, err := s.accessDB().GetPostexArtifact(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	if _, ok := s.visibleSession(w, r, cfg, artifact.SessionID); !ok {
		return
	}
	writeJSON(w, http.StatusOK, artifact)
}

// GET /api/access/artifacts/{id}/download
func (s *Server) downloadAccessArtifact(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid artifact id")
		return
	}
	artifact, err := s.accessDB().GetPostexArtifact(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	session, ok := s.visibleSession(w, r, cfg, artifact.SessionID)
	if !ok {
		return
	}
	if session.Kind == "c2" && !s.accessCanC2Operate(r) {
		writeErr(w, http.StatusForbidden, "C2Operate is required")
		return
	}
	svc, _, err := s.accessPlane()
	if err != nil || svc.Artifacts == nil {
		writeErr(w, http.StatusServiceUnavailable, "artifact store is not configured")
		return
	}
	f, err := svc.Artifacts.Open(r.Context(), artifact)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	defer f.Close()
	filename := artifact.Filename
	if filename == "" {
		filename = fmt.Sprintf("artifact-%d.bin", artifact.ID)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(filename, `"`, "")+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.FormatInt(artifact.SizeBytes, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

// GET /api/access/sessions/{id}/artifacts
func (s *Server) listAccessSessionArtifacts(w http.ResponseWriter, r *http.Request) {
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
	items, err := s.accessDB().ListPostexArtifacts(r.Context(), id, accessQueryInt(r, "limit", 50))
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": items, "count": len(items)})
}

type accessFindingBody struct {
	FindingID int64  `json:"finding_id"`
	Role      string `json:"role"`
	Note      string `json:"note"`
	Position  int    `json:"position"`
}

// POST /api/access/actions/{id}/findings
func (s *Server) linkAccessActionFinding(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) || !s.accessWritable(w, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid action id")
		return
	}
	var in accessFindingBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	action, ok := s.accessActionVisible(w, r, cfg, id)
	if !ok {
		return
	}
	if in.Role == "" {
		in.Role = "supporting"
	}
	if err := s.accessDB().LinkPostexActionFinding(r.Context(), id, in.FindingID, in.Role, in.Note, in.Position); err != nil {
		writeAccessError(w, err)
		return
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID:       &action.CompanyID,
		AssetID:         &action.AssetID,
		PostexSessionID: &action.SessionID,
		PostexActionID:  &action.ID,
		Action:          "access.action.finding_linked",
		Target:          action.TargetHost,
		After:           map[string]any{"finding_id": in.FindingID, "role": in.Role},
		NetworkPath:     action.NetworkPath,
		RiskTier:        action.RiskTier,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// DELETE /api/access/actions/{id}/findings/{findingId}
func (s *Server) unlinkAccessActionFinding(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) || !s.accessWritable(w, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid action id")
		return
	}
	findingID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("findingId")), 10, 64)
	if err != nil || findingID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid finding id")
		return
	}
	if _, ok := s.accessActionVisible(w, r, cfg, id); !ok {
		return
	}
	if err := s.accessDB().UnlinkPostexActionFinding(r.Context(), id, findingID); err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// GET /api/access/actions/{id}/findings
func (s *Server) listAccessActionFindings(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid action id")
		return
	}
	if _, ok := s.accessActionVisible(w, r, cfg, id); !ok {
		return
	}
	items, err := s.accessDB().ListPostexActionFindings(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"findings": items, "count": len(items)})
}

// GET /api/access/events is a DB-backed SSE stream. Unlike an in-process
// broadcaster it converges across panel instances: every instance tails the
// same audit_events sequence.
func (s *Server) accessEvents(w http.ResponseWriter, r *http.Request) {
	tok := extractToken(r)
	if !s.requireStreamAccess(w, tok, perm.View) {
		return
	}
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	_, _ = io.WriteString(w, "retry: 3000\n\n")
	flusher.Flush()

	after, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("after")), 10, 64)
	company := accessQueryInt64(r, "company")
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	keepAlive := time.NewTicker(15 * time.Second)
	defer keepAlive.Stop()
	for {
		if !s.streamAllowed(tok, perm.View) {
			return
		}
		events, next, err := s.accessDB().ListAccessEvents(r.Context(), after, company, 100)
		if err == nil {
			if len(events) > 0 && !s.streamAllowed(tok, perm.View) {
				return
			}
			for _, event := range events {
				raw, _ := json.Marshal(event)
				_, _ = fmt.Fprintf(w, "id: %d\nevent: access\ndata: %s\n\n", event.ID, raw)
			}
			if next > after {
				after = next
			}
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		case <-keepAlive.C:
			if !s.streamAllowed(tok, perm.View) {
				return
			}
			_, _ = io.WriteString(w, ": keep-alive\n\n")
			flusher.Flush()
		}
	}
}
