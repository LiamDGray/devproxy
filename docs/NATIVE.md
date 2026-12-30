# Native service and proxy options by platform

DevProxy is a cross-platform convenience layer for local development. It does not replace
each platform's service manager or a mature reverse proxy. This page lists the native
building blocks and concrete recipes for when you would rather compose them yourself.

"Native" here means the platform's own service manager plus a conventional reverse proxy
installed from the OS package manager or a vendor. Only IIS is built into Windows; macOS,
the BSDs, and Linux normally install Caddy or nginx separately. These recipes are
illustrative and are not exercised by DevProxy's CI.

| Platform | Path routing | On-demand start | Idle stop | Status / logs | Docs preview |
| --- | --- | --- | --- | --- | --- |
| Linux (systemd) | Caddy or nginx | user `.socket` + `.service` | `systemd-socket-proxyd --exit-idle-time` + `StopWhenUnneeded=yes` | `systemctl --user`, `journalctl --user` | `pandoc`, `mdcat` |
| macOS | Caddy or nginx | `launchd` `Sockets` (app must use `launch_activate_socket`) | No stock idle timer; app or wrapper must exit | `launchctl`, `log show` / `log stream` | `pandoc`, `mdcat` |
| BSDs | Caddy or nginx; OpenBSD `relayd` / `httpd` | `rc.d` / `service` / `rcctl`; `inetd` is the old per-connection option | No single cross-BSD idle primitive; app or wrapper must stop | `service`, `rcctl`, system logs | `pandoc`, `mdcat` |
| Windows | IIS + ARR/URL Rewrite; Caddy or nginx | Service Control Manager or Task Scheduler | No stock socket activation or idle-exit; service must stop itself | `Get-Service`, Event Viewer | `pandoc`, `mdcat` (Windows builds) |

## Linux (systemd)

On Linux with a user systemd session, systemd can own the socket, Caddy or nginx can route
paths, and `systemd-socket-proxyd` can bridge to an app that only knows how to listen on a
normal TCP port.

Let systemd own `127.0.0.1:18000` with `~/.config/systemd/user/app.socket`:

```ini
[Socket]
ListenStream=127.0.0.1:18000

[Install]
WantedBy=sockets.target
```

Create `~/.config/systemd/user/app.service` for an app that listens on
`127.0.0.1:3000`:

```ini
[Unit]
Description=My app socket proxy
Requires=app-backend.service
After=app-backend.service

[Service]
Type=notify
ExecStart=/usr/lib/systemd/systemd-socket-proxyd --exit-idle-time=5min 127.0.0.1:3000
```

Create `~/.config/systemd/user/app-backend.service` with `StopWhenUnneeded=yes` so the
backend can stop when the proxy is idle:

```ini
[Unit]
Description=My app
StopWhenUnneeded=yes

[Service]
ExecStart=%h/bin/myapp
```

If the app supports socket activation (`LISTEN_FDS`), let its service receive the socket
directly and omit `systemd-socket-proxyd`.

Route `/app/*` with Caddy or nginx. A `Caddyfile` for plain local HTTP:

```caddyfile
http://localhost:8000 {
    handle_path /app/* {
        reverse_proxy 127.0.0.1:18000
    }
}
```

The nginx equivalent, inside a `server {}` block:

```nginx
location /app/ {
    proxy_pass http://127.0.0.1:18000/;
}
```

Enable the socket and inspect the services:

```bash
systemctl --user daemon-reload
systemctl --user enable --now app.socket
systemctl --user status app.socket app.service app-backend.service
journalctl --user -f -u app.service -u app-backend.service
```

The first connection activates the app. After the proxy's idle timeout it exits, and
`StopWhenUnneeded=yes` lets the backend stop. The socket stays active, so the next
connection starts it again.

On Linux without systemd, use your init or supervisor (OpenRC, runit, s6, and so on) plus
Caddy or nginx. Socket activation and idle stop depend on that supervisor.

## macOS

macOS does not ship a modern path-routing reverse proxy; use Caddy or nginx for `/app/*`
routing. Service management is `launchd`.

