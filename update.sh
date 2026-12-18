#!/usr/bin/env bash
# Suncrow update script: (1) Docker update (rebuild the image from this checkout)  (2) local build update (rebuild the binary)
# Counterpart of install.sh: install handles the first-time setup, update upgrades to a new version.
# No manual DB migration needed — suncrow idempotently re-runs schema.sql on every start (with ADD COLUMN/CREATE
# INDEX IF NOT EXISTS), so "restart equals migrate". Data (pgdata volume, ./data, ./skills) is not affected.
set -euo pipefail
cd "$(cd "$(dirname "$0")" && pwd)"

info(){ printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok(){   printf '\033[32m[+]\033[0m %s\n' "$*"; }
warn(){ printf '\033[33m[!]\033[0m %s\n' "$*"; }
die(){  printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }
ask(){  local p="$1" d="${2:-}" a=""; read -rp "$p${d:+ [$d]}: " a || true; echo "${a:-$d}"; }
rand(){ head -c 18 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 24; }

# low_memory reports whether the host is below the recommended build size.
low_memory(){
  [ -r /proc/meminfo ] || return 1
  local kb
  kb="$(awk '/^MemTotal:/{print $2; exit}' /proc/meminfo)"
  case "$kb" in ''|*[!0-9]*) return 1 ;; esac
  [ "$kb" -lt 4194304 ]
}

# warn_low_memory keeps the recommendation visible without failing the update.
warn_low_memory(){
  if low_memory; then
    warn "host has less than 4 GiB RAM; the panel and scan node will be stopped during the build"
  fi
  return 0
}

# ── Build identity: keep .env and the binary in step with the checkout ─────────
BUILD_VERSION="dev"
BUILD_REVISION=""

# set_env replaces KEY=... in .env (or appends it) without touching other lines.
set_env(){
  local key="$1" value="$2" tmp
  tmp="$(mktemp)"
  awk -v k="$key" -v v="$value" '
    $0 ~ "^" k "=" { print k "=" v; found=1; next }
    { print }
    END { if (!found) print k "=" v }
  ' .env > "$tmp"
  chmod --reference=.env "$tmp" 2>/dev/null || true
  mv "$tmp" .env
}

# stamp_version records the commit the image is about to be built from. Without
# it docker-compose.yml passes SUNCROW_VERSION=dev and every local install reports
# the same meaningless version in the UI and the startup banner.
stamp_version(){
  if ! command -v git >/dev/null 2>&1 || ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    warn "not a git working copy: leaving SUNCROW_VERSION in .env unchanged"
    return 0
  fi
  BUILD_VERSION="$(git describe --tags --always --dirty 2>/dev/null || git rev-parse --short HEAD)"
  BUILD_REVISION="$(git rev-parse HEAD 2>/dev/null || true)"
  if [ -f .env ]; then
    set_env SUNCROW_VERSION "$BUILD_VERSION"
    [ -n "$BUILD_REVISION" ] && set_env SUNCROW_REVISION "$BUILD_REVISION"
  fi
  ok "Build identity: ${BUILD_VERSION}${BUILD_REVISION:+ (${BUILD_REVISION:0:12})}"
}

# normalize_env rewrites a CRLF .env as LF. A Windows checkout with
# core.autocrlf=true materializes CRLF, and every value then carries a trailing
# \r: compose reports an empty required variable and PostgreSQL receives a
# password with a stray CR.
normalize_env(){
  [ -f .env ] || return 0
  grep -q $'\r' .env 2>/dev/null || return 0
  sed -i.bak 's/\r$//' .env && rm -f .env.bak
  ok ".env converted from CRLF to LF"
}

# env_value reads a single key from .env with a fallback. Scan-node
# verification uses the same PostgreSQL credentials Compose passes to the
# database container instead of assuming the defaults.
env_value(){
  local key="$1" fallback="${2:-}" value=""
  if [ -f .env ]; then
    value="$(sed -n "s/^${key}=//p" .env | tail -n1 | tr -d '\r' | sed 's/^"//; s/"$//')"
  fi
  [ -n "$value" ] || value="$fallback"
  printf '%s\n' "$value"
}

