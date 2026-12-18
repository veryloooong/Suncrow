package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const containerStatsTTL = 10 * time.Second

type dockerContainerStats struct {
	CPUPercent       float64
	MemoryBytes      uint64
	MemoryLimitBytes uint64
	PIDs             int
}

type cachedContainerStats struct {
	at    time.Time
	stats dockerContainerStats
}

type dockerContainerSummary struct {
	ID      string            `json:"Id"`
	Names   []string          `json:"Names"`
	Image   string            `json:"Image"`
	State   string            `json:"State"`
	Status  string            `json:"Status"`
	Created int64             `json:"Created"`
	Labels  map[string]string `json:"Labels"`
}

// deriveRunnerID returns a stable identifier for this runner instance. It is
// used only as a Docker label filter, never as a secret or authentication
// credential.
func deriveRunnerID(cfg DockerConfig) string {
	host, _ := os.Hostname()
	sum := sha256.Sum256([]byte(strings.TrimSpace(host) + "|" +
		filepath.Clean(cfg.HostWorkspaceRoot) + "|" +
		filepath.Clean(cfg.HostAuditRoot) + "|" +
		cfg.TaskNetPrefix))
	return "runner-" + hex.EncodeToString(sum[:6])
}

// ownsRunner treats resources created before runner IDs existed (empty label)
// as reclaimable, and resources tagged for another runner as off-limits.
func (b *DockerBackend) ownsRunner(labels map[string]string) bool {
	rid := strings.TrimSpace(labels[LabelRunnerID])
	return rid == "" || rid == b.cfg.RunnerID
}

func (b *DockerBackend) ownsManaged(labels map[string]string) bool {
	return labels[LabelManagedBy] == ManagedByRunner && b.ownsRunner(labels)
}

func (b *DockerBackend) listManagedContainers(ctx context.Context) ([]dockerContainerSummary, error) {
	filters, _ := json.Marshal(map[string][]string{
		"label": {LabelManagedBy + "=" + ManagedByRunner},
	})
	resp, err := b.dockerDo(ctx, http.MethodGet, "/containers/json?all=true&filters="+url.QueryEscape(string(filters)), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("%w: list containers HTTP %d: %s", ErrDockerUnavailable, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var list []dockerContainerSummary
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&list); err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	return list, nil
}

// SandboxInventory reports the containers and task-network capacity owned by
// this runner. It never lists arbitrary Docker objects: only containers with
// suncrow.managed_by=suncrow-runner and no foreign runner ID are returned.
func (b *DockerBackend) SandboxInventory(ctx context.Context, taskID string, withStats bool) (SandboxInventoryResponse, error) {
	if taskID != "" {
		if err := ValidateTaskID(taskID); err != nil {
			return SandboxInventoryResponse{}, err
		}
	}
	list, err := b.listManagedContainers(ctx)
	if err != nil {
		return SandboxInventoryResponse{}, err
	}
	b.mu.Lock()
	trackedIDs := make(map[string]bool, len(b.tasks))
	workers := len(b.tasks)
	for _, tc := range b.tasks {
		if tc.workerID != "" {
			trackedIDs[tc.workerID] = true
		}
		if tc.proxyID != "" {
			trackedIDs[tc.proxyID] = true
		}
	}
	b.mu.Unlock()

	out := SandboxInventoryResponse{
		OK:          true,
		RunnerID:    b.cfg.RunnerID,
		Workers:     workers,
		Containers:  []SandboxContainerInfo{},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	}
	for _, c := range list {
		if c.ID == "" || !b.ownsManaged(c.Labels) {
			continue
		}
		tid := strings.TrimSpace(c.Labels[LabelTask])
		if taskID != "" && tid != taskID {
			continue
		}
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		info := SandboxContainerInfo{
			TaskID:      tid,
			Component:   strings.TrimSpace(c.Labels[LabelComponent]),
			ContainerID: c.ID,
			Name:        name,
			State:       strings.ToLower(strings.TrimSpace(c.State)),
			Status:      strings.TrimSpace(c.Status),
			Image:       c.Image,
			RunnerID:    b.cfg.RunnerID,
			Tracked:     trackedIDs[c.ID],
		}
		if c.Created > 0 {
			info.CreatedAt = time.Unix(c.Created, 0).UTC().Format(time.RFC3339)
		}
		if info.State == "running" {
			out.Running++
		} else {
			out.Stopped++
		}
		out.Containers = append(out.Containers, info)
	}
	if withStats && len(out.Containers) > 0 {
		b.fillContainerStats(ctx, out.Containers)
	}
	if status, enabled, perr := b.TaskNetworkPoolStatus(ctx); perr == nil && enabled {
		out.TaskNetworkPool = &status
	}
	return out, nil
}

func (b *DockerBackend) fillContainerStats(ctx context.Context, containers []SandboxContainerInfo) {
	const maxConcurrent = 4
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	for i := range containers {
		if containers[i].State != "running" || containers[i].ContainerID == "" {
			continue
		}
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			st, ok := b.cachedContainerStats(ctx, containers[i].ContainerID)
			if !ok {
				return
			}
			cpu := math.Round(st.CPUPercent*10) / 10
			mem := st.MemoryBytes
			limit := st.MemoryLimitBytes
			pids := st.PIDs
			containers[i].CPUPercent = &cpu
			containers[i].MemoryBytes = &mem
			containers[i].MemoryLimitBytes = &limit
			containers[i].PIDs = &pids
		}()
	}
	wg.Wait()
}

