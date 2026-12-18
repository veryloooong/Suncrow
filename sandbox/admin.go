package sandbox

import "context"

// SandboxContainerInfo describes one runner-owned container for the sandbox
// management API. Stats fields stay nil when stats were not requested or the
// Docker stats call failed; the container row itself is still returned.
type SandboxContainerInfo struct {
	TaskID           string   `json:"task_id"`
	Component        string   `json:"component"`
	ContainerID      string   `json:"container_id"`
	Name             string   `json:"name,omitempty"`
	State            string   `json:"state"`
	Status           string   `json:"status,omitempty"`
	Image            string   `json:"image,omitempty"`
	CreatedAt        string   `json:"created_at,omitempty"`
	RunnerID         string   `json:"runner_id,omitempty"`
	RunnerKey        string   `json:"runner_key,omitempty"`
	CPUPercent       *float64 `json:"cpu_percent,omitempty"`
	MemoryBytes      *uint64  `json:"memory_bytes,omitempty"`
	MemoryLimitBytes *uint64  `json:"memory_limit_bytes,omitempty"`
	PIDs             *int     `json:"pids,omitempty"`
	Tracked          bool     `json:"tracked"`
}

// SandboxInventoryResponse is returned by a runner's GET /v1/sandbox and
// GET /v1/tasks/{id}/sandbox.
type SandboxInventoryResponse struct {
	OK              bool                   `json:"ok"`
	RunnerID        string                 `json:"runner_id,omitempty"`
	Version         string                 `json:"version,omitempty"`
	Workers         int                    `json:"workers"`
	Running         int                    `json:"running"`
	Stopped         int                    `json:"stopped"`
	Containers      []SandboxContainerInfo `json:"containers"`
	TaskNetworkPool *TaskNetworkPoolStatus `json:"task_network_pool,omitempty"`
	CollectedAt     string                 `json:"collected_at"`
}

// SandboxTaskRecreateResponse is returned by a runner's
// POST /v1/tasks/{id}/sandbox/recreate.
type SandboxTaskRecreateResponse struct {
	OK             bool   `json:"ok"`
	TaskID         string `json:"task_id"`
	ClearWorkspace bool   `json:"clear_workspace"`
}

// SandboxPruneResult reports a runner-side or panel-side prune. Errors carries
// per-resource failures from a partial prune; an empty result with nil error is
// a clean run.
type SandboxPruneResult struct {
	Containers int      `json:"containers"`
	Networks   int      `json:"networks"`
	Errors     []string `json:"errors,omitempty"`
}

// SandboxRunnerStatus is one runner's slice of the panel sandbox overview.
type SandboxRunnerStatus struct {
	Key             string                 `json:"key"`
	OK              bool                   `json:"ok"`
	Error           string                 `json:"error,omitempty"`
	Version         string                 `json:"version,omitempty"`
	RunnerID        string                 `json:"runner_id,omitempty"`
	Workers         int                    `json:"workers"`
	Running         int                    `json:"running"`
	Stopped         int                    `json:"stopped"`
	Containers      []SandboxContainerInfo `json:"containers"`
	TaskNetworkPool *TaskNetworkPoolStatus `json:"task_network_pool,omitempty"`
}

// SandboxStatusResponse is the panel's aggregated GET /api/sandbox/status.
type SandboxStatusResponse struct {
	Mode        string                `json:"mode"`
	CollectedAt string                `json:"collected_at"`
	Runners     []SandboxRunnerStatus `json:"runners"`
}

// SandboxTaskStatusResponse is the panel's GET /api/sandbox/tasks/{id}.
type SandboxTaskStatusResponse struct {
	TaskID     string                 `json:"task_id"`
	TaskStatus string                 `json:"task_status,omitempty"`
	Mode       string                 `json:"mode,omitempty"`
	Available  bool                   `json:"available"`
	Containers []SandboxContainerInfo `json:"containers"`
	Error      string                 `json:"error,omitempty"`
}

// SandboxInventoryProvider is implemented by backends that can report their
// own containers without exposing arbitrary Docker objects. An empty taskID
// lists every container owned by this runner.
type SandboxInventoryProvider interface {
	SandboxInventory(ctx context.Context, taskID string, withStats bool) (SandboxInventoryResponse, error)
}

// TaskSandboxController removes the task's worker container so the next exec
// creates a fresh one. The proxy, network and (by default) workspace stay.
type TaskSandboxController interface {
	RecreateTaskSandbox(ctx context.Context, taskID string, clearWorkspace bool) error
}

// SandboxPruner removes untracked containers, stopped tracked containers and
// containerless orphan task networks owned by this runner.
type SandboxPruner interface {
	PruneSandboxes(ctx context.Context) (SandboxPruneResult, error)
}
