package sandbox

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DockerConfig configures the DockerBackend for suncrow-runner.
type DockerConfig struct {
	SocketPath        string // default /var/run/docker.sock
	WorkerImage       string // default suncrow-worker:local
	ProxyImage        string // default suncrow-egress-proxy:local
	WorkspaceRoot     string // panel/runner path, default /app/data/tasks
	HostWorkspaceRoot string // host path used in Docker bind mounts (defaults to WorkspaceRoot)
	AuditRoot         string // proxy-only egress audit log dir (never mounted into worker)
	HostAuditRoot     string // host path used in Docker bind mounts for AuditRoot
	TaskNetPrefix     string // default suncrow-task-
	EgressNet         string // default egress-net
	// TaskSubnetPool is the dedicated IPv4 pool for per-task networks
	// (default 10.200.0.0/16). Set to "off" to fall back to Docker's
	// automatic address allocation.
	TaskSubnetPool string
	// TaskSubnetBits is the prefix length of each task subnet inside
	// TaskSubnetPool (default 29).
	TaskSubnetBits int
	// TaskDNS overrides the DNS servers of the egress proxy. The worker does
	// not resolve names, so it keeps no DNS configuration. Empty keeps
	// Docker's default (the embedded resolver at 127.0.0.11). On Docker
	// Desktop, and any host where the embedded resolver forwards to a slow
	// upstream, per-request DNS overhead can exceed the egress proxy's
	// resolve budget; explicit servers keep it low.
	TaskDNS []string
	// RunnerID isolates this runner's containers and networks from other
	// runners sharing the same Docker daemon. Empty derives a stable value
	// from the host name and workspace/audit roots (see deriveRunnerID).
	RunnerID string
}

type taskContainers struct {
	taskID    string
	workerID  string
	proxyID   string
	netName   string
	scopeHash string
	egressKey string
	// cleanupMu serializes creation, recovery on exec, and cleanup for this task.
	// Commands may execute concurrently, but lifecycle changes share this lock.
	cleanupMu sync.Mutex
}

// cleanupTimeout bounds Docker calls that must still complete after the
// caller's request context is gone (a paused or deleted task). Cleanup never
// inherits cancellation: a cancelled request must not turn into a silent no-op
// while a worker or proxy keeps running.
const cleanupTimeout = 30 * time.Second

// cleanupContext detaches from ctx cancellation and applies a fresh bound.
func cleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
}

// DockerBackend implements Backend using Docker Engine's Unix socket REST API.
type DockerBackend struct {
	cfg       DockerConfig
	http      *http.Client
	mu        sync.Mutex
	networkMu sync.Mutex
	tasks     map[string]*taskContainers
	pool      *taskSubnetPool
	poolErr   error

	poolStatusMu        sync.Mutex
	poolStatusRefreshMu sync.Mutex
	poolStatus          TaskNetworkPoolStatus
	poolStatusAt        time.Time
	poolStatusOK        bool
	poolStatusGen       uint64

	statsMu    sync.Mutex
	statsCache map[string]cachedContainerStats
}

type dockerNetworkIPAMConfig struct {
	Subnet  string `json:"Subnet"`
	Gateway string `json:"Gateway"`
}

type dockerNetworkSummary struct {
	ID         string            `json:"Id"`
	Name       string            `json:"Name"`
	Driver     string            `json:"Driver"`
	Internal   bool              `json:"Internal"`
	Labels     map[string]string `json:"Labels"`
	Containers map[string]any    `json:"Containers"`
	IPAM       struct {
		Config []dockerNetworkIPAMConfig `json:"Config"`
	} `json:"IPAM"`
}

func newDockerBackendBase(cfg DockerConfig) *DockerBackend {
	if cfg.SocketPath == "" {
		cfg.SocketPath = "/var/run/docker.sock"
	}
	if cfg.WorkerImage == "" {
		cfg.WorkerImage = DefaultWorkerImage
	}
	if cfg.ProxyImage == "" {
		cfg.ProxyImage = DefaultProxyImage
	}
	if cfg.WorkspaceRoot == "" {
		cfg.WorkspaceRoot = DefaultWorkspaceRoot
	}
	if cfg.HostWorkspaceRoot == "" {
		cfg.HostWorkspaceRoot = cfg.WorkspaceRoot
	}
	if cfg.AuditRoot == "" {
		cfg.AuditRoot = DefaultAuditRoot
	}
	if cfg.HostAuditRoot == "" {
		cfg.HostAuditRoot = cfg.AuditRoot
	}
	if cfg.TaskNetPrefix == "" {
		cfg.TaskNetPrefix = DefaultTaskNetPrefix
	}
	if cfg.EgressNet == "" {
		cfg.EgressNet = DefaultEgressNet
	}
	if strings.TrimSpace(cfg.RunnerID) == "" {
		cfg.RunnerID = deriveRunnerID(cfg)
	}
	cfg.RunnerID = strings.TrimSpace(cfg.RunnerID)
	sock := cfg.SocketPath
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}
	return &DockerBackend{
		cfg:   cfg,
		http:  &http.Client{Transport: tr},
		tasks: map[string]*taskContainers{},
	}
}

// NewDockerBackendChecked constructs a DockerBackend and validates its task
// subnet pool configuration. Runners should use this constructor so an invalid
// pool fails startup instead of surfacing on the first task.
func NewDockerBackendChecked(cfg DockerConfig) (*DockerBackend, error) {
	b := newDockerBackendBase(cfg)
	pool, err := newTaskSubnetPool(cfg.TaskSubnetPool, cfg.TaskSubnetBits)
	if err != nil {
		return nil, err
	}
	b.pool = pool
	return b, nil
}

// NewDockerBackend creates a DockerBackend talking to cfg.SocketPath. Config
// validation errors are retained and returned when a task network is needed;
// use NewDockerBackendChecked to fail fast.
func NewDockerBackend(cfg DockerConfig) *DockerBackend {
	b := newDockerBackendBase(cfg)
	pool, err := newTaskSubnetPool(cfg.TaskSubnetPool, cfg.TaskSubnetBits)
	if err != nil {
		b.poolErr = err
	} else {
		b.pool = pool
	}
	return b
}

func (b *DockerBackend) dockerDo(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := b.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDockerUnavailable, err)
	}
	return resp, nil
}

// dockerStreamDo performs one Docker API call on a dedicated, non-pooled
// connection. Docker's /exec/{id}/start upgrades the response into a raw
// multiplexed stream; sharing a keep-alive pool with ordinary JSON API calls
// risks leftover frames or a stale connection being reused by the next call.
func (b *DockerBackend) dockerStreamDo(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	base, ok := b.http.Transport.(*http.Transport)
	if !ok || base == nil {
		resp, err := b.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrDockerUnavailable, err)
		}
		return resp, nil
	}
	tr := base.Clone()
	tr.DisableKeepAlives = true
	tr.MaxIdleConns = 0
	tr.MaxIdleConnsPerHost = -1
	client := *b.http
	client.Transport = tr
	resp, err := client.Do(req)
	if err != nil {
		tr.CloseIdleConnections()
		return nil, fmt.Errorf("%w: %v", ErrDockerUnavailable, err)
	}
	if resp.Body != nil {
		resp.Body = &transportClosingBody{ReadCloser: resp.Body, tr: tr}
	}
	return resp, nil
}

type transportClosingBody struct {
	io.ReadCloser
	tr *http.Transport
}

func (b *transportClosingBody) Close() error {
	err := b.ReadCloser.Close()
	if b.tr != nil {
		b.tr.CloseIdleConnections()
	}
	return err
}

