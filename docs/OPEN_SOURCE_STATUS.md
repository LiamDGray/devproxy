# DevProxy open-source readiness status

## What DevProxy does

DevProxy is a local reverse proxy, port allocator, and service coordinator for
multi-project development. It allocates ports in the `18000-18999` range, registers
routes under `http://localhost:8000/<app-name>/`, renders a dashboard, can launch or
stop services on demand, and can render a project README for headless services.

It is intended for **local development only**. It has no TLS; management token auth is optional on loopback and required for non-loopback binds.

## Sprint branch and commits

- Sprint branch: `feat/open-source-readiness` (based on `main` after `8d8797b`).
- `main` was updated with the previously unmerged `feat/cold-start-503-idle-reaper`
  branch at the human's explicit request: merge commit `8d8797b`, pushed to
  `origin/main`.
- Sprint code/docs commit: `7459238` (`chore: open-source readiness sprint`).
- Comparison table commit: `786a499` (`docs: add current comparison with comparable tools`).
- Hardening, demo, and supply-chain commit: `1978f0b` (`feat: harden local proxy and add narrated demo`).
- This report was originally committed as `479ea74` and is updated in follow-up docs commits.
- All sprint, hardening, demo, analysis, and runtime-CI work is merged into `main`; merged feature branches were deleted after landing.
- Runtime CI (macOS/Windows test matrix + Linux race job) was merged via PR #15 as `ad55817`.

## Commands run and results

All Go runs used `CGO_ENABLED=0` and temporary `HOME`, `XDG_CONFIG_HOME`,
`XDG_CACHE_HOME`, `GOCACHE`, `GOPATH`, `GOMODCACHE`, `GOTMPDIR`, and `TMPDIR`
directories inside a temporary directory under the repository.

