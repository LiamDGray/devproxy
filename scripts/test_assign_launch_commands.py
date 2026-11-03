import json
import pytest
from pathlib import Path
from scripts.assign_launch_commands import assign_launch_commands, SERVICE_SPECS

def test_service_specs_contains_all_seven_services():
    expected = {"router-proxy", "aegismcp", "procore", "aesop", "strategy", "cognisynth", "hermes"}
    assert set(SERVICE_SPECS.keys()) == expected
    for name, spec in SERVICE_SPECS.items():
        assert "launch_cmd" in spec and spec["launch_cmd"]
        assert "launch_dir" in spec and spec["launch_dir"]

def test_assign_launch_commands_updates_routes(tmp_path):
    routes_file = tmp_path / "routes.json"
    initial_routes = [
        {
            "name": "aegismcp",
            "port": 18020,
            "description": "AegisMCP Security Gateway",
            "health_path": "/health",
        },
        {
            "name": "qdrant",
            "port": 6333,
            "description": "Qdrant Vector Database",
            "health_path": "/",
            "launch_cmd": "podman start qdrant-multifam",
            "stop_cmd": "podman stop qdrant-multifam",
        },
        {
            "name": "router-proxy",
            "port": 5002,
            "description": "OpenRouter Fallback Router Proxy",
            "health_path": "/",
        },
    ]
    routes_file.write_text(json.dumps(initial_routes, indent=2))

    updated_names = assign_launch_commands(str(routes_file))

    assert "aegismcp" in updated_names
    assert "router-proxy" in updated_names
    assert "qdrant" not in updated_names  # Already has launch_cmd

    saved_routes = json.loads(routes_file.read_text())
    routes_by_name = {r["name"]: r for r in saved_routes}

    aegis = routes_by_name["aegismcp"]
    assert aegis["launch_cmd"] == SERVICE_SPECS["aegismcp"]["launch_cmd"]
    assert aegis["launch_dir"] == SERVICE_SPECS["aegismcp"]["launch_dir"]
    assert aegis["port"] == 18020
    assert "updated_at" in aegis

    qdrant = routes_by_name["qdrant"]
    assert qdrant["launch_cmd"] == "podman start qdrant-multifam"
    assert qdrant["stop_cmd"] == "podman stop qdrant-multifam"
