package server

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

// The routes requireAuth serves without a session. They must be exactly the
// routes tagged perm.Public, and the list itself is an exact whitelist.
var wantPublicRoutes = []string{
	"GET /api/auth/status",
	"POST /api/auth/init",
	"POST /api/auth/login",
	"GET /api/auth/oidc/microsoft/start",
	"GET /api/auth/oidc/microsoft/callback",
	"POST /api/auth/sso/exchange",
	"GET /api/health",
	"GET /api/ready",
	"GET /api/proxy/agent/{channel}/{os}/{arch}",
	"GET /api/proxy/agent/install/{os}",
	"GET /api/scan-node/v1/install.sh",
	"POST /api/scan-node/v1/register",
	"POST /api/scan-node/v1/heartbeat",
	"POST /api/scan-node/v1/claim",
	"POST /api/scan-node/v1/work/{id}/heartbeat",
	"POST /api/scan-node/v1/work/{id}/result",
	"POST /api/scan-node/v1/work/{id}/artifact",
	"POST /api/scan-node/v1/commands/{id}/result",
	"GET /api/scan-node/v1/content/{id}",
	"GET /api/scan-node/v1/discovery-providers",
}

// Every API route is registered with exactly one capability, and the public
// ones are exactly the routes requireAuth exempts. perm.Authenticated no
// longer exists: production routes must name the capability they need.
func TestEveryRouteHasPermission(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	mux := s.apiRoutes()
	if len(mux.perms) < 250 {
		t.Fatalf("only %d routes recorded; the route table looks incomplete", len(mux.perms))
	}
	var public []string
	used := perm.Perm(0)
	for pattern, p := range mux.perms {
		if p == perm.Public {
			public = append(public, pattern)
			continue
		}
		if p == 0 || p&perm.Public != 0 || !oneCapability(p) {
			t.Errorf("%s: %v is not one capability", pattern, p)
		}
		used |= p
	}
	slices.Sort(public)
	want := slices.Clone(wantPublicRoutes)
	slices.Sort(want)
	if !slices.Equal(public, want) {
		t.Errorf("public routes = %v, want %v", public, want)
	}

	// requireAuth without a token: a route is served only if it is public.
	wildcard := regexp.MustCompile(`\{[^}]*\}`)
	h := s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	for pattern, p := range mux.perms {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Errorf("%s: pattern has no method", pattern)
			continue
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, wildcard.ReplaceAllString(path, "x"), nil))
		if exempt := rec.Code == 204; exempt != (p == perm.Public) {
			t.Errorf("%s: requireAuth exempt=%v, but permission is %v", pattern, exempt, p)
		}
	}
	required := perm.Self | perm.View | perm.Operate | perm.ApproveTask | perm.ApprovePolicy | perm.Workspace | perm.SystemAdmin | perm.UserAdmin | perm.C2Operate
	if !used.Has(required) {
		t.Errorf("production routes use %v, missing %v", used, required&^used)
	}
}

// oneCapability reports whether p is a single non-public capability.
func oneCapability(p perm.Perm) bool {
	for _, want := range []perm.Perm{perm.Self, perm.View, perm.Operate, perm.ApproveTask, perm.ApprovePolicy, perm.Workspace, perm.SystemAdmin, perm.UserAdmin, perm.C2Operate} {
		if p == want {
			return true
		}
	}
	return false
}

