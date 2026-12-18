<p align="center">
  <picture>
    <source srcset="web/public/logo.svg" type="image/svg+xml">
    <img src="web/public/logo.png" alt="Suncrow" width="128" height="128">
  </picture>
</p>

<h1 align="center">Suncrow</h1>

<p align="center">
  <strong>Evidence-backed autonomous pentesting, from external surface to intranet and cloud.</strong>
</p>

<p align="center">
  Self-hosted attack-surface intelligence, AI-driven testing, a native scan plane, guarded access
  operations and a traceable evidence chain in one operator console.
</p>

<p align="center">
  <a href="LICENSE"><img alt="License: AGPL-3.0" src="https://img.shields.io/badge/license-AGPL--3.0-0284c7?style=flat-square"></a>
  <a href="https://github.com/LCUstiEcho/Suncrow/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/LCUstiEcho/Suncrow/ci.yml?branch=main&style=flat-square"></a>
  <a href="https://suncrow.vercel.app"><img alt="Live demo on Vercel" src="https://img.shields.io/badge/Live%20demo-Vercel-000000?style=flat-square&logo=vercel&logoColor=white"></a>
  <img alt="Status: active development" src="https://img.shields.io/badge/status-active%20development-06b6d4?style=flat-square">
  <img alt="Go 1.26.12" src="https://img.shields.io/badge/Go-1.26.12-00ADD8?style=flat-square&logo=go&logoColor=white">
  <img alt="PostgreSQL 16" src="https://img.shields.io/badge/PostgreSQL-16-4169E1?style=flat-square&logo=postgresql&logoColor=white">
</p>

<p align="center">
  <a href="https://suncrow.vercel.app">Live demo</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#why-suncrow">Why Suncrow</a> ·
  <a href="#highlights">Highlights</a> ·
  <a href="#product-map">Product map</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="#themes">Themes</a> ·
  <a href="#contribute">Contribute</a> ·
  <a href="#security">Security</a> ·
  <a href="#disclaimer">Disclaimer</a> ·
  <a href="docs/README.md">Docs</a>
</p>

<p align="center">
  <a href="README.md"><strong>English</strong></a> | <a href="README.zh-CN.md">简体中文</a>
</p>

![Suncrow operator overview](screenshots/v2/overview.png)

Suncrow is an independently maintained, open-source platform for authorized security testing. It
keeps the whole engagement loop in one place: map the attack surface, decide what to test, run
pinned tools under explicit guardrails, keep raw request/response evidence, review findings, and
manage access actions through the same scope, approval and audit model.

> [!NOTE]
> Suncrow is under active development. The AI runtime, external asset workflow, native scan plane,
> Access plane, proxy/remote-agent stack and console are implemented on `main`. Intranet/cloud
> source coverage, active-active task execution and some long-tail integrations remain active
> work. Design baselines and roadmaps are labeled separately in the
> [documentation index](docs/README.md).

