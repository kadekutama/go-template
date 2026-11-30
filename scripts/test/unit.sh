#!/usr/bin/env bash
# Fast unit tests: domain + application + pkg (E00-T07) + mirror suites (E02-T09).
# Usage: ./scripts/test/unit.sh [-- <extra go test args>]
set -euo pipefail

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  echo "Usage: ./scripts/test/unit.sh [-- <extra go test args>]"
  echo "Runs: go test ./internal/... ./pkg/... ./test/unit/..."
  exit 0
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

# Ensure workspace Pixi, global Pixi, Go bin, and local bin are on PATH for non-login shells
for p in "${HOME}/.local/bin" "${GOPATH:-${HOME}/go}/bin" "${PIXI_HOME:-${HOME}/.pixi}/bin" "${ROOT}/.pixi/envs/default/bin"; do
  if [[ -d "$p" && ":${PATH}:" != *":${p}:"* ]]; then
    export PATH="${p}:${PATH}"
  fi
done

command -v go >/dev/null 2>&1 || { echo "missing tool: go toolchain (https://go.dev/dl/)" >&2; exit 1; }

if [[ -z "${CC:-}" ]]; then
  if command -v clang >/dev/null 2>&1; then
    export CC=clang
  elif command -v gcc >/dev/null 2>&1; then
    export CC=gcc
  fi
fi

if [ -z "$(find internal pkg -name "*.go" -print -quit 2>/dev/null)" ]; then
  echo "no test packages in internal/... or pkg/... yet (arriving in E01+)"
  exit 0
fi

exec go test ./internal/... ./pkg/... ./test/unit/... "$@"
