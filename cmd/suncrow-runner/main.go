package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/LCUstiEcho/suncrow/agent/linkclient"
	"github.com/LCUstiEcho/suncrow/link"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

var version = "dev"

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string) int {
	raw := strings.TrimSpace(os.Getenv(k))
	if raw == "" {
		return 0
	}
	var n int
	if _, err := fmt.Sscanf(raw, "%d", &n); err != nil || n < 0 {
		return 0
	}
	return n
}

// parseDNSList splits SUNCROW_TASK_DNS (comma, space, tab or newline separated
// IPv4/IPv6 addresses) into the DockerConfig.TaskDNS slice. Invalid entries
// are dropped with a warning rather than failing the runner: DNS placement
// is a performance tuning knob, not a security control.
func parseDNSList(v string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if net.ParseIP(f) == nil {
			log.Printf("[runner] SUNCROW_TASK_DNS: ignoring invalid address %q", f)
			continue
		}
		out = append(out, f)
	}
	return out
}

// buildBackend selects the container backend from SUNCROW_RUNNER_BACKEND
// ("docker", the default, or "kubernetes").
func buildBackend() (sandbox.Backend, error) {
	wsRoot := envOr(sandbox.EnvWorkspaceRoot, sandbox.DefaultWorkspaceRoot)
	auditRoot := envOr(sandbox.EnvAuditRoot, sandbox.DefaultAuditRoot)
	workerImage := envOr(sandbox.EnvWorkerImage, sandbox.DefaultWorkerImage)
	proxyImage := envOr(sandbox.EnvProxyImage, sandbox.DefaultProxyImage)

	switch kind := strings.ToLower(envOr(sandbox.EnvRunnerBackend, sandbox.BackendDocker)); kind {
	case sandbox.BackendDocker:
		sock := envOr("DOCKER_SOCK", "/var/run/docker.sock")
		if dh := strings.TrimSpace(os.Getenv("DOCKER_HOST")); strings.HasPrefix(dh, "unix://") {
			sock = strings.TrimPrefix(dh, "unix://")
		}
		taskPool := envOr(sandbox.EnvTaskSubnetPool, sandbox.DefaultTaskSubnetPool)
		taskBits := sandbox.DefaultTaskSubnetBits
		if !strings.EqualFold(taskPool, "off") {
			if raw := strings.TrimSpace(os.Getenv(sandbox.EnvTaskSubnetBits)); raw != "" {
				n, err := strconv.Atoi(raw)
				if err != nil {
					return nil, fmt.Errorf("invalid %s=%q: %w", sandbox.EnvTaskSubnetBits, raw, err)
				}
				if n <= 0 {
					return nil, fmt.Errorf("invalid %s=%q: must be a positive prefix length", sandbox.EnvTaskSubnetBits, raw)
				}
				taskBits = n
			}
		}
		backend, err := sandbox.NewDockerBackendChecked(sandbox.DockerConfig{
			SocketPath:        sock,
			WorkerImage:       workerImage,
			ProxyImage:        proxyImage,
			WorkspaceRoot:     wsRoot,
			HostWorkspaceRoot: envOr("SUNCROW_HOST_WORKSPACE_ROOT", wsRoot),
			AuditRoot:         auditRoot,
			HostAuditRoot:     envOr("SUNCROW_HOST_AUDIT_ROOT", auditRoot),
			TaskNetPrefix:     envOr(sandbox.EnvTaskNetPrefix, sandbox.DefaultTaskNetPrefix),
			EgressNet:         envOr(sandbox.EnvEgressNet, sandbox.DefaultEgressNet),
			TaskDNS:           parseDNSList(os.Getenv("SUNCROW_TASK_DNS")),
			TaskSubnetPool:    taskPool,
			TaskSubnetBits:    taskBits,
			RunnerID:          strings.TrimSpace(os.Getenv(sandbox.EnvRunnerID)),
		})
		if err != nil {
			return nil, fmt.Errorf("docker task network config: %w", err)
		}
		log.Printf("[runner] backend=docker socket=%s task_subnet_pool=%s/%d", sock, taskPool, taskBits)
		return backend, nil
	case sandbox.BackendKubernetes:
		cfg, err := sandbox.KubeConfigFromEnv()
		if err != nil {
			return nil, err
		}
		cfg.WorkerImage, cfg.ProxyImage = workerImage, proxyImage
		cfg.WorkspaceRoot, cfg.AuditRoot = wsRoot, auditRoot
		b, err := sandbox.NewKubernetesBackend(cfg)
		if err != nil {
			return nil, err
		}
		log.Printf("[runner] backend=kubernetes namespace=%s claim=%s", b.Namespace(), cfg.DataClaim)
		return b, nil
	default:
		return nil, fmt.Errorf("invalid %s=%q (want %q or %q)", sandbox.EnvRunnerBackend, kind, sandbox.BackendDocker, sandbox.BackendKubernetes)
	}
}

