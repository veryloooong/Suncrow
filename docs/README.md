# Suncrow documentation

> Documentation index / 文档导航. Start here to find the right document without confusing shipped
> behavior with design proposals.
>
> English (this page) · [简体中文](README.zh-CN.md)

The project is bilingual: [`README.md`](../README.md) is the English product overview and
[`README.zh-CN.md`](../README.zh-CN.md) is the Chinese overview. Most deep design notes are written
in Chinese.

## Status labels

| Label | Meaning |
| --- | --- |
| **Guide** | How to use, deploy or operate a capability that is present in the repository. |
| **Reference** | Inventory, contract or comparison; check the baseline date in the document. |
| **Design / Roadmap** | Architecture context or planned work. It may describe future behavior and is not a shipped-feature promise. |
| **Historical / Research** | Superseded background, evaluation or research that is kept for traceability. |

## Start here

| Document | What it covers | Status |
| --- | --- | --- |
| [`README.md`](../README.md) · [`README.zh-CN.md`](../README.zh-CN.md) | Product overview, engineering highlights, quick start and contributor entry points. | Guide |
| [`INSTALL.md`](../INSTALL.md) | Docker, Compose, local build, platform caveats and troubleshooting. | Guide |
| [`OPS.md`](OPS.md) | Operations, backup/key handling, Access plane / Sliver services and production notes. | Guide |
| [`local-systemd-deployment.md`](local-systemd-deployment.md) | Running Suncrow as a local systemd service. | Guide |
| [`CONTRIBUTING.md`](../CONTRIBUTING.md) · [`CONTRIBUTING.zh-CN.md`](../CONTRIBUTING.zh-CN.md) | Where to contribute, local development, verification and review expectations. | Guide |
| [`SECURITY.md`](../SECURITY.md) | Supported security model and private vulnerability reporting. | Guide |
| [`CHANGELOG.md`](../CHANGELOG.md) | Grouped changes since the initial Suncrow import. | Reference |
| [`UPSTREAM.md`](UPSTREAM.md) · [`NOTICE`](../NOTICE) | Independent-maintenance policy, upstream baseline and attribution. | Reference |

## Architecture and security

| Document | What it covers | Status |
| --- | --- | --- |
| [`ARCHITECTURE.md`](ARCHITECTURE.md) | Code-level map: asset/exploration graphs, package ownership, execution flow and trust boundaries. | Reference |
| [`ai-guardrails.zh-CN.md`](ai-guardrails.zh-CN.md) | Deterministic AI guardrails, rule precedence, target gates, approvals and hardening baseline. | Guide / Reference |
| [`managed-execution-scope-and-audit.md`](managed-execution-scope-and-audit.md) | Managed execution, scope enforcement and access audit design. | Reference |
| [`SANDBOX.md`](SANDBOX.md) | Docker worker/runner/egress separation, isolation limits and task-network pool behavior. | Guide |
| [`vulnerability-traffic-evidence.md`](vulnerability-traffic-evidence.md) | How findings stay bound to multi-request traffic evidence and archives. | Reference |
| [`task-archive-storage.md`](task-archive-storage.md) | Task archive/restore storage model and lifecycle. | Reference |
| [`operator-advisory-review.md`](operator-advisory-review.md) | Review checklist for published vulnerability advisories. | Reference |
| [`pentest-graph-evolution.zh-CN.md`](pentest-graph-evolution.zh-CN.md) | Proposal for temporal world models, proof and path projection. | Design / Roadmap |

## Assets

