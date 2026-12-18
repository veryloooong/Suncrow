package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/link"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

// routingSandboxClient keeps the panel-local runner as the fallback and routes
// a task to its bound remote worker when preflight installed one. The worker's
// runner HTTP API is carried inside the authenticated link, not exposed on a
// second TCP port.
type routingSandboxClient struct {
	s      *Server
	local  SandboxClient
	mu     sync.Mutex
	remote map[string]*sandbox.Client
}

func newRoutingSandboxClient(s *Server, local SandboxClient) SandboxClient {
	if s == nil || local == nil {
		return local
	}
	return &routingSandboxClient{s: s, local: local, remote: map[string]*sandbox.Client{}}
}

func (r *routingSandboxClient) Health(ctx context.Context) (sandbox.HealthResponse, error) {
	var localErr error
	if r.local != nil {
		h, err := r.local.Health(ctx)
		if err == nil && h.OK {
			return h, nil
		}
		localErr = err
	}
	for _, workerID := range r.s.onlineWorkerIDs() {
		client, err := r.workerClient(workerID)
		if err != nil {
			continue
		}
		h, err := client.Health(ctx)
		if err == nil && h.OK {
			return h, nil
		}
	}
	if localErr != nil {
		return sandbox.HealthResponse{}, localErr
	}
	return sandbox.HealthResponse{}, fmt.Errorf("%w: no healthy runner or worker", sandbox.ErrRunnerUnavailable)
}

func (r *routingSandboxClient) Exec(
	ctx context.Context, taskID string, req sandbox.ExecRequest,
) (sandbox.ExecResponse, error) {
	route, err := r.route(ctx, taskID)
	if err != nil {
		return sandbox.ExecResponse{}, err
	}
	if route.WorkerID != "" {
		if route.State == "paused_runner_offline" {
			return sandbox.ExecResponse{}, fmt.Errorf("%w: task worker is offline", sandbox.ErrRunnerUnavailable)
		}
		if route.Reservation == nil {
			return sandbox.ExecResponse{}, sandbox.ErrEgressReservation
		}
		req.EgressProxyURL = route.Reservation.WorkerProxyURL
		req.EgressSocks5URL = route.Reservation.WorkerSocks5URL
		req.EgressBridgeAuth = true
		if req.EgressProxyURL == "" {
			return sandbox.ExecResponse{}, sandbox.ErrEgressReservation
		}
		client, err := r.workerClient(route.WorkerID)
		if err != nil {
			return sandbox.ExecResponse{}, err
		}
		return client.Exec(ctx, taskID, req)
	}
	if route.State == "paused_runner_offline" {
		return sandbox.ExecResponse{}, fmt.Errorf("%w: task tunnel is offline", sandbox.ErrRunnerUnavailable)
	}
	if route.Reservation != nil {
		id, err := strconv.ParseInt(strings.TrimSpace(taskID), 10, 64)
		if err != nil || id <= 0 {
			return sandbox.ExecResponse{}, db.ErrTaskExecutionInvalid
		}
		proxyURL, socksURL, upstreamNet, err := r.s.localEgress.URLs(id)
		if err != nil {
			return sandbox.ExecResponse{}, sandbox.ErrEgressReservation
		}
		req.EgressProxyURL = proxyURL
		req.EgressSocks5URL = socksURL
		req.EgressUpstreamNet = upstreamNet
	} else if route.State != "" && route.State != "unbound" {
		// A local-worker task that was bound but no longer has a live
		// reservation must not silently fall back to the panel's direct
		// network. Only an explicitly unbound task uses the legacy local path.
		return sandbox.ExecResponse{}, fmt.Errorf(
			"%w: task has no active egress reservation; run preflight again",
			sandbox.ErrEgressReservation,
		)
	}
	if r.local == nil {
		return sandbox.ExecResponse{}, fmt.Errorf("%w: local runner is not configured", sandbox.ErrRunnerUnavailable)
	}
	return r.local.Exec(ctx, taskID, req)
}

