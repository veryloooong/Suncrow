package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTaskSubnetPoolAllocationAndValidation(t *testing.T) {
	pool, err := newTaskSubnetPool("10.200.0.0/24", 29)
	if err != nil {
		t.Fatalf("newTaskSubnetPool: %v", err)
	}
	if pool.capacity != 32 {
		t.Fatalf("capacity = %d, want 32", pool.capacity)
	}
	occupied := pool.occupied([]netip.Prefix{
		netip.MustParsePrefix("172.17.0.0/16"),
		netip.MustParsePrefix("10.200.0.0/29"),
	})
	subnet, gateway, ok := pool.nextFree(occupied)
	if !ok || subnet.String() != "10.200.0.8/29" || gateway.String() != "10.200.0.9" {
		t.Fatalf("nextFree = %s gateway %s ok=%v, want 10.200.0.8/29 gateway 10.200.0.9", subnet, gateway, ok)
	}
	wide := pool.occupied([]netip.Prefix{
		netip.MustParsePrefix("10.200.0.0/23"),
		netip.MustParsePrefix("2001:db8::/32"),
	})
	if _, _, ok := pool.nextFree(wide); ok {
		t.Fatal("nextFree succeeded when an overlapping /23 occupied the whole pool")
	}
	if status := pool.status(wide); status.Used != 32 || status.Capacity != 32 {
		t.Fatalf("status = %+v, want used=32 capacity=32", status)
	}

	defaultPool, err := newTaskSubnetPool("", 0)
	if err != nil {
		t.Fatalf("default pool: %v", err)
	}
	if defaultPool.prefix.String() != DefaultTaskSubnetPool || defaultPool.capacity != 8192 {
		t.Fatalf("default pool = %s capacity %d, want %s capacity 8192",
			defaultPool.prefix, defaultPool.capacity, DefaultTaskSubnetPool)
	}
	if disabled, err := newTaskSubnetPool("off", 29); err != nil || disabled != nil {
		t.Fatalf("off pool = %v, %v; want nil, nil", disabled, err)
	}

	for _, tc := range []struct {
		name string
		cidr string
		bits int
	}{
		{"invalid cidr", "not-a-cidr", 29},
		{"ipv6 pool", "2001:db8::/32", 29},
		{"subnet smaller than /29", "10.200.0.0/24", 30},
		{"subnet larger than pool", "10.200.0.0/24", 23},
		{"capacity safety cap", "10.0.0.0/8", 29},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := newTaskSubnetPool(tc.cidr, tc.bits); err == nil {
				t.Fatalf("newTaskSubnetPool(%q, %d) succeeded", tc.cidr, tc.bits)
			}
		})
	}
}

type testNetworkCreate struct {
	Name           string            `json:"Name"`
	Internal       bool              `json:"Internal"`
	CheckDuplicate bool              `json:"CheckDuplicate"`
	Labels         map[string]string `json:"Labels"`
	IPAM           struct {
		Driver string                    `json:"Driver"`
		Config []dockerNetworkIPAMConfig `json:"Config"`
	} `json:"IPAM"`
}

type testNetworkDocker struct {
	mu                 sync.Mutex
	networks           map[string]*dockerNetworkSummary
	ids                map[string]string
	nextID             int
	creates            []testNetworkCreate
	deleted            []string
	omitListContainers bool
	createHook         func(req testNetworkCreate) (status int, body string, handled bool)
	inspectHook        func(ref string) (status int, body string, handled bool)
}

func newTestNetworkDocker() *testNetworkDocker {
	return &testNetworkDocker{
		networks: map[string]*dockerNetworkSummary{},
		ids:      map[string]string{},
	}
}

func (f *testNetworkDocker) addNetwork(
	name, id, subnet, gateway string, internal bool,
	labels map[string]string, containers map[string]any,
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addNetworkLocked(name, id, subnet, gateway, internal, labels, containers)
}

func (f *testNetworkDocker) addNetworkLocked(
	name, id, subnet, gateway string, internal bool,
	labels map[string]string, containers map[string]any,
) {
	if id == "" {
		f.nextID++
		id = fmt.Sprintf("net-%d", f.nextID)
	}
	n := &dockerNetworkSummary{
		ID:         id,
		Name:       name,
		Driver:     "bridge",
		Internal:   internal,
		Labels:     labels,
		Containers: containers,
	}
	if subnet != "" {
		n.IPAM.Config = []dockerNetworkIPAMConfig{{Subnet: subnet, Gateway: gateway}}
	}
	f.networks[name] = n
	f.ids[id] = name
}

