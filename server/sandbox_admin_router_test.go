package server

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"

	"github.com/LCUstiEcho/suncrow/sandbox"
)

// adminStubSandboxClient implements both SandboxClient and the optional admin
// surfaces so routing tests exercise the same code path as *sandbox.Client.
type adminStubSandboxClient struct {
	mu              sync.Mutex
	inventory       sandbox.SandboxInventoryResponse
	inventoryByTask map[string][]sandbox.SandboxContainerInfo
	inventoryErr    error
	recreateErr     error
	deleteErr       error
	pruneResult     sandbox.SandboxPruneResult
	pruneErr        error
	recreated       []string
	clearWorkspace  []bool
	deleted         []string
	sawStats        bool
	pruneCalls      int
}

func (c *adminStubSandboxClient) Health(context.Context) (sandbox.HealthResponse, error) {
	return sandbox.HealthResponse{OK: true, Docker: true}, nil
}

func (c *adminStubSandboxClient) Exec(
	context.Context, string, sandbox.ExecRequest,
) (sandbox.ExecResponse, error) {
	return sandbox.ExecResponse{}, nil
}

func (c *adminStubSandboxClient) Kill(context.Context, string) (sandbox.KillResponse, error) {
	return sandbox.KillResponse{}, nil
}

func (c *adminStubSandboxClient) Delete(_ context.Context, taskID string) (sandbox.DeleteResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deleted = append(c.deleted, taskID)
	if c.deleteErr != nil {
		return sandbox.DeleteResponse{}, c.deleteErr
	}
	return sandbox.DeleteResponse{Deleted: true}, nil
}

func (c *adminStubSandboxClient) SandboxInventory(
	_ context.Context, taskID string, withStats bool,
) (sandbox.SandboxInventoryResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if withStats {
		c.sawStats = true
	}
	if c.inventoryErr != nil {
		return sandbox.SandboxInventoryResponse{}, c.inventoryErr
	}
	if taskID != "" && c.inventoryByTask != nil {
		return sandbox.SandboxInventoryResponse{
			OK:         true,
			Containers: append([]sandbox.SandboxContainerInfo{}, c.inventoryByTask[taskID]...),
		}, nil
	}
	return c.inventory, nil
}

func (c *adminStubSandboxClient) RecreateTaskSandbox(
	_ context.Context, taskID string, clearWorkspace bool,
) (sandbox.SandboxTaskRecreateResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recreated = append(c.recreated, taskID)
	c.clearWorkspace = append(c.clearWorkspace, clearWorkspace)
	if c.recreateErr != nil {
		return sandbox.SandboxTaskRecreateResponse{}, c.recreateErr
	}
	return sandbox.SandboxTaskRecreateResponse{OK: true, TaskID: taskID, ClearWorkspace: clearWorkspace}, nil
}

func (c *adminStubSandboxClient) PruneSandboxes(context.Context) (sandbox.SandboxPruneResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneCalls++
	return c.pruneResult, c.pruneErr
}

func newRoutingAdminTestClient(local SandboxClient) *routingSandboxClient {
	s := &Server{m: &Manager{tasks: map[string]*Task{}}, engine: &Engine{}}
	return &routingSandboxClient{s: s, local: local, remote: map[string]*sandbox.Client{}}
}

func TestRoutingSandboxStatusAggregatesLocalRunner(t *testing.T) {
	local := &adminStubSandboxClient{inventory: sandbox.SandboxInventoryResponse{
		OK:       true,
		RunnerID: "runner-a",
		Version:  "v1",
		Workers:  2,
		Running:  1,
		Stopped:  1,
		Containers: []sandbox.SandboxContainerInfo{
			{TaskID: "101", Component: sandbox.ComponentWorker, ContainerID: "w1", State: "running"},
			{TaskID: "102", Component: sandbox.ComponentProxy, ContainerID: "p2", State: "exited"},
		},
	}}
	r := newRoutingAdminTestClient(local)
	status, err := r.SandboxStatus(context.Background(), true)
	if err != nil {
		t.Fatalf("SandboxStatus: %v", err)
	}
	if !local.sawStats {
		t.Fatal("SandboxStatus did not forward withStats=true")
	}
	if len(status.Runners) != 1 {
		t.Fatalf("runners = %d, want 1", len(status.Runners))
	}
	runner := status.Runners[0]
	if !runner.OK || runner.Key != "local" || runner.RunnerID != "runner-a" || runner.Running != 1 || runner.Stopped != 1 {
		t.Fatalf("runner status = %+v", runner)
	}
	if len(runner.Containers) != 2 || runner.Containers[0].RunnerKey != "local" {
		t.Fatalf("containers = %+v, want RunnerKey local", runner.Containers)
	}
}

func TestRoutingSandboxStatusReportsUnsupportedLocalRunner(t *testing.T) {
	r := newRoutingAdminTestClient(&stubSandboxClient{})
	status, err := r.SandboxStatus(context.Background(), false)
	if err != nil {
		t.Fatalf("SandboxStatus: %v", err)
	}
	if len(status.Runners) != 1 {
		t.Fatalf("runners = %d, want 1", len(status.Runners))
	}
	if status.Runners[0].OK || status.Runners[0].Error != sandbox.ErrUnsupported.Error() {
		t.Fatalf("runner status = %+v, want unsupported", status.Runners[0])
	}
	task, err := r.TaskSandbox(context.Background(), "101", false)
	if err != nil {
		t.Fatalf("TaskSandbox: %v", err)
	}
	if task.Available || task.Error != sandbox.ErrUnsupported.Error() {
		t.Fatalf("task sandbox = %+v, want unavailable unsupported", task)
	}
}