A per-user LaunchAgent can hold a socket with a `Sockets` dictionary. The app must cooperate
by calling `launch_activate_socket(3)` to receive the file descriptor; a normal app that
calls `bind(2)` itself cannot use this path.

```xml
<key>Sockets</key>
<dict>
    <key>Listener</key>
    <dict>
        <key>SockNodeName</key><string>127.0.0.1</string>
        <key>SockServiceName</key><string>3000</string>
        <key>SockType</key><string>stream</string>
    </dict>
</dict>
```

For a normal LaunchAgent that runs continuously, set `KeepAlive`/`RunAtLoad` as needed,
put it in `~/Library/LaunchAgents/`, and use:

```bash
launchctl bootstrap gui/$UID ~/Library/LaunchAgents/local.myapp.plist
launchctl print gui/$UID/local.myapp
launchctl bootout gui/$UID/local.myapp
```

Inspect logs with `log stream --predicate 'process == "myapp"'` or
`log show --last 5m --predicate 'process == "myapp"'`.

`launchd` has no stock idle-exit timer; its `TimeOut` key no longer does anything. An
on-demand app must exit itself when idle, or you keep it running. `EnablePressuredExit` is
for memory-pressure reclamation, not an idle timeout.

## BSDs

The BSDs use different service managers:

- **FreeBSD:** `rc.d` scripts with `service <name> start|stop|status`. `daemon(8)` can
  supervise and restart a process; `inetd`/`xinetd` can start a service per connection.
- **OpenBSD:** `rcctl enable|start|status <name>` with `/etc/rc.d/` scripts. Base-system
  `httpd` and `relayd` can serve and reverse-proxy HTTP; use Caddy or nginx when you need
  path-prefix rules.
- **NetBSD:** `/etc/rc.d` scripts and `rc.conf`, with Caddy or nginx from pkgsrc for path
  routing.

There is no single cross-BSD equivalent of systemd user socket units. `inetd`/`xinetd` is
the historical per-connection activation mechanism; for an idle-stop equivalent, the app or
a small wrapper must handle it. `daemon(8)` on FreeBSD supervises but does not provide
first-request activation.

## Windows

Windows has no stock socket-activation or idle-exit equivalent to systemd. Its native
choices are the Service Control Manager for persistent services and Task Scheduler for
start-at-logon/boot jobs.

For path routing, use IIS with Application Request Routing (ARR) and URL Rewrite, or
install Caddy or nginx for Windows. `netsh interface portproxy` is TCP forwarding only and
does not understand HTTP paths.

A Service Control Manager service can be created and inspected with PowerShell:

```powershell
New-Service -Name MyApp -BinaryPathName 'C:\tools\myapp.exe' -StartupType Manual
Start-Service MyApp
Get-Service MyApp
```

Use `sc.exe` or `New-Service` for system services and Task Scheduler for per-user startup.
Neither provides first-request activation or an idle-exit timer; the service must
implement its own idle shutdown. If you specifically want systemd socket activation on a
Windows machine, WSL2 with systemd is the closest path, but that is Linux-in-a-VM rather
than native Windows service management.

## Shared notes

- Caddy and nginx provide path routing on every platform; their configuration is the same
  in principle (`handle_path` or `location`).
- No platform here has a stock, cross-platform replacement for DevProxy's single binary,
  dashboard, path-prefix registration, and agent skill. The native stacks are more
  composable and more platform-specific.
- `pandoc README.md -s -o index.html` or `mdcat README.md` replaces the README preview.
  Mermaid still needs a renderer (`mmdc`) or the jsDelivr CDN.

## References

- [systemd-socket-proxyd](https://www.freedesktop.org/software/systemd/man/latest/systemd-socket-proxyd.html)
- [launchd.plist](https://keith.github.io/xcode-man-pages/launchd.plist.5.html)
- [FreeBSD rc scripting](https://docs.freebsd.org/en/articles/rc-scripting/)
- [OpenBSD rcctl](https://man.openbsd.org/rcctl.8)
- [IIS Application Request Routing](https://learn.microsoft.com/en-us/iis/extensions/arr-overview/installing-arr)
- [PowerShell New-Service](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.management/new-service)
