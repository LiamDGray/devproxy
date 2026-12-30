#!/usr/bin/env bash
# Run the opt-in soak tests.
#
# Usage:
#   ./scripts/soak.sh          # normal run
#   ./scripts/soak.sh --race   # run with the race detector
#   DEVPROXY_SOAK_DURATION=10s ./scripts/soak.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export DEVPROXY_SOAK=1
export DEVPROXY_SOAK_DURATION="${DEVPROXY_SOAK_DURATION:-5s}"

case "${1:-}" in
  "") CGO_ENABLED=0 go test -run '^TestSoak' -v -count=1 -timeout=15m . ;;
  --race) CGO_ENABLED=1 CC="${CC:-cc}" go test -race -run '^TestSoak' -v -count=1 -timeout=15m . ;;
  --help|-h)
    sed -n '2,9p' "$0" | sed 's/^# \{0,1\}//'
    exit 0
    ;;
  *) echo "usage: $0 [--race]" >&2; exit 2 ;;
esac