func TestRoutingTaskSandboxFiltersByTask(t *testing.T) {
	local := &adminStubSandboxClient{inventoryByTask: map[string][]sandbox.SandboxContainerInfo{
		"101": {{TaskID: "101", Component: sandbox.ComponentWorker, ContainerID: "w1", State: "running"}},
	}}
	r := newRoutingAdminTestClient(local)
	found, err := r.TaskSandbox(context.Background(), "101", true)
	if err != nil {
		t.Fatalf("TaskSandbox: %v", err)
	}
	if !found.Available || len(found.Containers) != 1 || found.Containers[0].RunnerKey != "local" {
		t.Fatalf("task sandbox = %+v", found)
	}
	missing, err := r.TaskSandbox(context.Background(), "202", true)
	if err != nil {
		t.Fatalf("TaskSandbox missing: %v", err)
	}
	if !missing.Available || len(missing.Containers) != 0 {
		t.Fatalf("missing task sandbox = %+v, want available with no containers", missing)
	}
}

func TestRoutingRecreateTaskSandboxScansRunnersAndPropagatesNotFound(t *testing.T) {
	local := &adminStubSandboxClient{recreateErr: sandbox.ErrNotFound}
	r := newRoutingAdminTestClient(local)
	if err := r.RecreateTaskSandbox(context.Background(), "101", true); !errors.Is(err, sandbox.ErrNotFound) {
		t.Fatalf("RecreateTaskSandbox err = %v, want ErrNotFound", err)
	}
	if len(local.recreated) != 1 || local.recreated[0] != "101" {
		t.Fatalf("recreated = %v, want [101]", local.recreated)
	}

	local.recreateErr = nil
	if err := r.RecreateTaskSandbox(context.Background(), "101", false); err != nil {
		t.Fatalf("RecreateTaskSandbox: %v", err)
	}
	if len(local.recreated) != 2 || local.clearWorkspace[1] {
		t.Fatalf("recreated = %v clearWorkspace = %v", local.recreated, local.clearWorkspace)
	}
}

func TestRoutingDeleteTaskSandboxIsIdempotentAndReportsHardErrors(t *testing.T) {
	local := &adminStubSandboxClient{
		inventoryByTask: map[string][]sandbox.SandboxContainerInfo{
			"101": {{TaskID: "101", Component: sandbox.ComponentWorker, ContainerID: "w1"}},
			"404": {{TaskID: "404", Component: sandbox.ComponentWorker, ContainerID: "w2"}},
		},
		deleteErr: sandbox.ErrNotFound,
	}
	r := newRoutingAdminTestClient(local)
	if err := r.DeleteTaskSandbox(context.Background(), "404"); err != nil {
		t.Fatalf("DeleteTaskSandbox not-found err = %v, want nil", err)
	}
	if len(local.deleted) != 1 || local.deleted[0] != "404" {
		t.Fatalf("deleted = %v, want [404]", local.deleted)
	}

	local.deleteErr = errors.New("docker unavailable")
	if err := r.DeleteTaskSandbox(context.Background(), "101"); err == nil {
		t.Fatal("DeleteTaskSandbox hid a hard error")
	}

	local.deleteErr = nil
	if err := r.DeleteTaskSandbox(context.Background(), "101"); err != nil {
		t.Fatalf("DeleteTaskSandbox: %v", err)
	}
}

func TestRoutingPruneSandboxesSkipsActiveOrPausedTasks(t *testing.T) {
	local := &adminStubSandboxClient{
		inventory: sandbox.SandboxInventoryResponse{
			OK: true,
			Containers: []sandbox.SandboxContainerInfo{
				{TaskID: "missing", ContainerID: "c1"},
				{TaskID: "paused", ContainerID: "c2"},
				{TaskID: "queued", ContainerID: "c3"},
				{TaskID: "done", ContainerID: "c4"},
			},
		},
		pruneResult: sandbox.SandboxPruneResult{Containers: 1, Networks: 2, Errors: []string{"stray"}},
	}
	r := newRoutingAdminTestClient(local)
	r.s.m.tasks["paused"] = &Task{ID: "paused", Status: "running", Paused: true}
	r.s.m.tasks["queued"] = &Task{ID: "queued", Status: "running", Queued: true}
	r.s.m.tasks["done"] = &Task{ID: "done", Status: "done"}

	res, err := r.PruneSandboxes(context.Background())
	if err != nil {
		t.Fatalf("PruneSandboxes: %v", err)
	}
	deleted := append([]string(nil), local.deleted...)
	sort.Strings(deleted)
	if len(deleted) != 2 || deleted[0] != "done" || deleted[1] != "missing" {
		t.Fatalf("deleted tasks = %v, want [done missing]", deleted)
	}
	if local.pruneCalls != 1 {
		t.Fatalf("runner prune calls = %d, want 1", local.pruneCalls)
	}
	if res.Containers != 3 || res.Networks != 2 || len(res.Errors) != 1 || res.Errors[0] != "stray" {
		t.Fatalf("prune result = %+v, want 3 containers / 2 networks / 1 error", res)
	}
}
