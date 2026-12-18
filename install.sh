#!/usr/bin/env bash
# Suncrow install script: 1) all-Docker  2) local build & run
set -euo pipefail
cd "$(cd "$(dirname "$0")" && pwd)"

info(){ printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok(){   printf '\033[32m[+]\033[0m %s\n' "$*"; }
warn(){ printf '\033[33m[!]\033[0m %s\n' "$*"; }
die(){  printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }
ask(){  local p="$1" d="${2:-}" a=""; read -rp "$p${d:+ [$d]}: " a || true; echo "${a:-$d}"; }
rand(){ head -c 18 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 24; }

# as_root runs a privileged setup command directly as root, or through sudo for
# a non-root operator. A minimal Debian/Kali image often has no sudo, but root
# can still complete the install.
as_root(){
  if [ "$(id -u)" = 0 ]; then
    "$@"
  elif command -v sudo >/dev/null 2>&1; then
    sudo "$@"
  else
    die "root privileges are required to run: $* (install sudo or run as root)"
  fi
}

# warn_low_memory makes the main build failure mode explicit. The first build
# compiles the frontend, Go binaries and the scan toolbox; 2 GiB hosts can OOM
# unless swap is enabled and no browser/task workload is running.
warn_low_memory(){
  [ -r /proc/meminfo ] || return 0
  local kb
  kb="$(awk '/^MemTotal:/{print $2; exit}' /proc/meminfo)"
  case "$kb" in ''|*[!0-9]*) return 0 ;; esac
  if [ "$kb" -lt 4194304 ]; then
    warn "host has $((kb / 1024)) MiB RAM; the first build works best with at least 4 GiB RAM plus swap"
  fi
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

# stamp_version records the commit the image or binary is built from. Without it
# docker-compose.yml passes SUNCROW_VERSION=dev and every local install reports the
# same meaningless version in the UI and the startup banner.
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
# password with a stray CR. One conversion keeps the rest of the script simple.
normalize_env(){
  [ -f .env ] || return 0
  grep -q $'\r' .env 2>/dev/null || return 0
  sed -i.bak 's/\r$//' .env && rm -f .env.bak
  ok ".env converted from CRLF to LF"
}

# env_value reads a single key from .env with a fallback. The deployment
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
# the panel fail closed, so the token is generated with the rest of the setup.
ensure_runner_token(){
  [ -f .env ] || return 0
  grep -q '^SUNCROW_RUNNER_TOKEN=[^[:space:]]' .env && return 0
  set_env SUNCROW_RUNNER_TOKEN "$(rand)"
  ok "SUNCROW_RUNNER_TOKEN generated"
}

# scan_node_enabled reports whether this deployment already opted into the
# optional local scan executor. COMPOSE_PROFILES is the persistent record;
# the container check keeps existing installs working until the next run
# backfills it.
scan_node_enabled(){
  case ",${COMPOSE_PROFILES:-}," in
    *,scan,*) return 0 ;;
  esac
  if [ -f .env ] && grep -Eq '^COMPOSE_PROFILES=.*scan' .env; then
    return 0
  fi
  local services
  services="$("${COMPOSE_CMD[@]}" --profile scan ps -a --format '{{.Service}}' 2>/dev/null || true)"
  grep -qx 'suncrow-scan-node' <<<"$services"
}

# persist_scan_profile records the opt-in in .env. Without it, deleting the
# node container makes the next install/update think the node was never
# enabled, and a bare "up --remove-orphans" can delete an existing node.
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

# scan_node_requested asks once during the first Docker install. Local scan
# execution mounts the Docker socket, so it is high privilege and opt-in, but
# a security product without a working scan node is only half installed: the
# default is yes. A re-run must not ask again and risk disabling an installed
# node.
scan_node_requested(){
  scan_node_enabled && return 0
  case "$(ask 'Enable the local scan node (mounts the Docker socket; high privilege)? (Y/n)' 'Y')" in
    y|Y|yes|YES|Yes) return 0 ;;
    *) return 1 ;;
  esac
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

