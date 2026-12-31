# DevProxy

[![CI](https://github.com/LiamDGray/devproxy/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/LiamDGray/devproxy/actions/workflows/ci.yml?query=branch%3Amain)

> **Lightweight local reverse proxy, port allocator, and service coordinator for multi-project development and AI coding agents.**

DevProxy reduces local port-collision problems (`EADDRINUSE`) when developing multiple projects, spinning up microservices, or running AI coding agents in parallel.

DevProxy is a **cross-platform convenience layer** for local development, not a replacement for each platform's service manager or a mature reverse proxy. See [docs/NATIVE.md](docs/NATIVE.md) for platform-native recipes (Linux, macOS/BSDs, Windows).

```mermaid
flowchart TD
    Client[Browser / Curl Client] -->|HTTP :8000| DevProxy[DevProxy Core]
    DevProxy -->|Folder Routing /<app-name>| LocalApps{Allocated Services}
    LocalApps -->|18000-18999| WebApp[Vite / Go / Next.js Servers]
    LocalApps -->|Container Ports| Podman[Rootless Podman / Docker]
    DevProxy -->|Headless Fallback --no-frontend| DocViewer[Markdown & Mermaid Renderer]
    DevProxy -->|On-Demand Launch API| ProcessLauncher[Process & Container Engine]
```

---

## Why DevProxy?

DevProxy is a cross-platform convenience layer, not a replacement for each platform's service manager or a mature reverse proxy. If you already manage services with native tools, [docs/NATIVE.md](docs/NATIVE.md) collects platform-specific recipes.

* **Port Range Coordination (`18000–18999`)**: Allocates ports from a fixed range by scanning the registry and probing for a free port. Allocation is best-effort, not an OS reservation.
* **Top-Level Folder Routing**: Access any registered app directly via `http://localhost:8000/<app-name>/`. Proxied apps appear under top-level folders with automatic path forwarding and redirect rewriting, eliminating fragile subdomain and DNS setup.
* **Scriptable CLI + agent skill**: Usable from scripts, CI, and AI coding agents (for example Claude Code, Cursor, or Aider). Agents can allocate and query ports programmatically, and [`skills/devproxy/SKILL.md`](skills/devproxy/SKILL.md) provides a ready-to-install workflow and safety guide.
* **Optional headless service previews**: Flag backend or CLI tools with `--no-frontend`; visiting their folder renders their `README.md` styled with a dark theme. The preview is optional and the proxy/launcher do not depend on it. Mermaid diagrams load from jsDelivr, so rendering them needs network access.
* **On-Demand Lifecycle Launcher**: Launch Podman/Docker containers or background servers on demand when their endpoint is requested.
* **Single static binary**: Written in Go with `CGO_ENABLED=0`. Optional launcher and scaffold features invoke `bash`/`cmd`, `git`, `make`, and Podman/krun.

---

## Comparison with comparable tools

DevProxy is not a general-purpose production reverse proxy. It combines local path-prefix routing, a best-effort port allocator, and on-demand service launch. This is a quick orientation; the full feature matrix (including size, dependency counts, supply-chain risk, forward auth, load balancing, TCP/UDP, health checks, plugins, and sources) is in [docs/COMPARISON.md](docs/COMPARISON.md), with the assessment in [docs/SUPPLY_CHAIN.md](docs/SUPPLY_CHAIN.md). Last checked **2026-12-30**; `Yes` means documented built-in/core behavior, and `No` means no built-in behavior was found in the checked docs.

| | DevProxy | Portless | Caddy | Traefik Proxy | Nginx (OSS) | Nginx Proxy Manager | Zoraxy |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Focus | Local dev proxy + port allocator + launcher | Stable named local URLs + port assignment | General HTTP server/proxy | Dynamic application proxy | Web server/proxy/load balancer | Nginx proxy GUI | Self-hosted proxy GUI |
| Route naming | Path `/<app>/` | Hostname `*.localhost` | Host/path rules | Host/path rules + discovery | Host/path rules | Domain/stream entries | Host/virtual directories |
| Port allocation | Yes (`18000–18999`, best-effort) | Yes (per dev server) | No | No | No | No | No |
| App launch / idle stop | Yes / yes (optional) | Starts wrapped command / no app idle stop (proxy `--idle-exit`) | No / no | No / no | No / no | No / no | No / no |
| Dashboard / management | Built-in dashboard + token-optional API | CLI/SDK/MCP; no built-in dashboard | Admin API; no built-in GUI | Dashboard + API | Config files + reload; no OSS GUI | Web GUI | Web GUI |
| Agent tooling | [Skill](skills/devproxy/SKILL.md) + CLI/JSON; no MCP/SDK | Skill + MCP server + SDK | None specific | None specific | None specific | None specific | None specific |
| TLS / automatic HTTPS | No (front it with Tailscale Serve/Caddy) | Yes (local CA, port 443) | Yes (automatic) | Yes | Yes (manual config) | Yes | Yes |
| Install size / runtime deps | **8.2 MB / 0 Go modules** | 1.1 MB / 0 npm runtime deps | 18.0 MB / 167 modules | 60.3 MB / 411 modules | 63.7 MB image / 3 system libs | 494.5 MB image / 50 npm deps | 113.5 MB / 226 modules |
| Supply-chain risk | **Low** (stdlib-only binary; release gaps) | Low–medium | Medium | Medium–high | Medium | High | Medium–high |
| License | MIT | Apache-2.0 | Apache-2.0 | MIT | BSD-2-Clause | MIT | AGPL |

---

## Demo

[![DevProxy demo poster](demo/devproxy-demo-poster.png)](demo/devproxy-demo.mp4)

[Watch the 66-second narrated demo](demo/devproxy-demo.mp4) — dashboard, headless README
preview, on-demand app launch, and stop. The recording script and sample app are in
[demo/README.md](demo/README.md); `./demo/install_tools.sh --run` installs any missing
Go/Python/ffmpeg/Playwright/edge-tts tooling into `.tools/` and records again.

---

## Quality checks

[docs/ANALYSIS.md](docs/ANALYSIS.md) records the current static, dynamic, coverage, fuzz, and
benchmark results. Run the repeatable checks with `./scripts/analyze.sh` (add `--bench`,
`--fuzz`, or `--race` for the heavier passes). `./scripts/soak.sh` runs the opt-in
launch/stop, idle-reaper, and registry-contention soak tests; add `--race` for the race
detector. `./scripts/loadtest.sh` starts a real proxy and demo app, runs a concurrent
load test, and writes CPU/heap/trace profiles under `.tools/loadtest-profiles`.
`./scripts/install_analysis_tools.sh` installs the pinned analyzers into `.tools/bin`.
The analysis is a development signal, not a security audit.

## Documentation

* [CLI reference](docs/CLI.md)
* [Networking, Tailscale, and Caddy](docs/NETWORKING.md)
* [Operations: systemd user service](docs/OPERATIONS.md)
* [Agent integration](docs/AGENT_INTEGRATION.md)
* [Platform-native alternatives](docs/NATIVE.md)
* [Analysis](docs/ANALYSIS.md)
* [Comparison with comparable tools](docs/COMPARISON.md)
* [Supply-chain assessment](docs/SUPPLY_CHAIN.md)
* [Open-source sprint status](docs/OPEN_SOURCE_STATUS.md)

## Quickstart

### 1. Installation

**Download a pre-built binary (when a release exists):**
Download the binary for your platform (Linux, macOS, Windows) from the [Releases](https://github.com/LiamDGray/devproxy/releases) page. No release has been published yet; the release workflow builds binaries on `v*` tags and produces SHA-256 checksums, SPDX SBOMs, and GitHub artifact attestations. Verify a downloaded binary with:

```bash
gh attestation verify devproxy-linux-amd64 --repo LiamDGray/devproxy
```

**Or install via Go (when the module is publicly reachable):**
```bash
go install github.com/LiamDGray/devproxy@latest
```

**Or build from this checkout** (requires Go 1.26+):
```bash
go build -o devproxy .
```

### 2. Start the Daemon

```bash
devproxy serve --bind 127.0.0.1 --port 8000
```
Open [http://localhost:8000](http://localhost:8000) to view the service dashboard.

### 3. Reserve a Port & Register an App

```bash
# Allocate an available port in the 18000-18999 range
PORT=$(devproxy alloc myapp --desc "Next.js Frontend" --health "/api/health")
echo "Starting app on port: $PORT"

# Run your server on that port
PORT=$PORT npm run dev
```

Now access your app directly at `http://localhost:8000/myapp/`.

---

## Agent Integration

The repo-local agent skill is [`skills/devproxy/SKILL.md`](skills/devproxy/SKILL.md). Agents
that discover repository skills can read it directly; otherwise copy `skills/devproxy/` into
your agent's skill directory. For project-level `AGENTS.md` instructions, see
[`docs/AGENT_INTEGRATION.md`](docs/AGENT_INTEGRATION.md).

## Architecture & Security

DevProxy binds to `127.0.0.1` by default and is intended for local development. It has **no TLS**. On loopback no login is required by default, but the management API validates `Host`, `Origin`/`Sec-Fetch-Site`, and JSON `Content-Type`, and bounds request bodies. Set `--auth-token` (or `DEVPROXY_AUTH_TOKEN`) to require a bearer token; a token is **required** for any non-loopback `--bind`. `--allowed-host` adds Tailscale/MagicDNS or other hostnames to the Host allowlist. The dashboard and `/api/*` endpoints can allocate/register/remove routes and start/stop services; anyone who can reach the listener can call them unless a token is set. `--bind 0.0.0.0` listens on every interface, not only Tailscale. If you expose it beyond loopback, use a host firewall, an auth token, and preferably bind the Tailscale address or put an authenticating reverse proxy in front. Do not treat loopback as an authorization boundary: other browsers and processes on the same machine can reach it.

### When to use standalone DevProxy
* For local-only development on your laptop/workstation.
* Apps appear directly under `http://localhost:8000/<app-name>/`.

If you already manage services with a platform-native service manager and a reverse proxy, use [docs/NATIVE.md](docs/NATIVE.md) instead; DevProxy's advantage is the cross-platform, no-unit-file workflow.

For Tailscale Serve, direct Tailnet access, firewall/DNS troubleshooting, and fronting
DevProxy with Caddy, see [docs/NETWORKING.md](docs/NETWORKING.md).

## Platform-native alternatives

DevProxy is a cross-platform convenience layer, not a replacement for each platform's
service manager or a mature reverse proxy. If you would rather use the native building
blocks, [docs/NATIVE.md](docs/NATIVE.md) has recipes for:

* **Linux:** systemd user socket activation, `systemd-socket-proxyd`, and Caddy/nginx.
* **macOS:** `launchd` plus Caddy/nginx.
* **BSDs:** `rc.d`/`service`/`rcctl` plus Caddy/nginx (and OpenBSD's `relayd`/`httpd`).
* **Windows:** Service Control Manager/Task Scheduler plus IIS/ARR or Caddy/nginx.

The platform note is explicit about the gaps: macOS has launchd socket activation but no
stock idle-exit timer, Windows has neither a stock socket-activation primitive nor an
idle-exit equivalent, and BSD service managers differ.

---

## Status and limits

DevProxy is intended for **local development only**. It is not a hardened or audited remote proxy.

- **No TLS; optional token auth.** Loopback has no login by default. The management API validates Host/Origin/content type and bounds bodies; `--auth-token`/`DEVPROXY_AUTH_TOKEN` enables bearer auth and is required for non-loopback binds. `--allowed-host` covers Tailscale/MagicDNS hosts. `--bind 0.0.0.0` exposes the service on every interface. Per-route `forward_auth` is configured only by editing `routes.json`, has no CLI flag, and protects proxied app routes only (not the dashboard or API).
- **Tested in CI on Linux, macOS, and Windows.** Linux runs `gofmt`, `go vet`, the test suite, and the race detector; macOS and Windows run the test suite; the release matrix is cross-compiled for Linux/macOS amd64+arm64 and Windows amd64. Windows launcher shell tests are skipped because launcher runtime is unsupported on Windows (use WSL or a native process supervisor). The release workflow builds binaries, SHA-256 checksums, SPDX SBOMs, and GitHub artifact attestations on `v*` tags, but no release has been published yet.
- **Windows launcher is unsupported.** `launch`, `stop`, and `init` rely on Unix process groups and shell/container tools (`bash`, `make`, Podman); use WSL or a native process supervisor on Windows. The Windows binary builds and the remainder of the runtime is tested in CI.
- **Not tested:** live Podman/krun containers, Tailscale Serve, Caddy, systemd units, ufw rules, real forward-auth providers, or browser rendering outside the recorded Linux demo.
- **Optional pprof is loopback-only.** `--pprof-addr` exposes `net/http/pprof` only when explicitly set, and non-loopback addresses are rejected. It is a local debugging feature, not a network service.
- **Optional conveniences:** the dashboard, README/Mermaid preview, and demo are optional; proxy routing, allocation, and launch/stop do not depend on them. Mermaid diagrams load from jsDelivr and need network access.
- **Port allocation is best-effort.** A free port is probed and released, not reserved by the OS; concurrent registry writes are serialized by a lock file, but another process can still bind the port after it is allocated.
- **Optional dependencies:** `bash`/`cmd` and `git` for some features, `make` for generated scaffolds, and Podman/krun for `init`. Tests use `bash` and `git` where applicable and skip those cases if the tools are absent.
- **No release or tag has been published.** The repository is public, but `go install ...@latest` and release downloads require a published release.

## License

[MIT](./LICENSE) © Liam