// Ping verifies the Docker daemon is reachable.
func (b *DockerBackend) Ping(ctx context.Context) error {
	resp, err := b.dockerDo(ctx, http.MethodGet, "/_ping", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%w: ping HTTP %d", ErrDockerUnavailable, resp.StatusCode)
	}
	return nil
}

// WorkerCount returns the number of tracked task workers.
func (b *DockerBackend) WorkerCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.tasks)
}

// Purge removes every container and network this runner created, identified
// strictly by the suncrow.managed_by label. It is used by the agent's explicit
// uninstall --purge path; task workspaces and the identity directory are the
// caller's responsibility.
func (b *DockerBackend) Purge(ctx context.Context) (PurgeResult, error) {
	var out PurgeResult
	var errs []error
	if err := b.Ping(ctx); err != nil {
		return out, err
	}

	b.mu.Lock()
	b.tasks = map[string]*taskContainers{}
	b.mu.Unlock()

	filters, _ := json.Marshal(map[string][]string{
		"label": {LabelManagedBy + "=" + ManagedByRunner},
	})
	resp, err := b.dockerDo(ctx, http.MethodGet, "/containers/json?all=true&filters="+url.QueryEscape(string(filters)), nil)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return out, fmt.Errorf("%w: list containers HTTP %d: %s", ErrDockerUnavailable, resp.StatusCode, string(raw))
	}
	var containers []struct {
		ID     string            `json:"Id"`
		Labels map[string]string `json:"Labels"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&containers); err != nil {
		return out, err
	}
	for _, c := range containers {
		if !b.ownsManaged(c.Labels) || c.ID == "" {
			continue
		}
		del, err := b.dockerDo(ctx, http.MethodDelete, "/containers/"+url.PathEscape(c.ID)+"?force=true&v=true", nil)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		del.Body.Close()
		if del.StatusCode >= 300 && del.StatusCode != http.StatusNotFound {
			errs = append(errs, fmt.Errorf("remove container %s: HTTP %d", c.ID, del.StatusCode))
			continue
		}
		out.Containers++
	}

	resp, err = b.dockerDo(ctx, http.MethodGet, "/networks?filters="+url.QueryEscape(string(filters)), nil)
	if err != nil {
		return out, errors.Join(append(errs, err)...)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		errs = append(errs, fmt.Errorf("%w: list networks HTTP %d: %s", ErrDockerUnavailable, resp.StatusCode, string(raw)))
		return out, errors.Join(errs...)
	}
	var networks []struct {
		ID     string            `json:"Id"`
		Name   string            `json:"Name"`
		Labels map[string]string `json:"Labels"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&networks); err != nil {
		errs = append(errs, err)
		return out, errors.Join(errs...)
	}
	for _, n := range networks {
		if !b.ownsManaged(n.Labels) || n.ID == "" {
			continue
		}
		del, err := b.dockerDo(ctx, http.MethodDelete, "/networks/"+url.PathEscape(n.ID), nil)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		del.Body.Close()
		if del.StatusCode >= 300 && del.StatusCode != http.StatusNotFound {
			errs = append(errs, fmt.Errorf("remove network %s (%s): HTTP %d", n.Name, n.ID, del.StatusCode))
			continue
		}
		out.Networks++
	}
	if len(errs) > 0 {
		return out, errors.Join(errs...)
	}
	return out, nil
}

