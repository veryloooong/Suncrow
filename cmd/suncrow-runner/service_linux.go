//go:build linux

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/agent/linkclient"
)

func runningAsWindowsService() bool { return false }

func runAgentService() error {
	return errors.New("Windows service mode is only available on Windows")
}

var unitNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func installAgentService(args []string) error {
	fs := flag.NewFlagSet("install-service", flag.ContinueOnError)
	dataDir := fs.String("data-dir", defaultAgentDataDir(), "agent identity/data directory")
	serviceName := fs.String("service-name", "suncrow-agent", "systemd unit name")
	binary := fs.String("binary", "", "agent binary path (defaults to the running executable)")
	user := fs.String("user", "root", "system user to run the agent as (empty keeps systemd's default)")
	egressListen := fs.String("egress-listen", os.Getenv("SUNCROW_EGRESS_BRIDGE_ADDR"), "worker task egress listener")
	egressAdvertise := fs.String("egress-advertise", os.Getenv("SUNCROW_EGRESS_BRIDGE_ADVERTISE"), "hostname/IP task containers use to reach the egress bridge")
	proxy := fs.String("proxy", envOr("SUNCROW_CONNECT_PROXY", ""), "outbound proxy to persist in agent.json for the service")
	persistProxy := fs.Bool("persist-proxy", false, "persist --proxy in agent.json before installing the service")
	pf := registerPivotFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*proxy) != "" && !*persistProxy {
		return errors.New("install-service does not store proxy credentials in the systemd unit; rerun with --persist-proxy to save it in agent.json")
	}
	if *persistProxy && strings.TrimSpace(*proxy) == "" {
		return errors.New("--persist-proxy requires --proxy or SUNCROW_CONNECT_PROXY")
	}
	pivotArgs, err := pf.serviceArgs()
	if err != nil {
		return err
	}
	name := strings.TrimSpace(*serviceName)
	if !unitNamePattern.MatchString(name) {
		return fmt.Errorf("invalid service name %q", name)
	}
	bin := strings.TrimSpace(*binary)
	if bin == "" {
		self, err := os.Executable()
		if err != nil {
			return fmt.Errorf("resolve executable: %w", err)
		}
		bin = self
	}
	if resolved, err := filepath.Abs(bin); err == nil {
		bin = resolved
	}
	if _, err := os.Stat(bin); err != nil {
		return fmt.Errorf("agent binary: %w", err)
	}
	dir := strings.TrimSpace(*dataDir)
	if dir == "" {
		return errors.New("--data-dir is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	if *persistProxy {
		if err := linkclient.SaveConnectProxy(dir, *proxy); err != nil {
			return err
		}
	}
	command := []string{quoteSystemd(bin), "link", "--data-dir", quoteSystemd(dir)}
	if listen := strings.TrimSpace(*egressListen); listen != "" {
		command = append(command, "--egress-listen", quoteSystemd(listen))
	}
	if advertise := strings.TrimSpace(*egressAdvertise); advertise != "" {
		command = append(command, "--egress-advertise", quoteSystemd(advertise))
	}
	for _, arg := range pivotArgs {
		command = append(command, quoteSystemd(arg))
	}
	var unit strings.Builder
	unit.WriteString("[Unit]\n")
	unit.WriteString("Description=Suncrow remote agent (" + name + ")\n")
	unit.WriteString("After=network-online.target\nWants=network-online.target\n\n")
	unit.WriteString("[Service]\nType=simple\n")
	if user := strings.TrimSpace(*user); user != "" {
		unit.WriteString("User=" + user + "\n")
	}
	unit.WriteString("ExecStart=" + strings.Join(command, " ") + "\n")
	unit.WriteString("Restart=always\nRestartSec=3\nLimitNOFILE=65536\n\n")
	unit.WriteString("[Install]\nWantedBy=multi-user.target\n")
	path := filepath.Join("/etc/systemd/system", name+".service")
	if err := os.WriteFile(path, []byte(unit.String()), 0o644); err != nil {
		return fmt.Errorf("write unit %s: %w", path, err)
	}
	if err := runSystemctl("daemon-reload"); err != nil {
		return err
	}
	if err := runSystemctl("enable", "--now", name); err != nil {
		return err
	}
	fmt.Printf("installed %s\n", path)
	return nil
}

func uninstallAgentService(args []string) error {
	fs := flag.NewFlagSet("uninstall-service", flag.ContinueOnError)
	serviceName := fs.String("service-name", "suncrow-agent", "systemd unit name")
	dataDir := fs.String("data-dir", envOr("SUNCROW_AGENT_DATA_DIR", defaultAgentDataDir()), "agent identity/data directory")
	purge := fs.Bool("purge", false, "also delete runner containers, task data, and the agent identity directory")
	yes := fs.Bool("yes", false, "confirm --purge deletion")
	if err := fs.Parse(args); err != nil {
		return err
	}
	name := strings.TrimSpace(*serviceName)
	if !unitNamePattern.MatchString(name) {
		return fmt.Errorf("invalid service name %q", name)
	}
	if *purge {
		if err := requirePurgeConfirmation(*yes, "the systemd service and local runner state"); err != nil {
			return err
		}
	}
	_ = runSystemctl("disable", "--now", name)
	path := filepath.Join("/etc/systemd/system", name+".service")
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove unit %s: %w", path, err)
	}
	if err := runSystemctl("daemon-reload"); err != nil {
		return err
	}
	if !*purge {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return purgeLocalState(ctx, *dataDir)
}

func runSystemctl(args ...string) error {
	cmd := exec.Command("systemctl", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("systemctl %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

// quoteSystemd quotes one ExecStart argument if it contains whitespace or
// shell-sensitive characters. systemd uses C-style escaping inside quotes.
func quoteSystemd(value string) string {
	if value != "" && !strings.ContainsAny(value, " \t\n\"'\\$%") {
		return value
	}
	return strconv.Quote(value)
}
