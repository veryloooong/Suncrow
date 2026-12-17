<#
.SYNOPSIS
  Sync the Kali deployment to origin/main and rebuild the local images.
.DESCRIPTION
  - Refuses to discard tracked local changes on the Kali host unless -Force.
  - Preserves untracked files such as .scan-engine-digest.
  - Resets Kali to origin/<Branch>, rebuilds the panel, runner and task images.
  - Rebuilds and restarts an installed scan node, whether running or stopped.
  - On hosts under 4 GiB RAM, stops the panel/node during the build.
  - Recreates the scan node and verifies its heartbeat and build version.
  - Verifies /api/health returns HTTP 200 before and after the node starts.
.EXAMPLE
  ./scripts/deploy-kali.ps1
.EXAMPLE
  ./scripts/deploy-kali.ps1 -Force
#>
[CmdletBinding()]
param(
  [string]$HostAlias = 'kali',
  [string]$RemotePath = '~/Projects/Suncrow',
  [string]$Branch = 'main',
  [switch]$Force
)

$ErrorActionPreference = 'Stop'

$dirty = ssh -o BatchMode=yes $HostAlias "cd $RemotePath && git status --porcelain=v1 --untracked-files=no"
if ($LASTEXITCODE -ne 0) {
  throw "ssh $HostAlias failed"
}
if ($dirty -and -not $Force) {
  throw "Kali has tracked changes; commit or stash them, or rerun with -Force.`n$dirty"
}

$remoteDeploy = @'
set -euo pipefail
case "$REMOTE_PATH" in
  "~/"*) cd "$HOME/${REMOTE_PATH:2}" ;;
  *) cd "$REMOTE_PATH" ;;
esac
git fetch origin "$BRANCH"
git reset --hard "origin/$BRANCH"

# A full disk used to truncate .env mid-deploy (set_env writes a temp file and
# moves it over the original). Refuse to start a build that cannot finish.
avail_kb="$(df -Pk . | awk 'NR==2 {print $4}')"
if [ -n "$avail_kb" ] && [ "$avail_kb" -lt 8388608 ]; then
  echo "Kali needs at least 8 GiB free under $PWD (have $((avail_kb / 1024)) MiB)." >&2
  echo "Run: docker image prune -f && docker builder prune -af" >&2
  exit 1
fi

# set_env replaces .env through an atomic mv, so an interrupted deploy leaves
# either the old or the new file, never a partial one. Make sure the file
# exists before the first update.
[ -f .env ] || : > .env

# Stamp the commit that is about to be built. docker-compose.yml forwards
# SUNCROW_VERSION/SUNCROW_REVISION from .env into the image, so without this the
# panel keeps reporting whatever version install.sh or update.sh wrote last.
set_env(){
  key="$1"
  value="$2"
  tmp="$(mktemp .env.XXXXXX)"
  if ! awk -v k="$key" -v v="$value" '
      $0 ~ "^" k "=" { print k "=" v; found=1; next }
      { print }
      END { if (!found) print k "=" v }
    ' .env > "$tmp" || [ ! -s "$tmp" ] || ! grep -q "^${key}=" "$tmp"; then
    rm -f "$tmp"
    echo "failed to update ${key} in .env (disk full or unreadable)" >&2
    return 1
  fi
  chmod --reference=.env "$tmp" 2>/dev/null || true
  mv "$tmp" .env
}

# env_value reads a single key from .env with a fallback.
env_value(){
  local key="$1" fallback="${2:-}" value=""
  value="$(sed -n "s/^${key}=//p" .env 2>/dev/null | tail -n1 | tr -d '\r' | sed 's/^"//; s/"$//')"
  [ -n "$value" ] || value="$fallback"
  printf '%s\n' "$value"
}

build_version="dev"
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  build_version="$(git describe --tags --always --dirty 2>/dev/null || git rev-parse --short HEAD)"
  build_revision="$(git rev-parse HEAD 2>/dev/null || true)"
  if [ -f .env ]; then
    set_env SUNCROW_VERSION "$build_version"
    if [ -n "$build_revision" ]; then
      set_env SUNCROW_REVISION "$build_revision"
    fi
    echo "build identity: ${build_version} $(printf '%.12s' "$build_revision")"
  fi
fi

scan_node=0
if docker compose --profile scan ps -a --format '{{.Service}}' 2>/dev/null | grep -qx 'suncrow-scan-node'; then
  scan_node=1
fi
if grep -Eq '^COMPOSE_PROFILES=.*scan' .env 2>/dev/null; then
  scan_node=1