panel_port(){
  local port=""
  if [ -f .env ]; then
    port="$(sed -n 's/^SUNCROW_PUBLISH_PORT=//p' .env | tail -n1 | tr -d '\r' | sed 's/^"//; s/"$//')"
  fi
  printf '%s\n' "${port:-8787}"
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

# scan_work_root resolves the host work directory from the environment or an
# existing .env before falling back to the installer's data directory.
scan_work_root(){
  local root="${SUNCROW_SCAN_WORK_ROOT:-}"
  if [ -z "$root" ] && [ -f .env ]; then
    root="$(sed -n 's/^SUNCROW_SCAN_WORK_ROOT=//p' .env | tail -n1 | tr -d '\r' | sed 's/^"//; s/"$//')"
  fi
  [ -n "$root" ] || root="$(pwd)/data/scan-work"
  printf '%s\n' "$root"
}

# prepare_scan_node prepares every host path the node needs before Compose
# creates its containers. Docker turns a missing bind-mount source into a
# root-owned directory, which then breaks the control plane's token write and
# the node's unprivileged work directory in ways that are hard to diagnose
# after the fact.
prepare_scan_node(){
  mkdir -p data || return 1
  if [ ! -e data/scan-node-token ]; then
    install -m 644 /dev/null data/scan-node-token || return 1
  fi
  local work_root
  work_root="$(scan_work_root)" || return 1
  mkdir -p "$work_root" || return 1
  # The node runs as 65532 and must read the token and write work items. A
  # sticky world-writable work root keeps that possible when the installer is
  # not root; root installs still hand ownership to the node user.
  chmod 1777 "$work_root" 2>/dev/null || true
  if [ "$(id -u)" = 0 ]; then
    chown -R 65532:65532 "$work_root" 2>/dev/null || true
    chown 65532:65532 data/scan-node-token 2>/dev/null || true
    chmod 600 data/scan-node-token 2>/dev/null || true
  fi
  local sock="${DOCKER_SOCK_RESOLVED:-/var/run/docker.sock}"
  local sock_gid=""
  if [ -S "$sock" ]; then
    sock_gid="$(stat -c '%g' "$sock" 2>/dev/null || true)"
  fi
  set_env SUNCROW_SCAN_WORK_ROOT "\"$work_root\"" || return 1
  if [ -n "$sock_gid" ]; then
    set_env SUNCROW_SCAN_DOCKER_GID "$sock_gid" || return 1
  fi
  local registry_port
  registry_port="$(env_value SUNCROW_REGISTRY_PORT 5000)"
  grep -q '^SUNCROW_SCAN_ENGINE_IMAGE=' .env \
    || set_env SUNCROW_SCAN_ENGINE_IMAGE "127.0.0.1:${registry_port}/suncrow-scan-engine:local" || return 1
  grep -q '^SUNCROW_SCAN_PIN_LOCAL_REGISTRY=' .env \
    || set_env SUNCROW_SCAN_PIN_LOCAL_REGISTRY "1" || return 1
}

# build_scan_node runs before the main stack starts. Building the panel, scan
# node and engine toolbox sequentially keeps a small host from having the web UI
# and Chromium competing for memory with the compiler.
build_scan_node(){
  info "building the scan node image (this also builds the engine toolbox)..."
  "${COMPOSE_CMD[@]}" --profile scan build suncrow-scan-node
}

# pin_scan_engine publishes the freshly built toolbox to the local registry and
# records the immutable manifest digest. A plain local tag has no manifest
# digest, so keeping "local-dev" as the default would leave every new install
# unpinned and unable to serve a remote node. Set
# SUNCROW_SCAN_PIN_LOCAL_REGISTRY=0 only when an external release pipeline owns
# the engine image and digest.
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
  set_env SUNCROW_SCAN_ENGINE_IMAGE "$image" || return 1
  set_env SUNCROW_SCAN_ENGINE_DIGEST "$digest" || return 1
  set_env SUNCROW_SCAN_LOCAL_ENGINE_IMAGE "$local_image" || return 1
  set_env SUNCROW_SCAN_ALLOW_UNPINNED "0" || return 1
  ok "scan engine pinned: ${image}@${digest}"
}

# scan_node_db_status prints "status age version" for the built-in local node.
# A running container alone does not prove the node registered: a missing
# token or a superseded instance also leaves the process running. Returns 2
# when the query itself is unavailable and 1 when the row does not exist yet.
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

