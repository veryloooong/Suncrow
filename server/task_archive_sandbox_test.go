package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/LCUstiEcho/suncrow/sandbox"
)

type archiveSandboxStub struct {
	deletes []string
	err     error
}

func (c *archiveSandboxStub) Health(context.Context) (sandbox.HealthResponse, error) {
	return sandbox.HealthResponse{OK: true, Docker: true}, nil
}

func (c *archiveSandboxStub) Exec(context.Context, string, sandbox.ExecRequest) (sandbox.ExecResponse, error) {
	return sandbox.ExecResponse{}, errors.New("unexpected Exec")
}

func (c *archiveSandboxStub) Kill(_ context.Context, taskID string) (sandbox.KillResponse, error) {
	return sandbox.KillResponse{Killed: true}, nil
}

func (c *archiveSandboxStub) Delete(_ context.Context, taskID string) (sandbox.DeleteResponse, error) {
	c.deletes = append(c.deletes, taskID)
	if c.err != nil {
		return sandbox.DeleteResponse{}, c.err
	}
	return sandbox.DeleteResponse{Deleted: true}, nil
}

func TestReleaseTaskSandboxForArchive(t *testing.T) {
	t.Run("required releases resources", func(t *testing.T) {
		stub := &archiveSandboxStub{}
		s := &Server{sandboxMode: sandbox.ModeRequired, sandboxClient: stub}
		if err := s.releaseTaskSandboxForArchive("42"); err != nil {
			t.Fatalf("releaseTaskSandboxForArchive: %v", err)
		}
		if len(stub.deletes) != 1 || stub.deletes[0] != "42" {
			t.Fatalf("deletes = %v, want [42]", stub.deletes)
		}
	})

	t.Run("missing sandbox is not a warning", func(t *testing.T) {
		stub := &archiveSandboxStub{err: sandbox.ErrNotFound}
		s := &Server{sandboxMode: sandbox.ModeRequired, sandboxClient: stub}
		if err := s.releaseTaskSandboxForArchive("42"); err != nil {
			t.Fatalf("ErrNotFound should be ignored, got %v", err)
		}
	})

	t.Run("failure is returned for archive warning", func(t *testing.T) {
		stub := &archiveSandboxStub{err: errors.New("docker remove failed")}
		s := &Server{sandboxMode: sandbox.ModeRequired, sandboxClient: stub}
		err := s.releaseTaskSandboxForArchive("42")
		if err == nil || !strings.Contains(err.Error(), "docker remove failed") {
			t.Fatalf("release error = %v, want docker remove failed", err)
		}
	})

	t.Run("sandbox off is a no-op", func(t *testing.T) {
		stub := &archiveSandboxStub{}
		s := &Server{sandboxMode: sandbox.ModeOff, sandboxClient: stub}
		if err := s.releaseTaskSandboxForArchive("42"); err != nil {
			t.Fatalf("sandbox off release: %v", err)
		}
		if len(stub.deletes) != 0 {
			t.Fatalf("deletes = %v, want none when sandbox is off", stub.deletes)
		}
	})
}
