#!/usr/bin/env python3
"""Record the DevProxy demo video with Playwright and male TTS narration.

Requirements:
  - Go toolchain, ffmpeg/ffprobe
  - Python 3 with `playwright` and `edge-tts` installed
  - Playwright Chromium installed (`playwright install chromium`)

Usage:
  python3 demo/record_demo.py --output demo/devproxy-demo.mp4

The script builds DevProxy and the demo app into a temporary directory, starts a
private DevProxy server, records a browser session, synthesizes narration with
edge-tts, and muxes the result with ffmpeg. It does not touch the real user home.
"""

from __future__ import annotations

import argparse
import asyncio
import os
import shlex
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DEMO = ROOT / "demo"
DEFAULT_VOICE = "en-US-AndrewNeural"
LOCAL_BROWSERS = ROOT / ".tools" / "ms-playwright"
if LOCAL_BROWSERS.is_dir():
    os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", str(LOCAL_BROWSERS))

SCENES = [
    {
        "caption": "DevProxy: local reverse proxy, port allocator, on-demand launcher",
        "narration": "This is DevProxy, a small local reverse proxy, port allocator, and on-demand service launcher. It is built for development workflows and AI coding agents.",
    },
    {
        "caption": "Dashboard: registered routes, health, and launch/stop controls",
        "narration": "The dashboard shows every registered route, its allocated port, health status, and lifecycle controls. Ports come from a fixed best-effort range.",
    },
    {
        "caption": "Headless service: README and Mermaid preview",
        "narration": "Routes marked no-frontend render their README directly. Markdown, code, links, and Mermaid diagrams work without a separate web interface.",
    },
    {
        "caption": "Request an offline route: DevProxy launches it on demand",
        "narration": "Now we request the demo app while it is offline. DevProxy starts the configured command on demand and shows a splash screen while waiting for the health check.",
    },
    {
        "caption": "On-demand app served behind /demo-app/",
        "narration": "The app is now healthy and served behind its path prefix. No manual port selection, hostname setup, or extra browser tab was needed.",
    },
    {
        "caption": "Stop returns the service to offline",
        "narration": "Back on the dashboard, the service is online. Stop runs the configured stop path, clears the managed process, and returns the route to offline.",
    },
    {
        "caption": "MIT-licensed, stdlib-only Go binary; tests, CI, and honest limits",
        "narration": "DevProxy is an MIT licensed Go sample with tests, CI, a dependency-free runtime, and documented limits. The full comparison and supply-chain assessment are in the repository.",
    },
]


def require_tool(name: str) -> None:
    if shutil.which(name) is None:
        raise SystemExit(f"required tool not found: {name}")


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def run(cmd: list[str], *, cwd: Path | None = None, env: dict | None = None, capture: bool = False) -> subprocess.CompletedProcess:
    result = subprocess.run(
        cmd,
        cwd=str(cwd) if cwd else None,
        env=env,
        text=True,
        stdout=subprocess.PIPE if capture else None,
        stderr=subprocess.STDOUT if capture else None,
        check=False,
    )
    if result.returncode != 0:
        output = result.stdout or ""
        raise RuntimeError(f"command failed ({result.returncode}): {' '.join(cmd)}\n{output}")
    return result


def wait_http(url: str, timeout: float = 15.0) -> None:
    deadline = time.monotonic() + timeout
    last_error: Exception | None = None
    while time.monotonic() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=1.0) as response:
                if response.status < 400:
                    return
        except Exception as exc:  # noqa: BLE001 - polling a local service
            last_error = exc
        time.sleep(0.1)
    raise RuntimeError(f"service did not become ready at {url}: {last_error}")


async def synthesize(text: str, out: str, voice: str) -> None:
    import edge_tts

    last_error: Exception | None = None
    for attempt in range(3):
        try:
            await edge_tts.Communicate(text, voice).save(out)
            return
        except Exception as exc:  # noqa: BLE001 - service can transiently close
            last_error = exc
            if attempt < 2:
                await asyncio.sleep(1.0)
    raise RuntimeError(f"edge-tts failed after retries: {last_error}")


def generate_audio(audio_dir: Path, voice: str) -> tuple[list[Path], list[float]]:
    try:
        import edge_tts  # noqa: F401
    except ImportError as exc:
        raise SystemExit(
            "edge-tts is not installed. Install it with `pip install edge-tts` "
            "or pass --no-tts to record a silent video."
        ) from exc

    audio_dir.mkdir(parents=True, exist_ok=True)
    paths: list[Path] = []
    for index, scene in enumerate(SCENES, start=1):
        path = audio_dir / f"scene-{index:02d}.mp3"
        asyncio.run(synthesize(scene["narration"], str(path), voice))
        paths.append(path)

    durations: list[float] = []
    for path in paths:
        out = subprocess.check_output(
            [
                "ffprobe",
                "-v",
                "error",
                "-show_entries",
                "format=duration",
                "-of",
                "default=noprint_wrappers=1:nokey=1",
                str(path),
            ],
            text=True,
        )
        durations.append(float(out.strip()))
    return paths, durations


