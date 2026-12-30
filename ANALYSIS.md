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
| `go test ./...` | PASS (14.4s) |
| coverage (`go test -coverpkg=./...`) | **78.1%** of statements across packages |
| `go test -shuffle=on -count=1 ./...` | PASS |
| Fuzz `FuzzSanitizeName` (5s) | PASS; ~49,801 execs |
| Fuzz `FuzzRenderMarkdownSafeLinks` (5s) | PASS; ~61,679 execs |
| `go test -race ./...` | **blocked** by missing C headers (`stddef.h`) in this environment |
| staticcheck / govulncheck / golangci-lint / gosec | not installed; skipped |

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

- Install and run `staticcheck`, `govulncheck`, `golangci-lint`, and `gosec` from pinned
  tool releases; publish the results or fix findings.
- Install C development headers and run `go test -race ./...`; this was not possible in
  the current environment.
- Run longer fuzz campaigns (minutes rather than seconds) and add fuzz targets for JSON
  API decoding, proxy header handling, and configured route entries.
- Load-test a real `devproxy serve` process with an external HTTP load generator and
  collect `pprof` CPU/memory/trace profiles; current benchmarks use an in-process recorder.
- Soak-test the idle reaper, launch/stop cycles, and registry reloads over time.
- Exercise launcher/runtime behavior on macOS and Windows; currently the test suite and
  demo were run on Linux.
- Publish an SBOM and signed release assets when releases begin (see
  [SUPPLY_CHAIN.md](SUPPLY_CHAIN.md)).

## Code

- [`benchmark_test.go`](benchmark_test.go)
- [`fuzz_test.go`](fuzz_test.go)
- [`scripts/analyze.sh`](scripts/analyze.sh)