// No file in the package registers an API route without Server.handle. The
// only allowed direct calls are the one inside handle and the two root mux
// routes that split /api/ from the web UI: root.Handle("/api/", ...) and
// root.HandleFunc("/", ...). Any other root route, such as
// root.HandleFunc("GET /api/leak", ...), would skip requireAuth.
func TestNoRawRouteRegistration(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") {
				return true
			}
			recv, _ := sel.X.(*ast.Ident)
			switch {
			case name == "routes.go" && recv != nil && recv.Name == "mux":
			case name == "server.go" && recv != nil && recv.Name == "root" && rootRouteAllowed(sel.Sel.Name, call):
			default:
				t.Errorf("%s: raw %s call; register API routes with s.handle", fset.Position(call.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
}

// rootRouteAllowed reports whether a root mux call registers one of the two
// allowed patterns.
func rootRouteAllowed(method string, call *ast.CallExpr) bool {
	if len(call.Args) == 0 {
		return false
	}
	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	pattern, err := strconv.Unquote(lit.Value)
	if err != nil {
		return false
	}
	return (method == "Handle" && pattern == "/api/") || (method == "HandleFunc" && pattern == "/")
}

// The real handler answers 401 without a session for every authenticated
// route, so the permission check is part of the production chain.
func TestHandlerDeniesAuthenticatedRoutesWithoutSession(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	h := s.Handler()
	wildcard := regexp.MustCompile(`\{[^}]*\}`)
	for pattern, p := range s.apiRoutes().perms {
		if p == perm.Public {
			continue
		}
		method, path, _ := strings.Cut(pattern, " ")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, wildcard.ReplaceAllString(path, "x"), nil))
		if rec.Code != 401 {
			t.Errorf("%s without a session: status %d, want 401", pattern, rec.Code)
		}
	}
}

// The /api/auth prefix is no longer a blanket exemption. Only the exact
// sign-in routes are public; me, logout and change-password need a session.
func TestAuthRoutesAreNotImplicitlyPublic(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	mux := s.apiRoutes()
	for pattern, p := range mux.perms {
		if !strings.HasPrefix(strings.SplitN(pattern, " ", 2)[1], "/api/auth/") {
			continue
		}
		switch pattern {
		case "GET /api/auth/status", "POST /api/auth/init", "POST /api/auth/login",
			"GET /api/auth/oidc/microsoft/start", "GET /api/auth/oidc/microsoft/callback",
			"POST /api/auth/sso/exchange":
			if p != perm.Public {
				t.Errorf("%s: permission %v, want public", pattern, p)
			}
		default:
			if p == perm.Public {
				t.Errorf("%s: auth route is public; add it to sessionFreePaths deliberately", pattern)
			}
		}
	}

	h := s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	for _, path := range []string{"/api/auth/me", "/api/auth/logout", "/api/auth/change-password", "/api/auth/sessions", "/api/auth/anything"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, nil))
		if rec.Code != 401 {
			t.Errorf("%s without a token: status %d, want 401", path, rec.Code)
		}
	}
}

// Operator can run and approve inside a task, but cannot change global
// policy or system configuration. Admin holds every capability.
func TestRoleCapabilityMatrix(t *testing.T) {
	operator := perm.ForRole("operator")
	for _, allowed := range []perm.Perm{perm.Self, perm.View, perm.Operate, perm.ApproveTask, perm.Workspace} {
		if !operator.Has(allowed) {
			t.Errorf("operator lacks %v", allowed)
		}
	}
	for _, denied := range []perm.Perm{perm.ApprovePolicy, perm.SystemAdmin, perm.UserAdmin, perm.C2Operate} {
		if operator.Has(denied) {
			t.Errorf("operator unexpectedly has %v", denied)
		}
	}
	admin := perm.ForRole(" ADMIN ")
	if !admin.Has(perm.All) {
		t.Errorf("admin has %v, want all", admin)
	}
	if got := perm.ForRole("viewer"); got != perm.Viewer {
		t.Errorf("viewer has %v, want %v", got, perm.Viewer)
	}
	if perm.Viewer.Has(perm.Operate) || perm.Viewer.Has(perm.ApproveTask) {
		t.Error("viewer must not hold operate or approval capabilities")
	}
}

