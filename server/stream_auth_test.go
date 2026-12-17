package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

var streamAuthTestSeq atomic.Int64

func newStreamAuthTestUser(t *testing.T, s *Server, role string) (*db.User, string, string) {
	t.Helper()
	pg := s.m.pg
	suffix := fmt.Sprintf("%d-%d", time.Now().UnixNano(), streamAuthTestSeq.Add(1))
	user, err := pg.CreateUser(db.NewUser{
		Username: fmt.Sprintf("stream-auth-%s-%s", role, suffix),
		Role:     role,
	})
	if err != nil {
		t.Fatal(err)
	}
	expiresAt := time.Now().Add(time.Hour)
	sessionID := fmt.Sprintf("stream-auth-%s-%s", role, suffix)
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
	return user, token, sessionID
}

func startLogStream(t *testing.T, s *Server, token string) <-chan struct{} {
	t.Helper()
	_, cursor := logSink.recent(0, 1)
	ready := make(chan struct{})
	var once sync.Once
	w := &flushNotify{
		ResponseWriter: httptest.NewRecorder(),
		notify: func() {
			once.Do(func() { close(ready) })
		},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.streamLogs(w, requestWithToken("GET", fmt.Sprintf("/api/logs/stream?since=%d", cursor), token))
	}()
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Fatal("log stream did not start")
	}
	return done
}

func waitLogStreamClosed(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("log stream stayed open after access was lost")
	}
}

func TestStreamLogsRevalidatesAccess(t *testing.T) {
	h := newScanAPIHarness(t)
	pg := h.s.m.pg

	_, operatorToken, _ := newStreamAuthTestUser(t, h.s, db.UserRoleOperator)
	rec := httptest.NewRecorder()
	h.s.streamLogs(rec, requestWithToken("GET", "/api/logs/stream", operatorToken))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator stream = %d %s, want 403", rec.Code, rec.Body.String())
	}

	_, revokedToken, revokedSession := newStreamAuthTestUser(t, h.s, db.UserRoleAdmin)
	if _, err := pg.RevokeSession(revokedSession); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	h.s.streamLogs(rec, requestWithToken("GET", "/api/logs/stream", revokedToken))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked stream = %d %s, want 401", rec.Code, rec.Body.String())
	}

	admin, adminToken, _ := newStreamAuthTestUser(t, h.s, db.UserRoleAdmin)
	done := startLogStream(t, h.s, adminToken)
	if _, err := pg.SetUserRole(admin.ID, db.UserRoleOperator); err != nil {
		t.Fatal(err)
	}
	logSink.add(LogLine{Text: "stream role revalidation"})
	waitLogStreamClosed(t, done)

	_, secondToken, secondSession := newStreamAuthTestUser(t, h.s, db.UserRoleAdmin)
	done = startLogStream(t, h.s, secondToken)
	if ok, err := pg.RevokeSession(secondSession); err != nil || !ok {
		t.Fatalf("revoke session: ok=%v err=%v", ok, err)
	}
	logSink.add(LogLine{Text: "stream session revalidation"})
	waitLogStreamClosed(t, done)
}
