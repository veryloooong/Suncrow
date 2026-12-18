package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/LCUstiEcho/suncrow/agent"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

func (s *Server) sandboxEnabled() bool {
	return s.sandboxClient != nil && s.sandboxMode == sandbox.ModeRequired
}

func (s *Server) sandboxModeValue() string {
	if s.sandboxMode == "" {
		return sandbox.ModeOff
	}
	return s.sandboxMode
}

func (s *Server) sandboxStatus(w http.ResponseWriter, r *http.Request) {
	if !s.sandboxEnabled() {
		writeJSON(w, http.StatusOK, sandbox.SandboxStatusResponse{
			Mode:        s.sandboxModeValue(),
			CollectedAt: time.Now().UTC().Format(time.RFC3339),
			Runners:     []sandbox.SandboxRunnerStatus{},
		})
		return
	}
	reporter, ok := s.sandboxClient.(SandboxAdminStatus)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "sandbox management is not supported by the configured sandbox client")
		return
	}
	withStats := r.URL.Query().Get("stats") == "1"
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	resp, err := reporter.SandboxStatus(ctx, withStats)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "failed to load sandbox status: "+err.Error())
		return
	}
	resp.Mode = s.sandboxMode
	if resp.Runners == nil {
		resp.Runners = []sandbox.SandboxRunnerStatus{}
	}
	if resp.CollectedAt == "" {
		resp.CollectedAt = time.Now().UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) taskSandboxStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, ok := s.m.Task(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	status := s.resolvedTaskStatus(t)
	if !s.sandboxEnabled() {
		writeJSON(w, http.StatusOK, sandbox.SandboxTaskStatusResponse{
			TaskID:     id,
			TaskStatus: status,
			Mode:       s.sandboxModeValue(),
			Available:  false,
			Containers: []sandbox.SandboxContainerInfo{},
		})
		return
	}
	reporter, ok := s.sandboxClient.(SandboxAdminStatus)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "sandbox management is not supported by the configured sandbox client")
		return
	}
	withStats := r.URL.Query().Get("stats") != "0"
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	resp, err := reporter.TaskSandbox(ctx, id, withStats)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "failed to load task sandbox status: "+err.Error())
		return
	}
	resp.TaskID = id
	resp.TaskStatus = status
	resp.Mode = s.sandboxModeValue()
	if resp.Containers == nil {
		resp.Containers = []sandbox.SandboxContainerInfo{}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) recreateTaskSandbox(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, ok := s.m.Task(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if !s.sandboxEnabled() {
		writeErr(w, http.StatusBadRequest, "sandbox is not enabled")
		return
	}
	var req struct {
		PauseTask      bool `json:"pause_task"`
		ClearWorkspace bool `json:"clear_workspace"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := dec.Decode(&req); err != nil && err != io.EOF {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if s.resolvedTaskStatus(t) == "running" {
		if !req.PauseTask {
			writeErr(w, http.StatusConflict, "task is running; set pause_task=true to pause it before rebuilding the sandbox")
			return
		}
		if _, err := s.applyTaskControlWithCause(t, "pause", agent.AbortPausedByUser); err != nil {
			writeErr(w, http.StatusConflict, "cannot pause task: "+err.Error())
			return
		}
	}
	op, ok := s.sandboxClient.(SandboxAdminOperator)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "sandbox management is not supported by the configured sandbox client")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := op.RecreateTaskSandbox(ctx, id, req.ClearWorkspace); err != nil {
		switch {
		case errors.Is(err, sandbox.ErrNotFound):
			writeErr(w, http.StatusNotFound, "no sandbox containers found for this task")
		case errors.Is(err, sandbox.ErrUnsupported):
			writeErr(w, http.StatusNotImplemented, err.Error())
		default:
			writeErr(w, http.StatusInternalServerError, "failed to rebuild sandbox: "+err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, sandbox.SandboxTaskRecreateResponse{
		OK:             true,
		TaskID:         id,
		ClearWorkspace: req.ClearWorkspace,
	})
}

func (s *Server) deleteTaskSandbox(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, ok := s.m.Task(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if !s.sandboxEnabled() {
		writeErr(w, http.StatusBadRequest, "sandbox is not enabled")
		return
	}
	pauseTask := r.URL.Query().Get("pause_task") == "1" || r.URL.Query().Get("pause_task") == "true"
	if !pauseTask && r.Body != nil {
		var req struct {
			PauseTask bool `json:"pause_task"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err == nil && req.PauseTask {
			pauseTask = true
		}
	}
	if s.resolvedTaskStatus(t) == "running" {
		if !pauseTask {
			writeErr(w, http.StatusConflict, "task is running; set pause_task=true to pause it before removing the sandbox")
			return
		}
		if _, err := s.applyTaskControlWithCause(t, "pause", agent.AbortPausedByUser); err != nil {
			writeErr(w, http.StatusConflict, "cannot pause task: "+err.Error())
			return
		}
	}
	op, ok := s.sandboxClient.(SandboxAdminOperator)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "sandbox management is not supported by the configured sandbox client")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := op.DeleteTaskSandbox(ctx, id); err != nil {
		if errors.Is(err, sandbox.ErrUnsupported) {
			writeErr(w, http.StatusNotImplemented, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, "failed to remove sandbox: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "task_id": id})
}

func (s *Server) pruneSandboxes(w http.ResponseWriter, r *http.Request) {
	if !s.sandboxEnabled() {
		writeErr(w, http.StatusBadRequest, "sandbox is not enabled")
		return
	}
	op, ok := s.sandboxClient.(SandboxAdminOperator)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "sandbox management is not supported by the configured sandbox client")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	res, err := op.PruneSandboxes(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "failed to prune sandboxes: "+err.Error())
		return
	}
	if res.Errors == nil {
		res.Errors = []string{}
	}
	writeJSON(w, http.StatusOK, res)
}
