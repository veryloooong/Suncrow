package main

import (
	"path/filepath"
	"testing"
)

func TestSafePurgePathRejectsBroadPaths(t *testing.T) {
	for _, raw := range []string{"", "/", "/var", filepath.VolumeName("/")} {
		if raw == "" {
			continue
		}
		if _, err := safePurgePath("test", raw); err == nil {
			t.Fatalf("safePurgePath(%q) accepted a too-broad path", raw)
		}
	}
	for _, raw := range []string{"/var/lib/suncrow/agent", "/app/data/tasks"} {
		if _, err := safePurgePath("test", raw); err != nil {
			t.Fatalf("safePurgePath(%q) rejected a valid path: %v", raw, err)
		}
	}
}

func TestRequirePurgeConfirmation(t *testing.T) {
	if err := requirePurgeConfirmation(false, "state"); err == nil {
		t.Fatal("purge without --yes must be refused")
	}
	if err := requirePurgeConfirmation(true, "state"); err != nil {
		t.Fatalf("purge with --yes refused: %v", err)
	}
}