> [!CAUTION]
> Suncrow is an offensive-security platform for lawful, authorized testing only. Do not use it
> against any system, account, network, cloud tenant, directory, or data without explicit
> authorization. Read [Disclaimer and prohibited use](#disclaimer) before deployment.

## The name

**Suncrow** joins *sun* and *crow*, inspired by 金乌, the solar crow of Chinese myth. The sun stands
for clarity and proof; the crow stands for watchful, adaptive operators working as a flock. The
mark carries the same idea: four birds circling one solar core.

<a id="why-suncrow"></a>

## Why Suncrow

1. **Evidence first, not screenshot theatre.** Every finding can stay bound to the assets, requests,
   responses, traffic captures and command output that produced it, with retest history and
   bilingual detailed reports.
2. **Three asset planes, one attribution model.** External, intranet and cloud assets are separate
   observation planes, linked through unified references and `owner_scope` instead of being forced
   into one flat table.
3. **A scan plane operators can actually run.** Jobs, schedules, versioned workflows, local and
   remote nodes, pinned engines, content packages, page monitors and field-level diffs share one
   durable execution model.
4. **Access actions live under the same guardrails.** WebShell and Sliver C2 actions use scope
   checks, risk levels, asynchronous approvals, an append-only action ledger, artifacts, redaction
   and audit history instead of bypassing the platform.
5. **Isolation and network control are part of the architecture.** Required Docker sandboxing,
   per-task internal networks from a dedicated IP pool, scope-aware egress, mTLS remote agents,
   TaskFS, reservations and live scope updates are not optional add-ons.
6. **Extensible without forking.** Anthropic/OpenAI-compatible provider pools, custom agents,
   skills and tools, both MCP client and read-only MCP server, signed declarative collector plugins,
   and durable asset-ingest hooks share the same control plane.
7. **Built for daily operations.** Entra ID OIDC SSO, role-based read-only viewers, per-user audit,
   approval records, risk calendar, backups and active-passive control-plane coordination sit next
   to 11 light/dark themes and six interface languages.

<a id="highlights"></a>

## Engineering highlights

Suncrow is independently evolved from the ARTEX baseline recorded in [`NOTICE`](NOTICE) and
[`docs/UPSTREAM.md`](docs/UPSTREAM.md). It is not a rebrand or theme swap: the product model,
storage, execution paths, integrations and console are developed in this tree.

| Area | Shipped in current `main` |
| --- | --- |
| **Product and UX** | Suncrow identity, logo and favicons; 11 theme presets with light/dark token sets; six locales; reorganized navigation, responsive tables, dialogs, filters and asset export workflows. |
| **Asset intelligence** | External / intranet / cloud resource planes with unified references and ownership; external six-type inventory; AD, Entra ID and internal-scan source contracts; FOFA, Hunter, App Store, ICP, ScopeSentry, traffic and agent sources; DNS/HTTP/TLS/RDAP/ASN enrichment; favicon and company-logo handling; families, quality review, health reports, CSV/JSON/XLSX exports; CISA KEV / NVD / EPSS risk calendar. |
| **Scan plane** | 13 digest-pinned engines and 25 built-in workflows; on-demand and scheduled jobs; local/remote nodes with heartbeats, drain/maintenance/revocation and upgrades; content library, signed content sources and release quality gates; web fingerprints, page monitors, field-level diffs, candidate dedup and reproducible benchmarks. |
| **Access plane** | WebShell connections and workspace; Sliver server plus adapter as isolated containers; provider, listener, payload, session and task views; asynchronous post-exploitation action ledger, approval bridge, artifacts, secret redaction and audit; AI access tools constrained by task scope and initiator permissions. |
| **Remote execution and proxy** | Docker runner, per-task worker and egress proxy; dedicated task subnet pool and cleanup; internal proxy agents with one-click enrollment; mTLS link; execution preflight, TaskFS, egress reservations, live scope updates, reachability probes and multi-hop pivot chains; Go 1.20 tunnel-only agent for Windows Server 2008 R2/2012 R2. |
| **AI and integrations** | Provider catalog, profiles, credential pools, health checks, quota-aware failover and retry policy; custom agents, skills and tools; MCP client plus a read-only MCP server with 11 asset/scan/finding tools; inbound chat bridges; human side-question workflow; ATT&CK, CWE and WSTG knowledge bases; declarative collector plugins with signed registries and revocation. |
| **Governance and operations** | Microsoft Entra ID OIDC SSO, local break-glass login, viewer role, per-user session and audit views; AES-256-GCM secret columns; target gate and pinned dialing; approval records; task archive/restore; active-passive control-plane leader lock; one-click install, update, reinstall, backup and GeoIP flows. |

## Product map

The console is organized around operator work, not backend packages.

| Navigation group | What is inside |
| --- | --- |
| **Functions** | Overview, Chat, Tasks, and Findings with evidence and reports. |
| **Assets** | Risk calendar, external/intranet/cloud assets, asset families, and companies with authorization scopes. |
| **Scan** | On-demand jobs, scheduled jobs, scan nodes, config & monitoring (content library, page monitors, collector plugins, ingest hooks), and workflows. |
| **Access** | Access plane overview, WebShell workspace and C2 server/session control. |
| **Proxy** | Proxy nodes (enrollment, execution/egress roles, reachability) and network coverage. |
| **Runtime** | Workspace, traffic capture, tool execution, LLM recording and browser. |
| **System** | Models, agents, MCP, skills, tools, interception, message center, approval records, users, system logs and settings. |

## Product tour

The screenshots below use synthetic demo data. Full-size light/dark comparisons for every theme
are included in the [theme gallery](#themes).

<p align="center">
  <img src="screenshots/v2/assets-overview.png" alt="Asset overview" width="49%">
  <img src="screenshots/v2/assets-families.png" alt="Asset families" width="49%">
</p>

![Asset family detail](screenshots/v2/asset-family-detail.png)

<details>
<summary><strong>Scan plane screenshots</strong></summary>
<br>

<p align="center">
  <img src="screenshots/v2/scan-jobs.png" alt="Scan jobs" width="49%">
  <img src="screenshots/v2/scan-nodes.png" alt="Scan nodes" width="49%">
</p>

<p align="center">
  <img src="screenshots/v2/scan-workflows.png" alt="Scan workflows" width="49%">
  <img src="screenshots/v2/scan-schedules.png" alt="Scan schedules" width="49%">
</p>

<p align="center">
  <img src="screenshots/v2/scan-fingerprints.png" alt="Web fingerprints" width="49%">
  <img src="screenshots/v2/scan-page-monitors.png" alt="Page monitors" width="49%">
</p>

</details>

<details>
<summary><strong>Findings, operations and asset sources</strong></summary>
<br>

![Findings](screenshots/v2/findings.png)

<p align="center">
  <img src="screenshots/v2/tasks.png" alt="Tasks" width="49%">
  <img src="screenshots/v2/companies.png" alt="Companies" width="49%">
</p>

<p align="center">
  <img src="screenshots/v2/fofa-sync.png" alt="FOFA asset sync" width="49%">
  <img src="screenshots/v2/fofa-preview.png" alt="FOFA preview" width="49%">
</p>

![Message center](screenshots/v2/message-center.png)

</details>

## Architecture

```text
Operators · API clients · MCP clients · chat bridges
                       │
                       ▼
        Next.js console + Go control plane
     (auth, API, SSE, approvals, orchestration, HA leader lock)
        │                 │                       │
        ▼                 ▼                       ▼
  PostgreSQL 16     Runtime and proxy       Scan plane
  assets (3 planes)  runner ──► worker +    local / remote nodes
  tasks / evidence        egress proxy     13 pinned engines
  findings / audit        │                observations / artifacts
                          ▼
                    mTLS remote agents
                    tunnel + worker + pivot
        │
        └──► Access plane: WebShell + Sliver server/adapter
```

| Component | Responsibility |
| --- | --- |
| `web/` | Next.js 16 / React 19 operator console, statically exported and embedded into the Go binary for packaged builds. |
| `cmd/suncrow`, `server/` | Go control plane: HTTP API, authentication and SSO, SSE, orchestration, approvals, background singletons and HA leader lock. |
| `db/` | PostgreSQL 16 schema, forward-only migrations, encrypted secret columns, three-plane asset stores, evidence and audit persistence. |
| `agent/`, `sandbox/`, `cmd/suncrow-runner` | Planner/worker runtime, per-task Docker worker and scope-aware egress proxy, with a dedicated task-network address pool. |
| `scan/`, `cmd/suncrow-scan-node` | Scan job/workflow scheduler, signed work leases, engine adapters, content packages, node lifecycle and artifacts. |
| `link/`, `egress/`, `agent/linkclient`, `legacy/agent` | Internal proxy enrollment, mTLS multiplexed link, TaskFS, reservations, reachability, pivot chains and the legacy tunnel-only agent. |
| `postex/`, `server/access*`, `sliver-*` | Access-plane service, WebShell transport, action ledger, approval dispatcher and Sliver server/adapter integration. |
| `traffic/`, `evidence/`, `intercept/`, `report/` | Recording/replay/rewrite proxy, evidence archive, deterministic target guardrails and finding reports. |
| `mcphttp/`, `notify/`, `scan/collector`, `scan/assetsource`, `knowledge/` | MCP client/server plumbing, notification channels, declarative collectors, external asset connectors and ATT&CK/CWE/WSTG knowledge. |

The default Compose stack publishes the console on `8787`, the recording proxy on `8788` and the
proxy-agent enrollment listener on `8443`. The runner API listens on `8789` inside the Compose
network and is not published to the host.

<a id="quick-start"></a>

## Quick start

> **Live demo:** Try the console at <https://suncrow.vercel.app>. The Vercel deployment runs in
> mock mode with synthetic data; it does not connect to a backend or contain real targets. Use the
> self-hosted installation below for a full deployment.

### One-click install

```bash
git clone https://github.com/LCUstiEcho/Suncrow.git
cd Suncrow
./install.sh
```

The script checks Docker, Compose v2 and buildx, creates `.env`, prepares the optional local scan
node, downloads the GeoIP country database, builds the images and waits for `/api/health`.

### Docker Compose

```bash
git clone https://github.com/LCUstiEcho/Suncrow.git
cd Suncrow
cp .env.example .env
```

Set at least:

```dotenv
POSTGRES_PASSWORD=replace-with-a-strong-password
SUNCROW_RUNNER_TOKEN=replace-with-openssl-rand-hex-32
```

Start the stack:

```bash
docker compose up -d --build
```

Open <http://localhost:8787>. On first visit, retrieve the one-time setup token:

```bash
docker compose logs suncrow | grep "Setup token"
```

The console binds to `0.0.0.0` by default for LAN access. Set `SUNCROW_BIND_ADDR=127.0.0.1` for a
host-only install. See [`INSTALL.md`](INSTALL.md) for Docker Desktop, rootless Podman, local build
and troubleshooting details.

## Themes

Suncrow ships 11 presets, each with light and dark token sets. Switch them from
**Preferences → Theme Preset**; the header button cycles light, dark and system. Presets change
colour, surfaces, radii and chart colours only, never routes, data or permissions. The choice is
stored in a cookie and applied before first paint.

| Theme | `theme_preset` | Character |
| --- | --- | --- |
| Suncrow Mono | `default` | Neutral black, white and grey |
| Suncrow Aurora | `suncrow-aurora` | Teal accents with a cool glow |
| Suncrow Citrus | `suncrow-citrus` | Light orange and friendly contrast |
| Suncrow Cyan | `suncrow-cyan` | Cool cyan on neutral surfaces |
| Suncrow Dawn | `suncrow-dawn` | Rose and peach over warm ivory |
| Suncrow Dusk | `suncrow-dusk` | Indigo and violet twilight |
| Suncrow Ember | `suncrow-ember` | Burnt clay and ember orange |
| Suncrow Gold | `suncrow-gold` | Warm copper and burnished gold |
| Suncrow Iris | `suncrow-iris` | Soft violet and rounded surfaces |
| Suncrow Jade | `suncrow-jade` | Tea green and pine |
| Suncrow Signal | `suncrow-signal` | High-contrast red-orange and hard edges |

<details>
<summary><strong>Open the light/dark gallery for all 11 presets</strong></summary>

<br>

**Suncrow Gold** — the palette used throughout this README

![Suncrow Gold light and dark](screenshots/v2/themes/suncrow-gold.png)

**Suncrow Aurora**

![Suncrow Aurora light and dark](screenshots/v2/themes/suncrow-aurora.png)

**Suncrow Dusk**

![Suncrow Dusk light and dark](screenshots/v2/themes/suncrow-dusk.png)

**Suncrow Jade**

![Suncrow Jade light and dark](screenshots/v2/themes/suncrow-jade.png)

**Suncrow Dawn**

![Suncrow Dawn light and dark](screenshots/v2/themes/suncrow-dawn.png)

**Suncrow Ember**

![Suncrow Ember light and dark](screenshots/v2/themes/suncrow-ember.png)

**Suncrow Iris**

![Suncrow Iris light and dark](screenshots/v2/themes/suncrow-iris.png)

**Suncrow Cyan**

![Suncrow Cyan light and dark](screenshots/v2/themes/suncrow-cyan.png)

**Suncrow Citrus**

![Suncrow Citrus light and dark](screenshots/v2/themes/suncrow-citrus.png)

**Suncrow Signal**

![Suncrow Signal light and dark](screenshots/v2/themes/suncrow-signal.png)

**Suncrow Mono**

![Suncrow Mono light and dark](screenshots/v2/themes/default.png)

</details>

## Operations

### Requirements

- Docker Engine 24+ or Docker Desktop, Compose v2 and buildx
- 4 GiB RAM plus swap recommended for the first image build
- Host ports `8787` and `8788` available by default
- An Anthropic or OpenAI-compatible key for AI exploration; it can be added after first login
- Local build: Go `1.26.12`, Node.js `22` and PostgreSQL 16

### Scripts

| Script | Purpose | Key behavior |
| --- | --- | --- |
| `./install.sh` | First install | Checks Docker and buildx, creates `.env`, prepares the optional local scan node, downloads GeoIP, builds and waits for `/api/health` |
| `./update.sh` | Upgrade while keeping data | Optional fast-forward pull, rebuilds services, recreates the scan node and verifies heartbeat and build version |
| `./reinstall.sh` | Full reset | Backs up by default, requires `RESET`, removes the stack and runtime state, then runs `install.sh` |
| `./scripts/deploy-kali.ps1` | Remote Kali deployment | Verifies tracked changes and `origin/main`, rebuilds the stack and scan node, then waits for health and heartbeat |

### Configuration

Application settings use the `SUNCROW_*` namespace.

| Variable | Purpose |
| --- | --- |
| `SUNCROW_BIND_ADDR` | Console bind address; default `0.0.0.0` |
| `SUNCROW_RUNNER_TOKEN` | Shared secret between control plane and runner |
| `POSTGRES_PASSWORD` | PostgreSQL password used by the Compose stack |
| `SUNCROW_SECRET_KEY` | Optional key for encrypted secrets; generated under `keys/` when empty |
| `SUNCROW_SANDBOX` | `required` by default; `off` is an explicit degraded mode |
| `SUNCROW_ASSET_AUTO_ENRICH` | Background DNS/HTTP completion; on by default |
| `SUNCROW_TASK_SUBNET_POOL` | Dedicated IPv4 pool for per-task internal networks; default `10.200.0.0/16` |
| `SUNCROW_CONTROL_PLANE_HA` | Enables PostgreSQL leader-lock coordination for active-passive control planes |
| `SUNCROW_NOISE_PROFILE` | Target-request pacing: `off`, `quiet`, `balanced` or `aggressive` |
| `SUNCROW_GEOIP_DB` | Optional MaxMind-compatible MMDB; otherwise DB-IP Lite is downloaded weekly |

See [`.env.example`](.env.example) for the complete list and [`docs/OPS.md`](docs/OPS.md) for
production operations.

### Docker Desktop on Windows and macOS

Docker Desktop bind mounts can defeat the agent isolation self-test. Layer the named-volume desktop
overlay:

```bash
docker compose -f docker-compose.yml -f docker-compose.desktop.yml up -d --build
```

Use the same `-f` pair for logs, updates and shutdown. Docker Engine in WSL2 has the same constraint
when the checkout lives under `/mnt/c`; move the checkout to the WSL2 filesystem. Back up `./keys`
and `./data` before migrating an existing installation. See [`INSTALL.md`](INSTALL.md) for details.

<a id="backups"></a>

### Backups and reset

```bash
./scripts/backup.sh          # PostgreSQL, ./data and ./keys
./scripts/backup.sh --with-data
./reinstall.sh               # backs up, asks for RESET, then reinstalls
```

Losing `keys/` makes encrypted secrets in the database unrecoverable.

## Develop and verify

The repository includes a local verification runner mirroring CI:

```bash
./scripts/verify.sh          # fast Go, web and script checks
./scripts/verify.sh --full   # adds race tests and the static web build
```

Manual checks:

```bash
go build ./...
go test -p 1 ./...

cd web
npm ci
npm run test:i18n
npx tsc --noEmit
npm run build:static
```

Database-backed Go tests use `SUNCROW_PG_DSN` and skip when it is unset. Docker, migration,
security and release packaging changes have additional CI jobs; see
[`.github/workflows/ci.yml`](.github/workflows/ci.yml) and [`CONTRIBUTING.md`](CONTRIBUTING.md).

<a id="contribute"></a>

## Contribute

**Suncrow is looking for maintainers and long-term contributors.** The project is intentionally
modular: most meaningful work can be owned end to end without touching the entire stack.

### Where help matters most

- **Intranet and cloud asset planes:** AD/Entra collection coverage, network scopes, identity and
  permission relationships, and snapshot reliability.
- **Scan content and engines:** new digest-pinned engine adapters, workflows, fingerprint packs,
  wordlists, quality gates and reproducible benchmarks.
- **Access plane:** WebShell and Sliver workflows, safe action templates, auditability, and
  additional provider adapters once real demand is clear.
- **Remote agents and proxy:** cross-platform reliability, Windows compatibility validation,
  reachability, egress enforcement, pivot chains and recovery tests.
- **AI runtime and integrations:** provider compatibility, MCP tools and clients, agent/skill
  authoring, knowledge packs, chat bridges and evaluation harnesses.
- **Frontend and accessibility:** theme polish, information density, large-table ergonomics,
  dialogs, keyboard navigation, mobile behavior and translations across all six locales.
- **Docs and reproducibility:** runnable examples, deployment recipes, sanitized screenshots,
  migration notes, troubleshooting and test infrastructure.

### What makes a great contribution

- Keep one logical change per pull request and explain the problem, behavior change and checks.
- Add or update tests when behavior changes; isolate migrations, concurrency and security changes.
- Update documentation and every supported locale for user-facing copy.
- Prefer small, reviewable improvements. For larger work, open an issue or draft PR first so the
  design can be discussed before implementation.
- Never include credentials, customer data, private target data or generated build artifacts.

Read [`CONTRIBUTING.md`](CONTRIBUTING.md) or [`CONTRIBUTING.zh-CN.md`](CONTRIBUTING.zh-CN.md) for
development setup, verification commands and review expectations. Report vulnerabilities privately
according to [`SECURITY.md`](SECURITY.md).

## Documentation

Start at the [documentation index](docs/README.md) (also available in
[简体中文](docs/README.zh-CN.md)), which separates shipped guides from design baselines and
roadmaps.

- [Installation and troubleshooting](INSTALL.md)
- [Operations guide](docs/OPS.md)
- [Architecture notes](docs/ARCHITECTURE.md)
- [AI execution guardrails](docs/ai-guardrails.zh-CN.md)
- [Asset resource planes design](docs/asset-resource-planes-design.zh-CN.md)
- [Declarative collector plugins](docs/collection-plugins.zh-CN.md)
- [Read-only MCP server](docs/mcp-server.zh-CN.md)
- [Internal proxy and remote agent status](docs/remote-agent-status.md)
- [Access plane design v2](docs/c2-webshell-design-v2.zh-CN.md)
- [Scan plane roadmap](docs/scan-plane-roadmap.zh-CN.md)
- [Contributing guide](CONTRIBUTING.md)
- [Security policy](SECURITY.md)
- [Changelog](CHANGELOG.md)
- [Project provenance](docs/UPSTREAM.md)

## Project layout

```text
cmd/                 Control plane, runner, scan node, egress proxy and helper binaries
agent/               Planner, workers, tool catalog, MCP and remote-agent client
assetplane/          Intranet/cloud asset collectors and normalized models
postex/              Access-plane ledger, approvals, artifacts, WebShell and Sliver adapter
scan/                Scan contracts, engines, workflows, sources, content and ingest
server/              HTTP API, orchestration, auth/SSO, approvals and SSE
db/                  PostgreSQL schema, migrations and stores
traffic/             Recording/replay/rewrite proxy and traffic archive
sandbox/             Docker isolation and scope-aware egress enforcement
web/                 Next.js operator console
docs/                Guides, designs, roadmaps and reference material
screenshots/         Demo screenshots and theme comparisons
skills/              Built-in agent skills
```

<a id="security"></a>

## Security

- Use Suncrow only against systems you own or are explicitly authorized to test.
- Keep the console private; do not expose it directly to the public internet.
- Treat setup tokens, `SUNCROW_RUNNER_TOKEN`, database passwords, operator bundles and model keys
  as secrets.
- Keep the Docker sandbox and egress policy enabled for untrusted targets.
- Review findings, captured evidence and approval requests before reporting or acting on them.
- Report vulnerabilities privately as described in [`SECURITY.md`](SECURITY.md).

This list is a deployment and reporting summary. The full legal, operational, and prohibited-use
boundaries are described in [Disclaimer and prohibited use](#disclaimer).

## License and attribution

Suncrow is released under the **GNU Affero General Public License v3.0 (AGPL-3.0)**. See
[`LICENSE`](LICENSE). Copyright attribution and the exact upstream baseline are recorded in
[`NOTICE`](NOTICE). Suncrow is independently maintained and is not endorsed by or affiliated with
the upstream maintainers.

<a id="disclaimer"></a>

## Disclaimer and prohibited use

> [!CAUTION]
> **Suncrow is an offensive-security platform intended only for lawful, authorized security
> testing.** Possession of the software, documentation, API keys, scan results, or credentials
> does not grant permission to access, scan, or test any third-party system, account, network,
> application, cloud tenant, directory, or data. If you do not own the target or do not have
> explicit, documented authorization, do not use Suncrow against it.

### Authorized use and user responsibility

- Use Suncrow only on systems you own or are explicitly authorized to test. Obtain written
  authorization before testing where required, and strictly observe the agreed scope, time window,
  testing methods, rate limits, data-handling rules, rules of engagement, and disclosure terms.
- You are solely responsible for determining whether your deployment and actions are lawful in
  every relevant jurisdiction and comply with applicable laws, regulations, contracts, terms of
  service, industry rules, and internal policies.
- You are responsible for verifying every target, scope rule, approval, credential, asset source,
  AI-generated action, and output before execution or disclosure. Keep human review and recorded
  approvals for consequential actions.
- The project maintainers do not verify your authorization and cannot grant permission to test
  any target on your behalf.

### No warranty

- Suncrow is provided **"AS IS" and "AS AVAILABLE"**, without warranties of any kind, whether
  express, implied, statutory, or otherwise, including warranties of title, merchantability,
  fitness for a particular purpose, non-infringement, accuracy, completeness, availability,
  security, compatibility, or uninterrupted and error-free operation.
- No guarantee is made that Suncrow will detect every vulnerability, asset, misconfiguration,
  permission issue, relationship, or exposure, or that its results, fingerprints, reports, risk
  scores, AI suggestions, or third-party data are accurate, current, complete, or free of false
  positives and false negatives.
- Scanning and exploitation may cause service degradation, rate limiting, account lockouts, data
  modification or loss, unexpected third-party effects, or legal and contractual consequences.
  Test carefully in controlled environments, back up important data, start with conservative
  settings, and monitor the target and your own deployment.
- Some features depend on third-party engines, templates, wordlists, data feeds, AI providers,
  APIs, and services. Their availability, behavior, terms, licenses, and accuracy are outside the
  project's control.

### Limitation of liability

- To the maximum extent permitted by applicable law, the authors, maintainers, contributors,
  copyright holders, and distributors of Suncrow are not liable for any direct, indirect,
  incidental, special, consequential, exemplary, or punitive damages, or for any loss of profits,
  revenue, data, goodwill, business, or opportunity, arising from or related to the use, misuse,
  inability to use, performance, or reliance on Suncrow, its outputs, or third-party components.
- This includes, without limitation, claims arising from unauthorized or unlawful testing,
  unauthorized access, data disclosure or loss, service interruption, system damage, regulatory
  penalties, third-party claims, or decisions made based on automated results or AI output.
- Nothing in this disclaimer excludes or limits liability that cannot be excluded or limited under
  applicable law.

### Prohibited use

The following activities are **strictly prohibited** and are not supported or endorsed by the
project:

- Unauthorized scanning, probing, enumeration, fuzzing, exploitation, credential attacks,
  password cracking, session hijacking, privilege escalation, lateral movement, persistence,
  defense evasion, data access, exfiltration, alteration, deletion, or disruption against any
  system, network, application, device, account, cloud tenant, identity directory, or data.
- Exceeding an authorized scope, time window, testing method, rate limit, or rules of engagement;
  hiding, forging, or destroying audit logs and evidence; impersonating another person or entity;
  or using Suncrow to conceal unauthorized activity.
- Deploying access agents, proxy nodes, WebShells, C2 sessions, or other persistence mechanisms on
  systems outside the authorized scope.
- Creating, distributing, or operating malware, ransomware, botnets, phishing, spam,
  denial-of-service attacks, cryptomining, traffic interception, or any other activity that
  endangers public safety, national security, public interests, or the lawful rights of others.
- Attacking critical information infrastructure, government, financial, healthcare, energy,
  transportation, telecommunications, or other high-impact systems without full legal and written
  authorization.
- Violating privacy, data-protection, trade-secret, confidentiality, export-control, or other
  applicable laws; processing personal data, sensitive data, or state secrets without lawful
  authority; or infringing any party's intellectual property or contractual rights.
- Removing, hiding, or altering copyright, license, attribution, or `NOTICE` notices; misusing
  Suncrow's or third parties' names, logos, or trademarks; falsely claiming affiliation,
  sponsorship, or endorsement; or redistributing Suncrow in violation of `LICENSE` or third-party
  licenses.
- Using third-party APIs, data sources, models, or services—including FOFA, Hunter, App Store,
  ICP, ScopeSentry, LLM providers, GeoIP, and vulnerability data feeds—without valid
  authorization, without complying with their terms, or in a way that bypasses quotas, billing,
  access controls, or rate limits.
- Treating automated findings, screenshots, AI output, or reports as sole proof for attribution,
  accusations, legal action, or disclosure without independent human verification.
- Any other illegal, unauthorized, deceptive, or harmful purpose.

### Third-party services, content, and trademarks

- Optional integrations and bundled or downloaded content remain subject to their own licenses,
  terms of service, acceptable-use policies, and privacy policies. You are responsible for
  reviewing those terms before connecting accounts, uploading data, or using the integration.
- Suncrow is independently maintained and is not affiliated with, sponsored by, or endorsed by the
  upstream project, integration providers, tool authors, or trademark owners. All third-party
  names, logos, and brands belong to their respective owners.
- Third-party scans, templates, fingerprints, wordlists, skills, content packages, and imports
  may be incomplete, outdated, or subject to additional restrictions. Validate rights, licenses,
  and safety before use or redistribution.

### AI, automation, and sensitive data

- AI features can make mistakes, follow unintended paths, disclose data to configured providers,
  consume credits, or take unsafe actions. Do not grant access or autonomy beyond what you can
  monitor and justify. Review prompts, provider settings, tool permissions, approvals, and logs.
- Never submit real credentials, API keys, customer data, target secrets, or unredacted evidence
  to public issues, pull requests, screenshots, shared logs, or external services without lawful
  authorization and appropriate safeguards.
- Protect your deployment: keep it off the public internet, restrict access, use least privilege,
  rotate secrets and keys, maintain backups, and review security advisories in
  [`SECURITY.md`](SECURITY.md).

### License relationship and legal notice

- This disclaimer describes operational and legal boundaries for using the project; it does not
  replace or modify the **GNU Affero General Public License v3.0 (AGPL-3.0)** or any third-party
  license. If there is a conflict between this document and an applicable license or mandatory
  law, the license and applicable law control.
- Nothing in this document is legal advice. Consult qualified legal counsel for your jurisdiction,
  authorization, data handling, and compliance obligations before deploying or using Suncrow.