// requirePerm enforces the context principal's role against the recorded
// capability, and keeps 401 (no principal) separate from 403 (insufficient).
func TestRequirePermRoleMatrix(t *testing.T) {
	s := &Server{}
	mux := newAPIMux()
	s.handle(mux, "GET /api/view", perm.View, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	s.handle(mux, "POST /api/policy", perm.ApprovePolicy, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	s.handle(mux, "GET /api/me", perm.Self, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	h := s.requirePerm(mux)

	for _, tc := range []struct {
		name string
		role string
		set  bool
		path string
		want int
	}{
		{"operator view", "operator", true, "/api/view", 204},
		{"operator policy", "operator", true, "/api/policy", 403},
		{"operator self", "operator", true, "/api/me", 204},
		{"admin policy", "admin", true, "/api/policy", 204},
		{"viewer view", "viewer", true, "/api/view", 204},
		{"viewer policy", "viewer", true, "/api/policy", 403},
		{"unknown role", "guest", true, "/api/view", 403},
		{"anonymous", "", false, "/api/view", 401},
	} {
		r := httptest.NewRequest("POST", tc.path, nil)
		if tc.path == "/api/view" || tc.path == "/api/me" {
			r = httptest.NewRequest("GET", tc.path, nil)
		}
		if tc.set {
			r = withPrincipal(r, &Principal{User: &db.User{Role: tc.role}})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, rec.Code, tc.want)
		}
	}
}

// Representative production routes carry the capability from the design
// matrix, so a broad prefix cannot silently downgrade an approval route.
func TestRepresentativeRouteCapabilities(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	perms := s.apiRoutes().perms
	for pattern, want := range map[string]perm.Perm{
		"GET /api/tasks":                                       perm.View,
		"POST /api/tasks":                                      perm.Operate,
		"POST /api/tasks/{id}/scope":                           perm.ApproveTask,
		"POST /api/tasks/{id}/intercept-rules":                 perm.ApproveTask,
		"POST /api/companies/{id}/scope":                       perm.ApprovePolicy,
		"POST /api/intercept/rules":                            perm.ApprovePolicy,
		"POST /api/intercept/pending/{id}/decide":              perm.ApproveTask,
		"GET /api/workspace/read":                              perm.Workspace,
		"POST /api/workspace/write":                            perm.SystemAdmin,
		"GET /api/settings":                                    perm.SystemAdmin,
		"GET /api/auth/me":                                     perm.Self,
		"GET /api/auth/sessions":                               perm.Self,
		"GET /api/admin/users":                                 perm.UserAdmin,
		"POST /api/admin/users/{id}/reset-password":            perm.UserAdmin,
		"GET /api/admin/audit/export":                          perm.UserAdmin,
		"GET /api/admin/auth-audit/export":                     perm.UserAdmin,
		"GET /api/access/sessions":                             perm.View,
		"POST /api/access/sessions/{id}/attach":                perm.C2Operate,
		"POST /api/access/sessions/{id}/detach":                perm.C2Operate,
		"GET /api/c2/listeners":                                perm.C2Operate,
		"POST /api/c2/providers/{id}/listeners":                perm.C2Operate,
		"POST /api/c2/listeners/{id}/stop":                     perm.SystemAdmin,
		"GET /api/c2/payloads":                                 perm.C2Operate,
		"POST /api/c2/providers/{id}/payloads":                 perm.C2Operate,
		"GET /api/c2/payloads/{id}":                            perm.C2Operate,
		"DELETE /api/c2/payloads/{id}":                         perm.SystemAdmin,
		"GET /api/c2/payloads/{id}/download":                   perm.C2Operate,
		"POST /api/c2/providers":                               perm.SystemAdmin,
		"POST /api/webshell/connections":                       perm.Operate,
		"GET /api/chat-bridges/{kind}/links":                   perm.SystemAdmin,
		"PUT /api/chat-bridges/{kind}/links/{chat_user_id}":    perm.SystemAdmin,
		"DELETE /api/chat-bridges/{kind}/links/{chat_user_id}": perm.SystemAdmin,
	} {
		if got, ok := perms[pattern]; !ok {
			t.Errorf("%s: route not registered", pattern)
		} else if got != want {
			t.Errorf("%s: permission %v, want %v", pattern, got, want)
		}
	}
}

// A user who was created or reset with a temporary password may only reach
// Self routes until the password is changed.
func TestRequirePermBlocksUntilPasswordChange(t *testing.T) {
	s := &Server{}
	mux := newAPIMux()
	s.handle(mux, "GET /api/tasks", perm.View, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	s.handle(mux, "GET /api/auth/me", perm.Self, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	h := s.requirePerm(mux)
	p := &Principal{User: &db.User{Role: "operator", MustChangePassword: true}}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, withPrincipal(httptest.NewRequest("GET", "/api/tasks", nil), p))
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"code":"password_change_required"`) {
		t.Fatalf("non-Self route: status=%d body=%s, want 403 password_change_required", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, withPrincipal(httptest.NewRequest("GET", "/api/auth/me", nil), p))
	if rec.Code != 204 {
		t.Fatalf("Self route: status=%d, want 204", rec.Code)
	}
}

// A route added to the mux without a permission is denied with 403, even
// with a valid session; /api/auth is no longer a blanket exemption, so an
// untagged or mis-tagged auth route still requires a token.
// Unknown paths and methods behave as before. The routes go through
// handlerFor, the same chain Handler builds.
func TestUntaggedRouteIsForbidden(t *testing.T) {
	s := &Server{jwtKey: []byte("0123456789abcdef0123456789abcdef")}
	tok, err := signJWT(s.jwtKey)
	if err != nil {
		t.Fatal(err)
	}
	mux := newAPIMux()
	s.handle(mux, "GET /api/tagged", perm.View, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	s.handle(mux, "GET /api/health", perm.Public, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	// Tagged public but missing from the exact whitelist: requireAuth still
	// requires a token, so a mis-tagged auth route is not silently exposed.
	s.handle(mux, "GET /api/auth/open", perm.Public, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	reached := false
	mux.HandleFunc("GET /api/untagged/{id}", func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/auth/untagged", func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(204)
	})
	wildcardReached := false
	s.handle(mux, "GET /api/{kind}/items/list", perm.View, func(w http.ResponseWriter, _ *http.Request) {
		wildcardReached = true
		w.WriteHeader(204)
	})
	h := s.handlerFor(mux)
	for _, tc := range []struct {
		method, path string
		bearer       bool
		want         int
	}{
		{"GET", "/api/tagged", true, 204},
		{"GET", "/api/tagged", false, 401},
		{"GET", "/api/health", false, 204},
		{"GET", "/api/auth/open", false, 401},
		{"GET", "/api/untagged/1", true, 403},
		{"GET", "/api/untagged/1", false, 401},
		{"GET", "/api/auth/untagged", false, 401},
		{"GET", "/api/missing", true, 404},
		{"POST", "/api/tagged", true, 405},
		{"GET", "/api//tagged", true, 307}, // the mux's own path clean-up redirect, as before
	} {
		reached = false
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.bearer {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want || reached {
			t.Errorf("%s %s bearer=%v: status=%d reached=%v, want %d", tc.method, tc.path, tc.bearer, rec.Code, reached, tc.want)
		}
	}

	// "GET /api/{kind}/items/list" matches /api/auth/items/list, which requireAuth
	// exempts by prefix. The recorded permission still requires a session.
	for _, tc := range []struct {
		bearer bool
		want   int
	}{{false, 401}, {true, 204}} {
		wildcardReached = false
		r := httptest.NewRequest("GET", "/api/auth/items/list", nil)
		if tc.bearer {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want || wildcardReached != tc.bearer {
			t.Errorf("GET /api/auth/items/list bearer=%v: status=%d reached=%v, want %d", tc.bearer, rec.Code, wildcardReached, tc.want)
		}
	}
}

func TestHandleWithoutPermissionPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("handle with a zero permission did not panic")
		}
	}()
	(&Server{}).handle(newAPIMux(), "GET /api/x", 0, func(http.ResponseWriter, *http.Request) {})
}
