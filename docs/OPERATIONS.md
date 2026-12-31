# Operations

Running DevProxy itself as a service. For replacing DevProxy with platform-native tools,
see [NATIVE.md](NATIVE.md).

## Systemd user service

To run DevProxy as a persistent background user daemon on Linux:

1. Create the systemd user service directory:
   ```bash
   mkdir -p ~/.config/systemd/user
   ```

2. Copy [`devproxy.service`](../devproxy.service) or create `~/.config/systemd/user/devproxy.service`:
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