// Recover discovers existing runner-created containers by label on startup.
// It strictly filters by suncrow.managed_by=suncrow-runner so it never adopts foreign containers.
func (b *DockerBackend) Recover(ctx context.Context) (int, error) {
	filters, _ := json.Marshal(map[string][]string{
		"label": {LabelManagedBy + "=" + ManagedByRunner},
	})
	resp, err := b.dockerDo(ctx, http.MethodGet, "/containers/json?all=true&filters="+url.QueryEscape(string(filters)), nil)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return 0, fmt.Errorf("%w: list containers HTTP %d: %s", ErrDockerUnavailable, resp.StatusCode, string(raw))
	}
	var list []struct {
		ID     string            `json:"Id"`
		Labels map[string]string `json:"Labels"`
		State  string            `json:"State"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return 0, err
	}
	var proxies []string
	b.mu.Lock()
	for _, c := range list {
		if !b.ownsManaged(c.Labels) {
			continue
		}
		tid := c.Labels[LabelTask]
		if ValidateTaskID(tid) != nil {
			continue
		}
		tc := b.tasks[tid]
		if tc == nil {
			tc = &taskContainers{taskID: tid, netName: b.cfg.TaskNetPrefix + tid}
			b.tasks[tid] = tc
		}
		switch c.Labels[LabelComponent] {
		case ComponentWorker:
			tc.workerID = c.ID
		case ComponentProxy:
			// Its scope and never-list are unknown here, and a runner update may
			// have changed them. ensureTask starts a new one at the next command.
			// Keep tracking a proxy that cannot be removed so cleanup can retry.
			tc.proxyID = c.ID
			proxies = append(proxies, c.ID)
		}
	}
	n := len(b.tasks)
	b.mu.Unlock()
	for _, id := range proxies {
		if err := b.removeContainer(ctx, id); err != nil {
			log.Printf("[runner] recover: %v", err)
		}
	}
	return n, nil
}

func (b *DockerBackend) ensureNetwork(ctx context.Context, name string, internal bool, taskID string) error {
	if taskID != "" {
		// Serialize task-network inspection/creation with orphan sweeping.
		// Otherwise a sweep could remove a containerless network immediately
		// after ensureNetwork observed and reused it.
		b.networkMu.Lock()
		defer b.networkMu.Unlock()
		if b.poolErr != nil {
			return b.poolErr
		}
	}
	existing, found, err := b.inspectNetwork(ctx, name)
	if err != nil {
		return err
	}
	if found {
		return b.validateExistingNetwork(existing, name, internal, taskID)
	}
	if taskID != "" && b.pool != nil {
		return b.createTaskNetworkFromPool(ctx, name, internal, taskID)
	}
	status, detail, err := b.postNetworkCreate(ctx, name, internal, taskID, nil, nil)
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 {
		return nil
	}
	if status == http.StatusConflict {
		// Another caller may have created the same network between our
		// inspect and create calls. Re-inspect and validate it instead of
		// treating every 409 as success.
		existing, found, inspectErr := b.inspectNetwork(ctx, name)
		if inspectErr != nil {
			return inspectErr
		}
		if found {
			return b.validateExistingNetwork(existing, name, internal, taskID)
		}
	}
	return fmt.Errorf("create network %s: HTTP %d: %s", name, status, detail)
}

func (b *DockerBackend) inspectNetwork(ctx context.Context, name string) (*dockerNetworkSummary, bool, error) {
	resp, err := b.dockerDo(ctx, http.MethodGet, "/networks/"+url.PathEscape(name), nil)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, false, fmt.Errorf("inspect network %s: HTTP %d: %s", name, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var existing dockerNetworkSummary
	if err := json.NewDecoder(resp.Body).Decode(&existing); err != nil {
		return nil, false, fmt.Errorf("decode network %s: %w", name, err)
	}
	return &existing, true, nil
}

func (b *DockerBackend) validateExistingNetwork(existing *dockerNetworkSummary, name string, internal bool, taskID string) error {
	if internal && !existing.Internal {
		return fmt.Errorf("existing network %s is not internal=true (refusing to attach worker)", name)
	}
	if taskID != "" {
		if existing.Labels[LabelManagedBy] != ManagedByRunner || existing.Labels[LabelTask] != taskID {
			return fmt.Errorf("existing task network %s has untrusted labels %v (refusing to attach worker)", name, existing.Labels)
		}
		if rid := strings.TrimSpace(existing.Labels[LabelRunnerID]); rid != "" && rid != b.cfg.RunnerID {
			return fmt.Errorf("existing task network %s belongs to another runner (%s, this runner is %s)", name, rid, b.cfg.RunnerID)
		}
	}
	return nil
}

func (b *DockerBackend) listNetworks(ctx context.Context) ([]dockerNetworkSummary, error) {
	resp, err := b.dockerDo(ctx, http.MethodGet, "/networks", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("list networks: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var networks []dockerNetworkSummary
	if err := json.NewDecoder(resp.Body).Decode(&networks); err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}
	return networks, nil
}

func (b *DockerBackend) postNetworkCreate(
	ctx context.Context, name string, internal bool, taskID string,
	subnet *netip.Prefix, gateway *netip.Addr,
) (int, string, error) {
	labels := map[string]string{LabelManagedBy: ManagedByRunner}
	if b.cfg.RunnerID != "" {
		labels[LabelRunnerID] = b.cfg.RunnerID
	}
	if taskID != "" {
		labels[LabelTask] = taskID
	}
	payload := map[string]any{
		"Name":           name,
		"CheckDuplicate": true,
		"Driver":         "bridge",
		"Internal":       internal,
		"Labels":         labels,
	}
	if taskID != "" {
		// Per-task bridge networks must not expose the host gateway / management
		// plane to the worker or its egress sidecar.
		payload["Options"] = map[string]string{
			"com.docker.network.bridge.gateway_mode_ipv4": "isolated",
			"com.docker.network.bridge.gateway_mode_ipv6": "isolated",
			"com.docker.network.bridge.inhibit_ipv4":      "true",
		}
	}
	if subnet != nil && gateway != nil {
		payload["IPAM"] = map[string]any{
			"Driver": "default",
			"Config": []map[string]string{{
				"Subnet":  subnet.String(),
				"Gateway": gateway.String(),
			}},
		}
	}
	cresp, err := b.dockerDo(ctx, http.MethodPost, "/networks/create", payload)
	if err != nil {
		return 0, "", err
	}
	defer cresp.Body.Close()
	if cresp.StatusCode >= 200 && cresp.StatusCode < 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(cresp.Body, 4096))
		return cresp.StatusCode, "", nil
	}
	var raw []byte
	if cresp.Body != nil {
		raw, _ = io.ReadAll(io.LimitReader(cresp.Body, 4096))
		return cresp.StatusCode, strings.TrimSpace(string(raw)), nil
	}
	return cresp.StatusCode, "", nil
}

func (b *DockerBackend) createTaskNetworkFromPool(ctx context.Context, name string, internal bool, taskID string) error {
	const maxAttempts = 8
	for attempt := 0; attempt < maxAttempts; attempt++ {
		networks, err := b.listNetworks(ctx)
		if err != nil {
			return err
		}
		occupied := b.pool.occupied(existingNetworkPrefixes(networks))
		subnet, gateway, ok := b.pool.nextFree(occupied)
		if !ok {
			return fmt.Errorf(
				"%w: pool %s with /%d subnets has no free address space",
				ErrTaskNetworkPoolExhausted, b.pool.prefix, b.pool.subnetBits,
			)
		}
		status, detail, err := b.postNetworkCreate(ctx, name, internal, taskID, &subnet, &gateway)
		if err != nil {
			return err
		}
		if status >= 200 && status < 300 {
			b.invalidateTaskNetworkPoolStatus()
			return nil
		}
		if status == http.StatusConflict || strings.Contains(strings.ToLower(detail), "overlap") {
			existing, found, inspectErr := b.inspectNetwork(ctx, name)
			if inspectErr != nil {
				return inspectErr
			}
			if found {
				return b.validateExistingNetwork(existing, name, internal, taskID)
			}
			// A concurrent creator took the subnet. Re-read Docker's network
			// list on the next attempt and allocate a different slot.
			continue
		}
		return fmt.Errorf("create network %s: HTTP %d: %s", name, status, detail)
	}
	return fmt.Errorf("create network %s: address pool changed concurrently after %d attempts", name, maxAttempts)
}

func (b *DockerBackend) networkSubnet(ctx context.Context, name string) (string, error) {
	resp, err := b.dockerDo(ctx, http.MethodGet, "/networks/"+url.PathEscape(name), nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("inspect network %s: HTTP %d: %s", name, resp.StatusCode, string(raw))
	}
	var info struct {
		IPAM struct {
			Config []struct {
				Subnet string `json:"Subnet"`
			} `json:"Config"`
		} `json:"IPAM"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return "", fmt.Errorf("decode network %s: %w", name, err)
	}
	for _, cfg := range info.IPAM.Config {
		if pfx, err := netip.ParsePrefix(strings.TrimSpace(cfg.Subnet)); err == nil && pfx.Addr().Is4() {
			return pfx.Masked().String(), nil
		}
	}
	return "", fmt.Errorf("network %s has no IPv4 subnet", name)
}

// proxyNeverList is the SUNCROW_NEVER_CIDRS of a task's proxy: neverCIDRs, the
// subnets of the egress and task networks, every bridge gateway (an address of
// the Docker host), and the NAT64 forms of the denied IPv4 ranges. Every task's
// proxy accepts any client that reaches it, so no scope may open these.
func (b *DockerBackend) proxyNeverList(ctx context.Context, taskNet string) (string, error) {
	nets, err := b.listNetworks(ctx)
	if err != nil {
		return "", err
	}
	never := mustParsePrefixes(neverCIDRs)
	add := func(p netip.Prefix) {
		if !slices.ContainsFunc(never, func(q netip.Prefix) bool {
			return q.Bits() <= p.Bits() && q.Contains(p.Addr())
		}) {
			never = append(never, p)
		}
	}
	if b.pool != nil {
		// One pool prefix covers every task subnet and gateway. Without it,
		// every task adds its own /29 and gateway, growing each proxy's
		// environment linearly with the number of tasks.
		add(b.pool.prefix)
	}
	egress := false
	for _, n := range nets {
		for _, c := range n.IPAM.Config {
			if (n.Name == b.cfg.EgressNet || n.Name == taskNet) && c.Subnet != "" {
				p, err := netip.ParsePrefix(c.Subnet)
				if err != nil {
					return "", fmt.Errorf("network %s: subnet %q: %w", n.Name, c.Subnet, err)
				}
				add(p.Masked())
				egress = egress || n.Name == b.cfg.EgressNet
			}
			if n.Driver == "bridge" && c.Gateway != "" {
				a, err := netip.ParseAddr(c.Gateway)
				if err != nil {
					return "", fmt.Errorf("network %s: gateway %q: %w", n.Name, c.Gateway, err)
				}
				a = a.Unmap()
				add(netip.PrefixFrom(a, a.BitLen()))
			}
		}
	}
	if !egress {
		return "", fmt.Errorf("network %s: no subnet found", b.cfg.EgressNet)
	}
	never, _ = withNAT64Never(never, nil)
	return joinPrefixes(never), nil
}

func (b *DockerBackend) requireNetwork(ctx context.Context, name string) error {
	resp, err := b.dockerDo(ctx, http.MethodGet, "/networks/"+url.PathEscape(name), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("required upstream network %s does not exist", name)
	}
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("inspect upstream network %s: HTTP %d: %s", name, resp.StatusCode, string(raw))
	}
	return nil
}