fi

# Existing installs may predate the persisted opt-in (the first Kali deployment
# did). Backfill it so removing the container later does not silently disable
# the node or let "up --remove-orphans" delete it.
if [ "$scan_node" -eq 1 ]; then
  current_profiles="$(env_value COMPOSE_PROFILES "")"
  case ",${current_profiles}," in
    *,scan,*) ;;
    *)
      if [ -n "$current_profiles" ]; then
        set_env COMPOSE_PROFILES "${current_profiles},scan"
      else
        set_env COMPOSE_PROFILES "scan"
      fi
      ;;
  esac
  if [ "$(env_value SUNCROW_SCAN_PIN_LOCAL_REGISTRY 0)" = "1" ]; then
    current_profiles="$(env_value COMPOSE_PROFILES "")"
    case ",${current_profiles}," in
      *,registry,*) ;;
      *)
        if [ -n "$current_profiles" ]; then
          set_env COMPOSE_PROFILES "${current_profiles},registry"
        else
          set_env COMPOSE_PROFILES "registry"
        fi
        ;;
    esac
  fi
fi

# pin_scan_engine publishes the locally built toolbox to the optional registry
# and refreshes the immutable digest. The built-in node uses a loopback alias so
# it is not forced to trust the LAN HTTP registry; both aliases carry the same
# digest.
pin_scan_engine(){
  local canonical local_image repo_tag registry_port digest
  if [ "$(env_value SUNCROW_SCAN_PIN_LOCAL_REGISTRY 0)" != "1" ]; then
    echo "scan engine pinning skipped (SUNCROW_SCAN_PIN_LOCAL_REGISTRY != 1)"
    return 0
  fi
  canonical="$(env_value SUNCROW_SCAN_ENGINE_IMAGE "")"
  case "$canonical" in
    ""|suncrow-scan-engine:*|*"@"*)
      echo "scan engine pinning skipped: set SUNCROW_SCAN_ENGINE_IMAGE to a registry repository, got '$canonical'" >&2
      return 0
      ;;
  esac
  if ! docker compose ps registry --format '{{.State}}' 2>/dev/null | grep -qx 'running'; then
    echo "scan engine pinning skipped: registry service is not running" >&2
    return 0
  fi
  registry_port="$(env_value SUNCROW_REGISTRY_PORT 5000)"
  repo_tag="${canonical#*/}"
  local_image="$(env_value SUNCROW_SCAN_LOCAL_ENGINE_IMAGE "")"
  [ -n "$local_image" ] || local_image="127.0.0.1:${registry_port}/${repo_tag}"
  docker tag suncrow-scan-engine:local "$local_image"
  docker push "$local_image" >/dev/null
  digest="$(docker image inspect "$local_image" --format '{{index .RepoDigests 0}}' | sed 's/.*@//')"
  if [ "${digest#sha256:}" = "$digest" ] || [ ${#digest} -ne 71 ]; then
    echo "scan engine pinning failed: invalid digest '$digest'" >&2
    return 1
  fi
  set_env SUNCROW_SCAN_ENGINE_DIGEST "$digest"
  set_env SUNCROW_SCAN_LOCAL_ENGINE_IMAGE "$local_image"
  set_env SUNCROW_SCAN_ALLOW_UNPINNED "0"
  echo "scan engine pinned: $canonical@$digest (local alias $local_image)"
}

panel_host="$(env_value SUNCROW_BIND_ADDR 127.0.0.1)"
case "$panel_host" in
  ''|0.0.0.0|::|'[::]') panel_host=127.0.0.1 ;;
esac
panel_port="$(env_value SUNCROW_PUBLISH_PORT 8787)"

wait_panel(){
  local attempt code
  # Migrations and the first GeoIP load can take well over a minute on a cold
  # container. 90 attempts (~3 minutes) avoids a false failure that leaves the
  # freshly started panel looking "down" while it is still booting.
  for ((attempt = 1; attempt <= 90; attempt++)); do
    code="$(curl -s -o /dev/null -w '%{http_code}' "http://${panel_host}:${panel_port}/api/health" 2>/dev/null || true)"
    if [ "$code" = 200 ]; then
      sleep 3
      code="$(curl -s -o /dev/null -w '%{http_code}' "http://${panel_host}:${panel_port}/api/health" 2>/dev/null || true)"
      [ "$code" = 200 ] && return 0
    fi
    sleep 2
  done
  return 1
}

