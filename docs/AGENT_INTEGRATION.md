# Agent Integration

A repo-local agent skill is in [`skills/devproxy/SKILL.md`](../skills/devproxy/SKILL.md). Agents that discover repository skills can read it directly; otherwise copy `skills/devproxy/` into your agent's skill directory (for example `~/.agents/skills/devproxy/` or `.claude/skills/devproxy/`).

When using autonomous coding agents (Antigravity, Claude Code, Cursor, Aider, OpenHands), add this snippet to your root `AGENTS.md` or system instructions to enforce clean port allocation:

```markdown
### Local Service Ports & Reverse Proxy (devproxy)

All applications under development must use `devproxy` to prevent port collisions.
`devproxy` runs on port 8000 with a dashboard at `http://localhost:8000`.

1. **Never bind hardcoded common ports** (e.g., 3000, 5000, 8080, 8000) on 0.0.0.0.
2. **Allocate an isolated port via devproxy**:
   ```bash
   PORT=$(devproxy alloc <app-name> --desc "Short description" --health "/health")
   ```
   This allocates an available port in `18000-18999` (best effort) and routes `http://localhost:8000/<app-name>/` -> `127.0.0.1:$PORT`.
3. **Configure your server/container** to listen on `127.0.0.1:$PORT` (or pass `-p $PORT:$PORT` / `-e PORT=$PORT`).
4. **Inspect existing routes**:
   - Web Dashboard: `http://localhost:8000`
   - CLI: `devproxy list`
```
