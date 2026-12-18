package server

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/yamux"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/link"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

const (
	agentCertTTL       = 90 * 24 * time.Hour
	agentHeartbeatWait = 20 * time.Second
	agentStaleAfter    = 15 * time.Second
)

type agentLinkSession struct {
	session         *yamux.Session
	control         net.Conn
	writeMu         sync.Mutex
	nodeID          string
	lastAckedSeq    atomic.Uint64
	replayScheduled atomic.Bool
	snapshotPending atomic.Bool
	snapshotEnd     atomic.Uint64
	controlEnvelope bool
	epoch           uint64
	companyID       int64
	executionMode   string
}

var agentControlMu sync.Mutex

// WithAgentEndpoint configures the independent agent listener and the public
// URL written into enrollment commands. An empty address disables the listener
// in cmd/suncrow.
func WithAgentEndpoint(addr, publicURL string, names, ips []string) Option {
	return func(s *Server) {
		s.agentListenAddr = strings.TrimSpace(addr)
		s.agentPublicURL = strings.TrimRight(strings.TrimSpace(publicURL), "/")
		s.agentServerNames = append([]string(nil), names...)
		s.agentServerIPs = append([]string(nil), ips...)
	}
}

// WithAgentBinaryDir points the panel at the directory holding the downloadable
// proxy-agent binaries. An empty value falls back to <exe-dir>/bin/agents and
// then ./bin/agents, so a source checkout and the container both work.
func WithAgentBinaryDir(dir string) Option {
	return func(s *Server) { s.agentBinaryDir = strings.TrimSpace(dir) }
}

func (s *Server) ensureAgentCA() (*link.CA, error) {
	s.agentCAMu.Lock()
	defer s.agentCAMu.Unlock()
	if s.agentCA != nil {
		return s.agentCA, nil
	}
	if strings.TrimSpace(s.keyDir) == "" {
		return nil, errors.New("agent-link CA requires a private key directory")
	}
	ca, err := link.LoadOrCreateCA(filepath.Join(s.keyDir, "agent-ca"))
	if err != nil {
		return nil, err
	}
	s.agentCA = ca
	return ca, nil
}

// AgentCAFingerprint returns the trust anchor the installer must pin.
func (s *Server) AgentCAFingerprint() (string, error) {
	ca, err := s.ensureAgentCA()
	if err != nil {
		return "", err
	}
	return ca.Fingerprint(), nil
}

// AgentTLSConfig builds the independent mTLS listener configuration.
func (s *Server) AgentTLSConfig() (*tls.Config, error) {
	ca, err := s.ensureAgentCA()
	if err != nil {
		return nil, err
	}
	serverCert, _, err := ca.IssueServerCertificate(s.agentCertificateNames(), s.agentCertificateIPs(), 365*24*time.Hour)
	if err != nil {
		return nil, err
	}
	clientCAs := x509.NewCertPool()
	clientCAs.AddCert(ca.Certificate())
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{"http/1.1"},
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.VerifyClientCertIfGiven,
		ClientCAs:    clientCAs,
	}, nil
}

func (s *Server) agentCertificateNames() []string {
	names := append([]string(nil), s.agentServerNames...)
	if s.agentPublicURL != "" {
		if u, err := url.Parse(s.agentPublicURL); err == nil {
			if host := u.Hostname(); host != "" && net.ParseIP(host) == nil {
				names = append(names, host)
			}
		}
	}
	host, _ := splitAgentListenAddr(s.agentListenAddr)
	if host != "" && host != "0.0.0.0" && host != "::" && net.ParseIP(host) == nil {
		names = append(names, host)
	}
	names = append(names, "localhost")
	return compactAgentStrings(names)
}

func (s *Server) agentCertificateIPs() []net.IP {
	var ips []net.IP
	for _, raw := range s.agentServerIPs {
		if ip := net.ParseIP(strings.TrimSpace(raw)); ip != nil {
			ips = append(ips, ip)
		}
	}
	host, _ := splitAgentListenAddr(s.agentListenAddr)
	if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() {
		ips = append(ips, ip)
	}
	ips = append(ips, net.ParseIP("127.0.0.1"), net.ParseIP("::1"))
	return ips
}

func splitAgentListenAddr(addr string) (host, port string) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", ""
	}
	if h, p, err := net.SplitHostPort(addr); err == nil {
		return strings.Trim(h, "[]"), p
	}
	if strings.Count(addr, ":") == 0 {
		return "", addr
	}
	return strings.Trim(addr, "[]"), ""
}

func compactAgentStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// AgentHandler serves the enrollment and persistent-link endpoints. It is
// mounted on its own TLS listener, never on the browser-facing API.
func (s *Server) AgentHandler() http.Handler {
	s.startAgentReaper()
	mux := newAPIMux()
	s.handle(mux, "POST /v1/agent/enroll", perm.Public, s.agentEnroll)
	s.handle(mux, "GET /v1/agent/link", perm.Public, s.agentLink)
	s.handle(mux, "GET /v1/agent/health", perm.Public, s.agentHealth)
	return s.securityHeaders(mux)
}

func (s *Server) agentEnroll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.agentEnrollLimit != nil {
		if wait := s.agentEnrollLimit.allow(clientIP(r, s.trustedProxies)); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			writeAgentError(w, http.StatusTooManyRequests, "too many enrollment attempts")
			return
		}
	}
	store := s.proxyNodeStore()
	if store == nil {
		writeAgentError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
	var req link.EnrollRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAgentError(w, http.StatusBadRequest, "invalid enrollment request: "+err.Error())
		return
	}
	token := strings.TrimSpace(req.Token)
	if !strings.HasPrefix(token, "sc_enroll_") || len(token) < 32 {
		writeAgentError(w, http.StatusBadRequest, "invalid enrollment token")
		return
	}
	csr, err := link.ParseCSR([]byte(req.CSRPEM))
	if err != nil {
		writeAgentError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	pending, err := store.PendingEnrollment(ctx, link.TokenHash(token))
	if err != nil {
		writeProxyAgentError(w, err)
		return
	}
	if req.ExecutionMode == "" {
		req.ExecutionMode = pending.ExecutionMode
	}
	if req.BuildChannel == "" {
		req.BuildChannel = pending.BuildChannel
	}
	if req.ExecutionMode != pending.ExecutionMode {
		writeAgentError(w, http.StatusBadRequest, "execution_mode does not match the node record")
		return
	}
	if req.BuildChannel != pending.BuildChannel {
		writeAgentError(w, http.StatusBadRequest, "build_channel does not match the node record")
		return
	}
	ca, err := s.ensureAgentCA()
	if err != nil {
		writeAgentError(w, http.StatusServiceUnavailable, "agent CA unavailable")
		return
	}
	_, cert, err := ca.IssueClientCertificate(csr.PublicKey, pending.RunnerID, pending.RunnerName, agentCertTTL)
	if err != nil {
		writeAgentError(w, http.StatusBadRequest, err.Error())
		return
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	node, err := store.CompleteEnrollment(ctx, db.ProxyEnrollmentComplete{
		TokenHash:       link.TokenHash(token),
		Version:         truncateAgentField(req.Version, 64),
		Platform:        truncateAgentField(req.Platform, 64),
		OSBuild:         truncateAgentField(req.OSBuild, 64),
		Backend:         truncateAgentField(req.Backend, 32),
		SecretPublicKey: truncateAgentField(req.SecretPubkey, 256),
		CertSerial:      link.CertificateSerial(cert),
		CertFingerprint: link.CertificateFingerprint(cert),
		CertNotAfter:    cert.NotAfter,
		Labels:          req.Labels,
		Capacity:        req.Capacity,
		RemoteAddr:      peerIP(r),
	})
	if err != nil {
		writeProxyAgentError(w, err)
		return
	}
	s.agentEnrollProxies.delete(link.TokenHash(token))
	writeJSON(w, http.StatusCreated, link.EnrollResponse{
		RunnerID:      node.ID,
		Name:          node.Name,
		CompanyID:     node.CompanyID,
		CertPEM:       string(certPEM),
		CAPEM:         string(ca.CertPEM()),
		CertNotAfter:  cert.NotAfter,
		Status:        node.Status,
		ExecutionMode: node.ExecutionMode,
		BuildChannel:  node.BuildChannel,
		Labels:        node.Labels,
		Capacity:      node.Capacity,
	})
}

func (s *Server) agentLink(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeAgentError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	node, agentID, serial, ok := s.authenticatedAgent(w, r, store)
	if !ok {
		return
	}
	if node.Status == "pending" {
		writeAgentError(w, http.StatusForbidden, "proxy node is pending operator approval")
		return
	}
	if !headerHasToken(r.Header.Get("Connection"), "upgrade") ||
		!strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), link.UpgradeProtocol) {
		w.Header().Set("Upgrade", link.UpgradeProtocol)
		writeAgentError(w, http.StatusUpgradeRequired, "agent link requires the suncrow-link/1 upgrade")
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		writeAgentError(w, http.StatusInternalServerError, "connection upgrade is unavailable")
		return
	}
	conn, rw, err := hijacker.Hijack()
	if err != nil {
		writeAgentError(w, http.StatusInternalServerError, "hijack failed")
		return
	}
	defer conn.Close()
	streamConn := net.Conn(conn)
	if rw.Reader.Buffered() > 0 {
		streamConn = &serverBufferedConn{Conn: conn, r: rw.Reader}
	}
	sessionID := uuid.NewString()
	if _, err := fmt.Fprintf(rw,
		"HTTP/1.1 101 Switching Protocols\r\n"+
			"Connection: Upgrade\r\n"+
			"Upgrade: %s\r\n"+
			"X-Suncrow-Session: %s\r\n"+
			"X-Suncrow-Protocol: %s\r\n"+
			"X-Suncrow-Heartbeat: 5\r\n"+
			"X-Suncrow-Max-Streams: 64\r\n\r\n",
		link.UpgradeProtocol, sessionID, link.ProtocolVersion); err != nil {
		return
	}
	if err := rw.Flush(); err != nil {
		return
	}

	cfg := yamux.DefaultConfig()
	cfg.AcceptBacklog = 256
	cfg.EnableKeepAlive = true
	cfg.KeepAliveInterval = 30 * time.Second
	cfg.ConnectionWriteTimeout = 10 * time.Second
	cfg.MaxStreamWindowSize = 1 << 20
	cfg.StreamOpenTimeout = link.DefaultHandshakeTimeout
	cfg.StreamCloseTimeout = 30 * time.Second
	cfg.LogOutput = io.Discard
	session, err := yamux.Server(streamConn, cfg)
	if err != nil {
		return
	}
	defer session.Close()

	helloCtx, cancelHello := context.WithTimeout(context.Background(), link.DefaultHandshakeTimeout)
	control, err := session.AcceptStreamWithContext(helloCtx)
	cancelHello()
	if err != nil {
		return
	}
	defer control.Close()
	dec := json.NewDecoder(control)
	_ = control.SetReadDeadline(time.Now().Add(link.DefaultHandshakeTimeout))
	var hello link.Hello
	if err := dec.Decode(&hello); err != nil {
		return
	}
	if err := validateAgentHello(hello, agentID, node); err != nil {
		log.Printf("[agent-link] %s rejected hello: %v", agentID, err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	node, err = store.RecordAgentLink(ctx, agentID, serial, db.ProxyAgentHello{
		Version:       truncateAgentField(hello.Version, 64),
		Platform:      truncateAgentField(hello.Platform, 64),
		OSBuild:       truncateAgentField(hello.OSBuild, 64),
		BuildChannel:  hello.BuildChannel,
		ExecutionMode: hello.ExecutionMode,
		Backend:       truncateAgentField(hello.Backend, 32),
		Capacity:      hello.Capacity,
		Capabilities:  hello.Capabilities,
		Epoch:         hello.Epoch,
	}, peerIP(r))
	cancel()
	if err != nil {
		log.Printf("[agent-link] %s online transition rejected: %v", agentID, err)
		return
	}
	welcome := s.agentWelcome(sessionID)
	_ = control.SetWriteDeadline(time.Now().Add(link.DefaultHandshakeTimeout))
	if err := link.WriteJSON(control, welcome); err != nil {
		return
	}
	_ = control.SetWriteDeadline(time.Time{})
	_ = control.SetReadDeadline(time.Time{})

	linkSession := &agentLinkSession{
		session: session, control: control, nodeID: node.ID, epoch: hello.Epoch,
		companyID: node.CompanyID, executionMode: node.ExecutionMode,
		controlEnvelope: hello.ControlProtocol >= link.ControlProtocolEnvelope,
	}
	linkSession.lastAckedSeq.Store(hello.LastControlSeq)
	if hello.LastControlSeq > uint64(max(node.ControlSeq, 0)) {
		// The panel was restored from an older backup, or an agent data dir
		// moved forward independently. Heal the counter and force a full
		// snapshot instead of acknowledging state we cannot prove.
		advanceCtx, advanceCancel := context.WithTimeout(context.Background(), 5*time.Second)
		advanced, advanceErr := store.AdvanceControlSeq(
			advanceCtx, node.ID, hello.LastControlSeq,
		)
		advanceCancel()
		if advanceErr != nil {
			log.Printf("[agent-link] node=%s heal control sequence: %v", agentID, advanceErr)
			return
		}
		log.Printf(
			"[agent-link] node=%s control sequence advanced to %d (agent reported %d)",
			agentID, advanced, hello.LastControlSeq,
		)
		linkSession.snapshotPending.Store(true)
	}
	agentControlMu.Lock()
	s.agentLinksMu.Lock()
	if previous := s.agentLinks[agentID]; previous != nil {
		_ = previous.session.Close()
	}
	s.agentLinks[agentID] = linkSession
	s.agentLinksMu.Unlock()
	defer func() {
		s.agentLinksMu.Lock()
		current := s.agentLinks[agentID] == linkSession
		if s.agentLinks[agentID] == linkSession {
			delete(s.agentLinks, agentID)
		}
		s.agentLinksMu.Unlock()
		if current && node.ExecutionMode == "worker" {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if n, err := store.TaskExecution().PauseTasksForWorker(ctx, agentID, "worker link disconnected"); err != nil {
				log.Printf("[agent-link] pause tasks for worker=%s: %v", agentID, err)
			} else if n > 0 {
				log.Printf("[agent-link] paused %d task(s) after worker=%s disconnected", n, agentID)
			}
			cancel()
		}
	}()
	if err := s.replayPendingControlsLocked(linkSession); err != nil {
		agentControlMu.Unlock()
		log.Printf("[agent-link] node=%s control replay rejected: %v", agentID, err)
		return
	}
	agentControlMu.Unlock()
	if node.ExecutionMode == "tunnel" {
		go s.reinstallTunnelReservations(agentID)
	} else if node.ExecutionMode == "worker" {
		// A worker cannot recover reservation plaintext tokens after a
		// reconnect (only hashes are persisted), and a panel restart means no
		// disconnect event was handled. Pause bound tasks before serving
		// streams so a stale reservation can never look live; the operator
		// re-runs preflight to install a fresh bridge.
		pauseCtx, pauseCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if n, err := store.TaskExecution().PauseTasksForWorker(
			pauseCtx, agentID, "worker link attached; reservation must be re-created",
		); err != nil {
			log.Printf("[agent-link] pause stale tasks for worker=%s: %v", agentID, err)
		} else if n > 0 {
			log.Printf("[agent-link] paused %d stale task(s) on worker=%s connect", n, agentID)
		}
		pauseCancel()
		go s.recoverWorkerReservations(agentID)
		go s.serveInboundAgentStreams(session, node.ID, node.CompanyID, node.Capacity)
	}

	log.Printf("[agent-link] online node=%s name=%s epoch=%d platform=%s version=%s",
		node.ID, node.Name, hello.Epoch, node.Platform, node.Version)
	for {
		_ = control.SetReadDeadline(time.Now().Add(agentHeartbeatWait))
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			if !errors.Is(err, io.EOF) && !isTimeout(err) {
				log.Printf("[agent-link] node=%s heartbeat read: %v", agentID, err)
			}
			return
		}
		var envelope struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			log.Printf("[agent-link] node=%s invalid control message: %v", agentID, err)
			return
		}
		switch envelope.Type {
		case "heartbeat":
			var hb link.Heartbeat
			if err := json.Unmarshal(raw, &hb); err != nil {
				log.Printf("[agent-link] node=%s invalid heartbeat: %v", agentID, err)
				return
			}
			hbCtx, hbCancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := store.TouchAgent(hbCtx, agentID, serial, db.ProxyAgentHeartbeat{
				Version:            truncateAgentField(hb.Version, 64),
				Capabilities:       hb.Capabilities,
				RunningTasks:       hb.RunningTasks,
				ActiveProxyStreams: hb.ActiveProxyStreams,
				ProxyRejectedTotal: hb.ProxyRejectedTotal,
			})
			hbCancel()
			if err != nil {
				log.Printf("[agent-link] node=%s heartbeat rejected: %v", agentID, err)
				return
			}
		case link.ControlEgressAck, link.ControlEgressAckLegacy:
			var ack link.EgressAck
			if err := json.Unmarshal(raw, &ack); err != nil {
				continue
			}
			s.deliverAgentAck(ack)
			s.recordAgentControlAck(store, linkSession, agentID, ack)
		default:
			log.Printf("[agent-link] node=%s unexpected control message %q", agentID, envelope.Type)
			return
		}
	}
}

