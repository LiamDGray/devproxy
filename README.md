# DevProxy

High-performance local development reverse proxy and application lifecycle coordinator written in Go.

```mermaid
flowchart TD
    Browser[Browser / Local Client] -->|HTTP :8000| DevProxy[DevProxy Core]
    DevProxy -->|Subdomain Routing| Apps{Local Apps}
    Apps -->|*.localhost:8000| Podman[Rootless Podman Containers]
    DevProxy -->|Headless Fallback| MarkdownViewer[Markdown & Mermaid Renderer]
    DevProxy -->|Launch/Stop API| Launcher[Launcher Engine]
```

## Features
- **Port Allocation**: Dynamic reservation in the `18000-18999` range.
- **Subdomain Routing**: `http://<app>.localhost:8000`.
- **Integrated Lifecycle Management**: `Launch` and `Stop` endpoints for Podman containers.
- **Headless Documentation Rendering**: Converts `README.md` to styled dark-theme HTML with native Mermaid diagrams.
