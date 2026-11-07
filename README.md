# DevProxy

> **Lightweight local reverse proxy, port allocator, and service coordinator for multi-project development and AI coding agents.**

DevProxy eliminates local port collision nightmares (`EADDRINUSE`) when developing dozens of projects, spinning up microservices, or running autonomous AI coding agents in parallel.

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

* **Port Range Coordination (`18000–18999`)**: Deterministically isolates and reserves ports for local services. No more guessing which app is hogging `3000`, `8080`, or `5000`.
* **Top-Level Folder Routing**: Access any registered app directly via `http://localhost:8000/<app-name>/`. Proxied apps appear under top-level folders with automatic path forwarding and redirect rewriting, eliminating fragile subdomain and DNS setup.
* **Agent-Friendly CLI**: Designed specifically for CI/CD and AI agent tools (Claude Code, Antigravity, Cursor, Aider). Agents allocate their own isolated ports programmatically.
* **Headless Service Previews**: Flag backend or CLI tools with `--no-frontend`; visiting their folder renders their `README.md` styled with a dark theme and native Mermaid diagram support.
* **On-Demand Lifecycle Launcher**: Launch Podman/Docker containers or background servers on demand when their endpoint is requested.
* **Zero Runtime Dependencies**: Written in Go with `CGO_ENABLED=0`—a single static binary with no external runtimes required.

---

## Quickstart

### 1. Installation

**Download pre-built binary:**
Download the binary for your platform (Linux, macOS, Windows) from the [Releases](https://github.com/liamg/devproxy/releases) page.

**Or install via Go:**
```bash
go install github.com/liamg/devproxy@latest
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

## Agent Integration (`AGENTS.md` / Prompts)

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
   This reserves an available port in `18000-18999` and routes `http://localhost:8000/<app-name>/` -> `127.0.0.1:$PORT`.
3. **Configure your server/container** to listen on `127.0.0.1:$PORT` (or pass `-p $PORT:$PORT` / `-e PORT=$PORT`).
4. **Inspect existing routes**:
   - Web Dashboard: `http://localhost:8000`
   - CLI: `devproxy list`
```

---

## Architecture & Security: Should you put Caddy in front?

DevProxy is designed to run securely out-of-the-box on your local machine by binding **strictly to `127.0.0.1`**.

### When to use standalone DevProxy
* For local-only development on your laptop/workstation.
* Apps appear directly under `http://localhost:8000/<app-name>/`.

### When to use Tailscale Serve (No Caddy Required)
Because apps are served under top-level folders on a single host/port, you can expose DevProxy across your entire Tailnet with automatic HTTPS using `tailscale serve` alone:

```bash
tailscale serve --bg 8000
```

This immediately exposes:
* **Dashboard**: `https://<your-node>.ts.net/`
* **Proxied Apps**: `https://<your-node>.ts.net/<app-name>/`

All links, health checks, and relative assets work out of the box with zero Caddy configuration.

### When to front with Caddy
If you want:
1. Standard local port 80/443 access without sudo (`https://localhost/<app>/` or custom LAN domain).
2. Local self-signed CA / mkcert TLS certificates outside of Tailscale.

Here is a 5-line `Caddyfile` to pair Caddy with DevProxy:

```caddyfile
localhost {
    tls internal
    reverse_proxy 127.0.0.1:8000
}
```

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
   Description=DevProxy Local Development Reverse Proxy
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
* `--bind string`: Interface to bind (default: `127.0.0.1`).
* `--port int`: Listening port (default: `8000`).
* `--config string`: Custom path to `routes.json` (default: `~/.config/devproxy/routes.json`).

### `devproxy alloc <name>`
Allocate or retrieve a reserved port in the `18000-18999` range (idempotent).
* If `--dir` is omitted, defaults to the current working directory.
* If a `Makefile` exists in the directory with `dev:` and/or `stop:` targets, automatically configures `--launch "make dev"` and `--stop "make stop"`.
* `--desc string`: Human-readable description for the dashboard.
* `--health string`: Health check path (default: `/health`).
* `--no-frontend`: Flag backend/CLI services; renders `README.md` on browser visit.
* `--launch string`: Shell command to launch service on-demand.
* `--dir string`: Working directory for launch command.
* `--stop string`: Command to stop the service.
* `--json`: Output full route metadata in JSON format.

### `devproxy port <name>`
Print the allocated port for an existing registered application. Useful inside Makefiles:
```makefile
PORT ?= $(shell devproxy port $(APP_NAME) 2>/dev/null || devproxy alloc $(APP_NAME))
```

### `devproxy init <name> [--lang <profile>] [--dir <path>]`
Scaffold a standard rootless Podman zero-build `Makefile` and register the project with DevProxy.
Supported language profiles:
* `python` / `py`: Python 3.12-slim with pip cache volume and uvicorn/reload
* `node` / `ts` / `js`: Node 22-slim with npm cache volume
* `go` / `golang`: Go 1.24-alpine with module cache volume
* `rust` / `rs`: Rust 1.85-slim with cargo cache volumes
* `lisp` / `common-lisp` / `cl`: SBCL via `daewok/lisp-devel` with Quicklisp volume
* `lean4` / `lean`: Lean 4 via `leanprover/lean4` with elan volume
* `ocaml` / `ml`: OCaml 5.2 via `ocaml/opam` with opam volume
* `haskell` / `hs`: GHC 9.8 via `haskell:9.8-slim` with cabal volume
* `elm`: Elm via Node 22-slim with elm-live and npm cache

### `devproxy list`
Print all currently registered routes, targets, descriptions, and health statuses.

### `devproxy launch <name>`
Launch the service in background using configured `launch_cmd`.

### `devproxy stop <name>`
Stop the service using configured `stop_cmd`.

### `devproxy remove <name>`
Deregister a route and release its port allocation.

---

## License

[MIT](./LICENSE) © Liam
