#!/usr/bin/env bash
# Build the 5 service binaries into bin/ (E00-T07), stamping each with the
# release version from scripts/build/version.sh so local builds carry the
# same identity scheme as CI (E00-T07-R05).
# Usage: ./scripts/build/build-all.sh [-- <extra go build args>]
set -euo pipefail

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  echo "Usage: ./scripts/build/build-all.sh [-- <extra go build args>]"
  echo "Builds rest-api, grpc-api, graphql-api, cron, consumer into bin/."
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

mkdir -p bin
VERSION="$("$(dirname "${BASH_SOURCE[0]}")/version.sh")"
echo "build-all: stamping version $VERSION"
for b in rest-api grpc-api graphql-api cron consumer; do
  go build -ldflags "-X main.version=$VERSION" "$@" -o "bin/$b" "./cmd/$b"
done