func (b *DockerBackend) createTaskEgressSidecar(
	ctx context.Context, taskID, proxyName, taskNet, upstreamNet string, egress taskEgress,
) (string, error) {
	never, err := b.proxyNeverList(ctx, taskNet)
	if err != nil {
		return "", err
	}
	env := []string{
		fmt.Sprintf("SUNCROW_PROXY_PORT=%d", DefaultProxyPort),
		fmt.Sprintf("SUNCROW_SOCKS_PORT=%d", DefaultSocksPort),
		"SUNCROW_NEVER_CIDRS=" + never,
	}
	hostConfig := map[string]any{
		"ReadonlyRootfs": true,
		"CapDrop":        []string{"ALL"},
		"SecurityOpt":    []string{"no-new-privileges:true"},
		"PidsLimit":      int64(128),
		"Memory":         int64(256 << 20),
		"NanoCpus":       int64(500_000_000),
		"NetworkMode":    taskNet,
	}
	if egress.localPolicy {
		subnet, err := b.networkSubnet(ctx, taskNet)
		if err != nil {
			return "", err
		}
		env = append(env,
			"SUNCROW_TASK_ID="+taskID,
			"SUNCROW_SCOPE_DOMAINS="+strings.Join(egress.scopeDomains, ","),
			"SUNCROW_SCOPE_CIDRS="+strings.Join(egress.scopeCIDRs, ","),
			"SUNCROW_DENY_DOMAINS="+strings.Join(egress.denyDomains, ","),
			"SUNCROW_DENY_CIDRS="+strings.Join(egress.denyCIDRs, ","),
			"SUNCROW_EGRESS_LOG_PATH=/audit/egress.jsonl",
			"SUNCROW_EGRESS_ALLOWED_SOURCE="+subnet,
		)
		hostConfig["Binds"] = []string{b.hostAuditDir(ctx, taskID) + ":/audit:rw"}
		if len(b.cfg.TaskDNS) > 0 {
			hostConfig["Dns"] = b.cfg.TaskDNS
		}
	} else {
		subnet, err := b.networkSubnet(ctx, taskNet)
		if err != nil {
			return "", err
		}
		env = append(env,
			"SUNCROW_EGRESS_UPSTREAM_ADDR="+egress.upstream,
			"SUNCROW_EGRESS_ALLOWED_SOURCE="+subnet,
		)
		if egress.bridgeAuth {
			token := BridgeTokenForTask(taskID)
			if token == "" {
				return "", fmt.Errorf(
					"%w: worker bridge credential is unavailable for task %s",
					ErrRunnerUnavailable, taskID,
				)
			}
			env = append(env, "SUNCROW_EGRESS_UPSTREAM_TOKEN="+token)
		}
		if len(egress.extraHosts) > 0 {
			hostConfig["ExtraHosts"] = egress.extraHosts
		}
	}
	spec := map[string]any{
		"Image": b.cfg.ProxyImage,
		"User":  fmt.Sprintf("%d:%d", WorkerUID, WorkerGID),
		"Env":   env,
		"Labels": map[string]string{
			LabelTask:      taskID,
			LabelComponent: ComponentProxy,
			LabelManagedBy: ManagedByRunner,
			LabelRunnerID:  b.cfg.RunnerID,
		},
		"HostConfig": hostConfig,
	}
	pid, err := b.createContainer(ctx, proxyName, spec)
	if err != nil {
		return "", err
	}
	if upstreamNet != taskNet {
		if err := b.connectNetwork(ctx, upstreamNet, pid); err != nil {
			_ = b.removeContainer(ctx, pid)
			return "", err
		}
	}
	if err := b.startContainer(ctx, pid); err != nil {
		_ = b.removeContainer(ctx, pid)
		return "", err
	}
	return pid, nil
}

