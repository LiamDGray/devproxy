#!/usr/bin/env python3
"""Assign deterministic rootless Podman startup and stop commands to DevProxy services."""

from __future__ import annotations

import json
import os
import sys
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Dict, List

DEFAULT_ROUTES_PATH = Path.home() / ".config" / "devproxy" / "routes.json"

SERVICE_SPECS: Dict[str, Dict[str, Any]] = {
    "router-proxy": {
        "launch_cmd": "podman start router-proxy",
        "stop_cmd": "podman stop -t 2 router-proxy",
        "launch_dir": "/home/liam/src/multifam",
        "health_path": "/",
        "no_frontend": True,
    },
    "aegismcp": {
        "launch_cmd": "podman start aegismcp-gateway",
        "stop_cmd": "podman stop -t 2 aegismcp-gateway",
        "launch_dir": "/home/liam/src/aegismcp",
        "health_path": "/health",
        "no_frontend": True,
    },
    "procore": {
        "launch_cmd": "podman start procore-mcp",
        "stop_cmd": "podman stop -t 2 procore-mcp",
        "launch_dir": "/home/liam/src/procore-mcp",
        "health_path": "/",
        "no_frontend": True,
    },
    "aesop": {
        "launch_cmd": "podman start aesop-server",
        "stop_cmd": "podman stop -t 2 aesop-server",
        "launch_dir": "/home/liam/src/aesop",
        "health_path": "/api/health",
        "no_frontend": True,
    },
    "autolith": {
        "launch_cmd": "podman start autolith-harness",
        "stop_cmd": "podman stop -t 2 autolith-harness",
        "launch_dir": "/home/liam/src/autolith",
        "health_path": "/health",
        "no_frontend": True,
    },
    "strategy": {
        "launch_cmd": "podman compose up -d",
        "stop_cmd": "podman compose down",
        "launch_dir": "/home/liam/src/strategy",
        "health_path": "/",
        "no_frontend": True,
    },
    "cognisynth": {
        "launch_cmd": "./scripts/up.sh 18016",
        "stop_cmd": "./scripts/down.sh",
        "launch_dir": "/home/liam/src/cognisynth",
        "health_path": "/health",
        "no_frontend": True,
    },
    "paperclip": {
        "launch_cmd": "podman start paperclip-demo",
        "stop_cmd": "podman stop -t 2 paperclip-demo",
        "launch_dir": "/home/liam/src/fic",
        "health_path": "/api/health",
        "no_frontend": True,
    },
    "sillytavern": {
        "launch_cmd": "podman start sillytavern",
        "stop_cmd": "podman stop -t 2 sillytavern",
        "launch_dir": "/home/liam/src/SillyTavern",
        "health_path": "/",
        "no_frontend": False,
    },
    "steelman": {
        "launch_cmd": "podman start steelman",
        "stop_cmd": "podman stop -t 2 steelman",
        "launch_dir": "/home/liam/src/steelman",
        "health_path": "/",
        "no_frontend": False,
    },
    "stemtutor": {
        "launch_cmd": "podman start stemtutor",
        "stop_cmd": "podman stop -t 2 stemtutor",
        "launch_dir": "/home/liam/src/stemtutor",
        "health_path": "/",
        "no_frontend": False,
    },
    "subteachers": {
        "launch_cmd": "podman start subteachers",
        "stop_cmd": "podman stop -t 2 subteachers",
        "launch_dir": "/home/liam/src/subteachers.org",
        "health_path": "/",
        "no_frontend": False,
    },
    "realpeep": {
        "launch_cmd": "podman start realpeep",
        "stop_cmd": "podman stop -t 2 realpeep",
        "launch_dir": "/home/liam/src/realpeep",
        "health_path": "/",
        "no_frontend": False,
    },
    "gallery": {
        "launch_cmd": "podman start demo-gallery",
        "stop_cmd": "podman stop -t 2 demo-gallery",
        "launch_dir": "/home/liam/src/demo-gallery",
        "health_path": "/",
        "no_frontend": False,
    },
    "sigstead": {
        "launch_cmd": "podman start sigstead",
        "stop_cmd": "podman stop -t 2 sigstead",
        "launch_dir": "/home/liam/src/sigstead",
        "health_path": "/",
        "no_frontend": False,
    },
    "intersect": {
        "launch_cmd": "podman start intersect",
        "stop_cmd": "podman stop -t 2 intersect",
        "launch_dir": "/home/liam/src/intersect",
        "health_path": "/api/health",
        "no_frontend": False,
    },
    "agent-debate": {
        "launch_cmd": "podman start agent-debate",
        "stop_cmd": "podman stop -t 2 agent-debate",
        "launch_dir": "/home/liam/src/agent-debate",
        "health_path": "/",
        "no_frontend": True,
    },
    "name-check": {
        "launch_cmd": "podman start name-conflict-check",
        "stop_cmd": "podman stop -t 2 name-conflict-check",
        "launch_dir": "/home/liam/src/name-conflict-check",
        "health_path": "/",
        "no_frontend": True,
    },
    "token-auth": {
        "launch_cmd": "podman start token-auth",
        "stop_cmd": "podman stop -t 2 token-auth",
        "launch_dir": "/home/liam/src/demo-gallery/token-auth-service",
        "health_path": "/api/pending",
        "no_frontend": True,
    },
    "loc3net": {
        "launch_cmd": "podman start loc3net-demo",
        "stop_cmd": "podman stop -t 2 loc3net-demo",
        "launch_dir": "/home/liam/src/loc3net",
        "health_path": "/",
        "no_frontend": False,
    },
    "gkd": {
        "launch_cmd": "podman start gkd-demo",
        "stop_cmd": "podman stop -t 2 gkd-demo",
        "launch_dir": "/home/liam/src/gkd-main",
        "health_path": "/",
        "no_frontend": False,
    },
    "geo-csg": {
        "launch_cmd": "podman start geo-csg 2>/dev/null || true",
        "stop_cmd": "podman stop -t 2 geo-csg 2>/dev/null || true",
        "launch_dir": "/home/liam/src/geo-csg",
        "health_path": "/",
        "no_frontend": True,
    },
    "afterlife": {
        "launch_cmd": "echo 'afterlife is a CLI daemon'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/afterlife",
        "health_path": "/",
        "no_frontend": True,
    },
    "afterlife-relay": {
        "launch_cmd": "echo 'afterlife-relay is a rust daemon'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/afterlife-relay",
        "health_path": "/",
        "no_frontend": True,
    },
    "sr-simulator": {
        "launch_cmd": "echo 'sr-simulator'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/sr",
        "health_path": "/",
        "no_frontend": True,
    },
    "subalert": {
        "launch_cmd": "echo 'subalert api kit'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/subalert",
        "health_path": "/",
        "no_frontend": True,
    },
    "devproxy-docs": {
        "launch_cmd": "echo 'devproxy core'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/devproxy",
        "health_path": "/",
        "no_frontend": True,
    },
    "wrangler-env": {
        "launch_cmd": "echo 'wrangler runtime'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/cloudflare-wrangler",
        "health_path": "/",
        "no_frontend": True,
    },
    "voice-bridge": {
        "launch_cmd": "echo 'voice bridge ws'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/voice-bridge",
        "health_path": "/",
        "no_frontend": True,
    },
    "jerbs": {
        "launch_cmd": "echo 'jerbs kit'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/jerbs",
        "health_path": "/",
        "no_frontend": True,
    },
    "powermgt": {
        "launch_cmd": "echo 'powermgt playbooks'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/powermgt",
        "health_path": "/",
        "no_frontend": True,
    },
    "profit": {
        "launch_cmd": "echo 'profit engine'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/profit",
        "health_path": "/",
        "no_frontend": True,
    },
    "tusd": {
        "launch_cmd": "echo 'tusd archive'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/tusd",
        "health_path": "/",
        "no_frontend": True,
    },
    "verus": {
        "launch_cmd": "echo 'verus logic'",
        "stop_cmd": "echo 'stopped'",
        "launch_dir": "/home/liam/src/verus",
        "health_path": "/",
        "no_frontend": True,
    },
    "liamdgray": {
        "launch_cmd": "podman start liamdgray",
        "stop_cmd": "podman stop -t 2 liamdgray",
        "launch_dir": "/home/liam/src/liamdgray.com",
        "health_path": "/",
        "no_frontend": False,
    },
    "hermes": {
        "launch_cmd": "podman start hermes-dashboard",
        "stop_cmd": "podman stop -t 2 hermes-dashboard",
        "launch_dir": "/home/liam/src/hermes-agent-src",
        "health_path": "/",
        "no_frontend": False,
    },
    "qdrant": {
        "launch_cmd": "podman start qdrant-multifam",
        "stop_cmd": "podman stop -t 2 qdrant-multifam",
        "launch_dir": "/home/liam/src/multifam",
        "health_path": "/",
        "no_frontend": False,
    },
    "perchance": {
        "launch_cmd": "systemctl --user start perchance-studio.service",
        "stop_cmd": "systemctl --user stop perchance-studio.service",
        "launch_dir": "/home/liam/src/image-studio",
        "health_path": "/health",
        "no_frontend": False,
    },
    "chief-agent": {
        "launch_cmd": "podman start chief-agent",
        "stop_cmd": "podman stop -t 2 chief-agent",
        "launch_dir": "/home/liam/src/chief-agent",
        "health_path": "/health",
        "no_frontend": True,
    },
}