func (r *routingSandboxClient) Kill(ctx context.Context, taskID string) (sandbox.KillResponse, error) {
	route, err := r.route(ctx, taskID)
	if err != nil {
		if r.local == nil {
			return sandbox.KillResponse{}, err
		}
		return r.local.Kill(ctx, taskID)
	}
	if route.WorkerID != "" {
		client, err := r.workerClient(route.WorkerID)
		if err != nil {
			return sandbox.KillResponse{}, err
		}
		return client.Kill(ctx, taskID)
	}
	if r.local == nil {
		return sandbox.KillResponse{}, fmt.Errorf("%w: local runner is not configured", sandbox.ErrRunnerUnavailable)
	}
	return r.local.Kill(ctx, taskID)
}

func (r *routingSandboxClient) Delete(ctx context.Context, taskID string) (sandbox.DeleteResponse, error) {
	route, err := r.route(ctx, taskID)
	if err != nil {
		if r.local == nil {
			return sandbox.DeleteResponse{}, err
		}
		return r.local.Delete(ctx, taskID)
	}
	if route.WorkerID != "" {
		client, err := r.workerClient(route.WorkerID)
		if err != nil {
			return sandbox.DeleteResponse{}, err
		}
		return client.Delete(ctx, taskID)
	}
	if r.local == nil {
		return sandbox.DeleteResponse{}, fmt.Errorf("%w: local runner is not configured", sandbox.ErrRunnerUnavailable)
	}
	return r.local.Delete(ctx, taskID)
}

// TaskFS returns the remote worker's task workspace client. A panel-local task
// returns (nil, nil); its file tools keep using the panel filesystem.
func (r *routingSandboxClient) TaskFS(ctx context.Context, taskID string) (sandbox.TaskFS, error) {
	route, err := r.route(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if route.WorkerID == "" {
		return nil, nil
	}
	client, err := r.workerClient(route.WorkerID)
	if err != nil {
		return nil, err
	}
	return client.TaskFS(taskID), nil
}

func (r *routingSandboxClient) route(ctx context.Context, taskID string) (*db.TaskExecutionRoute, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(taskID), 10, 64)
	if err != nil || id <= 0 {
		return nil, db.ErrTaskExecutionInvalid
	}
	if r.s == nil || r.s.m == nil {
		return nil, db.ErrTaskExecutionNotFound
	}
	store := r.s.taskExecutionStore()
	if store == nil {
		return nil, db.ErrTaskExecutionNotFound
	}
	return store.ExecutionRoute(ctx, id)
}

func (r *routingSandboxClient) workerClient(workerID string) (*sandbox.Client, error) {
	if r.s.agentLinkFor(workerID) == nil {
		return nil, fmt.Errorf("%w: worker=%s", link.ErrProxyLinkOffline, workerID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if client := r.remote[workerID]; client != nil {
		return client, nil
	}
	tr := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return r.s.openAgentHTTPStream(ctx, workerID)
		},
	}
	client := sandbox.NewClientWithTransport("http://worker", sandbox.LinkRunnerToken, tr)
	r.remote[workerID] = client
	return client, nil
}

// sandboxClientAdmin is the optional runner-side admin surface implemented by
// *sandbox.Client. Keeping it optional lets test stubs and older deployments
// continue to satisfy SandboxClient.
type sandboxClientAdmin interface {
	SandboxInventory(ctx context.Context, taskID string, withStats bool) (sandbox.SandboxInventoryResponse, error)
	RecreateTaskSandbox(ctx context.Context, taskID string, clearWorkspace bool) (sandbox.SandboxTaskRecreateResponse, error)
	PruneSandboxes(ctx context.Context) (sandbox.SandboxPruneResult, error)
}

type sandboxRunnerHandle struct {
	key    string
	client SandboxClient
	admin  sandboxClientAdmin
}

// sandboxRunners returns the local runner (when configured) followed by every
// online worker runner.
func (r *routingSandboxClient) sandboxRunners() []sandboxRunnerHandle {
	var out []sandboxRunnerHandle
	if r.local != nil {
		h := sandboxRunnerHandle{key: "local", client: r.local}
		h.admin, _ = r.local.(sandboxClientAdmin)
		out = append(out, h)
	}
	for _, wid := range r.s.onlineWorkerIDs() {
		c, err := r.workerClient(wid)
		if err != nil {
			continue
		}
		out = append(out, sandboxRunnerHandle{key: wid, client: c, admin: c})
	}
	return out
}