| Command | Result |
| --- | --- |
| `go test ./...` (baseline, final, and after hardening/demo) | PASS (final 14.5s on Linux, including the demo app package) |
| `go vet ./...` | PASS |
| `go build ./...` | PASS |
| `gofmt -l .` | empty (all Go files formatted) |
| Cross-build `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64` with `CGO_ENABLED=0` | PASS |
| `go test ./...` with isolated `HOME`/`XDG_CONFIG_HOME` | PASS; provided `HOME` remained empty. The Go command wrote telemetry under the temporary `XDG_CONFIG_HOME` (not the real user config). |
| `CGO_ENABLED=0 GOOS=windows go test -c` | PASS (compiles the Windows helper tests) |
| `python3 demo/record_demo.py` (Playwright + edge-tts + ffmpeg) | PASS; produced a 66.2s H.264/AAC video and poster frame |
| `git diff --check` | PASS |
| GitHub Actions CI (Linux tests/vet/race, macOS/Windows runtime tests, release cross-builds) | PASS (PR #15, merged as `ad55817`) |

Tools not installed at sprint time: `staticcheck`, `govulncheck`, and
`golangci-lint`. A later analysis pass ran `govulncheck` and the race detector (see
[ANALYSIS.md](ANALYSIS.md)); `staticcheck`, `golangci-lint`, and `gosec` remain
unrun (issue #9). The suite's pre-push pre-commit hooks (`detect-private-key`,
`detect-secrets`) passed. The demo needed network access for edge-tts and the
Mermaid CDN.

## What changed in this sprint

- **Repository identity:** `go.mod` module path now matches the actual repository
  (`github.com/LiamDGray/devproxy`); README install and Releases links were updated.
  A test asserts the module, install command, Releases link, and workflow files do
  not contain the stale `github.com/liamg/devproxy` URL.
- **Config/log/pid paths:** added `paths.go` so an absolute `XDG_CONFIG_HOME` is
  honored; otherwise `~/.config/devproxy` is used. Registry and launcher tests now
  isolate the home directory and cover XDG fallback, relative-XDG rejection, and
  missing-home errors.
- **Test isolation:** added `TestMain` isolation and a Go test-binary HTTP helper
  server. Launcher tests no longer require `python3` or `fuser`; they assert launch
  success/health and register `t.Cleanup` stop handlers. Cold-start tests no longer
  use hardcoded "unreachable" ports.
- **CI and release:** `.github/workflows/ci.yml` runs `go vet`, tests, and the race
  detector on Linux, runtime tests on macOS and Windows, and the release-target
  cross-build matrix; both workflows set Go from `go.mod` instead of hardcoding a
  version.
- **Windows build fix:** Unix process-group syscalls moved behind build-tagged
  `proc_unix.go` / `proc_windows.go` helpers. Windows now compiles. CI now runs
  runtime tests on macOS and Windows; Windows launcher runtime is explicitly unsupported.
- **Security fixes:** HTML-escape Mermaid code blocks; allow only
  `http`/`https`/`mailto`/relative link and image URLs; do not follow redirects in
  `forward_auth`; derive `X-Forwarded-For` from the peer address for auth calls and
  stop forwarding spoofable `CF-Connecting-IP`; reject symlinked README files;
  implement `Unwrap()` on `redirectRewriter` for flush/hijack support.
- **Registry error handling:** `Allocate` now returns save errors and rolls back
  in-memory changes when persistence fails.
- **Documentation:** README now matches the CLI and behavior more closely, adds a
  **Status and limits** section, and documents the local API security model,
  `forward_auth` limits, best-effort port allocation, optional external tools, and
  the lack of a published release.

## Follow-up hardening, demo, and supply-chain pass (`1978f0b`)

All seven previously deferred issues were fixed and closed:

- **#1 launcher lifecycle:** process identity is recorded and verified before signaling
  stale pidfiles; Stop has a single `cmd.Wait` owner via a done channel, reports errors,
  waits for the service to become unhealthy, and no longer runs a blanket `fuser -k`.
  Windows helpers now release handles and use a liveness check. Failing tests were added
  before the fixes.
- **#2 idle reaper:** health checks run outside the launcher lock; a Touch during health
  I/O increments a generation and cancels the pending stop; deterministic channel-based
  tests cover both races.
- **#3 registry locking:** writers use an atomic lock file plus reload-under-lock, so two
  stale registry processes no longer lose routes or allocate the same port. `Allocate`,
  `Upsert`, and `Remove` return save/lock errors and roll back in-memory changes. Reload
  errors are stored in `ReloadError()` and logged.
- **#4 management API security:** Host allowlist (loopback/`*.localhost` by default,
  `--allowed-host` for Tailscale/MagicDNS), optional bearer token via `--auth-token` or
  `DEVPROXY_AUTH_TOKEN` (required for non-loopback binds), Origin/Sec-Fetch-Site checks,
  JSON Content-Type requirement, 64 KiB request-body limit, `ReadTimeout`, redacted
  `/api/routes`, stripped forwarding headers, and tests for cross-origin, oversized-body,
  header-spoofing, token, and Host cases.
- **#5 low-severity findings:** metadata cache removed (no stale entry-dependent
  results), launcher refuses a missing config directory instead of writing into CWD,
  health responses are drained, on-demand launch errors are logged and returned to API
  clients, and `--help` documents the real flags/aliases.
- **#6 test determinism/runtime portability:** readiness is signaled with a TCP event
  instead of sleep polling; helper-mode env is guarded by a random token; `bash`/`git`
  tests skip with clear messages when tools are absent; setup errors now fail tests;
  Windows process helpers have build-tagged tests and a Windows CI job.
- **#7 personal helper script:** `scripts/assign_launch_commands.py` and its test were
  removed. No maintainer-specific home-directory paths remain in the current tree.

Also added:

- **Demo:** [demo/devproxy-demo.mp4](../demo/devproxy-demo.mp4) (66.2s, 1280x720 H.264/AAC),
  poster frame, sample Go app, headless README/Mermaid route, and
  [demo/record_demo.py](../demo/record_demo.py). Narration uses the `en-US-AndrewNeural`
  male voice. Browser actions were verified by extracting frames from the recording.
- **Comparison metrics:** install-artifact sizes and direct/transitive dependency counts
  for DevProxy and all comparables, including a final DevProxy measurement of
  8,196,248 bytes (8.2 MB) with 0 Go modules. See [COMPARISON.md](COMPARISON.md).
