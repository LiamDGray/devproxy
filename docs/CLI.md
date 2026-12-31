# CLI Reference

Complete command and flag reference. For a first run, see the [README quickstart](../README.md#quickstart).

## `devproxy serve`
Run the HTTP reverse proxy and dashboard.
* `--bind string`: Interface to bind (default: `127.0.0.1`). Non-loopback binds require an auth token.
* `--port int`: Listening port (default: `8000`).
* `--config string`: Custom path to `routes.json` (default: `~/.config/devproxy/routes.json`, or `$XDG_CONFIG_HOME/devproxy/routes.json` when `XDG_CONFIG_HOME` is set to an absolute path).
* `--auth-token string`: Bearer token for the dashboard and `/api/*` (or set `DEVPROXY_AUTH_TOKEN`). Required when binding non-loopback.
* `--allowed-host string`: Additional `Host` name to allow (repeatable). Use for Tailscale/MagicDNS hostnames; loopback and `*.localhost` are always allowed.
* `--pprof-addr string`: Optional loopback-only address for `net/http/pprof` (for example `127.0.0.1:6060`). It is off by default and exposes profiling endpoints; do not bind it to a non-loopback address.

## `devproxy alloc <name>`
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

## `devproxy register <name> <port>`
Register an existing port with DevProxy.
* Accepts `--desc`, `--health`, `--launch`, `--dir`, `--stop`, `--idle-timeout`, `--no-frontend`, and `--config` with the same meanings as `alloc`.

## `devproxy port <name>`
Print the allocated port for an existing registered application. Useful inside Makefiles:
```makefile
PORT ?= $(shell devproxy port $(APP_NAME) 2>/dev/null || devproxy alloc $(APP_NAME))
```

## `devproxy init <name> [--lang <profile>] [--dir <path>]`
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

## `devproxy list`
Print registered routes, ports, URLs, and descriptions. Health status is shown in the dashboard and by `GET /api/routes`.
* `--json`: Output the registered routes as JSON.
* `--port int`: Proxy port used when constructing URLs (default: 8000).
* `--config string`: Custom `routes.json` path.

## `devproxy launch <name>`
Launch the service in background using configured `launch_cmd`.

## `devproxy stop <name>`
Run the configured `stop_cmd` (if any), then terminate the managed process group or recorded pidfile after verifying its process identity. It no longer runs a blanket `fuser -k`; if a service is still healthy on its allocated port, `stop` returns an error instead of killing an unrelated listener.

## `devproxy remove <name>`
Deregister a route. This does not stop a running service; the port becomes reusable only after the process exits.
