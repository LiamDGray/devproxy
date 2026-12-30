# DevProxy open-source readiness status

## What DevProxy does

DevProxy is a local reverse proxy, port allocator, and service coordinator for
multi-project development. It allocates ports in the `18000-18999` range, registers
routes under `http://localhost:8000/<app-name>/`, renders a dashboard, can launch or
stop services on demand, and can render a project README for headless services.

It is intended for **local development only**. It has no authentication or TLS.

## Sprint branch and commits

- Sprint branch: `feat/open-source-readiness` (based on `main` after `8d8797b`).
- `main` was updated with the previously unmerged `feat/cold-start-503-idle-reaper`
  branch at the human's explicit request: merge commit `8d8797b`, pushed to
  `origin/main`.
- Sprint code/docs commit: `7459238` (`chore: open-source readiness sprint`).
- This report is committed separately on top of `7459238`.
- No sprint commit was merged into `main`.

## Commands run and results

All Go runs used `CGO_ENABLED=0` and temporary `HOME`, `XDG_CONFIG_HOME`,
`XDG_CACHE_HOME`, `GOCACHE`, `GOPATH`, `GOMODCACHE`, `GOTMPDIR`, and `TMPDIR`
directories inside a temporary directory under the repository.

| Command | Result |
| --- | --- |
| `go test ./...` (baseline and final) | PASS (final ~13.7s on Linux) |
| `go vet ./...` | PASS |
| `go build ./...` | PASS |
| `gofmt -l .` | empty (all Go files formatted) |
| Cross-build `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64` with `CGO_ENABLED=0` | PASS |
| `go test ./...` with isolated `HOME`/`XDG_CONFIG_HOME` | PASS; provided `HOME` remained empty. The Go command wrote telemetry under the temporary `XDG_CONFIG_HOME` (not the real user config). |

Tools that could not be run because they are not installed: `staticcheck`,
`govulncheck`, and `golangci-lint`. The Go race detector was not run (CGO/C
toolchain headers unavailable). The suite's pre-push pre-commit hooks
(`detect-private-key`, `detect-secrets`) passed.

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
- **CI and release:** added `.github/workflows/ci.yml` running `go test` and
  `go vet` on Linux plus a release-target cross-build matrix; both workflows now set
  Go from `go.mod` instead of hardcoding a version.
- **Windows build fix:** Unix process-group syscalls moved behind build-tagged
  `proc_unix.go` / `proc_windows.go` helpers. Windows now compiles. Launcher runtime
  on Windows/macOS remains untested and launch/stop still use Unix shell tools.
- **Security fixes:** HTML-escape Mermaid code blocks; allow only
  `http`/`https`/`mailto`/relative link and image URLs; do not follow redirects in
  `forward_auth`; derive `X-Forwarded-For` from the peer address for auth calls and
  stop forwarding spoofable `CF-Connecting-IP`; reject symlinked README files;
  implement `Unwrap()` on `redirectRewriter` for flush/hijack support.
- **Registry error handling:** `Allocate` now returns save errors and rolls back
  in-memory changes when persistence fails.
- **Documentation:** README now matches the CLI and behavior more closely, adds a
  **Status and limits** section, and documents the non-authenticated local API,
  `forward_auth` limits, best-effort port allocation, optional external tools, and
  the lack of a published release.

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

### Deferred (tracked as repository issues)

| Finding | Issue |
| --- | --- |
| Stale PID/PGID and blanket `fuser -k` can signal unrelated processes; double `Wait`; Stop discards failures; Windows handle/liveness issues | [#1](https://github.com/LiamDGray/devproxy/issues/1) |
| Idle reaper unlocks before stopping and holds the launcher mutex during health I/O | [#2](https://github.com/LiamDGray/devproxy/issues/2) |
| No cross-process registry lock; `alloc` ignores `Upsert` error; reload errors ignored | [#3](https://github.com/LiamDGray/devproxy/issues/3) |
| Unauthenticated/CSRF-exposed management API and dashboard; other spoofable forwarding headers; unbounded JSON bodies/timeouts | [#4](https://github.com/LiamDGray/devproxy/issues/4) |
| Repo metadata cache staleness; launcher CWD fallback; health body not drained; on-demand launch errors discarded; help/alias documentation gaps | [#5](https://github.com/LiamDGray/devproxy/issues/5) |
| Remaining sleep-based test synchronization, external `git`/`bash` assumptions, untested Windows runtime helpers, helper-env collision, unchecked setup errors/global cache | [#6](https://github.com/LiamDGray/devproxy/issues/6) |
| `scripts/assign_launch_commands.py` contains maintainer-specific `/home/liam/src/...` paths | [#7](https://github.com/LiamDGray/devproxy/issues/7) |

### Accepted limitations (documented, not hidden)

- The local dashboard/API has no authentication or CSRF protection; `--bind 0.0.0.0`
  exposes it on every interface. This is now stated in README Status and limits.
- Port allocation is best-effort and can race between separate processes.
- `forward_auth` is configured only by editing `routes.json`, has no CLI flag, and
  protects proxied app routes only.
- Windows/macOS binaries compile, but launcher/scaffold runtime depends on Unix tools
  and is only tested on Linux.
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
7. `scripts/assign_launch_commands.py` — decide whether to keep, generalize, or
   remove it before publishing.

## Unresolved risks and unverified behavior

- **Unauthenticated management API:** the dashboard and `/api/*` can change routes
  and start/stop services. Do not expose DevProxy to an untrusted network. Tracked in
  issue #4.
- **Process cleanup safety:** a stale pidfile or an unrelated listener on the port can
  be signaled/fused; concurrent `Wait` calls can race. Tracked in issue #1.
- **Reaper and registry concurrency:** request/reaper races and cross-process
  registry races remain. Tracked in issues #2 and #3.
- **Not runtime-tested:** Windows and macOS launcher behavior, live Podman/krun
  containers, Tailscale Serve, Caddy, systemd, ufw, real forward-auth providers, and
  browser/Mermaid rendering.
- **Not run:** race detector, `staticcheck`, `govulncheck`, and any external security
  audit. Passing tests are not proof of security.
- **No published release/tag:** `go install ...@latest` requires the module to be
  public; the repository is currently private.

## AI-agent involvement

The maintainer directed the build and sprint, set the acceptance criteria, and
verified behavior. AI agents implemented changes, ran the checks, and produced the
read-only reviews. The maintainer did not write or review every line. Review by
fresh agents is not proof; a human reviewer is authoritative.

## Repository state confirmation

- Repository `LiamDGray/devproxy` is **PRIVATE**.
- No tag or release was created or published.
- The sprint branch `feat/open-source-readiness` contains the work; it was not merged
  into `main`.
