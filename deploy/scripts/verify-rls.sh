#!/usr/bin/env bash
# Backwards-compatible wrapper. The real script lives in backend/scripts so it
# can be executed from repositories that do not ship deploy/.
set -Eeuo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/../.." && pwd)"
exec env DRAGZ_WORKSPACE_DIR="$ROOT_DIR" \
  bash "$ROOT_DIR/backend/scripts/verify-rls.sh" "$@"