func (f *testNetworkDocker) findLocked(ref string) *dockerNetworkSummary {
	if n := f.networks[ref]; n != nil {
		return n
	}
	if name := f.ids[ref]; name != "" {
		return f.networks[name]
	}
	return nil
}

func (f *testNetworkDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/_ping" {
		_, _ = io.WriteString(w, "OK")
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/networks" {
		f.mu.Lock()
		out := make([]dockerNetworkSummary, 0, len(f.networks))
		for _, n := range f.networks {
			cp := *n
			if f.omitListContainers {
				cp.Containers = nil
			}
			out = append(out, cp)
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/networks/") {
		ref := strings.TrimPrefix(r.URL.Path, "/networks/")
		f.mu.Lock()
		hook := f.inspectHook
		f.mu.Unlock()
		if hook != nil {
			if status, body, handled := hook(ref); handled {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, body)
				return
			}
		}
		f.mu.Lock()
		n := f.findLocked(ref)
		var cp dockerNetworkSummary
		found := n != nil
		if found {
			cp = *n
		}
		f.mu.Unlock()
		if !found {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(cp)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/networks/create" {
		var req testNetworkCreate
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		hook := f.createHook
		f.mu.Unlock()
		if hook != nil {
			if status, body, handled := hook(req); handled {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, body)
				return
			}
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, exists := f.networks[req.Name]; exists {
			http.Error(w, `{"message":"network with name `+req.Name+` already exists"}`, http.StatusConflict)
			return
		}
		for _, cfg := range req.IPAM.Config {
			requested, err := netip.ParsePrefix(cfg.Subnet)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			for _, existing := range f.networks {
				for _, ec := range existing.IPAM.Config {
					prefix, err := netip.ParsePrefix(ec.Subnet)
					if err == nil && prefixesOverlap(requested, prefix) {
						http.Error(w, `{"message":"Pool overlaps with other one on this address space"}`, http.StatusConflict)
						return
					}
				}
			}
		}
		subnet, gateway := "", ""
		if len(req.IPAM.Config) > 0 {
			subnet = req.IPAM.Config[0].Subnet
			gateway = req.IPAM.Config[0].Gateway
		}
		f.nextID++
		id := fmt.Sprintf("net-%d", f.nextID)
		f.creates = append(f.creates, req)
		f.addNetworkLocked(req.Name, id, subnet, gateway, req.Internal, req.Labels, nil)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"Id": id})
		return
	}
	if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/networks/") {
		ref := strings.TrimPrefix(r.URL.Path, "/networks/")
		f.mu.Lock()
		defer f.mu.Unlock()
		n := f.findLocked(ref)
		if n == nil {
			http.NotFound(w, r)
			return
		}
		if len(n.Containers) > 0 {
			http.Error(w, "network has active endpoints", http.StatusForbidden)
			return
		}
		delete(f.networks, n.Name)
		delete(f.ids, n.ID)
		f.deleted = append(f.deleted, n.ID)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.NotFound(w, r)
}

func prefixesOverlap(a, b netip.Prefix) bool {
	a, b = a.Masked(), b.Masked()
	return a.Contains(b.Addr()) || b.Contains(a.Addr())
}

