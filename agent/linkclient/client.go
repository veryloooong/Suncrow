// Package linkclient is the single-binary agent side of the control link. It
// never listens on the target network and never shares credentials between
// hosts: enrollment creates one ECDSA key and one client certificate per node.
package linkclient

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/LCUstiEcho/suncrow/link"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

const (
	keyFile      = "agent.key"
	certFile     = "agent.crt"
	caFile       = "ca.crt"
	identityFile = "agent.json"
	epochFile    = "epoch"
)

// Identity is the non-secret local agent record.
type Identity struct {
	PanelURL       string            `json:"panel_url"`
	PanelCandidate string            `json:"panel_candidate,omitempty"`
	RunnerID       string            `json:"runner_id"`
	Name           string            `json:"name"`
	CompanyID      int64             `json:"company_id"`
	ExecutionMode  string            `json:"execution_mode"`
	BuildChannel   string            `json:"build_channel"`
	CAPin          string            `json:"ca_fingerprint"`
	ServerName     string            `json:"server_name,omitempty"`
	ConnectProxy   string            `json:"connect_proxy,omitempty"`
	Labels         map[string]string `json:"labels,omitempty"`
	Capacity       int               `json:"capacity"`
	EnrolledAt     time.Time         `json:"enrolled_at"`
}

// EnrollOptions is the bootstrap configuration.
type EnrollOptions struct {
	PanelURL      string
	Token         string
	TokenFile     string
	CAPin         string
	DataDir       string
	ExecutionMode string
	BuildChannel  string
	ServerName    string
	Version       string
	Labels        map[string]string
	Capacity      int
	Backend       string
	// Proxy configures an outbound SOCKS5/HTTP CONNECT proxy for this
	// enrollment. PersistProxy writes the normalized value to
	// agent.json.connect_proxy; without it the proxy is process-local.
	Proxy        string
	PersistProxy bool
}

// RunOptions is the long-lived link configuration loaded from the data dir.
type RunOptions struct {
	DataDir         string
	ServerName      string
	Version         string
	StartedAt       time.Time
	EgressListen    string
	EgressAdvertise string
	// Proxy overrides agent.json.connect_proxy for this process. Empty uses
	// the persisted value; "direct" forces a direct connection.
	Proxy string
	// Pivot configures this agent as a multi-hop egress entry and/or an
	// intermediate/final pivot listener. Nil leaves pivot disabled.
	Pivot *PivotOptions
	// WorkerRunner builds the embedded runner HTTP handler for a worker-mode
	// agent. The panel reaches it only through an authenticated link stream, so
	// the worker does not expose another inbound TCP port. Nil leaves remote
	// execution disabled while the egress bridge still works.
	WorkerRunner func(context.Context) (http.Handler, error)
}

