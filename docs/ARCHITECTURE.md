# Suncrow architecture

This document maps the whole system at code level. It covers processes, the request path,
the task runtime and the agent harness. It also covers the tool surface, the gate layers,
the data model, the scan plane, the LLM layer and the frontend.

It was checked against source on 2026-12-16. Citations are `file:line`.
`docs/ARCHITECTURE.md` is the older companion doc. See [Corrections](#corrections) for
where it drifted.

## 1. What it is

Suncrow is a self-hosted, AGPL-3.0 platform for **authorized** offensive security
testing. A planner agent and worker agents explore a target. They write facts and
findings into a PostgreSQL graph and bind each finding to recorded traffic as evidence.
Tools run inside a container sandbox, behind layered policy gates. Operators drive
everything from one embedded Next.js console. `README.md:44`

## 2. Processes and topology

```mermaid
flowchart LR
  subgraph host["Operator host"]
    browser["Console (Next.js static export)"]
  end

  subgraph panel["suncrow panel"]
    api["HTTP API + UI :8787"]
    mitm["Recording proxy :8788"]
    enroll["Agent enrollment :8443 (mTLS)"]
    engine["Engine: planner + N workers"]
  end

  pg[("PostgreSQL 16")]
  obj[("Object store (S3, optional)")]
  llm["LLM providers"]

  subgraph runner["suncrow-runner :8789"]
    worker["Per-task worker container"]
    eproxy["suncrow-egress-proxy"]
  end

  node["suncrow-scan-node (pull-based)"]
  sliver["sliver-adapter (Unix socket)"]
  ghidra["ghidra-headless-rest (optional)"]

  browser --> api
  api --> pg
  api --> obj
  engine --> llm
  engine --> worker
  worker --> eproxy
  eproxy --> mitm
  mitm --> pg
  enroll --> runner
  node --> api
  api --> sliver
  api --> ghidra
```

| Binary | Role |
| --- | --- |
| `cmd/suncrow` | Panel: API/UI :8787, MITM proxy :8788, agent enrollment :8443, engine |
| `cmd/suncrow-runner` | Sandbox executor daemon :8789; per-task worker containers; docker or k8s backend |
| `cmd/suncrow-scan-node` | Pull-based scan executor; node token only, never DB credentials |
| `cmd/sliver-adapter` | C2 sidecar; Unix-socket JSON bridge, panel never imports Sliver code |
| `cmd/suncrow-egress-proxy` | Per-task egress proxy on `egress-net` |
| `cmd/suncrow-exec-wrap` | Worker container PID 1, `--kill-uid`, timeout exec wrapper |
| `cmd/suncrow-secret-fetch` | Runs trufflehog inside the scan-engine container |
| `cmd/suncrow-archive-check` | Object-store connectivity self-test |

Postgres is the only required external store. The compose variants are `.ghcr` (published
images), `.desktop` (named volumes, since WSL and macOS break the isolation self-test),
`.egress` (egress-guard, Linux and NET_ADMIN), `.ghidra`, `.selinux` and `.bench`.

## 3. Request path, auth, permissions

```mermaid
flowchart TD
  req["Request"] --> sh["securityHeaders"]
  sh --> lb["limitRequestBody"]
  lb --> root{"path"}
  root -->|"/api/"| cors["cors (same-origin, loopback dev exception)"]
  root -->|other| ui["Embedded UI, SPA fallback"]
  cors --> auth["requireAuth: Bearer JWT -> session row -> user"]
  auth -->|"401"| deny1["401"]
  auth --> perm["requirePerm: pattern -> perm.Perm bitmask"]
  perm -->|"unregistered"| pass["404/405 passthrough"]
  perm -->|"no perm recorded"| deny2["403"]
  perm -->|"role lacks bit"| deny3["403"]
  perm -->|"MustChangePassword and not perm.Self"| deny4["403 password_change_required"]
  perm --> h["Handler on *Server"]
```

- The server uses plain `net/http`. `apiMux` embeds `*http.ServeMux` plus a `perms` map.
  `Server.handle` panics if a pattern is registered with perm 0 (`server/routes.go:13,24`).
  The server registers **629** `s.handle` calls, 620 of them outside `routes_test.go`.
- The outer chain is `securityHeaders(limitRequestBody(root))`. Requests under `/api/`
  then pass `cors(requireAuth(requirePerm(mux)))` (`server/server.go:1541`).
- **JWT**: HS256, a 32-byte key at `SUNCROW_JWT_KEY_DIR/jwt.key`, 7-day TTL
  (`server/auth.go:23,34`). The client sends it in the Bearer header only, never in a
  cookie or a URL. Claims carry `Pwd` (password version) and `jti` (session id).
- **Sessions** live in Postgres (`user_sessions`). Every request revalidates that the
  session is active, the owner matches and the user is enabled, so logout and revoke
  take effect at once (`server/principal.go:54`).
- **Passwords** need at least 12 runes and at most 72 bytes. The server checks this on
  init and change only (`server/auth.go:44,73`). Hashing uses bcrypt `DefaultCost` (10)
  (`server/auth.go:654`). An unknown user costs one dummy compare (`server/auth.go:57`).
  `password_version` rotation invalidates old tokens, and a failed version read rejects
  every token (`server/auth.go:574`).
- **Login backends**: the multi-user `users` table, or the legacy single-admin `Suncrow`
  (`server/auth.go:925,1073`). The first run prints a one-time setup token that
  `POST /api/auth/init` requires (`server/auth.go:513,620`).
- **SSO**: Microsoft OIDC start, callback and exchange, with a state cookie, a nonce and
  PKCE. An admin must link the user first (`server/oidc_microsoft.go:465,640`,
  `server/users_api.go:499`).
- **Rate limits**: there is no global limiter. A per-IP login limiter allows 10 attempts
  per minute, then blocks for 1 minute, doubling to a 15-minute cap. Success resets it.
  There is deliberately no per-account lockout (`server/login_limit.go:14,33`). The
  limiter reads XFF right-to-left and only past `SUNCROW_TRUSTED_PROXIES`
  (`server/login_limit.go:153`). A password-change limiter buckets by session token
  (`server/auth.go:876`). An enrollment limiter applies per IP (`server/agent_api.go:194`).
- **Permissions**: `perm.Perm uint16` is a bitmask of `Public, Self, View, Operate,
  ApproveTask, ApprovePolicy, Workspace, SystemAdmin, UserAdmin, C2Operate`
  (`server/perm/perm.go:14`). The roles are `admin`, `operator` and `viewer`. An unknown
  role maps to 0 (`server/perm/perm.go:71`). The server reads the role from the DB user,
  never from the JWT (`server/principal.go:23`). `ApproveTask` covers per-task intercept
  rules, scope and pending decisions. `ApprovePolicy` covers global rules, company
  authorizations and tool config. `C2Operate` covers C2 session attach and detach
  (`server/server.go:1497`).
- **Non-JWT auth**: scan-node bearer token, agent mTLS client cert, `sc_enroll_`
  enrollment token, `X-Scan-Registration-Token`, the one-time setup token and the OIDC
  exchange. Users have no general API-key auth.

## 4. Server construction and task runtime

`server.New(ctx, m *Manager, skillDir, dataDir, keyDir, opts...)`
(`server/server.go:260`) wires the server in a fixed order. It loads the JWT key, then
the LLM health registry and quota gate. It applies the single option `WithSecretScrub`
(`server/env_scrub.go:51`). It revokes stale egress reservations and starts the local
egress gateway. It wires the sandbox and kill switch into the Engine, then the setup
token, the password version and the retry policy. It sets the agent resolver and the
readiness callbacks. On Postgres it applies prompt overrides and calls `wireAgentAugment`,
`wireTools` and `seedPrompts`. It then registers about 20 singleton roles through
`addSingletonRole` (evidence GC, trigger scheduler, scan schedules, asset sync, notifier,
chat bridges), which an advisory-locked `runSingletonGroup` runs. Last come the log sink,
the LLM config (DB over env), the archive store, the secret scrub, `restoreTaskRuntimes()`,
the concurrency reconcile and the archive worker.

A **task** is a live exploration: Postgres rows plus an in-memory mirror
(`server/manager.go:38`). The terminal states are `done|failed|timeout`
(`db/tasks.go:91`). The concurrency cap is off by default. When it is on, extra tasks
wait in a FIFO `queued` flag (limit 5, `server/manager.go:341`). `Manager` owns the DB,
the asset store, the traffic proxy, the interceptor, the enrich and geoip engines, the
task map and the runtime toggles. It never runs loops itself.

```mermaid
sequenceDiagram
  participant op as Operator
  participant api as Server API
  participant eng as Engine
  participant pl as Planner
  participant wk as Worker
  participant gate as Guard and intercept
  participant sand as Sandbox runner
  participant db as Postgres

  op->>api: POST /api/tasks
  api->>db: CreateTaskWithOptions (scope, seed goals, exploration graph)
  api->>eng: Run (idempotent, started.LoadOrStore)
  eng->>eng: plannerLoop + claimSweepLoop + N workerLoop (N=3 default)
  loop planning round
    pl->>db: read graph_overview, goals, triggers
    pl->>db: prove_goal / add_intent (max 4 per round)
    eng->>wk: claim intent
    wk->>gate: PreToolUse per tool call
    gate-->>wk: allow / ask (operator) / deny
    wk->>sand: bash -c via ExecInSandbox (required mode)
    sand-->>wk: output, truncated 1 MiB
    wk->>db: emit Activity, facts, assets, report_finding
    wk-->>eng: done -> Notify wakes planner
  end
  pl->>db: last goal proved -> task complete
  eng-->>op: SSE Activity stream
```

- `Engine.Run` (`server/engine.go:969`) registers the planner loop, the claim sweep, N
  worker loops and a deadline coordinator. N comes from the `workers` setting and
  defaults to 3 (`server/manager.go:365`). The loops idle until an LLM is ready.
- The planner runs on a heartbeat (at least 600 s, `server/engine.go:1048`). `Notify()`
  wakes it when a worker finishes (`server/engine.go:1697`).
- Per-intent control uses `registerWork` and `ControlWorkWithCause`, with a 30 s drain
  (`server/engine.go:590,626`). Pause marks the task paused **and** cancels in-flight
  planner and worker runs (`server/engine.go:259`). `Resume` and `ResumePlanning` sit at
  `:477,497`.
- Restart recovery: `restoreTaskRuntimes` reloads tasks, calls `ResetRunningIntents`,
  flushes the activity outbox, restores paused state and restarts deadline coordinators
  (`server/server.go:466`).
- Two unrelated schedulers tick every 5 s. `server/scheduler.go:38` fires agent triggers
  (interval, finding, goal, timeout, task-create, tool-call).
  `server/scan_scheduler.go:24` handles scan schedules, node health and command expiry.
  Both are singleton roles.
- **SSE**: each Engine has one `Broadcaster` (`server/engine.go:583`). It publishes
  `db.Activity` per task through a 256-slot buffer, drops on overflow and catches up
  from `Last-Event-ID` or `since` (`server/broadcast.go:24`). Other streams:
  `/api/logs/stream`, traffic, side questions, shared browser, access actions.
- **UI serving**: the build tag `embedui` embeds `all:webui/dist` with SPA fallback, ETag
  and gzip caching (`server/webui_embed.go:18,44`). A default build serves a 404 stub
  (`server/webui_stub.go:14`). `build.sh:244` passes `-tags embedui`.

### Execution control

- **Named causes.** Pause, cancel and kill attach a cause through
  `context.WithCancelCause`. The activity trace then records who stopped the run
  (`server/engine.go:340,521,1440`).
- **Pause and kill switch.** `Pause` marks the task paused and cancels any in-flight
  planner or worker run. It then kills escaped child trees. In required mode it kills
  the sandbox task. Otherwise it kills local processes under the task dir (`setsid`,
  `nohup`, daemons) through `SetKillSwitchConfig` (`server/engine.go:259,262,276`). The
  loops stay alive but idle.
- **Steering.** `steerBox` queues planner course-corrections per intent
  (`server/engine.go:149,695`). `drainSteer` pops them FIFO. The worker's `PreToolUse`
  hook drains one before the next tool call, so the run is re-planned without being
  killed (`:704`). Undelivered steering is dropped when the work finishes (`:609`).
- **Delete barrier.** `BeginDelete` installs the barrier atomically with registering an
  in-flight operation, under `deleteMu`. After it returns, `inflight` reflects every
  admitted writer and the server rejects every later task-owned writer. The task context
  is cancelled once existing writers drain (`server/engine.go:290`, `:124`). The
  temporary pause is not a user pause. If cleanup fails, `AbortDelete` restores the
  persisted paused or queued state.
- **Quiet mode.** The engine skips an edge-triggered planning round while the open-goal
  fingerprint is unchanged **and** runnable or running intents exist (`quietSkipEdge`,
  `server/engine.go:1069`). The skip happens at `:1204` and the fingerprint is recorded
  at `:1265`. It fails open: any store error plans, as before quiet mode. Heartbeat
  deadlines are independent, so quiet skips cannot postpone supervision of an idle task
  (`:1099`).

## 5. Agent harness

Roles are string keys, not types: `mainagent, goals, planner, worker, auto, pentest`
(`agent/toolcatalog.go:50`). `retester` is a prompt-only conversation agent
(`agent/retester.go:4`). Execution agents (planner, worker, pentest, custom) get the SDK
default tools. Pure orchestration agents (`auto`, `mainagent`) do not
(`agent/toolcatalog.go:41`). MainAgent has graph and orchestration tools only
(`agent/mainagent.go:131`). The worker gets `WorkerTools()` plus host extras, minus
MultiEdit, Glob and Grep (`agent/worker.go:615`).

- **Planner** (`agent/planner.go:564`) refuses to plan when the store is nil or the goal
  context is empty (`:543`). Each round renders triggers, a pre-fetched `graph_overview`
  and a fact-only "proved but not registered" block into the **user** message. The
  system prompt then stays cacheable (`:629`). A persistent cross-wake TodoStore is keyed
  by exploration id (`:59`). Intents go out through one batched `add_intent`, at most 4
  (`:519`). After the run, `checkPlanningProgress` enforces round acceptance (`:759`). A
  heartbeat with zero open intents forces an "exploration stalled" lead (`:734`). **The
  only way to complete a task is to prove the last unmet goal** (`:489`).
- **Worker** (`agent/worker.go:582`) runs one `Execute` per intent. The system prompt
  embeds the intent as an invariant. It is rebuilt on every run and never compacted
  (`:632`). The user message carries only the degradable graph overview. A re-run resumes
  from the transcript, and a corrupt transcript aborts before any model call (`:798`).
  The turn loop is Norma agentcore (`captureRunSession`, `:832`). The worker reports
  through `emit(db.Activity)` and returns its writes plus a terminal reason. On a
  duration hit the SDK runs a wrap-up round with Bash hidden instead of killing the run
  (`:703`).
- **MainAgent** (`agent/mainagent.go:116`) starts a fresh session per human turn and
  resumes it from the transcript. It observes through read tools and steers with
  `add_hint`, `add_intent`, `steer_work`, `set_goals` and `set_constraints`.
- **Compaction** has two mechanisms. The SDK `Compaction` runs per run
  (`agent/worker.go:751`). A **cold-digest compactor** works on the exploration graph
  (`agent/compaction.go:93`). It fires at ≥20 uncovered cold nodes or ≥8 active digests,
  with a 60 s cooldown and a 5 min cap. A node is cold after ≥6 rounds of structural
  inactivity (`agent/coldgraph.go:46`).
- **Session ids** encode the lane, and the recorder parses them: `exp%d-worker-i%d`
  (`agent/worker.go:112`), `exp%d-planner`, `exp%d-main[-s%d]`, `exp%d-goals`,
  `exp%d-compactor`. The parser is at `llmrec/llmrec.go:126`.
- **Budgets** (`agent/budget.go`) are hierarchical: task, then intent, then planner
  round. They set token and turn limits from `SUNCROW_TASK_BUDGET_*` and
  `SUNCROW_INTENT_BUDGET_*`, and are off by default (`:95`). A child budget is capped by
  the parent's remainder (`:62`). A wrap-up reserve holds 5% or 20k tokens (`:30`). On
  exhaustion the task settles through one forced wrap-up planner round (`:42`).
- **Provider**: each agent takes one `llm.Provider`, which is `llmpool.Pool`. Streaming
  is the default, and `SetNonStreaming` switches per run (`agent/mainagent.go:44`).

### Tool assembly

```mermaid
flowchart TD
  base["Base: role tools + SDK defaults (Read/Write/Edit/LS/Glob/Grep/Bash, WebFetch)"] --> aug["ToolAugment: skills -> one Skill meta-tool; MCP -> mcp__server__tool with deferred schemas + UnlockSet"]
  aug --> res["ToolResolve: DB tools table drops disabled/unbound, overrides description/schema/defaults"]
  res --> rag["Tool RAG: removal only"]
  rag --> fw["Finding-workflow guidance, schema stripping when traffic binding is off"]
  fw --> wrap["Every tool wrapped in guardPanic"]
  wrap --> run["Run: PreToolUse Guard -> intercept rules -> target gate -> tool"]
```

The DB can override descriptions, schemas and defaults, but not handlers
(`agent/toolcatalog.go:21,135`). Deferred MCP schemas unlock at runtime. Resumed sessions
re-seed the unlocks from history (`agent/mainagent.go:209`).

### Tool surface

Tool specs always report `Permissions: Allowed()` (`agent/tools.go:447`). Gating is
contextual, in the harness, not in the spec. Exploration tools wrap `needExploration`
(`agent/tools.go:508`) because a nil store would panic the harness goroutine and kill
the process (`:482`).

| Group | Tools |
| --- | --- |
| Graph / planning | `graph_overview`, `list_facts`, `node_detail`, `add_intent`, `list_goals`, `prove_goal`, `goal_met` (unbound by default), `get_intent_context`, `expand_digest`, `upsert_hypothesis`, `record_capability`, `record_coverage`, `task_brief`, `lease_status`, `wait_for_lease`, `report_planning_wait` |
| Findings | `report_finding`, `list_findings`, `add_hint`, `add_task_hint`; traffic tools live outside `agent/`: `traffic_search/get/blob/messages`, `bind_finding_traffic`, `get_finding_traffic`, `update_finding_report` (`traffic/traffic.go:2683`, `server/orchestration.go:507`) |
| Assets | `insert_assets`, `list_assets`, `get_asset_context`, `add_company_scope` (never workers), `add_task_scope`, `list_companies`, `list_untested_assets`; plane tools: `get_asset_plane_overview`, `search_asset_plane`, `get_asset_plane_item` |
| Ingest / scan | `ingest_bbot`, `ingest_scan_output`, `create_scan_job`, `get_scan_status`, `list_scan_results` (mainagent only) |
| Review | `get_worker_output`, `get_worker_trace`, `search_all_worker_traces`, `list_worker_traces` |
| Sidecars | 7 Ghidra tools, `knowledge_lookup` (ATT&CK/WSTG/CWE), `save_task_credentials`, `list_task_credentials` |
| Steering | `kill_work`, `steer_work` (mainagent) |

Not in `agent/`: no browser tool, no C2 tool, no report tool, no spawn-subagent tool.
Browser work goes through a seeded browser MCP server and the shared-browser API
(`server/sharedbrowser_api.go:17`). C2 tools live in `server/access_tools.go`. The Engine
spawns workers per intent. The model never does.

How the tools run:

- **Bash**: `sandboxBashTool` (`agent/filetools.go:88`, `agent/sandbox.go:182`). With
  `SUNCROW_SANDBOX=required` it sends `bash -c` to a remote runner container through
  `ExecInSandbox`, with scope domains and CIDRs, a filtered env, **no local fallback**
  and 1 MiB truncation. Otherwise it runs on the panel host. File tools stay inside the
  run working dir (`agent/filetools.go:46`). Remote tasks use `sandbox.TaskFS` and fail
  closed.
- **WebFetch**: every redirect hop goes through `intercept.RedirectCheck` and every
  connection through `intercept.PinnedDialer`. Pacing follows the egress governor
  (`agent/webfetch.go:29`).
- **Loop detection**: `captureRun` cancels a run on a poll loop or a gate-constant sweep
  (`ErrPollLoopDetected`, `ErrSweepLoopDetected`, `agent/capture.go:89`). Every tool_use
  and result streams into the `intercept.WithTrace` audit and Activity rows. Tool errors
  come back as `IsError` results, never as Go errors that abort the run.
- **Finding workflow** (`agent/tools.go:1840`): `report_finding` requires vulnclass,
  severity and summary. It accepts asset ids, cross-plane `asset_ref_ids`, evidence,
  `traffic_refs` with roles (baseline, proof, verification, supporting), a hint id,
  counterevidence and `force_register`. A stale hint or a disabled binding degrades the
  call. It does not reject it. Dedup runs in two stages: a deterministic fingerprint
  (`agent/finding_fingerprint.go:263`), then advisory LLM triage (`agent/triage.go:324`).
  `force_register` overrides both. **A finding without bound traffic cannot close a
  goal.** `prove_goal` refuses it, and also refuses FP, duplicate and ignored findings
  (`agent/tools.go:1768`). Known wart: dedup tells the model to call
  `update_finding_report` with the **node** id, while `bind_finding_traffic` takes the
  **finding** id (`agent/finding_workflow.go:13`).
- **Plane tools** are read-only and hard-gated. `resolveTaskAssetPlaneScope`
  (`agent/asset_plane_tools.go:28`) requires a task id above 0, operator-approved company
  ids, a single company or an explicit one, and an approved id. All JSON passes
  `assetplane.RedactJSONValue`, and item detail drops observation evidence (`:205`). Only
  the worker and mainagent get these tools.
- **bbot ingest** (`agent/bbot_ingest.go:31`) reads typed fields only
  (`type, scope_distance, host, url, port, module, module_sequence`). It keeps free text
  as one inert Go-quoted string and never parses it, as a prompt-injection defense. Only
  `scope_distance == 0` may auto-scope. The path is confined, symlinks and FIFOs are
  refused, and lines over 64 KiB are skipped.

## 6. Gate layers

Four independent layers. A hole in one does not open the others.

```mermaid
flowchart TD
  model["Model tool call"] --> guard["guard PreToolUse"]
  guard --> rules["intercept rules: allow / ask / deny, priority, argv grammar"]
  rules -->|"ask"| pending["intercept_pending -> operator or chat-bridge button"]
  pending --> judge["Judge fallback (lane: judge)"]
  judge --> tg["Target gate: scope re-checked against fresh DNS at dial time"]
  tg --> dial["PinnedDialer / RedirectCheck"]
  dial --> bash["Bash -> sandbox runner"]
  dial --> http["Platform HTTP -> egress governor"]
  bash --> eproxy["Per-task egress proxy: denies metadata, link-local, private CIDRs"]
  eproxy --> eguard["egress-guard (optional): dnsmasq -> ipset -> DOCKER-USER allowlist"]
  eguard --> net["Target network"]
  http --> net
```

- **Guard** (`guard/guard.go:53`): workers and chat get the full guard, with allow rules,
  the intercept judge and the audit ring. Planner and mainagent get `NewTargetOnly`. They
  receive deny and ask rules and the target gate, never allow rules, so the model cannot
  lower policy. Every role runs with `PermissionMode: ModeBypass`
  (`agent/planner.go:671`). The hooks are the gate, not the SDK permission layer.
- **Intercept** (`intercept/intercept.go`): rules come from Postgres, are cached in
  memory and run on every PreToolUse. An `ask` writes a pending record. "Always allow"
  generates an argv rule pinned at priority −1000 from the stored row, never from the
  request body (`server/intercept.go:534`). Access approvals cannot self-approve
  (`server/intercept.go:514`). An unreadable store or an uncompilable deny or ask
  pattern fails closed.
- **Rule evaluation.** The cache is evaluated in priority order, highest first
  (`intercept/intercept.go:2,213`). An `allow` permits the call at once and skips
  lower-priority rules. A `deny` beats every `ask` whatever its priority, and priority
  decides which ask is reported (`intercept/intercept.go:725,775`). An unreadable rule
  store denies.
- **Command → host (argv grammar).** An allow rule matches exactly one Bash simple
  command with an exact literal prefix. `ParseSimpleCommand` (`intercept/argv.go:69`)
  rejects prefix assignments, redirection, pipelines, lists (`&&`, `||`, `;`),
  subshells, background jobs and compound commands. It also rejects wrapper programs
  (`command`, `builtin`, `env`, `exec`, `eval`). It rejects command substitution, process
  substitution, parameter or arithmetic expansion and extended globs anywhere in the
  line. Plain globs and a tilde in arguments are fine because they run nothing.
  `ArgvPrefix` (`intercept/argv.go:166`) derives the prefix from a code-owned arity
  table: `git` 2, `docker compose` 3, and 1 for an unlisted program. A path-qualified
  binary uses the arity of its bare name. It refuses when a prefix token is not literal
  or a flag precedes a subcommand, so `git -C /repo push` yields no prefix at all. Deny
  and ask rules do not need a simple command. They walk every `*syntax.CallExpr`, strip
  known wrappers (`env`, `sudo`, `timeout`, `nohup`, `xargs`, `flock`, …) and recurse
  into nested `bash -c` payloads (`intercept/argv_compound.go:99,137,255`). Undecidable
  parts fail closed. The walk bounds are 3 nested payloads, 8 wrapper candidates and
  10 000 steps. A part that reaches a bound counts as `argvPossible`, which is treated
  as an ask unless a definite deny matches (`intercept/argv_compound.go:15,20,26`,
  `intercept/intercept.go:730`). "Always allow" applies to Bash only. It needs one
  simple command, a non-empty prefix and a program that is not on the always-allow
  denylist (`intercept/alwaysallow_denylist.go:94`).
- **Dispatched tools.** `ExecuteExtraTool` and `Monitor` are in the default gate set
  because both run third-party or shell commands (`intercept/intercept.go:279`). The
  hook unwraps `ExecuteExtraTool` to the inner MCP or deferred tool, and the rules
  decide on that real call. It evaluates inner and wrapper, and the stricter decision
  wins. A wrapper rule can therefore never relax the decision on the tool it runs
  (`guard/guard.go:159,210`). Persistence tools (custom tools, MCP servers, skills)
  always meet their built-in approval, in the target-only guard too (`guard/guard.go:169`,
  `intercept.MatchPersistence`). Target-only uses `MatchBlocking`: deny and ask only, no
  allow, no judge. That closed the gap where the planner ignored a user rule such as "no
  brute forcing" (#124, F11) (`guard/guard.go:173`). `MatchBuiltin` covers only platform
  `[built-in]` and `[guardrail]` deny rules. The custom-tool path uses it, not the
  planner (`server/customtool.go:269`). The comment at `intercept/intercept.go:886` that
  says planner and main agent use it is stale.
- **Approval → audit.** Every decision records the approver, the source and the
  decision in `intercept_pending`. The columns are `decision_source`, `decided_by` and
  `audit` (`db/intercept.go:177`). The query returns `decided_by` exactly as stored and
  never merges it with `decision_source`. `decided_by=model` therefore cannot match
  human decisions (`db/intercept.go:258,376`). History lives at `GET /api/intercept/history`,
  `/history/{id}` and `/history/{id}/execution` (audit detail, accepts
  `?conversation=`). Two more routes cover one task:
  `/api/intercept/task/{taskID}` and `/api/intercept/task/{taskID}/pending-summary`. All
  of them need `perm.ApproveTask`. The filters are `status`, `decision_source` and
  `decided_by` (human, rule, model or system) (`server/server.go:1469`,
  `server/intercept.go:361,375`). `/api/tasks/{id}/intercept-rules` manages rules, not
  history (`server/server.go:972`). Judge-fallback token usage is metered at
  `/api/intercept/judge/usage` (`server/server.go:1482`).
- **Target gate**: scope decisions are re-made against a fresh DNS lookup at dial time. A
  client that dials itself connects only to the addresses it compared. Traffic through a
  proxy is checked by name only.
- **Egress governor** (`egress/egress.go`): per-host token buckets, noise profiles,
  jitter, concurrency caps, 429 and 503 backoff, and GET coalescing. The default UA
  identifies the tool as `Suncrow-Assessment/1.0`. A bot-challenge checkpoint redirects
  the agent to browser tooling.
- **Sandbox** (`sandbox/`): `RunnerServer` with Docker or Kubernetes backends (gVisor or
  Kata optional). The worker gets no DNS of its own. Egress audit logs are never mounted
  into the worker (`sandbox/docker.go:33`).
- **egress-guard**: an opt-in Linux container that fails closed. Documented gaps: IPv6,
  gateway bypass, DNS exfiltration (`egress-guard/README.md:85`).
- **Human approval**: `postex/` risk tiers and `hardening/` rules gate C2 and third-party
  code acquisition.
- **Untrusted output**: tool results are framed in nonce-tagged markers.
  `SUNCROW_UNTRUSTED_BOUNDARY=0` disables this (`agent/untrusted_boundary.go`).

## 7. Data model

```mermaid
flowchart TB
  subgraph assetGraph["Asset graph: what exists"]
    co["companies"] --> scope["company_scope (operator-approved)"]
    co --> assets["assets (typed, provenance, quality, extra JSON)"]
    assets --> shot["screenshot artifacts"]
  end

  subgraph planes["Resource planes"]
    refs["asset_refs (EntityRef: plane, kind, key)"] --> obs["observations (source, method, confidence, evidence)"]
    refs --> rel["relations"]
    refs --> structv["structured AD / Entra views"]
  end

  subgraph expl["Exploration graph: what was tried"]
    task["tasks"] --> enodes["exploration_nodes (intents, facts, findings)"]
    enodes --> act["activity (cursor feed, SSE)"]
    enodes --> cov["coverage ledger"]
    task --> tscope["task_scope -> task_scope_egress"]
  end

  subgraph scanPlane["Scan plane"]
    sj["scan_jobs"] --> ss["scan_steps"]
    ss --> sw["scan_work_items (lease state machine)"]
    sw --> sa["scan_artifacts"]
    sn["scan_nodes"] --> sw
  end

  assets --> refs
  scope --> tscope
  enodes -->|"anchors"| assets
  enodes -->|"finding_traffic"| ev["evidence store (sha256 blobs)"]
  ev --> tr["traffic capture (SQLite index + file tree)"]
  sw -->|"observations"| assets
```

- **Assets**: one `assets` table typed by `Type` (domain, subdomain, ip, app, service,
  endpoint…), with provenance (`source_kind/source_ref/source_count`), quality, geoip, a
  screenshot ref and `extra` JSON (`db/assets.go:20`). The list endpoint supports a
  **DSL** (`db/asset_dsl.go:12`): an and/or tree of leaves mapped to SQL columns. The
  dispatch order is quality, then dsl, unassigned, company, task and type. The limit is
  50 by default and 200 at most (`server/assets.go:387`). Export supports CSV or JSON
  (max 200k rows, `server/assets.go:483`) and XLSX, one sheet per type, max 100k
  (`server/assets_xlsx.go:14`).
- **Planes** are `intranet` and `cloud` only (`db/asset_planes.go:206`), keyed by owner
  scope. `ownerScopeForRequest` then `authorizeAssetPlaneScope` run before any store
  call. The synthetic unassigned bucket needs View **plus** Operate, ApprovePolicy or
  SystemAdmin (`server/asset_planes_api.go:26`). Reassigns are audited in
  `asset_scope_audit`. Every response passes `assetplane.RedactJSONValue`, and detail
  strips observation evidence. Intranet-only imports (local identities, NAT views, DHCP
  leases) are rejected for other planes (`server/asset_plane_intranet_api.go:13`). Sync
  runs every 30 s, batch 5, parallel 2 (`server/asset_plane_scheduler.go:24`).
- **Findings** live in two stores. Without a task param the server reads the standalone
  `findings` table, which survives task deletion. With one it reads that task's
  `exploration_nodes` plus inherited related-task findings (`server/server.go:2936`).
  The statuses are pending, in_progress, confirmed, resolved, fixed, false_positive,
  ignored, duplicate and risk_accepted (`db/findings.go:55`). A separate report_state is
  none, submitted, accepted, rejected or duplicate. Severity has 4 levels. Proof
  strength is `PoELevel` 0–4 plus `VerificationStatus`. Dedup uses a fingerprint plus
  `DuplicateOf`. Company scope resolves through a live anchored asset's company, then
  falls back to the task's `task_scope` company row (`db/findings.go:488`). A status
  change and its push event commit in one transaction (`server/server.go:3282`). Bulk
  operations cap at 500 ids.
- **Evidence**: `finding_traffic.go:23` binds traffic refs through an `evidence.Store`.
  That store keeps Postgres metadata plus content-addressed sha256 blobs on disk. It
  verifies each blob on read, stages writes and garbage-collects after one day of grace.
  Detail and body endpoints stream under a lock-then-read pattern.
- **Secrets**: AES-256-GCM with a per-value nonce and AAD `table.column`. The key comes
  from `config.KeyDir()`. Legacy plaintext is re-encrypted at startup (`db/secrets.go:153`,
  `server/manager.go:475`). No endpoint returns a secret in clear, and masked
  placeholders round-trip safely.
- **Task archives**: SystemAdmin only (`server/server.go:980`). The backend is S3 through
  `archivestore.FromEnv`, with SHA-256 readback verification, a local package fallback,
  a durable journal and a background worker (`server/task_archives.go:39`).
- **Migrations**: 113 embedded SQL files, highest index `0115`, with gaps in the
  numbering. Each is tracked by name and SHA-256 in `schema_migrations`, under a
  migration lock. A published migration is never edited. Fix forward (`db/migrate.go:20`).

## 8. Scan plane

```mermaid
sequenceDiagram
  participant op as Operator
  participant api as Server
  participant db as Postgres
  participant sch as ScanScheduleScheduler
  participant nd as scan-node
  participant eng as Engine container

  op->>api: POST /api/scan/jobs (company, plane, profile, target_source, placement)
  api->>db: CreateScanJob -> scan_steps -> scan_work_items
  sch->>db: every 5s: due schedules, lease reaping, node health
  nd->>api: POST /api/scan-node/v1/heartbeat (bearer node token)
  api->>db: AuthenticateScanNode (sha256 token hash), fence superseded instance_id
  nd->>api: POST /api/scan-node/v1/claim
  api->>db: ClaimScanWorkWithPolicy (FOR UPDATE SKIP LOCKED, engine packs, egress labels, local-first)
  nd->>eng: run hardened engine container
  eng-->>nd: observations
  nd->>api: POST /api/scan-node/v1/work/{id}/result (lease epoch + instance must match)
  api->>db: CompleteScanWorkForNode -> advance steps/job
```

- Placement is `local_only | local_first | auto | pinned` (`scan/contracts.go:93`).
  Local-first overflows to remote nodes.
- Engines are pinned in `scan/engines.go:25`: subfinder, dnsx, httpx, naabu, katana,
  rad, nuclei, ffuf, rustscan, nmap, fingerprintx, gau, trufflehog.
- The node API is registered `perm.Public` but exempt from sessions by prefix
  (`server/auth.go:432`), and each handler authenticates the node token. Registration
  needs `X-Scan-Registration-Token` (`server/scan_node_api.go:56`). Artifacts cap at
  64 MiB. A node can reach nothing but `/api/scan-node/v1/*`.
- Sources run in-process on the control plane: fofa, hunter (reuses `fofa.Item`), icp,
  appstore (keyless iTunes), cdn preflight, edge classification, takeover candidates,
  and signed collector plugin indexes for content.
- **Enrichment** (`enrich/`): an async pool with four job kinds. DNS is
  resolver-controlled through `SUNCROW_DNS_RESOLVERS`. The HTTP probe is RoE-gated and
  goes through the recording proxy. Identity uses RDAP and ASN. Discovery uses CT logs
  and pDNS.
- **Remote agents** (proxy nodes) use a separate mTLS listener. `POST /v1/agent/enroll`
  takes an `sc_enroll_` token, and an in-process CA signs the CSR
  (`server/agent_api.go:74`) for a 90-day client cert. `GET /v1/agent/link` then
  requires that cert. It rejects `pending` nodes. It then upgrades to `suncrow-link/1` and
  runs yamux with a validated `Hello` (`server/agent_api.go:545,921`). Revoke through
  `POST /api/proxy/nodes/{id}/revoke` (SystemAdmin). A stale reaper marks nodes offline
  every 10 s.

## 9. LLM layer

- **`llmpool`**: an ordered chain over the `llm.Provider` interface (norma SDK). Members
  come from `llm_profiles` rows, the active one first, then by priority
  (`llmpool/pool.go:50`). `order()` skips members whose breaker is open, whose quota is
  blocked or whose context window is too small. It rotates equal-rank groups. Failover
  covers 5xx, network and no-credit errors. It **never** fails over on cancellation, on
  400 except a content-policy refusal, or after the first caller-visible stream event
  (`llmpool/pool.go:261`, `llmpool/health.go:163`). Breakers use a 1m/5m/30m ladder,
  hard failures trip at once, and state persists to the DB.
- **`llmrec`** records and meters. It always writes a `llm_usage` row with tokens,
  duration, status and the task and worker lane parsed from the session id. The
  `llm_record` setting gates full request and response bodies. Raw wire capture is 1 MiB
  per attempt, 8 attempts (`llmrec/llmrec.go:154`, `llmrec/capture.go:29`). Context
  telemetry is a separate row.
- **Profile config**: keys, proxy and Bedrock headers are sealed at rest. A blank or
  masked key keeps the stored value only if the route (format, base URL and proxy) is
  unchanged (`server/server_mgmt.go:2188`). Any profile change calls
  `invalidateProfileAgents()` and `reapplyActiveProfile()`, which rebuilds agents
  without a restart. The quota monitor polls provider balance endpoints for alerting.
  It is not a spend cap (`server/llm_quota_monitor.go:150`).
- **`mcphttp`** is the MCP **client**. It speaks streamable HTTP (2025-11-25) and legacy
  SSE (2024-11-05). Tools appear as `mcp__server__tool`, each wrapped with AskUser, with
  an 8 MiB response cap and SSRF guards. Suncrow is also an MCP **server** at
  `/api/mcp/server` (`server/mcp_server.go:26`). Agents attach through
  `wireAgentAugment` (`server/assembly.go:34`). Servers named in a visible skill's
  `mcps:` frontmatter stay deferred until the skill loads (`server/assembly.go:74`).
  Every MCP tool description gets an injected prompt-injection warning.
- **`skills/`**: one `SKILL.md` per directory. The loader confines paths against
  symlink escapes (`server/pathconfine.go:201`), runs a Unicode blacklist validator,
  caps zip sizes and reads per-agent visibility from `agent_skill_visibility`. The
  `auto` agent never gets the Skill meta-tool.
- **`chatbridge`**: inbound chat apps, Telegram first, poll-based. It pushes pending
  intercept approvals to chats that selected the task, as one-time nonce buttons
  (SHA-256 stored, 30 min TTL, 3 s tick). A press re-checks the allowlist and the config
  version, spends the nonce atomically and calls the same `Interceptor.Decide`
  (`server/chatbridge_approvals.go:146`). Outbound text is redacted.
- **`sidequestion`**: bounded Q&A beside a running session. It makes one completion,
  optionally streamed over SSE, with **no tools, no harness and no failover**. A
  tool-use attempt gets a refusal. At most 4 runs run at once, each capped at 120 s,
  with snapshots checkpointed every 250 ms (`server/side_questions.go:80`).
- **`report/`**: Markdown and CSV. `report.Markdown` renders the full report with
  severity ranking, coverage gaps (cap 200) and proof-strength quality
  (`report/report.go:79`). `FindingsMarkdown`, `FindingsCSV` and `SingleFindingMarkdown`
  cover exports (`report/findings.go:41,203`). There is no HTML and no PDF. Excelize
  serves only the asset XLSX export.
- **`notify/`**: stateless adapters for dingtalk, feishu, wecom, generic webhook,
  telegram, SMTP and slack. Events carry a redundant `Snapshot` JSONB, so a later
  downgrade cannot rewrite a pushed message. Deliveries are rows written outside the
  transaction, with retry and per-channel `Match` filtering.

## 10. Frontend

Next.js 16.4.6 and React 19.2.7 with React Compiler, Tailwind v4, shadcn-style
components on radix and `@base-ui/react`, zustand 5, recharts, g6, xyflow, dnd-kit and
sonner. There is no react-query, swr or react-hook-form. Data fetching and forms are
hand-rolled.

- The app exports statically (`NEXT_EXPORT=1`), and nearly everything is a client
  component.
- Auth gating has two steps. `web/src/proxy.ts` checks that a cookie exists. Then
  `(main)/layout.tsx:32` verifies the real localStorage token and renders nothing until
  the user is authed.
- One fetch wrapper, `web/src/lib/api-fetch.ts:60`, calls a relative `/api` with the
  Bearer token. A 401 clears the session and redirects. A 403 raises `ForbiddenError`.
  `password_change_required` redirects to `/profile?required=1`. The typed surface is
  `web/src/lib/api.ts`. In dev, `/api` proxies to the Go backend.
- State lives in two zustand stores (active company, preferences). Each page keeps its
  own `useReducer` modules under `_state/`, composed from shared primitives in
  `web/src/lib/reducers/`.
- Assets page: the plane lives in the URL through `useQueryState("plane", "external")`
  (`web/src/app/(main)/function/assets/page.tsx:272`). The owner scope
  `all|company:<id|unassigned>` is synced both ways between the URL and the company
  store.

## 11. Decisions (ADR)

- **ADR-001 — Nonce-tagged untrusted output.** Tool output is framed with a per-run
  nonce. The model is not trusted to tell instructions from data. This is on by
  default. `SUNCROW_UNTRUSTED_BOUNDARY` set to `0`, `false` or `off` disables it
  (`agent/untrusted_boundary.go:16`).
- **ADR-002 — Pin at dial time.** A URL decision is not enough. DNS can change between
  the hook and the connection, so `PinnedDialer` re-resolves and connects only to the
  addresses it compared. Traffic through a proxy is checked by name only, because the
  proxy makes the outbound connection and no IP binding can be claimed. The check
  decides this each time and never stores it on the pin.
- **ADR-003 — AES-GCM with per-column AAD.** Sealed values are bound to their table and
  column, and settings to their key. A ciphertext therefore cannot be moved to another
  field (`db/secrets.go:153`).

## 12. Corrections

Against `docs/ARCHITECTURE.md`:

| Doc says | Actual |
| --- | --- |
| ~270 routes | 629 `s.handle` calls, 620 outside `routes_test.go` |
| `report` renders Markdown, CSV **and JSON** findings | Markdown + CSV only (`report/findings.go:41,203`); JSON exists for asset export (`server/assets.go:520`) |
| `addOneIntent` | one batched `add_intent`, max 4 per round (`agent/planner.go:519`) |
| `addFinding` (`agent/tools.go`) | `report_finding` (`agent/tools.go:1840`) |
| `sidequestion` "asks a human mid-run and suspends intent" | bounded Q&A beside a session, no tools (`sidequestion/service.go:11`) |
| — | Suncrow also exposes itself as an MCP server (`server/mcp_server.go:26`) |
| — | Microsoft OIDC SSO exists server-side (`server/oidc_microsoft.go:465`) |

The migration count is 113 files, and the highest index is `0115`. The numbering has
gaps, so "115 migrations" is wrong on both readings.

## 13. Where to look next

- `docs/OPS.md` — startup, config precedence, backup, key rotation.
- `docs/SANDBOX.md`, `docs/sandbox-runtime-evaluation.md` — isolation model.
- `docs/ai-guardrails.zh-CN.md` — guardrail inventory and defaults.
- `docs/asset-resource-planes-design.zh-CN.md` — plane design.
- `docs/vulnerability-traffic-evidence.md` — how a finding keeps its receipts.
- `docs/tool-inventory.zh-CN.md`, `docs/scan-plane-roadmap.zh-CN.md`.
- `scripts/verify.sh` — reproduce CI checks locally.