func (r *routingSandboxClient) SandboxStatus(ctx context.Context, withStats bool) (sandbox.SandboxStatusResponse, error) {
	out := sandbox.SandboxStatusResponse{
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
		Runners:     []sandbox.SandboxRunnerStatus{},
	}
	for _, h := range r.sandboxRunners() {
		st := sandbox.SandboxRunnerStatus{Key: h.key, Containers: []sandbox.SandboxContainerInfo{}}
		if h.admin == nil {
			st.Error = sandbox.ErrUnsupported.Error()
			out.Runners = append(out.Runners, st)
			continue
		}
		resp, err := h.admin.SandboxInventory(ctx, "", withStats)
		if err != nil {
			st.Error = err.Error()
			out.Runners = append(out.Runners, st)
			continue
		}
		st.OK = true
		st.Version = resp.Version
		st.RunnerID = resp.RunnerID
		st.Workers = resp.Workers
		st.Running = resp.Running
		st.Stopped = resp.Stopped
		st.TaskNetworkPool = resp.TaskNetworkPool
		for _, c := range resp.Containers {
			c.RunnerKey = h.key
			st.Containers = append(st.Containers, c)
		}
		out.Runners = append(out.Runners, st)
	}
	return out, nil
}

func (r *routingSandboxClient) TaskSandbox(ctx context.Context, taskID string, withStats bool) (sandbox.SandboxTaskStatusResponse, error) {
	out := sandbox.SandboxTaskStatusResponse{
		TaskID:     taskID,
		Containers: []sandbox.SandboxContainerInfo{},
	}
	for _, h := range r.sandboxRunners() {
		if h.admin == nil {
			if out.Error == "" {
				out.Error = sandbox.ErrUnsupported.Error()
			}
			continue
		}
		resp, err := h.admin.SandboxInventory(ctx, taskID, withStats)
		if err != nil {
			if out.Error == "" {
				out.Error = err.Error()
			}
			continue
		}
		out.Available = true
		for _, c := range resp.Containers {
			c.RunnerKey = h.key
			out.Containers = append(out.Containers, c)
		}
	}
	return out, nil
}

// RecreateTaskSandbox rebuilds the worker where this task's containers live.
// It prefers the task's execution route and falls back to scanning runners so
// a paused task whose binding was released can still be cleaned up.
func (r *routingSandboxClient) RecreateTaskSandbox(ctx context.Context, taskID string, clearWorkspace bool) error {
	try := func(admin sandboxClientAdmin) (bool, error) {
		if admin == nil {
			return false, nil
		}
		_, err := admin.RecreateTaskSandbox(ctx, taskID, clearWorkspace)
		if err == nil {
			return true, nil
		}
		if errors.Is(err, sandbox.ErrNotFound) || errors.Is(err, sandbox.ErrUnsupported) {
			return false, nil
		}
		return false, err
	}
	if route, err := r.route(ctx, taskID); err == nil && route.WorkerID != "" {
		if c, cerr := r.workerClient(route.WorkerID); cerr == nil {
			if ok, err := try(c); ok {
				return nil
			} else if err != nil {
				return err
			}
		}
	}
	for _, h := range r.sandboxRunners() {
		if ok, err := try(h.admin); ok {
			return nil
		} else if err != nil {
			return err
		}
	}
	return sandbox.ErrNotFound
}

