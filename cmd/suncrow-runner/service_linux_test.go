//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallServiceRejectsProxyWithoutPersist(t *testing.T) {
	t.Setenv("SUNCROW_CONNECT_PROXY", "")
	dir := t.TempDir()
	err := installAgentService([]string{
		"--data-dir", dir,
		"--service-name", "suncrow-agent-proxy-test",
		"--proxy", "socks5://ops:secret@proxy.example:1080",
	})
	if err == nil || !strings.Contains(err.Error(), "does not store proxy credentials") {
		t.Fatalf("installAgentService(proxy without persist) = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "agent.json")); !os.IsNotExist(statErr) {
		t.Fatalf("agent.json written despite rejected proxy: %v", statErr)
	}
	if _, statErr := os.Stat("/etc/systemd/system/suncrow-agent-proxy-test.service"); !os.IsNotExist(statErr) {
		t.Fatalf("systemd unit written despite rejected proxy: %v", statErr)
	}
}

func TestInstallServiceRejectsPersistWithoutProxy(t *testing.T) {
	t.Setenv("SUNCROW_CONNECT_PROXY", "")
	err := installAgentService([]string{
		"--data-dir", t.TempDir(),
		"--service-name", "suncrow-agent-proxy-test",
		"--persist-proxy",
	})
	if err == nil || !strings.Contains(err.Error(), "--persist-proxy requires --proxy") {
		t.Fatalf("installAgentService(persist without proxy) = %v", err)
	}
}

func TestInstallServiceRejectsInvalidProxyBeforeWriting(t *testing.T) {
	t.Setenv("SUNCROW_CONNECT_PROXY", "")
	dir := t.TempDir()
	err := installAgentService([]string{
		"--data-dir", dir,
		"--service-name", "suncrow-agent-proxy-test",
		"--proxy", "ftp://ops:secret@proxy.example:21",
		"--persist-proxy",
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported proxy scheme") {
		t.Fatalf("installAgentService(invalid proxy) = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "agent.json")); !os.IsNotExist(statErr) {
		t.Fatalf("agent.json written despite invalid proxy: %v", statErr)
	}
	if _, statErr := os.Stat("/etc/systemd/system/suncrow-agent-proxy-test.service"); !os.IsNotExist(statErr) {
		t.Fatalf("systemd unit written despite invalid proxy: %v", statErr)
	}
}