// Enroll performs one-time certificate bootstrap and writes the identity.
func Enroll(ctx context.Context, opts EnrollOptions) (*Identity, error) {
	if strings.TrimSpace(opts.DataDir) == "" {
		return nil, errors.New("data dir is required")
	}
	proxyRaw := strings.TrimSpace(opts.Proxy)
	_, proxyDial, err := connectProxyDialer(proxyRaw)
	if err != nil {
		return nil, fmt.Errorf("--proxy: %w", err)
	}
	connectProxy := ""
	if opts.PersistProxy {
		if proxyRaw == "" {
			return nil, errors.New("--persist-proxy requires --proxy or SUNCROW_CONNECT_PROXY")
		}
		normalized, err := link.NormalizeProxy(proxyRaw)
		if err != nil {
			return nil, fmt.Errorf("--proxy: %w", err)
		}
		connectProxy = normalized
	}
	panelURL := strings.TrimRight(strings.TrimSpace(opts.PanelURL), "/")
	if !strings.HasPrefix(panelURL, "https://") {
		return nil, errors.New("--panel must be an https URL")
	}
	pin, err := link.NormalizeFingerprint(opts.CAPin)
	if err != nil {
		return nil, fmt.Errorf("--ca-fingerprint: %w", err)
	}
	serverName := strings.TrimSpace(opts.ServerName)
	if serverName == "" {
		if u, err := url.Parse(panelURL); err == nil {
			serverName = u.Hostname()
		}
	}
	token := strings.TrimSpace(opts.Token)
	if token == "" && opts.TokenFile != "" {
		var raw []byte
		var err error
		if opts.TokenFile == "-" || opts.TokenFile == "/dev/stdin" {
			raw, err = io.ReadAll(io.LimitReader(os.Stdin, 16<<10))
		} else {
			raw, err = os.ReadFile(opts.TokenFile)
		}
		if err != nil {
			return nil, fmt.Errorf("read --token-file: %w", err)
		}
		token = strings.TrimSpace(string(raw))
	}
	if token == "" {
		return nil, errors.New("enrollment token is required")
	}
	if err := os.MkdirAll(opts.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	_ = os.Chmod(opts.DataDir, 0o700)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate agent key: %w", err)
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: "suncrow-agent"},
	}, key)
	if err != nil {
		return nil, fmt.Errorf("create CSR: %w", err)
	}
	csrPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})
	mode := strings.TrimSpace(opts.ExecutionMode)
	if mode == "" {
		mode = "tunnel"
	}
	channel := strings.TrimSpace(opts.BuildChannel)
	if channel == "" {
		channel = "modern"
	}
	backend := strings.TrimSpace(opts.Backend)
	if mode == "tunnel" {
		backend = ""
	}
	reqBody := link.EnrollRequest{
		Token:         token,
		CSRPEM:        string(csrPEM),
		Version:       opts.Version,
		BuildChannel:  channel,
		GoVersion:     runtime.Version(),
		OSBuild:       OSBuild(),
		Platform:      runtime.GOOS + "/" + runtime.GOARCH,
		ExecutionMode: mode,
		Backend:       backend,
		Labels:        opts.Labels,
		Capacity:      opts.Capacity,
	}
	raw, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	client, err := link.HTTPClientWithDialer(20*time.Second, link.TLSClientConfig{
		CAPin:      pin,
		ServerName: serverName,
	}, proxyDial)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, panelURL+"/v1/agent/enroll", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("enroll request: %w", err)
	}
	defer resp.Body.Close()
	respRaw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read enroll response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("enroll failed: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respRaw)))
	}
	var enrolled link.EnrollResponse
	if err := json.Unmarshal(respRaw, &enrolled); err != nil {
		return nil, fmt.Errorf("decode enroll response: %w", err)
	}
	leaf, err := parseCertificatePEM([]byte(enrolled.CertPEM))
	if err != nil {
		return nil, fmt.Errorf("issued certificate: %w", err)
	}
	agentID, err := link.AgentIDFromCertificate(leaf)
	if err != nil {
		return nil, fmt.Errorf("issued certificate identity: %w", err)
	}
	if agentID != enrolled.RunnerID {
		return nil, errors.New("issued certificate belongs to a different runner")
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.X.Cmp(key.PublicKey.X) != 0 || pub.Y.Cmp(key.PublicKey.Y) != 0 {
		return nil, errors.New("issued certificate does not match the local private key")
	}
	caPEM := []byte(enrolled.CAPEM)
	caCert, err := parseCertificatePEM(caPEM)
	if err != nil {
		return nil, fmt.Errorf("enrollment CA: %w", err)
	}
	if got, err := link.NormalizeFingerprint(link.CertificateFingerprint(caCert)); err != nil || got != pin {
		return nil, errors.New("enrollment CA does not match the pinned fingerprint")
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := writePrivateFile(filepath.Join(opts.DataDir, keyFile), keyPEM); err != nil {
		return nil, err
	}
	if err := writePrivateFile(filepath.Join(opts.DataDir, certFile), []byte(enrolled.CertPEM)); err != nil {
		return nil, err
	}
	if err := writePrivateFile(filepath.Join(opts.DataDir, caFile), caPEM); err != nil {
		return nil, err
	}
	identity := &Identity{
		PanelURL:      panelURL,
		RunnerID:      enrolled.RunnerID,
		Name:          enrolled.Name,
		CompanyID:     enrolled.CompanyID,
		ExecutionMode: enrolled.ExecutionMode,
		BuildChannel:  enrolled.BuildChannel,
		CAPin:         pin,
		ServerName:    serverName,
		ConnectProxy:  connectProxy,
		Labels:        enrolled.Labels,
		Capacity:      enrolled.Capacity,
		EnrolledAt:    time.Now().UTC(),
	}
	identityJSON, err := json.MarshalIndent(identity, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writePrivateFile(filepath.Join(opts.DataDir, identityFile), identityJSON); err != nil {
		return nil, err
	}
	return identity, nil
}

// Run keeps the outbound link connected forever with bounded exponential
// backoff. Reconnects use a higher epoch so the panel retires the old session.
func Run(ctx context.Context, opts RunOptions) error {
	if strings.TrimSpace(opts.DataDir) == "" {
		return errors.New("data dir is required")
	}
	if err := validatePivotRunOptions(opts.Pivot); err != nil {
		return fmt.Errorf("pivot configuration: %w", err)
	}
	if opts.StartedAt.IsZero() {
		opts.StartedAt = time.Now()
	}
	identity, _, _, err := loadIdentity(opts.DataDir)
	if err != nil {
		return err
	}
	proxyDialer, _, err := connectProxyDialer(effectiveConnectProxy(opts.Proxy, identity.ConnectProxy))
	if err != nil {
		return fmt.Errorf("connect proxy: %w", err)
	}
	if proxyDialer != nil {
		log.Printf("[agent] outbound proxy %s", proxyDialer.Redacted())
	}
	// Build the worker runner once for the life of the process. Rebuilding it
	// per reconnect would throw away the Docker backend's adopted containers
	// and the runner's exec idempotency cache, so a retried tool call after a
	// link flap could execute twice or stop finding its task container.
	var workerHandler http.Handler
	if opts.WorkerRunner != nil && identity.ExecutionMode == "worker" {
		workerHandler, err = opts.WorkerRunner(ctx)
		if err != nil {
			return fmt.Errorf("worker runner init: %w", err)
		}
	}
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return nil
		}
		start := time.Now()
		err := runOnce(ctx, opts, workerHandler)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			log.Printf("[agent] link disconnected after %s: %v", time.Since(start).Round(time.Second), err)
		} else {
			log.Printf("[agent] link closed after %s", time.Since(start).Round(time.Second))
		}
		if time.Since(start) >= 30*time.Second {
			backoff = time.Second
		}
		wait := jitter(backoff)
		log.Printf("[agent] reconnecting in %s", wait.Round(100*time.Millisecond))
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		if backoff < time.Minute {
			backoff *= 2
			if backoff > time.Minute {
				backoff = time.Minute
			}
		}
	}
}

