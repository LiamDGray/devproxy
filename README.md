# DevProxy

[![CI](https://github.com/LiamDGray/devproxy/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/LiamDGray/devproxy/actions/workflows/ci.yml?query=branch%3Amain)

> **Lightweight local reverse proxy, port allocator, and service coordinator for multi-project development and AI coding agents.**

DevProxy reduces local port-collision problems (`EADDRINUSE`) when developing multiple projects, spinning up microservices, or running AI coding agents in parallel.

DevProxy is a **cross-platform convenience layer** for local development, not a replacement for systemd, Caddy, or nginx. On Linux, see the [native Unix alternative](#native-unix-alternative-when-you-already-use-systemd).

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

DevProxy is a cross-platform convenience layer, not a replacement for systemd, Caddy, or nginx. If you already manage services with systemd or run Caddy/nginx, the [native Unix alternative](#native-unix-alternative-when-you-already-use-systemd) is usually the better fit.

* **Port Range Coordination (`18000–18999`)**: Allocates ports from a fixed range by scanning the registry and probing for a free port. Allocation is best-effort, not an OS reservation.
* **Top-Level Folder Routing**: Access any registered app directly via `http://localhost:8000/<app-name>/`. Proxied apps appear under top-level folders with automatic path forwarding and redirect rewriting, eliminating fragile subdomain and DNS setup.
* **Scriptable CLI + agent skill**: Usable from scripts, CI, and AI coding agents (for example Claude Code, Cursor, or Aider). Agents can allocate and query ports programmatically, and [`skills/devproxy/SKILL.md`](skills/devproxy/SKILL.md) provides a ready-to-install workflow and safety guide.
* **Optional headless service previews**: Flag backend or CLI tools with `--no-frontend`; visiting their folder renders their `README.md` styled with a dark theme. The preview is optional and the proxy/launcher do not depend on it. Mermaid diagrams load from jsDelivr, so rendering them needs network access.
* **On-Demand Lifecycle Launcher**: Launch Podman/Docker containers or background servers on demand when their endpoint is requested.
* **Single static binary**: Written in Go with `CGO_ENABLED=0`. Optional launcher and scaffold features invoke `bash`/`cmd`, `git`, `make`, and Podman/krun.

---

## Comparison with comparable tools

DevProxy is not a general-purpose production reverse proxy. It combines local path-prefix routing, a best-effort port allocator, and on-demand service launch. This is a quick orientation; the full feature matrix (including size, dependency counts, supply-chain risk, forward auth, load balancing, TCP/UDP, health checks, plugins, and sources) is in [COMPARISON.md](./COMPARISON.md), with the assessment in [SUPPLY_CHAIN.md](./SUPPLY_CHAIN.md). Last checked **2026-12-30**; `Yes` means documented built-in/core behavior, and `No` means no built-in behavior was found in the checked docs.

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

[ANALYSIS.md](ANALYSIS.md) records the current static, dynamic, coverage, fuzz, and
benchmark results. Run the repeatable checks with `./scripts/analyze.sh` (add `--bench`,
`--fuzz`, or `--race` for the heavier passes). `./scripts/soak.sh` runs the opt-in
launch/stop, idle-reaper, and registry-contention soak tests; add `--race` for the race
detector. `./scripts/loadtest.sh` starts a real proxy and demo app, runs a concurrent
load test, and writes CPU/heap/trace profiles under `.tools/loadtest-profiles`.
`./scripts/install_analysis_tools.sh` installs the pinned analyzers into `.tools/bin`.
The analysis is a development signal, not a security audit.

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

## Agent Integration (`AGENTS.md` / Prompts / Skill)

A repo-local agent skill is in [`skills/devproxy/SKILL.md`](skills/devproxy/SKILL.md). Agents that discover repository skills can read it directly; otherwise copy `skills/devproxy/` into your agent's skill directory (for example `~/.agents/skills/devproxy/` or `.claude/skills/devproxy/`).

When using autonomous coding agents (Antigravity, Claude Code, Cursor, Aider, OpenHands), add this snippet to your root `AGENTS.md` or system instructions to enforce clean port allocation:

```markdown
### Local Service Ports & Reverse Proxy (devproxy)

All applications under development must use `devproxy` to prevent port collisions.
`devproxy` runs on port 8000 with a dashboard at `http://localhost:8000`.

1. **Never bind hardcoded common ports** (e.g., 3000, 5000, 8080, 8000) on 0.0.0.0.
2. **Allocate an isolated port via devproxy**:
   ```bash
   PORT=$(devproxy alloc <app-name> --desc "Short description" --health "/health")
   ```
   This allocates an available port in `18000-18999` (best effort) and routes `http://localhost:8000/<app-name>/` -> `127.0.0.1:$PORT`.
3. **Configure your server/container** to listen on `127.0.0.1:$PORT` (or pass `-p $PORT:$PORT` / `-e PORT=$PORT`).
4. **Inspect existing routes**:
   - Web Dashboard: `http://localhost:8000`
   - CLI: `devproxy list`
```

---

## Architecture & Security: Should you put Caddy in front?

DevProxy binds to `127.0.0.1` by default and is intended for local development. It has **no TLS**. On loopback no login is required by default, but the management API validates `Host`, `Origin`/`Sec-Fetch-Site`, and JSON `Content-Type`, and bounds request bodies. Set `--auth-token` (or `DEVPROXY_AUTH_TOKEN`) to require a bearer token; a token is **required** for any non-loopback `--bind`. `--allowed-host` adds Tailscale/MagicDNS or other hostnames to the Host allowlist. The dashboard and `/api/*` endpoints can allocate/register/remove routes and start/stop services; anyone who can reach the listener can call them unless a token is set. `--bind 0.0.0.0` listens on every interface, not only Tailscale. If you expose it beyond loopback, use a host firewall, an auth token, and preferably bind the Tailscale address or put an authenticating reverse proxy in front. Do not treat loopback as an authorization boundary: other browsers and processes on the same machine can reach it.

### When to use standalone DevProxy
* For local-only development on your laptop/workstation.
* Apps appear directly under `http://localhost:8000/<app-name>/`.

If you already manage services with systemd user units and Caddy/nginx, use the [native Unix alternative](#native-unix-alternative-when-you-already-use-systemd) instead; DevProxy's advantage is the cross-platform, no-unit-file workflow.

### When to use Tailscale Serve (No Caddy Required)
Because apps are served under top-level folders on a single host/port, you can expose DevProxy across your entire Tailnet with automatic HTTPS using `tailscale serve` alone:

```bash
devproxy serve --bind 127.0.0.1 --port 8000 --allowed-host <your-node>.ts.net
tailscale serve --bg 8000
```

`--allowed-host` is needed because Tailscale Serve preserves the `Host: <your-node>.ts.net` header. Alternatively, run with `--auth-token` and authenticate to the dashboard/API.

This immediately exposes:
* **Dashboard**: `https://<your-node>.ts.net/`
* **Proxied Apps**: `https://<your-node>.ts.net/<app-name>/`

The dashboard's own links work through the path prefix. Proxied apps must tolerate being served under a path prefix; apps that emit root-absolute URLs may need configuration.

### Reaching DevProxy from a Tailnet device

Port 8000 is reachable directly over the tailnet. `tailscale serve` is optional, and it is **not** what "puts 8000 on the network".

| Port | Served by | URL |
| --- | --- | --- |
| 80 | nothing (closed by default) | — |
| 443 (HTTPS) | `tailscale serve` → `127.0.0.1:8000` | `https://<your-node>.ts.net/` |
| 8000 (HTTP) | `devproxy serve --bind 0.0.0.0 --auth-token TOKEN` | `http://<your-node>.ts.net:8000/` or `http://100.x.y.z:8000/` |

`ts.net` is not on the HSTS preload list, so plain HTTP on port 8000 is not upgraded to HTTPS by the browser. Only port 80 would be unusable, because nothing listens there.

`tailscale serve --bg 8000` publishes DevProxy as **HTTPS on port 443**. It never binds port 80; use `tailscale serve --bg --http=80 8000` if you explicitly want plain HTTP on 80.

Direct access on port 8000 needs both of these:

1. **Bind beyond loopback** — `devproxy serve --bind 0.0.0.0 --port 8000 --auth-token TOKEN`. The default `--bind 127.0.0.1` intentionally keeps DevProxy local, and then only the `tailscale serve` URL works.
2. **Admit the Tailscale interface in the host firewall** — `sudo ufw allow in on tailscale0`. A default-deny `ufw` silently drops tailnet ingress to every port, 443 included, while `curl` against your own `100.x` address still succeeds because that traffic travels over loopback.

#### If the tailnet IP works but the `*.ts.net` name does not

That is a DNS problem, not a proxy problem. MagicDNS is served by `100.100.100.100` from inside the tailnet. On Android, two settings bypass it entirely:

* **Private DNS** (Settings → Network & internet → Private DNS) — set to **Off**. A provider hostname sends DNS-over-TLS to that provider and ignores the VPN resolver, so `*.ts.net` resolves publicly and returns NXDOMAIN.
* **Chrome → Settings → Privacy and security → Use secure DNS** — set to **Off**.

Verify the record exists before changing anything on the client:

```bash
dig +short @100.100.100.100 <your-node>.ts.net    # -> the node's 100.x address
```

MagicDNS publishes only an `A` record for the node, so a name that resolves works over the same IPv4 path an address literal uses. To tell DNS failure from a closed port, open `http://<your-node>.ts.net/` (no port) on the device:

* `ERR_CONNECTION_REFUSED` — DNS worked; only the port is closed.
* `ERR_NAME_NOT_RESOLVED` — the name never resolved; the device is not using the tailnet resolver.

### When to front with Caddy
If you want:
1. Standard local port 80/443 access (requires permission to bind privileged ports or the relevant capability; `https://localhost/<app>/` or a custom LAN domain).
2. Local self-signed CA / mkcert TLS certificates outside of Tailscale.

Here is a 5-line `Caddyfile` to pair Caddy with DevProxy:

```caddyfile
localhost {
    tls internal
    reverse_proxy 127.0.0.1:8000
}
```

---

## Native Unix alternative (when you already use systemd)

This section is for replacing DevProxy's routing and launcher with native Linux tools; it is
different from [When to front with Caddy](#when-to-front-with-caddy), which keeps DevProxy
for routing/lifecycle and uses Caddy only for TLS. This recipe targets Linux with a user
systemd session and is not exercised by DevProxy's CI.

Let systemd own the listening socket and Caddy or nginx route `/app/*` to it. For an app
that only listens on a normal TCP port (for example `127.0.0.1:3000`), bridge the socket
with `systemd-socket-proxyd` and let the backend stop when idle.

1. Create `~/.config/systemd/user/app.socket`:

   ```ini
   [Socket]
   ListenStream=127.0.0.1:18000

   [Install]
   WantedBy=sockets.target
   ```

2. Create the socket proxy service `~/.config/systemd/user/app.service`:

   ```ini
   [Unit]
   Description=My app socket proxy
   Requires=app-backend.service
   After=app-backend.service

   [Service]
   Type=notify
   ExecStart=/usr/lib/systemd/systemd-socket-proxyd --exit-idle-time=5min 127.0.0.1:3000
   ```

   Create the backend service `~/.config/systemd/user/app-backend.service` with
   `StopWhenUnneeded=yes` so it exits when the proxy is idle:

   ```ini
   [Unit]
   Description=My app
   StopWhenUnneeded=yes

   [Service]
   ExecStart=%h/bin/myapp
   ```

   If the app supports socket activation (`LISTEN_FDS`), have its service receive the
   socket directly and omit `systemd-socket-proxyd`.

3. Route `/app/*` with Caddy or nginx. A `Caddyfile` for plain local HTTP:

   ```caddyfile
   http://localhost:8000 {
       handle_path /app/* {
           reverse_proxy 127.0.0.1:18000
       }
   }
   ```

   nginx equivalent, inside a `server {}` block:

   ```nginx
   location /app/ {
       proxy_pass http://127.0.0.1:18000/;
   }
   ```

4. Enable the socket and inspect the services:

   ```bash
   systemctl --user daemon-reload
   systemctl --user enable --now app.socket
   systemctl --user status app.socket app.service app-backend.service
   journalctl --user -f -u app.service -u app-backend.service
   ```

   The first connection activates the app. After the proxy's idle timeout it exits, and
   `StopWhenUnneeded=yes` lets the backend stop. The socket stays active, so the next
   connection starts it again.

5. Preview documentation without DevProxy:

   ```bash
   pandoc README.md -s -o index.html   # or: mdcat README.md
   ```

   Serve the generated HTML with Caddy's `file_server` if you want a browser preview.
   Mermaid diagrams still need a renderer (`mmdc`) or a network CDN.

---

## Systemd Service (Linux User Service)

To run DevProxy as a persistent background user daemon on Linux:

1. Create the systemd user service directory:
   ```bash
   mkdir -p ~/.config/systemd/user
   ```

2. Copy [`devproxy.service`](./devproxy.service) or create `~/.config/systemd/user/devproxy.service`:
   ```ini
   [Unit]
   Description=DevProxy Local Development Reverse Proxy & Port Allocator
   After=network.target

   [Service]
   Type=simple
   ExecStart=%h/go/bin/devproxy serve --bind 127.0.0.1 --port 8000
   Restart=on-failure
   RestartSec=3s
   Environment=PATH=%h/go/bin:%h/.local/bin:/usr/local/bin:/usr/bin:/bin

   [Install]
   WantedBy=default.target
   ```

   This assumes `go install` placed the binary at `~/go/bin/devproxy`; adjust `ExecStart` if your binary is elsewhere. For the service to survive logout, enable lingering with `loginctl enable-linger`.

3. Enable and start:
   ```bash
   systemctl --user daemon-reload
   systemctl --user enable --now devproxy
   ```

4. Verify status:
   ```bash
   systemctl --user status devproxy
   ```

---

## CLI Reference

### `devproxy serve`
Run the HTTP reverse proxy and dashboard.
* `--bind string`: Interface to bind (default: `127.0.0.1`). Non-loopback binds require an auth token.
* `--port int`: Listening port (default: `8000`).
* `--config string`: Custom path to `routes.json` (default: `~/.config/devproxy/routes.json`, or `$XDG_CONFIG_HOME/devproxy/routes.json` when `XDG_CONFIG_HOME` is set to an absolute path).
* `--auth-token string`: Bearer token for the dashboard and `/api/*` (or set `DEVPROXY_AUTH_TOKEN`). Required when binding non-loopback.
* `--allowed-host string`: Additional `Host` name to allow (repeatable). Use for Tailscale/MagicDNS hostnames; loopback and `*.localhost` are always allowed.
* `--pprof-addr string`: Optional loopback-only address for `net/http/pprof` (for example `127.0.0.1:6060`). It is off by default and exposes profiling endpoints; do not bind it to a non-loopback address.

### `devproxy alloc <name>`
Allocate or retrieve a port in the `18000-18999` range (idempotent). Allocation is best-effort: it scans the registry and probes with a short-lived listener; it does not reserve the port with the OS.
* If `--dir` is omitted, defaults to the current working directory.
* If a `Makefile` exists in the directory with `dev:` and/or `stop:` targets, automatically configures `--launch "make dev"` and `--stop "make stop"`.
* `--desc string`: Human-readable description for the dashboard.
* `--health string`: Health check path (default: `/health`).
* `--no-frontend`: Flag backend/CLI services; renders `README.md` on browser visit.
* `--launch string`: Shell command to launch service on-demand.
* `--dir string`: Working directory for launch command.
* `--stop string`: Command to stop the service.
* `--idle-timeout int`: Stop the service after N idle seconds (0 disables). Requires a `stop_cmd`; the reaper checks every 30 seconds.
* `--json`: Output `name`, `port`, `url`, `description`, and `launch_cmd` as JSON (not the full route entry).
* `--port int`: Proxy port used when constructing URLs in output (default: 8000).
* `--config string`: Custom `routes.json` path.

### `devproxy register <name> <port>`
Register an existing port with DevProxy.
* Accepts `--desc`, `--health`, `--launch`, `--dir`, `--stop`, `--idle-timeout`, `--no-frontend`, and `--config` with the same meanings as `alloc`.

### `devproxy port <name>`
Print the allocated port for an existing registered application. Useful inside Makefiles:
```makefile
PORT ?= $(shell devproxy port $(APP_NAME) 2>/dev/null || devproxy alloc $(APP_NAME))
```

### `devproxy init <name> [--lang <profile>] [--dir <path>]`
Scaffold a rootless Podman `Makefile` and register the project with DevProxy. Generated Makefiles default to `RUNTIME=krun`; use `RUNTIME=crun` on standard Podman without the krun runtime. Requires Podman (and krun for the default runtime). Also accepts `--desc`, `--health`, and `--config`.
Supported language profiles:
* `python` / `py`: Python 3.12-slim with pip cache volume and uvicorn/reload
* `node` / `nodejs` / `js` / `javascript` / `ts` / `typescript`: Node 22-slim with npm cache volume
* `go` / `golang`: Go 1.24-alpine with module cache volume
* `rust` / `rs`: Rust 1.85-slim with cargo cache volumes
* `lisp` / `common-lisp` / `cl`: SBCL via `daewok/lisp-devel` with Quicklisp volume
* `lean4` / `lean`: Lean 4 via `leanprover/lean4` with elan volume
* `ocaml` / `ml`: OCaml 5.2 via `ocaml/opam` with opam volume
* `haskell` / `hs`: GHC 9.8 via `haskell:9.8-slim` with cabal volume
* `elm`: Elm via Node 22-slim with elm-live and npm cache

### `devproxy list`
Print registered routes, ports, URLs, and descriptions. Health status is shown in the dashboard and by `GET /api/routes`.
* `--json`: Output the registered routes as JSON.
* `--port int`: Proxy port used when constructing URLs (default: 8000).
* `--config string`: Custom `routes.json` path.

### `devproxy launch <name>`
Launch the service in background using configured `launch_cmd`.

### `devproxy stop <name>`
Run the configured `stop_cmd` (if any), then terminate the managed process group or recorded pidfile after verifying its process identity. It no longer runs a blanket `fuser -k`; if a service is still healthy on its allocated port, `stop` returns an error instead of killing an unrelated listener.

### `devproxy remove <name>`
Deregister a route. This does not stop a running service; the port becomes reusable only after the process exits.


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
