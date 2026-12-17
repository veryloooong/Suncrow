# Suncrow operations

## Access Plane / Sliver server and adapter

The default Compose stack starts Sliver as two separate support containers next
to the panel, so Sliver's GPL code, server data and operator credentials never
enter the `suncrow` container:

- `sliver-server` runs the pinned Sliver Server release in its own container
  with the persistent `sliver-server-data` volume. Its gRPC port 31337 is
  reachable only on the internal Compose network; no host port is published.
- `sliver-adapter` links the Sliver client libraries and exposes only the Unix
  socket on the shared `sliver-adapter-run` volume. The panel sends credentials
  to the adapter per request over that socket; the adapter never persists or
  logs them.

```bash
docker compose up -d --build
```

The install, update and Kali deploy scripts also build and start both
containers by default. A deployment that only uses external Sliver servers can
start `postgres`, `suncrow-runner`, `sliver-adapter` and `suncrow` without
`sliver-server`; the missing bootstrap bundle simply disables automatic
provider registration.

- On first start, `sliver-server` generates one operator profile named
  `suncrow-default`, keeps it in `sliver-server-data`, and copies it to
  `/run/suncrow-bootstrap/default-provider.json` in the `sliver-bootstrap`
  volume. The file is root-only (`0600`), mounted read-only into the panel, and
  is never returned by an API.
- The panel's singleton bootstrap reads that file and creates one provider
  named `Local Sliver` (`grpc+tls://sliver-server:31337`, `tls_mode=verify`)
  for the first company by ID. Set `SUNCROW_C2_DEFAULT_COMPANY_ID` to target a
  specific company, or `SUNCROW_C2_DEFAULT_PROVIDER_NAME` to rename it. If no
  company exists yet, the panel retries every 5 seconds and registers the
  provider after the first company is created.
- Automatic registration is create-only and idempotent: a provider that was
  edited, disabled or already existed with the same name is left untouched.
  Provider changes still require `SystemAdmin` and follow the existing
  degrade-on-trust-change rules.
- `SUNCROW_C2_DEFAULT_PROVIDER_ENDPOINT` overrides the endpoint derived from
  the operator bundle. For Compose deployments, omit the `sliver-server`
  service to disable automatic registration; native runs treat an unset/empty
  `SUNCROW_C2_DEFAULT_PROVIDER_FILE` as disabled.
- The default local server belongs to one company. Other companies still need
  separate Sliver Server instances and providers; one adapter process serves
  every provider on the host.

### TLS trust model

Sliver's generated server certificate is issued by the operator bundle CA with
`SAN DNS:multiplayer`, not the deployment hostname. The adapter therefore
validates the server certificate chain against the CA in the operator bundle
and does not match the endpoint hostname, matching Sliver's official client
trust model. `tls_mode=pinned` keeps the CA chain check and additionally
requires the leaf certificate's SHA-256 fingerprint to match. Neither mode
allows disabling verification.

### External Sliver servers

External Sliver servers are still supported through the C2 Server dialog. For
an external instance, provision a dedicated operator profile and paste its
`certificate`, `private_key`, `ca_certificate` and `token` into the provider
form; the bundle is encrypted with the panel secret key and is never returned
by list/get APIs.

```bash
sliver-server operator \
  --name suncrow-prod \
  --lhost sliver.example.internal \
  --lport 31337 \
  --permissions all \
  --output file \
  --save /secure/suncrow-operator.cfg
```

- A provider endpoint is the Sliver gRPC address reachable from the adapter,
  not from the browser. Do not publish the adapter socket or the Sliver gRPC
  port to the public network. The adapter dialer ignores HTTP proxy
  environment variables.
- `Test` is a read-only health check and remains available while C2 is off.
  `Sync`, Listener/Payload writes and target actions require `c2.enabled=true`.
  Sync imports sessions and refreshes the Listener snapshot from `GetJobs`.
  `listener_error` in the sync summary does not block session sync and does not
  overwrite existing Listener state.