func (s *Server) agentHealth(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeAgentError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	node, _, _, ok := s.authenticatedAgent(w, r, store)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             node.Status != "revoked",
		"runner_id":      node.ID,
		"name":           node.Name,
		"status":         node.Status,
		"desired_state":  node.DesiredState,
		"execution_mode": node.ExecutionMode,
		"build_channel":  node.BuildChannel,
	})
}

func (s *Server) authenticatedAgent(w http.ResponseWriter, r *http.Request, store *db.ProxyNodeStore) (*db.ProxyNode, string, string, bool) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		writeAgentError(w, http.StatusUnauthorized, "client certificate is required")
		return nil, "", "", false
	}
	cert := r.TLS.PeerCertificates[0]
	agentID, err := link.AgentIDFromCertificate(cert)
	if err != nil {
		writeAgentError(w, http.StatusUnauthorized, err.Error())
		return nil, "", "", false
	}
	serial := link.CertificateSerial(cert)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	node, err := store.AuthorizeAgent(ctx, agentID, serial)
	if err != nil {
		writeProxyAgentError(w, err)
		return nil, "", "", false
	}
	return node, agentID, serial, true
}

func (s *Server) agentLinkFor(nodeID string) *agentLinkSession {
	s.agentLinksMu.Lock()
	defer s.agentLinksMu.Unlock()
	return s.agentLinks[nodeID]
}

