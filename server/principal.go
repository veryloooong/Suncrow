package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

const sessionTouchInterval = 5 * time.Minute

// Principal is the authenticated user and service-side session behind one
// request. Role permissions are resolved from User.Role, never from the JWT.
type Principal struct {
	User    *db.User
	Session *db.UserSession
}

// Permissions resolves the role from the database user, never from the JWT.
func (p *Principal) Permissions() perm.Perm {
	if p == nil || p.User == nil {
		return 0
	}
	return perm.ForRole(p.User.Role)
}

type principalContextKey struct{}

// withPrincipal returns a request whose context carries p.
func withPrincipal(r *http.Request, p *Principal) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), principalContextKey{}, p))
}

// principalFromContext returns the identity injected by requireAuth, or nil
// for public routes.
func principalFromContext(r *http.Request) *Principal {
	p, _ := r.Context().Value(principalContextKey{}).(*Principal)
	return p
}

// requestPrincipal prefers the identity requireAuth already resolved and
// falls back to resolving the bearer token again. The fallback keeps direct
// handler tests working; production requests always have a context principal.
func (s *Server) requestPrincipal(r *http.Request) *Principal {
	if p := principalFromContext(r); p != nil {
		return p
	}
	return s.principal(r)
}

func (s *Server) principalFromClaims(claims *sessionClaims) (*Principal, error) {
	if s.m == nil || s.m.pg == nil || claims == nil || claims.ID == "" {
		return nil, errors.New("no session store")
	}
	userID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || userID <= 0 {
		return nil, fmt.Errorf("invalid subject %q", claims.Subject)
	}
	session, err := s.m.pg.GetSession(claims.ID)
	if err != nil {
		return nil, err
	}
	if session == nil || session.UserID != userID || !session.Active(time.Now()) {
		return nil, errors.New("session is not active")
	}
	user, err := s.m.pg.GetUserByID(userID)
	if err != nil {
		return nil, err
	}
	if user == nil || user.DisabledAt != nil {
		return nil, errors.New("user is disabled or missing")
	}
	// Keep last_seen_at useful for the active-session UI without writing on
	// every request. Failures are best effort and must not break the request.
	if session.LastSeenAt.IsZero() || time.Since(session.LastSeenAt) >= sessionTouchInterval {
		if ok, err := s.m.pg.TouchSession(session.ID); err == nil && ok {
			session.LastSeenAt = time.Now()
		}
	}
	return &Principal{User: user, Session: session}, nil
}

// authenticate resolves a bearer token to a principal. Legacy signature-only
// tokens are accepted only under server.TestMain; production requires the
// server-side session referenced by jti.
func (s *Server) authenticate(tokenStr string) (*Principal, error) {
	claims, ok := parseSessionJWT(tokenStr, s.jwtKey)
	if !ok {
		return nil, errors.New("invalid token")
	}
	if claims.Legacy {
		if !allowLegacyTestJWTs || s.pwdState.Load() == pwdUnreadable || !verifyJWT(tokenStr, s.jwtKey, s.pwdVersion.Load()) {
			return nil, errors.New("legacy token is not accepted")
		}
		return &Principal{User: &db.User{Username: claims.Subject, Role: "admin"}}, nil
	}
	return s.principalFromClaims(claims)
}

// principal returns the authenticated request identity, or nil when the
// bearer token is absent, invalid, revoked, expired or belongs to a disabled
// user.
func (s *Server) principal(r *http.Request) *Principal {
	p, err := s.authenticate(extractToken(r))
	if err != nil {
		return nil
	}
	return p
}

// streamPrincipal revalidates a long-lived connection against the database:
// the session must still be active, the user enabled, and the role must still
// contain the route's capability. It returns the HTTP status to use when the
// check fails (401 for an invalid session, 403 for lost permission).
func (s *Server) streamPrincipal(token string, need perm.Perm) (*Principal, int) {
	p, err := s.authenticate(token)
	if err != nil || p == nil {
		return nil, http.StatusUnauthorized
	}
	if !p.Permissions().Has(need) {
		return nil, http.StatusForbidden
	}
	if need != perm.Self && p.User != nil && p.User.MustChangePassword {
		return nil, http.StatusForbidden
	}
	return p, http.StatusOK
}

// streamAllowed is the heartbeat check used once an SSE response has started.
func (s *Server) streamAllowed(token string, need perm.Perm) bool {
	p, _ := s.streamPrincipal(token, need)
	return p != nil
}

// requireStreamAccess runs the same database-backed checks before the first
// SSE event and writes the appropriate HTTP error.
func (s *Server) requireStreamAccess(w http.ResponseWriter, token string, need perm.Perm) bool {
	p, status := s.streamPrincipal(token, need)
	if p != nil {
		return true
	}
	if status == http.StatusForbidden {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return false
	}
	writeErr(w, http.StatusUnauthorized, "token is invalid or expired")
	return false
}
