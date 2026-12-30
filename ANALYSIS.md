# Static, dynamic, and benchmark analysis

Snapshot taken **2026-12-30** with Go 1.23.2 on Linux/amd64 (Intel i7-7700HQ).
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
are already installed; otherwise the script skips them with a message.

## Current results

| Analysis | Result |
| --- | --- |
| `gofmt -l .` | clean |
| `go vet ./...` | PASS |
| `go test ./...` | PASS (14.9s) |
| coverage (`go test -coverpkg=./...`) | **78.2%** of statements across packages |
| `go test -shuffle=on -count=1 ./...` | PASS |
| `go test -race ./...` | PASS (16.3s) with `CC=cc`; the default `gcc` wrapper in this environment lacked `stddef.h` |
| Fuzz `FuzzSanitizeName` (5s) | PASS; ~49,801 execs |
| Fuzz `FuzzRenderMarkdownSafeLinks` (5s) | PASS; ~61,679 execs |
| Fuzz `FuzzPrepareProxyRequest` (5s) | PASS; ~78,817 execs |
| Fuzz `FuzzDecodeJSONBody` (5s) | PASS; ~85,825 execs |
| Fuzz `FuzzValidateStateChanging` (5s) | PASS; ~42,673 execs |
| Fuzz `FuzzDecodeRouteList` (5s) | PASS; ~80,981 execs |
| Fuzz `FuzzIsAllowedHost` (5s) | PASS; ~62,518 execs |
| `govulncheck@v1.1.4` (Go 1.23.2) | **findings**: 57 reachable standard-library vulnerabilities; tracked in issue #8 |
| staticcheck / govulncheck / golangci-lint / gosec | not installed in the analysis script; issue #9 (govulncheck was run manually) |

## Benchmarks

Run with:

```bash
CGO_ENABLED=0 go test -run '^$' -bench . -benchmem ./...
```

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkReverseProxyGET` | 452,894 | 45,466 | 101 |
| `BenchmarkServeHTTPWithHealthCheck` | 844,703 | 52,159 | 188 |
| `BenchmarkRegistryUpsert` | 346,838 | 5,705 | 55 |
| `BenchmarkRegistryGet` | 10,351 | 456 | 7 |
| `BenchmarkRenderMarkdown` | 122,272 | 20,646 | 221 |

These are loopback microbenchmarks using `httptest`; they are useful for spotting relative
costs, not for comparing machines or claiming production throughput.

### What the numbers point at

- The full `ServeHTTP` path costs roughly **0.84ms** per request here, versus **0.45ms** for
  the reverse proxy alone. The difference includes the per-request health probe and the
  registry lookup. That suggests a short-lived health cache or background health state is
  worth evaluating if proxy latency becomes a priority. Cross-process registry safety and
  the current simple health semantics were prioritized in this pass.
- `RegistryUpsert` costs roughly **0.35ms** because it takes the cross-process lock,
  reloads, and atomically writes the registry. `RegistryGet` costs about **10µs**. That is
  the intended tradeoff after issue #3.
- The Markdown renderer takes about **0.12ms** for the sample document and is only on the
  headless documentation path.

## Additional analyses worth running later

Tracked as repository issues:

- **#8:** upgrade the Go toolchain and resolve the `govulncheck` standard-library findings.
- **#9:** add pinned `staticcheck`, `golangci-lint`, and `gosec` checks.
- **#10:** load-test a real `devproxy serve` process with an external HTTP load generator
  and collect `pprof` CPU/memory/trace profiles.
- **#11:** add soak tests for the idle reaper, launch/stop cycles, and registry reloads.
- **#12:** publish an SBOM and sign release artifacts.
- **#13:** Windows launcher runtime support and coverage.
- **#14:** scheduled/long-running fuzz campaigns.

macOS/Windows runtime coverage is being added through GitHub Actions; the current local
suite and demo were run on Linux. Windows launcher shell behavior remains the separate
#13 limitation.

## Code

- [`benchmark_test.go`](benchmark_test.go)
- [`fuzz_test.go`](fuzz_test.go)
- [`scripts/analyze.sh`](scripts/analyze.sh)