# ensure_runner_token fills SUNCROW_RUNNER_TOKEN in .env once. The panel and the
# runner authenticate the internal execution API with it; an empty value makes
# the panel fail closed, so an existing .env gets one before the upgrade.
ensure_runner_token(){
  [ -f .env ] || return 0
  grep -q '^SUNCROW_RUNNER_TOKEN=[^[:space:]]' .env && return 0
  set_env SUNCROW_RUNNER_TOKEN "$(rand)"
  ok "SUNCROW_RUNNER_TOKEN generated"
}

# ── Optional: sync the repo to the latest code (compose/scripts/local build sources all update through it) ───────
sync_repo(){
  if [ ! -d .git ] || ! command -v git >/dev/null 2>&1; then
    warn "not a git working copy, skipping git pull"
    return 0
  fi
  if [ "$(ask 'Pull the latest code (git pull --ff-only)? (y/n)' y)" = y ]; then
    if ! git pull --ff-only; then
      # Continuing would rebuild the OLD tree and still print "Build complete":
      # exactly the silent stale upgrade this script exists to prevent.
      cat >&2 <<'RECOVER'
[!] git pull could not fast-forward. This happens when the checkout has local
    changes, or when it was cloned before the history rewrite of 2026-10-23.
    Refusing to rebuild stale code. Recover, then rerun this script:
      keep your changes:  git stash && git fetch origin && git reset --hard origin/main && git stash pop
      discard them:       git fetch origin && git reset --hard origin/main
RECOVER
      die "aborting: nothing was rebuilt"
    fi
  fi
}

# resolve_docker_sock picks and validates the host Docker API socket before the
# images are rebuilt. Docker Engine uses /var/run/docker.sock; rootless Podman
# exposes the same API under XDG_RUNTIME_DIR, so a hardcoded path cannot work
# there (issue #742). persist_docker_sock records it in .env, and only the host
# side is configurable: compose mounts it at the fixed in-container path the
# runner dials.
DOCKER_SOCK_RESOLVED=""
DOCKER_ENGINE_PODMAN=0

# load_saved_docker_sock restores the socket selected by the original install.
# This keeps the next update pointed at the same rootless/non-default engine.
load_saved_docker_sock(){
  [ -z "${DOCKER_HOST:-}" ] || return 0
  [ -f .env ] || return 0
  local saved
  saved="$(sed -n 's/^SUNCROW_DOCKER_SOCK=//p' .env 2>/dev/null | tail -n1 | tr -d '\r' | sed 's/^"//; s/"$//')"
  [ -n "$saved" ] || return 0
  export DOCKER_HOST="unix://$saved"
}

resolve_docker_sock(){
  local sock="" engine=""
  DOCKER_SOCK_RESOLVED=""
  DOCKER_ENGINE_PODMAN=0
  case "${DOCKER_HOST:-}" in
    "") ;;
    unix://*) sock="${DOCKER_HOST#unix://}" ;;
    *) die "the sandbox runner needs a local Unix Docker socket, but DOCKER_HOST=${DOCKER_HOST} cannot be mounted into a container. Unset DOCKER_HOST or point it at a unix:// socket" ;;
  esac

  # The CLI has no .Server.Engine field; the platform name is where Docker and
  # Podman identify themselves ("Docker Engine - Community", "Podman Engine").
  # Detection also runs for an explicit DOCKER_HOST so the warning below covers
  # the common Podman-compat setup.
  engine="$(docker version --format '{{.Server.Platform.Name}}' 2>/dev/null || true)"
  case "$engine" in
    *[Pp]odman*) DOCKER_ENGINE_PODMAN=1 ;;
  esac

  # Podman advertises a Docker-compatible socket; ask it where its API socket
  # actually is instead of assuming the Docker default.
  if [ "$DOCKER_ENGINE_PODMAN" = 1 ] && [ -z "$sock" ]; then
    if command -v podman >/dev/null 2>&1; then
      sock="$(podman info --format '{{.Host.RemoteSocket.Path}}' 2>/dev/null || true)"
    fi
    [ -n "$sock" ] || sock="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/podman/podman.sock"
  fi
  [ -n "$sock" ] || sock="/var/run/docker.sock"

  # Docker Desktop on macOS publishes /var/run/docker.sock as a symlink into
  # ~/.docker/run, so follow it (test -S and find -L) instead of refusing it.
  if [ ! -S "$sock" ]; then
    die "no Docker API socket at $sock; if the engine uses another path, set DOCKER_HOST=unix:///path/to.sock and rerun (issue #742)"
  fi
  if [ ! -r "$sock" ] || [ ! -w "$sock" ]; then
    die "the Docker API socket $sock is not readable and writable by $(id -un); add that user to the engine's group or run a rootless engine"
  fi
  if [ -n "$(find -L "$sock" -maxdepth 0 -perm -0002 2>/dev/null)" ]; then
    die "the Docker API socket $sock is world-writable; run 'chmod o-w $sock' and rerun"
  fi
  DOCKER_SOCK_RESOLVED="$sock"
  if [ "$DOCKER_ENGINE_PODMAN" = 1 ]; then
    warn "Podman detected: the API socket is supported, but task networking, cgroup limits and port publishing are not verified yet (#742); run one task and report what breaks"
  fi
}

