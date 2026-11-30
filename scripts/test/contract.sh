#!/usr/bin/env bash
# Consumer-driven contract tests (Pact) (E00-T07; broker wiring arrives in E16).
# Usage: ./scripts/test/contract.sh [-- <extra go test args>]
set -euo pipefail

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  echo "Usage: ./scripts/test/contract.sh [-- <extra go test args>]"
  echo "Runs: go test ./test/contract/..."
  exit 0
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

for p in "${HOME}/.local/bin" "${GOPATH:-${HOME}/go}/bin" "${PIXI_HOME:-${HOME}/.pixi}/bin" "${ROOT}/.pixi/envs/default/bin"; do
  if [[ -d "$p" && ":${PATH}:" != *":${p}:"* ]]; then
    export PATH="${p}:${PATH}"
  fi
done

command -v go >/dev/null 2>&1 || { echo "missing tool: go toolchain (https://go.dev/dl/)" >&2; exit 1; }

if ! find test/contract -name "*.go" 2>/dev/null | grep -q .; then
  echo "no contract test packages in test/contract/... yet (arriving in E16)"
  exit 0
fi

exec go test ./test/contract/... "$@"