# start_scan_node starts the node only after the control plane is healthy and
# proves it registered with a fresh heartbeat. Recreating instead of a plain
# "up -d" guarantees the node runs the image that was just built.
start_scan_node(){
  local verify_version="${1:-1}" work_root attempt state dbrow status age node_version expected
  work_root="$(scan_work_root)"
  expected="${BUILD_VERSION:-dev}"
  info "starting the scan node..."
  "${COMPOSE_CMD[@]}" --profile scan up -d --no-deps --force-recreate suncrow-scan-node
  for ((attempt = 1; attempt <= 20; attempt++)); do
    state="$("${COMPOSE_CMD[@]}" --profile scan ps --format '{{.Service}} {{.State}}' 2>/dev/null || true)"
    if grep -q '^suncrow-scan-node running$' <<<"$state"; then
      if dbrow="$(scan_node_db_status)"; then
        read -r status age node_version <<<"$dbrow"
        case "$age" in ''|*[!0-9-]*) age=-1 ;; esac
        if [ "$status" = "online" ] && [ "$age" -ge 0 ] && [ "$age" -le 90 ]; then
          if [ "$verify_version" -eq 0 ] || [ -z "$expected" ] || [ "$expected" = "dev" ] || [ "$node_version" = "$expected" ]; then
            ok "scan node online (work root: ${work_root}, heartbeat ${age}s ago, version ${node_version:-unknown})"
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

# install_geoip installs the keyless DB-IP Lite country database so a fresh
# deployment can rank assets by country without an operator account. The
# control plane also checks weekly and can be updated from Settings.
install_geoip(){
  [ "${SUNCROW_GEOIP_SKIP_INSTALL:-}" = "1" ] && return 0
  local source="${SUNCROW_GEOIP_SOURCE:-dbip}"
  local args=(--source "$source" --data-dir "$(pwd)/data")
  if [ -n "${SUNCROW_MAXMIND_LICENSE_KEY:-}" ]; then
    args+=(--license-key "$SUNCROW_MAXMIND_LICENSE_KEY")
  fi
  info "installing GeoIP data ($source)..."
  if bash scripts/geoip-update.sh "${args[@]}"; then
    ok "GeoIP data installed"
  else
    warn "GeoIP install failed; the server will retry automatically, or update it from Settings"
  fi
}

# json_str prints $1 as a JSON string literal: backslash, double quote and the
# control characters read -r can return are escaped.
json_str(){
  local s="$1"
  s="${s//\\/\\\\}"; s="${s//\"/\\\"}"
  s="${s//$'\t'/\\t}"; s="${s//$'\r'/\\r}"
  printf '"%s"' "$s"
}
# sed_repl escapes $1 for the replacement side of s|...|...|: \, | and &.
sed_repl(){ printf '%s' "$1" | sed 's/[\\|&]/\\&/g'; }

# ── docker / compose environment check / auto-install ─────────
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

ensure_docker(){
  local need_compose="${1:-1}"
  if command -v docker >/dev/null 2>&1; then
    # Check engine access before Compose detection: a missing docker-group
    # membership looks exactly like "Compose v2 not installed" otherwise.
    if ! docker info >/dev/null 2>&1; then
      ensure_docker_engine
    fi
    if [ "$need_compose" = "0" ]; then
      ok "docker detected"; return
    fi
    if detect_compose; then
      ok "docker and ${COMPOSE_CMD[*]} detected"; return
    fi
    die "docker detected, but Compose v2 ('docker compose' plugin or standalone 'docker-compose' v2) was not found; install Docker Compose v2 and retry: https://docs.docker.com/compose/install/"
  fi
  warn "docker not detected"
  case "$(uname -s)" in
    Linux)
      if [ "$(ask 'Install Docker automatically? (y/n)' y)" = y ]; then
        install_docker_linux
        as_root usermod -aG docker "$USER" || true
        # Package installation can make the Docker socket available before the
        # current login session inherits the docker group. Continuing here would
        # report a misleading "buildx not detected" on the next check.
        if [ "$(id -u)" != 0 ] && ! docker info >/dev/null 2>&1; then
          warn "Docker is installed, but this login session cannot access the Docker socket yet."
          info "Log out and back in (or run 'newgrp docker'), then rerun ./install.sh."
          exit 1
        fi
        if [ "$need_compose" != "0" ]; then
          if ! detect_compose; then
            if as_root docker compose version >/dev/null 2>&1; then
              COMPOSE_CMD=(docker compose)
            else
              die "docker installed but Compose v2 ('docker compose' or standalone 'docker-compose' v2) is unavailable; install Compose v2 and retry"
            fi
          fi
        fi
        ok "Docker installed"
      else
        die "please install docker yourself and retry"
      fi ;;
    Darwin) die "on macOS please install Docker Desktop: https://www.docker.com/products/docker-desktop/" ;;
    *)      die "please install docker yourself and retry" ;;
  esac
}