# persist_docker_sock records the resolved socket in .env. The default path is
# left implicit so existing .env files and installations do not change.
persist_docker_sock(){
  if [ -z "$DOCKER_SOCK_RESOLVED" ] || [ ! -f .env ]; then
    return 0
  fi
  if [ "$DOCKER_SOCK_RESOLVED" = "/var/run/docker.sock" ]; then
    return 0
  fi
  set_env SUNCROW_DOCKER_SOCK "$DOCKER_SOCK_RESOLVED"
  ok "Docker API socket: $DOCKER_SOCK_RESOLVED"
}

# ensure_docker_engine refuses a container engine the sandbox cannot use, before
# the images are rebuilt, and resolves the socket the runner will mount.
ensure_docker_engine(){
  local info
  load_saved_docker_sock
  if ! info="$(docker info 2>&1)"; then
    warn "the Docker engine is not reachable:"
    printf '%s\n' "$info" | sed 's/^/      /' >&2
    die "start Docker (or add your user to the docker group and log in again), then rerun this script"
  fi
  resolve_docker_sock
}

# ── Compose v2 detection (plugin or standalone v2 binary) ─────
COMPOSE_CMD=()
detect_compose(){
  local ver
  if docker compose version >/dev/null 2>&1; then
    COMPOSE_CMD=(docker compose)
    return 0
  elif command -v docker-compose >/dev/null 2>&1; then
    ver="$(docker-compose --version 2>/dev/null || true)"
    if [[ "$ver" =~ version[[:space:]]+v?([2-9]|[1-9][0-9]+)\. ]]; then
      COMPOSE_CMD=(docker-compose)
      return 0
    fi
  fi
  return 1
}

# scan_node_enabled reports whether this deployment already opted into the
# optional scan executor, either through COMPOSE_PROFILES or an existing
# container. update_docker then rebuilds it too; otherwise a control-plane
# update can leave the node on the previous scan-engine image.
scan_node_enabled(){
  local services
  case ",${COMPOSE_PROFILES:-}," in
    *,scan,*) return 0 ;;
  esac
  if [ -f .env ] && grep -Eq '^COMPOSE_PROFILES=.*scan' .env; then
    return 0
  fi
  services="$("${COMPOSE_CMD[@]}" --profile scan ps -a --format '{{.Service}}' 2>/dev/null || true)"
  grep -qx 'suncrow-scan-node' <<<"$services"
}

# persist_scan_profile backfills COMPOSE_PROFILES=scan for installs created
# before the opt-in was recorded. Without it, removing the container makes the
# next update skip the node and lets --remove-orphans delete it.
persist_scan_profile(){
  local current next
  current="$(sed -n 's/^COMPOSE_PROFILES=//p' .env 2>/dev/null | tail -n1 | tr -d '\r' | sed 's/^"//; s/"$//')"
  next="$current"
  case ",${next}," in
    *,scan,*) ;;
    *) next="${next:+${next},}scan" ;;
  esac
  if [ "$(env_value SUNCROW_SCAN_PIN_LOCAL_REGISTRY 1)" = "1" ]; then
    case ",${next}," in
      *,registry,*) ;;
      *) next="${next:+${next},}registry" ;;
    esac
  fi
  [ "$next" = "$current" ] || set_env COMPOSE_PROFILES "$next"
}

service_running(){
  local service="$1" services
  services="$("${COMPOSE_CMD[@]}" ps --status running --services 2>/dev/null || true)"
  grep -qx "$service" <<<"$services"
}

scan_service_running(){
  local services
  services="$("${COMPOSE_CMD[@]}" --profile scan ps --status running --services 2>/dev/null || true)"
  grep -qx 'suncrow-scan-node' <<<"$services"
}

