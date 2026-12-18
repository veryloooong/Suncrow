package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Pinned environment variables, defaults, limits, and labels from CONTRACT.md.
const (
	ModeRequired = "required"
	ModeOff      = "off"

	EnvSandboxMode    = "SUNCROW_SANDBOX"
	EnvRunnerURL      = "SUNCROW_RUNNER_URL"
	EnvRunnerToken    = "SUNCROW_RUNNER_TOKEN"
	EnvWorkerImage    = "SUNCROW_WORKER_IMAGE"
	EnvProxyImage     = "SUNCROW_EGRESS_PROXY_IMAGE"
	EnvWorkspaceRoot  = "SUNCROW_WORKSPACE_ROOT"
	EnvAuditRoot      = "SUNCROW_AUDIT_ROOT"
	EnvExecSpoolDir   = "SUNCROW_EXEC_SPOOL_DIR"
	EnvTaskNetPrefix  = "SUNCROW_TASK_NET_PREFIX"
	EnvEgressNet      = "SUNCROW_EGRESS_NET"
	EnvRunnerBackend  = "SUNCROW_RUNNER_BACKEND"
	EnvTaskSubnetPool = "SUNCROW_TASK_SUBNET_POOL"
	EnvTaskSubnetBits = "SUNCROW_TASK_SUBNET_BITS"
	EnvRunnerID       = "SUNCROW_RUNNER_ID"

	BackendDocker     = "docker"
	BackendKubernetes = "kubernetes"

	// LinkRunnerToken authenticates panel -> worker runner HTTP requests that
	// travel inside the already-authenticated mTLS/yamux link. The token is not
	// a network secret: the stream is only reachable from the panel session.
	LinkRunnerToken = "suncrow-link-internal"

	DefaultRunnerURL      = "http://suncrow-runner:8789"
	DefaultRunnerAddr     = ":8789"
	DefaultWorkerImage    = "suncrow-worker:local"
	DefaultProxyImage     = "suncrow-egress-proxy:local"
	DefaultWorkspaceRoot  = "/app/data/tasks"
	DefaultAuditRoot      = "/app/data/egress-audit"
	DefaultTaskNetPrefix  = "suncrow-task-"
	DefaultEgressNet      = "egress-net"
	DefaultTaskSubnetPool = "10.200.0.0/16"
	DefaultTaskSubnetBits = 29
	MaxTaskSubnetCapacity = 65536

	DefaultProxyPort = 3128
	DefaultSocksPort = 1080

	DefaultTimeoutMS = 600000
	MaxTimeoutMS     = 3600000
	MaxOutputBytes   = 1 << 20 // 1 MiB per stream
	MaxEnvValueBytes = 8192
	MaxExecIDBytes   = 200

	LabelTask      = "suncrow.task"
	LabelComponent = "suncrow.component"
	LabelManagedBy = "suncrow.managed_by"
	LabelRunnerID  = "suncrow.runner_id"

	ComponentWorker = "worker"
	ComponentProxy  = "egress-proxy"
	ManagedByRunner = "suncrow-runner"

	WorkerUID = 10001
	WorkerGID = 10001

	// WorkerPycachePrefix is prebuilt by Dockerfile.worker on the read-only rootfs.
	WorkerPycachePrefix = "/usr/local/lib/suncrow-pycache"

	runnerCodeTaskNetworkPoolExhausted = "task_network_pool_exhausted"
)

// Typed client / runner errors.
var (
	ErrRunnerUnavailable = errors.New("sandbox runner unavailable")
	ErrUnauthorized      = errors.New("sandbox runner unauthorized")
	ErrBadRequest        = errors.New("sandbox runner invalid request")
	ErrNotFound          = errors.New("sandbox task not found")
	ErrDockerUnavailable = errors.New("sandbox runner cannot reach docker")
	// ErrTaskNetworkPoolExhausted means every task subnet in the configured
	// pool overlaps an existing Docker network. Existing tasks can still run;
	// new task networks cannot be created until a subnet is released or the
	// pool is enlarged.
	ErrTaskNetworkPoolExhausted = errors.New("sandbox task network pool exhausted")
	// ErrEgressReservation means a task is bound to a remote worker but its
	// tunnel reservation or worker bridge endpoint is no longer usable. The
	// runtime must pause the task instead of falling back to a local proxy.
	ErrEgressReservation = errors.New("sandbox task egress reservation is unavailable")
	// ErrMissingSandboxContext marks a call that never reached the runner: the
	// context carries no task sandbox run info (e.g. a standalone chat agent,
	// #805). It is deliberately not runner-unavailable: the runner may be
	// healthy, and IsUnavailable must not send operators debugging it.
	ErrMissingSandboxContext = errors.New("missing sandbox execution context")
	// ErrUnsupported means the runner backend does not implement the requested
	// optional sandbox management capability (for example Kubernetes inventory).
	ErrUnsupported = errors.New("sandbox operation unsupported")
)

