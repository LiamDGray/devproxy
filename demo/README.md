# DevProxy demo

The committed recording shows DevProxy doing its core local-development loop:

1. The dashboard lists registered routes, ports, health, and lifecycle buttons.
2. A headless `--no-frontend` route renders its README and Mermaid diagram.
3. Requesting an offline app triggers `launch_cmd`, shows the startup splash, and
   serves the app under `/demo-app/`.
4. Stopping the app returns the route to offline.

Watch [devproxy-demo.mp4](devproxy-demo.mp4); the poster frame is
[devproxy-demo-poster.png](devproxy-demo-poster.png). The recording is 1280x720,
66 seconds, H.264 + AAC, with narration by the `en-US-AndrewNeural` male voice.

## Files

- [`app/main.go`](app/main.go) — tiny Go HTTP app with `/health` and a startup delay so
  the on-demand splash is visible.
- [`docs/README.md`](docs/README.md) — sample headless documentation page with Markdown
  and a Mermaid diagram.
- [`record_demo.py`](record_demo.py) — builds DevProxy and the demo app, starts a private
  DevProxy server, records the browser session with Playwright, synthesizes narration
  with `edge-tts`, and muxes the result with ffmpeg.

## Re-run

### Bootstrap everything with one script

```bash
./demo/install_tools.sh
source .tools/env.sh
python demo/record_demo.py
```

Or install and record in one command:

```bash
./demo/install_tools.sh --run
```

[`install_tools.sh`](install_tools.sh) checks for Go 1.26+, Python 3.10+, ffmpeg/ffprobe,
pinned Python packages (`playwright==1.60.0`, `edge-tts==7.4.3`), and Playwright Chromium.
It installs missing system packages through the host package manager (which may request
sudo), downloads Go from go.dev with SHA-256 verification if needed, installs Chromium
with `playwright install chromium`, and keeps the virtualenv, Go, and browser under
`.tools/` in this repository. It writes `.tools/env.sh` with the required environment.
`DEVPROXY_DEMO_TOOLS_DIR` can point the install somewhere else.

The script uses a temporary directory for the DevProxy config/logs and overrides
`HOME`/`XDG_CONFIG_HOME` for the spawned DevProxy process; it does not write the real
user config. It needs network access for TTS and for the Mermaid CDN if the diagram is
to render. Use `--no-tts` for a silent recording, or override `--voice`, `--output`, or
`--poster`.

### Manual fallback

Requirements: Go 1.26+, Python 3 with `playwright==1.60.0` and `edge-tts==7.4.3`,
Playwright Chromium (`playwright install chromium`), `ffmpeg`, and `ffprobe`.

```bash
python3 -m venv .tools/venv
. .tools/venv/bin/activate
pip install 'playwright==1.60.0' 'edge-tts==7.4.3'
playwright install chromium
python3 demo/record_demo.py
```

The committed video was recorded with Playwright 1.60.0 and edge-tts 7.4.3 on
2026-12-30.