panel_port(){
  local port=""
  if [ -f .env ]; then
    port="$(sed -n 's/^SUNCROW_PUBLISH_PORT=//p' .env | tail -n1 | tr -d '\r' | sed 's/^"//; s/"$//')"
  fi
  printf '%s\n' "${port:-8787}"
}

panel_host(){
  local host=""
  if [ -f .env ]; then
    host="$(sed -n 's/^SUNCROW_BIND_ADDR=//p' .env | tail -n1 | tr -d '\r' | sed 's/^"//; s/"$//')"
  fi
  case "$host" in
    ''|0.0.0.0|::|'[::]') host=127.0.0.1 ;;
  esac
  printf '%s\n' "$host"
}

wait_for_panel(){
  command -v curl >/dev/null 2>&1 || {
    warn "curl not found; skipping the panel health check"
    return 0
  }
  local host port url attempt
  host="$(panel_host)"
  port="$(panel_port)"
  url="http://${host}:${port}/api/health"
  for ((attempt = 1; attempt <= 15; attempt++)); do
    if curl -fsS --max-time 2 --noproxy '*' "$url" >/dev/null 2>&1; then
      ok "panel health OK"
      return 0
    fi
    sleep 2
  done
  warn "panel did not answer $url"
  return 1
}

# scan_node_db_status prints "status age version" for the built-in local node.
# Returns 2 when the query is unavailable and 1 when the row does not exist.
scan_node_db_status(){
  local user db row
  user="$(env_value POSTGRES_USER suncrow)"
  db="$(env_value POSTGRES_DB suncrow)"
  row="$("${COMPOSE_CMD[@]}" exec -T postgres psql -U "$user" -d "$db" -tAc \
    "SELECT status || ' ' || COALESCE(EXTRACT(EPOCH FROM (now()-last_heartbeat))::bigint, -1) || ' ' || version FROM scan_nodes WHERE kind='local' AND deleted_at IS NULL LIMIT 1" \
    2>/dev/null | tr -d '\r')" || return 2
  row="$(printf '%s\n' "$row" | xargs)"
  [ -n "$row" ] || return 1
  printf '%s\n' "$row"
}

# start_scan_node recreates the node and waits for a fresh heartbeat and the
# current build version. A container that is merely "running" can still have a
# rejected token or a crashed registration loop.
prepare_scan_work_root(){
  local root
  root="$(env_value SUNCROW_SCAN_WORK_ROOT /var/lib/suncrow/scan-work)"
  root="${root/#\~/$HOME}"
  mkdir -p "$root" 2>/dev/null || true
  if [ ! -d "$root" ]; then
    warn "scan work root is missing: $root"
    return 1
  fi
  # Docker creates a missing bind-mount source as root:root. The node runs as
  # 65532, so normalize the directory even when this update runs as a
  # non-root user. The suncrow:local image is already built at this point.
  if ! docker run --rm --entrypoint sh --user 0:0 -v "$root:/scan-work" suncrow:local \
      -c 'chown -R 65532:65532 /scan-work && chmod 1777 /scan-work' >/dev/null 2>&1; then
    warn "could not normalize scan work root ownership: $root"
  fi
  if [ -e data/scan-node-token ]; then
    docker run --rm --entrypoint sh --user 0:0 \
      -v "$PWD/data/scan-node-token:/token" suncrow:local \
      -c 'chown 65532:65532 /token && chmod 600 /token' >/dev/null 2>&1 || true
  fi
}

start_scan_node(){
  local attempt state dbrow status age node_version expected
  expected="${BUILD_VERSION:-dev}"
  prepare_scan_work_root || return 1
  info "starting the scan node..."
  "${COMPOSE_CMD[@]}" --profile scan up -d --no-deps --force-recreate suncrow-scan-node
  for ((attempt = 1; attempt <= 20; attempt++)); do
    state="$("${COMPOSE_CMD[@]}" --profile scan ps --format '{{.Service}} {{.State}}' 2>/dev/null || true)"
    if grep -q '^suncrow-scan-node running$' <<<"$state"; then
      if dbrow="$(scan_node_db_status)"; then
        read -r status age node_version <<<"$dbrow"
        case "$age" in ''|*[!0-9-]*) age=-1 ;; esac
        if [ "$status" = "online" ] && [ "$age" -ge 0 ] && [ "$age" -le 90 ]; then
          if [ -z "$expected" ] || [ "$expected" = "dev" ] || [ "$node_version" = "$expected" ]; then
            ok "scan node online (heartbeat ${age}s ago, version ${node_version:-unknown})"
            return 0
          fi
        fi
      fi
    fi
    sleep 3
  done
  warn "scan node did not register with a fresh heartbeat; recent logs:"
  "${COMPOSE_CMD[@]}" --profile scan logs --tail=60 suncrow-scan-node || true
  return 1
}

