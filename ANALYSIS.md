# Static, dynamic, and benchmark analysis

Snapshot taken **2026-12-30** with Go 1.26.12 on Linux/amd64 (Intel i7-7700HQ).
These are development signals, not a security audit or a production proof.

## Run it

```bash
./scripts/analyze.sh            # gofmt, vet, tests, coverage, shuffled tests
./scripts/analyze.sh --bench    # also run benchmarks
./scripts/analyze.sh --fuzz     # also run short fuzz campaigns
./scripts/analyze.sh --race     # also attempt go test -race (needs CGO/C headers)
./scripts/analyze.sh --all      # bench + fuzz + race
```

The suite uses isolated temporary HOME/XDG/cache directories in the recorded runs.
`staticcheck`, `govulncheck`, `golangci-lint`, and `gosec` are run automatically if they
are already installed; otherwise the script skips them with a message. Install the pinned
versions into `.tools/bin` with `./scripts/install_analysis_tools.sh`.

## Current results

| Analysis | Result |
| --- | --- |
| `gofmt` on tracked Go files | clean |
| `go vet ./...` | PASS |
| `go test ./...` | PASS (16.8s) |
| coverage (`go test -coverprofile`) | **78.8%** root package; **74.7%** total across packages (`demo/app` has no tests; `scripts/loadtest` is 16.2%) |
| `go test -shuffle=on -count=1 ./...` | PASS |
| `go test -race ./...` | PASS (~18.9s) with `CC=cc`; the default `gcc` wrapper in this environment lacked `stddef.h` |
| Fuzz `FuzzSanitizeName` (5s) | PASS; ~78,008 execs |
| Fuzz `FuzzRenderMarkdownSafeLinks` (5s) | PASS; ~83,021 execs |
| Fuzz `FuzzPrepareProxyRequest` (5s) | PASS; ~100,093 execs |
| Fuzz `FuzzDecodeJSONBody` (5s) | PASS; ~116,078 execs |
| Fuzz `FuzzValidateStateChanging` (5s) | PASS; ~59,885 execs |
| Fuzz `FuzzDecodeRouteList` (5s) | PASS; ~103,150 execs |
| Fuzz `FuzzIsAllowedHost` (5s) | PASS; ~58,399 execs |
| `govulncheck@v1.11.0` (Go 1.26.12) | **No vulnerabilities found.** Go toolchain upgrade resolved the prior 57 standard-library findings (issue #8). |
| staticcheck v0.8.2 | PASS |
| gosec v2.31.0 | PASS (16 documented `#nosec` annotations) |
| golangci-lint v2.16.0 | PASS (0 issues) |

## Benchmarks

Run with:

```bash
CGO_ENABLED=0 go test -run '^$' -bench . -benchmem ./...
```

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkReverseProxyGET` | 402,294 | 45,118 | 97 |
| `BenchmarkServeHTTPWithHealthCheck` | 683,628 | 51,994 | 177 |
| `BenchmarkRegistryUpsert` | 298,364 | 5,577 | 52 |
| `BenchmarkRegistryGet` | 5,293 | 384 | 4 |
| `BenchmarkRenderMarkdown` | 65,053 | 20,661 | 219 |

These are loopback microbenchmarks using `httptest`; they are useful for spotting relative
costs, not for comparing machines or claiming production throughput.

### What the numbers point at

- The full `ServeHTTP` path costs roughly **0.68ms** per request here, versus **0.40ms** for
  the reverse proxy alone. The difference includes the per-request health probe and the
  registry lookup. That suggests a short-lived health cache or background health state is
  worth evaluating if proxy latency becomes a priority. Cross-process registry safety and
  the current simple health semantics were prioritized in this pass.
- `RegistryUpsert` costs roughly **0.30ms** because it takes the cross-process lock,
  reloads, and atomically writes the registry. `RegistryGet` costs about **5µs**. That is
  the intended tradeoff after issue #3.
- The Markdown renderer takes about **0.065ms** for the sample document and is only on the
  headless documentation path.


## Soak tests

Run the opt-in soak pass with:

```bash
./scripts/soak.sh
./scripts/soak.sh --race
DEVPROXY_SOAK_DURATION=10s ./scripts/soak.sh
```

The pass covers repeated launch/stop cycles, the idle reaper, and concurrent registry
writers. Recorded run on Go 1.26.12/linux (2s registry duration):

- launch/stop + idle reaper: PASS in 0.12s; goroutines 2 -> 2
- registry contention: PASS in 2.04s; goroutines 2 -> 2
- race-detector run: PASS in 3.26s

The default suite skips these tests unless `DEVPROXY_SOAK=1` is set.


## Load test and profiles

Run the real-process load test with:

```bash
./scripts/loadtest.sh
LOADTEST_DURATION=30s LOADTEST_CONCURRENCY=40 ./scripts/loadtest.sh
```

The script builds `devproxy` and the demo app, starts a real `devproxy serve` with an
opt-in loopback `--pprof-addr`, and runs `scripts/loadtest` (standard-library Go) against
the proxied demo route. It writes CPU, heap, and trace profiles plus the load summary to
`.tools/loadtest-profiles/`.

Recorded run on Go 1.26.12/linux (10s, concurrency 10):

- 64,121 requests, 0 failures, 0 bad statuses, **6,410 req/s**
- p50 1.425ms, p90 2.465ms, p95 2.843ms, p99 3.642ms, max 7.388ms
- CPU profile: dominated by system calls and runtime scheduling; no single DevProxy
  function was in the top 15
- heap in-use: 3.59 MB
- artifacts: `.tools/loadtest-profiles/{cpu.pprof,heap.pprof,trace.out,load.txt,cpu-top.txt,heap-top.txt}`

The in-process benchmark still points to the per-request backend health probe as the
main DevProxy-specific latency cost (0.68ms full path vs 0.40ms proxy-only). The load
test found no failures or correctness regression; further health-check caching remains
an optimization opportunity, not a correctness blocker.

## Additional analyses worth running later

Tracked as repository issues:

- **#12:** publish an SBOM and sign release artifacts.
- **#13:** Windows launcher runtime support and coverage.

`scheduled/long-running fuzzing` now runs through `.github/workflows/fuzz.yml`.

GitHub Actions now runs the test suite on macOS and Windows (Windows launcher shell tests
skip under #13) plus the race detector and `govulncheck` on Linux. The recorded demo was
run on Linux.

## Code

- [`benchmark_test.go`](benchmark_test.go)
- [`fuzz_test.go`](fuzz_test.go)
- [`main_pprof_test.go`](main_pprof_test.go)
- [`soak_test.go`](soak_test.go)
- [`scripts/analyze.sh`](scripts/analyze.sh)
- [`scripts/loadtest.sh`](scripts/loadtest.sh)
- [`scripts/loadtest/main.go`](scripts/loadtest/main.go)
- [`scripts/soak.sh`](scripts/soak.sh)