func (b *DockerBackend) connectNetwork(ctx context.Context, netName, containerID string) error {
	resp, err := b.dockerDo(ctx, http.MethodPost, "/networks/"+url.PathEscape(netName)+"/connect", map[string]any{
		"Container": containerID,
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if strings.Contains(string(raw), "already exists") {
			return nil
		}
		return fmt.Errorf("connect %s to %s: HTTP %d: %s", containerID, netName, resp.StatusCode, string(raw))
	}
	return nil
}

// removeNetwork deletes one task network. A 404 proves the network is already
// absent and therefore counts as success; every transport or non-2xx failure is
// returned so cleanup cannot report success while the network survives.
func (b *DockerBackend) removeNetwork(ctx context.Context, name string) error {
	_, err := b.removeNetworkRef(ctx, name)
	return err
}

// removeNetworkRef deletes one network and reports whether this call removed
// it. A 404 proves the network is already absent and counts as success.
func (b *DockerBackend) removeNetworkRef(ctx context.Context, ref string) (bool, error) {
	if ref == "" {
		return false, nil
	}
	resp, err := b.dockerDo(ctx, http.MethodDelete, "/networks/"+url.PathEscape(ref), nil)
	if err != nil {
		return false, fmt.Errorf("remove network %s: %w", ref, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return false, fmt.Errorf("remove network %s: HTTP %d: %s", ref, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	b.invalidateTaskNetworkPoolStatus()
	return true, nil
}

// removeContainer force-deletes one container. As with removeNetwork, 404 means
// the container is proven absent, and every other failure is reported.
func (b *DockerBackend) removeContainer(ctx context.Context, idOrName string) error {
	if idOrName == "" {
		return nil
	}
	resp, err := b.dockerDo(ctx, http.MethodDelete, "/containers/"+url.PathEscape(idOrName)+"?force=true&v=true", nil)
	if err != nil {
		return fmt.Errorf("remove container %s: %w", idOrName, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("remove container %s: HTTP %d: %s", idOrName, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func (b *DockerBackend) startContainer(ctx context.Context, id string) error {
	resp, err := b.dockerDo(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/start", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotModified {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("start container %s: HTTP %d: %s", id, resp.StatusCode, string(raw))
	}
	return nil
}

func (b *DockerBackend) createContainer(ctx context.Context, name string, spec map[string]any) (string, error) {
	resp, err := b.dockerDo(ctx, http.MethodPost, "/containers/create?name="+url.QueryEscape(name), spec)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("create container %s: HTTP %d: %s", name, resp.StatusCode, string(raw))
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.ID, nil
}

func (b *DockerBackend) resolveHostWorkspaceRoot(ctx context.Context) string {
	if filepath.IsAbs(b.cfg.HostWorkspaceRoot) && b.cfg.HostWorkspaceRoot != b.cfg.WorkspaceRoot {
		return b.cfg.HostWorkspaceRoot
	}
	// When running inside Docker (suncrow-runner container), inspect our own container
	// mounts via the Docker API to discover the exact host path backing WorkspaceRoot.
	hostname, err := os.Hostname()
	if err == nil && hostname != "" {
		resp, err := b.dockerDo(ctx, http.MethodGet, "/containers/"+url.PathEscape(hostname)+"/json", nil)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var info struct {
					Mounts []struct {
						Source      string `json:"Source"`
						Destination string `json:"Destination"`
					} `json:"Mounts"`
				}
				if json.NewDecoder(resp.Body).Decode(&info) == nil {
					cleanWS := filepath.Clean(b.cfg.WorkspaceRoot)
					for _, m := range info.Mounts {
						if filepath.Clean(m.Destination) == cleanWS && m.Source != "" {
							b.cfg.HostWorkspaceRoot = m.Source
							return m.Source
						}
					}
				}
			}
		}
	}
	if abs, err := filepath.Abs(b.cfg.HostWorkspaceRoot); err == nil {
		return abs
	}
	return b.cfg.HostWorkspaceRoot
}

func (b *DockerBackend) resolveHostAuditRoot(ctx context.Context) string {
	if filepath.IsAbs(b.cfg.HostAuditRoot) && b.cfg.HostAuditRoot != b.cfg.AuditRoot {
		return b.cfg.HostAuditRoot
	}
	hostname, err := os.Hostname()
	if err == nil && hostname != "" {
		resp, err := b.dockerDo(ctx, http.MethodGet, "/containers/"+url.PathEscape(hostname)+"/json", nil)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var info struct {
					Mounts []struct {
						Source      string `json:"Source"`
						Destination string `json:"Destination"`
					} `json:"Mounts"`
				}
				if json.NewDecoder(resp.Body).Decode(&info) == nil {
					cleanAudit := filepath.Clean(b.cfg.AuditRoot)
					for _, m := range info.Mounts {
						if filepath.Clean(m.Destination) == cleanAudit && m.Source != "" {
							b.cfg.HostAuditRoot = m.Source
							return m.Source
						}
					}
				}
			}
		}
	}
	if abs, err := filepath.Abs(b.cfg.HostAuditRoot); err == nil {
		return abs
	}
	return b.cfg.HostAuditRoot
}

func (b *DockerBackend) hostTaskDir(ctx context.Context, taskID string) string {
	return filepath.Join(b.resolveHostWorkspaceRoot(ctx), taskID)
}

func (b *DockerBackend) localTaskDir(taskID string) string {
	return filepath.Join(b.cfg.WorkspaceRoot, taskID)
}

func (b *DockerBackend) hostAuditDir(ctx context.Context, taskID string) string {
	return filepath.Join(b.resolveHostAuditRoot(ctx), taskID)
}

func (b *DockerBackend) localAuditDir(taskID string) string {
	return filepath.Join(b.cfg.AuditRoot, taskID)
}

func scopeFingerprint(domains, cidrs []string) string {
	d := append([]string(nil), domains...)
	c := append([]string(nil), cidrs...)
	sort.Strings(d)
	sort.Strings(c)
	return strings.Join(d, ",") + "|" + strings.Join(c, ",")
}

// scopeFingerprintWithDeny folds operator deny lists into the scope
// fingerprint so a changed deny rule recreates the per-task egress sidecar.
// With no deny entries it returns exactly scopeFingerprint(...), keeping
// existing scope hashes and persisted tasks compatible.
func scopeFingerprintWithDeny(domains, cidrs, denyDomains, denyCIDRs []string) string {
	base := scopeFingerprint(domains, cidrs)
	if len(denyDomains) == 0 && len(denyCIDRs) == 0 {
		return base
	}
	dd := append([]string(nil), denyDomains...)
	dc := append([]string(nil), denyCIDRs...)
	sort.Strings(dd)
	sort.Strings(dc)
	return base + "|deny:" + strings.Join(dd, ",") + "|" + strings.Join(dc, ",")
}

type taskEgress struct {
	key          string
	upstream     string
	upstreamNet  string
	bridgeAuth   bool
	proxyEnv     string
	socksEnv     string
	sidecarHost  string
	localPolicy  bool
	extraHosts   []string
	scopeDomains []string
	scopeCIDRs   []string
	denyDomains  []string
	denyCIDRs    []string
}

func buildTaskEgress(taskID string, req ExecRequest, defaultNet string) (taskEgress, error) {
	scopeHash := scopeFingerprintWithDeny(req.ScopeDomains, req.ScopeCIDRs, req.DenyDomains, req.DenyCIDRs)
	egress := taskEgress{
		key: "local|" + scopeHash, localPolicy: true,
		scopeDomains: req.ScopeDomains, scopeCIDRs: req.ScopeCIDRs,
		denyDomains: req.DenyDomains, denyCIDRs: req.DenyCIDRs,
	}
	if strings.TrimSpace(req.EgressProxyURL) == "" {
		return egress, nil
	}
	proxyURL := strings.TrimSpace(req.EgressProxyURL)
	socksURL := strings.TrimSpace(req.EgressSocks5URL)
	proxy, err := url.Parse(proxyURL)
	if err != nil || proxy.Host == "" || !strings.EqualFold(proxy.Scheme, "http") {
		return taskEgress{}, fmt.Errorf("%w: invalid egress proxy URL", ErrBadRequest)
	}
	upstream := proxy.Host
	host, _, err := net.SplitHostPort(upstream)
	if err != nil || strings.TrimSpace(host) == "" {
		return taskEgress{}, fmt.Errorf("%w: egress proxy URL must be host:port", ErrBadRequest)
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && ip.IsLoopback() ||
		strings.EqualFold(host, "localhost") {
		return taskEgress{}, fmt.Errorf(
			"%w: worker egress bridge advertises loopback; use host.docker.internal or a host IP",
			ErrBadRequest,
		)
	}
	if socksURL != "" {
		socks, err := url.Parse(socksURL)
		if err != nil || socks.Host == "" {
			return taskEgress{}, fmt.Errorf("%w: invalid egress SOCKS URL", ErrBadRequest)
		}
		if !strings.EqualFold(socks.Host, upstream) {
			return taskEgress{}, fmt.Errorf(
				"%w: HTTP and SOCKS egress URLs must use the same upstream host:port",
				ErrBadRequest,
			)
		}
	}
	upstreamNet := strings.TrimSpace(req.EgressUpstreamNet)
	if upstreamNet == "" {
		upstreamNet = defaultNet
	}
	sidecarHost := "suncrow-egress-bridge-" + taskID
	proxyEnv, err := rewriteEgressURL(proxyURL, sidecarHost, DefaultProxyPort)
	if err != nil {
		return taskEgress{}, err
	}
	socksEnv := ""
	if socksURL != "" {
		socksEnv, err = rewriteEgressURL(socksURL, sidecarHost, DefaultSocksPort)
		if err != nil {
			return taskEgress{}, err
		}
		socksEnv, err = forceSocksRemoteDNS(socksEnv)
		if err != nil {
			return taskEgress{}, err
		}
	}
	egress.localPolicy = false
	egress.upstream = upstream
	egress.upstreamNet = upstreamNet
	// The bridge credential is owned by this worker, so its presence is the
	// authority. The request flag keeps a missing credential fail-closed and
	// also covers the brief window where a grant ack raced the bridge table.
	egress.bridgeAuth = req.EgressBridgeAuth || BridgeTokenForTask(taskID) != ""
	egress.proxyEnv = proxyEnv
	egress.socksEnv = socksEnv
	egress.sidecarHost = sidecarHost
	egress.key = "upstream|" + proxyURL + "|" + socksURL + "|" + upstreamNet
	egress.scopeDomains = nil
	egress.scopeCIDRs = nil
	egress.denyDomains = nil
	egress.denyCIDRs = nil
	if strings.EqualFold(host, "host.docker.internal") {
		egress.extraHosts = []string{"host.docker.internal:host-gateway"}
	}
	return egress, nil
}

func rewriteEgressURL(raw, host string, port int) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%w: invalid egress proxy URL", ErrBadRequest)
	}
	u.Host = net.JoinHostPort(host, strconv.Itoa(port))
	return u.String(), nil
}

// forceSocksRemoteDNS makes the task resolve target names through the tunnel,
// not through the Docker DNS resolver. Internal names usually only exist on
// the company network, and a local lookup would also leak the query.
func forceSocksRemoteDNS(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%w: invalid egress SOCKS URL", ErrBadRequest)
	}
	u.Scheme = "socks5h"
	return u.String(), nil
}

func (b *DockerBackend) ensureTask(ctx context.Context, taskID string, req ExecRequest) (*taskContainers, error) {
	b.mu.Lock()
	tc := b.tasks[taskID]
	if tc == nil {
		tc = &taskContainers{taskID: taskID, netName: b.cfg.TaskNetPrefix + taskID}
		b.tasks[taskID] = tc
	}
	b.mu.Unlock()
	tc.cleanupMu.Lock()
	defer tc.cleanupMu.Unlock()
	// Delete may have completed while this request waited for the lifecycle lock.
	b.mu.Lock()
	current := b.tasks[taskID] == tc
	b.mu.Unlock()
	if !current {
		return nil, fmt.Errorf("%w: task %s was deleted", ErrNotFound, taskID)
	}

	netName := b.cfg.TaskNetPrefix + taskID
	tc.netName = netName
	workerName := "suncrow-worker-" + taskID
	egress, err := buildTaskEgress(taskID, req, b.cfg.EgressNet)
	if err != nil {
		return nil, err
	}
	proxyName := egressContainerName(taskID, egress)

	if tc.egressKey == egress.key {
		proxyOK := tc.proxyID != "" && b.startContainer(ctx, tc.proxyID) == nil
		if !proxyOK && tc.proxyID != "" {
			b.removeContainer(ctx, tc.proxyID)
			tc.proxyID = ""
		}
		if proxyOK {
			if err := b.ensureWorkerStarted(ctx, tc); err != nil {
				return nil, err
			}
			if tc.workerID != "" {
				return tc, nil
			}
		}
	}

	// Prepare per-task workspace directory (owned by 10001:10001 when running as root)
	// and separate proxy-only audit directory (NEVER mounted into the worker).
	localDir := b.localTaskDir(taskID)
	if err := os.MkdirAll(localDir, 0o775); err != nil {
		log.Printf("[runner] mkdir %s: %v", localDir, err)
	} else {
		_ = os.Chown(localDir, WorkerUID, WorkerGID)
	}
	localAudit := b.localAuditDir(taskID)
	if err := os.MkdirAll(localAudit, 0o775); err != nil {
		log.Printf("[runner] mkdir audit %s: %v", localAudit, err)
	} else {
		_ = os.Chown(localAudit, WorkerUID, WorkerGID)
	}

	// Ensure per-task internal network (no direct egress) and shared egress-net for the proxy.
	if err := b.ensureNetwork(ctx, netName, true, taskID); err != nil {
		return nil, err
	}
	upstreamNet := egress.upstreamNet
	if egress.localPolicy {
		upstreamNet = b.cfg.EgressNet
	}
	if !egress.localPolicy && strings.TrimSpace(req.EgressUpstreamNet) != "" {
		if err := b.requireNetwork(ctx, upstreamNet); err != nil {
			return nil, err
		}
	} else if err := b.ensureNetwork(ctx, upstreamNet, false, ""); err != nil {
		return nil, err
	}

	// Recreate the egress sidecar if missing or the route/scope changed.
	if tc.proxyID == "" || tc.egressKey != egress.key {
		b.removeTaskEgressContainers(ctx, taskID)
		pid, err := b.createTaskEgressSidecar(ctx, taskID, proxyName, netName, upstreamNet, egress)
		if err != nil {
			return nil, err
		}
		tc.proxyID = pid
		tc.scopeHash = scopeFingerprintWithDeny(req.ScopeDomains, req.ScopeCIDRs, req.DenyDomains, req.DenyCIDRs)
		tc.egressKey = egress.key
	}

	// Recover does not know the proxy's scope. After reconciling the proxy,
	// start any tracked worker before reusing it, including workers found stopped
	// after a Docker restart.
	if err := b.ensureWorkerStarted(ctx, tc); err != nil {
		return nil, err
	}

	// Create worker container strictly matching CONTRACT.md §4.
	if tc.workerID == "" {
		b.removeContainer(ctx, workerName)
		proxyURL := egress.proxyEnv
		socksURL := egress.socksEnv
		proxyHost := egress.sidecarHost
		if egress.localPolicy {
			proxyHost = proxyName
			proxyURL = fmt.Sprintf("http://%s:%d", proxyName, DefaultProxyPort)
			socksURL = fmt.Sprintf("socks5h://%s:%d", proxyName, DefaultSocksPort)
		}
		noProxy := "localhost,127.0.0.1," + proxyHost
		workerSpec := map[string]any{
			"Image":      b.cfg.WorkerImage,
			"Cmd":        []string{"/usr/local/bin/suncrow-exec-wrap", "--init"},
			"User":       fmt.Sprintf("%d:%d", WorkerUID, WorkerGID),
			"WorkingDir": "/workspace",
			"Env": []string{
				"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
				"HOME=/home/exec",
				"LANG=C.UTF-8",
				"TERM=xterm",
				"PYTHONPYCACHEPREFIX=" + WorkerPycachePrefix,
				"PYTHONDONTWRITEBYTECODE=1",
				"PYTHONNOUSERSITE=1",
				"HTTP_PROXY=" + proxyURL,
				"HTTPS_PROXY=" + proxyURL,
				"ALL_PROXY=" + socksURL,
				"NO_PROXY=" + noProxy,
				"http_proxy=" + proxyURL,
				"https_proxy=" + proxyURL,
				"all_proxy=" + socksURL,
				"no_proxy=" + noProxy,
			},
			"Labels": map[string]string{
				LabelTask:      taskID,
				LabelComponent: ComponentWorker,
				LabelManagedBy: ManagedByRunner,
				LabelRunnerID:  b.cfg.RunnerID,
			},
			"HostConfig": map[string]any{
				"ReadonlyRootfs": true,
				"CapDrop":        []string{"ALL"},
				"SecurityOpt":    []string{"no-new-privileges:true"},
				"PidsLimit":      int64(512),
				"Memory":         int64(2 << 30),
				"NanoCpus":       int64(2_000_000_000),
				// The pycache prefix mirrors absolute source paths. Only the subtrees for
				// writable source directories are writable, so py_compile still works and
				// the prebuilt stdlib entries stay on the read-only rootfs.
				"Tmpfs": map[string]string{
					"/tmp":                             "rw,noexec,nosuid,size=512m",
					"/home/exec":                       fmt.Sprintf("rw,nosuid,size=128m,uid=%d,gid=%d,mode=0700", WorkerUID, WorkerGID),
					WorkerPycachePrefix + "/workspace": fmt.Sprintf("rw,noexec,nosuid,size=64m,uid=%d,gid=%d,mode=0700", WorkerUID, WorkerGID),
					WorkerPycachePrefix + "/tmp":       fmt.Sprintf("rw,noexec,nosuid,size=64m,uid=%d,gid=%d,mode=0700", WorkerUID, WorkerGID),
					WorkerPycachePrefix + "/home/exec": fmt.Sprintf("rw,noexec,nosuid,size=64m,uid=%d,gid=%d,mode=0700", WorkerUID, WorkerGID),
				},
				"Binds":       []string{b.hostTaskDir(ctx, taskID) + ":/workspace:rw"},
				"NetworkMode": netName,
			},
		}
		wid, err := b.createContainer(ctx, workerName, workerSpec)
		if err != nil {
			return nil, err
		}
		if err := b.startContainer(ctx, wid); err != nil {
			b.removeContainer(ctx, wid)
			return nil, err
		}
		tc.workerID = wid
	}

	return tc, nil
}

// egressContainerName keeps the container name equal to the DNS name injected
// into the worker's proxy environment. The old local-policy name is kept for
// compatibility with containers created before the remote relay existed.
func egressContainerName(taskID string, egress taskEgress) string {
	if egress.localPolicy || strings.TrimSpace(egress.sidecarHost) == "" {
		return "suncrow-egress-" + taskID
	}
	return egress.sidecarHost
}

// removeTaskEgressContainers removes both possible sidecar names so switching
// between local-policy and tunnel-relay mode cannot leave a stale listener
// attached to the task network.
func (b *DockerBackend) removeTaskEgressContainers(ctx context.Context, taskID string) {
	_ = b.removeContainer(ctx, "suncrow-egress-"+taskID)
	_ = b.removeContainer(ctx, "suncrow-egress-bridge-"+taskID)
}

// ensureWorkerStarted runs under the task lifecycle lock. Clear a stale ID only
// after Docker confirms removal or absence so cleanup can be retried on failure.
func (b *DockerBackend) ensureWorkerStarted(ctx context.Context, tc *taskContainers) error {
	if tc.workerID == "" {
		return nil
	}
	if startErr := b.startContainer(ctx, tc.workerID); startErr != nil {
		if removeErr := b.removeContainer(ctx, tc.workerID); removeErr != nil {
			return errors.Join(startErr, removeErr)
		}
		tc.workerID = ""
	}
	return nil
}

// Exec runs req.Argv directly inside the task's worker container via /usr/local/bin/suncrow-exec-wrap
// (zero shell interpolation, isolated process group, SIGTERM -> 5s -> SIGKILL on timeout).
func (b *DockerBackend) Exec(ctx context.Context, taskID string, req ExecRequest) (ExecResponse, error) {
	start := time.Now()
	tc, err := b.ensureTask(ctx, taskID, req)
	if err != nil {
		return ExecResponse{}, err
	}
	tc.cleanupMu.Lock()
	workerID := tc.workerID
	tc.cleanupMu.Unlock()
	if workerID == "" {
		return ExecResponse{}, fmt.Errorf("%w: task %s worker was removed", ErrNotFound, taskID)
	}

	// Wrap argv with suncrow-exec-wrap so every exec gets its own process group,
	// enforces timeout_ms (SIGTERM group -> 5s -> SIGKILL -> exit 124) without
	// relying on any agent-writable state.
	wrappedArgv := make([]string, 0, len(req.Argv)+4)
	wrappedArgv = append(wrappedArgv,
		"/usr/local/bin/suncrow-exec-wrap",
		strconv.Itoa(req.TimeoutMS),
		"--",
	)
	wrappedArgv = append(wrappedArgv, req.Argv...)

	envList := make([]string, 0, len(req.Env))
	for k, v := range req.Env {
		envList = append(envList, k+"="+v)
	}
	sort.Strings(envList)

	createResp, err := b.dockerDo(ctx, http.MethodPost, "/containers/"+url.PathEscape(workerID)+"/exec", map[string]any{
		"AttachStdout": true,
		"AttachStderr": true,
		"Tty":          false,
		"User":         fmt.Sprintf("%d:%d", WorkerUID, WorkerGID),
		"WorkingDir":   req.Workdir,
		"Env":          envList,
		"Cmd":          wrappedArgv,
	})
	if err != nil {
		return ExecResponse{}, err
	}
	defer createResp.Body.Close()
	if createResp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(createResp.Body, 4096))
		return ExecResponse{}, fmt.Errorf("create exec: HTTP %d: %s", createResp.StatusCode, string(raw))
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
		return ExecResponse{}, err
	}
	if strings.TrimSpace(created.ID) == "" {
		return ExecResponse{}, errors.New("create exec: Docker returned an empty exec id")
	}

	// Give the HTTP start stream a small buffer over timeout_ms (5s SIGKILL grace + 5s slack).
	execCtx, cancel := context.WithTimeout(ctx, time.Duration(req.TimeoutMS)*time.Millisecond+12*time.Second)
	defer cancel()

	execStart := time.Now()
	startResp, err := b.dockerStreamDo(execCtx, http.MethodPost, "/exec/"+url.PathEscape(created.ID)+"/start", map[string]any{
		"Detach": false,
		"Tty":    false,
	})
	if err != nil {
		return ExecResponse{}, errors.Join(err, b.removeExecWorker(ctx, tc, workerID))
	}
	defer startResp.Body.Close()
	if startResp.StatusCode >= 300 {
		return ExecResponse{}, errors.Join(fmt.Errorf("start exec: HTTP %d", startResp.StatusCode), b.removeExecWorker(ctx, tc, workerID))
	}

	stdout, stderr, truncated, streamErr := demuxDockerStream(startResp.Body, MaxOutputBytes)
	if err := errors.Join(streamErr, execCtx.Err()); err != nil {
		return ExecResponse{}, errors.Join(err, b.removeExecWorker(ctx, tc, workerID))
	}

	ic, cancelInspect := cleanupContext(ctx)
	defer cancelInspect()
	inspectResp, err := b.dockerDo(ic, http.MethodGet, "/exec/"+url.PathEscape(created.ID)+"/json", nil)
	if err != nil {
		return ExecResponse{}, errors.Join(err, b.removeExecWorker(ctx, tc, workerID))
	}
	defer inspectResp.Body.Close()
	var ins struct {
		ExitCode *int  `json:"ExitCode"`
		Running  *bool `json:"Running"`
	}
	decodeErr := json.NewDecoder(inspectResp.Body).Decode(&ins)
	completed := ins.ExitCode != nil && ins.Running != nil && !*ins.Running
	if decodeErr != nil || inspectResp.StatusCode != http.StatusOK || !completed {
		return ExecResponse{}, errors.Join(fmt.Errorf("cannot prove exec completed (HTTP %d): %v", inspectResp.StatusCode, decodeErr), b.removeExecWorker(ctx, tc, workerID))
	}

	exitCode := *ins.ExitCode
	// suncrow-exec-wrap exits 124 when it enforces timeout_ms, but the command
	// itself can also exit 124 (coreutils `timeout N cmd` does). Only the
	// wrapper's own timeout can take timeout_ms or longer, so a 124 that came
	// back sooner is the command's exit code: keep the worker.
	timedOut := exitCode == 124 && time.Since(execStart) >= time.Duration(req.TimeoutMS)*time.Millisecond
	if timedOut || ctx.Err() != nil {
		// Process-group timeout cannot kill setsid/double-fork descendants.
		// Destroy the captured container, including its PID namespace and cgroup.
		if err := b.removeExecWorker(ctx, tc, workerID); err != nil {
			return ExecResponse{}, err
		}
	}
	return ExecResponse{
		ExitCode:   exitCode,
		Stdout:     stdout,
		Stderr:     stderr,
		Truncated:  truncated,
		TimedOut:   timedOut,
		DurationMS: time.Since(start).Milliseconds(),
	}, nil
}

