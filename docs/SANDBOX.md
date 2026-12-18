# Suncrow Sandbox MVP (`docker-compose.sandbox.yml`)

The sandbox overlay separates the privileged **panel** (`suncrow`, holding
PostgreSQL credentials, `jwt.key`, `secret.key`, `config.json`, and LLM keys)
from disposable per-task **worker** containers (`suncrow-worker:local`).

## Components

1. **`suncrow` (panel)**: API, UI, DB-only tools (`report_finding`, `insert_assets`,
   `record_fact`). Never mounts `/var/run/docker.sock` and never executes agent
   commands locally when `SUNCROW_SANDBOX=required` (default).
2. **`suncrow-runner` (`:8789` on internal `runner-net`)**: The **only** service
   mounting an engine socket. The host side comes from `SUNCROW_DOCKER_SOCK` (default
   `/var/run/docker.sock`, set automatically for rootless Podman), and it is always
   mounted at `/var/run/docker.sock` inside the runner so that path is the only one
   the runner ever dials. Requires `Authorization: Bearer $SUNCROW_RUNNER_TOKEN`
   on every endpoint including `GET /v1/health`. Creates and tracks one worker +
   one egress proxy per task by Docker label (`suncrow.task=<id>`).
3. **`suncrow-worker-<id>` (`suncrow-worker:local`)**: Runs as `10001:10001`,
   `--read-only`, `--cap-drop ALL`, `--security-opt no-new-privileges:true`,
   `--pids-limit 512`, `--memory 2g`, `--cpus 2`, bounded `tmpfs` on `/tmp` and
   `/home/exec`, mounted **only** with `/app/data/tasks/<id>:/workspace:rw`, and
   attached **only** to the per-task `internal: true` network `suncrow-task-<id>`.
4. **`suncrow-egress-<id>` (`suncrow-egress-proxy:local`)**: Attached to
   `suncrow-task-<id>` and `egress-net`. Enforces the task's domain suffix and CIDR
   allowlists (deny by default, blocking RFC1918, loopback, link-local, metadata
   endpoints `169.254.169.254`, `fd00:ec2::254`, `168.63.129.16`, `100.100.100.200`,
   and IPv6 unless explicitly in `SUNCROW_SCOPE_CIDRS`) on both HTTP/HTTPS CONNECT
   (`:3128`) and SOCKS5 (`:1080`) with DNS pinning (no rebinding window).
   `SUNCROW_TASK_DNS` can pin the proxy's resolver; the worker never resolves
   names. Logs one JSON line per connection to `/app/data/egress-audit/<id>/egress.jsonl` and stdout.

## Running with the sandbox

The runner, worker and proxy are part of `docker-compose.yml` and
`docker-compose.ghcr.yml`. `install.sh` and `update.sh` generate
`SUNCROW_RUNNER_TOKEN` and build the three images:

```bash
./install.sh   # first install
./update.sh    # existing checkout
```

Manual, from a source checkout (put `SUNCROW_RUNNER_TOKEN` in `.env` once):

```bash
docker compose build suncrow suncrow-runner
docker compose --profile build-only build suncrow-worker suncrow-egress-proxy
docker compose up -d
```

From the published images:

```bash
docker compose -f docker-compose.ghcr.yml --profile build-only pull
docker compose -f docker-compose.ghcr.yml up -d
```

`docker-compose.sandbox.yml` is kept as a compatibility overlay; it is no longer
required.

## Task network address pool and cleanup

Each task gets its own internal bridge network (`suncrow-task-<id>`). The runner
now allocates these from a dedicated IPv4 pool instead of letting every task
consume a Docker default-pool `/16` (Docker's default pool has only about 31
network slots, and the shared Compose networks consume several of them).

The defaults are:

```bash
SUNCROW_TASK_SUBNET_POOL=10.200.0.0/16
SUNCROW_TASK_SUBNET_BITS=29
```

- `/29` provides eight addresses per task, enough for the gateway, worker and
  egress proxy. The default pool therefore supports 8192 task networks.
- The pool must be dedicated and must not overlap Docker's default networks,
  `egress-net`, `SUNCROW_RUNNER_NET`, company LANs or VPN routes. Change
  `SUNCROW_TASK_SUBNET_POOL` if `10.200.0.0/16` is already routed in your
  environment.
- `SUNCROW_TASK_SUBNET_BITS` is the prefix length of each task subnet. It must
  be at most `/29` (for example `/28` is larger and allowed, while `/30` is
  rejected) so a task still has room for the gateway, worker and proxy.
  Capacity is capped at 65536 task networks to reject accidental pools such as
  `0.0.0.0/0`.
