#!/usr/bin/env bash
# Static checks by default; --live creates a disposable Docker project.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
# shellcheck source=scripts/dev/compose-stack.sh
source scripts/dev/compose-stack.sh

parent=deployments/docker/compose.stack.yml
legacy=deployments/docker/docker-compose.citus-patroni.yml

expected_up() {
  local cli=$1 stack=$2 service_list=$3
  if [[ "$stack" == ha ]]; then
    printf '%s -f %s build citus-coordinator\n' "$cli" "$parent"
    printf '%s -f %s up -d --no-build %s\n' "$cli" "$parent" "$service_list"
  else
    printf '%s -f %s up -d %s\n' "$cli" "$parent" "$service_list"
  fi
}

assert_selection() {
  local cli=$1 stack=$2 service_list=$3 expected target actual
  for target in up down logs; do
    case "$target" in
      up) expected=$(expected_up "$cli" "$stack" "$service_list") ;;
      down) expected="$cli -f $parent stop $service_list" ;;
      logs) expected="$cli -f $parent logs -f $service_list" ;;
    esac
    actual=$(STACK="$stack" "./scripts/dev/dev-$target.sh")
    [[ "$actual" == "$expected" ]]
  done
}

assert_cli_selection() (
  local cli=$1 ha stack output
  docker() {
    if [[ "$*" == 'compose version' ]]; then
      [[ "$TEST_COMPOSE_CLI" == 'docker compose' ]]
    else
      printf 'docker %s\n' "$*"
    fi
  }
  docker-compose() {
    [[ "$*" == version ]] || printf 'docker-compose %s\n' "$*"
  }
  export -f docker docker-compose
  export TEST_COMPOSE_CLI=$cli
  if docker compose version; then
    [[ "$cli" == 'docker compose' ]]
  else
    [[ "$cli" == docker-compose ]]
    docker-compose version
  fi
  ha='etcd1 etcd2 etcd3 citus-coordinator citus-coordinator-standby citus-worker1 citus-worker1-standby citus-worker2 citus-worker2-standby citus-init'
  assert_selection "$cli" ha "$ha"
  assert_selection "$cli" nats nats
  assert_selection "$cli" redpanda 'redpanda-1 redpanda-console'
  [[ "$(env -u STACK ./scripts/dev/dev-up.sh)" == "$(expected_up "$cli" ha "$ha")" ]]
  for stack in '' unknown 'nats redpanda'; do
    if output=$(STACK="$stack" ./scripts/dev/dev-up.sh 2>&1); then
      echo "Unexpected success for STACK=$stack" >&2
      exit 1
    fi
    [[ "$output" == 'Invalid STACK '* ]]
  done
)

assert_cli_selection 'docker compose'
assert_cli_selection docker-compose
select_compose_cli "$PWD"
legacy_model=$("${compose_cli[@]}" -f "$legacy" config --format json)
parent_model=$("${compose_cli[@]}" -f "$parent" config --format json)
python3 -c '
import json, sys
legacy, parent = map(json.loads, sys.argv[1:])
assert legacy["name"] == parent["name"] == "go-template-citus-patroni"
assert set(parent["services"]) - set(legacy["services"]) == {"nats", "redpanda-1", "redpanda-console"}
assert len(legacy["services"]) == 10
assert len(legacy["volumes"]) == 9
for name, service in legacy["services"].items():
    assert parent["services"][name] == service, name
for key in ("networks", "volumes"):
    assert parent[key] == legacy[key], key
patroni = [svc for svc in legacy["services"].values() if "build" in svc]
assert len(patroni) == 6
assert {svc["image"] for svc in patroni} == {"go-template-citus-patroni:14.2.0-patroni-4.1.5"}
assert all(svc["pull_policy"] == "never" for svc in patroni)
assert all(not any(c.isspace() for c in arg)
           for arg in parent["services"]["redpanda-1"]["command"])