def assign_launch_commands(routes_path: str | Path | None = None, force: bool = False) -> List[str]:
    """Update DevProxy routes file with startup/stop commands for known services.

    Args:
        routes_path: Path to routes.json (defaults to ~/.config/devproxy/routes.json).
        force: If True, overwrite existing launch_cmd/stop_cmd with deterministic commands.

    Returns:
        List of service names that were updated.
    """
    path = Path(routes_path) if routes_path else DEFAULT_ROUTES_PATH
    if not path.exists():
        raise FileNotFoundError(f"Routes file not found at {path}")

    with open(path, "r", encoding="utf-8") as f:
        routes: List[Dict[str, Any]] = json.load(f)

    updated_names: List[str] = []
    now_iso = datetime.now(timezone.utc).astimezone().isoformat()

    for entry in routes:
        name = entry.get("name")
        if name in SERVICE_SPECS:
            spec = SERVICE_SPECS[name]
            existing_cmd = entry.get("launch_cmd", "").strip()
            existing_stop = entry.get("stop_cmd", "").strip()
            if not existing_cmd or not existing_stop or force:
                entry["launch_cmd"] = spec["launch_cmd"]
                entry["launch_dir"] = spec["launch_dir"]
                if "stop_cmd" in spec:
                    entry["stop_cmd"] = spec["stop_cmd"]
                if "health_path" in spec and not entry.get("health_path"):
                    entry["health_path"] = spec["health_path"]
                if "no_frontend" in spec:
                    entry["no_frontend"] = spec["no_frontend"]
                entry["updated_at"] = now_iso
                updated_names.append(name)

    # Write back atomically with temp file
    temp_path = path.with_suffix(".tmp")
    with open(temp_path, "w", encoding="utf-8") as f:
        json.dump(routes, f, indent=2)
        f.write("\n")
    temp_path.replace(path)

    return updated_names


def main() -> None:
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    routes_file = Path(args[0]) if args else DEFAULT_ROUTES_PATH
    force_update = "--force" in sys.argv
    print(f"Assigning deterministic Podman commands in: {routes_file}")
    updated = assign_launch_commands(routes_file, force=force_update)
    print(f"Successfully updated {len(updated)} services: {', '.join(updated) if updated else 'none (all already configured)'}")


if __name__ == "__main__":
    main()
