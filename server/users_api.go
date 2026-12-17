package server

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/server/perm"
	"golang.org/x/crypto/bcrypt"
)

// writeErrCode is writeErr with a machine-readable code, for flows where the
// frontend must tell two 403s apart (password_change_required).
func writeErrCode(w http.ResponseWriter, status int, msg, code string) {
	writeJSON(w, status, map[string]any{"error": msg, "code": code})
}

func temporaryPassword() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashPassword(pw string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(hash), err
}

func updatedPermissions(role string) []string {
	return perm.ForRole(role).List()
}

type sessionWithCurrent struct {
	db.UserSession
	Current bool `json:"current"`
}

func parseAuditTime(raw string) (time.Time, error) {
	return time.Parse(time.RFC3339, raw)
}

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

func optionalEmail(raw *string) *string {
	if raw == nil {
		return nil
	}
	v := strings.TrimSpace(*raw)
	if v == "" {
		return nil
	}
	return &v
}

func (s *Server) auditUserChange(r *http.Request, action, target string, before, after any) {
	p := s.requestPrincipal(r)
	if p == nil || p.User == nil || s.m == nil || s.m.pg == nil {
		return
	}
	_ = s.m.pg.RecordUserAudit(&p.User.ID, p.User.Username, action, target, before, after, clientIP(r, s.trustedProxies))
}

// GET /api/admin/users?query=&role=&status=&limit=&cursor=
func (s *Server) adminListUsers(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	q := r.URL.Query()
	cursor, _ := strconv.ParseInt(q.Get("cursor"), 10, 64)
	filter := db.UserListFilter{
		Query:  q.Get("query"),
		Role:   q.Get("role"),
		Status: q.Get("status"),
		Limit:  atoiDefault(q.Get("limit"), 50),
		Cursor: cursor,
	}
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	if filter.Limit > 200 {
		filter.Limit = 200
	}
	users, err := pg.ListUsers(filter)
	if errors.Is(err, db.ErrUserInvalid) {
		writeErr(w, 400, err.Error())
		return
	}
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	var next int64
	if len(users) == filter.Limit {
		next = users[len(users)-1].ID
	}
	writeJSON(w, 200, map[string]any{"users": users, "next_cursor": next})
}

