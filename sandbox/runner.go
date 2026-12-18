package sandbox

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// Backend is the container lifecycle backend used by RunnerServer (DockerBackend in production,
// fake backend in unit tests).
type Backend interface {
	Ping(ctx context.Context) error
	Recover(ctx context.Context) (int, error)
	WorkerCount() int
	Exec(ctx context.Context, taskID string, req ExecRequest) (ExecResponse, error)
	Kill(ctx context.Context, taskID string) error
	Delete(ctx context.Context, taskID string) error
}

// RunnerServer implements the pinned HTTP API from CONTRACT.md §3.
type RunnerServer struct {
	token   string
	version string
	backend Backend
	mux     *http.ServeMux
	taskFS  *TaskFSStore
	execs   *execResultCache
	spool   *execSpool
}

// NewRunnerServer builds an authenticated RunnerServer. Empty token is refused.
func NewRunnerServer(token, version string, backend Backend) (*RunnerServer, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("SUNCROW_RUNNER_TOKEN is required")
	}
	if version == "" {
		version = "dev"
	}
	rs := &RunnerServer{
		token:   token,
		version: version,
		backend: backend,
		mux:     http.NewServeMux(),
		execs:   newExecResultCache(defaultExecCacheTTL, defaultExecCacheMaxEntries, defaultExecCacheMaxBytes),
	}
	rs.mux.HandleFunc("GET /v1/health", rs.withAuth(rs.handleHealth))
	rs.mux.HandleFunc("POST /v1/tasks/{id}/exec", rs.withAuth(rs.handleExec))
	rs.mux.HandleFunc("POST /v1/tasks/{id}/kill", rs.withAuth(rs.handleKill))
	rs.mux.HandleFunc("DELETE /v1/tasks/{id}", rs.withAuth(rs.handleDelete))
	rs.mux.HandleFunc("GET /v1/tasks/{id}/fs/stat", rs.withAuth(rs.handleTaskFSStat))
	rs.mux.HandleFunc("GET /v1/tasks/{id}/fs/list", rs.withAuth(rs.handleTaskFSList))
	rs.mux.HandleFunc("GET /v1/tasks/{id}/fs/read", rs.withAuth(rs.handleTaskFSRead))
	rs.mux.HandleFunc("PUT /v1/tasks/{id}/fs/write", rs.withAuth(rs.handleTaskFSWrite))
	rs.mux.HandleFunc("POST /v1/tasks/{id}/fs/mkdir", rs.withAuth(rs.handleTaskFSMkdir))
	rs.mux.HandleFunc("GET /v1/sandbox", rs.withAuth(rs.handleSandboxInventory))
	rs.mux.HandleFunc("POST /v1/sandbox/prune", rs.withAuth(rs.handlePruneSandboxes))
	rs.mux.HandleFunc("GET /v1/tasks/{id}/sandbox", rs.withAuth(rs.handleTaskSandboxInventory))
	rs.mux.HandleFunc("POST /v1/tasks/{id}/sandbox/recreate", rs.withAuth(rs.handleRecreateTaskSandbox))
	return rs, nil
}

// EnableTaskFS exposes the task workspace rooted at tasksDir. The directory
// layout is <tasksDir>/<task-id>. Callers must pass the same workspace root the
// Docker/Kubernetes backend mounts for task containers.
func (rs *RunnerServer) EnableTaskFS(tasksDir string) {
	rs.taskFS = NewTaskFSStore(tasksDir)
}

// EnableExecSpool persists completed exec results under dir so a process
// restart can still answer a retried exec_id. Zero ttl/maxBytes use the
// built-in defaults (7 days, 256 MiB).
func (rs *RunnerServer) EnableExecSpool(dir string, ttl time.Duration, maxBytes int64) error {
	sp, err := newExecSpool(dir, ttl, maxBytes)
	if err != nil {
		return err
	}
	rs.spool = sp
	return nil
}

// Handler returns the HTTP handler for suncrow-runner.
func (rs *RunnerServer) Handler() http.Handler { return rs.mux }

func (rs *RunnerServer) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			writeRunnerErr(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		got := strings.TrimPrefix(auth, "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(rs.token)) != 1 {
			writeRunnerErr(w, http.StatusUnauthorized, "invalid bearer token")
			return
		}
		next(w, r)
	}
}