- Listeners are managed through the C2 Listeners tab or C2 control APIs:
  `Start*Listener` creates `mtls`/`http`/`https`/`dns`/`wg` jobs, `GetJobs`
  refreshes `online`/`stale` state, and `KillJob` marks a Listener `stopped`.
  HTTP/HTTPS enforce OTP by default (`disable_otp=true` explicitly disables it);
  do not claim DNS OTP enforcement because Sliver's DNS listener behavior is not
  reliable for that guarantee. Starting a Listener requires a healthy Provider.
  **Stopping a Listener only stops the job; it does not kill existing implants
  or sessions.** C2 has no Close action; target termination is the approved
  `kill_implant` action.
- Generated Payloads live under the panel data directory, `data/c2-payloads`
  (`/app/data/c2-payloads` in the default Compose mount). The store creates
  directories with `0700` and files with `0600`, writes by content-addressed
  SHA-256, and enforces a 32 MiB per-payload ceiling. Generation runs Sliver's
  compilation and can take several minutes (the panel-to-adapter call allows
  about 10 minutes). Back up `data/c2-payloads` and the `c2_payloads` metadata
  table as one recovery point; never mount this directory into a workspace or
  agent-readable path, and never expose `StorageURI` or payload bytes through
  APIs, Agent tools, SSE, logs, or audit.
- Download returns an attachment with `nosniff` and records metadata-only audit.
  Deleting a Payload deletes its Sliver build (NotFound is treated as already
  deleted), soft-deletes the catalog row, and unlinks the blob only after the
  last live `storage_uri` reference is gone. There is no automatic orphan-blob
  GC: monitor `data/c2-payloads/blobs` and clean unreferenced blobs during a
  maintenance window. Already staged artifacts, action rows, approvals, and
  audit history are not deleted with the payload.
- C2 control permissions: Listener list/start and Payload list/detail/generate/
  download require `C2Operate`; Listener stop and Payload delete require
  `SystemAdmin` (AI calls also require `C2Operate`). In the built-in roles only
  `admin` currently holds `C2Operate`. AI staging (`access_c2_payload_stage`)
  copies the Payload into the session artifact store and submits an `upload`
  action through L4 approval and the Action Ledger; `access_upload` itself is
  not bound by default.
- When `c2.enabled=false`, Listener/Payload writes and Payload downloads return
  409 and Sync is blocked; `Test` remains read-only when the Provider is not
  disabled. Turning C2 off does not stop Listeners or kill implants. A degraded
  Provider rejects new Listener/Payload creation but still allows cleanup
  (Stop/Delete) when Sliver remains reachable.
- `sliver-server-data` and `sliver-bootstrap` contain operator credentials and
  Sliver runtime state. Back them up only to protected storage and never mount
  them into agent-accessible paths. Deleting `sliver-server-data` creates a new
  CA/operator bundle, so treat it as replacing the server and update or replace
  the old provider credential.
- Rotate the operator token and mTLS bundle together: create a replacement
  operator profile, update the provider credential in the UI, run `Test` and
  `Sync`, then remove the old Sliver operator. Provider create/update, Test and
  Sync events are recorded in `audit_events`; the token, private key and CA are
  not logged.
- WebShell is panel-direct in this release. The `task_egress` schema fields are
  reserved for a later release and are not exposed in the UI; execution through
  that transport is rejected.
- Expired Access artifacts are marked deleted by the hourly GC task and their
  blob is unlinked only after the last live hash reference disappears. Action
  rows and audit history remain readable.

## 1. Startup

Docker (recommended):

```bash
cp .env.example .env          # set POSTGRES_PASSWORD; optionally an LLM key
docker compose up -d --build
docker compose logs suncrow | grep "Setup token"
```

Open `http://localhost:8787`. The first visit to `/setup` asks for the one-time setup
token printed at startup (`[auth] no admin password is set. Setup token for the /setup
page: ...` in `server/auth.go`).

From source (no embedded UI):

```bash
go run ./cmd/suncrow                       # backend only, 127.0.0.1:8787
cd web && npm run dev                    # UI on :5173, /api proxied to the backend
# or: ./dev.sh                           # both, plus the traffic proxy on :8788
```