- Set `SUNCROW_TASK_SUBNET_POOL=off` only for development or an explicit
  fallback to Docker's automatic allocation. That mode can exhaust Docker's
  default `/16` pool again.
- Allocation reads Docker's current network list under a mutex, marks every
  overlapping subnet as occupied, and creates the first free slot with explicit
  IPAM (`Driver: default`, subnet and gateway). Concurrent subnet conflicts are
  re-read and retried. Existing same-name task networks are still reused after
  verifying `Internal=true` and the runner/task labels, so upgrades do not
  break tasks whose networks were created outside the pool. Network creation
  enables Docker's duplicate-name check and treats both same-name and subnet
  overlap conflicts as retryable races.
- If every slot is occupied, the runner returns HTTP 503 with
  `task_network_pool_exhausted`. The panel maps this to a typed unavailable
  error and pauses the task instead of letting it loop with failed tool calls.
- `GET /v1/health` includes `task_network_pool` with `cidr`, `subnet_bits`,
  `capacity` and `used` so operators can see pool pressure before it is full.
  The status is cached briefly between health checks and refreshed immediately
  after this runner creates, removes or sweeps a network.

The runner also removes abandoned task networks. At startup and every five
minutes it lists networks carrying both `suncrow.managed_by=suncrow-runner` and
the configured `SUNCROW_TASK_NET_PREFIX`. It skips networks owned by an active
in-memory task, inspects each candidate again immediately before deletion, and
removes it only when the inspect proves the network has zero attached
containers. Networks still carrying a worker or proxy are never swept.

Deleting a task always removes its worker, egress proxy and task network while
preserving `/app/data/tasks/<id>`. Archiving now performs the same sandbox
release before the archive transaction deletes the task's execution route; the
workspace is retained for the archive package. If that best-effort release
fails, the archive still commits and records a warning on the archive job. The
periodic sweep reclaims containerless networks once the runner no longer tracks
the task, including after a restart; an in-process partial cleanup remains
retryable through `Delete`.

## Sandbox management and runner instance isolation

The runner and panel expose an operator-facing management plane without moving
Docker access to the panel. All runner endpoints below still require
`Authorization: Bearer $SUNCROW_RUNNER_TOKEN`:

- `GET /v1/sandbox` lists only containers managed by this runner (optionally
  `?stats=1` for CPU / memory / PIDs, cached for 10s per container), together
  with runner version, tracked task count, running/stopped counts and the task
  network pool `used/capacity`.
- `GET /v1/tasks/{id}/sandbox` returns the same inventory filtered to one task.
- `POST /v1/tasks/{id}/sandbox/recreate` accepts `{"clear_workspace": false}`
  and removes the task's worker container so the next exec creates a fresh one;
  the egress proxy, task network and workspace are kept unless
  `clear_workspace` is true. The kill path still goes through the cleanup proof
  (`killCaptured` / `cleanupMu`) before the worker is removed.
- `POST /v1/sandbox/prune` removes untracked containers, stopped tracked
  containers, and then runs the existing containerless orphan-network sweep.
  Running tracked containers are left untouched.
- Backends without these optional capabilities return HTTP 501 with code
  `unsupported`; the panel maps that to `ErrUnsupported`.

The panel exposes the aggregated views and task-level controls:

| Endpoint | Permission | Behaviour |
| --- | --- | --- |
| `GET /api/sandbox/status?stats=1` | `system_admin` | Aggregates the local runner and online worker runners. Returns an empty runner list when sandbox mode is `off`. |
| `POST /api/sandbox/prune` | `system_admin` | Deletes sandbox resources for tasks that are missing/terminal/inactive, then asks each runner to prune untracked/stopped containers and orphan networks. Active (running/queued/paused) tasks are skipped. |
| `GET /api/sandbox/tasks/{id}` | `view` | Returns the task's worker/proxy containers, `task_status`, sandbox `mode` and per-container stats (`?stats=0` skips stats). |
| `POST /api/sandbox/tasks/{id}/recreate` | `operate` | Body `{pause_task, clear_workspace}`. A running task returns HTTP 409 unless `pause_task=true`; the handler pauses the task first and then rebuilds the worker. |
| `DELETE /api/sandbox/tasks/{id}` | `operate` | Removes the task's worker, egress proxy and network. Same 409/pause protection; `pause_task=true` may be passed as a query flag or JSON body. Idempotent when no resources exist. |