def add_caption(page, text: str) -> None:
    page.evaluate(
        """(text) => {
            let el = document.getElementById('devproxy-demo-caption');
            if (!el) {
                el = document.createElement('div');
                el.id = 'devproxy-demo-caption';
                el.style.position = 'fixed';
                el.style.left = '50%';
                el.style.bottom = '28px';
                el.style.transform = 'translateX(-50%)';
                el.style.zIndex = '2147483647';
                el.style.background = 'rgba(2, 6, 23, 0.90)';
                el.style.color = '#f8fafc';
                el.style.border = '1px solid rgba(148, 163, 184, 0.35)';
                el.style.borderRadius = '999px';
                el.style.padding = '12px 20px';
                el.style.font = '600 16px system-ui, sans-serif';
                el.style.maxWidth = '90vw';
                el.style.textAlign = 'center';
                el.style.boxShadow = '0 10px 30px rgba(0,0,0,.35)';
                el.style.pointerEvents = 'none';
                document.body.appendChild(el);
            }
            el.textContent = text;
        }""",
        text,
    )


def build_assets(tmp: Path, env: dict) -> tuple[Path, Path]:
    devproxy = tmp / "devproxy"
    demo_app = tmp / "demo-app"
    run(["go", "build", "-trimpath", "-o", str(devproxy), "."], cwd=ROOT, env=env)
    run(["go", "build", "-trimpath", "-o", str(demo_app), "./demo/app"], cwd=ROOT, env=env)
    return devproxy, demo_app


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", default=str(DEMO / "devproxy-demo.mp4"))
    parser.add_argument("--poster", default=str(DEMO / "devproxy-demo-poster.png"))
    parser.add_argument("--voice", default=DEFAULT_VOICE)
    parser.add_argument("--no-tts", action="store_true")
    args = parser.parse_args()

    for tool in ("go", "ffmpeg", "ffprobe"):
        require_tool(tool)
    try:
        import playwright  # noqa: F401
    except ImportError as exc:
        raise SystemExit("playwright is not installed; run `pip install playwright` and `playwright install chromium`") from exc

    output = Path(args.output).resolve()
    poster = Path(args.poster).resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    poster.parent.mkdir(parents=True, exist_ok=True)

    tmp = Path(tempfile.mkdtemp(prefix="devproxy-demo-"))
    devproxy_proc: subprocess.Popen | None = None
    devproxy_path: Path | None = None
    runtime_env: dict | None = None
    config: Path | None = None
    try:
        build_env = os.environ.copy()
        build_env["CGO_ENABLED"] = "0"
        devproxy, demo_app = build_assets(tmp, build_env)
        devproxy_path = devproxy

        runtime_env = os.environ.copy()
        runtime_env["HOME"] = str(tmp / "home")
        runtime_env["XDG_CONFIG_HOME"] = str(tmp / "xdg")
        runtime_env.pop("DEVPROXY_AUTH_TOKEN", None)
        runtime_env.pop("DEVPROXY_TEST_HELPER_PORT", None)
        (tmp / "home").mkdir()
        (tmp / "xdg").mkdir()
        config = tmp / "routes.json"

        def dp(*args: str) -> str:
            return run([str(devproxy), *args], env=runtime_env, capture=True).stdout.strip()

        app_port = int(dp("alloc", "demo-app", "--desc", "On-demand demo service", "--health", "/health", "--config", str(config)))
        launch = f"{shlex.quote(str(demo_app))} --port {app_port} --startup-delay 2s"
        dp("alloc", "demo-app", "--desc", "On-demand demo service", "--health", "/health", "--launch", launch, "--dir", str(DEMO / "app"), "--config", str(config))
        dp("alloc", "demo-docs", "--desc", "Headless documentation route", "--no-frontend", "--dir", str(DEMO / "docs"), "--config", str(config))

        proxy_port = free_port()
        log_path = tmp / "devproxy.log"
        log = open(log_path, "wb")
        devproxy_proc = subprocess.Popen(
            [str(devproxy), "serve", "--bind", "127.0.0.1", "--port", str(proxy_port), "--config", str(config)],
            env=runtime_env,
            stdout=log,
            stderr=subprocess.STDOUT,
        )
        base = f"http://127.0.0.1:{proxy_port}"
        wait_http(base + "/")

        if args.no_tts:
            audio_paths: list[Path] = []
            durations = [4.0] * len(SCENES)
        else:
            audio_paths, durations = generate_audio(tmp / "audio", args.voice)

        video_dir = tmp / "video"
        with __import__("playwright.sync_api", fromlist=["sync_playwright"]).sync_playwright() as p:
            browser = p.chromium.launch(headless=True)
            context = browser.new_context(
                viewport={"width": 1280, "height": 720},
                record_video_dir=str(video_dir),
                record_video_size={"width": 1280, "height": 720},
            )
            record_start = time.monotonic()
            page = context.new_page()
            scene_starts: list[float] = []

            def scene(index: int, action) -> None:
                scene_start = time.monotonic()
                scene_starts.append(scene_start - record_start)
                action()
                caption = SCENES[index]["caption"]
                add_caption(page, caption)
                remaining = durations[index] - (time.monotonic() - scene_start)
                if remaining > 0:
                    time.sleep(remaining)

            scene(0, lambda: (page.goto(base + "/"), page.wait_for_selector("text=demo-app", timeout=10000)))
            page.screenshot(path=str(poster))

            scene(1, lambda: (page.wait_for_selector("text=demo-app"), page.mouse.move(640, 360)))
            scene(2, lambda: (page.goto(base + "/demo-docs/"), page.wait_for_selector("text=DevProxy Demo Docs", timeout=10000)))
            scene(3, lambda: (page.goto(base + "/demo-app/"), page.wait_for_selector("text=Starting demo-app", timeout=10000)))
            scene(4, lambda: page.wait_for_selector("text=Hello from the demo app", timeout=20000))
            scene(5, lambda: (page.goto(base + "/"), page.wait_for_selector("text=demo-app", timeout=10000), page.locator(".service-card").filter(has_text="demo-app").get_by_role("button", name="Stop").click(), page.locator(".service-card").filter(has_text="demo-app").get_by_role("button", name="▶ Launch").wait_for(timeout=15000)))
            scene(6, lambda: (page.wait_for_selector("text=demo-app"), page.mouse.move(640, 360)))

            context.close()
            video_path = page.video.path()
            browser.close()

        final_audio = None
        if audio_paths:
            filter_parts = []
            for index, (_, start) in enumerate(zip(audio_paths, scene_starts)):
                delay_ms = int(start * 1000)
                filter_parts.append(f"[{index}:a]adelay={delay_ms}:all=1[a{index}]")
            filter_parts.append("".join(f"[a{i}]" for i in range(len(audio_paths))) + f"amix=inputs={len(audio_paths)}:normalize=0[aout]")
            final_audio = tmp / "narration.wav"
            cmd = ["ffmpeg", "-y"]
            for path in audio_paths:
                cmd += ["-i", str(path)]
            cmd += ["-filter_complex", ";".join(filter_parts), "-map", "[aout]", "-c:a", "pcm_s16le", str(final_audio)]
            run(cmd)

        if final_audio is not None:
            run([
                "ffmpeg", "-y", "-i", str(video_path), "-i", str(final_audio),
                "-filter_complex", "[1:a]apad[a]",
                "-map", "0:v", "-map", "[a]",
                "-c:v", "libx264", "-preset", "medium", "-crf", "23", "-pix_fmt", "yuv420p",
                "-c:a", "aac", "-b:a", "192k", "-shortest", "-movflags", "+faststart",
                str(output),
            ])
        else:
            run([
                "ffmpeg", "-y", "-i", str(video_path),
                "-c:v", "libx264", "-preset", "medium", "-crf", "23", "-pix_fmt", "yuv420p",
                "-an", "-movflags", "+faststart", str(output),
            ])
        print(f"recorded {output}")
        print(f"poster   {poster}")
        return 0
    finally:
        if devproxy_path is not None and runtime_env is not None and config is not None:
            try:
                subprocess.run(
                    [str(devproxy_path), "stop", "demo-app", "--config", str(config)],
                    env=runtime_env,
                    stdout=subprocess.DEVNULL,
                    stderr=subprocess.DEVNULL,
                    timeout=5,
                    check=False,
                )
            except Exception:  # noqa: BLE001 - best-effort cleanup
                pass
        if devproxy_proc is not None:
            try:
                devproxy_proc.terminate()
                devproxy_proc.wait(timeout=5)
            except Exception:  # noqa: BLE001 - best-effort cleanup
                devproxy_proc.kill()
        shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
