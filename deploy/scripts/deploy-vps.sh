#!/usr/bin/env bash
# Runs ON THE VPS (started over SSH by .github/workflows/deploy.yml). Stock Ubuntu 22.04 tools only:
# bash, docker, flock, python3, curl.
#
#   deploy-vps.sh deploy     replace the app container with the image for $SHA
#   deploy-vps.sh rollback   swap back to the previous container kept by the last deploy
#
# What it touches: the container named $CONTAINER_NAME, plus "<name>-candidate" and "<name>-prev",
# which it creates itself. No other container, network or volume is stopped, removed or changed.
# It never uses `compose down`, `system prune`, or `rm -f` on anything it did not create.
#
# Required env (non-secret): IMAGE SHA CONTAINER_NAME DEPLOY_PATH APP_PORT
# Optional env: VERSION, POSTGRES_CONTAINER (default postgres), HEALTH_TIMEOUT (default 90),
#               GHCR_USER (+ the registry token as the first line of stdin) to log in to GHCR,
#               DEPLOY_SKIP_PULL=1 (tests only: use the image already on this host).
set -Eeuo pipefail
umask 077
trap '' HUP   # a dropped SSH session must not leave a half-finished swap behind

MODE="${1:-deploy}"
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
log()  { printf '%s [deploy] %s\n' "$(date -u +%FT%TZ)" "$*"; }
die()  { log "ERROR: $*"; exit 1; }

for v in IMAGE SHA CONTAINER_NAME DEPLOY_PATH APP_PORT; do [[ -n "${!v:-}" ]] || die "$v is not set"; done
[[ "$SHA" =~ ^[0-9a-f]{40}$ ]]                         || die "SHA must be a full 40-char commit sha"
[[ "$CONTAINER_NAME" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*$ ]] || die "invalid CONTAINER_NAME"
[[ "$IMAGE" =~ ^[a-z0-9.-]+(:[0-9]+)?(/[a-z0-9._-]+)+$ ]] || die "invalid IMAGE"
[[ "$APP_PORT" =~ ^[0-9]+$ ]]                          || die "APP_PORT must be numeric"
VERSION="${VERSION:-}"
PG_CONTAINER="${POSTGRES_CONTAINER:-postgres}"
HEALTH_TIMEOUT="${HEALTH_TIMEOUT:-90}"
for c in docker flock python3; do command -v "$c" >/dev/null || die "missing on VPS: $c"; done

NAME="$CONTAINER_NAME"; CAND="$NAME-candidate"; PREV="$NAME-prev"
TARGET="$IMAGE:$SHA"
STATE="$DEPLOY_PATH/.cicd"; mkdir -p "$STATE/backups"
ENV_OVERRIDE="$STATE/env.override"   # optional KEY=VALUE lines applied on top of the running container's env
HISTORY="$STATE/history.log"

# ---- single deploy at a time -------------------------------------------------------------
exec 9>"$STATE/deploy.lock"
flock -n 9 || die "another deploy is running (lock: $STATE/deploy.lock)"

# ---- isolated registry credentials (never written to ~/.docker or other workloads) -------
DOCKER_CONFIG="$(mktemp -d)"; export DOCKER_CONFIG
cleanup_tmp() { rm -rf "$DOCKER_CONFIG"; }
trap cleanup_tmp EXIT

