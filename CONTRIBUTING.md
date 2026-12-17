# Contributing to Suncrow

Suncrow is an independent, actively developed security platform. We welcome focused bug reports,
documentation fixes, tests, translations, design improvements and implementation changes from
maintainers and first-time contributors alike.

If you are unsure where to start, read [Where help matters most](#where-help-matters-most), then
open an issue or draft pull request to discuss the scope. Small, well-tested improvements do not
need a prior design discussion.

Do not report security vulnerabilities in a public issue. Follow
[SECURITY.md](SECURITY.md#reporting-a-vulnerability) instead.

## Where help matters most

- **Intranet and cloud asset planes:** AD/Entra collection coverage, network scopes, identity and
  permission relationships, snapshot reliability and the unified asset reference layer.
- **Scan content and engines:** digest-pinned engine adapters, versioned workflows, fingerprint
  packs, wordlists, release quality gates and reproducible benchmarks.
- **Access plane:** WebShell and Sliver workflows, safe action templates, approval semantics,
  artifact handling, auditability and provider adapters with a concrete use case.
- **Remote agents and proxy:** Windows compatibility validation, cross-platform reliability,
  reachability probes, egress enforcement, pivot chains, scope updates and recovery tests.
- **AI runtime and integrations:** provider compatibility, provider pools and failover, MCP tools
  and clients, custom agents/skills, knowledge packs, chat bridges and evaluation harnesses.
- **Frontend and accessibility:** theme definitions, information density, large-table ergonomics,
  dialogs, keyboard navigation, responsive behavior and all six UI locales.
- **Documentation and reproducibility:** runnable examples, deployment recipes, sanitized
  screenshots, migration notes, troubleshooting and test infrastructure.

Good first contributions include adding a regression test, documenting a non-obvious failure mode,
fixing a translation, improving a workflow description, adding a test fixture or simplifying a
small UI interaction.

## Project map

| Area | Main paths |
| --- | --- |
| Control plane and HTTP API | `cmd/suncrow/`, `server/` |
| Database and migrations | `db/`, `db/migrations/` |
| AI planner/worker runtime and tools | `agent/`, `skills/` |
| Assets and resource planes | `db/`, `server/`, `assetplane/`, `scan/assetsource/` |
| Scan plane and content | `scan/`, `cmd/suncrow-scan-node/`, `db/scan_*` |
| Traffic capture, replay and interception | `traffic/`, `evidence/`, `intercept/` |
| Access plane | `postex/`, `server/access*`, `web/src/app/(main)/access/` |
| Docker runtime and internal proxy | `sandbox/`, `link/`, `egress/`, `agent/linkclient/`, `cmd/suncrow-runner/` |
| Operator console | `web/` |
| Documentation and screenshots | `docs/`, `screenshots/`, `README*.md` |

For the code-level architecture, start with [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) and the
[documentation index](docs/README.md).

## Issues and bug reports

- Describe one problem or proposal per issue.
- Include the Suncrow version or commit, deployment method, what you ran and what you expected.
- Remove setup tokens, passwords, API keys, target data and other sensitive material.
- For UI problems, include a sanitized screenshot and browser version when useful.
- For installation issues, follow the template in `.github/ISSUE_TEMPLATE/installation.yml`.

## Pull requests

- Keep one logical change per pull request. Split storage, API, UI and security changes when they
  can be reviewed independently.
- State the problem, the behavior change, operator impact and the checks you ran.
- Add or update tests when behavior changes. Keep migrations, concurrency changes and
  security-sensitive code isolated and easy to audit.
- Update documentation and every supported locale when changing user-facing text. The UI locales
  are English, 简体中文, Français, Português, Türkçe and Tiếng Việt.
- Do not include credentials, customer data, private target data or generated build artifacts.
- Prefer a focused PR. The repository template asks for roughly 2,500 changed lines and 15 files
  or less, or a clear low-risk exception such as documentation, localization, generated code or
  test fixtures. Split larger changes by subsystem.

### Database migrations

- Published migrations are immutable: fix forward with a new numbered migration.
- Test upgrade behavior as well as a fresh schema build.
- Keep destructive changes explicit and document any operational risk in the pull request.
- Encrypt secrets through the existing secret-column path; never store plaintext keys or tokens.

### Security-sensitive code

Security behavior should fail closed. Target gates, scope checks, approvals, SSRF guards, secret
redaction and audit events need tests that cover both allowed and denied paths. Do not disable a
guardrail merely to make a test pass.

## Development setup

Required tools for a full local build:

- Go `1.26.12` (the minimum is declared in `go.mod`)
- Node.js `22`
- PostgreSQL 16 for database-backed tests
- Docker with Compose v2 for container and sandbox checks
- Go `1.20.14` only when working on the separate `legacy/agent` module

Install web dependencies once:

```bash
cd web
npm ci
```

Run the API and console in development mode using the existing `./dev.sh` workflow or the
individual Go and Next.js commands. Docker Compose remains the supported end-to-end deployment
path; see [`INSTALL.md`](INSTALL.md).

## Verification

Use the checks that match the area you changed. The fastest way to run the standard suite is:

```bash
./scripts/verify.sh          # Go, web, shell and Python checks
./scripts/verify.sh --full   # adds race tests and the static web build
./scripts/verify.sh --security  # runs govulncheck when installed
```

### Go and database checks

```bash
gofmt -l $(git ls-files '*.go' | grep -v '^legacy/')
go build ./...
go vet ./...
go test -p 1 ./...
```

Database-backed tests require `SUNCROW_PG_DSN`; without it they skip themselves. Run packages
serially with `-p 1` because the suite shares a PostgreSQL test instance. Race runs use the
package list in `.github/workflows/ci.yml`.

The compatibility agent is a separate Go module:

```bash
cd legacy/agent
go build ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
go test ./...
```

### Web and UI checks

```bash
cd web
npm run test:i18n
npm run test:navigation
npm run test:reducers
npx tsc --noEmit
npx biome check <changed-files>
npm run build:static
```

For visual changes, verify both light and dark modes and more than one theme preset. Check the
compact sidebar, tables with long values, dialogs and the affected locale.

### Docker and deployment checks

After changing Compose files or Dockerfiles:

```bash
docker compose config
```

and run at least one clean build plus `/api/health` and the relevant smoke check. When refreshing
an image pin, inspect the top-level index digest with
`docker buildx imagetools inspect <image>:<tag>`, confirm the supported architectures and record
the old and new digests in the pull request.

### Documentation checks

- Verify relative links, image paths and anchors.
- Keep English and Chinese README sections aligned when behavior changes.
- Label design baselines and roadmaps as such; do not present planned work as shipped behavior.
- Use sanitized screenshots or synthetic demo data only.

## Provider and extension policy

Any OpenAI- or Anthropic-compatible endpoint should work through a model profile. Provider
convenience belongs in a neutral preset, documentation recipe or profile import, not in a vendor
logo, promotional code, hard-coded endpoint or vendor-specific environment variable.

Collection plugins are declarative manifests, not arbitrary executable code. They must use the
declared HTTP JSON action, egress allowlist, rate and response limits, field mapping and secret
reference model. Do not add a path that runs unsigned or unreviewed code.

## License and attribution

By contributing, you agree that your contribution is licensed under AGPL-3.0. Preserve
[`LICENSE`](LICENSE), [`NOTICE`](NOTICE), [`docs/UPSTREAM.md`](docs/UPSTREAM.md) and existing
copyright headers. Do not reintroduce upstream branding, module paths, service names or account
defaults; follow the maintenance policy in `docs/UPSTREAM.md`.
