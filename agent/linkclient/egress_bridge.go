package linkclient

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/LCUstiEcho/suncrow/link"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

// bridgeManager owns the per-task loopback listeners on a worker. A bridge is
// created only after the panel grants an egress reservation, and it is removed
// when the reservation is released or the link dies.
type bridgeManager struct {
	session   *yamux.Session
	identity  *Identity
	registry  *reservationRegistry
	listen    string
	advertise string
	dir       string
	ctx       context.Context
	configErr error

	mu      sync.Mutex
	bridges map[string]*egressBridge
}

type egressBridge struct {
	taskID        string
	reservationID string
	token         string
	expiresAt     time.Time
	listener      net.Listener
	done          chan struct{}
	mu            sync.Mutex
	conns         map[net.Conn]struct{}
}

type bridgeURLs struct {
	ProxyURL  string
	Socks5URL string
}

func newBridgeManager(
	ctx context.Context, session *yamux.Session, identity *Identity,
	registry *reservationRegistry, listen, advertise, dataDir string,
) *bridgeManager {
	listen = strings.TrimSpace(listen)
	if listen == "" || identity.ExecutionMode != "worker" {
		return nil
	}
	advertise, err := normalizeBridgeAdvertise(advertise)
	if err != nil {
		return &bridgeManager{
			session: session, identity: identity, registry: registry,
			listen: listen, dir: filepath.Join(dataDir, "egress"), ctx: ctx,
			bridges: map[string]*egressBridge{}, configErr: err,
		}
	}
	return &bridgeManager{
		session: session, identity: identity, registry: registry,
		listen: listen, advertise: advertise, dir: filepath.Join(dataDir, "egress"), ctx: ctx,
		bridges: map[string]*egressBridge{},
	}
}

func (m *bridgeManager) start(taskID string) (bridgeURLs, error) {
	if m == nil {
		return bridgeURLs{}, errors.New("worker egress bridge is not configured")
	}
	if m.configErr != nil {
		return bridgeURLs{}, fmt.Errorf("worker egress bridge is misconfigured: %w", m.configErr)
	}
	grant, ok := m.registry.workerGrantForTask(taskID)
	if !ok {
		return bridgeURLs{}, errors.New("worker has no live egress grant for this task")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing := m.bridges[taskID]; existing != nil {
		if existing.reservationID == grant.ID && existing.expiresAt.Equal(grant.ExpiresAt) {
			if err := m.writeGrantFile(grant, existing.listener.Addr()); err != nil {
				m.stopLocked(taskID)
				return bridgeURLs{}, fmt.Errorf("rewrite egress bridge mapping: %w", err)
			}
			return m.urls(existing.listener.Addr()), nil
		}
		m.stopLocked(taskID)
	}
	ln, err := net.Listen("tcp", m.listen)
	if err != nil {
		return bridgeURLs{}, fmt.Errorf("start egress bridge: %w", err)
	}
	bridge := &egressBridge{
		taskID: taskID, reservationID: grant.ID, token: grant.Token,
		expiresAt: grant.ExpiresAt,
		listener:  ln, done: make(chan struct{}),
		conns: map[net.Conn]struct{}{},
	}
	m.bridges[taskID] = bridge
	if err := m.writeGrantFile(grant, ln.Addr()); err != nil {
		m.stopLocked(taskID)
		return bridgeURLs{}, fmt.Errorf("write egress bridge mapping: %w", err)
	}
	go m.accept(bridge, grant)
	log.Printf("[agent] egress bridge task=%s listening=%s expires=%s",
		taskID, ln.Addr(), grant.ExpiresAt.Format(time.RFC3339))
	return m.urls(ln.Addr()), nil
}

func (m *bridgeManager) stopReservation(reservationID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for taskID, bridge := range m.bridges {
		if bridge.reservationID == reservationID {
			m.stopLocked(taskID)
		}
	}
}

// tokenForTask exposes the credential the owning bridge expects so the runner
// can hand it to the task's relay sidecar. It is never sent to the panel.
func (m *bridgeManager) tokenForTask(taskID string) string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	bridge := m.bridges[taskID]
	if bridge == nil || time.Now().After(bridge.expiresAt) {
		return ""
	}
	return bridge.token
}

// authenticateBridgeConn consumes the relay's one-line credential prelude. The
// returned reader still yields any proxy bytes that arrived in the same read.
func authenticateBridgeConn(conn net.Conn, want string) (io.Reader, error) {
	if strings.TrimSpace(want) == "" {
		return nil, errors.New("bridge has no credential")
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	reader := bufio.NewReaderSize(conn, 4096)
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("read bridge credential: %w", err)
	}
	if len(line) > sandbox.BridgeAuthMaxBytes {
		return nil, errors.New("bridge credential prelude is too long")
	}
	got, ok := sandbox.ParseBridgeAuth(line)
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return nil, errors.New("bridge credential rejected")
	}
	_ = conn.SetReadDeadline(time.Time{})
	return reader, nil
}

func (m *bridgeManager) stopBridge(bridge *egressBridge) {
	if m == nil || bridge == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bridges[bridge.taskID] != bridge {
		return
	}
	m.stopLocked(bridge.taskID)
}

// closeTask closes every active bridge client for one task. A worker bridge is
// a byte pump and does not parse the proxy target, so a scope update must force
// existing connections through the panel's refreshed scope check.
func (m *bridgeManager) closeTask(taskID string) int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	bridge := m.bridges[taskID]
	m.mu.Unlock()
	if bridge == nil {
		return 0
	}
	bridge.mu.Lock()
	defer bridge.mu.Unlock()
	closed := 0
	for conn := range bridge.conns {
		_ = conn.Close()
		closed++
	}
	return closed
}