state_get() { [[ -f "$STATE/$1" ]] && cat "$STATE/$1" || true; }
state_set() { printf '%s' "$2" >"$STATE/$1"; }
record()    { printf '%s %s %s\n' "$(date -u +%FT%TZ)" "$1" "$2" >>"$HISTORY"; }
exists()    { docker inspect "$1" >/dev/null 2>&1; }
cid()       { docker inspect -f '{{.Id}}' "$1"; }
cenv()      { docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$1" | sed -n "s/^$2=//p" | head -n1; }

# In-container check. /health always answers 200, so the body must report both dependencies "ok".
healthy_exec() {
  local out
  out="$(docker exec "$1" wget -q -T 3 -O- "http://127.0.0.1:${2}/health" 2>/dev/null)" || return 1
  [[ "$out" == *'"postgres":"ok"'* && "$out" == *'"redis":"ok"'* ]]
}
wait_healthy() { # container internal_port
  local deadline=$((SECONDS + HEALTH_TIMEOUT)) running
  while ((SECONDS < deadline)); do
    running="$(docker inspect -f '{{.State.Running}}' "$1" 2>/dev/null || echo false)"
    [[ "$running" == "true" ]] || { log "$1 is not running"; return 1; }
    if healthy_exec "$1" "$2"; then return 0; fi
    sleep 3
  done
  log "$1 did not become healthy within ${HEALTH_TIMEOUT}s"; return 1
}
host_check() { # published 127.0.0.1:APP_PORT must answer too (skipped when curl is absent)
  command -v curl >/dev/null || return 0
  local out
  out="$(curl -fsS --max-time 5 "http://127.0.0.1:${APP_PORT}/health" 2>/dev/null)" || return 1
  [[ "$out" == *'"postgres":"ok"'* && "$out" == *'"redis":"ok"'* ]]
}
diagnostics() { # last log lines of a container we manage (app logs, no environment dump)
  log "---- last 60 log lines of $1 ----"; docker logs --tail 60 "$1" 2>&1 | sed 's/^/    /' || true
  log "---- state of $1 ----"
  docker inspect -f 'status={{.State.Status}} exit={{.State.ExitCode}} oom={{.State.OOMKilled}} health={{if .State.Health}}{{.State.Health.Status}}{{else}}n/a{{end}}' "$1" 2>&1 || true
}

port_of() { cenv "$1" APP_PORT; }

# =========================================================================================
swap_back() { # $1 = container to take out of service (ours), restore $PREV as $NAME
  local failed="$1" restart
  restart="$(state_get restart_policy)"; restart="${restart:-unless-stopped}"
  log "ROLLBACK: restoring previous container"
  exists "$PREV" || die "rollback impossible: container $PREV does not exist"
  [[ "$(cid "$PREV")" == "$(state_get prev_container_id)" ]] || die "rollback refused: $PREV is not the container this tool recorded"
  if exists "$failed"; then
    docker stop -t 30 "$failed" >/dev/null 2>&1 || true
    if [[ "$failed" == "$NAME" ]]; then
      docker rename "$NAME" "$NAME-rolledback"; docker update --restart=no "$NAME-rolledback" >/dev/null
    fi
  fi
  docker rename "$PREV" "$NAME"
  docker update --restart="$restart" "$NAME" >/dev/null
  docker start "$NAME" >/dev/null
  local p; p="$(port_of "$NAME")"; p="${p:-8000}"
  if wait_healthy "$NAME" "$p" && host_check; then
    log "ROLLBACK OK: $NAME is healthy again on its previous image"
    return 0
  fi
  diagnostics "$NAME"; return 1
}

if [[ "$MODE" == "rollback" ]]; then
  exists "$NAME" || die "container $NAME not found"
  exists "$PREV" || die "no previous container ($PREV) to roll back to"
  cur_sha="$(state_get current_sha)"
  # current becomes the new "prev" so a rollback can itself be undone
  restart="$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}{{if gt .HostConfig.RestartPolicy.MaximumRetryCount 0}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}}' "$NAME")"
  cur_id="$(cid "$NAME")"
  prev_id_before="$(state_get prev_container_id)"; restored_sha="$(state_get prev_sha)"
  swap_back "$NAME" || { record rollback-FAILED "$cur_sha"; log "rollback failed; container $NAME-rolledback holds the version we left"; exit 2; }
  docker rename "$NAME-rolledback" "$PREV"
  state_set prev_container_id "$cur_id"; state_set prev_sha "$cur_sha"
  state_set current_sha "$restored_sha"
  state_set restart_policy "$restart"
  record rollback "$cur_sha -> $restored_sha (container $prev_id_before)"
  echo "RESULT current_sha=$restored_sha previous_sha=$cur_sha"
  exit 0
fi
[[ "$MODE" == "deploy" ]] || die "unknown mode: $MODE"

# ---- preflight --------------------------------------------------------------------------
exists "$NAME" || die "container '$NAME' not found on this host. First-time setup is manual (docs/CI-CD.md, 'VPS preparation')."
OLD_ID="$(cid "$NAME")"
OLD_IMAGE="$(docker inspect -f '{{.Config.Image}}' "$NAME")"
ENV_PORT="$(port_of "$NAME")"; ENV_PORT="${ENV_PORT:-8000}"
published="$(docker inspect -f '{{range $p,$b := .HostConfig.PortBindings}}{{range $b}}{{.HostIp}}:{{.HostPort}} {{end}}{{end}}' "$NAME")"
[[ "$published" == *":${APP_PORT} "* ]] || die "container $NAME does not publish host port $APP_PORT (publishes: ${published:-none}); wrong CONTAINER_NAME/APP_PORT?"
RESTART="$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}{{if gt .HostConfig.RestartPolicy.MaximumRetryCount 0}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}}' "$NAME")"
OLD_SHA="$(docker inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$NAME" 2>/dev/null || true)"
[[ -n "$OLD_SHA" && "$OLD_SHA" != "<no value>" ]] || OLD_SHA="$(state_get current_sha)"
[[ -n "$OLD_SHA" ]] || OLD_SHA="unknown($OLD_IMAGE)"
log "current: container=$NAME image=$OLD_IMAGE sha=$OLD_SHA port=$ENV_PORT restart=$RESTART"
log "target:  $TARGET ${VERSION:+(version $VERSION)}"