# install_docker_linux uses get.docker.com only on the distros it supports. That
# script keys its repo URL off /etc/os-release ID + codename, so on derivatives
# such as Kali it writes a repo for a nonexistent release (debian kali-rolling)
# and leaves apt broken. Other apt-based distros get the distro's own packages.
install_docker_linux(){
  local id="" id_like=""
  if ! command -v curl >/dev/null 2>&1; then
    if command -v apt-get >/dev/null 2>&1; then
      info "curl is required for the Docker installer; installing it..."
      as_root apt-get update
      as_root apt-get install -y curl
    else
      die "curl is required to install Docker automatically; install curl and rerun"
    fi
  fi
  if [ -r /etc/os-release ]; then
    # shellcheck disable=SC1091
    id="$(. /etc/os-release && echo "${ID:-}")"
    # shellcheck disable=SC1091
    id_like="$(. /etc/os-release && echo "${ID_LIKE:-}")"
  fi
  case "$id" in
    ubuntu|debian|raspbian|centos|fedora|rhel|sles)
      curl -fsSL https://get.docker.com | sh
      return ;;
  esac
  command -v apt-get >/dev/null 2>&1 \
    || die "automatic Docker install is not supported on '${id:-unknown}'; please install docker + the compose plugin yourself and retry"
  info "'${id:-unknown}' (like: ${id_like:-n/a}) is not supported by get.docker.com; installing from the distro's apt repos"
  # Drop a broken repo left by an earlier get.docker.com run (it fails every apt update).
  # Match the URI and the distro id anywhere in the file: in a one-line .list entry
  # they share a line, but in a deb822 .sources file the URIs and Suites fields are
  # on separate lines. -w keeps "kali" matching inside "kali-rolling".
  local f
  for f in /etc/apt/sources.list.d/docker.list /etc/apt/sources.list.d/docker.sources; do
    if [ -n "$id" ] && [ -f "$f" ] \
      && grep -qF "download.docker.com/linux/debian" "$f" 2>/dev/null \
      && grep -qwF "$id" "$f" 2>/dev/null; then
      warn "removing broken Docker repo $f"
      as_root rm -f "$f"
    fi
  done
  as_root apt-get update
  as_root apt-get install -y docker.io
  # The compose v2 package name varies across Debian derivatives; take the first that exists.
  local p madison
  for p in docker-compose-plugin docker-compose-v2 docker-compose; do
    madison="$(apt-cache madison "$p" 2>/dev/null || true)"
    if grep -q . <<<"$madison"; then
      as_root apt-get install -y "$p" && break
    fi
  done
  # docker.io only suggests buildx on some releases, and the image build needs it.
  for p in docker-buildx-plugin docker-buildx; do
    madison="$(apt-cache madison "$p" 2>/dev/null || true)"
    if grep -q . <<<"$madison"; then
      as_root apt-get install -y "$p" && break
    fi
  done
  # Kali (and some others) don't start services on package install.
  if command -v systemctl >/dev/null 2>&1; then
    as_root systemctl enable --now docker || true
  fi
}

# The Dockerfile uses --platform=$BUILDPLATFORM, which needs BuildKit. Without the
# buildx plugin Compose only warns, falls back to the legacy builder and fails on
# the first FROM with 'failed to parse platform'.
ensure_buildx(){
  docker buildx version >/dev/null 2>&1 && return
  case "$(uname -s)" in
    Darwin) die "docker buildx not detected; the image build needs it. Docker Desktop includes it; with Homebrew's docker CLI (e.g. Colima) run 'brew install docker-buildx' and register the plugin as its caveats describe" ;;
    *)      die "docker buildx not detected; the image build needs it. Install docker-buildx-plugin (Docker's repo) or docker-buildx (distro repo) and retry" ;;
  esac
}

