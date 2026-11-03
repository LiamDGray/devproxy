#!/usr/bin/env python3
"""Assign startup and stop commands to unmanaged DevProxy services."""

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
        "launch_cmd": "python3 /home/liam/src/multifam/router_proxy.py",
        "launch_dir": "/home/liam/src/multifam",
        "health_path": "/",
    },
    "aegismcp": {
        "launch_cmd": "python3 -m mcpexpert.aegismcp.cli serve --host 127.0.0.1 --port 18020",
        "launch_dir": "/home/liam/src/aegismcp",
        "health_path": "/health",
    },
    "procore": {
        "launch_cmd": "PYTHONPATH=. python3 -m procore_mcp.server --demo --transport sse --host 127.0.0.1 --port 18018",
        "launch_dir": "/home/liam/src/procore-mcp",
        "health_path": "/",
    },
    "aesop": {
        "launch_cmd": "/home/liam/src/aesop/.venv/bin/uvicorn aesop.runtime.app:app --host 127.0.0.1 --port 18010",
        "launch_dir": "/home/liam/src/aesop",
        "health_path": "/api/health",
    },
    "strategy": {
        "launch_cmd": "podman compose up -d",
        "stop_cmd": "podman compose down",
        "launch_dir": "/home/liam/src/strategy",
        "health_path": "/",
    },
    "cognisynth": {
        "launch_cmd": "./scripts/up.sh 18016",
        "stop_cmd": "./scripts/down.sh",
        "launch_dir": "/home/liam/src/cognisynth",
        "health_path": "/health",
    },
    "hermes": {
        "launch_cmd": "python3 /home/liam/src/hermes-agent-src/hermes dashboard --port 9119 --host 127.0.0.1 --no-open",
        "stop_cmd": "python3 /home/liam/src/hermes-agent-src/hermes dashboard --stop",
        "launch_dir": "/home/liam/src/hermes-agent-src",
        "health_path": "/",
    },
}


def assign_launch_commands(routes_path: str | Path | None = None, force: bool = False) -> List[str]:
    """Update DevProxy routes file with startup/stop commands for known services.

    Args:
        routes_path: Path to routes.json (defaults to ~/.config/devproxy/routes.json).
        force: If True, overwrite existing non-empty launch_cmd.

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
            if not existing_cmd or force:
                entry["launch_cmd"] = spec["launch_cmd"]
                entry["launch_dir"] = spec["launch_dir"]
                if "stop_cmd" in spec:
                    entry["stop_cmd"] = spec["stop_cmd"]
                if "health_path" in spec and not entry.get("health_path"):
                    entry["health_path"] = spec["health_path"]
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
    routes_file = Path(sys.argv[1]) if len(sys.argv) > 1 else DEFAULT_ROUTES_PATH
    force_update = "--force" in sys.argv
    print(f"Assigning startup commands in: {routes_file}")
    updated = assign_launch_commands(routes_file, force=force_update)
    print(f"Successfully updated {len(updated)} services: {', '.join(updated) if updated else 'none (all already configured)'}")


if __name__ == "__main__":
    main()