The process prints one `[config] snapshot {...}` line at startup. It is the authoritative
record of the effective configuration: config path, DSN source and **redacted** DSN,
data/skill/key directories, listen address, proxy, noise profile, untrusted-output
boundary and trusted proxies. No password or token value is ever logged there.

## 2. Configuration precedence

| Setting | Resolution order | Code |
| --- | --- | --- |
| Config file | `SUNCROW_CONFIG` → `./config.json` → `config.json` next to the binary | `config.Path` |
| PostgreSQL DSN | `SUNCROW_PG_DSN` → `SUNCROW_PG_HOST` / `SUNCROW_PG_PORT` / `SUNCROW_PG_USER` / `SUNCROW_PG_PASSWORD` / `SUNCROW_PG_DBNAME` / `SUNCROW_PG_SSLMODE` → `database.dsn` → assembled `host/port/user/password/dbname` | `config.PostgresDSN` |
| Skill directory | `SUNCROW_SKILL_DIR` → `skill_dir` → `<binary dir>/skills` | `config.SkillDir` |
| JWT / secret key directory | `SUNCROW_JWT_KEY_DIR` → `<binary dir>` (never the browsable data dir) | `config.KeyDir` |
| Secret encryption key | `SUNCROW_SECRET_KEY` → `<key dir>/secret.key` → newly generated key file | `db.InitSecrets` |
| Noise profile | `SUNCROW_NOISE_PROFILE` (`off` default; `quiet`, `balanced`, `aggressive`), also settable in UI | `egress.ProfileFromEnv` |
| Untrusted-output boundary | on by default; `SUNCROW_UNTRUSTED_BOUNDARY=0\|false\|off\|no` disables it | `agent/untrusted_boundary.go` |
| Trusted proxies for login rate limit | `SUNCROW_TRUSTED_PROXIES` (comma-separated IPs/CIDRs; empty trusts none) | `server.ParseTrustedProxies` |
| User/auth audit retention | `SUNCROW_USER_AUDIT_RETENTION_DAYS` (unset or `0` disables; `1`–`36500` prunes `auth.*` and `user.*` rows older than N days at startup and daily; other audit families are untouched) | `server/audit_retention.go` |
| Target user agent | `SUNCROW_TARGET_USER_AGENT` (applied by non-`off` noise profiles) | `egress.ProfileByName` |
| Budgets | `SUNCROW_TASK_BUDGET_TOKENS` / `_TURNS`, `SUNCROW_INTENT_BUDGET_TOKENS` / `_TURNS` | `agent/budget.go` |
| Live model judge test | `SUNCROW_REVIEW_LIVE_CONFIG` (opt-in integration test only) | `server/intercept_live_test.go` |

Agent profiles, providers, notifications and other runtime settings live in the database
and are edited in **System → Model / Settings / Message center**, not in `config.json`.

## 3. Backup and restore

```bash
scripts/backup.sh                       # database dump only, 14 rotations
scripts/backup.sh --with-data --keep 30 # also archive the data/ bind mount
```

The dump runs inside the `postgres` compose service, so no host `psql` is needed. Restore into an empty database:

```bash
gunzip -c backups/suncrow-db-<ts>.sql.gz | docker compose exec -T postgres \
  sh -c 'exec psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
```

Rehearse a restore without touching the live database:

```bash
scripts/restore-drill.sh                 # newest dump; creates and drops a throwaway DB
scripts/restore-drill.sh path/to.sql.gz --keep
```

The drill restores into a uniquely named database on the running PostgreSQL
service, reports the migration head plus task/asset/scan job counts, and drops
the database unless `--keep` is set. It verifies that a backup is readable and
that the restored schema is complete; it does not start the server against the
copy.

Back up the key directory as well: without it, JWTs cannot be verified and sealed
secrets cannot be decrypted. Keep it outside the database backup but under the same
access controls.