func validatePivotRunOptions(opts *PivotOptions) error {
	if opts == nil {
		return nil
	}
	if strings.TrimSpace(opts.Listen) != "" {
		if _, _, _, _, _, err := normalizePivotOptions(*opts); err != nil {
			return err
		}
	}
	if opts.Next != nil {
		if _, err := newPivotClient(opts.Next, 0); err != nil {
			return err
		}
	}
	return nil
}

func runOnce(ctx context.Context, opts RunOptions, workerHandler http.Handler) error {
	identity, caPEM, cert, err := loadIdentity(opts.DataDir)
	if err != nil {
		return err
	}
	var pivotNext *pivotClient
	if opts.Pivot != nil {
		pivotNext, err = newPivotClient(opts.Pivot.Next, identity.CompanyID)
		if err != nil {
			return fmt.Errorf("pivot next hop: %w", err)
		}
	}
	controlSeq, err := loadControlSequencer(opts.DataDir)
	if err != nil {
		return err
	}
	epoch, err := nextEpoch(opts.DataDir)
	if err != nil {
		return err
	}
	serverName := strings.TrimSpace(opts.ServerName)
	if serverName == "" {
		serverName = identity.ServerName
	}
	_, dial, err := connectProxyDialer(effectiveConnectProxy(opts.Proxy, identity.ConnectProxy))
	if err != nil {
		return fmt.Errorf("connect proxy: %w", err)
	}
	conn, err := dialAgentPanel(ctx, opts.DataDir, identity, caPEM, cert, serverName, dial)
	if err != nil {
		return err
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
	session, err := yamux.Client(conn, cfg)
	if err != nil {
		conn.Close()
		return err
	}
	defer session.Close()
	control, err := session.OpenStream()
	if err != nil {
		return fmt.Errorf("open control stream: %w", err)
	}
	defer control.Close()

	bootID, err := randomID()
	if err != nil {
		return err
	}
	hello := link.Hello{
		Type:            "hello",
		Protocol:        link.ProtocolVersion,
		AgentID:         identity.RunnerID,
		CompanyID:       identity.CompanyID,
		Epoch:           epoch,
		BootID:          bootID,
		Version:         opts.Version,
		BuildChannel:    identity.BuildChannel,
		GoVersion:       runtime.Version(),
		OSBuild:         OSBuild(),
		Platform:        runtime.GOOS + "/" + runtime.GOARCH,
		ExecutionMode:   identity.ExecutionMode,
		Backend:         workerBackend(identity.ExecutionMode),
		Labels:          identity.Labels,
		Capacity:        identity.Capacity,
		Capabilities:    agentCapabilitiesFor(identity.ExecutionMode, opts.Pivot != nil),
		LastControlSeq:  controlSeq.Last(),
		ControlProtocol: link.ControlProtocolEnvelope,
		StartedAt:       opts.StartedAt.UTC(),
	}
	enc := json.NewEncoder(control)
	dec := json.NewDecoder(control)
	_ = control.SetWriteDeadline(time.Now().Add(link.DefaultHandshakeTimeout))
	if err := enc.Encode(hello); err != nil {
		return fmt.Errorf("write hello: %w", err)
	}
	_ = control.SetReadDeadline(time.Now().Add(link.DefaultHandshakeTimeout))
	var welcome link.Welcome
	if err := dec.Decode(&welcome); err != nil {
		return fmt.Errorf("read welcome: %w", err)
	}
	if welcome.Type != "welcome" || welcome.Protocol != link.ProtocolVersion {
		return fmt.Errorf("unexpected welcome: type=%q protocol=%q", welcome.Type, welcome.Protocol)
	}
	oldEndpoint := identity.PanelURL
	if changed, err := persistWelcomeEndpoint(opts.DataDir, identity, welcome.Endpoint); err != nil {
		log.Printf("[agent] panel advertised endpoint %q but it could not be saved: %v", welcome.Endpoint, err)
	} else if changed {
		if identity.PanelCandidate != "" {
			log.Printf("[agent] panel endpoint candidate %s queued; %s stays active until the next reconnect", identity.PanelCandidate, oldEndpoint)
		} else {
			log.Printf("[agent] panel endpoint candidate cleared; %s stays active", oldEndpoint)
		}
	}
	_ = control.SetWriteDeadline(time.Time{})
	_ = control.SetReadDeadline(time.Time{})
	heartbeat := time.Duration(welcome.HeartbeatSeconds) * time.Second
	if heartbeat <= 0 {
		heartbeat = link.DefaultHeartbeat
	}
	skew := int64(time.Since(welcome.ServerTime) / time.Millisecond)
	log.Printf("[agent] connected runner=%s name=%s epoch=%d heartbeat=%s", identity.RunnerID, identity.Name, epoch, heartbeat)
	stats := &proxyRuntime{}
	registry := newReservationRegistry()
	tracker := newActiveProxyRegistry()
	writer := &controlWriter{conn: control, enc: enc}
	egressAdvertise := opts.EgressAdvertise
	if identity.ExecutionMode == "worker" && strings.TrimSpace(opts.EgressListen) != "" &&
		strings.TrimSpace(egressAdvertise) == "" {
		egressAdvertise = "host.docker.internal"
		log.Printf("[agent] egress bridge advertise defaulted to host.docker.internal; task containers must run on the same Docker host")
	}
	bridges := newBridgeManager(
		ctx, session, identity, registry, opts.EgressListen, egressAdvertise, opts.DataDir,
	)
	if bridges != nil {
		defer bridges.close()
		sandbox.SetBridgeTokenProvider(bridges.tokenForTask)
		defer sandbox.SetBridgeTokenProvider(nil)
	}
	var pivotSrv *pivotServer
	if opts.Pivot != nil && strings.TrimSpace(opts.Pivot.Listen) != "" {
		pivotSrv, err = startPivot(
			ctx, *opts.Pivot, identity.CompanyID, identity.RunnerID, opts.DataDir, pivotNext,
		)
		if err != nil {
			return fmt.Errorf("pivot listener: %w", err)
		}
		defer pivotSrv.Close()
	}
	go serveControlMessages(ctx, dec, identity, registry, writer, bridges, tracker, controlSeq)
	probeViaChain := opts.Pivot != nil && opts.Pivot.ProbeViaChain
	go serveProxyStreams(ctx, session, identity, stats, registry, tracker, pivotNext, probeViaChain)
	if workerHandler != nil {
		go serveRunnerHTTPStreams(ctx, session, identity, workerHandler)
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-session.CloseChan():
			return errors.New("link session closed")
		case <-ticker.C:
			msg := link.Heartbeat{
				Type:               "heartbeat",
				Capacity:           identity.Capacity,
				ActiveProxyStreams: int(stats.active.Load()),
				ProxyRejectedTotal: stats.rejected.Load(),
				ClockSkewMS:        skew,
				Version:            opts.Version,
				Capabilities:       agentCapabilitiesFor(identity.ExecutionMode, opts.Pivot != nil),
				MemoryBytes:        0,
				DiskFreeBytes:      0,
			}
			if err := writer.write(msg); err != nil {
				return fmt.Errorf("write heartbeat: %w", err)
			}
		}
	}
}