// removeExecWorker removes the exact container that ran this exec. A timeout
// also terminates sibling execs in that task, while preserving /workspace.
// Never remove a replacement worker, or forget a failed cleanup.
func (b *DockerBackend) removeExecWorker(ctx context.Context, tc *taskContainers, workerID string) error {
	tc.cleanupMu.Lock()
	defer tc.cleanupMu.Unlock()
	cctx, cancel := cleanupContext(ctx)
	defer cancel()
	if err := b.removeContainer(cctx, workerID); err != nil {
		return fmt.Errorf("exec cleanup for task %s: %w", tc.taskID, err)
	}
	b.clearWorkerID(tc, workerID)
	return nil
}

// Kill terminates EVERY uid-10001 process inside the task's worker container
// (excluding PID 1) by running a root exec scanning /proc directly — never
// trusting any agent-writable state. If root exec fails or reports surviving
// processes, Kill falls back to force-removing the worker container so no
// process can ever survive Pause/Stop (preserving /workspace for the next exec).
// The worker ID is cleared only once the container is proven stopped or absent;
// a cleanup that cannot be proven returns an error so the caller can retry.
func (b *DockerBackend) Kill(ctx context.Context, taskID string) error {
	b.mu.Lock()
	tc := b.tasks[taskID]
	b.mu.Unlock()
	if tc == nil {
		return fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}

	tc.cleanupMu.Lock()
	defer tc.cleanupMu.Unlock()
	if tc.workerID == "" {
		return fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}
	return b.killCaptured(ctx, tc)
}

