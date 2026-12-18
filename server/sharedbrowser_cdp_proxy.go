package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// cdpProxy is the server-owned authenticated CDP endpoint exposed to
// playwright-mcp. Every agent run receives an ephemeral 256-bit random token
// that is revoked when the run finishes. Unauthenticated callers (such as an
// agent Bash process scanning loopback ports) receive 401 Unauthorized, and
// requests while the operator holds control or another holder owns the lease
// receive 403 Forbidden.
//
// Residual risk: because playwright-mcp runs under the same executor UID as
// agent Bash, its --cdp-endpoint argv token is readable via /proc/<pid>/cmdline
// by same-UID agent processes while that run is active. Mitigations: Chromium
// itself exposes no TCP port on Unix (--remote-debugging-pipe), tokens are
// revoked immediately when the run ends, and this proxy re-checks token
// validity, operator hold (operatorActiveLocked), and active lease on every
// HTTP request and every WebSocket message so operator take-over cannot be
// bypassed even if the token is read.
type cdpProxy struct {
	b        *sharedBrowser
	ln       net.Listener
	srv      *http.Server
	addr     string
	upgrader websocket.Upgrader

	mu      sync.Mutex
	tokens  map[string]string // token -> holder
	sockets map[string]map[*websocket.Conn]struct{}
}

// sameOriginOrNoOrigin accepts non-browser CDP clients (no Origin header) and
// same-origin browser pages; any cross-origin page is refused so a local web
// page cannot ride the loopback proxy with a leaked token.
func sameOriginOrNoOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func newCDPProxy(b *sharedBrowser) (*cdpProxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("cdp proxy listen: %w", err)
	}
	p := &cdpProxy{
		b:       b,
		ln:      ln,
		addr:    ln.Addr().String(),
		tokens:  map[string]string{},
		sockets: map[string]map[*websocket.Conn]struct{}{},
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1 << 16,
			WriteBufferSize: 1 << 16,
			CheckOrigin:     sameOriginOrNoOrigin,
		},
	}
	p.srv = &http.Server{
		Handler:           p,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = p.srv.Serve(ln) }()
	return p, nil
}

func (p *cdpProxy) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.tokens = map[string]string{}
	var all []*websocket.Conn
	for _, set := range p.sockets {
		for ws := range set {
			all = append(all, ws)
		}
	}
	p.sockets = map[string]map[*websocket.Conn]struct{}{}
	p.mu.Unlock()
	for _, ws := range all {
		_ = ws.Close()
	}
	_ = p.srv.Close()
}

func (p *cdpProxy) IssueToken(holder string) (token string, endpoint string, revoke func()) {
	var raw [32]byte
	_, _ = rand.Read(raw[:])
	token = hex.EncodeToString(raw[:])
	p.mu.Lock()
	p.tokens[token] = holder
	p.mu.Unlock()
	endpoint = fmt.Sprintf("ws://%s/cdp/%s/devtools/browser", p.addr, token)
	return token, endpoint, func() { p.RevokeToken(token) }
}

func (p *cdpProxy) RevokeToken(token string) {
	if p == nil || token == "" {
		return
	}
	p.mu.Lock()
	delete(p.tokens, token)
	var closeList []*websocket.Conn
	for ws := range p.sockets[token] {
		closeList = append(closeList, ws)
	}
	delete(p.sockets, token)
	p.mu.Unlock()
	for _, ws := range closeList {
		_ = ws.Close()
	}
}

// CloseAllSockets drops every active proxied CDP socket (operator take-over,
// browser shutdown). Tokens stay valid for new connections only if still in
// the token map; callers that take over also stop using those tokens.
func (p *cdpProxy) CloseAllSockets() {
	if p == nil {
		return
	}
	p.mu.Lock()
	var all []*websocket.Conn
	for _, set := range p.sockets {
		for ws := range set {
			all = append(all, ws)
		}
	}
	p.sockets = map[string]map[*websocket.Conn]struct{}{}
	p.mu.Unlock()
	for _, ws := range all {
		_ = ws.Close()
	}
}

// registerSocket binds an upgraded WebSocket to its token, unless the token
// was revoked while the upgrade was in flight; in that case it closes it.
func (p *cdpProxy) registerSocket(token string, ws *websocket.Conn) bool {
	p.mu.Lock()
	if _, ok := p.tokens[token]; !ok {
		p.mu.Unlock()
		_ = ws.Close()
		return false
	}
	set := p.sockets[token]
	if set == nil {
		set = map[*websocket.Conn]struct{}{}
		p.sockets[token] = set
	}
	set[ws] = struct{}{}
	p.mu.Unlock()
	return true
}

func (p *cdpProxy) unregisterSocket(token string, ws *websocket.Conn) {
	p.mu.Lock()
	if set := p.sockets[token]; set != nil {
		delete(set, ws)
		if len(set) == 0 {
			delete(p.sockets, token)
		}
	}
	p.mu.Unlock()
}