func newPoolTestBackend(t *testing.T, pool string, bits int, fake *testNetworkDocker) *DockerBackend {
	t.Helper()
	b, err := NewDockerBackendChecked(DockerConfig{
		WorkspaceRoot:  t.TempDir(),
		AuditRoot:      t.TempDir(),
		TaskSubnetPool: pool,
		TaskSubnetBits: bits,
	})
	if err != nil {
		t.Fatalf("NewDockerBackendChecked: %v", err)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	tr := b.http.Transport.(*http.Transport)
	tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	t.Cleanup(tr.CloseIdleConnections)
	return b
}

func taskNetworkLabels(taskID string) map[string]string {
	return map[string]string{LabelManagedBy: ManagedByRunner, LabelTask: taskID}
}

func TestDockerEnsureTaskNetworkAllocatesPoolSlotsAndReusesExisting(t *testing.T) {
	ctx := context.Background()
	fake := newTestNetworkDocker()
	fake.addNetwork("egress-net", "egress", "172.18.0.0/16", "172.18.0.1", false, map[string]string{LabelManagedBy: ManagedByRunner}, nil)
	fake.addNetwork("suncrow-task-old", "old", "172.25.0.0/16", "172.25.0.1", true, taskNetworkLabels("old"), nil)
	fake.addNetwork("external", "external", "10.200.0.0/29", "10.200.0.1", false, nil, nil)
	b := newPoolTestBackend(t, "10.200.0.0/24", 29, fake)

	if err := b.ensureNetwork(ctx, "suncrow-task-old", true, "old"); err != nil {
		t.Fatalf("legacy existing network reuse: %v", err)
	}
	if len(fake.creates) != 0 {
		t.Fatalf("existing legacy network caused %d creates", len(fake.creates))
	}
	if err := b.ensureNetwork(ctx, "suncrow-task-t1", true, "t1"); err != nil {
		t.Fatalf("ensure t1: %v", err)
	}
	if err := b.ensureNetwork(ctx, "suncrow-task-t1", true, "t1"); err != nil {
		t.Fatalf("ensure t1 again: %v", err)
	}
	if err := b.ensureNetwork(ctx, "suncrow-task-t2", true, "t2"); err != nil {
		t.Fatalf("ensure t2: %v", err)
	}
	if len(fake.creates) != 2 {
		t.Fatalf("creates = %d, want 2", len(fake.creates))
	}
	for i, want := range []struct{ subnet, gateway string }{
		{"10.200.0.8/29", "10.200.0.9"},
		{"10.200.0.16/29", "10.200.0.17"},
	} {
		create := fake.creates[i]
		if !create.Internal || create.IPAM.Driver != "default" || len(create.IPAM.Config) != 1 {
			t.Fatalf("create %d = %+v, want internal default IPAM", i, create)
		}
		if !create.CheckDuplicate {
			t.Fatalf("create %d did not request duplicate-name detection", i)
		}
		if got := create.IPAM.Config[0]; got.Subnet != want.subnet || got.Gateway != want.gateway {
			t.Fatalf("create %d subnet/gateway = %+v, want %+v", i, got, want)
		}
		if create.Labels[LabelManagedBy] != ManagedByRunner || create.Labels[LabelTask] != fmt.Sprintf("t%d", i+1) {
			t.Fatalf("create %d labels = %v", i, create.Labels)
		}
	}
}

func TestDockerEnsureTaskNetworkPoolExhausted(t *testing.T) {
	fake := newTestNetworkDocker()
	fake.addNetwork("external", "external", "10.200.0.0/24", "10.200.0.1", false, nil, nil)
	b := newPoolTestBackend(t, "10.200.0.0/24", 29, fake)
	err := b.ensureNetwork(context.Background(), "suncrow-task-t1", true, "t1")
	if !errors.Is(err, ErrTaskNetworkPoolExhausted) {
		t.Fatalf("ensureNetwork error = %v, want ErrTaskNetworkPoolExhausted", err)
	}
	if len(fake.creates) != 0 {
		t.Fatalf("creates = %d, want 0", len(fake.creates))
	}
}

func TestDockerEnsureTaskNetworkRetriesConcurrentConflicts(t *testing.T) {
	ctx := context.Background()

	t.Run("same name created by another runner", func(t *testing.T) {
		fake := newTestNetworkDocker()
		var hookCalls int
		fake.createHook = func(req testNetworkCreate) (int, string, bool) {
			if hookCalls > 0 {
				return 0, "", false
			}
			hookCalls++
			cfg := req.IPAM.Config[0]
			fake.addNetwork(req.Name, "concurrent-id", cfg.Subnet, cfg.Gateway, req.Internal, req.Labels, nil)
			return http.StatusConflict, `{"message":"network already exists"}`, true
		}
		b := newPoolTestBackend(t, "10.200.0.0/24", 29, fake)
		if err := b.ensureNetwork(ctx, "suncrow-task-t1", true, "t1"); err != nil {
			t.Fatalf("ensureNetwork after same-name 409: %v", err)
		}
		if hookCalls != 1 {
			t.Fatalf("hook calls = %d, want 1", hookCalls)
		}
	})

	t.Run("subnet taken between list and create", func(t *testing.T) {
		fake := newTestNetworkDocker()
		var hookCalls int
		fake.createHook = func(req testNetworkCreate) (int, string, bool) {
			if hookCalls > 0 {
				return 0, "", false
			}
			hookCalls++
			cfg := req.IPAM.Config[0]
			fake.addNetwork("raced-external", "raced-external", cfg.Subnet, cfg.Gateway, false, nil, nil)
			return http.StatusConflict, `{"message":"Pool overlaps with other one on this address space"}`, true
		}
		b := newPoolTestBackend(t, "10.200.0.0/24", 29, fake)
		if err := b.ensureNetwork(ctx, "suncrow-task-t1", true, "t1"); err != nil {
			t.Fatalf("ensureNetwork after overlap 409: %v", err)
		}
		if len(fake.creates) != 1 || fake.creates[0].IPAM.Config[0].Subnet != "10.200.0.8/29" {
			t.Fatalf("creates = %+v, want t1 at 10.200.0.8/29", fake.creates)
		}
	})
}

func TestDockerEnsureTaskNetworkConcurrentAllocationIsUnique(t *testing.T) {
	fake := newTestNetworkDocker()
	b := newPoolTestBackend(t, "10.200.0.0/26", 29, fake)
	const tasks = 8
	var wg sync.WaitGroup
	errs := make(chan error, tasks)
	for i := 0; i < tasks; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			taskID := fmt.Sprintf("c%d", i)
			errs <- b.ensureNetwork(context.Background(), "suncrow-task-"+taskID, true, taskID)
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ensureNetwork: %v", err)
		}
	}
	if len(fake.creates) != tasks {
		t.Fatalf("creates = %d, want %d", len(fake.creates), tasks)
	}
	seen := map[string]bool{}
	for _, create := range fake.creates {
		subnet := create.IPAM.Config[0].Subnet
		if seen[subnet] {
			t.Fatalf("duplicate allocated subnet %s", subnet)
		}
		seen[subnet] = true
	}
}