| Document | What it covers | Status |
| --- | --- | --- |
| [`asset-resource-planes-design.zh-CN.md`](asset-resource-planes-design.zh-CN.md) | External / intranet / cloud resource planes, object model, ownership and page design. | Design / Implementation notes |
| [`asset-ingest-pipeline-design.zh-CN.md`](asset-ingest-pipeline-design.zh-CN.md) | Unified external / intranet / cloud ingest contract, identity normalization, idempotency, snapshots and phased rollout. | Design / Roadmap |
| [`collection-plugins.zh-CN.md`](collection-plugins.zh-CN.md) | Declarative HTTP JSON collector manifests, Ed25519 signatures, registries, quarantine and revocation. | Guide |
| [`asset-ingest-hooks.zh-CN.md`](asset-ingest-hooks.zh-CN.md) | Durable outbox delivery, HMAC signing, filters, SSRF guards and retry semantics. | Guide |
| [`scan-content-sources.zh-CN.md`](scan-content-sources.zh-CN.md) | Signed scan-content sources, update flow and verification rules. | Guide |
| [`scan-vs-scopesentry.zh-CN.md`](scan-vs-scopesentry.zh-CN.md) | Capability comparison against ScopeSentry and the reasoning behind Suncrow's model. | Research |
| [`scan-p0-design.zh-CN.md`](scan-p0-design.zh-CN.md) | Design background for takeover, passive URLs, secrets and service fingerprinting. | Design |

## Scan plane

| Document | What it covers | Status |
| --- | --- | --- |
| [`scan-plane-roadmap.zh-CN.md`](scan-plane-roadmap.zh-CN.md) | Native scan-plane architecture, milestones, current status and remaining work. | Roadmap / Reference |
| [`tool-inventory.zh-CN.md`](tool-inventory.zh-CN.md) | Agent tools, execution layers, pinned scan engines, workflows and image differences. | Reference |
| [`scan-content-quality.zh-CN.md`](scan-content-quality.zh-CN.md) | Release gates for bundled fingerprints and wordlists, including reproducible metrics. | Guide |
| [`scan-content-sources.zh-CN.md`](scan-content-sources.zh-CN.md) | Verified content-source lifecycle and publishing. | Guide |
| [`scan-benchmark.zh-CN.md`](scan-benchmark.zh-CN.md) | Reproducible scan-node throughput and scale benchmarks. | Guide |
| [`scanner-user-agent.md`](scanner-user-agent.md) | Scanner User-Agent conventions and attribution behavior. | Reference |

## Access, proxy and remote execution

| Document | What it covers | Status |
| --- | --- | --- |
| [`remote-agent-status.md`](remote-agent-status.md) | Implemented internal-proxy / remote-agent slice, verification state and remaining boundaries. | Status / Guide |
| [`remote-agent.md`](remote-agent.md) | Full remote-agent protocol, data model, security model and delivery contract. | Design / Reference |
| [`c2-webshell-design-v2.zh-CN.md`](c2-webshell-design-v2.zh-CN.md) | Access plane v2: WebShell and Sliver-only scope, action ledger, approvals, evidence and risk model. | Design / Implementation notes |
| [`OPS.md`](OPS.md) | Runtime topology for Sliver server/adapter and operator credential handling. | Guide |
| [`c2-webshell-design-v1.zh-CN.md`](c2-webshell-design-v1.zh-CN.md) | Earlier Access-plane design, kept for design history. | Historical / Design |
| [`c2-webshell-design.zh-CN.md`](c2-webshell-design.zh-CN.md) | Long-form research and combined WebShell/C2 design notes. | Research / Design |

## Traffic capture and interception

| Document | What it covers | Status |
| --- | --- | --- |
| [`traffic-har.md`](traffic-har.md) | HAR 1.2 import and export behavior. | Guide |
| [`traffic-rewrite-rules.md`](traffic-rewrite-rules.md) | Capture-proxy request/response rewrite rules. | Guide |
| [`traffic-tamper-hooks.md`](traffic-tamper-hooks.md) | Constrained Go tampering hooks, API and trace model. | Guide |
| [`traffic-socks5.md`](traffic-socks5.md) | Opt-in SOCKS5 inbound proxy and raw TCP recording. | Guide |
| [`traffic-socks5-udp.md`](traffic-socks5-udp.md) | Opt-in SOCKS5 UDP ASSOCIATE and raw UDP recording. | Guide |
| [`traffic-transparent.md`](traffic-transparent.md) | Opt-in Linux transparent TCP capture. | Guide |

## AI, knowledge and integrations

