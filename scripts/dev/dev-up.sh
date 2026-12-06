#!/usr/bin/env bash
# Start a selected Compose group (default: ha).
set -euo pipefail

exec bash "$(dirname "${BASH_SOURCE[0]}")/compose-stack.sh" up "$@"
