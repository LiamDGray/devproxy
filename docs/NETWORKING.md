# Networking, Tailscale, and Caddy

This page covers exposing DevProxy beyond loopback. The default is loopback-only and
DevProxy has no TLS; read the [security summary](../README.md) before exposing it. For
platform-native service and proxy recipes, see [NATIVE.md](NATIVE.md).

## Tailscale Serve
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

## Reaching DevProxy from a Tailnet device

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

### If the tailnet IP works but the `*.ts.net` name does not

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

## Fronting DevProxy with Caddy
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