# resolve_docker_sock picks and validates the host Docker API socket before any
# image is built. Docker Engine uses /var/run/docker.sock; rootless Podman
# exposes the same API under XDG_RUNTIME_DIR, so a hardcoded path cannot work
# there (issue #742). persist_docker_sock records it in .env, and only the host
# side is configurable: compose mounts it at the fixed in-container path the
# runner dials.
DOCKER_SOCK_RESOLVED=""
DOCKER_ENGINE_PODMAN=0

# load_saved_docker_sock restores the socket selected by a previous install.
# Without this, a rootless engine works on the first run but the next rerun
# inspects the hardcoded default socket and reports a false Compose failure.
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
# the four images are built, and resolves the socket the runner will mount.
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

# ── 1) All-Docker ───────────────────────────────
install_docker(){
  ensure_docker
  ensure_buildx
  ensure_docker_engine
  warn_low_memory
  normalize_env
  if [ ! -f .env ]; then
    cp .env.example .env 2>/dev/null || true
    local pw key
    pw="$(ask 'Postgres password (press Enter to generate randomly)' "$(rand)")"
    key="$(ask 'ANTHROPIC_API_KEY (may be empty, configure later in the UI)' '')"
    sed -i.bak "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$(sed_repl "$pw")|" .env
    sed -i.bak "s|^ANTHROPIC_API_KEY=.*|ANTHROPIC_API_KEY=$(sed_repl "$key")|" .env
    rm -f .env.bak
    normalize_env
    ok ".env generated (POSTGRES_PASSWORD set)"
  else
    info "reusing existing .env"
  fi
  stamp_version
  ensure_runner_token
  persist_docker_sock
  mkdir -p data keys
  local enable_scan=0 scan_installed=0 scan_built=1
  if scan_node_enabled; then
    scan_installed=1
  fi
  if scan_node_requested; then
    if prepare_scan_node; then
      enable_scan=1
    elif [ "$scan_installed" -eq 1 ]; then
      die "scan node preparation failed; the existing node was left untouched"
    else
      warn "scan node preparation failed; continuing with the control plane only"
    fi
  fi
  install_geoip
  info "building the panel and the sandbox images from this checkout..."
  "${COMPOSE_CMD[@]}" build suncrow suncrow-runner sliver-server sliver-adapter
  "${COMPOSE_CMD[@]}" --profile build-only build suncrow-worker suncrow-egress-proxy
  if [ "$enable_scan" -eq 1 ]; then
    if ! build_scan_node; then
      if [ "$scan_installed" -eq 1 ]; then
        warn "scan node build failed; keeping the existing node on its current image"
        scan_built=0
      else
        warn "scan node build failed; continuing with the control plane only"
        enable_scan=0
      fi
    fi
    if [ "$enable_scan" -eq 1 ] && [ "$scan_built" -eq 1 ]; then
      if ! pin_scan_engine; then
        if [ "$scan_installed" -eq 1 ]; then
          die "scan engine pinning failed; the existing node was left untouched"
        fi
        warn "scan engine pinning failed; continuing with the control plane only"
        enable_scan=0
      fi
    fi
    if [ "$enable_scan" -eq 1 ]; then
      persist_scan_profile || warn "could not persist COMPOSE_PROFILES=scan; the node will still start this run"
    fi
  fi
  info "starting..."
  # Start the panel and its dependencies first. The scan node is recreated
  # after /api/health passes, so it does not spend its retry budget waiting for
  # migrations. Keep the scan profile active whenever a node exists:
  # --remove-orphans would otherwise delete it.
  if [ "$enable_scan" -eq 1 ]; then
    "${COMPOSE_CMD[@]}" --profile scan up -d --remove-orphans suncrow suncrow-runner sliver-server sliver-adapter
  else
    COMPOSE_PROFILES='' "${COMPOSE_CMD[@]}" up -d --remove-orphans suncrow suncrow-runner sliver-server sliver-adapter
  fi
  if ! wait_for_panel; then
    warn "panel did not become healthy; recent logs:"
    "${COMPOSE_CMD[@]}" logs --tail=40 suncrow || true
    die "installation stopped before the scan node was started"
  fi
  if [ "$enable_scan" -eq 1 ]; then
    if ! start_scan_node "$scan_built"; then
      warn "scan node did not register; the control plane is running and can be used"
    fi
  else
    info "scan node skipped; rerun ./install.sh and answer Y when you want to prepare and start it"
  fi
  ok "started → http://localhost:8787"
  info "view logs: ${COMPOSE_CMD[*]} logs -f suncrow"
}