# a leftover candidate is ours (reserved name) and safe to remove
if exists "$CAND"; then log "removing stale $CAND"; docker rm -f "$CAND" >/dev/null; fi
if exists "$PREV"; then
  [[ "$(cid "$PREV")" == "$(state_get prev_container_id)" ]] \
    || die "a container named $PREV exists but was not created by this tool; refusing to touch it"
fi

# ---- pull the exact image, verify it is the commit we think it is -----------------------
if [[ "${DEPLOY_SKIP_PULL:-0}" != "1" ]]; then
  if [[ -n "${GHCR_USER:-}" ]]; then
    IFS= read -r GHCR_TOKEN || true
    [[ -n "${GHCR_TOKEN:-}" ]] || die "GHCR_USER given but no token on stdin"
    printf '%s' "$GHCR_TOKEN" | docker login "${IMAGE%%/*}" -u "$GHCR_USER" --password-stdin >/dev/null 2>&1 || die "registry login failed"
    unset GHCR_TOKEN
  fi
  docker pull -q "$TARGET" >/dev/null || die "cannot pull $TARGET"
fi
REV="$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$TARGET")"
[[ "$REV" == "$SHA" ]] || die "image label revision ($REV) does not match requested sha ($SHA)"
NEW_IMG_ID="$(docker image inspect -f '{{.Id}}' "$TARGET")"
if [[ "$(docker inspect -f '{{.Image}}' "$NAME")" == "$NEW_IMG_ID" ]] && wait_healthy "$NAME" "$ENV_PORT"; then
  log "already running $TARGET and healthy; nothing to do"
  echo "RESULT current_sha=$SHA previous_sha=$(state_get prev_sha)"; exit 0
fi

