# DevProxy Demo Docs

This service has no web frontend. DevProxy renders its documentation instead.

## What this page demonstrates

- Headless `--no-frontend` routes
- Markdown headings, lists, code, and links
- Mermaid diagrams (loaded from jsDelivr)

```mermaid
flowchart LR
    Browser[Browser] --> Proxy[DevProxy]
    Proxy -->|/demo-app/| App[Demo App]
    Proxy -->|/demo-docs/| Docs[README Preview]
```

## Using the route

```bash
devproxy alloc demo-docs --no-frontend --dir demo/docs
```

The route is registered in `routes.json`, and the dashboard shows its health and metadata.