// killCaptured runs the kill sequence for the worker recorded in tc. It must be
// called with tc.cleanupMu held. tc.workerID is mutated under b.mu so a
// concurrent ensureTask cannot resurrect a half-removed container.
func (b *DockerBackend) killCaptured(ctx context.Context, tc *taskContainers) error {
	workerID := tc.workerID
	if workerID == "" {
		return nil
	}

	err := b.killWorkerByProcScan(ctx, workerID)
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		// The worker container is gone: nothing can survive it.
		b.clearWorkerID(tc, workerID)
		return nil
	}

	// Fail closed: force-remove the worker container (kernel destroys the
	// entire PID namespace & cgroup) while keeping /workspace and the task
	// network/proxy intact so the next exec recreates a clean worker.
	log.Printf("[runner] /proc uid kill for task %s failed (%v); force-removing worker container", tc.taskID, err)
	cctx, cancel := cleanupContext(ctx)
	defer cancel()
	if rerr := b.removeContainer(cctx, workerID); rerr != nil {
		// Keep the ID: a retry must still be able to find and remove the worker,
		// and a paused task must not look cleaned up while the container lives.
		return fmt.Errorf("kill task %s: proc scan: %v; %w", tc.taskID, err, rerr)
	}
	b.clearWorkerID(tc, workerID)
	return nil
}

