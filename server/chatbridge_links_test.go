package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/chatbridge"
	"github.com/LCUstiEcho/suncrow/db"
)

var chatBridgeLinkTestSeq atomic.Int64

func newChatBridgeLinkTestUser(t *testing.T, s *Server, role string) (*db.User, string) {
	t.Helper()
	pg := s.m.pg
	suffix := fmt.Sprintf("%d-%d", time.Now().UnixNano(), chatBridgeLinkTestSeq.Add(1))
	user, err := pg.CreateUser(db.NewUser{
		Username: fmt.Sprintf("link-api-%s-%s", role, suffix),
		Role:     role,
	})
	if err != nil {
		t.Fatal(err)
	}
	expiresAt := time.Now().Add(time.Hour)
	sessionID := fmt.Sprintf("link-api-%s-%s", role, suffix)
	if _, err := pg.CreateSession(sessionID, user.ID, expiresAt, "test", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	token, err := signUserJWT(s.jwtKey, user.ID, sessionID, expiresAt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pg.Exec(`DELETE FROM user_sessions WHERE user_id=$1`, user.ID)
		_, _ = pg.Exec(`DELETE FROM users WHERE id=$1`, user.ID)
	})
	return user, token
}

func TestChatBridgeLinksAPI(t *testing.T) {
	h := newScanAPIHarness(t)
	pg := h.s.m.pg
	ctx := context.Background()
	kind := chatbridge.KindTelegram
	if b, err := pg.ChatBridgeByKind(ctx, kind); err == nil && b != nil {
		t.Skip("a telegram bridge is already configured in this test database; not touching it")
	}
	if _, err := pg.SaveChatBridge(ctx, &db.ChatBridge{
		Kind: kind, Enabled: false, AllowedUsers: []string{"7", "8"},
	}, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pg.Exec(`DELETE FROM chat_bridge_user_links WHERE kind=$1`, kind)
		_, _ = pg.Exec(`DELETE FROM chat_bridges WHERE kind=$1`, kind)
	})

	admin, adminToken := newChatBridgeLinkTestUser(t, h.s, db.UserRoleAdmin)
	operator, operatorToken := newChatBridgeLinkTestUser(t, h.s, db.UserRoleOperator)
	disabled := newBridgeApprover(t, pg, db.UserRoleOperator, true)

	if rec, _ := h.do(http.MethodGet, "/api/chat-bridges/"+kind+"/links", operatorToken, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("operator list links = %d %s, want 403", rec.Code, rec.Body.String())
	}

	rec, _ := h.do(http.MethodGet, "/api/chat-bridges/"+kind+"/links", adminToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin list links = %d %s", rec.Code, rec.Body.String())
	}
	var initial []chatBridgeLinkDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatal(err)
	}
	if len(initial) != 2 || initial[0].ChatUserID != "7" || initial[0].InAllowlist != true || initial[0].UserID != nil ||
		initial[1].ChatUserID != "8" || initial[1].InAllowlist != true || initial[1].UserID != nil {
		t.Fatalf("initial links = %+v", initial)
	}

	rec, _ = h.do(http.MethodPut, "/api/chat-bridges/"+kind+"/links/7", adminToken, map[string]any{"user_id": operator.ID})
	if rec.Code != http.StatusOK {
		t.Fatalf("link operator = %d %s", rec.Code, rec.Body.String())
	}
	var linked chatBridgeLinkDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &linked); err != nil {
		t.Fatal(err)
	}
	if linked.ChatUserID != "7" || !linked.InAllowlist || linked.UserID == nil || *linked.UserID != operator.ID ||
		linked.Username != operator.Username || linked.Role != db.UserRoleOperator || !linked.CanApprove ||
		linked.LinkedBy == nil || *linked.LinkedBy != admin.ID {
		t.Fatalf("linked view = %+v", linked)
	}

	rec, _ = h.do(http.MethodPut, "/api/chat-bridges/"+kind+"/links/8", adminToken, map[string]any{"user_id": disabled.ID})
	if rec.Code != http.StatusConflict {
		t.Fatalf("link disabled user = %d %s, want 409", rec.Code, rec.Body.String())
	}
	rec, _ = h.do(http.MethodPut, "/api/chat-bridges/"+kind+"/links/8", adminToken, map[string]any{"user_id": int64(1<<60 - 1)})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("link missing user = %d %s, want 404", rec.Code, rec.Body.String())
	}

	// A stale mapping still appears so an administrator can remove it.
	rec, _ = h.do(http.MethodPut, "/api/chat-bridges/"+kind+"/links/9", adminToken, map[string]any{"user_id": admin.ID})
	if rec.Code != http.StatusOK {
		t.Fatalf("link stale chat user = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = h.do(http.MethodGet, "/api/chat-bridges/"+kind+"/links", adminToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list with stale link = %d %s", rec.Code, rec.Body.String())
	}
	var withStale []chatBridgeLinkDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &withStale); err != nil {
		t.Fatal(err)
	}
	if len(withStale) != 3 || withStale[2].ChatUserID != "9" || withStale[2].InAllowlist ||
		withStale[2].UserID == nil || *withStale[2].UserID != admin.ID || !withStale[2].CanApprove {
		t.Fatalf("links with stale entry = %+v", withStale)
	}

	rec, _ = h.do(http.MethodDelete, "/api/chat-bridges/"+kind+"/links/9", adminToken, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unlink = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = h.do(http.MethodDelete, "/api/chat-bridges/"+kind+"/links/9", adminToken, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unlink missing = %d %s, want 404", rec.Code, rec.Body.String())
	}
}