func controlMessageType(msg any) (string, error) {
	raw, err := json.Marshal(msg)
	if err != nil {
		return "", err
	}
	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return "", err
	}
	if strings.TrimSpace(probe.Type) == "" {
		return "", errors.New("control message type is required")
	}
	return probe.Type, nil
}

func controlEnvelopeBuilder(kind string, msg any) func(uint64, string, time.Time) (any, error) {
	return func(seq uint64, id string, sentAt time.Time) (any, error) {
		body, err := json.Marshal(msg)
		if err != nil {
			return nil, err
		}
		return link.ControlEnvelope{
			V: 1, Seq: seq, ID: id, Type: kind, SentAt: sentAt.UTC(),
			Body: json.RawMessage(body),
		}, nil
	}
}

func writeRawControl(conn net.Conn, payload []byte) error {
	if len(payload) == 0 {
		return errors.New("empty control payload")
	}
	buf := make([]byte, len(payload)+1)
	copy(buf, payload)
	buf[len(payload)] = '\n'
	if err := conn.SetWriteDeadline(time.Now().Add(link.DefaultHandshakeTimeout)); err != nil {
		return err
	}
	defer conn.SetWriteDeadline(time.Time{})
	for len(buf) > 0 {
		n, err := conn.Write(buf)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		buf = buf[n:]
	}
	return nil
}

