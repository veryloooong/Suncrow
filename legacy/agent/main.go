// Command suncrow-runner-legacy is the Go 1.20 tunnel-only agent build for
// Windows Server 2008 R2 SP1 / 2012 R2. It speaks the same link protocol,
// performs the same enrollment, and enforces the same egress scope as the
// modern runner. Execution (worker), pivot listeners and TaskFS are omitted.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	agent "github.com/LCUstiEcho/suncrow-legacy-agent/agent"
	"github.com/LCUstiEcho/suncrow-legacy-agent/link"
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
		case "uninstall-service":
			if err := uninstallAgentService(os.Args[2:]); err != nil {
				log.Fatalf("[agent-service] uninstall: %v", err)
			}
			return
		case "version", "-version", "--version":
			fmt.Printf("%s (legacy/%s)\n", version, runtime.Version())
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q; expected enroll, link, install-service, uninstall-service or version\n", os.Args[1])
			os.Exit(2)
		}
	}
	fmt.Fprintln(os.Stderr, "the legacy agent is tunnel-only; run 'enroll' or 'install-service', not the runner HTTP server")
	os.Exit(2)
}

func runEnroll(args []string) error {
	fs := flag.NewFlagSet("enroll", flag.ExitOnError)
	panel := fs.String("panel", envOr("SUNCROW_PANEL_URL", ""), "panel agent-link base URL (https://host:8443)")
	token := fs.String("token", envOr("SUNCROW_ENROLL_TOKEN", ""), "one-time enrollment token")
	tokenFile := fs.String("token-file", envOr("SUNCROW_ENROLL_TOKEN_FILE", ""), "read the enrollment token from this file ('-' for stdin)")
	caPin := fs.String("ca-fingerprint", envOr("SUNCROW_PANEL_CA_FINGERPRINT", ""), "pinned sha256:<hex> agent-link CA fingerprint")
	dataDir := fs.String("data-dir", envOr("SUNCROW_AGENT_DATA_DIR", defaultAgentDataDir()), "agent identity/data directory")
	mode := fs.String("execution-mode", "tunnel", "must be tunnel; the legacy build has no worker")
	channel := fs.String("build-channel", "legacy", "must be legacy")
	serverName := fs.String("server-name", envOr("SUNCROW_AGENT_SERVER_NAME", ""), "TLS server name (defaults to the --panel host)")
	labelsRaw := fs.String("labels", envOr("SUNCROW_AGENT_LABELS", ""), "comma-separated scheduling labels, e.g. network=office")
	capacity := fs.Int("capacity", envInt("SUNCROW_AGENT_CAPACITY"), "reported capacity (0 uses the node record)")
	proxy := fs.String("proxy", envOr("SUNCROW_CONNECT_PROXY", ""), "outbound proxy for agent link (socks5://, socks5h://, http://, https://, or direct)")
	persistProxy := fs.Bool("persist-proxy", false, "persist the outbound proxy in agent.json for later link/service runs")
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
	identity, err := agent.Enroll(ctx, agent.EnrollOptions{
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
	log.Printf("[agent] waiting for operator approval, then starting the persistent link")
	return agent.Run(ctx, agent.RunOptions{
		DataDir:    *dataDir,
		ServerName: *serverName,
		Version:    version,
		StartedAt:  time.Now(),
		Proxy:      *proxy,
	})
}

func runLink(args []string) error {
	fs := flag.NewFlagSet("link", flag.ExitOnError)
	dataDir := fs.String("data-dir", envOr("SUNCROW_AGENT_DATA_DIR", defaultAgentDataDir()), "agent identity/data directory")
	serverName := fs.String("server-name", envOr("SUNCROW_AGENT_SERVER_NAME", ""), "TLS server name (defaults to the stored panel host)")
	proxy := fs.String("proxy", envOr("SUNCROW_CONNECT_PROXY", ""), "outbound proxy for agent link (socks5://, socks5h://, http://, https://, or direct)")
	persistProxy := fs.Bool("persist-proxy", false, "persist the outbound proxy in agent.json")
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
		if err := agent.SaveConnectProxy(*dataDir, *proxy); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return agent.Run(ctx, agent.RunOptions{
		DataDir:    *dataDir,
		ServerName: *serverName,
		Version:    version,
		StartedAt:  time.Now(),
		Proxy:      *proxy,
	})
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