func main() {
	if runningAsWindowsService() {
		if err := runAgentService(); err != nil {
			log.Fatalf("[agent-service] %v", err)
		}
		return
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "enroll":
			if err := runEnroll(os.Args[2:]); err != nil {
				log.Fatalf("[agent] enroll: %v", err)
			}
			return
		case "link", "run":
			if err := runLink(os.Args[2:]); err != nil {
				log.Fatalf("[agent] link: %v", err)
			}
			return
		case "install-service":
			if err := installAgentService(os.Args[2:]); err != nil {
				log.Fatalf("[agent-service] install: %v", err)
			}
			return
		case "pivot-fingerprint":
			if err := runPivotFingerprint(os.Args[2:]); err != nil {
				log.Fatalf("[agent] pivot-fingerprint: %v", err)
			}
			return
		case "uninstall-service":
			if err := uninstallAgentService(os.Args[2:]); err != nil {
				log.Fatalf("[agent-service] uninstall: %v", err)
			}
			return
		case "purge":
			if err := runPurge(os.Args[2:]); err != nil {
				log.Fatalf("[agent] purge: %v", err)
			}
			return
		case "version", "-version", "--version":
			fmt.Println(version)
			return
		}
	}
	runRunnerServer()
}

func runRunnerServer() {
	token := strings.TrimSpace(os.Getenv(sandbox.EnvRunnerToken))
	if token == "" {
		log.Fatalf("[runner] %s is required (refusing to start unauthenticated)", sandbox.EnvRunnerToken)
	}
	addr := envOr("SUNCROW_RUNNER_ADDR", sandbox.DefaultRunnerAddr)
	backend, err := buildBackend()
	if err != nil {
		log.Fatalf("[runner] %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if n, err := backend.Recover(ctx); err != nil {
		log.Printf("[runner] startup container recovery warning: %v", err)
	} else {
		log.Printf("[runner] recovered %d managed task container(s) by label", n)
	}
	startOrphanNetworkSweeper(ctx, backend, "runner")

	rs, err := sandbox.NewRunnerServer(token, version, backend)
	if err != nil {
		log.Fatalf("[runner] init failed: %v", err)
	}
	wsRoot := envOr(sandbox.EnvWorkspaceRoot, sandbox.DefaultWorkspaceRoot)
	rs.EnableTaskFS(wsRoot)
	spoolDir := envOr(sandbox.EnvExecSpoolDir, filepath.Join(filepath.Dir(wsRoot), "exec-spool"))
	if err := rs.EnableExecSpool(spoolDir, 0, 0); err != nil {
		log.Fatalf("[runner] exec spool: %v", err)
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           rs.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("[runner] listening on %s (version=%s)", addr, version)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[runner] serve failed: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("[runner] shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
}

func runEnroll(args []string) error {
	fs := flag.NewFlagSet("enroll", flag.ExitOnError)
	panel := fs.String("panel", envOr("SUNCROW_PANEL_URL", ""), "panel agent-link base URL (https://host:8443)")
	token := fs.String("token", envOr("SUNCROW_ENROLL_TOKEN", ""), "one-time enrollment token")
	tokenFile := fs.String("token-file", envOr("SUNCROW_ENROLL_TOKEN_FILE", ""), "read the enrollment token from this file ('-' for stdin)")
	caPin := fs.String("ca-fingerprint", envOr("SUNCROW_PANEL_CA_FINGERPRINT", ""), "pinned sha256:<hex> agent-link CA fingerprint")
	dataDir := fs.String("data-dir", envOr("SUNCROW_AGENT_DATA_DIR", defaultAgentDataDir()), "agent identity/data directory")
	mode := fs.String("execution-mode", envOr("SUNCROW_EXECUTION_MODE", "tunnel"), "worker or tunnel")
	channel := fs.String("build-channel", "modern", "modern or legacy")
	serverName := fs.String("server-name", envOr("SUNCROW_AGENT_SERVER_NAME", ""), "TLS server name (defaults to the --panel host)")
	labelsRaw := fs.String("labels", envOr("SUNCROW_AGENT_LABELS", ""), "comma-separated scheduling labels, e.g. network=office")
	capacity := fs.Int("capacity", envInt("SUNCROW_AGENT_CAPACITY"), "reported capacity (0 uses the node record)")
	backend := fs.String("backend", strings.TrimSpace(os.Getenv("SUNCROW_RUNNER_BACKEND")), "worker backend (docker or kubernetes)")
	egressListen := fs.String("egress-listen", envOr("SUNCROW_EGRESS_BRIDGE_ADDR", ""), "worker task egress listener (e.g. 0.0.0.0:0; empty disables)")
	egressAdvertise := fs.String("egress-advertise", envOr("SUNCROW_EGRESS_BRIDGE_ADVERTISE", ""), "hostname/IP task containers use to reach the egress bridge (no port)")
	proxy := fs.String("proxy", envOr("SUNCROW_CONNECT_PROXY", ""), "outbound proxy for agent link (socks5://, socks5h://, http://, https://, or direct)")
	persistProxy := fs.Bool("persist-proxy", false, "persist the outbound proxy in agent.json for later link/service runs")
	pf := registerPivotFlags(fs)
	runAfter := fs.Bool("run", true, "start the persistent link after enrollment")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *persistProxy && strings.TrimSpace(*proxy) == "" {
		return fmt.Errorf("--persist-proxy requires --proxy or SUNCROW_CONNECT_PROXY")
	}
	if err := secureAgentDataDir(*dataDir); err != nil {
		return fmt.Errorf("secure agent data directory: %w", err)
	}
	if *tokenFile == "-" {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 16<<10))
		if err != nil {
			return fmt.Errorf("read token from stdin: %w", err)
		}
		*token = strings.TrimSpace(string(raw))
		*tokenFile = ""
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	identity, err := linkclient.Enroll(ctx, linkclient.EnrollOptions{
		PanelURL:      *panel,
		Token:         *token,
		TokenFile:     *tokenFile,
		CAPin:         *caPin,
		DataDir:       *dataDir,
		ExecutionMode: *mode,
		BuildChannel:  *channel,
		ServerName:    *serverName,
		Version:       version,
		Labels:        parseAgentLabels(*labelsRaw),
		Capacity:      *capacity,
		Backend:       *backend,
		Proxy:         *proxy,
		PersistProxy:  *persistProxy,
	})
	if err != nil {
		return err
	}
	log.Printf("[agent] enrolled runner=%s name=%s mode=%s channel=%s data=%s",
		identity.RunnerID, identity.Name, identity.ExecutionMode, identity.BuildChannel, *dataDir)
	if strings.TrimSpace(*proxy) != "" {
		log.Printf("[agent] outbound proxy %s (persisted=%t)", link.RedactProxy(*proxy), *persistProxy)
	}
	if !*runAfter {
		return nil
	}
	pivotOpts, err := pf.options()
	if err != nil {
		return err
	}
	log.Printf("[agent] waiting for operator approval, then starting the persistent link")
	return linkclient.Run(ctx, linkclient.RunOptions{
		DataDir:         *dataDir,
		ServerName:      *serverName,
		Version:         version,
		StartedAt:       time.Now(),
		EgressListen:    *egressListen,
		EgressAdvertise: *egressAdvertise,
		Proxy:           *proxy,
		WorkerRunner: func(ctx context.Context) (http.Handler, error) {
			return linkWorkerRunner(ctx, *dataDir)
		},
		Pivot: pivotOpts,
	})
}

func runLink(args []string) error {
	fs := flag.NewFlagSet("link", flag.ExitOnError)
	dataDir := fs.String("data-dir", envOr("SUNCROW_AGENT_DATA_DIR", defaultAgentDataDir()), "agent identity/data directory")
	serverName := fs.String("server-name", envOr("SUNCROW_AGENT_SERVER_NAME", ""), "TLS server name (defaults to the stored panel host)")
	egressListen := fs.String("egress-listen", envOr("SUNCROW_EGRESS_BRIDGE_ADDR", ""), "worker task egress listener (e.g. 0.0.0.0:0; empty disables)")
	egressAdvertise := fs.String("egress-advertise", envOr("SUNCROW_EGRESS_BRIDGE_ADVERTISE", ""), "hostname/IP task containers use to reach the egress bridge (no port)")
	proxy := fs.String("proxy", envOr("SUNCROW_CONNECT_PROXY", ""), "outbound proxy for agent link (socks5://, socks5h://, http://, https://, or direct)")
	persistProxy := fs.Bool("persist-proxy", false, "persist the outbound proxy in agent.json")
	pf := registerPivotFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := secureAgentDataDir(*dataDir); err != nil {
		return fmt.Errorf("secure agent data directory: %w", err)
	}
	if *persistProxy {
		if strings.TrimSpace(*proxy) == "" {
			return fmt.Errorf("--persist-proxy requires --proxy or SUNCROW_CONNECT_PROXY")
		}
		if err := linkclient.SaveConnectProxy(*dataDir, *proxy); err != nil {
			return err
		}
	}
	pivotOpts, err := pf.options()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return linkclient.Run(ctx, linkclient.RunOptions{
		DataDir:         *dataDir,
		ServerName:      *serverName,
		Version:         version,
		StartedAt:       time.Now(),
		EgressListen:    *egressListen,
		EgressAdvertise: *egressAdvertise,
		Proxy:           *proxy,
		WorkerRunner: func(ctx context.Context) (http.Handler, error) {
			return linkWorkerRunner(ctx, *dataDir)
		},
		Pivot: pivotOpts,
	})
}

// linkWorkerRunner builds the worker's existing runner API for link transport.
// The handler is only served inside the authenticated yamux session; it does
// not add a TCP listener on the agent host.
func linkWorkerRunner(ctx context.Context, dataDir string) (http.Handler, error) {
	backend, err := buildBackend()
	if err != nil {
		return nil, err
	}
	if n, err := backend.Recover(ctx); err != nil {
		log.Printf("[agent] runner recovery: %v", err)
	} else if n > 0 {
		log.Printf("[agent] runner recovered %d task(s)", n)
	}
	runner, err := sandbox.NewRunnerServer(sandbox.LinkRunnerToken, version, backend)
	if err != nil {
		return nil, err
	}
	runner.EnableTaskFS(envOr(sandbox.EnvWorkspaceRoot, sandbox.DefaultWorkspaceRoot))
	if err := runner.EnableExecSpool(filepath.Join(dataDir, "exec-spool"), 0, 0); err != nil {
		return nil, fmt.Errorf("exec spool: %w", err)
	}
	startOrphanNetworkSweeper(ctx, backend, "agent")
	return runner.Handler(), nil
}

const orphanNetworkSweepInterval = 5 * time.Minute

func startOrphanNetworkSweeper(ctx context.Context, backend sandbox.Backend, logPrefix string) {
	sweeper, ok := backend.(sandbox.OrphanNetworkSweeper)
	if !ok {
		return
	}
	sweep := func() {
		sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		count, err := sweeper.SweepOrphanNetworks(sctx)
		if err != nil {
			log.Printf("[%s] orphan task network sweep: %v", logPrefix, err)
			return
		}
		if count > 0 {
			log.Printf("[%s] removed %d orphan task network(s)", logPrefix, count)
		}
	}
	sweep()
	go func() {
		ticker := time.NewTicker(orphanNetworkSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sweep()
			}
		}
	}()
}

func defaultAgentDataDir() string {
	if runtime.GOOS == "windows" {
		return `C:\ProgramData\Suncrow\agent`
	}
	return filepath.Join("/", "var", "lib", "suncrow", "agent")
}

func parseAgentLabels(raw string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(raw, ",") {
		key, value, ok := strings.Cut(part, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if ok && key != "" && value != "" {
			out[key] = value
		}
	}
	return out
}