Schema migrations are forward-only (`db/migrations/`, rules in `db/db.go`): there are
no down migrations. An older binary refuses to start against a database that has a
migration it does not ship. To roll back an upgrade, take a dump before upgrading,
then restore that dump into an empty database and start the previous release.

When rehearsing a restore with v0.7.0, keep the Suncrow server stopped if the restored
tasks and integrations must stay idle. This release has no read-only console mode.
During startup the server starts the scheduler, restores eligible tasks,
and starts tool discovery for enabled MCP servers with an empty tool cache.
To verify saved records without starting this work, inspect the restored PostgreSQL
copy in a read-only transaction.

### Local image registry

`docker-compose.yml` includes an optional `registry:2` service for hosts that
need pinned scan engine images without a public registry:

```bash
docker compose --profile registry up -d registry
docker tag suncrow-scan-engine:local 127.0.0.1:5000/suncrow-scan-engine:local
docker push 127.0.0.1:5000/suncrow-scan-engine:local
docker inspect --format '{{index .RepoDigests 0}}' 127.0.0.1:5000/suncrow-scan-engine:local
```

Set `SUNCROW_SCAN_ENGINE_IMAGE` and the resulting `sha256:` digest
`SUNCROW_SCAN_ENGINE_DIGEST`. The registry listens on loopback by default;
`SUNCROW_REGISTRY_BIND` / `SUNCROW_REGISTRY_PORT` change the bind address.

`local-dev` is an explicit single-host development escape hatch, not a
production pin: a locally built tag has no registry manifest digest, and the
Docker CLI cannot run an image by its config ID in place of a repository
digest. `install.sh` and `update.sh` publish the toolbox to the local registry
and record a `sha256:` digest by default, so a normal install never uses
`local-dev`. Set `SUNCROW_SCAN_PIN_LOCAL_REGISTRY=0` only when an external
pipeline owns the image and digest; use `SUNCROW_SCAN_ALLOW_UNPINNED=1` only
for a deliberate local-development image. Remote nodes always refuse an
unpinned pack.

For a production pin, publish the toolbox and store the returned manifest
digest. When the control plane reaches its local registry through a LAN address
but the built-in node must use loopback, keep the same digest and set a local
image alias:

```bash
SUNCROW_SCAN_ENGINE_IMAGE=192.168.1.10:5000/suncrow-scan-engine:local
SUNCROW_SCAN_ENGINE_DIGEST=sha256:<manifest-digest>
SUNCROW_SCAN_LOCAL_ENGINE_IMAGE=127.0.0.1:5000/suncrow-scan-engine:local
SUNCROW_SCAN_ALLOW_UNPINNED=0
```

`SUNCROW_SCAN_LOCAL_ENGINE_IMAGE` changes only the registry host used by the
built-in node. The claim still carries the engine pack's `sha256:` digest.
`scripts/deploy-kali.ps1` refreshes the digest automatically when
`SUNCROW_SCAN_PIN_LOCAL_REGISTRY=1` and the registry profile is running.

### Remote scan node

The control plane serves the remote installer at
`GET /api/scan-node/v1/install.sh`. Create a short-lived registration token
(15 minutes, single use by default) and run the installer on the node host.
The node keeps its long-term token in `/var/lib/suncrow/scan-node-token`.

- Set `SUNCROW_SCAN_PUBLIC_URL` to the base URL the node can actually reach
  (for example `https://suncrow.example.com`). Without it the installer uses
  the request host, which may be a browser-only name or reverse-proxy alias.
- A public control plane must use HTTPS; the installer returns `403` for a
  public `http://` URL. Loopback and RFC1918 private HTTP URLs are accepted for
  isolated LAN installs, and `SUNCROW_SCAN_ALLOW_INSECURE_HTTP=1` is a
  development-only override for other private hostnames.
- The engine pack must be pinned by a full `sha256:` digest. Remote nodes never
  receive an unpinned local-development image.
- The registry in `SUNCROW_SCAN_ENGINE_IMAGE` must be reachable from the remote
  node. For an isolated LAN registry, configure that host as an insecure
  registry on the node's Docker daemon before enrollment; for public networks,
  use HTTPS.