# ---- migrations: copy the missing files to $DEPLOY_PATH/migrations, apply them, THEN start any new container
# Additive/backward-compatible by policy; down-migrations are never run. Existing files are never overwritten.
PGUSER_="$(cenv "$NAME" POSTGRES_USER)"; PGDB_="$(cenv "$NAME" POSTGRES_DB)"
[[ -n "$PGUSER_" && -n "$PGDB_" ]] || die "POSTGRES_USER/POSTGRES_DB not found in $NAME environment"
exists "$PG_CONTAINER" || die "postgres container '$PG_CONTAINER' not found"
MIG_DEST="$DEPLOY_PATH/migrations"; mkdir -p "$MIG_DEST"
added=0
for f in "$HERE"/../../migrations/*.sql; do
  base="$(basename "$f")"
  if [[ ! -e "$MIG_DEST/$base" ]]; then
    install -m 644 "$f" "$MIG_DEST/$base"; log "migration file added: $base"; added=$((added + 1))
  elif ! cmp -s "$f" "$MIG_DEST/$base"; then
    log "WARNING: $base on the VPS differs from the repository; keeping the VPS copy"
  fi
done
log "migration files copied: $added (destination $MIG_DEST)"
export PSQL="docker exec -i $PG_CONTAINER psql -U $PGUSER_ -d $PGDB_"
export MIGRATIONS_DIR="$MIG_DEST"
# Production already has an unrelated public.schema_migrations (numeric versions), and ~/limen/run-migrations.sh
# records nothing, so this pipeline keeps its own table and demands a one-time, human-verified baseline.
export MIGRATIONS_TABLE="${MIGRATIONS_TABLE:-limen_schema_migrations}" REQUIRE_BASELINE=1
pending="$("$HERE/migrate.sh" pending)" || die "migration baseline missing: see docs/CI-CD.md, 'Baseline migrasi'"
if [[ -n "$pending" ]]; then
  log "pending migrations: $(echo "$pending" | tr '\n' ' ')"
  dump="$STATE/backups/pre-${SHA:0:12}-$(date -u +%Y%m%dT%H%M%SZ).dump"
  docker exec "$PG_CONTAINER" pg_dump -U "$PGUSER_" -d "$PGDB_" -Fc >"$dump" || { rm -f "$dump"; die "pre-migration backup failed"; }
  [[ -s "$dump" ]] || die "pre-migration backup is empty"
  log "backup written: $dump ($(du -h "$dump" | cut -f1))"
  # shellcheck disable=SC2012  # names are generated by this script
  { ls -1t "$STATE"/backups/*.dump 2>/dev/null | tail -n +6 | xargs -r rm -f --; } || true
  "$HERE/migrate.sh" apply
else
  log "no pending migrations"
fi

# ---- candidate: same config, no published ports, same network; proves image+env+DB+Redis -
log "starting candidate $CAND"
python3 "$HERE/clone_container.py" --source "$NAME" --image "$TARGET" --name "$CAND" --no-publish \
  --env-override "$ENV_OVERRIDE" --label "ci.limen.role=candidate" >/dev/null
trap 'docker rm -f "$CAND" >/dev/null 2>&1 || true; cleanup_tmp' EXIT
docker start "$CAND" >/dev/null
if ! wait_healthy "$CAND" "$ENV_PORT"; then
  diagnostics "$CAND"
  record candidate-FAILED "$SHA"
  die "candidate failed its health check; the running app was not touched"
fi
docker stop -t 20 "$CAND" >/dev/null; docker rm "$CAND" >/dev/null
trap cleanup_tmp EXIT
log "candidate healthy"

# ---- swap (recreate: the published host port is single-owner, so a few seconds of downtime) -
if exists "$PREV"; then docker rm "$PREV" >/dev/null; fi
state_set restart_policy "$RESTART"
state_set prev_container_id "$OLD_ID"; state_set prev_sha "$OLD_SHA"

NEW_ID=""
fail_swap() {
  trap - ERR INT TERM
  log "deploy failed: $1"
  record deploy-FAILED "$SHA"
  if [[ -n "$NEW_ID" ]] && exists "$NAME" && [[ "$(cid "$NAME")" == "$NEW_ID" ]]; then
    diagnostics "$NAME"
    docker stop -t 20 "$NAME" >/dev/null 2>&1 || true
    docker rm "$NAME" >/dev/null 2>&1 || true
  fi
  if exists "$PREV"; then
    swap_back "__none__" || { log "ROLLBACK FAILED - manual intervention needed; previous container is $PREV"; exit 2; }
  else
    # failed before the rename: the original container still carries its own name
    log "ROLLBACK: restarting the original container in place"
    docker start "$NAME" >/dev/null 2>&1 || true
    wait_healthy "$NAME" "$ENV_PORT" || { diagnostics "$NAME"; log "ROLLBACK FAILED - manual intervention needed"; exit 2; }
  fi
  exit 1
}
trap 'fail_swap "unexpected error at line $LINENO"' ERR
trap 'fail_swap "interrupted"' INT TERM

log "stopping $NAME (graceful, up to 30s)"
docker stop -t 30 "$NAME" >/dev/null
docker rename "$NAME" "$PREV"
docker update --restart=no "$PREV" >/dev/null     # must not come back by itself after a reboot

NEW_ID="$(python3 "$HERE/clone_container.py" --source "$PREV" --image "$TARGET" --name "$NAME" --restart "$RESTART" \
          --env-override "$ENV_OVERRIDE" \
          --label "ci.limen.sha=$SHA" ${VERSION:+--label "ci.limen.version=$VERSION"})"
docker start "$NAME" >/dev/null
wait_healthy "$NAME" "$ENV_PORT" || fail_swap "health check failed"
host_check || fail_swap "published port 127.0.0.1:$APP_PORT is not answering"
trap - ERR INT TERM

state_set current_sha "$SHA"
record deployed "$OLD_SHA -> $SHA ${VERSION}"
# keep the last 5 release dirs (migrations + scripts of recent deploys), never the one in use
# shellcheck disable=SC2012
{ ls -1dt "$DEPLOY_PATH"/releases/*/ 2>/dev/null | tail -n +6 | xargs -r rm -rf --; } || true
log "SUCCESS: $NAME runs $TARGET; previous container kept as $PREV (stopped) for rollback"
echo "RESULT current_sha=$SHA previous_sha=$OLD_SHA"