// sendAgentControl persists one control message before writing it. Persisting
// first means a crash or disconnect between the database commit and the socket
// write is recovered by replay instead of silently losing the instruction.
func (s *Server) sendAgentControl(nodeID, _ string, msg any) error {
	_, err := s.sendAgentControlPersisted(nodeID, msg)
	return err
}

// enqueueAgentControlLocked allocates the next sequence and stores the
// envelope. The caller must hold agentControlMu so allocation and socket write
// order cannot diverge.
func (s *Server) enqueueAgentControlLocked(
	nodeID, kind string, build func(uint64, string, time.Time) (any, error),
) (db.ControlOutboxEntry, error) {
	store := s.proxyNodeStore()
	if store == nil {
		return db.ControlOutboxEntry{}, errors.New("control outbox: database unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	entry, err := store.EnqueueControl(ctx, nodeID, kind, build)
	if err != nil {
		return db.ControlOutboxEntry{}, fmt.Errorf("persist control message: %w", err)
	}
	return entry, nil
}

func (s *Server) sendAgentControlPersisted(nodeID string, msg any) (db.ControlOutboxEntry, error) {
	kind, err := controlMessageType(msg)
	if err != nil {
		return db.ControlOutboxEntry{}, err
	}
	agentControlMu.Lock()
	defer agentControlMu.Unlock()
	linkSession := s.agentLinkFor(nodeID)
	if linkSession == nil || linkSession.control == nil {
		// Legacy agents have no outbox, so there is nothing useful to persist
		// for a later connection. Envelope agents persist first so a crash
		// between commit and write is recovered by replay.
		if linkSession != nil && !linkSession.controlEnvelope {
			return db.ControlOutboxEntry{}, link.ErrProxyLinkOffline
		}
		entry, persistErr := s.enqueueAgentControlLocked(
			nodeID, kind, controlEnvelopeBuilder(kind, msg),
		)
		if persistErr != nil {
			return db.ControlOutboxEntry{}, persistErr
		}
		return entry, link.ErrProxyLinkOffline
	}
	if !linkSession.controlEnvelope {
		payload, err := json.Marshal(msg)
		if err != nil {
			return db.ControlOutboxEntry{}, err
		}
		linkSession.writeMu.Lock()
		err = writeRawControl(linkSession.control, payload)
		linkSession.writeMu.Unlock()
		if err != nil {
			return db.ControlOutboxEntry{}, fmt.Errorf("%w: write control: %v", link.ErrProxyLinkOffline, err)
		}
		return db.ControlOutboxEntry{}, nil
	}
	entry, err := s.enqueueAgentControlLocked(
		nodeID, kind, controlEnvelopeBuilder(kind, msg),
	)
	if err != nil {
		return db.ControlOutboxEntry{}, err
	}
	linkSession.writeMu.Lock()
	err = writeRawControl(linkSession.control, entry.Payload)
	linkSession.writeMu.Unlock()
	if err != nil {
		return entry, fmt.Errorf("%w: write control: %v", link.ErrProxyLinkOffline, err)
	}
	return entry, nil
}

// replayPendingControls sends every unacked, unexpired message after the seq
// reported by the agent. Messages are at-least-once; the agent deduplicates.
func (s *Server) replayPendingControls(linkSession *agentLinkSession) error {
	if linkSession == nil || linkSession.control == nil {
		return link.ErrProxyLinkOffline
	}
	store := s.proxyNodeStore()
	if store == nil {
		return errors.New("control outbox: database unavailable")
	}
	agentControlMu.Lock()
	defer agentControlMu.Unlock()
	return s.replayPendingControlsLocked(linkSession)
}

func (s *Server) replayPendingControlsLocked(linkSession *agentLinkSession) error {
	if !linkSession.controlEnvelope {
		// Pre-outbox agents only have the reservation reinstall path.
		return nil
	}
	store := s.proxyNodeStore()
	if store == nil {
		return errors.New("control outbox: database unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	after := linkSession.lastAckedSeq.Load()
	if err := store.AckControlThrough(ctx, linkSession.nodeID, after); err != nil {
		return fmt.Errorf("ack control watermark %d: %w", after, err)
	}
	expired, err := store.HasExpiredUnacked(ctx, linkSession.nodeID, after)
	if err != nil {
		return fmt.Errorf("check expired controls: %w", err)
	}
	if expired || linkSession.snapshotPending.Load() {
		return s.sendStateSnapshotLocked(linkSession, "control outbox expired or sequence ahead")
	}
	head, err := store.PendingControls(ctx, linkSession.nodeID, after, 1)
	if err != nil {
		return fmt.Errorf("load pending controls: %w", err)
	}
	if len(head) > 0 && head[0].Kind == link.ControlStateSnapshot {
		// An interrupted snapshot is always safer to regenerate than to
		// replay with a reservation that expired while it sat in the outbox.
		return s.sendStateSnapshotLocked(linkSession, "supersede interrupted snapshot")
	}
	linkSession.writeMu.Lock()
	defer linkSession.writeMu.Unlock()
	for {
		entries, err := store.PendingControls(ctx, linkSession.nodeID, after, 200)
		if err != nil {
			return fmt.Errorf("load pending controls: %w", err)
		}
		if len(entries) == 0 {
			return nil
		}
		for _, entry := range entries {
			if err := writeRawControl(linkSession.control, entry.Payload); err != nil {
				return fmt.Errorf("%w: replay control: %v", link.ErrProxyLinkOffline, err)
			}
			after = entry.Seq
		}
	}
}

// sendAgentControlWait sends a message and waits for its ack. A missing
// ack fails the operation: preflight must not report success if the tunnel did
// not install the reservation.
func (s *Server) sendAgentControlWait(
	ctx context.Context, nodeID, requestID string, msg any,
) (link.EgressAck, error) {
	if strings.TrimSpace(requestID) == "" {
		return link.EgressAck{}, s.sendAgentControl(nodeID, "", msg)
	}
	ch := make(chan link.EgressAck, 1)
	s.agentAckMu.Lock()
	if s.agentAcks == nil {
		s.agentAcks = map[string]chan link.EgressAck{}
	}
	s.agentAcks[requestID] = ch
	s.agentAckMu.Unlock()
	defer func() {
		s.agentAckMu.Lock()
		if current, ok := s.agentAcks[requestID]; ok && current == ch {
			delete(s.agentAcks, requestID)
		}
		s.agentAckMu.Unlock()
	}()
	if err := s.sendAgentControl(nodeID, requestID, msg); err != nil {
		return link.EgressAck{}, err
	}
	select {
	case <-ctx.Done():
		return link.EgressAck{}, fmt.Errorf("wait for agent ack: %w", ctx.Err())
	case ack := <-ch:
		if strings.TrimSpace(ack.Error) != "" {
			return ack, errors.New(ack.Error)
		}
		return ack, nil
	}
}

func (s *Server) recordAgentControlAck(
	store *db.ProxyNodeStore, linkSession *agentLinkSession, nodeID string, ack link.EgressAck,
) {
	if store == nil || linkSession == nil || ack.Seq == 0 {
		return
	}
	if linkSession.snapshotPending.Load() &&
		ack.Seq <= linkSession.snapshotEnd.Load() {
		switch ack.Status {
		case "rejected":
			// A rejected snapshot means the agent did not adopt the state we
			// are about to retire. Close the link instead of advancing the
			// watermark; the next connection regenerates a fresh snapshot.
			log.Printf(
				"[agent-link] node=%s state snapshot rejected at seq=%d: %s",
				nodeID, ack.Seq, ack.Error,
			)
			_ = linkSession.session.Close()
			return
		case "applying":
			return
		case "applied":
			if ack.Seq != linkSession.snapshotEnd.Load() {
				log.Printf(
					"[agent-link] node=%s state snapshot applied before final seq=%d (ack=%d)",
					nodeID, linkSession.snapshotEnd.Load(), ack.Seq,
				)
				_ = linkSession.session.Close()
				return
			}
			linkSession.snapshotPending.Store(false)
		}
	}
	if ack.Status == link.ControlOutOfOrder {
		if ack.AppliedSeq > 0 && advanceControlAck(linkSession, ack.AppliedSeq) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := store.AckControlThrough(ctx, nodeID, ack.AppliedSeq); err != nil {
				log.Printf("[agent-link] node=%s ack through seq=%d: %v", nodeID, ack.AppliedSeq, err)
			}
			cancel()
		}
		if linkSession.replayScheduled.CompareAndSwap(false, true) {
			go func() {
				defer linkSession.replayScheduled.Store(false)
				if err := s.replayPendingControls(linkSession); err != nil {
					log.Printf("[agent-link] node=%s replay after out-of-order ack: %v", nodeID, err)
					_ = linkSession.session.Close()
				}
			}()
		}
		return
	}
	if ack.Status == "applying" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err := store.AckControlThrough(ctx, nodeID, ack.Seq)
	cancel()
	if err != nil {
		log.Printf("[agent-link] node=%s ack control through seq=%d: %v", nodeID, ack.Seq, err)
		return
	}
	advanceControlAck(linkSession, ack.Seq)
}

func advanceControlAck(linkSession *agentLinkSession, seq uint64) bool {
	for {
		current := linkSession.lastAckedSeq.Load()
		if seq <= current {
			return false
		}
		if linkSession.lastAckedSeq.CompareAndSwap(current, seq) {
			return true
		}
	}
}

func (s *Server) deliverAgentAck(ack link.EgressAck) {
	s.agentAckMu.Lock()
	ch := s.agentAcks[ack.RequestID]
	s.agentAckMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- ack:
	default:
	}
}

// openAgentProxyStream opens one yamux stream on an already authenticated
// agent link and writes the SCRL proxy preamble. It never holds agentLinksMu
// across a network write.
func (s *Server) openAgentProxyStream(nodeID string, req link.ProxyRequest) (net.Conn, error) {
	linkSession := s.agentLinkFor(nodeID)
	if linkSession == nil {
		return nil, link.ErrProxyLinkOffline
	}
	if linkSession.companyID > 0 && req.CompanyID > 0 && linkSession.companyID != req.CompanyID {
		return nil, fmt.Errorf("proxy stream company %d does not match link company %d", req.CompanyID, linkSession.companyID)
	}
	stream, err := linkSession.session.OpenStream()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", link.ErrProxyLinkOffline, err)
	}
	_ = stream.SetWriteDeadline(time.Now().Add(link.DefaultHandshakeTimeout))
	if err := link.WriteStreamHeader(stream, link.StreamKindProxy, req); err != nil {
		_ = stream.Close()
		return nil, fmt.Errorf("write proxy preamble: %w", err)
	}
	_ = stream.SetWriteDeadline(time.Time{})
	return stream, nil
}

func validateAgentHello(hello link.Hello, agentID string, node *db.ProxyNode) error {
	switch {
	case hello.Type != "hello":
		return fmt.Errorf("expected hello, got %q", hello.Type)
	case hello.Protocol != link.ProtocolVersion:
		return fmt.Errorf("protocol %q is not supported", hello.Protocol)
	case hello.AgentID != agentID:
		return errors.New("hello agent_id does not match the certificate")
	case hello.CompanyID <= 0:
		return errors.New("hello company_id is required; re-enroll this agent")
	case hello.CompanyID != node.CompanyID:
		return errors.New("company_id does not match the node record")
	case hello.Epoch == 0:
		return errors.New("epoch must be positive")
	case hello.BuildChannel != node.BuildChannel:
		return errors.New("build_channel does not match the node record")
	case hello.ExecutionMode != node.ExecutionMode:
		return errors.New("execution_mode does not match the node record")
	case hello.Capacity != node.Capacity:
		return fmt.Errorf("capacity %d does not match the node record (%d)", hello.Capacity, node.Capacity)
	}
	return nil
}

func (s *Server) startAgentReaper() {
	s.agentReaperOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(10 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-s.ctx.Done():
					return
				case <-ticker.C:
					store := s.proxyNodeStore()
					if store == nil {
						continue
					}
					ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
					n, err := store.MarkStaleProxyNodesOffline(ctx, agentStaleAfter)
					cancel()
					if err != nil {
						log.Printf("[agent-link] offline reaper: %v", err)
					} else if n > 0 {
						log.Printf("[agent-link] marked %d stale node(s) offline", n)
					}
					tctx, tcancel := context.WithTimeout(s.ctx, 5*time.Second)
					if paused, err := store.TaskExecution().PauseTasksForUnavailableRunners(tctx); err != nil {
						log.Printf("[agent-link] pause tasks for offline runners: %v", err)
					} else if len(paused) > 0 {
						log.Printf("[agent-link] paused %d task(s) bound to offline runners", len(paused))
					}
					tcancel()
				}
			}
		}()
	})
}