# pin_scan_engine republishes the rebuilt toolbox and refreshes the manifest
# digest. Without this an update would keep the previous digest and silently run
# the old engine image even though the node image itself was rebuilt.
pin_scan_engine(){
  local image port repo_tag local_image digest
  if [ "$(env_value SUNCROW_SCAN_PIN_LOCAL_REGISTRY 1)" != "1" ]; then
    info "scan engine pinning disabled (SUNCROW_SCAN_PIN_LOCAL_REGISTRY=0)"
    return 0
  fi
  port="$(env_value SUNCROW_REGISTRY_PORT 5000)"
  image="$(env_value SUNCROW_SCAN_ENGINE_IMAGE "")"
  case "$image" in
    ""|suncrow-scan-engine:*|*"@"*)
      image="127.0.0.1:${port}/suncrow-scan-engine:local"
      ;;
  esac
  case "$image" in
    127.0.0.1:*|localhost:*)
      if ! "${COMPOSE_CMD[@]}" --profile registry up -d registry >/dev/null; then
        warn "could not start the local engine registry"
        return 1
      fi
      ;;
  esac
  repo_tag="${image#*/}"
  local_image="$(env_value SUNCROW_SCAN_LOCAL_ENGINE_IMAGE "127.0.0.1:${port}/${repo_tag}")"
  if ! docker tag suncrow-scan-engine:local "$local_image" || ! docker push "$local_image" >/dev/null; then
    warn "could not publish the scan engine image to the registry"
    return 1
  fi
  digest="$(docker image inspect "$local_image" --format '{{index .RepoDigests 0}}' 2>/dev/null | sed 's/.*@//')"
  if [ "${digest#sha256:}" = "$digest" ] || [ ${#digest} -ne 71 ]; then
    warn "the registry did not return a valid sha256 manifest digest"
    return 1
  fi
  set_env SUNCROW_SCAN_ENGINE_IMAGE "$image"
  set_env SUNCROW_SCAN_ENGINE_DIGEST "$digest"
  set_env SUNCROW_SCAN_LOCAL_ENGINE_IMAGE "$local_image"
  set_env SUNCROW_SCAN_ALLOW_UNPINNED "0"
  ok "scan engine pinned: ${image}@${digest}"
}

UPDATE_LOW_MEMORY=0
UPDATE_PANEL_WAS_RUNNING=0
UPDATE_SCAN_ENABLED=0
UPDATE_SCAN_WAS_RUNNING=0

restore_after_failure(){
  local status=$?
  trap - EXIT
  if [ "$status" -ne 0 ] && [ "$UPDATE_LOW_MEMORY" -eq 1 ]; then
    warn "update failed; restarting the previous containers"
    if [ "$UPDATE_PANEL_WAS_RUNNING" -eq 1 ]; then
      "${COMPOSE_CMD[@]}" up -d suncrow suncrow-runner sliver-server sliver-adapter || true
    fi
    if [ "$UPDATE_SCAN_WAS_RUNNING" -eq 1 ]; then
      "${COMPOSE_CMD[@]}" --profile scan up -d --no-deps suncrow-scan-node || true
    fi
  fi
  exit "$status"
}

# ── (1) Docker update ───────────────────────────────
update_docker(){
  command -v docker >/dev/null 2>&1 \
    || die "docker not detected; install and deploy with ./install.sh first"
  # Check the engine before Compose detection so a missing docker-group
  # membership does not look like a missing Compose installation.
  ensure_docker_engine
  detect_compose \
    || die "Compose v2 ('docker compose' plugin or standalone 'docker-compose' v2) not detected; install Docker Compose v2 and retry"
  docker buildx version >/dev/null 2>&1 \
    || die "docker buildx not detected; the image build needs it (see the Docker section of the README)"
  [ -f .env ] || die ".env not found; run ./install.sh first to complete the initial deployment"

  warn_low_memory
  normalize_env
  ensure_runner_token
  persist_docker_sock
  UPDATE_LOW_MEMORY=0
  UPDATE_PANEL_WAS_RUNNING=0
  UPDATE_SCAN_ENABLED=0
  UPDATE_SCAN_WAS_RUNNING=0
  if low_memory; then
    UPDATE_LOW_MEMORY=1
  fi
  if scan_node_enabled; then
    UPDATE_SCAN_ENABLED=1
    persist_scan_profile || warn "could not persist COMPOSE_PROFILES=scan; the node will still be updated this run"
  fi
  if service_running suncrow; then
    UPDATE_PANEL_WAS_RUNNING=1
  fi
  if [ "$UPDATE_SCAN_ENABLED" -eq 1 ] \
    && scan_service_running; then
    UPDATE_SCAN_WAS_RUNNING=1
  fi
  if [ "$UPDATE_LOW_MEMORY" -eq 1 ]; then
    trap restore_after_failure EXIT
    info "low-memory host: stopping the panel and scan node before the build..."
    "${COMPOSE_CMD[@]}" stop suncrow || true
    if [ "$UPDATE_SCAN_ENABLED" -eq 1 ]; then
      "${COMPOSE_CMD[@]}" --profile scan stop suncrow-scan-node || true
    fi
  fi
  # Touch only suncrow and suncrow-runner: postgres is pinned to 16-alpine and does not
  # need upgrading along (pulling it wastes bandwidth, and a major version bump
  # risks compatibility). The worker and proxy images are built locally because the
  # runner creates one container of each per task.
  info "Building the panel and the sandbox images from this checkout…"
  "${COMPOSE_CMD[@]}" build suncrow suncrow-runner sliver-server sliver-adapter
  "${COMPOSE_CMD[@]}" --profile build-only build suncrow-worker suncrow-egress-proxy
  if [ "$UPDATE_SCAN_ENABLED" -eq 1 ]; then
    info "Rebuilding the enabled scan node…"
    "${COMPOSE_CMD[@]}" --profile scan build suncrow-scan-node
    pin_scan_engine || die "scan engine pinning failed; nothing was restarted"
  fi
  info "Recreating suncrow and suncrow-runner (schema migrates automatically on restart)…"
  "${COMPOSE_CMD[@]}" up -d suncrow suncrow-runner sliver-server sliver-adapter
  wait_for_panel || die "update finished building but the panel did not become healthy"
  if [ "$UPDATE_SCAN_ENABLED" -eq 1 ]; then
    start_scan_node || die "scan node did not register after the update"
  fi
  trap - EXIT
  ok "Update complete → http://localhost:8787"
  info "View logs: ${COMPOSE_CMD[*]} logs -f suncrow"
  info "Clean up old images (optional): docker image prune -f"
}

# ── (2) Local build update ──────────────────────────────
update_local(){
  command -v go >/dev/null 2>&1 || die "Go (>=1.26) not detected: https://go.dev/dl/"
  [ -f config.json ] || warn "config.json not found — use ./install.sh instead for a first-time deployment"
  ok "Go: $(go version)"
  LDFLAGS="-X main.version=${BUILD_VERSION}"
  [ -n "${BUILD_REVISION}" ] && LDFLAGS="${LDFLAGS} -X main.revision=${BUILD_REVISION}"

  if command -v npm >/dev/null 2>&1; then
    info "Rebuilding frontend static assets…"
    ( cd web && npm ci --ignore-scripts && npm run build:static )
    rm -rf server/webui/dist && mkdir -p server/webui && cp -R web/out server/webui/dist
    info "Recompiling the embedded single binary (version ${BUILD_VERSION})…"
    CGO_ENABLED=0 go build -tags embedui -trimpath -ldflags "${LDFLAGS}" -o suncrow ./cmd/suncrow
  else
    warn "npm not detected: building a backend **without the embedded frontend** (run the frontend separately with npm run dev)"
    CGO_ENABLED=0 go build -ldflags "${LDFLAGS}" -o suncrow ./cmd/suncrow
  fi
  ok "Build complete → ./suncrow"
  warn "Restart the running suncrow process to take effect (schema migrates automatically on restart)"
}

echo "=============================="
echo "  Suncrow Update"
echo "  1) Docker update (pull new image and rebuild)"
echo "  2) Local update (rebuild with go)"
echo "=============================="
case "$(ask 'Choose' 1)" in
  1) sync_repo; stamp_version; update_docker ;;
  2) sync_repo; stamp_version; update_local ;;
  *) die "invalid choice" ;;
esac