func (rs *RunnerServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	dockerOK := rs.backend != nil && rs.backend.Ping(r.Context()) == nil
	workers := 0
	if rs.backend != nil {
		workers = rs.backend.WorkerCount()
	}
	resp := HealthResponse{
		OK:      dockerOK,
		Docker:  dockerOK,
		Workers: workers,
		Version: rs.version,
	}
	if !dockerOK {
		writeRunnerJSON(w, http.StatusConflict, resp)
		return
	}
	if reporter, ok := rs.backend.(TaskNetworkPoolReporter); ok {
		status, enabled, err := reporter.TaskNetworkPoolStatus(r.Context())
		if err != nil {
			log.Printf("[runner] task network pool status: %v", err)
		} else if enabled {
			resp.TaskNetworkPool = &status
		}
	}
	writeRunnerJSON(w, http.StatusOK, resp)
}

func (rs *RunnerServer) handleExec(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if err := ValidateTaskID(taskID); err != nil {
		writeRunnerErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req ExecRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		writeRunnerErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if err := ValidateExecRequest(&req); err != nil {
		writeRunnerErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if d := req.droppedScope; len(d) > 0 {
		if len(d) > 20 {
			d = append(d[:20:20], fmt.Sprintf("... %d more", len(req.droppedScope)-20))
		}
		log.Printf("[runner] task %s: dropped %d invalid scope entries: %q", taskID, len(req.droppedScope), d)
	}
	entry, leader, err := rs.execs.begin(r.Context(), execCacheKey(taskID, req.ExecID))
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			// The caller went away while waiting for the in-flight execution.
			// No response is useful at this point; report a request timeout.
			writeRunnerErr(w, http.StatusRequestTimeout, "exec canceled while waiting for an identical in-flight call")
			return
		}
		rs.writeBackendErr(w, err)
		return
	}
	if !leader {
		writeRunnerJSON(w, http.StatusOK, entry.resp)
		return
	}
	if req.ExecID != "" && rs.spool != nil {
		if cached, ok := rs.spool.load(taskID, req.ExecID, time.Now()); ok {
			cached.Cached = true
			rs.execs.complete(entry, cached, nil)
			writeRunnerJSON(w, http.StatusOK, cached)
			return
		}
	}
	res, err := rs.backend.Exec(r.Context(), taskID, req)
	if err == nil && req.ExecID != "" && rs.spool != nil {
		if serr := rs.spool.store(taskID, req.ExecID, res, time.Now()); serr != nil {
			log.Printf("[runner] task %s: persist exec_id=%s result: %v", taskID, req.ExecID, serr)
		}
	}
	rs.execs.complete(entry, res, err)
	if err != nil {
		rs.writeBackendErr(w, err)
		return
	}
	writeRunnerJSON(w, http.StatusOK, res)
}

func (rs *RunnerServer) handleKill(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if err := ValidateTaskID(taskID); err != nil {
		writeRunnerErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := rs.backend.Kill(r.Context(), taskID); err != nil {
		rs.writeBackendErr(w, err)
		return
	}
	writeRunnerJSON(w, http.StatusOK, KillResponse{Killed: true})
}

func (rs *RunnerServer) handleDelete(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if err := ValidateTaskID(taskID); err != nil {
		writeRunnerErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := rs.backend.Delete(r.Context(), taskID); err != nil {
		rs.writeBackendErr(w, err)
		return
	}
	rs.execs.dropTask(taskID)
	if rs.spool != nil {
		rs.spool.dropTask(taskID)
	}
	writeRunnerJSON(w, http.StatusOK, DeleteResponse{Deleted: true})
}

func (rs *RunnerServer) writeBackendErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrBadRequest):
		writeRunnerErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		writeRunnerErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrDockerUnavailable):
		writeRunnerErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrTaskNetworkPoolExhausted):
		writeRunnerError(w, http.StatusServiceUnavailable, runnerCodeTaskNetworkPoolExhausted, err.Error())
	default:
		log.Printf("[runner] backend error: %v", err)
		writeRunnerErr(w, http.StatusInternalServerError, fmt.Sprintf("runner error: %v", err))
	}
}

func writeRunnerJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRunnerErr(w http.ResponseWriter, code int, msg string) {
	writeRunnerError(w, code, "", msg)
}

func writeRunnerError(w http.ResponseWriter, status int, code, msg string) {
	writeRunnerJSON(w, status, struct {
		Error string `json:"error"`
		Code  string `json:"code,omitempty"`
	}{Error: msg, Code: code})
}