# ── 2) Local build & run ──────────────────────────────
install_local(){
  echo "Database setup:"
  echo "  1) Connect to an existing PostgreSQL"
  echo "  2) Start a PostgreSQL with Docker (requires docker)"
  case "$(ask 'Choose' 1)" in
    2)
      ensure_docker 0
      local pw; pw="$(ask 'Postgres password (press Enter for random)' "$(rand)")"
      docker run -d --name suncrow-pg -p 127.0.0.1:5432:5432 \
        -e POSTGRES_USER=suncrow -e POSTGRES_PASSWORD="$pw" -e POSTGRES_DB=suncrow \
        -v suncrow-pg:/var/lib/postgresql/data postgres:16-alpine
      DB_HOST=127.0.0.1 DB_PORT=5432 DB_USER=suncrow DB_PASS="$pw" DB_NAME=suncrow DB_SSL=disable ;;
    *)
      DB_HOST="$(ask 'Database host' 127.0.0.1)"
      DB_PORT="$(ask 'Port' 5432)"
      DB_USER="$(ask 'User' suncrow)"
      DB_PASS="$(ask 'Password' '')"
      DB_NAME="$(ask 'Database name' suncrow)"
      DB_SSL="$(ask 'sslmode (disable/require)' disable)" ;;
  esac

  # generate config.json (string values JSON-escaped: a password may contain " or \)
  case "$DB_PORT" in (*[!0-9]*|'') die "port must be a number: $DB_PORT" ;; esac
  cat > config.json <<JSON
{
  "database": {
    "host": $(json_str "$DB_HOST"),
    "port": ${DB_PORT},
    "user": $(json_str "$DB_USER"),
    "password": $(json_str "$DB_PASS"),
    "dbname": $(json_str "$DB_NAME"),
    "sslmode": $(json_str "$DB_SSL")
  }
}
JSON
  # config.json carries the database password: never leave it group/world readable.
  chmod 600 config.json
  ok "config.json generated (mode 0600)"

  # go environment check
  command -v go >/dev/null 2>&1 || die "Go not detected; please install Go (>=1.26) first: https://go.dev/dl/"
  ok "Go: $(go version)"
  stamp_version
  LDFLAGS="-X main.version=${BUILD_VERSION}"
  [ -n "${BUILD_REVISION}" ] && LDFLAGS="${LDFLAGS} -X main.revision=${BUILD_REVISION}"

  # embedding the frontend requires node to produce the static assets
  if command -v npm >/dev/null 2>&1; then
    info "building frontend static assets..."
    ( cd web && npm ci --ignore-scripts && npm run build:static )
    rm -rf server/webui/dist && mkdir -p server/webui && cp -R web/out server/webui/dist
    info "compiling embedded single binary..."
    CGO_ENABLED=0 go build -tags embedui -trimpath -ldflags "${LDFLAGS}" -o suncrow ./cmd/suncrow
  else
    warn "npm not detected: building a backend WITHOUT the embedded frontend (run npm run dev separately for the frontend)"
    CGO_ENABLED=0 go build -ldflags "${LDFLAGS}" -o suncrow ./cmd/suncrow
  fi
  ok "build complete → ./suncrow"

  info "starting... (Ctrl-C to exit)"
  ./suncrow
}

echo "=============================="
echo "  Suncrow Install"
echo "  1) All-Docker install"
echo "  2) Run locally (go build)"
echo "=============================="
case "$(ask 'Choose' 1)" in
  1) install_docker ;;
  2) install_local ;;
  *) die "invalid choice" ;;
esac