- For a private CA, run the installer with `SUNCROW_SCAN_CA_FILE=/path/ca.pem`.
  The installer preflights `/api/health`, copies the CA into the node state
  directory, mounts it into the node container, and sets `SSL_CERT_FILE`.
- `SUNCROW_SCAN_NODE_NAME` sets a stable display name; when empty, the
  registration token's name hint is used.
- `SUNCROW_SCAN_NODE_NETWORK` is `bridge` by default. `host` shares the host
  network namespace, which is useful when the control plane is reached through
  a loopback tunnel; `none` is accepted for pre-created network namespaces.

#### HTTP to HTTPS without reinstalling nodes

A remote node stores the endpoint it was installed with, but the panel now
advertises its explicitly configured `SUNCROW_SCAN_PUBLIC_URL` in every
heartbeat response. The node probes `<url>/api/health` before switching, then
persists the new value under its state directory and uses it for all later
requests. If the probe fails (for example because a private CA is not trusted
yet), the node keeps using the old endpoint and retries the candidate at most
once a minute. The built-in local node never follows this hint; it always keeps
its loopback control-plane address.

Cutover sequence:

1. Add DNS and put TLS in front of the panel. The browser-facing panel port is
   plain HTTP, so terminate TLS in Caddy/nginx or an L4 load balancer.
2. Set `SUNCROW_SCAN_PUBLIC_URL=https://suncrow.example.com` and restart the
   panel. Do not remove the old URL until every remote node has switched.
3. For a public certificate, system roots on the node are enough. For a private
   CA, install the CA before the cutover with `SUNCROW_SCAN_CA_FILE`; the
   installer copies it into the node state directory and sets `SSL_CERT_FILE`.
4. Watch node heartbeats. Each node logs
   `control-plane endpoint moved from ... to ...` once the probe succeeds.

Each heartbeat now reports the node's effective `control_plane_url`. The scan
node page shows the reported address and an **Endpoint drift** badge until it
matches `SUNCROW_SCAN_PUBLIC_URL`, so a migration is visible without reading
container logs.

If a migrated endpoint later becomes unreachable, the node probes the
install-time endpoint after six consecutive heartbeat failures (about one
minute at the default interval). It switches back only if that fallback is
healthy and persists the fallback, so an HTTPS/DNS/certificate failure does not
leave the node in a permanent retry loop. If the panel later re-advertises the
new URL and its probe succeeds, the node migrates again automatically.

Rollback is the same operation in reverse: point `SUNCROW_SCAN_PUBLIC_URL` back
at the old reachable URL. If a node is stranded, set
`SUNCROW_SCAN_CONTROL_PLANE_FORCE=1` (and the desired
`SUNCROW_SCAN_CONTROL_PLANE`) on that container to ignore the persisted value.

Plain HTTP is accepted only for loopback, RFC1918, link-local, private IPv6,
`.local`/`.internal`/`.lan`, or a single-label hostname. A public HTTP URL
requires the explicit `SUNCROW_SCAN_ALLOW_INSECURE_HTTP=1` override and is not
recommended: the node token, work claims and results would cross the network in
cleartext. The agent-link listener is different: it is always TLS 1.3 + mTLS
and needs no public certificate or DNS name.

The node image and the engine image must be pullable on the node host. Keep
`SUNCROW_SCAN_ENGINE_IMAGE` / `SUNCROW_SCAN_ENGINE_DIGEST` aligned with the
control plane's enabled `scan_engine_packs` row, or preload the same image tag
on the node for a local unpinned deployment.

Node lifecycle is operator-visible. The control plane compares every remote
node's reported build with its own version, and the scan scheduler raises one
deduplicated alert per drift/resource episode on the channel that opts into
"scan node health". CPU, memory, disk and NIC telemetry also bounds effective
concurrency and engine eligibility, so a saturated node idles instead of
failing work.