- **Supply-chain assessment:** [SUPPLY_CHAIN.md](SUPPLY_CHAIN.md), pinned GitHub Actions
  SHAs, per-asset release SHA-256 checksums, and the Windows helper CI job.

## Read-only review triage

Four fresh read-only agents reviewed distinct scopes (Go/concurrency, security,
tests/environment, README accuracy). Their findings were triaged as follows. Agent
findings are not treated as proof and no agent edited code during review.

### Fixed or partially fixed

| Finding | Disposition |
| --- | --- |
| Stored XSS: raw Mermaid HTML and `javascript:`/`data:` Markdown links (security) | **Accepted, fixed** with `security_rendering_test.go`; Mermaid text is escaped and link/image schemes are validated. |
| `forward_auth` follows redirects, so a 302-to-login 200 is treated as allow | **Accepted, fixed** with `security_forwardauth_test.go` using `http.ErrUseLastResponse`. |
| `forward_auth` forwards client-spoofable `X-Forwarded-For` / `CF-Connecting-IP` | **Accepted, fixed** for those headers (peer IP derived from `RemoteAddr`); test added. |
| README lookup follows symlinks | **Accepted, fixed** by requiring a regular file; test added. |
| `redirectRewriter` lacks `Unwrap`, breaking flush/hijack | **Accepted, fixed** with `redirect_rewriter_test.go`. |
| Registry save errors ignored on allocation; in-memory state left changed | **Accepted, fixed** with `registry_save_error_test.go`; errors returned and state rolled back. |
| Tests silently pass without `python3`/`fuser`; leaked children; hardcoded cold-start ports; missing cleanup | **Accepted, fixed** (Go test helper server, explicit health/launch assertions, `t.Cleanup`, ephemeral cold-start ports). |
| Missing path-handling test coverage (relative XDG, missing home) | **Accepted, fixed** in `paths_test.go`. |
| Repository identity test too narrow | **Accepted, fixed** to cover the Releases link and workflow files. |
| README overclaims (security, JSON/list output, `--idle-timeout`, `forward_auth`, Mermaid CDN, krun, systemd, Windows limits, stop/remove semantics, XDG default, port reservation) | **Accepted, fixed** in README and Status and limits. |
| Gofmt failures in `main.go`, `main_test.go`, `registry_test.go` | **Accepted, fixed**; `gofmt -l .` is clean. |
| Cross-build test could download a toolchain | **Accepted, fixed** by setting `GOTOOLCHAIN=local`; CI covers the full cross-build matrix. |

### Originally deferred — all resolved in the follow-up pass

All seven issues below were fixed/closed in commit `1978f0b`; the table is retained as
review history.

