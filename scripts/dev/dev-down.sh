#!/usr/bin/env bash
# Stop the core dependency set for local development (E00-T04).
# Usage: ./scripts/dev/dev-down.sh [-- <extra docker compose args>]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

for p in "${HOME}/.local/bin" "${GOPATH:-${HOME}/go}/bin" "${PIXI_HOME:-${HOME}/.pixi}/bin" "${ROOT}/.pixi/envs/default/bin"; do
  if [[ -d "$p" && ":${PATH}:" != *":${p}:"* ]]; then
    export PATH="${p}:${PATH}"
  fi
done

exec docker compose \
  -f deployments/docker/docker-compose.yml \
  down "$@"