Upgrading a remote node is a pinned-digest operation: `POST
/api/scan/nodes/{id}/upgrade` accepts a repository and `sha256:` digest (or the
`SUNCROW_SCAN_NODE_UPGRADE_IMAGE` / `SUNCROW_SCAN_NODE_UPGRADE_DIGEST`
defaults). The node drains active leases, then starts a short-lived helper
container that recreates its own container from the same mounts/env with the
new image. The built-in local node is upgraded by `./update.sh` (or the Kali
deploy script) and rejects the remote path with `local_node_managed_by_deploy`.

Remote upgrades are automatic by default. On each health pass the scan
scheduler compares the node build with the panel build; when they differ it
waits until the node has zero leased/running work, queues the pinned image
digest, and moves the node into maintenance. No claim poll can race that
decision. The replacement process must report the target version in its next
heartbeat, after which the node returns to `active` automatically. A recent
failed or completed attempt at the same target version suppresses automatic
retries for 30 minutes so a bad image cannot create an upgrade loop; a newer
control-plane release bypasses that cooldown. Configure this with
`SUNCROW_SCAN_NODE_AUTO_UPGRADE=1|0` and
`SUNCROW_SCAN_NODE_AUTO_UPGRADE_COOLDOWN=30m`. The Upgrade action in the UI
remains as a manual fallback for pinning a different image or recovering a
failed automatic upgrade.

## 4. Key rotation

- **`jwt.key`** — signing key for the 7-day HS256 session tokens. Replacing it
  invalidates every existing session; all users must log in again. Existing key files
  are never overwritten by startup (`loadOrCreateJWTKey`).
- **`secret.key`** (or `SUNCROW_SECRET_KEY`) — AES-256-GCM key for API keys, MCP env,
  task credentials and captured auth headers. Startup never overwrites an existing key.
  If it changes, values sealed under the old key cannot be decrypted (the code returns
  an error rather than leaking ciphertext as plaintext). Re-enter those secrets in the
  UI, or keep the previous key available until the migration is complete.

Plan a short maintenance window for either rotation.

## 5. Diagnostics and local verification

- `GET /api/health` — liveness, build version and provider health.
- `GET /api/logs`, `GET /api/logs/stream` — live backend log sink; the UI shows it under
  **System → Logs**. The startup snapshot line is here too.
- `scripts/verify.sh` — reproduces the CI checks locally (gofmt, build, vet, tests,
  web type-check and unit tests, shellcheck, python checks). `--full` adds `-race` and
  the web static build; `--go-only` / `--web-only` narrow the run.
- `./scripts/backup.sh --help` — backup options.

When Postgres is not configured, database-dependent tests skip themselves; that is
expected. Set `SUNCROW_PG_DSN` to run them. CI uses `go test -p 1 ./...` because test
packages share a Postgres service and use suffixed per-package databases
(`SuffixTestDatabase`).

## Rotating `jwt.key` and `secret.key`

Run `scripts/rotate-secrets.sh` whenever key material may have been exposed (for
example after running unisolated or after an incident):

```bash
# With PostgreSQL (re-encrypts all enc:v1:* rows and revokes active sessions atomically):
SUNCROW_PG_DSN="$SUNCROW_PG_DSN" scripts/rotate-secrets.sh --key-dir ./keys

# Inside Docker Compose:
docker compose exec suncrow /app/scripts/rotate-secrets.sh --key-dir /app/keys --dsn "$SUNCROW_PG_DSN" --suncrow-bin /app/suncrow
docker compose restart suncrow
```

What the script does:
1. Tightens `--key-dir` to `0700` and stages new `jwt.key` and `secret.key` files
   in the same directory with `umask 077` (`0600`).
2. Re-encrypts every sealed column and secret setting in PostgreSQL from the old
   `secret.key` to the new `secret.key` and revokes every active `user_sessions`
   row
   inside a single database transaction **before** moving `secret.key` into place.
   If the database transaction fails, neither key file changes.
3. Atomically replaces `secret.key` and `jwt.key` via `mv` and `fsync`s the directory.
4. Invalidates all existing JWT sessions (both by replacing `jwt.key` and by
   revoking `user_sessions`). Restart Suncrow immediately afterwards so
   the running server loads the new keys.