// authenticate extracts the bearer token from Authorization header or
// /cdp/<token>/... path prefix and matches it in constant time.
func (p *cdpProxy) authenticate(r *http.Request) (token, holder, restPath string, ok bool) {
	path := r.URL.Path
	if trimmed, hasPrefix := strings.CutPrefix(path, "/cdp/"); hasPrefix {
		if idx := strings.IndexByte(trimmed, '/'); idx >= 0 {
			token = trimmed[:idx]
			restPath = trimmed[idx:]
		} else {
			token = trimmed
			restPath = "/"
		}
	} else if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		token = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		restPath = path
	}
	if token == "" {
		return "", "", "", false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var matchedHolder string
	matched := false
	for k, h := range p.tokens {
		if len(k) == len(token) && subtle.ConstantTimeCompare([]byte(k), []byte(token)) == 1 {
			matchedHolder = h
			matched = true
		}
	}
	if !matched {
		return "", "", "", false
	}
	return token, matchedHolder, restPath, true
}

func (p *cdpProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, holder, rest, ok := p.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized: valid per-run CDP token required", http.StatusUnauthorized)
		return
	}
	// Enforce operator lock and active lease at the CDP proxy layer too so
	// even a leaked per-run token cannot bypass operator control.
	p.b.mu.Lock()
	now := p.b.now()
	conn := p.b.conn
	opActive := p.b.operatorActiveLocked(now)
	leaseBlocked := p.b.lease.holder != "" && p.b.lease.holder != holder && p.b.lease.activeLocked(now)
	p.b.mu.Unlock()
	if opActive {
		http.Error(w, "forbidden: human operator holds control of the shared browser", http.StatusForbidden)
		return
	}
	if leaseBlocked {
		http.Error(w, "forbidden: shared browser lease held by another run", http.StatusForbidden)
		return
	}
	if conn == nil {
		http.Error(w, "shared browser is not running", http.StatusServiceUnavailable)
		return
	}

	if websocket.IsWebSocketUpgrade(r) {
		p.handleWS(w, r, token, holder, conn)
		return
	}

	switch rest {
	case "/json/version":
		wsURL := fmt.Sprintf("ws://%s/cdp/%s/devtools/browser", p.addr, token)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Browser":              "SUNCROW-Shared-Browser",
			"Protocol-Version":     "1.3",
			"webSocketDebuggerUrl": wsURL,
		})
	case "/json", "/json/list":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]any{})
	default:
		http.NotFound(w, r)
	}
}

func (p *cdpProxy) handleWS(w http.ResponseWriter, r *http.Request, token, holder string, conn *cdpConn) {
	ws, err := p.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	if !p.registerSocket(token, ws) {
		return
	}
	defer p.unregisterSocket(token, ws)
	defer ws.Close()
	ws.SetReadLimit(32 << 20)

	evCh, unsub := conn.SubscribeRawEvents()
	defer unsub()

	var writeMu sync.Mutex
	writeText := func(b []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return ws.WriteMessage(websocket.TextMessage, b)
	}

	done := make(chan struct{})
	defer close(done)
	var sessionMu sync.Mutex
	ownedSessions := map[string]struct{}{}
	ownsSession := func(sid string) bool {
		if sid == "" {
			return true
		}
		sessionMu.Lock()
		_, ok := ownedSessions[sid]
		sessionMu.Unlock()
		return ok
	}
	go func() {
		for {
			select {
			case <-done:
				return
			case <-conn.Done():
				_ = ws.Close()
				return
			case ev, ok := <-evCh:
				if !ok {
					return
				}
				var hdr struct {
					SessionID string `json:"sessionId"`
				}
				if json.Unmarshal(ev, &hdr) == nil && !ownsSession(hdr.SessionID) {
					continue
				}
				if writeText(ev) != nil {
					return
				}
			}
		}
	}()

	for {
		_, msg, err := ws.ReadMessage()
		if err != nil {
			return
		}
		// Re-check token validity and operator lock on every message.
		p.mu.Lock()
		_, stillValid := p.tokens[token]
		p.mu.Unlock()
		if !stillValid {
			return
		}
		p.b.mu.Lock()
		opActive := p.b.operatorActiveLocked(p.b.now())
		leaseBlocked := p.b.lease.holder != "" && p.b.lease.holder != holder && p.b.lease.activeLocked(p.b.now())
		p.b.mu.Unlock()
		if opActive || leaseBlocked {
			return
		}
		var incoming struct {
			Method string `json:"method"`
			Params struct {
				SessionID string `json:"sessionId"`
			} `json:"params"`
		}
		_ = json.Unmarshal(msg, &incoming)
		reply, err := conn.ForwardRaw(r.Context(), msg)
		if err != nil {
			return
		}
		if incoming.Method == "Target.attachToTarget" {
			var out struct {
				Result struct {
					SessionID string `json:"sessionId"`
				} `json:"result"`
			}
			if json.Unmarshal(reply, &out) == nil && out.Result.SessionID != "" {
				sessionMu.Lock()
				ownedSessions[out.Result.SessionID] = struct{}{}
				sessionMu.Unlock()
			}
		}
		if incoming.Method == "Target.detachFromTarget" && incoming.Params.SessionID != "" {
			sessionMu.Lock()
			delete(ownedSessions, incoming.Params.SessionID)
			sessionMu.Unlock()
		}
		if len(reply) > 0 {
			if writeText(reply) != nil {
				return
			}
		}
	}
}
