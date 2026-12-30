# DevProxy compared with similar tools

DevProxy is deliberately narrow: it combines a **local path-prefix reverse proxy**, a
**best-effort port allocator**, and an **on-demand service launcher** with README preview.
It is not a production ingress gateway, and it is a cross-platform convenience layer
rather than a replacement for systemd, Caddy, or nginx.

This is a feature orientation, not a benchmark. All cells were checked against the linked
official documentation on **2026-12-30**. `Yes` means the behavior is documented as a
built-in/core feature; `No` means no built-in behavior was found in those docs, not that it
is impossible with custom config or plugins. Comparable tools change quickly; verify the
linked source before relying on a cell.

## Positioning and local-development workflow

| Capability | DevProxy | [Portless](https://github.com/vercel-labs/portless) | [Caddy](https://caddyserver.com/docs/) | [Traefik Proxy](https://doc.traefik.io/traefik/) | [Nginx (OSS)](https://nginx.org/en/) | [Nginx Proxy Manager](https://nginxproxymanager.com/guide/) | [Zoraxy](https://github.com/tobychui/zoraxy) |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Primary purpose | Local dev reverse proxy, port allocator, service launcher, README preview | Stable named local URLs with automatic port assignment | General HTTP server and reverse proxy | Dynamic application proxy and service discovery | Web server, reverse proxy, load balancer | Web GUI for Nginx proxy hosts and SSL | Self-hosted HTTP reverse proxy and forwarding GUI |
| Local-development focus | Yes, by design; no TLS; optional admin token | Yes, by design | General-purpose | General-purpose / cloud-native | General-purpose | Self-hosted / home-lab | Self-hosted / home-lab |
| Distribution | Go static binary, `CGO_ENABLED=0`; source checkout only (no release/tag yet) | Node.js 24+ CLI (npm) | Go binary, all major platforms | Go binary/container | C packages/containers, many platforms | Pre-built Docker image | Go binary (Linux/Windows) and Docker |
| Install artifact size (linux/amd64, approx.) | **8.2 MB** stripped Go binary (8,196,248 bytes, final measurement) | **1.1 MB** npm package (unpacked, v0.19.0) | **18.0 MB** official tar.gz (v2.11.9) | **60.3 MB** official tar.gz (v3.8.3) | **63.7 MB** `nginx:stable` Docker image | **494.5 MB** Docker image (v2.17.1) | **113.5 MB** binary (v3.3.5) |
| Declared runtime dependencies | **0** Go modules (standard library only; module graph has only DevProxy) | **0** runtime npm dependencies; Node.js 24+ runtime; 8 dev dependencies | **55 direct / 112 indirect** Go modules (167 total) | **122 direct / 289 indirect** Go modules (411 total) | **0** package-manager deps; typical build links PCRE, zlib, OpenSSL | **50 direct npm deps** (27 backend + 23 frontend) plus Nginx/Node image | **25 direct / 201 indirect** Go modules (226 total) |
| Route naming / routing model | Path prefix `/<app>/`; subdomain requests redirect to the path-prefix URL | Hostname-based `*.localhost` URLs; alias static routes | Host/path matchers | Host/path rules; HTTP/TCP/UDP; providers discover services | Host/IP virtual servers and paths | Domain/forward-host proxy hosts; redirections and streams | Host/alias hostnames, virtual directories, streams |
| Automatic port allocation | Yes — scans its registry and probes `18000–18999`; best-effort, not OS-reserved | Yes — assigns an available port per dev server | No | No | No | No | No (has a port scanner utility) |
| Config / management source | CLI + `/api/*` + `routes.json`; reloads when the file changes | CLI, SDK, `portless.json`, MCP server | Caddyfile, JSON, admin API | Static config + dynamic providers (file, Docker, Kubernetes, etc.) | Config files + reload signals | Web UI | Web UI, config folder/database, CLI flags |
| Built-in web dashboard | Yes | No built-in dashboard (community companion tools exist) | No built-in GUI; admin API | Yes (API + dashboard, enabled via config) | No OSS GUI (NGINX Plus has one) | Yes | Yes |
| Management API | Yes — local `/api/*`; Host/Origin/Content-Type checks; optional bearer token, required for non-loopback bind | CLI/SDK/MCP server; no documented web UI API | Yes — REST admin API, default `localhost:2019` | Yes — API/dashboard endpoints | No runtime API in OSS | Web UI; no documented public REST API | Web UI; plugin and external-permission support |
| Agent integration | [Repo-local skill](../skills/devproxy/SKILL.md) + scriptable CLI and JSON output; no MCP server or SDK | Skill, MCP server, and SDK | None specific | None specific in Traefik Proxy (MCP Gateway is a separate product) | None specific | None specific | None specific |
| Request-triggered app launch | Yes — launches `launch_cmd` when a route is unhealthy; splash or 503/Retry-After | No — starts the wrapped dev command; proxy starts on demand | No | No | No | No | No |
| Idle app stop | Yes — optional idle timeout with `stop_cmd`; reaper checks every 30s | No app idle stop; the proxy has an `--idle-exit` option | No | No | No | No | No |
| Project/container scaffolding | Yes — `devproxy init` generates Podman/krun Makefiles for 9 language profiles | No | No | No | No | No | No |
| README/docs preview | Yes — `--no-frontend` renders Markdown and Mermaid | No | Static file serving only | No | Static file serving only | No | No |

## Proxy, security, and operations

| Capability | DevProxy | Portless | Caddy | Traefik Proxy | Nginx (OSS) | Nginx Proxy Manager | Zoraxy |
| --- | --- | --- | --- | --- | --- | --- | --- |
| TLS / automatic HTTPS | No; front it with Tailscale Serve, Caddy, or another terminator | Yes — local CA, HTTPS on 443 by default; `--no-tls` available | Yes — automatic HTTPS / ACME | Yes — ACME/Let's Encrypt and TLS configuration | Yes — manual TLS/SNI configuration | Yes — Let's Encrypt or custom certificates | Yes — ACME/TLS |
| Forward auth | Yes — per-route `forward_auth` in `routes.json`; no CLI flag; app routes only | No | Yes — `forward_auth` directive | Yes — ForwardAuth middleware | Yes — `auth_request` module | Access Lists/basic auth; no built-in forward-auth | Community Forward-Auth, plus OAuth2/reCAPTCHA |
| Load balancing | No — one upstream per route | No | Yes | Yes | Yes | No built-in; custom Nginx config possible | Yes |
| TCP/UDP proxying | No — HTTP reverse proxy only | No — HTTP local proxy | HTTP core; TCP/UDP via the third-party layer4 plugin | Yes | Yes | Yes — streams | Yes — stream proxy |
| Health checks | Yes — HTTP path probe on demand, dashboard, API, and launch path | MCP/SDK can wait for app readiness; no background health monitor documented | Yes — active/passive upstream health checks | Yes — service health checks | Passive health checks in OSS; active in NGINX Plus | No built-in; custom Nginx config possible | Yes — integrated uptime monitor |
| Metrics / tracing / logs | Dashboard health, launched-service logs; no metrics or tracing | CLI list/doctor; no documented metrics | Metrics, logs, profiling | Metrics, tracing, access/real-time logs | Access/error logs, `stub_status`; metrics via external exporter | Logs and audit log; no metrics | Logs and uptime monitor; no metrics/tracing documented |
| Admin authentication | Optional bearer token (required for non-loopback bind); no TLS | Local CLI; no admin web UI | No built-in user accounts; admin API defaults to localhost | Not built-in; secure API/dashboard with middleware | OS/config-file permissions | User management, permissions, audit log | Basic single-admin auth; `-noauth` for trusted/proxied setups |
| Plugin / extensibility | No plugin system; `routes.json` and launch/stop commands | No plugin system; SDK and companion tools | Modules/plugins (Go) | Go/WASM plugins, middleware and provider ecosystem | Modules, njs, third-party modules | Advanced custom Nginx configuration | Plugin system and community features |
| Supply-chain risk (qualitative) | **Low** runtime dependency risk: stdlib-only static binary; residual: Go toolchain, GitHub Actions (pinned by SHA), optional external commands, Mermaid CDN; SBOM + GitHub attestations in the release workflow; no published release yet | **Low–medium**: self-contained npm package, Node 24 runtime; npm/Node distribution and local CA trust | **Medium**: 167-module graph; official releases include SBOMs; upstream module and build risk | **Medium–high**: 411-module graph; large provider/plugin surface | **Medium**: C libraries/OpenSSL/zlib/PCRE depend on OS/distro updates | **High**: large Node/Nginx Docker image plus 50 direct npm dependencies | **Medium–high**: 226-module graph; plugins and community features |
| License | MIT | Apache-2.0 | Apache-2.0 | MIT | BSD-2-Clause | MIT | AGPL |
| Platform/runtime notes | Builds for Linux/macOS/Windows; CI runs tests on all three; Windows launcher is explicitly unsupported; launcher/scaffold need `bash`, `make`, Podman, and Unix process tools | Node.js 24+; macOS/Linux/Windows | Go binary; all major platforms | Go binary/container; Kubernetes, Docker, Swarm, and other providers | C; many OS/platforms | Requires Docker | Go binary Linux/Windows; Docker |

## Supply-chain snapshot

The dependency counts above are declared runtime dependencies from the primary manifest for
each project on 2026-12-30. `Install artifact size` is the published linux/amd64 artifact
where one exists; DevProxy's is the stripped binary built from this checkout. These are
orientation figures, not benchmarks. See [SUPPLY_CHAIN.md](SUPPLY_CHAIN.md) for the full
assessment, and review the numbers again after any comparable releases a major version.

## Which tool fits which need?

- **Use DevProxy** if you want a small local proxy with path-prefix routing, a fixed-range
  port allocator, request-triggered launch, optional idle stop, and README preview. Accept
  the current limits: no TLS, no mandatory admin authentication on loopback (a token is required for non-loopback binds), and Windows launcher runtime is explicitly unsupported (use WSL or a native supervisor). CI runs tests on Linux, macOS, and Windows. For platform-native setups, see [NATIVE.md](NATIVE.md): systemd on Linux, launchd on macOS, rc.d/rcctl on BSDs, and Windows services/IIS.
- **Use Portless** if you want stable `*.localhost` hostnames, automatic per-server port
  assignment, and built-in agent tooling (skill, MCP server, SDK). It requires Node.js 24+.
- **Use Caddy or Traefik** if you need production-grade TLS, load balancing, health checks,
  providers, and richer middleware. They are much broader than DevProxy.
- **Use Nginx or Nginx Proxy Manager** if you need a mature web server/proxy or a
  self-hosted GUI; Nginx Proxy Manager is Docker-based and focused on host/domain proxying.
- **Use Zoraxy** if you want a self-hosted GUI reverse proxy with ACME, streams, access
  controls, and an uptime monitor.
- **You can combine them:** a common local setup is DevProxy behind `tailscale serve` or
  Caddy, so TLS and authentication are handled by a tool built for that job.

## Sources checked

- **DevProxy:** this repository's [README.md](../README.md), [main.go](../main.go),
  [server.go](../server.go), [registry.go](../registry.go), and [launcher.go](../launcher.go).
- **Portless:** [repository README](https://github.com/vercel-labs/portless) and
  [documentation](https://portless.sh).
- **Caddy:** [documentation](https://caddyserver.com/docs/),
  [API](https://caddyserver.com/docs/api),
  [forward_auth](https://caddyserver.com/docs/caddyfile/directives/forward_auth),
  [reverse_proxy](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy),
  [layer4 plugin](https://github.com/mholt/caddy-l4), and
  [license](https://github.com/caddyserver/caddy/blob/master/LICENSE).
- **Traefik Proxy:** [documentation](https://doc.traefik.io/traefik/),
  [feature matrix](https://doc.traefik.io/traefik/features/),
  [API and dashboard](https://doc.traefik.io/traefik/reference/install-configuration/api-dashboard/),
  and [license](https://github.com/traefik/traefik/blob/main/LICENSE.md).
- **Nginx OSS:** [feature list](https://nginx.org/en/),
  [`auth_request`](https://nginx.org/en/docs/http/ngx_http_auth_request_module.html),
  [upstream health checks](https://nginx.org/en/docs/http/ngx_http_upstream_module.html),
  [NGINX Plus active health checks](https://docs.nginx.com/nginx/admin-guide/load-balancer/http-health-check/),
  and [license](https://nginx.org/LICENSE).
- **Nginx Proxy Manager:** [guide](https://nginxproxymanager.com/guide/),
  [repository](https://github.com/NginxProxyManager/nginx-proxy-manager), and
  [license](https://github.com/NginxProxyManager/nginx-proxy-manager/blob/master/LICENSE).
- **Zoraxy:** [repository README](https://github.com/tobychui/zoraxy).

### Measurement notes

- **DevProxy:** `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"` produced the measured
  binary (8,196,248 bytes after the final code changes); `go list -m all` showed only the
  DevProxy module. Re-measure after code changes.
- **Portless:** npm registry metadata for `portless@0.19.0` (`dist.unpackedSize`); the
  published manifest has no runtime `dependencies` field.
- **Caddy / Traefik / Zoraxy:** dependency counts are from the tagged `go.mod` files for
  the measured releases; sizes are the official linux/amd64 release assets.
- **Nginx / Nginx Proxy Manager:** Docker Hub `full_size` values for the `nginx:stable`
  and `jc21/nginx-proxy-manager:2.17.1` images; Nginx Proxy Manager package counts are from
  its backend and frontend `package.json` files.

Review this table again after a major release of any compared tool, or at least every six
months.