func (s *Server) agentWelcome(sessionID string) link.Welcome {
	return link.Welcome{
		Type:             "welcome",
		Protocol:         link.ProtocolVersion,
		SessionID:        sessionID,
		Endpoint:         s.agentMigrationEndpoint(),
		HeartbeatSeconds: int(link.DefaultHeartbeat / time.Second),
		MaxStreams:       64,
		MaxFrameBytes:    1 << 20,
		ControlProtocol:  link.ControlProtocolEnvelope,
		ServerTime:       time.Now().UTC(),
	}
}

// agentMigrationEndpoint is the explicitly configured public agent URL only.
// Never derive it from the request Host: a reverse proxy or container-internal
// Host would silently move every agent to an address it cannot reach. An empty
// result leaves the persisted endpoint unchanged.
func (s *Server) agentMigrationEndpoint() string {
	raw := strings.TrimRight(strings.TrimSpace(s.agentPublicURL), "/")
	if raw == "" {
		return ""
	}
	endpoint, err := link.NormalizeEndpoint(raw)
	if err != nil {
		log.Printf("[agent-link] ignoring invalid SUNCROW_AGENT_URL %q: %v", raw, err)
		return ""
	}
	return endpoint
}

// CloseAgentLinks closes every hijacked mTLS link on shutdown.
func (s *Server) CloseAgentLinks() {
	s.agentLinksMu.Lock()
	defer s.agentLinksMu.Unlock()
	for id, session := range s.agentLinks {
		_ = session.session.Close()
		delete(s.agentLinks, id)
	}
}

