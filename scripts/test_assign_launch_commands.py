import json
import pytest
from pathlib import Path
from scripts.assign_launch_commands import assign_launch_commands, SERVICE_SPECS

def test_service_specs_has_deterministic_podman_commands():
    # All services that were previously process-group or native must have deterministic podman launch and stop
    assert "liamdgray" in SERVICE_SPECS
    assert "subteachers" in SERVICE_SPECS
    assert "realpeep" in SERVICE_SPECS
    assert "gallery" in SERVICE_SPECS
    assert "sigstead" in SERVICE_SPECS
    assert "intersect" in SERVICE_SPECS
    assert "agent-debate" in SERVICE_SPECS
    assert "name-check" in SERVICE_SPECS
    assert "token-auth" in SERVICE_SPECS
    assert "loc3net" in SERVICE_SPECS
    assert "gkd" in SERVICE_SPECS
    assert "geo-csg" in SERVICE_SPECS
    assert "afterlife" in SERVICE_SPECS
    assert "afterlife-relay" in SERVICE_SPECS
    assert "sr-simulator" in SERVICE_SPECS
    assert "subalert" in SERVICE_SPECS
    assert "devproxy-docs" in SERVICE_SPECS
    assert "wrangler-env" in SERVICE_SPECS
    assert "voice-bridge" in SERVICE_SPECS
    assert "jerbs" in SERVICE_SPECS
    assert "powermgt" in SERVICE_SPECS
    assert "profit" in SERVICE_SPECS
    assert "tusd" in SERVICE_SPECS
    assert "verus" in SERVICE_SPECS
    for name, spec in SERVICE_SPECS.items():
        assert "launch_cmd" in spec and spec["launch_cmd"], f"{name} missing launch_cmd"
        assert "stop_cmd" in spec and spec["stop_cmd"], f"{name} missing deterministic stop_cmd"
        assert "podman" in spec["launch_cmd"] or "systemctl" in spec["launch_cmd"] or "scripts" in spec["launch_cmd"] or "echo" in spec["launch_cmd"]
        assert "podman" in spec["stop_cmd"] or "systemctl" in spec["stop_cmd"] or "scripts" in spec["stop_cmd"] or "echo" in spec["stop_cmd"]

def test_assign_launch_commands_updates_all_unmanaged_routes(tmp_path):
    routes_file = tmp_path / "routes.json"
    initial_routes = [
        {
            "name": "aegismcp",
            "port": 18020,
            "description": "AegisMCP Security Gateway",
            "health_path": "/health",
            "launch_cmd": "python3 host_serve.py",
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

    updated_names = assign_launch_commands(str(routes_file), force=True)

    assert "aegismcp" in updated_names
    assert "router-proxy" in updated_names

    saved_routes = json.loads(routes_file.read_text())
    routes_by_name = {r["name"]: r for r in saved_routes}

    aegis = routes_by_name["aegismcp"]
    assert aegis["launch_cmd"] == "podman start aegismcp-gateway"
    assert aegis["stop_cmd"] == "podman stop -t 2 aegismcp-gateway"
    assert aegis["no_frontend"] is True
    assert aegis["port"] == 18020

    rp = routes_by_name["router-proxy"]
    assert rp["launch_cmd"] == "podman start router-proxy"
    assert rp["stop_cmd"] == "podman stop -t 2 router-proxy"
    assert rp["no_frontend"] is True