func (b *DockerBackend) cachedContainerStats(ctx context.Context, id string) (dockerContainerStats, bool) {
	b.statsMu.Lock()
	if cached, ok := b.statsCache[id]; ok && time.Since(cached.at) < containerStatsTTL {
		b.statsMu.Unlock()
		return cached.stats, true
	}
	b.statsMu.Unlock()
	st, err := b.fetchContainerStats(ctx, id)
	if err != nil {
		return dockerContainerStats{}, false
	}
	b.statsMu.Lock()
	if b.statsCache == nil {
		b.statsCache = make(map[string]cachedContainerStats)
	}
	b.statsCache[id] = cachedContainerStats{at: time.Now(), stats: st}
	b.statsMu.Unlock()
	return st, true
}

func (b *DockerBackend) fetchContainerStats(ctx context.Context, id string) (dockerContainerStats, error) {
	sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	resp, err := b.dockerDo(sctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/stats?stream=false&one-shot=true", nil)
	if err != nil {
		return dockerContainerStats{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return dockerContainerStats{}, fmt.Errorf("container stats HTTP %d", resp.StatusCode)
	}
	var raw struct {
		CPUStats struct {
			CPUUsage struct {
				TotalUsage  uint64   `json:"total_usage"`
				PercpuUsage []uint64 `json:"percpu_usage"`
			} `json:"cpu_usage"`
			SystemCPUUsage uint64 `json:"system_cpu_usage"`
			OnlineCPUs     uint32 `json:"online_cpus"`
		} `json:"cpu_stats"`
		PreCPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			SystemCPUUsage uint64 `json:"system_cpu_usage"`
		} `json:"precpu_stats"`
		MemoryStats struct {
			Usage uint64            `json:"usage"`
			Limit uint64            `json:"limit"`
			Stats map[string]uint64 `json:"stats"`
		} `json:"memory_stats"`
		PIDsStats struct {
			Current uint64 `json:"current"`
		} `json:"pids_stats"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw); err != nil {
		return dockerContainerStats{}, err
	}
	var cpu float64
	if raw.PreCPUStats.SystemCPUUsage > 0 && raw.CPUStats.SystemCPUUsage > raw.PreCPUStats.SystemCPUUsage &&
		raw.CPUStats.CPUUsage.TotalUsage >= raw.PreCPUStats.CPUUsage.TotalUsage {
		cpuDelta := float64(raw.CPUStats.CPUUsage.TotalUsage - raw.PreCPUStats.CPUUsage.TotalUsage)
		sysDelta := float64(raw.CPUStats.SystemCPUUsage - raw.PreCPUStats.SystemCPUUsage)
		cpus := float64(raw.CPUStats.OnlineCPUs)
		if cpus <= 0 {
			cpus = float64(len(raw.CPUStats.CPUUsage.PercpuUsage))
		}
		if cpus <= 0 {
			cpus = 1
		}
		cpu = cpuDelta / sysDelta * cpus * 100
	}
	mem := raw.MemoryStats.Usage
	if v, ok := raw.MemoryStats.Stats["total_inactive_file"]; ok && v < mem {
		mem -= v
	} else if v, ok := raw.MemoryStats.Stats["inactive_file"]; ok && v < mem {
		mem -= v
	}
	return dockerContainerStats{
		CPUPercent:       cpu,
		MemoryBytes:      mem,
		MemoryLimitBytes: raw.MemoryStats.Limit,
		PIDs:             int(raw.PIDsStats.Current),
	}, nil
}

// RecreateTaskSandbox stops and removes the task's current worker container so
// the next exec creates a clean one. The egress sidecar, task network and
// workspace are kept unless clearWorkspace is set.
func (b *DockerBackend) RecreateTaskSandbox(ctx context.Context, taskID string, clearWorkspace bool) error {
	if err := ValidateTaskID(taskID); err != nil {
		return err
	}
	b.mu.Lock()
	tc := b.tasks[taskID]
	b.mu.Unlock()
	if tc == nil {
		return fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}
	tc.cleanupMu.Lock()
	defer tc.cleanupMu.Unlock()
	b.mu.Lock()
	current := b.tasks[taskID] == tc
	b.mu.Unlock()
	if !current {
		return fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}
	if err := b.killCaptured(ctx, tc); err != nil {
		return fmt.Errorf("recreate task %s: stop worker: %w", taskID, err)
	}
	b.mu.Lock()
	workerID := tc.workerID
	b.mu.Unlock()
	if workerID != "" {
		cctx, cancel := cleanupContext(ctx)
		err := b.removeContainer(cctx, workerID)
		cancel()
		if err != nil {
			return fmt.Errorf("recreate task %s: remove worker: %w", taskID, err)
		}
		b.clearWorkerID(tc, workerID)
	}
	if clearWorkspace {
		localDir := b.localTaskDir(taskID)
		if err := os.RemoveAll(localDir); err != nil {
			return fmt.Errorf("clear workspace for task %s: %w", taskID, err)
		}
		if err := os.MkdirAll(localDir, 0o775); err != nil {
			return fmt.Errorf("recreate workspace for task %s: %w", taskID, err)
		}
		_ = os.Chown(localDir, WorkerUID, WorkerGID)
	}
	return nil
}

// PruneSandboxes removes runner-owned containers that are untracked or no
// longer running, then sweeps containerless orphan task networks. Running,
// tracked workers and proxies are left untouched.
func (b *DockerBackend) PruneSandboxes(ctx context.Context) (SandboxPruneResult, error) {
	var out SandboxPruneResult
	var errs []string
	list, err := b.listManagedContainers(ctx)
	if err != nil {
		return out, err
	}
	for _, c := range list {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err().Error())
			break
		}
		if c.ID == "" || !b.ownsManaged(c.Labels) {
			continue
		}
		taskID := strings.TrimSpace(c.Labels[LabelTask])
		if ValidateTaskID(taskID) != nil {
			continue
		}
		b.mu.Lock()
		tc := b.tasks[taskID]
		b.mu.Unlock()
		if tc == nil {
			cctx, cancel := cleanupContext(ctx)
			remErr := b.removeContainer(cctx, c.ID)
			cancel()
			if remErr != nil {
				errs = append(errs, fmt.Sprintf("remove untracked container %s: %v", c.ID, remErr))
				continue
			}
			out.Containers++
			continue
		}
		if strings.EqualFold(c.State, "running") {
			continue
		}
		tc.cleanupMu.Lock()
		b.mu.Lock()
		current := b.tasks[taskID] == tc
		b.mu.Unlock()
		if !current {
			tc.cleanupMu.Unlock()
			continue
		}
		cctx, cancel := cleanupContext(ctx)
		remErr := b.removeContainer(cctx, c.ID)
		cancel()
		if remErr != nil {
			tc.cleanupMu.Unlock()
			errs = append(errs, fmt.Sprintf("remove stopped container %s: %v", c.ID, remErr))
			continue
		}
		b.mu.Lock()
		if tc.workerID == c.ID {
			tc.workerID = ""
		}
		if tc.proxyID == c.ID {
			tc.proxyID = ""
		}
		b.mu.Unlock()
		tc.cleanupMu.Unlock()
		out.Containers++
	}
	if n, sweepErr := b.SweepOrphanNetworks(ctx); sweepErr != nil {
		out.Networks += n
		errs = append(errs, sweepErr.Error())
	} else {
		out.Networks += n
	}
	if len(errs) > 0 {
		out.Errors = errs
	}
	return out, nil
}

var (
	_ SandboxInventoryProvider = (*DockerBackend)(nil)
	_ TaskSandboxController    = (*DockerBackend)(nil)
	_ SandboxPruner            = (*DockerBackend)(nil)
)