func agentCapabilities(mode string) []string {
	if mode == "worker" {
		return []string{"exec", "taskfs", "egress"}
	}
	return []string{"proxy", "connect"}
}

func agentCapabilitiesFor(mode string, pivot bool) []string {
	caps := agentCapabilities(mode)
	if pivot {
		caps = append(caps, "pivot")
	}
	return caps
}

// dialAgentPanel prefers a panel-advertised candidate, but falls back to the
// last known-good endpoint when the candidate is unreachable. This keeps a
// global endpoint change from stranding agents behind a split DNS, VPN or
// firewall boundary. Only a successful mTLS upgrade promotes the candidate.
func dialAgentPanel(ctx context.Context, dataDir string, identity *Identity, caPEM []byte, cert tls.Certificate, serverName string, dial link.DialContextFunc) (net.Conn, error) {
	cfg := link.TLSClientConfig{
		CAPEM:       caPEM,
		CAPin:       identity.CAPin,
		ServerName:  serverName,
		Certificate: cert,
	}
	candidate := strings.TrimRight(strings.TrimSpace(identity.PanelCandidate), "/")
	if candidate != "" && candidate != strings.TrimRight(identity.PanelURL, "/") {
		candidateCfg := cfg
		if cfg.ServerName == "" || cfg.ServerName == endpointHost(identity.PanelURL) {
			candidateCfg.ServerName = endpointHost(candidate)
		}
		conn, err := link.DialUpgradeWithDialer(ctx, candidate, candidateCfg, dial)
		if err == nil {
			old := identity.PanelURL
			identity.PanelURL = candidate
			identity.PanelCandidate = ""
			if saveErr := saveIdentity(dataDir, identity); saveErr != nil {
				log.Printf("[agent] promoted panel endpoint %s but could not persist it: %v", candidate, saveErr)
			} else {
				log.Printf("[agent] panel endpoint moved from %s to %s", old, candidate)
			}
			return conn, nil
		}
		log.Printf("[agent] candidate panel %s is unreachable: %v; falling back to %s", candidate, err, identity.PanelURL)
	}
	conn, err := link.DialUpgradeWithDialer(ctx, identity.PanelURL, cfg, dial)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func endpointHost(endpoint string) string {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func loadIdentity(dataDir string) (*Identity, []byte, tls.Certificate, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, identityFile))
	if err != nil {
		return nil, nil, tls.Certificate{}, fmt.Errorf("read agent identity: %w", err)
	}
	var identity Identity
	if err := json.Unmarshal(raw, &identity); err != nil {
		return nil, nil, tls.Certificate{}, fmt.Errorf("parse agent identity: %w", err)
	}
	certPEM, err := os.ReadFile(filepath.Join(dataDir, certFile))
	if err != nil {
		return nil, nil, tls.Certificate{}, fmt.Errorf("read agent certificate: %w", err)
	}
	keyPEM, err := os.ReadFile(filepath.Join(dataDir, keyFile))
	if err != nil {
		return nil, nil, tls.Certificate{}, fmt.Errorf("read agent key: %w", err)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, nil, tls.Certificate{}, fmt.Errorf("load agent identity: %w", err)
	}
	caPEM, err := os.ReadFile(filepath.Join(dataDir, caFile))
	if err != nil {
		return nil, nil, tls.Certificate{}, fmt.Errorf("read agent CA: %w", err)
	}
	if identity.CAPin == "" {
		ca, err := parseCertificatePEM(caPEM)
		if err != nil {
			return nil, nil, tls.Certificate{}, err
		}
		identity.CAPin = link.CertificateFingerprint(ca)
	}
	return &identity, caPEM, cert, nil
}