// GET /api/admin/users/{id}
func (s *Server) adminGetUser(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	active, err := pg.CountActiveSessions(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	identities, err := pg.ListUserIdentities(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	payload := map[string]any{"user": user, "active_sessions": active, "identities": identities}
	if s.microsoftOIDC != nil {
		payload["microsoft_provider_id"] = s.microsoftOIDC.providerID()
	}
	writeJSON(w, 200, payload)
}

// POST /api/admin/users
func (s *Server) adminCreateUser(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Username    string  `json:"username"`
		DisplayName string  `json:"display_name"`
		Email       *string `json:"email"`
		Role        string  `json:"role"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "Invalid request format")
		return
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = db.UserRoleOperator
	}
	pw, err := temporaryPassword()
	if err != nil {
		writeErr(w, 500, "temporary password generation failed")
		return
	}
	hash, err := hashPassword(pw)
	if err != nil {
		writeErr(w, 500, "Password encryption failed")
		return
	}
	p := s.requestPrincipal(r)
	var createdBy *int64
	if p != nil && p.User != nil {
		createdBy = &p.User.ID
	}
	user, err := pg.CreateUser(db.NewUser{
		Username:           req.Username,
		DisplayName:        strings.TrimSpace(req.DisplayName),
		Email:              optionalEmail(req.Email),
		PasswordHash:       hash,
		Role:               role,
		MustChangePassword: true,
		CreatedBy:          createdBy,
	})
	if errors.Is(err, db.ErrUsernameTaken) {
		writeErr(w, 409, err.Error())
		return
	}
	if errors.Is(err, db.ErrUserInvalid) {
		writeErr(w, 400, err.Error())
		return
	}
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	s.auditUserChange(r, "user.create", user.Username, nil, map[string]any{"role": user.Role})
	writeJSON(w, 201, map[string]any{
		"user": user, "temporary_password": pw, "must_change_password": true,
	})
}

// PATCH /api/admin/users/{id}
func (s *Server) adminUpdateUser(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	var req struct {
		DisplayName *string `json:"display_name"`
		Email       *string `json:"email"`
		Role        *string `json:"role"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "Invalid request format")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	before := map[string]any{"display_name": user.DisplayName, "email": user.Email, "role": user.Role}
	if req.Role != nil {
		role := strings.TrimSpace(*req.Role)
		if p := s.requestPrincipal(r); p != nil && p.User != nil && p.User.ID == id && role != user.Role {
			writeErr(w, 409, "you cannot change your own role")
			return
		}
		if _, err := pg.SetUserRole(id, role); err != nil {
			switch {
			case errors.Is(err, db.ErrUserInvalid):
				writeErr(w, 400, err.Error())
			case errors.Is(err, db.ErrLastAdmin), errors.Is(err, db.ErrBreakGlassAdmin):
				writeErr(w, 409, err.Error())
			default:
				writeErr(w, 503, errDataSourceUnavailable)
			}
			return
		}
	}
	displayName := user.DisplayName
	if req.DisplayName != nil {
		displayName = strings.TrimSpace(*req.DisplayName)
	}
	email := user.Email
	if req.Email != nil {
		email = optionalEmail(req.Email)
	}
	if _, err := pg.UpdateUserProfile(id, displayName, email); err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	updated, err := pg.GetUserByID(id)
	if err != nil || updated == nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	after := map[string]any{"display_name": updated.DisplayName, "email": updated.Email, "role": updated.Role}
	s.auditUserChange(r, "user.update", updated.Username, before, after)
	if before["role"] != after["role"] {
		s.auditUserChange(r, "user.role_change", updated.Username, before["role"], after["role"])
	}
	writeJSON(w, 200, map[string]any{"user": updated})
}

// POST /api/admin/users/{id}/disable
func (s *Server) adminDisableUser(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	if p := s.requestPrincipal(r); p != nil && p.User != nil && p.User.ID == id {
		writeErr(w, 409, "you cannot disable your own account")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	okDisable, err := pg.DisableUser(id)
	if err != nil {
		if errors.Is(err, db.ErrLastAdmin) || errors.Is(err, db.ErrLastBreakGlass) {
			writeErr(w, 409, err.Error())
			return
		}
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if !okDisable {
		writeErr(w, 404, "user not found")
		return
	}
	s.auditUserChange(r, "user.disable", user.Username, nil, nil)
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/admin/users/{id}/enable
func (s *Server) adminEnableUser(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	okEnable, err := pg.EnableUser(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if !okEnable {
		writeErr(w, 404, "user not found")
		return
	}
	s.auditUserChange(r, "user.enable", user.Username, nil, nil)
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/admin/users/{id}/reset-password
func (s *Server) adminResetUserPassword(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	pw, err := temporaryPassword()
	if err != nil {
		writeErr(w, 500, "temporary password generation failed")
		return
	}
	hash, err := hashPassword(pw)
	if err != nil {
		writeErr(w, 500, "Password encryption failed")
		return
	}
	okReset, err := pg.ResetUserPassword(id, hash, true)
	if errors.Is(err, db.ErrUserInvalid) {
		writeErr(w, 400, err.Error())
		return
	}
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if !okReset {
		writeErr(w, 404, "user not found")
		return
	}
	s.auditUserChange(r, "user.reset_password", user.Username, nil, nil)
	writeJSON(w, 200, map[string]any{"temporary_password": pw, "must_change_password": true})
}

// GET /api/admin/users/{id}/sessions
func (s *Server) adminListUserSessions(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	sessions, err := pg.ListUserSessions(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	writeJSON(w, 200, map[string]any{"sessions": sessions})
}

// DELETE /api/admin/users/{id}/sessions/{sid}
func (s *Server) adminRevokeUserSession(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	sid := strings.TrimSpace(r.PathValue("sid"))
	if sid == "" {
		writeErr(w, 400, "bad session id")
		return
	}
	revoked, err := pg.RevokeUserSession(id, sid)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if !revoked {
		writeErr(w, 404, "session not found")
		return
	}
	s.auditUserChange(r, "user.session_revoke", user.Username, nil, map[string]any{"session_id": sid})
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/admin/users/{id}/sessions/revoke-all
func (s *Server) adminRevokeUserSessions(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	n, err := pg.RevokeUserSessions(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	s.auditUserChange(r, "user.sessions_revoke_all", user.Username, nil, map[string]any{"revoked": n})
	writeJSON(w, 200, map[string]any{"revoked": n})
}

// POST /api/admin/users/{id}/identities
func (s *Server) adminLinkUserIdentity(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	var req struct {
		ProviderID string `json:"provider_id"`
		Subject    string `json:"subject"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "Invalid request format")
		return
	}
	providerID := strings.TrimSpace(req.ProviderID)
	subject := strings.TrimSpace(req.Subject)
	if providerID == "" || subject == "" {
		writeErr(w, 400, "provider_id and subject are required")
		return
	}
	if len(providerID) > 256 || len(subject) > 256 {
		writeErr(w, 400, "provider_id and subject must be 256 characters or fewer")
		return
	}
	if strings.ContainsAny(providerID, "\r\n\x00") || strings.ContainsAny(subject, "\r\n\x00") {
		writeErr(w, 400, "provider_id and subject contain invalid characters")
		return
	}
	if err := pg.LinkIdentity(id, providerID, subject); errors.Is(err, db.ErrIdentityLinked) {
		writeErr(w, 409, "this identity is already linked")
		return
	} else if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	identities, err := pg.ListUserIdentities(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	s.auditUserChange(r, "user.identity_link", user.Username, nil, map[string]any{
		"provider_id": providerID,
		"subject":     subject,
	})
	writeJSON(w, 201, map[string]any{"identities": identities})
}

// DELETE /api/admin/users/{id}/identities/{iid}
func (s *Server) adminUnlinkUserIdentity(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	identityID, ok := pathID(r, "iid")
	if !ok {
		writeErr(w, 400, "bad identity id")
		return
	}
	user, err := pg.GetUserByID(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if user == nil {
		writeErr(w, 404, "user not found")
		return
	}
	identities, err := pg.ListUserIdentities(id)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	var removed *db.UserIdentity
	for i := range identities {
		if identities[i].ID == identityID {
			removed = &identities[i]
			break
		}
	}
	if removed == nil {
		writeErr(w, 404, "identity not found")
		return
	}
	okUnlink, err := pg.UnlinkIdentity(id, identityID)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if !okUnlink {
		writeErr(w, 404, "identity not found")
		return
	}
	s.auditUserChange(r, "user.identity_unlink", user.Username, map[string]any{
		"provider_id": removed.ProviderID,
		"subject":     removed.Subject,
	}, nil)
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/admin/audit?scope=&query=&action=&actor=&target=&before=&cursor=&limit=
//
// scope=user returns account changes only. An empty scope keeps the legacy
// mixed auth/user stream for the per-user activity panel.
func (s *Server) adminUserAudit(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	filter, limit, err := parseUserAuditFilter(r, 100)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	events, err := pg.ListUserAudit(filter)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	var nextCursor int64
	if len(events) == limit {
		nextCursor = events[len(events)-1].ID
	}
	writeJSON(w, 200, map[string]any{"events": events, "next_cursor": nextCursor})
}

// GET /api/admin/auth-audit?query=&ip=&result=&since=&before=&cursor=&limit=
//
// result is one of success, failure, logout, password or all. The summary
// counts ignore the event-type filter so the header stays stable while an
// operator narrows the list.
func (s *Server) adminAuthAudit(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	filter, limit, err := parseAuthAuditFilter(r, 50)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}

	events, err := pg.ListUserAudit(filter)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	summary, err := pg.SummarizeAuthAudit(filter)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	var nextCursor int64
	if len(events) == limit {
		nextCursor = events[len(events)-1].ID
	}
	writeJSON(w, 200, map[string]any{
		"events":      events,
		"summary":     summary,
		"next_cursor": nextCursor,
	})
}

// PATCH /api/auth/me
func (s *Server) authUpdateMe(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p := s.requestPrincipal(r)
	if p == nil || p.User == nil {
		writeErr(w, 401, "Unauthorized")
		return
	}
	var req struct {
		DisplayName *string `json:"display_name"`
		Email       *string `json:"email"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "Invalid request format")
		return
	}
	displayName := p.User.DisplayName
	if req.DisplayName != nil {
		displayName = strings.TrimSpace(*req.DisplayName)
	}
	email := p.User.Email
	if req.Email != nil {
		email = optionalEmail(req.Email)
	}
	before := map[string]any{
		"display_name": p.User.DisplayName,
		"email":        p.User.Email,
	}
	if _, err := pg.UpdateUserProfile(p.User.ID, displayName, email); err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	updated, err := pg.GetUserByID(p.User.ID)
	if err != nil || updated == nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	after := map[string]any{
		"display_name": updated.DisplayName,
		"email":        updated.Email,
	}
	s.auditUserChange(r, "user.profile_update", p.User.Username, before, after)
	writeJSON(w, 200, map[string]any{"user": updated, "permissions": updatedPermissions(updated.Role)})
}

// GET /api/auth/sessions
func (s *Server) authListSessions(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p := s.requestPrincipal(r)
	if p == nil || p.User == nil {
		writeErr(w, 401, "Unauthorized")
		return
	}
	sessions, err := pg.ListUserSessions(p.User.ID)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	out := make([]sessionWithCurrent, 0, len(sessions))
	for _, session := range sessions {
		current := p.Session != nil && session.ID == p.Session.ID
		out = append(out, sessionWithCurrent{UserSession: session, Current: current})
	}
	writeJSON(w, 200, map[string]any{"sessions": out})
}

// DELETE /api/auth/sessions/{id}
func (s *Server) authRevokeSession(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p := s.requestPrincipal(r)
	if p == nil || p.User == nil {
		writeErr(w, 401, "Unauthorized")
		return
	}
	sid := strings.TrimSpace(r.PathValue("id"))
	if sid == "" {
		writeErr(w, 400, "bad session id")
		return
	}
	revoked, err := pg.RevokeUserSession(p.User.ID, sid)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	if !revoked {
		writeErr(w, 404, "session not found")
		return
	}
	s.auditUserChange(r, "user.session_revoke", p.User.Username, nil, map[string]any{"session_id": sid})
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/auth/sessions/revoke-others
func (s *Server) authRevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p := s.requestPrincipal(r)
	if p == nil || p.User == nil || p.Session == nil {
		writeErr(w, 401, "Unauthorized")
		return
	}
	n, err := pg.RevokeOtherUserSessions(p.User.ID, p.Session.ID)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	s.auditUserChange(r, "user.sessions_revoke_others", p.User.Username, nil, map[string]any{"revoked": n})
	writeJSON(w, 200, map[string]any{"revoked": n})
}

// POST /api/auth/sessions/revoke-all
func (s *Server) authRevokeAllSessions(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p := s.requestPrincipal(r)
	if p == nil || p.User == nil {
		writeErr(w, 401, "Unauthorized")
		return
	}
	n, err := pg.RevokeUserSessions(p.User.ID)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	s.auditUserChange(r, "user.sessions_revoke_all", p.User.Username, nil, map[string]any{"revoked": n})
	writeJSON(w, 200, map[string]any{"revoked": n})
}