func TestDockerEnsureTaskNetworkPoolDisabled(t *testing.T) {
	fake := newTestNetworkDocker()
	b := newPoolTestBackend(t, "off", 29, fake)
	if err := b.ensureNetwork(context.Background(), "suncrow-task-t1", true, "t1"); err != nil {
		t.Fatalf("ensureNetwork with pool off: %v", err)
	}
	if len(fake.creates) != 1 || len(fake.creates[0].IPAM.Config) != 0 {
		t.Fatalf("creates = %+v, want one create without explicit IPAM", fake.creates)
	}
	_, enabled, err := b.TaskNetworkPoolStatus(context.Background())
	if err != nil || enabled {
		t.Fatalf("TaskNetworkPoolStatus enabled=%v err=%v, want disabled", enabled, err)
	}
}

func TestDockerSweepOrphanNetworks(t *testing.T) {
	fake := newTestNetworkDocker()
	fake.omitListContainers = true
	fake.addNetwork("suncrow-task-orphan", "orphan-id", "10.200.0.0/29", "10.200.0.1", true, taskNetworkLabels("orphan"), nil)
	fake.addNetwork("suncrow-task-attached", "attached-id", "10.200.0.8/29", "10.200.0.9", true, taskNetworkLabels("attached"),
		map[string]any{"container-1": map[string]any{}})
	fake.addNetwork("suncrow-task-active", "active-id", "10.200.0.16/29", "10.200.0.17", true, taskNetworkLabels("active"), nil)
	fake.addNetwork("suncrow-task-foreign", "foreign-id", "10.200.0.24/29", "10.200.0.25", true, nil, nil)
	fake.addNetwork("suncrow-task-mismatch", "mismatch-id", "10.200.0.32/29", "10.200.0.33", true,
		map[string]string{LabelManagedBy: ManagedByRunner, LabelTask: "other"}, nil)
	fake.addNetwork("egress-net", "egress-id", "172.18.0.0/16", "172.18.0.1", false,
		map[string]string{LabelManagedBy: ManagedByRunner}, nil)

	b := newPoolTestBackend(t, "10.200.0.0/24", 29, fake)
	b.tasks["active"] = &taskContainers{taskID: "active"}
	removed, err := b.SweepOrphanNetworks(context.Background())
	if err != nil {
		t.Fatalf("SweepOrphanNetworks: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "orphan-id" {
		t.Fatalf("deleted = %v, want [orphan-id]", fake.deleted)
	}
	if fake.findByID("orphan-id") != nil {
		t.Fatal("orphan network still exists after sweep")
	}
	for _, id := range []string{"attached-id", "active-id", "foreign-id", "mismatch-id", "egress-id"} {
		if fake.findByID(id) == nil {
			t.Fatalf("network %s was wrongly deleted", id)
		}
	}
}

func (f *testNetworkDocker) findByID(id string) *dockerNetworkSummary {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.findLocked(id)
}

func TestDockerSweepOrphanNetworksContinuesAfterInspectError(t *testing.T) {
	fake := newTestNetworkDocker()
	fake.addNetwork("suncrow-task-bad", "bad-id", "10.200.0.0/29", "10.200.0.1", true, taskNetworkLabels("bad"), nil)
	fake.addNetwork("suncrow-task-good", "good-id", "10.200.0.8/29", "10.200.0.9", true, taskNetworkLabels("good"), nil)
	fake.inspectHook = func(ref string) (int, string, bool) {
		if ref == "bad-id" {
			return http.StatusInternalServerError, "boom", true
		}
		return 0, "", false
	}
	b := newPoolTestBackend(t, "10.200.0.0/24", 29, fake)
	removed, err := b.SweepOrphanNetworks(context.Background())
	if err == nil || !strings.Contains(err.Error(), "bad-id") {
		t.Fatalf("SweepOrphanNetworks err = %v, want inspect error for bad-id", err)
	}
	if removed != 1 || len(fake.deleted) != 1 || fake.deleted[0] != "good-id" {
		t.Fatalf("removed=%d deleted=%v, want good-id reclaimed despite bad-id error", removed, fake.deleted)
	}
}

func TestDockerProxyNeverListIncludesWholeTaskPoolOnce(t *testing.T) {
	fake := newTestNetworkDocker()
	fake.addNetwork("egress-net", "egress", "172.18.0.0/16", "172.18.0.1", false, nil, nil)
	fake.addNetwork("bridge", "bridge", "172.17.0.0/16", "172.17.0.1", false, nil, nil)
	fake.addNetwork("suncrow-task-t1", "task", "10.200.0.0/29", "10.200.0.1", true, taskNetworkLabels("t1"), nil)
	b := newPoolTestBackend(t, "10.200.0.0/24", 29, fake)
	raw, err := b.proxyNeverList(context.Background(), "suncrow-task-t1")
	if err != nil {
		t.Fatalf("proxyNeverList: %v", err)
	}
	entries := ParseCSV(raw)
	for _, want := range []string{"10.200.0.0/24", "172.18.0.0/16", "172.17.0.1/32"} {
		if !containsString(entries, want) {
			t.Errorf("never list lacks %s: %s", want, raw)
		}
	}
	for _, unwanted := range []string{"10.200.0.0/29", "10.200.0.1/32", "172.18.0.1/32"} {
		if containsString(entries, unwanted) {
			t.Errorf("never list should be covered by a broader subnet, found %s: %s", unwanted, raw)
		}
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestDockerPoolHealthAndExhaustedClientError(t *testing.T) {
	fake := newTestNetworkDocker()
	fake.addNetwork("occupied", "occupied", "10.200.0.0/29", "10.200.0.1", false, nil, nil)
	fake.addNetwork("wide", "wide", "10.200.0.64/26", "10.200.0.65", false, nil, nil)
	b := newPoolTestBackend(t, "10.200.0.0/24", 29, fake)
	rs, err := NewRunnerServer("tok", "test", b)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rs.Handler())
	defer srv.Close()
	client := NewClient(srv.URL, "tok")
	health, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if health.TaskNetworkPool == nil {
		t.Fatal("health response omitted task_network_pool")
	}
	want := TaskNetworkPoolStatus{CIDR: "10.200.0.0/24", SubnetBits: 29, Capacity: 32, Used: 9}
	if *health.TaskNetworkPool != want {
		t.Fatalf("task_network_pool = %+v, want %+v", *health.TaskNetworkPool, want)
	}
	if err := b.ensureNetwork(context.Background(), "suncrow-task-t1", true, "t1"); err != nil {
		t.Fatalf("ensureNetwork: %v", err)
	}
	health, err = client.Health(context.Background())
	if err != nil {
		t.Fatalf("Health after create: %v", err)
	}
	if health.TaskNetworkPool == nil || health.TaskNetworkPool.Used != want.Used+1 {
		t.Fatalf("task_network_pool after create = %+v, want used=%d", health.TaskNetworkPool, want.Used+1)
	}
	if removed, err := b.SweepOrphanNetworks(context.Background()); err != nil || removed != 1 {
		t.Fatalf("SweepOrphanNetworks = %d, %v; want 1 removed", removed, err)
	}
	health, err = client.Health(context.Background())
	if err != nil {
		t.Fatalf("Health after sweep: %v", err)
	}
	if health.TaskNetworkPool == nil || health.TaskNetworkPool.Used != want.Used {
		t.Fatalf("task_network_pool after sweep = %+v, want used=%d", health.TaskNetworkPool, want.Used)
	}

	fault := &poolExhaustedBackend{err: fmt.Errorf("%w: pool 10.200.0.0/24", ErrTaskNetworkPoolExhausted)}
	faultServer, err := NewRunnerServer("tok", "test", fault)
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(faultServer.Handler())
	defer httpSrv.Close()
	req, err := http.NewRequest(http.MethodPost, httpSrv.URL+"/v1/tasks/42/exec",
		strings.NewReader(`{"argv":["true"],"timeout_ms":1000}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), runnerCodeTaskNetworkPoolExhausted) {
		t.Fatalf("pool exhausted response = %d %s, want 503 with error code", resp.StatusCode, body)
	}
	faultClient := NewClient(httpSrv.URL, "tok")
	_, err = faultClient.Exec(context.Background(), "42", ExecRequest{Argv: []string{"true"}, TimeoutMS: 1000})
	if !errors.Is(err, ErrTaskNetworkPoolExhausted) || !IsUnavailable(err) {
		t.Fatalf("client pool exhausted error = %v, want ErrTaskNetworkPoolExhausted and IsUnavailable", err)
	}
}

type poolExhaustedBackend struct {
	err error
}

func (b *poolExhaustedBackend) Ping(context.Context) error           { return nil }
func (b *poolExhaustedBackend) Recover(context.Context) (int, error) { return 0, nil }
func (b *poolExhaustedBackend) WorkerCount() int                     { return 0 }
func (b *poolExhaustedBackend) Exec(context.Context, string, ExecRequest) (ExecResponse, error) {
	return ExecResponse{}, b.err
}
func (b *poolExhaustedBackend) Kill(context.Context, string) error   { return ErrNotFound }
func (b *poolExhaustedBackend) Delete(context.Context, string) error { return ErrNotFound }

func TestLiveDockerTaskNetworkPoolCreateAndSweep(t *testing.T) {
	if os.Getenv("SUNCROW_SANDBOX_DOCKER_TEST") != "1" {
		t.Skip("set SUNCROW_SANDBOX_DOCKER_TEST=1 to run live Docker network-pool tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	prefix := fmt.Sprintf("suncrow-netpool-test-%d-", time.Now().UnixNano())
	b, err := NewDockerBackendChecked(DockerConfig{
		SocketPath:     "/var/run/docker.sock",
		TaskNetPrefix:  prefix,
		TaskSubnetPool: "10.253.253.0/24",
		TaskSubnetBits: 29,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Ping(ctx); err != nil {
		t.Fatalf("Docker ping: %v", err)
	}
	taskID := fmt.Sprintf("live%d", time.Now().UnixNano())
	name := prefix + taskID
	t.Cleanup(func() { _ = b.removeNetwork(context.Background(), name) })
	if err := b.ensureNetwork(ctx, name, true, taskID); err != nil {
		t.Fatalf("ensureNetwork: %v", err)
	}
	info, found, err := b.inspectNetwork(ctx, name)
	if err != nil || !found {
		t.Fatalf("inspect created network: found=%v err=%v", found, err)
	}
	if !info.Internal || len(info.IPAM.Config) != 1 {
		t.Fatalf("created network = %+v, want internal with one IPAM config", info)
	}
	cfg := info.IPAM.Config[0]
	subnet, err := netip.ParsePrefix(cfg.Subnet)
	if err != nil || subnet.Bits() != 29 || !netip.MustParsePrefix("10.253.253.0/24").Contains(subnet.Addr()) {
		t.Fatalf("created subnet = %q, want /29 inside 10.253.253.0/24", cfg.Subnet)
	}
	gateway, err := netip.ParseAddr(cfg.Gateway)
	if err != nil || !subnet.Contains(gateway) {
		t.Fatalf("gateway = %q, want inside %s", cfg.Gateway, subnet)
	}
	removed, err := b.SweepOrphanNetworks(ctx)
	if err != nil || removed != 1 {
		t.Fatalf("SweepOrphanNetworks = %d, %v; want 1 removed", removed, err)
	}
	if _, found, err := b.inspectNetwork(ctx, name); err != nil || found {
		t.Fatalf("orphan network still present after sweep: found=%v err=%v", found, err)
	}
}