The UI adds `/system/sandbox` (System → Sandbox) with runner totals, task
network pool pressure, per-runner container tables, live stats polling (8s,
backed by the runner's 10s stats cache), filtering, rebuild/remove dialogs
with the 409 "pause task and continue" prompt, and the admin prune action.
The task detail **Execution** tab embeds a **Task sandbox** card for the same
task-level actions, hidden automatically when `SUNCROW_SANDBOX=off`.

### Runner instance identity (`SUNCROW_RUNNER_ID`)

To allow multiple runners on one Docker daemon without seeing or cleaning each
other's resources, every managed container and task network now carries the
label `suncrow.runner_id=<runner id>`. `SUNCROW_RUNNER_ID` overrides the value;
when unset the runner derives a stable id from hostname, workspace/audit roots
and the task-network prefix. Inventory, `Purge`, `Recover`,
`SweepOrphanNetworks`, `PruneSandboxes` and task-network reuse
(`validateExistingNetwork`) all filter by this id. Resources created before
this label existed (empty id) remain reclaimable for upgrade compatibility;
resources tagged for a different runner are rejected or ignored.

## Breaking change: `SUNCROW_SANDBOX=required` by default

Starting with this release, `SUNCROW_SANDBOX` defaults to **`required`**. If
`suncrow-runner` is unavailable, Suncrow refuses to start new tasks and pauses
running tasks rather than falling back to local execution on the panel.

To opt out explicitly in development (degraded mode — logs a prominent startup
warning banner and records `sandbox=off` in every task event log):

```bash
SUNCROW_SANDBOX=off
```

### Tool availability in required mode

Task commands use the tools installed in the worker image. The stock worker
includes Bash, curl, DNS utilities, Git, jq, Nmap, and Python. The panel and
worker have separate package lists in [the panel Dockerfile](../Dockerfile) and
[the worker Dockerfile](../Dockerfile.worker). The task egress policy also
applies to any runtime dependency downloads initiated inside the worker.

In required mode, a finding retest gets its own worker, egress proxy and
workspace at `tasks/retest-<conversation-id>`. Bash and the confined file tools
share that workspace. The first retest turn inherits the source task's current
operator-approved egress scope through the same scope builder as normal tasks.
Finding evidence, retest notes and conversation approval pins do not grant
egress. A finding without a source task or approved scope can run local commands
in the worker, but its network access remains denied by default. The conversation's
target approval gate still applies.

The worker, proxy and network are removed when the retest finishes, fails or is
cancelled; workspace files and the conversation transcript are retained. A new
retest uses a new workspace. Follow-up discussion of a completed retest and
ordinary standalone chats do not gain sandbox execution context (see #805).
Check the transcript before interpreting **Cannot confirm**: a denied target,
missing worker dependency or unavailable runner still prevents verification.

## Security Hardening Notes

### Worker cleanup after execution errors

Command timeout, cancellation or a broken execution stream removes the worker
container that ran the command. The runner also removes it when Docker cannot
confirm that the exec has finished. This terminates detached children and **all
other concurrent commands and background services in that task**. The next exec
recreates the worker; the task's `/workspace` directory survives. Successful
commands keep their worker and may leave intentional background services running.

Cleanup uses the captured container ID, so a delayed completion cannot remove a
replacement worker or another task's worker. Failed removal returns an error and
keeps the worker tracked for retry. Deleting a task removes its worker before its
proxy and network, including when no application processes remain in the worker.

Run the unit and simulated Engine tests with `go test -race ./sandbox`. On a
dedicated Docker host with the sandbox images built, enable the detached-child
cleanup test with:

```bash
SUNCROW_SANDBOX_DOCKER_TEST=1 go test ./sandbox -run TestDockerTimeoutRemovesDetachedChild -v
```

- **Tamper-proof egress audit log**: `suncrow-egress-<id>` writes JSONL connection logs to a proxy-only bind mount (`/app/data/egress-audit/<id>/egress.jsonl`, mounted at `/audit:rw` inside the proxy) and stdout. The worker container only mounts `/app/data/tasks/<id>:/workspace:rw` and cannot read, truncate, or forge the egress audit log.
- **Kernel-backed kill-switch (no agent-writable state)**: `suncrow-worker-<id>` runs `/usr/local/bin/suncrow-exec-wrap --init` as PID 1 (reaping all orphaned children). On `POST /v1/tasks/{id}/kill`, `suncrow-runner` executes `/usr/local/bin/suncrow-exec-wrap --kill-uid 10001` as uid `10001` (preserving `--cap-drop ALL`) scanning `/proc` directly (defeating `setsid`, `nohup`, nested double-forked daemons, `trap '' TERM`, and `/tmp` tampering), verifies zero non-PID-1 uid-10001 processes remain, and falls back to force-removing the worker container if any check fails.
- **Browser & `WebFetch` containment**: In `SUNCROW_SANDBOX=required` mode, local stdio MCP servers (including the default private browser MCP) are skipped on the panel; `WebFetch` enforces the task's `sandbox.EgressPolicy` on every URL, redirect hop, and pinned dial (with direct retry disabled); and the opt-in panel-hosted shared browser MCP is only attached when `target_gate` is enabled or an explicit egress proxy is configured, with every browser navigation URL gated against the task's `sandbox.EgressPolicy` (execution containment + scope-gated panel fetch/browser; full subresource browser network isolation requires running the shared browser behind `egress-guard` in `EGRESS_MODE=enforce`).

- **No scope drift (`approved_by_operator`)**: Only operator-approved `task_scope` rows (`approved_by_operator = true`, set exclusively via the operator API/UI or `TaskCreateOptions.CompanyIDs`) and operator `task_intercept_rules` grant sandbox egress to Bash, `WebFetch`, and the shared browser. Agent-added (`add_task_scope`), auto-added (`insert_assets`), and expanded rows are coverage-only (`approved_by_operator = false`). Tasks with no approved scope deny all egress by default.

### Operator Scope Writers & Archive Restore Semantics

| Write path | Sets `approved_by_operator` | Notes |
|---|---|---|
| `POST /api/tasks` (`TaskCreateOptions.CompanyIDs`, operator API) | `true` | Operator-selected companies at task creation |
| `POST /api/tasks/{id}/scope` (`AddOperatorScope`) | `true` | Operator API/UI; promotes an existing unapproved coverage row in place, keeps `source` as agent/auto/manual provenance, and records `approved_by` / `approved_at` |
| `POST /api/tasks/{id}/retarget` (`db.RetargetTask`) | `true` | Operator retarget to a newly provisioned target host |
| `add_task_scope` (`AddAgentScope`) | `false` | Agent coverage-only (even if `source="manual"` is passed) |
| `insert_assets` (`AddAutoScope`) | `false` | Auto-discovered coverage-only |
| `spawn_task` (`CompanyScopeByAgent: true`) | `false`; `true` only for a company whose whole inventory the operator approved **and** the calling task is itself operator-approved for | Standing consent inherits only through the caller's trust boundary (#841); a spawn with no task caller (chat session, direct API) stays coverage-only pending operator confirmation (#830) |
| Archive restore (`restoreTaskScopes`) | preserved (`false` if absent) | Post-0023 archives preserve `approved_by_operator`; legacy pre-0023 archives default to `false` (fail-closed — operators must re-approve scope rows before sandbox egress is granted) |

### Target-Gate Approval vs. Worker Egress (MVP Behavior)

In `SUNCROW_SANDBOX=required` mode, **target-gate approval only clears the tool-call approval gate; worker egress (as well as sandbox `WebFetch` and shared-browser navigation) still requires an operator-approved Task Scope entry (`POST /api/tasks/{id}/scope`) or a task allow rule.**

This behavior is surfaced explicitly rather than failing silently:
- Approving a pending target-gate request via `POST /api/intercept/pending/{id}/decide` or `POST /api/intercept/pending/batch-decide` includes `sandbox_egress_note` in the JSON response when `SUNCROW_SANDBOX=required`.
- Every sandbox egress denial from the per-task proxy (`HTTP 403`), `WebFetch`, and the shared browser states verbatim that target-gate approval only clears the tool gate and directs the operator to approve the target in Task Scope.

### Upgrade Notes (Migration `0023`)

- Migration `0023_task_scope_operator_approval.sql` adds `task_scope.approved_by_operator BOOLEAN NOT NULL DEFAULT FALSE` and backfills `approved_by_operator = TRUE` for all existing `source = 'manual'` rows so upgraded operator-scoped tasks retain sandbox egress immediately.
- Goal-derived/agent scopes (`source = 'agent'`, created via `add_task_scope`) and auto-discovered scopes (`source = 'auto'`, created via `insert_assets`) remain `approved_by_operator = FALSE` (coverage-only) and **must be re-approved once via the Task Scope UI (`POST /api/tasks/{id}/scope`)** if sandbox egress is required for those hosts.