| Finding | Issue |
| --- | --- |
| Stale PID/PGID and blanket `fuser -k` can signal unrelated processes; double `Wait`; Stop discards failures; Windows handle/liveness issues | [#1](https://github.com/LiamDGray/devproxy/issues/1) |
| Idle reaper unlocks before stopping and holds the launcher mutex during health I/O | [#2](https://github.com/LiamDGray/devproxy/issues/2) |
| No cross-process registry lock; `alloc` ignores `Upsert` error; reload errors ignored | [#3](https://github.com/LiamDGray/devproxy/issues/3) |
| Unauthenticated/CSRF-exposed management API and dashboard; other spoofable forwarding headers; unbounded JSON bodies/timeouts | [#4](https://github.com/LiamDGray/devproxy/issues/4) |
| Repo metadata cache staleness; launcher CWD fallback; health body not drained; on-demand launch errors discarded; help/alias documentation gaps | [#5](https://github.com/LiamDGray/devproxy/issues/5) |
| Remaining sleep-based test synchronization, external `git`/`bash` assumptions, untested Windows runtime helpers, helper-env collision, unchecked setup errors/global cache | [#6](https://github.com/LiamDGray/devproxy/issues/6) |
| `scripts/assign_launch_commands.py` contained maintainer-specific local filesystem paths | [#7](https://github.com/LiamDGray/devproxy/issues/7) |

### Accepted limitations (documented, not hidden)

- Loopback has no required login by default; a management token is optional on
  loopback and required for non-loopback binds. There is still no TLS; `--bind 0.0.0.0`
  exposes the service on every interface. This is stated in README Status and limits.
- Port allocation remains best-effort and is not an OS reservation; registry writes are
  serialized by a lock file, but another process can bind a port after allocation.
- `forward_auth` is configured only by editing `routes.json`, has no CLI flag, and
  protects proxied app routes only.
- DevProxy is a cross-platform convenience layer, not a replacement for systemd, Caddy,
  or nginx; [NATIVE.md](NATIVE.md) documents platform-native recipes for Linux,
  macOS/BSDs, and Windows and marks the dashboard/README preview as optional.
- CI runs runtime tests on Linux, macOS, and Windows; Windows launcher runtime is explicitly unsupported. Launcher/scaffold runtime is not otherwise covered.
- No release, tag, or deployment was published.

## What a human reviewer should check first

1. `README.md` — especially **Status and limits** and the security section.
2. `server.go` — Markdown rendering, `forward_auth`, symlink-safe README reads, and
   `redirectRewriter`.
3. `launcher.go`, `proc_unix.go`, `proc_windows.go` — process lifecycle and Windows
   build fix.
4. `paths.go`, `testmain_test.go`, and the launcher/server tests — test isolation.
5. `registry.go` — save-error rollback behavior.
6. `.github/workflows/ci.yml`, `.github/workflows/release.yml`, and `go.mod`.
7. `demo/`, `SUPPLY_CHAIN.md`, and `COMPARISON.md` — demo artifacts, supply-chain
   assessment, and size/dependency claims.

## Unresolved risks and unverified behavior

- **No TLS; loopback has no required login by default.** A token is required for
  non-loopback binds and is supported via `--auth-token`/`DEVPROXY_AUTH_TOKEN`. Do not
  expose DevProxy to an untrusted network without a firewall and a token/authenticating
  proxy.
- **Runtime coverage:** CI runs tests on macOS and Windows; Windows launcher runtime is
  explicitly unsupported. Live Podman/krun containers, Tailscale Serve, Caddy,
  systemd, ufw, and real forward-auth providers are not runtime-tested. The browser
  demo and Mermaid preview were exercised on Linux only.
- **Analysis status:** the race detector and `govulncheck` were run. After the Go
  toolchain upgrade to 1.26.12, `govulncheck` reports no vulnerabilities (issue #8
  resolved). `staticcheck`, `golangci-lint`, and `gosec` run in CI and pass (issue #9
  resolved). Opt-in soak tests cover launch/stop, idle reaping, and registry contention
  (issue #11 resolved). A real-process load test and loopback-only pprof harness are
  documented (issue #10 resolved). No external security audit has been performed.
  Passing tests are not proof of security.
- **Release artifacts:** the release workflow builds SHA-256 checksums, SPDX SBOMs, and
  GitHub artifact attestations, and supports a manual dry-run. No release/tag exists yet;
  `go install ...@latest` requires a published release (see
  [SUPPLY_CHAIN.md](SUPPLY_CHAIN.md)).
- **Supply-chain gaps:** actions are pinned and checksums, SBOMs, and attestations are
  generated; `govulncheck` and pinned static analyzers run in CI. Windows launcher runtime
  is explicitly unsupported; the remaining test surface is documented above.

## AI-agent involvement

The maintainer directed the build and sprint, set the acceptance criteria, and
verified behavior. AI agents implemented changes, ran the checks, and produced the
read-only reviews. The maintainer did not write or review every line. Review by
fresh agents is not proof; a human reviewer is authoritative.

## Repository state confirmation

- Repository `LiamDGray/devproxy` is **PUBLIC** (made public by maintainer decision).
- No tag or release was created or published.
- All work is merged into `main`; no merged feature branches remain locally or remotely.
- Runtime CI passed on Linux, macOS, and Windows before merge (`ad55817`).