' "$legacy_model" "$parent_model"
echo 'Compose model and command selection passed.'

case "${1-}" in
  '') exit 0 ;;
  --live) ;;
  *) echo 'Usage: compose-modular.sh [--live]' >&2; exit 2 ;;
esac

project="e17t05-check-$(date +%s)-$$"
project_label="label=com.docker.compose.project=$project"
fixture_volume="${project}_wrong-owner"
fixture_image="$project-patroni:live"
redpanda_volume=

resources_absent() {
  local containers volumes networks images named_volumes named_network
  containers=$(docker ps -aq --filter "$project_label") || return 1
  volumes=$(docker volume ls -q --filter "$project_label") || return 1
  networks=$(docker network ls -q --filter "$project_label") || return 1
  images=$(docker image ls -q --filter "reference=$fixture_image") || return 1
  named_volumes=$(docker volume ls -q --filter "name=${project}_") || return 1
  named_network=$(docker network ls -q --filter "name=${project}_default") || return 1
  [[ -z "$containers$volumes$networks$images$named_volumes$named_network" ]] || return 1
  if [[ -n "$redpanda_volume" ]]; then
    named_volumes=$(docker volume ls -q --filter "name=$redpanda_volume") || return 1
    [[ -z "$named_volumes" ]] || return 1
  fi
}

if ! resources_absent; then
  echo "Refusing to use existing project $project" >&2
  exit 1
fi

