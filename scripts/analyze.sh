#!/usr/bin/env bash
# Run the repeatable static/dynamic analysis suite.
#
# Usage:
#   ./scripts/analyze.sh            # gofmt, vet, tests, coverage, shuffled tests
#   ./scripts/analyze.sh --bench    # also run Go benchmarks
#   ./scripts/analyze.sh --fuzz     # also run short fuzz campaigns
#   ./scripts/analyze.sh --race     # also attempt go test -race (needs CGO/C headers)
#   ./scripts/analyze.sh --all      # bench + fuzz + race
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
if [ -d "$ROOT/.tools/bin" ]; then
  export PATH="$ROOT/.tools/bin:$PATH"
fi
MODE="${1:-}"
case "$MODE" in
  ""|--bench|--fuzz|--race|--all) ;;
  --help|-h)
    sed -n '2,9p' "$0" | sed 's/^# \{0,1\}//'
    exit 0
    ;;
  *)
    echo "usage: $0 [--bench|--fuzz|--race|--all]" >&2
    exit 2
    ;;
esac

WORK_TMP="$(mktemp -d "${TMPDIR:-/tmp}/devproxy-analysis.XXXXXX")"
trap 'rm -rf "$WORK_TMP"' EXIT

echo "== gofmt =="
go_files="$(find . -path ./.git -prune -o -path ./.tools -prune -o -name '*.go' -print)"
if [ -n "$go_files" ]; then
  unformatted="$(printf '%s\n' "$go_files" | xargs gofmt -l)"
else
  unformatted=""
fi
if [ -n "$unformatted" ]; then
  printf '%s\n' "$unformatted"
  exit 1
fi
echo "clean"

echo "== go vet =="
CGO_ENABLED=0 go vet ./...

echo "== tests =="
CGO_ENABLED=0 go test ./...

echo "== coverage =="
CGO_ENABLED=0 go test -coverprofile="$WORK_TMP/cover.out" ./...
go tool cover -func="$WORK_TMP/cover.out" | tail -1

echo "== shuffled tests =="
CGO_ENABLED=0 go test -shuffle=on -count=1 ./...

for tool in staticcheck govulncheck golangci-lint gosec; do
  if command -v "$tool" >/dev/null 2>&1; then
    echo "== $tool =="
    case "$tool" in
      staticcheck) CGO_ENABLED=0 staticcheck ./... ;;
      govulncheck) CGO_ENABLED=0 govulncheck ./... ;;
      golangci-lint) CGO_ENABLED=0 golangci-lint run --timeout 5m ;;
      gosec) CGO_ENABLED=0 gosec -exclude-dir=.tools ./... ;;
    esac
  else
    echo "== $tool == (not installed; skipped)"
  fi
done

if [ "$MODE" = "--bench" ] || [ "$MODE" = "--all" ]; then
  echo "== benchmarks =="
  CGO_ENABLED=0 go test -run '^$' -bench . -benchmem ./...
fi

if [ "$MODE" = "--fuzz" ] || [ "$MODE" = "--all" ]; then
  echo "== fuzz =="
  for target in FuzzSanitizeName FuzzRenderMarkdownSafeLinks FuzzPrepareProxyRequest FuzzDecodeJSONBody FuzzValidateStateChanging FuzzDecodeRouteList FuzzIsAllowedHost; do
    echo "-- $target --"
    CGO_ENABLED=0 go test -run '^$' -fuzz "^${target}$" -fuzztime=5s .
  done
fi

if [ "$MODE" = "--race" ] || [ "$MODE" = "--all" ]; then
  echo "== race detector =="
  CGO_ENABLED=1 CC="${CC:-cc}" go test -race ./...
fi
