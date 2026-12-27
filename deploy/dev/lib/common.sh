#!/usr/bin/env bash
# Shared helpers for the local development scripts in deploy/dev/.
# Source-only, never executed directly. On Windows, run these scripts inside
# WSL2 (or use the PowerShell/.bat wrappers for the frontend dev server).

set -Eeuo pipefail

trap 'status=$?; printf "  xx%s error at %s:%s (exit %s)\n" "${C_RED:-}" "${BASH_SOURCE[0]:-$0}" "$LINENO" "$status" >&2; exit "$status"' ERR

LIB_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DEV_DIR="$(cd "$LIB_DIR/.." && pwd)"
DEPLOY_DIR="$(cd "$DEV_DIR/.." && pwd)"
ROOT_DIR="$(cd "$DEPLOY_DIR/.." && pwd)"
BACKEND_DIR="$ROOT_DIR/backend"
WEB_DIR="$ROOT_DIR/frontend/admin"

# ---------------------------------------------------------------------------
# output
# ---------------------------------------------------------------------------
if [ -t 1 ] && [ "${NO_COLOR:-}" = "" ]; then
  C_DIM=$'\033[2m'; C_RED=$'\033[31m'; C_GRN=$'\033[32m'
  C_YEL=$'\033[33m'; C_CYN=$'\033[36m'; C_RST=$'\033[0m'
else
  C_DIM=""; C_RED=""; C_GRN=""; C_YEL=""; C_CYN=""; C_RST=""
fi

log()  { printf '%s==>%s %s\n' "$C_CYN" "$C_RST" "$*"; }
ok()   { printf '%s  ok%s %s\n' "$C_GRN" "$C_RST" "$*"; }
warn() { printf '%s  !!%s %s\n' "$C_YEL" "$C_RST" "$*" >&2; }
die()  { printf '%s  xx%s %s\n' "$C_RED" "$C_RST" "$*" >&2; exit 1; }
note() { printf '%s     %s%s\n' "$C_DIM" "$*" "$C_RST"; }

# ---------------------------------------------------------------------------
# prerequisites
# ---------------------------------------------------------------------------
[ "$(uname -s)" = "Linux" ] \
  || die "Linux only; on Windows run this script inside WSL2"

COMPOSE_BIN=(docker compose)
detect_compose() {
  command -v docker >/dev/null 2>&1 || die "docker not found in PATH"
  docker compose version >/dev/null 2>&1 \
    || die "docker compose not found — install Docker Engine/Desktop with the Compose plugin"
}

require_docker() {
  command -v docker >/dev/null 2>&1 || die "docker not found in PATH"
  docker info >/dev/null 2>&1 \
    || die "docker daemon is not running — start Docker Engine/Desktop and retry"
  detect_compose
}

# ---------------------------------------------------------------------------
# compose wrapper (local dev infrastructure only: postgres + redis)
# ---------------------------------------------------------------------------
# run_compose <file> [<file>...] -- <compose args...>
#   run_compose docker-compose.dev-infra.yml -- up -d
# File names are resolved against deploy/compose/ so the scripts work from any
# cwd; absolute paths pass through unchanged.
run_compose() {
  detect_compose
  local -a files=()
  while [ "$#" -gt 0 ] && [ "$1" != "--" ]; do
    case "$1" in
      /*) files+=(-f "$1") ;;
      *)            files+=(-f "$COMPOSE_DIR/$1") ;;
    esac
    shift
  done
  [ "$#" -gt 0 ] || die "run_compose: missing '--' separator"
  shift
  "${COMPOSE_BIN[@]}" --project-directory "$DEPLOY_DIR" "${files[@]}" "$@"
}

COMPOSE_DIR="$DEPLOY_DIR/compose"
INFRA_FILES=(docker-compose.dev-infra.yml)