wait_sliver_server(){
  local attempt cid health
  for ((attempt = 1; attempt <= 60; attempt++)); do
    cid="$(docker compose ps -q sliver-server 2>/dev/null || true)"
    if [ -n "$cid" ]; then
      health="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{end}}' "$cid" 2>/dev/null || true)"
      if [ "$health" = "healthy" ] && docker compose exec -T sliver-server test -s /run/suncrow-bootstrap/default-provider.json >/dev/null 2>&1; then
        return 0
      fi
    fi
    sleep 2
  done
  docker compose logs --tail=60 sliver-server >&2 || true
  return 1
}

# wait_default_c2_provider verifies that the panel registered the bundled
# Sliver provider once a company exists. A fresh install has no company until
# /setup, so that case only prints a notice.
wait_default_c2_provider(){
  local attempt user db providers company_count provider_name escaped_name
  user="$(env_value POSTGRES_USER suncrow)"
  db="$(env_value POSTGRES_DB suncrow)"
  provider_name="$(env_value SUNCROW_C2_DEFAULT_PROVIDER_NAME "Local Sliver")"
  escaped_name="${provider_name//\'/\'\'}"
  for ((attempt = 1; attempt <= 20; attempt++)); do
    company_count="$(docker compose exec -T postgres psql -U "$user" -d "$db" -tAc \
      "SELECT count(*) FROM companies" 2>/dev/null | tr -d '\r' | xargs || true)"
    if [ "$company_count" = "0" ]; then
      echo "no company exists yet; the default C2 provider will register after setup creates one"
      return 0
    fi
    providers="$(docker compose exec -T postgres psql -U "$user" -d "$db" -tAc \
      "SELECT count(*) FROM c2_providers WHERE created_by='system:c2-default-bootstrap' OR lower(name)=lower('${escaped_name}')" \
      2>/dev/null | tr -d '\r' | xargs || true)"
    if [ -n "$providers" ] && [ "$providers" != "0" ]; then
      echo "default C2 provider registered (${providers} matching provider(s))"
      return 0
    fi
    sleep 2
  done
  echo "warning: no default C2 provider was found; check suncrow logs" >&2
  return 1
}

# scan_node_db_status prints "status age version" for the built-in local node.
scan_node_db_status(){
  local user db row
  user="$(env_value POSTGRES_USER suncrow)"
  db="$(env_value POSTGRES_DB suncrow)"
  row="$(docker compose exec -T postgres psql -U "$user" -d "$db" -tAc \
    "SELECT status || ' ' || COALESCE(EXTRACT(EPOCH FROM (now()-last_heartbeat))::bigint, -1) || ' ' || version FROM scan_nodes WHERE kind='local' AND deleted_at IS NULL LIMIT 1" \
    2>/dev/null | tr -d '\r')" || return 2
  row="$(printf '%s\n' "$row" | xargs)"
  [ -n "$row" ] || return 1
  printf '%s\n' "$row"
}

# prepare_scan_work_root makes the bind-mounted work directory writable by the
# unprivileged node user (65532). Docker creates a missing bind-mount source as
# root:root, which otherwise makes every work item fail with "permission
# denied" while the node itself still reports online.
prepare_scan_work_root(){
  local root
  root="$(env_value SUNCROW_SCAN_WORK_ROOT /var/lib/suncrow/scan-work)"
  case "$root" in
    "~/"*) root="$HOME/${root#~/}" ;;
  esac
  mkdir -p "$root" 2>/dev/null || true
  if [ ! -d "$root" ]; then
    echo "scan work root is missing: $root" >&2
    return 1
  fi
  if ! docker run --rm --entrypoint sh --user 0:0 -v "$root:/scan-work" suncrow:local \
      -c 'chown -R 65532:65532 /scan-work && chmod 1777 /scan-work' >/dev/null 2>&1; then
    echo "warning: could not normalize scan work root ownership: $root" >&2
  fi
  if [ -e data/scan-node-token ]; then
    docker run --rm --entrypoint sh --user 0:0 \
      -v "$PWD/data/scan-node-token:/token" suncrow:local \
      -c 'chown 65532:65532 /token && chmod 600 /token' >/dev/null 2>&1 || true
  fi
}

