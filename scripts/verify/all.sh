#!/usr/bin/env bash
# Canonical verification pipeline for every task, harness, and chat session.
# Run via `make verify-all`. One command, one exit status, no omissions.
# Prerequisites: Pixi toolchain on PATH (the Makefile exports it), a reachable
# Docker daemon for Testcontainers, and the task's gate name in GATE (default G4).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

for p in "${HOME}/.local/bin" "${GOPATH:-${HOME}/go}/bin" \
         "${PIXI_HOME:-${HOME}/.pixi}/bin" "${ROOT}/.pixi/envs/default/bin"; do
  if [[ -d "$p" && ":${PATH}:" != *":${p}:"* ]]; then
    export PATH="${p}:${PATH}"
  fi
done

command -v go >/dev/null 2>&1 || { echo "missing tool: go toolchain" >&2; exit 1; }
command -v docker >/dev/null 2>&1 || { echo "missing tool: docker client" >&2; exit 1; }

# The docs require a daemon, not just the Pixi-provided client.
server_version="$(docker info --format '{{.ServerVersion}}' 2>/dev/null || true)"
if [[ -z "$server_version" ]]; then
  echo "docker daemon unreachable: docker info has no Server section" >&2
  exit 1
fi
echo "Docker daemon: ${server_version}"

./scripts/dev/setup.sh --check

echo "== unit =="
./scripts/test/unit.sh
echo "== integration (uncached Testcontainers) =="
./scripts/test/integration.sh -- -count=1
echo "== contract =="
./scripts/test/contract.sh
echo "== race suite =="
CGO_ENABLED=1 CC="${CC:-clang}" go test -race -count=1 ./...
echo "== lint and nil safety =="
make lint
make nilaway

gate="${GATE:-G4}"
if [[ -n "$gate" ]]; then
  echo "== gate ${gate} =="
  ./tasks/scripts/gate-check.sh "$gate"
fi

echo "== SDD structural checks =="
python3 tasks/scripts/check-tasks.py --format --graph --sdd --specs --events --codes

echo "Canonical verification passed (gate=${gate})"
