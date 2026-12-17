package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/chatbridge"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

// chatBridgeLinkDTO is one row of the chat bridge approval-identity mapping.
// It includes entries that are linked but no longer in allowed_users so an
// administrator can see and remove stale mappings.
type chatBridgeLinkDTO struct {
	ChatUserID   string     `json:"chat_user_id"`
	InAllowlist  bool       `json:"in_allowlist"`
	UserID       *int64     `json:"user_id,omitempty"`
	Username     string     `json:"username,omitempty"`
	DisplayName  string     `json:"display_name,omitempty"`
	Role         string     `json:"role,omitempty"`
	UserDisabled bool       `json:"user_disabled,omitempty"`
	CanApprove   bool       `json:"can_approve"`
	LinkedBy     *int64     `json:"linked_by,omitempty"`
	CreatedAt    *time.Time `json:"created_at,omitempty"`
}

func chatBridgeLinkView(chatUserID string, inAllowlist bool, link *db.ChatBridgeUserLink) chatBridgeLinkDTO {
	out := chatBridgeLinkDTO{
		ChatUserID:  chatUserID,
		InAllowlist: inAllowlist,
	}
	if link == nil {
		return out
	}
	userID := link.UserID
	created := link.CreatedAt
	out.UserID = &userID
	out.Username = link.Username
	out.DisplayName = link.DisplayName
	out.Role = link.Role
	out.UserDisabled = link.UserDisabled
	out.CanApprove = !link.UserDisabled && perm.ForRole(link.Role).Has(perm.ApproveTask)
	out.LinkedBy = link.LinkedBy
	out.CreatedAt = &created
	return out
}

// chatBridgeLinksList returns the current allowlist plus any stale links.
func (s *Server) chatBridgeLinksList(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	tr, ok := chatBridgeKind(w, r)
	if !ok {
		return
	}
	kind := tr.Kind()
	b, err := pg.ChatBridgeByKind(r.Context(), kind)
	if err != nil && !errors.Is(err, db.ErrChatBridgeNotFound) {
		writeErr(w, 500, err.Error())
		return
	}
	allowed := []string{}
	if b != nil {
		allowed = b.AllowedUsers
	}
	links, err := pg.ListChatBridgeUserLinks(r.Context(), kind)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	byChatUser := make(map[string]*db.ChatBridgeUserLink, len(links))
	for i := range links {
		link := links[i]
		byChatUser[link.ChatUserID] = &link
	}
	seen := make(map[string]bool, len(allowed))
	out := make([]chatBridgeLinkDTO, 0, len(allowed)+len(links))
	for _, chatUserID := range allowed {
		if seen[chatUserID] {
			continue
		}
		seen[chatUserID] = true
		out = append(out, chatBridgeLinkView(chatUserID, true, byChatUser[chatUserID]))
	}
	extra := make([]string, 0)
	for _, link := range links {
		if !seen[link.ChatUserID] {
			extra = append(extra, link.ChatUserID)
		}
	}
	sort.Strings(extra)
	for _, chatUserID := range extra {
		out = append(out, chatBridgeLinkView(chatUserID, false, byChatUser[chatUserID]))
	}
	writeJSON(w, 200, out)
}

// chatBridgeLinkSet binds a chat-platform sender to an enabled Suncrow user.
func (s *Server) chatBridgeLinkSet(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	tr, ok := chatBridgeKind(w, r)
	if !ok {
		return
	}
	chatUserID := strings.TrimSpace(r.PathValue("chat_user_id"))
	if chatUserID == "" {
		writeErr(w, 400, "chat_user_id is required")
		return
	}
	normalized, err := chatbridge.NormalizeAllowedUsers(tr, []string{chatUserID})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	chatUserID = normalized[0]
	var req struct {
		UserID int64 `json:"user_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeErr(w, 400, "request body is not valid JSON: "+err.Error())
		return
	}
	if req.UserID <= 0 {
		writeErr(w, 400, "user_id is required")
		return
	}
	target, err := pg.GetUserByID(req.UserID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if target == nil {
		writeErr(w, 404, "user not found")
		return
	}
	if target.DisabledAt != nil {
		writeErr(w, 409, "cannot link a disabled Suncrow user")
		return
	}
	var linkedBy *int64
	if p := s.requestPrincipal(r); p != nil && p.User != nil && p.User.ID > 0 {
		id := p.User.ID
		linkedBy = &id
	}
	link, err := pg.SetChatBridgeUserLink(r.Context(), tr.Kind(), chatUserID, target.ID, linkedBy)
	if err != nil {
		if errors.Is(err, db.ErrChatBridgeUserLinkInvalid) {
			writeErr(w, 400, err.Error())
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	s.auditUserChange(r, "chat_bridge.link", tr.Kind()+":"+chatUserID, nil, map[string]any{
		"user_id": target.ID, "username": target.Username,
	})
	inAllowlist := false
	if b, err := pg.ChatBridgeByKind(r.Context(), tr.Kind()); err == nil && b != nil {
		inAllowlist = slices.Contains(b.AllowedUsers, chatUserID)
	}
	writeJSON(w, 200, chatBridgeLinkView(chatUserID, inAllowlist, link))
}

// chatBridgeLinkDelete removes one approval-identity mapping. Removing a
// mapping never changes the bridge allowlist; the chat user can still use
// non-approval commands, but every approval button is refused.
func (s *Server) chatBridgeLinkDelete(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	tr, ok := chatBridgeKind(w, r)
	if !ok {
		return
	}
	chatUserID := strings.TrimSpace(r.PathValue("chat_user_id"))
	if chatUserID == "" {
		writeErr(w, 400, "chat_user_id is required")
		return
	}
	existing, err := pg.GetChatBridgeUserLink(r.Context(), tr.Kind(), chatUserID)
	if err != nil && !errors.Is(err, db.ErrChatBridgeUserLinkInvalid) {
		writeErr(w, 500, err.Error())
		return
	}
	if existing == nil {
		writeErr(w, 404, "chat bridge user link not found")
		return
	}
	if _, err := pg.DeleteChatBridgeUserLink(r.Context(), tr.Kind(), chatUserID); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.auditUserChange(r, "chat_bridge.unlink", tr.Kind()+":"+chatUserID, map[string]any{
		"user_id": existing.UserID, "username": existing.Username,
	}, nil)
	w.WriteHeader(http.StatusNoContent)
}