func (m *bridgeManager) close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for taskID := range m.bridges {
		m.stopLocked(taskID)
	}
}

func (m *bridgeManager) stopLocked(taskID string) {
	bridge := m.bridges[taskID]
	if bridge == nil {
		return
	}
	delete(m.bridges, taskID)
	close(bridge.done)
	_ = bridge.listener.Close()
	bridge.mu.Lock()
	for conn := range bridge.conns {
		_ = conn.Close()
	}
	bridge.mu.Unlock()
	_ = os.Remove(m.grantFile(taskID))
}

func (m *bridgeManager) accept(bridge *egressBridge, grant *workerGrant) {
	defer m.stopBridge(bridge)
	deadline := grant.ExpiresAt
	_ = bridge.listener.(*net.TCPListener).SetDeadline(deadline)
	for {
		conn, err := bridge.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if m.ctx.Err() != nil || time.Now().After(deadline) {
				return
			}
			log.Printf("[agent] egress bridge task=%s accept: %v", grant.TaskID, err)
			continue
		}
		go m.serveConn(bridge, grant, conn)
	}
}

func (m *bridgeManager) serveConn(bridge *egressBridge, grant *workerGrant, conn net.Conn) {
	defer conn.Close()
	bridge.mu.Lock()
	bridge.conns[conn] = struct{}{}
	bridge.mu.Unlock()
	defer func() {
		bridge.mu.Lock()
		delete(bridge.conns, conn)
		bridge.mu.Unlock()
	}()
	if time.Now().After(grant.ExpiresAt) {
		return
	}
	client, err := authenticateBridgeConn(conn, bridge.token)
	if err != nil {
		log.Printf("[agent] egress bridge task=%s rejected client %s: %v",
			grant.TaskID, conn.RemoteAddr(), err)
		return
	}
	stream, err := m.session.OpenStream()
	if err != nil {
		log.Printf("[agent] egress bridge task=%s open stream: %v", grant.TaskID, err)
		return
	}
	defer stream.Close()
	requestID, err := randomID()
	if err != nil {
		return
	}
	deadline := minTime(grant.ExpiresAt, time.Now().Add(5*time.Minute))
	_ = stream.SetDeadline(deadline)
	header := link.EgressOpenRequest{
		V: 1, TaskID: grant.TaskID, EgressToken: grant.Token,
		ScopeRevision: grant.Revision, CompanyID: grant.CompanyID,
		Protocol: "auto", Deadline: deadline, RequestID: requestID,
	}
	if err := link.WriteStreamHeader(stream, link.StreamKindEgress, header); err != nil {
		return
	}
	_ = stream.SetDeadline(time.Time{})
	_ = stream.SetDeadline(deadline)
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(stream, client)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(conn, stream)
		done <- struct{}{}
	}()
	select {
	case <-bridge.done:
	case <-m.ctx.Done():
	case <-done:
	}
	_ = conn.Close()
	_ = stream.Close()
	<-done
}

func (m *bridgeManager) writeGrantFile(grant *workerGrant, addr net.Addr) error {
	if m == nil || m.dir == "" {
		return nil
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return err
	}
	urls := m.urls(addr)
	record := map[string]any{
		"task_id":        grant.TaskID,
		"reservation_id": grant.ID,
		"proxy_url":      urls.ProxyURL,
		"socks5_url":     urls.Socks5URL,
		"expires_at":     grant.ExpiresAt.UTC(),
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	path := m.grantFile(grant.TaskID)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (m *bridgeManager) grantFile(taskID string) string {
	return filepath.Join(m.dir, taskID+".json")
}

func (m *bridgeManager) urls(addr net.Addr) bridgeURLs {
	hostPort := bridgeDialAddress(addr, m.advertise)
	return bridgeURLs{
		ProxyURL:  "http://" + hostPort,
		Socks5URL: "socks5://" + hostPort,
	}
}

func bridgeDialAddress(addr net.Addr, advertise string) string {
	if tcp, ok := addr.(*net.TCPAddr); ok {
		host := tcp.IP.String()
		if advertise != "" {
			host = advertise
		} else {
			switch {
			case tcp.IP == nil || tcp.IP.IsUnspecified():
				host = "127.0.0.1"
			case tcp.IP.IsLoopback():
				host = "127.0.0.1"
			}
		}
		return net.JoinHostPort(host, strconv.Itoa(tcp.Port))
	}
	return addr.String()
}

// normalizeBridgeAdvertise accepts the hostname or IP that task containers use
// to reach the worker bridge. The port always comes from the live listener so
// a port in this value would be silently wrong after restart.
func normalizeBridgeAdvertise(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.Contains(raw, "://") {
		return "", errors.New("advertise address must be a host, not a URL")
	}
	if host, port, err := net.SplitHostPort(raw); err == nil {
		if port != "" {
			return "", errors.New("advertise address must not include a port")
		}
		return strings.Trim(host, "[]"), nil
	}
	bare := strings.Trim(raw, "[]")
	if ip := net.ParseIP(bare); ip != nil {
		return ip.String(), nil
	}
	if strings.ContainsAny(raw, ":/ \t") {
		return "", errors.New("advertise address is not a valid hostname or IP")
	}
	return raw, nil
}

func minTime(values ...time.Time) time.Time {
	var out time.Time
	for _, value := range values {
		if value.IsZero() {
			continue
		}
		if out.IsZero() || value.Before(out) {
			out = value
		}
	}
	return out
}