| Document | What it covers | Status |
| --- | --- | --- |
| [`llm-providers.md`](llm-providers.md) · [`llm-providers.zh-CN.md`](llm-providers.zh-CN.md) | Provider profiles, connection checks, credential pools and quota behavior. | Guide |
| [`mcp-server.zh-CN.md`](mcp-server.zh-CN.md) | Read-only MCP Streamable HTTP endpoint, 11 tools, redaction and audit semantics. | Guide |
| [`chat-bridge.md`](chat-bridge.md) | Inbound chat-bot bridge architecture and operator workflow. | Guide |
| [`../sidequestion/README.md`](../sidequestion/README.md) | Asking a human mid-run without aborting or corrupting the active intent. | Guide |
| [`../knowledge/README.md`](../knowledge/README.md) | Bundled ATT&CK, CWE and WSTG knowledge sources and licenses. | Reference |
| [`context-telemetry.md`](context-telemetry.md) | LLM context-size telemetry and budgeting phase notes. | Reference |
| [`rsi-lessons.md`](rsi-lessons.md) | Shadow-mode lesson extraction and safeguards. | Design / Research |
| [`ghidra.md`](ghidra.md) | Ghidra sidecar integration and static-analysis tools. | Guide |

## Interface, identity and operations

| Document | What it covers | Status |
| --- | --- | --- |
| [`branding.md`](branding.md) · [`branding.zh-CN.md`](branding.zh-CN.md) | Suncrow mark, favicon requirements and theme-preset architecture. | Guide |
| [`theme-audit.zh-CN.md`](theme-audit.zh-CN.md) | Audit of the 11 presets, runtime theme gaps, accessibility risks and the phased optimization plan. | Design / Roadmap |
| [`user-management.zh-CN.md`](user-management.zh-CN.md) | Users, roles, sessions, audit, OIDC identity binding and security rules. | Design / Reference |
| [`browser-navigation.md`](browser-navigation.md) | Browser-navigation rules for local development and embedded/static builds. | Reference |
| [`install-video-script.md`](install-video-script.md) | Walkthrough script for install/demo recordings. | Reference |
| [`operator-advisory-review.md`](operator-advisory-review.md) | Operator review process for external vulnerability advisories. | Reference |

## Historical and exploratory material

| Document | What it covers | Status |
| --- | --- | --- |
| [`bubblewrap-backend-plan.md`](bubblewrap-backend-plan.md) | Bubblewrap execution-backend plan; superseded by the Docker sandbox. | Historical |
| [`sandbox-runtime-evaluation.md`](sandbox-runtime-evaluation.md) | Sandbox runtime comparison and decision rationale. | Historical / Research |
| [`ai-pr-review-technology.md`](ai-pr-review-technology.md) | REA analysis and proposed AI PR-review integration. | Proposal |
| [`artex-benchmark-evaluation.zh-CN.md`](artex-benchmark-evaluation.zh-CN.md) | Commit-level evaluation of RuoJi6/ARTEX, BaaRai/ARTEX and jiwoochris/artex-global for ideas Suncrow can adopt. | Research |

## Component READMEs

| Path | Scope |
| --- | --- |
| [`egress-guard/README.md`](../egress-guard/README.md) | Scope-aware egress guard behavior and tests. |
| [`hardening/README.md`](../hardening/README.md) | Security-hardening rules and assets. |
| [`scripts/benchmark/README.md`](../scripts/benchmark/README.md) | Scan benchmark harness. |
| [`scripts/sql/README.md`](../scripts/sql/README.md) | Online SQL index migration and rollback scripts. |
| [`scripts/submission_review/README.md`](../scripts/submission_review/README.md) | Submission-review helper workflow. |
| [`web/src/i18n/README.md`](../web/src/i18n/README.md) | Adding and validating UI translations. |
| [`web/public/icons/providers/README.md`](../web/public/icons/providers/README.md) | Provider icon provenance and licensing. |

## Adding or changing documentation

- Put shipped behavior, design baselines and future proposals in clearly labeled sections.
- Keep commands executable from the repository root unless a different working directory is stated.
- Link relative paths, not absolute local paths, and verify images and anchors.
- Update both README languages and every UI locale when user-facing behavior changes.
- Never paste setup tokens, credentials, customer data or unsanitized target screenshots.
