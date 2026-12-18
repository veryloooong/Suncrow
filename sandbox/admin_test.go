package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func newAdminTestBackend(t *testing.T, runnerID string, handler http.Handler) *DockerBackend {
	t.Helper()
	root := t.TempDir()
	b := NewDockerBackend(DockerConfig{
		SocketPath:        filepath.Join(root, "docker.sock"),
		WorkspaceRoot:     root,
		HostWorkspaceRoot: root,
		AuditRoot:         root,
		HostAuditRoot:     root,
		RunnerID:          runnerID,
	})
	fake := httptest.NewServer(handler)
	t.Cleanup(fake.Close)
	tr := b.http.Transport.(*http.Transport)
	tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", fake.Listener.Addr().String())
	}
	t.Cleanup(tr.CloseIdleConnections)
	return b
}

func adminTestLabels(runnerID, taskID, component string) map[string]string {
	return map[string]string{
		LabelManagedBy: ManagedByRunner,
		LabelRunnerID:  runnerID,
		LabelTask:      taskID,
		LabelComponent: component,
	}
}

func TestDockerSandboxInventoryFiltersByRunnerAndCachesStats(t *testing.T) {
	var statsCalls atomic.Int32
	b := newAdminTestBackend(t, "runner-a", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/containers/json":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "w1", "Names": []string{"/suncrow-worker-101"}, "Image": "suncrow-worker:local", "State": "running", "Status": "Up 1 minute", "Created": 1700000000, "Labels": adminTestLabels("runner-a", "101", ComponentWorker)},
				{"Id": "p1", "Names": []string{"/suncrow-egress-101"}, "Image": "suncrow-egress-proxy:local", "State": "running", "Status": "Up 1 minute", "Created": 1700000001, "Labels": adminTestLabels("runner-a", "101", ComponentProxy)},
				{"Id": "foreign", "Names": []string{"/suncrow-worker-202"}, "Image": "suncrow-worker:local", "State": "running", "Labels": adminTestLabels("runner-b", "202", ComponentWorker)},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/stats"):
			statsCalls.Add(1)
			_, _ = w.Write([]byte(`{
				"cpu_stats":{"cpu_usage":{"total_usage":200000000,"percpu_usage":[100000000,100000000]},"system_cpu_usage":2000000000,"online_cpus":2},
				"precpu_stats":{"cpu_usage":{"total_usage":100000000},"system_cpu_usage":1000000000},
				"memory_stats":{"usage":104857600,"limit":2147483648,"stats":{"total_inactive_file":10485760}},
				"pids_stats":{"current":7}
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/networks":
			_, _ = w.Write([]byte("[]"))
		default:
			http.NotFound(w, r)
		}
	}))
	ctx := context.Background()
	inv, err := b.SandboxInventory(ctx, "", true)
	if err != nil {
		t.Fatalf("SandboxInventory: %v", err)
	}
	if !inv.OK || inv.RunnerID != "runner-a" || inv.Running != 2 || len(inv.Containers) != 2 {
		t.Fatalf("inventory = %+v, want 2 running containers for runner-a", inv)
	}
	for _, c := range inv.Containers {
		if c.CPUPercent == nil || c.MemoryBytes == nil || c.MemoryLimitBytes == nil || c.PIDs == nil {
			t.Fatalf("container %+v missing stats", c)
		}
		if *c.CPUPercent != 20 || *c.MemoryBytes != 90<<20 || *c.MemoryLimitBytes != 2<<30 || *c.PIDs != 7 {
			t.Fatalf("container %s stats = cpu %v mem %d limit %d pids %d", c.ContainerID, *c.CPUPercent, *c.MemoryBytes, *c.MemoryLimitBytes, *c.PIDs)
		}
	}
	firstCalls := statsCalls.Load()
	if firstCalls != 2 {
		t.Fatalf("stats calls = %d, want 2", firstCalls)
	}
	if _, err := b.SandboxInventory(ctx, "101", true); err != nil {
		t.Fatalf("filtered SandboxInventory: %v", err)
	}
	if got := statsCalls.Load(); got != firstCalls {
		t.Fatalf("stats cache missed: calls grew from %d to %d", firstCalls, got)
	}
	other, err := b.SandboxInventory(ctx, "202", true)
	if err != nil {
		t.Fatalf("foreign task inventory: %v", err)
	}
	if len(other.Containers) != 0 {
		t.Fatalf("foreign runner containers leaked: %+v", other.Containers)
	}
}

func TestDockerRecreateTaskSandboxRemovesWorkerAndOptionallyClearsWorkspace(t *testing.T) {
	var workerDeletes []string
	b := newAdminTestBackend(t, "runner-a", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/exec") && strings.HasPrefix(r.URL.Path, "/containers/"):
			_ = json.NewEncoder(w).Encode(map[string]string{"Id": "kill-exec"})
		case r.Method == http.MethodPost && r.URL.Path == "/exec/kill-exec/start":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/exec/kill-exec/json":
			_, _ = w.Write([]byte(`{"ExitCode":0,"Running":false}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/containers/"):
			workerDeletes = append(workerDeletes, strings.TrimPrefix(r.URL.Path, "/containers/"))
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	root := b.cfg.WorkspaceRoot
	taskDir := filepath.Join(root, "101")
	if err := os.MkdirAll(taskDir, 0o775); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(taskDir, "keep.txt")
	if err := os.WriteFile(marker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	b.tasks["101"] = &taskContainers{taskID: "101", workerID: "w1", proxyID: "p1", netName: "suncrow-task-101"}
	b.mu.Unlock()

	if err := b.RecreateTaskSandbox(context.Background(), "101", false); err != nil {
		t.Fatalf("RecreateTaskSandbox keep workspace: %v", err)
	}
	b.mu.Lock()
	tc := b.tasks["101"]
	workerID, proxyID := tc.workerID, tc.proxyID
	b.mu.Unlock()
	if workerID != "" || proxyID != "p1" {
		t.Fatalf("after recreate workerID=%q proxyID=%q, want worker cleared and proxy kept", workerID, proxyID)
	}
	if len(workerDeletes) != 1 || workerDeletes[0] != "w1" {
		t.Fatalf("worker deletes = %v, want [w1]", workerDeletes)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("workspace file removed without clear_workspace: %v", err)
	}

	b.mu.Lock()
	tc.workerID = "w2"
	b.mu.Unlock()
	if err := b.RecreateTaskSandbox(context.Background(), "101", true); err != nil {
		t.Fatalf("RecreateTaskSandbox clear workspace: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("workspace file still present after clear_workspace: %v", err)
	}
	if st, err := os.Stat(taskDir); err != nil || !st.IsDir() {
		t.Fatalf("workspace dir was not recreated: %v", err)
	}
}

func TestDockerPruneSandboxesRemovesStoppedUntrackedAndOrphanNetworks(t *testing.T) {
	var deletedContainers atomic.Int32
	b := newAdminTestBackend(t, "runner-a", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/containers/json":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "w1", "State": "running", "Labels": adminTestLabels("runner-a", "101", ComponentWorker)},
				{"Id": "p1", "State": "running", "Labels": adminTestLabels("runner-a", "101", ComponentProxy)},
				{"Id": "w2", "State": "exited", "Labels": adminTestLabels("runner-a", "102", ComponentWorker)},
				{"Id": "x1", "State": "running", "Labels": adminTestLabels("runner-a", "103", ComponentWorker)},
				{"Id": "foreign", "State": "exited", "Labels": adminTestLabels("runner-b", "104", ComponentWorker)},
			})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/containers/"):
			deletedContainers.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/networks":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "n103", "Name": "suncrow-task-103", "Labels": adminTestLabels("runner-a", "103", "")},
				{"Id": "n101", "Name": "suncrow-task-101", "Labels": adminTestLabels("runner-a", "101", "")},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/networks/n103":
			_, _ = w.Write([]byte(`{"Id":"n103","Name":"suncrow-task-103","Internal":true,"Containers":{},"Labels":{"suncrow.managed_by":"suncrow-runner","suncrow.runner_id":"runner-a","suncrow.task":"103","suncrow.component":""}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/networks/n103":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	b.mu.Lock()
	b.tasks["101"] = &taskContainers{taskID: "101", workerID: "w1", proxyID: "p1"}
	b.tasks["102"] = &taskContainers{taskID: "102", workerID: "w2"}
	b.mu.Unlock()

	res, err := b.PruneSandboxes(context.Background())
	if err != nil {
		t.Fatalf("PruneSandboxes: %v", err)
	}
	if res.Containers != 2 || res.Networks != 1 || len(res.Errors) != 0 {
		t.Fatalf("prune result = %+v, want 2 containers, 1 network", res)
	}
	if got := deletedContainers.Load(); got != 2 {
		t.Fatalf("deleted containers = %d, want 2", got)
	}
	b.mu.Lock()
	w2, runningWorker, proxy := b.tasks["102"].workerID, b.tasks["101"].workerID, b.tasks["101"].proxyID
	b.mu.Unlock()
	if w2 != "" || runningWorker != "w1" || proxy != "p1" {
		t.Fatalf("task state after prune: 102.worker=%q 101.worker=%q 101.proxy=%q", w2, runningWorker, proxy)
	}
}

func TestDeriveRunnerIDIsStableAndRootsDiffer(t *testing.T) {
	cfg := DockerConfig{HostWorkspaceRoot: "/data/tasks", HostAuditRoot: "/data/audit", TaskNetPrefix: DefaultTaskNetPrefix}
	if got := deriveRunnerID(cfg); got == "" || got != deriveRunnerID(cfg) || !strings.HasPrefix(got, "runner-") {
		t.Fatalf("deriveRunnerID unstable or empty: %q", got)
	}
	other := cfg
	other.HostWorkspaceRoot = "/data/other-tasks"
	if deriveRunnerID(cfg) == deriveRunnerID(other) {
		t.Fatalf("deriveRunnerID did not change with workspace root")
	}
}

type adminFakeBackend struct {
	*fakeBackend
	inventory      SandboxInventoryResponse
	inventoryErr   error
	lastTaskFilter string
	lastWithStats  bool
	recreatedTask  string
	clearWorkspace bool
	prunes         int
}

func (f *adminFakeBackend) SandboxInventory(_ context.Context, taskID string, withStats bool) (SandboxInventoryResponse, error) {
	f.lastTaskFilter = taskID
	f.lastWithStats = withStats
	return f.inventory, f.inventoryErr
}

func (f *adminFakeBackend) RecreateTaskSandbox(_ context.Context, taskID string, clearWorkspace bool) error {
	f.recreatedTask = taskID
	f.clearWorkspace = clearWorkspace
	return nil
}

func (f *adminFakeBackend) PruneSandboxes(context.Context) (SandboxPruneResult, error) {
	f.prunes++
	return SandboxPruneResult{Containers: 1, Networks: 2}, nil
}

func TestRunnerSandboxAdminEndpoints(t *testing.T) {
	fb := &adminFakeBackend{
		fakeBackend: newFakeBackend(),
		inventory: SandboxInventoryResponse{
			OK:       true,
			RunnerID: "runner-a",
			Running:  1,
			Containers: []SandboxContainerInfo{{
				TaskID: "101", Component: ComponentWorker, ContainerID: "w1", State: "running",
			}},
		},
	}
	rs, err := NewRunnerServer("admin-tok", "test-v1", fb)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rs.Handler())
	defer srv.Close()

	// New optional routes require the same bearer auth as the rest of the runner.
	resp, err := http.Get(srv.URL + "/v1/sandbox")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /v1/sandbox = %d, want 401", resp.StatusCode)
	}

	c := NewClient(srv.URL, "admin-tok")
	inv, err := c.SandboxInventory(context.Background(), "", true)
	if err != nil {
		t.Fatalf("SandboxInventory: %v", err)
	}
	if inv.Version != "test-v1" || inv.RunnerID != "runner-a" || len(inv.Containers) != 1 {
		t.Fatalf("inventory = %+v", inv)
	}
	if fb.lastTaskFilter != "" || !fb.lastWithStats {
		t.Fatalf("backend saw task=%q stats=%v, want empty/true", fb.lastTaskFilter, fb.lastWithStats)
	}
	if _, err := c.SandboxInventory(context.Background(), "101", false); err != nil {
		t.Fatalf("task SandboxInventory: %v", err)
	}
	if fb.lastTaskFilter != "101" || fb.lastWithStats {
		t.Fatalf("backend saw task=%q stats=%v, want 101/false", fb.lastTaskFilter, fb.lastWithStats)
	}
	if _, err := c.SandboxInventory(context.Background(), "../bad", false); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("invalid task id error = %v, want ErrBadRequest", err)
	}
	rec, err := c.RecreateTaskSandbox(context.Background(), "101", true)
	if err != nil || !rec.OK || !rec.ClearWorkspace || fb.recreatedTask != "101" || !fb.clearWorkspace {
		t.Fatalf("recreate response=%+v err=%v recorded=%q/%v", rec, err, fb.recreatedTask, fb.clearWorkspace)
	}
	pruned, err := c.PruneSandboxes(context.Background())
	if err != nil || pruned.Containers != 1 || pruned.Networks != 2 || fb.prunes != 1 {
		t.Fatalf("prune response=%+v err=%v calls=%d", pruned, err, fb.prunes)
	}
}

func TestRunnerSandboxAdminUnsupportedBackendReturnsNotImplemented(t *testing.T) {
	rs, err := NewRunnerServer("tok", "test", newFakeBackend())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rs.Handler())
	defer srv.Close()
	c := NewClient(srv.URL, "tok")
	if _, err := c.SandboxInventory(context.Background(), "", false); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("inventory error = %v, want ErrUnsupported", err)
	}
	if _, err := c.RecreateTaskSandbox(context.Background(), "101", false); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("recreate error = %v, want ErrUnsupported", err)
	}
	if _, err := c.PruneSandboxes(context.Background()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("prune error = %v, want ErrUnsupported", err)
	}
}
