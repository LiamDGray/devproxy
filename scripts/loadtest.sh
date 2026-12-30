#!/usr/bin/env bash
# Run a real devproxy serve process under HTTP load and capture pprof profiles.
#
# Usage:
#   ./scripts/loadtest.sh
#   LOADTEST_DURATION=30s LOADTEST_CONCURRENCY=40 ./scripts/loadtest.sh
#
# Profiles and load output are written to .tools/loadtest-profiles.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export CGO_ENABLED=0

for tool in go curl; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "loadtest: required tool not found: $tool" >&2
    exit 1
  fi
done

build_dir="${LOADTEST_BUILD_DIR:-$ROOT/.tools/loadtest-build}"
profile_dir="${LOADTEST_PROFILE_DIR:-$ROOT/.tools/loadtest-profiles}"
concurrency="${LOADTEST_CONCURRENCY:-20}"
duration="${LOADTEST_DURATION:-15s}"
cpu_seconds="${LOADTEST_CPU_SECONDS:-10}"
trace_seconds="${LOADTEST_TRACE_SECONDS:-5}"

mkdir -p "$ROOT/.tools" "$build_dir" "$profile_dir"
run_dir="$(mktemp -d "$ROOT/.tools/loadtest-run.XXXXXX")"
demo_pid=""
proxy_pid=""
cpu_pid=""
trace_pid=""

cleanup() {
  for pid in "$cpu_pid" "$trace_pid" "$proxy_pid" "$demo_pid"; do
    if [ -n "$pid" ]; then
      kill "$pid" 2>/dev/null || true
    fi
  done
  for pid in "$cpu_pid" "$trace_pid" "$proxy_pid" "$demo_pid"; do
    if [ -n "$pid" ]; then
      wait "$pid" 2>/dev/null || true
    fi
  done
  rm -rf "$run_dir"
}
trap cleanup EXIT

go build -o "$build_dir/devproxy" .
go build -o "$build_dir/demo-app" ./demo/app

routes="$run_dir/routes.json"
backend_port="$("$build_dir/devproxy" alloc loadtest --config "$routes" --health /health)"
proxy_port="$("$build_dir/devproxy" alloc loadtest-proxy --config "$routes" --health /health)"
pprof_port="$("$build_dir/devproxy" alloc loadtest-pprof --config "$routes" --health /health)"

"$build_dir/demo-app" --port "$backend_port" >"$run_dir/demo.log" 2>&1 &
demo_pid=$!
"$build_dir/devproxy" serve --port "$proxy_port" --config "$routes" --pprof-addr "127.0.0.1:$pprof_port" >"$run_dir/proxy.log" 2>&1 &
proxy_pid=$!

ready=0
for _ in $(seq 1 100); do
  if curl -fsS "http://127.0.0.1:$backend_port/health" >/dev/null 2>&1 \
    && curl -fsS "http://127.0.0.1:$proxy_port/loadtest/health" >/dev/null 2>&1 \
    && curl -fsS "http://127.0.0.1:$pprof_port/debug/pprof/" >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then
  echo "loadtest: servers did not become ready" >&2
  sed -n '1,80p' "$run_dir/demo.log" >&2 || true
  sed -n '1,80p' "$run_dir/proxy.log" >&2 || true
  exit 1
fi

for _ in 1 2 3 4 5; do
  curl -fsS "http://127.0.0.1:$proxy_port/loadtest/" >/dev/null
done

curl -fsS "http://127.0.0.1:$pprof_port/debug/pprof/profile?seconds=$cpu_seconds" -o "$profile_dir/cpu.pprof" &
cpu_pid=$!
curl -fsS "http://127.0.0.1:$pprof_port/debug/pprof/trace?seconds=$trace_seconds" -o "$profile_dir/trace.out" &
trace_pid=$!

set +e
go run ./scripts/loadtest \
  -url "http://127.0.0.1:$proxy_port/loadtest/" \
  -concurrency "$concurrency" \
  -duration "$duration" | tee "$profile_dir/load.txt"
load_status=${PIPESTATUS[0]}
set -e

wait "$cpu_pid"
cpu_pid=""
wait "$trace_pid"
trace_pid=""
curl -fsS "http://127.0.0.1:$pprof_port/debug/pprof/heap" -o "$profile_dir/heap.pprof"

go tool pprof -top -nodecount=15 "$build_dir/devproxy" "$profile_dir/cpu.pprof" | tee "$profile_dir/cpu-top.txt"
go tool pprof -top -nodecount=15 "$build_dir/devproxy" "$profile_dir/heap.pprof" | tee "$profile_dir/heap-top.txt"

echo "loadtest: profiles in $profile_dir"
echo "loadtest: inspect CPU with: go tool pprof $build_dir/devproxy $profile_dir/cpu.pprof"
echo "loadtest: inspect trace with: go tool trace $profile_dir/trace.out"
exit "$load_status"