// DeleteTaskSandbox removes the task's sandbox resources wherever they live.
// It is idempotent: no matching resources is a success.
func (r *routingSandboxClient) DeleteTaskSandbox(ctx context.Context, taskID string) error {
	found := false
	var hardErr error
	tryDelete := func(c SandboxClient) {
		if c == nil || found {
			return
		}
		_, err := c.Delete(ctx, taskID)
		if err == nil {
			found = true
			return
		}
		if errors.Is(err, sandbox.ErrNotFound) {
			return
		}
		if hardErr == nil {
			hardErr = err
		}
	}
	routedKey := ""
	if route, err := r.route(ctx, taskID); err == nil && route.WorkerID != "" {
		routedKey = route.WorkerID
		c, cerr := r.workerClient(route.WorkerID)
		if cerr != nil {
			// The route is authoritative for where this task runs. Reporting
			// success while its worker is offline would hide undeleted
			// resources; scanning other runners cannot remove them.
			return fmt.Errorf("delete task %s sandbox: worker %s is offline: %w", taskID, route.WorkerID, cerr)
		}
		tryDelete(c)
	}
	if found {
		return nil
	}
	for _, h := range r.sandboxRunners() {
		if found {
			break
		}
		if h.key == routedKey {
			continue
		}
		if h.admin != nil {
			if inv, err := h.admin.SandboxInventory(ctx, taskID, false); err == nil && len(inv.Containers) == 0 {
				continue
			}
		}
		tryDelete(h.client)
	}
	if found {
		return nil
	}
	return hardErr
}

// PruneSandboxes removes sandbox resources of tasks that are missing or no
// longer active, then asks every runner to sweep untracked/stopped containers
// and orphan networks.
func (r *routingSandboxClient) PruneSandboxes(ctx context.Context) (sandbox.SandboxPruneResult, error) {
	var total sandbox.SandboxPruneResult
	for _, h := range r.sandboxRunners() {
		if h.admin == nil {
			continue
		}
		inv, err := h.admin.SandboxInventory(ctx, "", false)
		if err != nil {
			total.Errors = append(total.Errors, h.key+": "+err.Error())
			continue
		}
		counts := map[string]int{}
		for _, c := range inv.Containers {
			counts[c.TaskID]++
		}
		for tid, n := range counts {
			if !r.shouldPruneTaskResources(tid) {
				continue
			}
			_, derr := h.client.Delete(ctx, tid)
			if derr != nil && !errors.Is(derr, sandbox.ErrNotFound) {
				total.Errors = append(total.Errors, fmt.Sprintf("%s task %s: %v", h.key, tid, derr))
				continue
			}
			if derr == nil {
				total.Containers += n
			}
		}
		pruned, perr := h.admin.PruneSandboxes(ctx)
		if perr != nil {
			total.Errors = append(total.Errors, h.key+": "+perr.Error())
			continue
		}
		total.Containers += pruned.Containers
		total.Networks += pruned.Networks
		total.Errors = append(total.Errors, pruned.Errors...)
	}
	return total, nil
}

func (r *routingSandboxClient) shouldPruneTaskResources(taskID string) bool {
	t, ok := r.s.m.Task(taskID)
	if !ok {
		return true
	}
	switch r.s.resolvedTaskStatus(t) {
	case "running", "queued", "paused":
		return false
	default:
		return true
	}
}

func (s *Server) onlineWorkerIDs() []string {
	s.agentLinksMu.Lock()
	defer s.agentLinksMu.Unlock()
	ids := make([]string, 0, len(s.agentLinks))
	for id, session := range s.agentLinks {
		if session == nil || session.session == nil || session.executionMode != "worker" {
			continue
		}
		if session.session.IsClosed() {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

func (s *Server) openAgentHTTPStream(ctx context.Context, nodeID string) (net.Conn, error) {
	session := s.agentLinkFor(nodeID)
	if session == nil || session.session == nil {
		return nil, fmt.Errorf("%w: worker=%s", link.ErrProxyLinkOffline, nodeID)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stream, err := session.session.OpenStream()
	if err != nil {
		return nil, fmt.Errorf("%w: open worker stream: %v", link.ErrProxyLinkOffline, err)
	}
	_ = stream.SetWriteDeadline(time.Now().Add(link.DefaultHandshakeTimeout))
	err = link.WriteStreamHeader(stream, link.StreamKindHTTP, map[string]any{"v": 1})
	_ = stream.SetWriteDeadline(time.Time{})
	if err != nil {
		_ = stream.Close()
		return nil, fmt.Errorf("write worker stream header: %w", err)
	}
	return stream, nil
}

var _ SandboxClient = (*routingSandboxClient)(nil)
var _ TaskFSProvider = (*routingSandboxClient)(nil)
var _ SandboxAdminStatus = (*routingSandboxClient)(nil)
var _ SandboxAdminOperator = (*routingSandboxClient)(nil)
