#!/usr/bin/env bash
# Shared by the developer commands and Compose verification.
select_compose_cli() {
  local root=$1 p
  for p in "${HOME}/.local/bin" "${GOPATH:-${HOME}/go}/bin" \
           "${PIXI_HOME:-${HOME}/.pixi}/bin" "${root}/.pixi/envs/default/bin"; do
    if [[ -d "$p" && ":${PATH}:" != *":${p}:"* ]]; then
      export PATH="${p}:${PATH}"
    fi
  done

  if docker compose version >/dev/null 2>&1; then
    compose_cli=(docker compose)
  elif docker-compose version >/dev/null 2>&1; then
    compose_cli=(docker-compose)
  else
    echo 'Docker Compose not found; install the plugin or run make setup for the standalone CLI.' >&2
    return 1
  fi
}

compose_stack_main() {
  local root
  local -a services operation
  root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
  cd "$root"

  if (( $# != 1 )); then
    echo 'Usage: set STACK=ha, nats, or redpanda and use dev-up, dev-down, or dev-logs without arguments.' >&2
    return 2
  fi

  case "${STACK-ha}" in
    ha)
      services=(etcd1 etcd2 etcd3 citus-coordinator citus-coordinator-standby
        citus-worker1 citus-worker1-standby citus-worker2 citus-worker2-standby citus-init)
      ;;
    nats) services=(nats) ;;
    redpanda) services=(redpanda-1 redpanda-console) ;;
    *)
      printf 'Invalid STACK %q: choose ha, nats, or redpanda.\n' "$STACK" >&2
      return 2
      ;;
  esac

  case "$1" in
    up) operation=(up -d) ;;
    down) operation=(stop) ;;
    logs) operation=(logs -f) ;;
    *) return 2 ;;
  esac
  select_compose_cli "$root"

  local -a compose=("${compose_cli[@]}" -f deployments/docker/compose.stack.yml)
  if [[ "$1" == up && "${STACK-ha}" == ha ]]; then
    "${compose[@]}" build citus-coordinator
    operation+=(--no-build)
  fi
  "${compose[@]}" "${operation[@]}" "${services[@]}"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  set -euo pipefail
  compose_stack_main "$@"
fi