// agentBaseURL returns the public base URL shown in install commands.
func (s *Server) agentBaseURL(r *http.Request) string {
	if s.agentPublicURL != "" {
		return strings.TrimRight(s.agentPublicURL, "/")
	}
	host := ""
	if r != nil {
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		} else {
			host = strings.Trim(r.Host, "[]")
		}
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		if listenHost, _ := splitAgentListenAddr(s.agentListenAddr); listenHost != "" &&
			listenHost != "0.0.0.0" && listenHost != "::" {
			host = listenHost
		}
	}
	if host == "" {
		host = "localhost"
	}
	_, port := splitAgentListenAddr(s.agentListenAddr)
	if port == "" {
		port = "8443"
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	if port == "443" {
		return "https://" + host
	}
	return "https://" + net.JoinHostPort(strings.Trim(host, "[]"), port)
}

func headerHasToken(header, want string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.EqualFold(strings.TrimSpace(part), want) {
			return true
		}
	}
	return false
}

func writeProxyAgentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrProxyEnrollmentExpired), errors.Is(err, db.ErrProxyEnrollmentUsed):
		writeAgentError(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrProxyNodeNotEnrolled):
		writeAgentError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, db.ErrProxyNodeUnauthorized):
		writeAgentError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, db.ErrProxyEnrollmentInvalid), errors.Is(err, db.ErrProxyNodeInvalid):
		writeAgentError(w, http.StatusBadRequest, err.Error())
	default:
		writeAgentError(w, http.StatusInternalServerError, "agent request failed")
	}
}

func writeAgentError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Cache-Control", "no-store")
	writeErr(w, code, msg)
}

func truncateAgentField(value string, max int) string {
	value = strings.TrimSpace(value)
	if len(value) <= max {
		return value
	}
	return value[:max]
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

type serverBufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *serverBufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}