// persistWelcomeEndpoint records a panel-advertised endpoint as a candidate.
// The current mTLS session and the known-good endpoint keep running until a
// later reconnect upgrades to the candidate; if that fails the agent falls
// back instead of losing the panel. The write is atomic and keeps the rest of
// the identity (including the pinned CA) unchanged.
func persistWelcomeEndpoint(dataDir string, identity *Identity, endpoint string) (bool, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return false, nil
	}
	normalized, err := link.NormalizeEndpoint(endpoint)
	if err != nil {
		return false, err
	}
	active := strings.TrimRight(strings.TrimSpace(identity.PanelURL), "/")
	if normalized == active {
		if identity.PanelCandidate == "" {
			return false, nil
		}
		identity.PanelCandidate = ""
		return true, saveIdentity(dataDir, identity)
	}
	if strings.TrimRight(strings.TrimSpace(identity.PanelCandidate), "/") == normalized {
		return false, nil
	}
	identity.PanelCandidate = normalized
	return true, saveIdentity(dataDir, identity)
}

func saveIdentity(dataDir string, identity *Identity) error {
	raw, err := json.MarshalIndent(identity, "", "  ")
	if err != nil {
		return err
	}
	if err := writePrivateFile(filepath.Join(dataDir, identityFile), raw); err != nil {
		return err
	}
	return nil
}

func parseCertificatePEM(raw []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("certificate PEM is invalid")
	}
	return x509.ParseCertificate(block.Bytes)
}

func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func nextEpoch(dataDir string) (uint64, error) {
	path := filepath.Join(dataDir, epochFile)
	var current uint64
	if raw, err := os.ReadFile(path); err == nil {
		if _, err := fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &current); err != nil {
			return 0, fmt.Errorf("parse epoch: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("read epoch: %w", err)
	}
	if current == ^uint64(0) {
		return 0, errors.New("epoch exhausted")
	}
	current++
	if err := writePrivateFile(path, []byte(fmt.Sprintf("%d\n", current))); err != nil {
		return 0, fmt.Errorf("persist epoch: %w", err)
	}
	return current, nil
}

func randomID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func jitter(d time.Duration) time.Duration {
	if d <= 0 {
		return time.Second
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(d/5)))
	if err != nil {
		return d
	}
	return d + time.Duration(n.Int64())
}

func workerBackend(mode string) string {
	if mode != "worker" {
		return ""
	}
	return strings.TrimSpace(os.Getenv("SUNCROW_RUNNER_BACKEND"))
}
