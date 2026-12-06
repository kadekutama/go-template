#!/usr/bin/env bash
# Stop only the selected Compose group; leave its containers and data attached.
set -euo pipefail

exec bash "$(dirname "${BASH_SOURCE[0]}")/compose-stack.sh" down "$@"