// ExecRequest is the request body for POST /v1/tasks/{id}/exec.
type ExecRequest struct {
	// ExecID is a caller-generated idempotency key. The runner executes the
	// call at most once per task+ExecID, and replays a completed result for a
	// retry (for example after a worker link reconnect). Empty keeps the
	// legacy no-dedup behavior.
	ExecID       string            `json:"exec_id,omitempty"`
	Argv         []string          `json:"argv"`
	Workdir      string            `json:"workdir,omitempty"`
	TimeoutMS    int               `json:"timeout_ms,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	ScopeDomains []string          `json:"scope_domains,omitempty"`
	ScopeCIDRs   []string          `json:"scope_cidrs,omitempty"`
	// DenyDomains/DenyCIDRs carry operator deny/block rules. They always take
	// precedence over the scope allowlists in the runner's egress policy.
	DenyDomains []string `json:"deny_domains,omitempty"`
	DenyCIDRs   []string `json:"deny_cidrs,omitempty"`

	// EgressProxyURL/EgressSocks5URL are set by the panel when the task is
	// bound to a tunnel. The worker container uses these instead of starting a
	// local egress proxy, so all task traffic goes through the panel connector.
	EgressProxyURL  string `json:"egress_proxy_url,omitempty"`
	EgressSocks5URL string `json:"egress_socks5_url,omitempty"`
	// EgressUpstreamNet is the Docker network the per-task relay sidecar uses
	// to reach the upstream proxy. Remote workers leave it empty and use their
	// configured egress network; the panel-local worker sets runner-net.
	EgressUpstreamNet string `json:"egress_upstream_net,omitempty"`
	// EgressBridgeAuth marks the upstream as a worker bridge that requires the
	// per-task relay credential. The worker resolves the credential locally and
	// never trusts one supplied by the panel request.
	EgressBridgeAuth bool `json:"egress_bridge_auth,omitempty"`

	// droppedScope holds the scope entries ValidateExecRequest dropped as
	// invalid, for the runner's log.
	droppedScope []string
}

// ExecResponse is the response body for POST /v1/tasks/{id}/exec.
type ExecResponse struct {
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Truncated  bool   `json:"truncated"`
	TimedOut   bool   `json:"timed_out"`
	DurationMS int64  `json:"duration_ms"`
	// Cached reports that this response replayed an earlier execution of the
	// same task+ExecID instead of running the command again.
	Cached bool `json:"cached,omitempty"`
}

// KillResponse is the response body for POST /v1/tasks/{id}/kill.
type KillResponse struct {
	Killed bool `json:"killed"`
}

// DeleteResponse is the response body for DELETE /v1/tasks/{id}.
type DeleteResponse struct {
	Deleted bool `json:"deleted"`
}

// PurgeResult reports what a local runner purge removed.
type PurgeResult struct {
	Containers int `json:"containers"`
	Networks   int `json:"networks"`
}

// HealthResponse is the response body for GET /v1/health.
type HealthResponse struct {
	OK              bool                   `json:"ok"`
	Docker          bool                   `json:"docker"`
	Workers         int                    `json:"workers"`
	Version         string                 `json:"version"`
	TaskNetworkPool *TaskNetworkPoolStatus `json:"task_network_pool,omitempty"`
}

// TaskNetworkPoolStatus reports task-network address-pool capacity. It is
// omitted from health responses for backends that do not manage a pool.
type TaskNetworkPoolStatus struct {
	CIDR       string `json:"cidr"`
	SubnetBits int    `json:"subnet_bits"`
	Capacity   int    `json:"capacity"`
	Used       int    `json:"used"`
}

// TaskNetworkPoolReporter is implemented by backends whose /v1/health can
// expose task-network pool usage.
type TaskNetworkPoolReporter interface {
	TaskNetworkPoolStatus(ctx context.Context) (TaskNetworkPoolStatus, bool, error)
}

// OrphanNetworkSweeper removes managed task networks that have no containers
// and are not tracked by an active task.
type OrphanNetworkSweeper interface {
	SweepOrphanNetworks(ctx context.Context) (int, error)
}

// PanelConfig holds panel-side sandbox configuration parsed from env.
type PanelConfig struct {
	Mode        string
	RunnerURL   string
	RunnerToken string
}

// ModeFromEnv reads SUNCROW_SANDBOX. Unset/empty defaults to "required".
func ModeFromEnv() (string, error) {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(EnvSandboxMode)))
	switch raw {
	case "", ModeRequired:
		return ModeRequired, nil
	case ModeOff:
		return ModeOff, nil
	default:
		return "", fmt.Errorf("invalid %s=%q (want %q or %q)", EnvSandboxMode, raw, ModeRequired, ModeOff)
	}
}

// PanelConfigFromEnv parses panel sandbox env vars (SUNCROW_SANDBOX, SUNCROW_RUNNER_URL, SUNCROW_RUNNER_TOKEN).
func PanelConfigFromEnv() (PanelConfig, error) {
	mode, err := ModeFromEnv()
	if err != nil {
		return PanelConfig{}, err
	}
	u := strings.TrimSpace(os.Getenv(EnvRunnerURL))
	if u == "" {
		u = DefaultRunnerURL
	}
	return PanelConfig{
		Mode:        mode,
		RunnerURL:   strings.TrimRight(u, "/"),
		RunnerToken: strings.TrimSpace(os.Getenv(EnvRunnerToken)),
	}, nil
}

// IsUnavailable reports whether err indicates the sandbox execution substrate
// cannot service the task (runner/Docker unreachable, egress reservation lost,
// or no task network address space left).
func IsUnavailable(err error) bool {
	return errors.Is(err, ErrRunnerUnavailable) ||
		errors.Is(err, ErrDockerUnavailable) ||
		errors.Is(err, ErrEgressReservation) ||
		errors.Is(err, ErrTaskNetworkPoolExhausted)
}
