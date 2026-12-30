---
name: devproxy
description: Use DevProxy to allocate a local port and expose a service at http://localhost:8000/<name>/ with path-prefix routing, optional on-demand launch, and README/Mermaid preview. Use when a project needs a stable local URL, a collision-free dev port, or a local reverse-proxy route without TLS.
---

# DevProxy

DevProxy is a local-only convenience layer: a path-prefix reverse proxy, best-effort
port allocator (18000-18999), optional service launcher/idle reaper, and dashboard.
It is not a production proxy, a TLS terminator, or a replacement for systemd/Caddy.
See [docs/NATIVE.md](../../docs/NATIVE.md) for platform-native alternatives.

## Check availability

- Confirm `devproxy` is on PATH. From a repository checkout, build it with
  `go build -o devproxy .`.
- The proxy is usually already running. Check with `devproxy list --json`.
  If it is not, start it on loopback: `devproxy serve --bind 127.0.0.1 --port 8000`.
- Use the serve port in URLs below; the default is 8000.

## Standard workflow

1. Allocate or register a route. `alloc` is idempotent:
   ```bash
   PORT=$(devproxy alloc myapp --desc "My app" --health /health)
   ```
   If the directory has a Makefile with `dev` and `stop` targets, `alloc` wires those
   automatically. Otherwise configure the app to listen on `127.0.0.1:$PORT` and expose
   its health path. Never hardcode 3000/5000/8080.
2. Verify through the proxy:
   ```bash
   curl -fsS "http://localhost:8000/myapp/"
   ```
   The app is served under `/myapp/`; root-absolute asset/link URLs may need a
   base-path setting. DevProxy rewrites redirects, not app HTML.
3. Inspect and clean up:
   ```bash
   devproxy list --json
   devproxy port myapp
   devproxy remove myapp
   ```

For machine consumption, `devproxy alloc myapp --json` reports `name`, `port`, `url`,
`description`, and `launch_cmd`; `devproxy list --json` reports the registered routes.

## On-demand launch and idle stop

Register launch/stop commands when the service should start on request:

```bash
devproxy register myapp "$PORT" --health /health \
  --launch "make dev" --dir /path/to/project \
  --stop "make stop" --idle-timeout 300
```

`serve` starts an unhealthy route on request and stops it after the idle timeout.
You can also control it explicitly:

```bash
devproxy launch myapp
devproxy stop myapp
```

`--idle-timeout` requires a `--stop` command; the reaper checks every 30 seconds.
Launch, stop, and init are unsupported on Windows; use WSL or a native supervisor there.

## Headless README preview

For CLI/library projects, register with `--no-frontend`. Visiting the route renders
`README.md` as HTML. Mermaid diagrams load from jsDelivr, so network access is needed.
This is an optional convenience, not part of proxy routing.

## Scaffolding (optional)

Use `devproxy init <name> --lang <profile>` only when the user wants a rootless Podman/krun
Makefile scaffold; it requires Podman (and krun for the default runtime).

## Safety and isolation

- Never bind the app or proxy to `0.0.0.0` unless the user explicitly wants LAN access.
  A non-loopback `serve` bind requires `--auth-token` or `DEVPROXY_AUTH_TOKEN`;
  `--allowed-host` is for Tailscale/MagicDNS hosts.
- The dashboard and `/api/*` can allocate/register/remove routes and start/stop
  services. Treat the listener as a control plane; do not expose it to untrusted
  networks. There is no TLS.
- Use `--config` or an isolated `XDG_CONFIG_HOME`/`HOME` for tests so temporary routes
  do not touch the real user registry. Clean up temporary routes.
- Prefer the CLI/API over editing `routes.json` by hand; concurrent writers are
  file-locked.
- `alloc` is best-effort, not an OS reservation. For a stable Linux setup, prefer
  systemd socket activation plus Caddy/nginx; see [docs/NATIVE.md](../../docs/NATIVE.md).