func (b *DockerBackend) clearWorkerID(tc *taskContainers, workerID string) {
	b.mu.Lock()
	if cur := b.tasks[tc.taskID]; cur == tc && cur.workerID == workerID {
		cur.workerID = ""
	}
	b.mu.Unlock()
}

func (b *DockerBackend) killWorkerByProcScan(ctx context.Context, workerID string) error {
	resp, err := b.dockerDo(ctx, http.MethodPost, "/containers/"+url.PathEscape(workerID)+"/exec", map[string]any{
		"AttachStdout": true,
		"AttachStderr": true,
		"Tty":          false,
		"User":         fmt.Sprintf("%d:%d", WorkerUID, WorkerGID),
		"Cmd":          []string{"/usr/local/bin/suncrow-exec-wrap", "--kill-uid", strconv.Itoa(WorkerUID)},
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: worker %s gone", ErrNotFound, workerID)
	}
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("kill exec create: HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return err
	}
	if strings.TrimSpace(created.ID) == "" {
		return errors.New("kill exec create: Docker returned an empty exec id")
	}
	kctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sresp, err := b.dockerStreamDo(kctx, http.MethodPost, "/exec/"+url.PathEscape(created.ID)+"/start", map[string]any{
		"Detach": false,
		"Tty":    false,
	})
	if err != nil {
		return err
	}
	if sresp.StatusCode < 200 || sresp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(sresp.Body, 4096))
		_ = sresp.Body.Close()
		return fmt.Errorf("kill exec start: HTTP %d: %s", sresp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if _, copyErr := io.Copy(io.Discard, sresp.Body); copyErr != nil {
		_ = sresp.Body.Close()
		return fmt.Errorf("kill exec start: read stream: %w", copyErr)
	}
	if err := sresp.Body.Close(); err != nil {
		return fmt.Errorf("kill exec start: close stream: %w", err)
	}

	insCtx, insCancel := context.WithTimeout(ctx, 5*time.Second)
	defer insCancel()
	insResp, err := b.dockerDo(insCtx, http.MethodGet, "/exec/"+url.PathEscape(created.ID)+"/json", nil)
	if err != nil {
		return err
	}
	defer insResp.Body.Close()
	if insResp.StatusCode < 200 || insResp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(insResp.Body, 4096))
		return fmt.Errorf("kill exec inspect: HTTP %d: %s", insResp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var ins struct {
		ExitCode int  `json:"ExitCode"`
		Running  bool `json:"Running"`
	}
	if err := json.NewDecoder(insResp.Body).Decode(&ins); err != nil {
		return err
	}
	if ins.Running {
		return errors.New("kill-uid is still running")
	}
	if ins.ExitCode != 0 {
		return fmt.Errorf("kill-uid exited %d", ins.ExitCode)
	}
	return nil
}

// Delete kills and removes the task's worker container, egress proxy container, and
// per-task internal network, while preserving /app/data/tasks/<id> on disk.
// The task stays in the in-memory map until every resource is proven stopped or
// absent: a failed cleanup must remain visible and retryable instead of leaving
// a worker or proxy running while the control plane forgets its identifiers.
func (b *DockerBackend) Delete(ctx context.Context, taskID string) error {
	b.mu.Lock()
	tc := b.tasks[taskID]
	b.mu.Unlock()
	if tc == nil {
		return fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}

	tc.cleanupMu.Lock()
	defer tc.cleanupMu.Unlock()

	cctx, cancel := cleanupContext(ctx)
	defer cancel()

	// Removing the worker also stops its processes and detaches the network
	// endpoint. A process scan alone leaves PID 1 and the endpoint alive.
	workerID := tc.workerID
	if err := b.removeContainer(cctx, workerID); err != nil {
		return fmt.Errorf("delete task %s worker: %w", taskID, err)
	}
	b.clearWorkerID(tc, workerID)

	var errs []error
	if err := b.removeContainer(cctx, tc.proxyID); err != nil {
		errs = append(errs, err)
	} else {
		tc.proxyID = ""
	}
	if err := b.removeNetwork(cctx, tc.netName); err != nil {
		errs = append(errs, err)
	} else {
		tc.netName = ""
	}
	if len(errs) > 0 {
		return fmt.Errorf("delete task %s: %w", taskID, errors.Join(errs...))
	}

	b.mu.Lock()
	if b.tasks[taskID] == tc {
		delete(b.tasks, taskID)
	}
	b.mu.Unlock()
	return nil
}

// demuxDockerStream parses Docker's 8-byte multiplexed stdout/stderr framing
// ([stream_type, 0, 0, 0, size_be32]) and caps each stream at maxBytes.
func demuxDockerStream(r io.Reader, maxBytes int) (stdout, stderr string, truncated bool, err error) {
	var outBuf, errBuf bytes.Buffer
	hdr := make([]byte, 8)
	for {
		if _, err := io.ReadFull(r, hdr); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return outBuf.String(), errBuf.String(), truncated, err
		}
		streamType := hdr[0]
		frameLen := int64(binary.BigEndian.Uint32(hdr[4:8]))
		if frameLen <= 0 {
			continue
		}
		var dst *bytes.Buffer
		if streamType == 2 {
			dst = &errBuf
		} else {
			dst = &outBuf
		}
		rem := int64(maxBytes - dst.Len())
		if rem > 0 {
			take := frameLen
			if take > rem {
				take = rem
				truncated = true
			}
			if _, err := io.CopyN(dst, r, take); err != nil {
				return outBuf.String(), errBuf.String(), truncated, err
			}
			frameLen -= take
		} else {
			truncated = true
		}
		if frameLen > 0 {
			if _, err := io.CopyN(io.Discard, r, frameLen); err != nil {
				return outBuf.String(), errBuf.String(), truncated, err
			}
		}
	}
	return outBuf.String(), errBuf.String(), truncated, nil
}
