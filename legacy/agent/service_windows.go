//go:build windows

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	agent "github.com/LCUstiEcho/suncrow-legacy-agent/agent"
)

const defaultServiceName = "SuncrowAgent"

func runningAsWindowsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

func runAgentService() error {
	return svc.Run(defaultServiceName, &agentServiceHandler{})
}

type agentServiceHandler struct{}

func (h *agentServiceHandler) Execute(args []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}

	fs := flag.NewFlagSet("service", flag.ContinueOnError)
	dataDir := fs.String("data-dir", defaultAgentDataDir(), "agent identity/data directory")
	serverName := fs.String("server-name", "", "TLS server name")
	if err := fs.Parse(serviceFlagArgs(args)); err != nil {
		log.Printf("[agent-service] invalid service arguments: %v", err)
		return false, 1
	}
	if err := secureAgentDataDir(*dataDir); err != nil {
		log.Printf("[agent-service] secure data directory: %v", err)
		return false, 1
	}
	if err := openServiceLog(*dataDir); err != nil {
		return false, 1
	}
	log.Printf("[agent-service] starting name=%s data=%s legacy=%s", defaultServiceName, *dataDir, version)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- agent.Run(ctx, agent.RunOptions{
			DataDir:    *dataDir,
			ServerName: *serverName,
			Version:    version,
			StartedAt:  time.Now(),
		})
	}()

	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case req := <-requests:
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case err := <-done:
					if err != nil && ctx.Err() == nil {
						log.Printf("[agent-service] stopped with error: %v", err)
						return false, 1
					}
				case <-time.After(10 * time.Second):
					log.Printf("[agent-service] stop timed out")
				}
				return false, 0
			}
		case err := <-done:
			if err != nil {
				log.Printf("[agent-service] link failed: %v", err)
				return false, 1
			}
			return false, 0
		}
	}
}

// serviceFlagArgs drops the service name and optional "link" verb that SCM
// passes to svc.Handler.Execute.
func serviceFlagArgs(args []string) []string {
	rest := args
	if len(rest) > 0 && rest[0] == defaultServiceName {
		rest = rest[1:]
	}
	if len(rest) > 0 && rest[0] == "link" {
		rest = rest[1:]
	}
	return rest
}

func openServiceLog(dataDir string) error {
	if dataDir == "" {
		return fmt.Errorf("agent data directory is empty")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dataDir, "agent.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	return nil
}

func installAgentService(args []string) error {
	fs := flag.NewFlagSet("install-service", flag.ExitOnError)
	dataDir := fs.String("data-dir", envOr("SUNCROW_AGENT_DATA_DIR", defaultAgentDataDir()), "agent identity/data directory")
	serverName := fs.String("server-name", envOr("SUNCROW_AGENT_SERVER_NAME", ""), "TLS server name")
	proxy := fs.String("proxy", envOr("SUNCROW_CONNECT_PROXY", ""), "outbound proxy to persist in agent.json for the service")
	persistProxy := fs.Bool("persist-proxy", false, "persist --proxy in agent.json before installing the service")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*proxy) != "" && !*persistProxy {
		return fmt.Errorf("install-service does not store proxy credentials in the service command line; rerun with --persist-proxy to save it in agent.json")
	}
	if *persistProxy && strings.TrimSpace(*proxy) == "" {
		return fmt.Errorf("--persist-proxy requires --proxy or SUNCROW_CONNECT_PROXY")
	}
	if err := secureAgentDataDir(*dataDir); err != nil {
		return fmt.Errorf("secure agent data directory: %w", err)
	}
	for _, name := range []string{"agent.json", "agent.crt", "agent.key", "ca.crt"} {
		if _, err := os.Stat(filepath.Join(*dataDir, name)); err != nil {
			return fmt.Errorf("agent identity is incomplete (%s): run 'enroll --run=false' first", name)
		}
	}
	if *persistProxy {
		if err := agent.SaveConnectProxy(*dataDir, *proxy); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	serviceArgs := []string{"link", "--data-dir", *dataDir}
	if *serverName != "" {
		serviceArgs = append(serviceArgs, "--server-name", *serverName)
	}
	s, err := m.CreateService(defaultServiceName, exe, mgr.Config{
		DisplayName: "Suncrow Proxy Agent (legacy)",
		Description: "Tunnel-only Suncrow proxy agent for Windows Server 2008 R2 SP1 / 2012 R2.",
		StartType:   mgr.StartAutomatic,
	}, serviceArgs...)
	if err != nil {
		return fmt.Errorf("create service %s: %w", defaultServiceName, err)
	}
	defer s.Close()
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}, 86400); err != nil {
		log.Printf("[agent-service] recovery actions: %v", err)
	}
	log.Printf("[agent-service] installed %s; start with: sc start %s", defaultServiceName, defaultServiceName)
	return nil
}

func uninstallAgentService(args []string) error {
	fs := flag.NewFlagSet("uninstall-service", flag.ExitOnError)
	dataDir := fs.String("data-dir", envOr("SUNCROW_AGENT_DATA_DIR", defaultAgentDataDir()), "agent identity/data directory")
	purge := fs.Bool("purge", false, "also delete the agent identity and local state")
	yes := fs.Bool("yes", false, "confirm --purge deletion")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *purge && !*yes {
		return fmt.Errorf("refusing to delete %s without --yes", *dataDir)
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(defaultServiceName)
	if err != nil {
		return fmt.Errorf("open service %s: %w", defaultServiceName, err)
	}
	status, err := s.Query()
	if err == nil && status.State != svc.Stopped {
		if _, err := s.Control(svc.Stop); err != nil {
			s.Close()
			return fmt.Errorf("stop service %s: %w", defaultServiceName, err)
		}
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			status, err = s.Query()
			if err == nil && status.State == svc.Stopped {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	if err := s.Delete(); err != nil {
		s.Close()
		return fmt.Errorf("delete service %s: %w", defaultServiceName, err)
	}
	s.Close()
	log.Printf("[agent-service] removed %s", defaultServiceName)
	if !*purge {
		return nil
	}
	clean := filepath.Clean(strings.TrimSpace(*dataDir))
	if clean == "" || clean == "." || clean == string(filepath.Separator) {
		return fmt.Errorf("refusing to purge over-broad path %q", *dataDir)
	}
	if err := os.RemoveAll(clean); err != nil {
		return fmt.Errorf("purge %s: %w", clean, err)
	}
	log.Printf("[agent-service] purged %s", clean)
	return nil
}
