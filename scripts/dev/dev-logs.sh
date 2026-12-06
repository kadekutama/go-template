#!/usr/bin/env bash
# Follow logs for the selected Compose group (default: ha).
set -euo pipefail

exec bash "$(dirname "${BASH_SOURCE[0]}")/compose-stack.sh" logs "$@"