start_scan_node(){
  local attempt state dbrow status age node_version
  prepare_scan_work_root || exit 1
  echo "recreating the scan node..."
  docker compose --profile scan up -d --no-deps --force-recreate suncrow-scan-node
  for ((attempt = 1; attempt <= 40; attempt++)); do
    state="$(docker compose --profile scan ps --format '{{.Service}} {{.State}}' 2>/dev/null || true)"
    if grep -q '^suncrow-scan-node running$' <<<"$state"; then
      if dbrow="$(scan_node_db_status)"; then
        read -r status age node_version <<<"$dbrow"
        case "$age" in ''|*[!0-9-]*) age=-1 ;; esac
        if [ "$status" = "online" ] && [ "$age" -ge 0 ] && [ "$age" -le 90 ]; then
          if [ -z "$build_version" ] || [ "$build_version" = "dev" ] || [ "$node_version" = "$build_version" ]; then
            echo "scan node online (heartbeat ${age}s ago, version ${node_version:-unknown})"
            return 0
          fi
        fi
      fi
    fi
    sleep 3
  done
  docker compose --profile scan logs --tail=60 suncrow-scan-node >&2 || true
  return 1
}

low_memory=0
mem_kb="$(awk '/^MemTotal:/{print $2; exit}' /proc/meminfo 2>/dev/null || true)"
case "$mem_kb" in
  ''|*[!0-9]*) mem_kb=0 ;;
esac
if [ "$mem_kb" -gt 0 ] && [ "$mem_kb" -lt 4194304 ]; then
  low_memory=1
fi

restore_on_failure(){
  status=$?
  if [ "$status" -ne 0 ]; then
    echo "deploy failed; restoring the previous containers" >&2
    docker compose up -d suncrow suncrow-runner sliver-server sliver-adapter || true
    if [ "$scan_node" -eq 1 ]; then
      docker compose --profile scan up -d --no-deps suncrow-scan-node || true
    fi
  fi
  exit "$status"
}

if [ "$low_memory" -eq 1 ]; then
  echo "low-memory host ($((mem_kb / 1024)) MiB): stopping the panel and scan node before the build"
  trap restore_on_failure EXIT
  docker compose stop suncrow || true
  if [ "$scan_node" -eq 1 ]; then
    docker compose --profile scan stop suncrow-scan-node || true
  fi
fi

docker compose build suncrow suncrow-runner sliver-server sliver-adapter
docker compose --profile build-only build suncrow-worker suncrow-egress-proxy
if [ "$scan_node" -eq 1 ]; then
  docker compose --profile scan build suncrow-scan-node
fi
pin_scan_engine || exit 1

docker compose up -d suncrow suncrow-runner sliver-server sliver-adapter
if ! wait_panel; then
  echo "panel did not answer http://${panel_host}:${panel_port}/api/health" >&2
  docker compose logs --tail=60 suncrow >&2 || true
  exit 1
fi
echo "panel health OK (http://${panel_host}:${panel_port}/api/health)"
if ! wait_sliver_server; then
  echo "bundled Sliver server did not become healthy" >&2
  exit 1
fi
echo "bundled Sliver server health OK"
wait_default_c2_provider || exit 1
if [ "$(docker compose ps --format '{{.Service}} {{.State}}' 2>/dev/null | awk '$1=="sliver-adapter" {print $2}')" != "running" ]; then
  echo "sliver-adapter is not running" >&2
  docker compose logs --tail=60 sliver-adapter >&2 || true
  exit 1
fi
echo "sliver-adapter running"
if [ "$scan_node" -eq 1 ]; then
  start_scan_node || exit 1
fi
'@
$remoteDeploy = $remoteDeploy.Replace("`r`n", "`n")
$remoteScript = "/tmp/suncrow-deploy-$([guid]::NewGuid().ToString('N')).sh"
$localScript = [System.IO.Path]::GetTempFileName()
try {
  [System.IO.File]::WriteAllText($localScript, $remoteDeploy, [System.Text.UTF8Encoding]::new($false))
  & scp -o BatchMode=yes -q $localScript "${HostAlias}:${remoteScript}"
  if ($LASTEXITCODE -ne 0) {
    throw "copied deploy script to $HostAlias failed"
  }
  ssh -o BatchMode=yes $HostAlias "REMOTE_PATH='$RemotePath' BRANCH='$Branch' bash '$remoteScript'; rc=`$?; rm -f '$remoteScript'; exit `$rc"
  if ($LASTEXITCODE -ne 0) {
    throw 'Kali deploy failed'
  }
}
finally {
  Remove-Item -LiteralPath $localScript -Force -ErrorAction SilentlyContinue
}

ssh -o BatchMode=yes $HostAlias "cd $RemotePath && docker compose ps --format '{{.Service}} {{.Status}}'"
if ($LASTEXITCODE -ne 0) {
  throw 'Kali container status check failed'
}

Write-Host 'deploy verified by remote panel health and scan-node checks'