# Use an in-memory copy with no fixed global container names or published ports.
# Compose still uses service DNS and the same mount points with scoped volumes.
isolated=$("${compose_cli[@]}" -p "$project" -f "$parent" config --format json | python3 -c '
import json, sys
model = json.load(sys.stdin)
for service in model["services"].values():
    service.pop("container_name", None)
    service.pop("ports", None)
    if "build" in service:
        service["image"] = sys.argv[1]
json.dump(model, sys.stdout)
' "$fixture_image")
compose() { "${compose_cli[@]}" -p "$project" -f - "$@" <<< "$isolated"; }
cleanup() {
  local status=$1 cleanup_status=0
  if (( status != 0 )); then
    compose ps -a || true
    compose logs --tail=20 || true
  fi
  compose down --volumes || cleanup_status=1
  if [[ -n "$(docker volume ls -q --filter "name=$fixture_volume" --filter "$project_label")" ]]; then
    docker volume rm "$fixture_volume" || cleanup_status=1
  fi
  if [[ -n "$(docker image ls -q --filter "reference=$fixture_image")" ]]; then
    docker image rm "$fixture_image" || cleanup_status=1
  fi
  if (( cleanup_status != 0 )) || ! resources_absent; then
    echo "Cleanup failed for disposable project $project" >&2
    exit 1
  fi
  printf 'Disposable project %s and its volumes and local image were removed.\n' "$project"
  exit "$status"
}
trap 'cleanup "$?"' EXIT

compose up -d --wait --wait-timeout 180 nats redpanda-1 redpanda-console
redpanda_id=$(compose ps -q redpanda-1)
redpanda_volume=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/var/lib/redpanda/data"}}{{.Name}}{{end}}{{end}}' "$redpanda_id")
[[ -n "$redpanda_volume" ]]
compose exec -T nats wget -qO- http://127.0.0.1:8222/healthz
compose exec -T redpanda-1 rpk cluster health
broker_metadata=$(compose exec -T redpanda-1 rpk cluster info -X brokers=redpanda-1:29092)
[[ "$broker_metadata" == *redpanda-1*29092* ]]

# Prove the real entry point rejects a nonempty, wrong-owner volume without
# repairing it. This volume is scoped to the disposable test project.
compose build citus-coordinator
docker volume create --label "com.docker.compose.project=$project" "$fixture_volume"
mount="type=volume,src=$fixture_volume,dst=/var/lib/postgresql/data,volume-nocopy"
docker run --rm --mount "$mount" --entrypoint sh "$fixture_image" \
  -ec 'touch /var/lib/postgresql/data/sentinel'
if rejection=$(docker run --rm --mount "$mount" "$fixture_image" 2>&1); then
  echo 'Patroni accepted a nonempty volume with unexpected ownership.' >&2
  exit 1
fi
[[ "$rejection" == 'Refusing to change ownership '* ]]
docker run --rm --mount "$mount,readonly" --entrypoint sh "$fixture_image" \
  -ec 'test "$(stat -c %u:%g /var/lib/postgresql/data)" = 0:0; test -f /var/lib/postgresql/data/sentinel'

ha=(etcd1 etcd2 etcd3 citus-coordinator citus-coordinator-standby
  citus-worker1 citus-worker1-standby citus-worker2 citus-worker2-standby)
compose up -d --no-build --wait --wait-timeout 240 "${ha[@]}"
sql_primary() {
  timeout 30 "${compose_cli[@]}" -p "$project" -f - exec -T -e PGPASSWORD=postgres_pw \
    citus-coordinator psql \
    'host=citus-coordinator,citus-coordinator-standby user=postgres dbname=postgres target_session_attrs=read-write connect_timeout=2' \
    -XAtq -v ON_ERROR_STOP=1 -c "$1" <<< "$isolated"
}
for run in 1 2; do
  compose up -d citus-init
  init_id=$(compose ps -aq citus-init)
  [[ "$(timeout 180 docker wait "$init_id")" == 0 ]]
  [[ "$(sql_primary "SELECT count(*) FROM pg_dist_node WHERE groupid > 0 AND noderole = 'primary' AND isactive")" == 2 ]]
  printf 'Citus initialization run %s registered exactly two active worker groups.\n' "$run"
done
endpoints=http://etcd1:2379,http://etcd2:2379,http://etcd3:2379
compose exec -T etcd1 etcdctl --endpoints="$endpoints" endpoint health

# Use disposable sentinels to prove data remains after stop/start.
compose exec -T etcd1 etcdctl put /e17t05/check persisted
sql_primary "CREATE TABLE compose_modular_check (value text); INSERT INTO compose_modular_check VALUES ('persisted')"
compose stop citus-init "${ha[@]}"
[[ -n "$(compose ps -q --status running nats)" ]]
[[ -n "$(compose ps -q --status running redpanda-1)" ]]
compose up -d --no-build --wait --wait-timeout 240 "${ha[@]}"
[[ "$(compose exec -T etcd1 etcdctl get /e17t05/check --print-value-only)" == persisted ]]
[[ "$(sql_primary 'SELECT value FROM compose_modular_check')" == persisted ]]
compose exec -T -u postgres citus-coordinator sh -ec "
  test \"\$(stat -c %a /run/citus-pgpass)\" = 700
  test \"\$(stat -c %a /run/citus-pgpass/pgpass)\" = 600
  test \"\$(find /run/citus-pgpass -type f)\" = /run/citus-pgpass/pgpass
  test -z \"\$(find /tmp -maxdepth 1 -name 'citus-pgpass.*' -print -quit)\"
"

leader=citus-coordinator
standby=citus-coordinator-standby
if ! compose exec -T "$leader" curl -fsS http://localhost:8008/primary; then
  leader=citus-coordinator-standby
  standby=citus-coordinator
fi
compose exec -T "$leader" curl -fsS http://localhost:8008/primary
compose stop "$leader"
for (( attempt=0; attempt<60; attempt++ )); do
  if compose exec -T "$standby" curl -fsS http://localhost:8008/primary; then
    [[ "$(compose exec -T -u postgres "$standby" psql -XAtq -d postgres -c 'SELECT value FROM compose_modular_check')" == persisted ]]
    echo 'Isolated Compose startup, persistence and coordinator failover passed.'
    trap - EXIT
    cleanup 0
  fi
  sleep 2
done
echo 'Coordinator standby was not promoted.' >&2
exit 1
