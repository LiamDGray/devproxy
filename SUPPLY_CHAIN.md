# Supply-chain risk assessment

This is a qualitative assessment of the supply-chain footprint of DevProxy relative to the
tools in [COMPARISON.md](COMPARISON.md). It is **not** a security audit, an SBOM, or a
guarantee. Measurements were taken on **2026-12-30**; re-check them after dependencies,
workflows, or comparable releases change.

## Method

Risk is judged from four factors:

1. **Runtime dependency footprint** — direct and transitive packages declared by the
   project.
2. **Install/update artifact** — static binary, npm package, native package, or container
   image.
3. **Build and release path** — who builds the artifact, whether CI actions are pinned,
   and whether provenance/checksums are published.
4. **Runtime external inputs** — CDNs, shell commands, container runtimes, auth services,
   and network calls.

A low dependency count lowers exposure but does not make a project trustworthy by itself;
maturity, release signing, and maintainership matter too.

## DevProxy inventory

- **Runtime:** Go standard library only. `go.mod` has no `require` entries and
  `go list -m all` returns only `github.com/LiamDGray/devproxy`. The release artifact is a
  static `CGO_ENABLED=0` binary.
- **Build/CI:** GitHub Actions are pinned to full commit SHAs. CI runs `go test ./...` and
  `go vet ./...` and the race detector on Linux, runs the test suite on macOS and Windows, and cross-builds the release targets.
  The release workflow builds each asset, a per-asset SHA-256 checksum, an SPDX SBOM, and a GitHub artifact attestation.
- **Local tooling:** pre-commit secret scans (`detect-private-key`, `detect-secrets`) run
  on commit/push. They are developer-side checks, not a substitute for CI review.
- **Verification (when a release exists):** `gh attestation verify <asset> --repo LiamDGray/devproxy`;
  SBOMs are named `<asset>.spdx.json`. The workflow can be dry-run with GitHub Actions
  `workflow_dispatch` without publishing a release.
- **Static-analysis status:** with Go 1.26.12, `govulncheck@v1.11.0` reports no vulnerabilities; `staticcheck v0.8.2`, `gosec v2.31.0`, and `golangci-lint v2.16.0` pass (gosec has 16 documented `#nosec` justifications for trusted local paths/commands and the security-token cookie). The earlier Go 1.23.2 scan found 57 reachable standard-library issues, resolved by the toolchain upgrade (issue #8).
- **Runtime inputs/features:** proxied applications, optional `forward_auth` services, the
  Mermaid CDN (`https://cdn.jsdelivr.net/...`), and optional external tools:
  `bash` or `cmd` for launch/stop commands, `make` and Podman/krun for generated
  scaffolds, and `git` for repository metadata.
- **Release status:** no release or tag has been published yet. The repository remains
  public. The release workflow generates SPDX SBOMs and GitHub artifact attestations and
  supports a manual dry-run; publishing a release still requires a `v*` tag.
  `govulncheck` now runs in CI.
- **Demo tooling (not runtime):** `demo/install_tools.sh` installs pinned Python demo
  packages and Playwright Chromium under `.tools/`, downloads Go with SHA-256
  verification when needed, and uses the host package manager for missing ffmpeg/Python.
  It is a development convenience and is not part of the released binary.
- **Residual source of risk:** the Go toolchain, GitHub Actions and runner, pre-commit hook
  repositories, optional external commands and container images, and the Mermaid CDN.

## Comparable tools

| Tool | Runtime dependency footprint | Install/update artifact | Qualitative risk | Main risk drivers |
| --- | --- | --- | --- | --- |
| **DevProxy** | 0 Go modules (standard library only) | 8.2 MB stripped Go binary (8,196,248 bytes, final measurement) | **Low** runtime dependency risk; no published release yet | Go toolchain, CI actions, optional external commands, CDN; SBOM + attestations in the release workflow |
| **Portless** | 0 runtime npm dependencies; Node.js 24+ runtime; 8 dev dependencies | 1.1 MB npm package (unpacked) | **Low–medium** | npm/Node distribution, local CA trust store, GitHub/npm publishing chain |
| **Caddy** | 55 direct + 112 indirect Go modules | 18.0 MB official linux/amd64 tar.gz | **Medium** | Large module graph, plugin modules, build/release chain; official releases include SBOM assets |
| **Traefik Proxy** | 122 direct + 289 indirect Go modules | 60.3 MB official linux/amd64 tar.gz | **Medium–high** | Very large module graph, broad provider/plugin surface |
| **Nginx (OSS)** | 0 package-manager deps; typical build links PCRE, zlib, OpenSSL | 63.7 MB `nginx:stable` Docker image | **Medium** | C/system-library supply chain; security fixes arrive through OS/distro updates |
| **Nginx Proxy Manager** | 50 direct npm deps (27 backend + 23 frontend) plus Nginx/Node image | 494.5 MB Docker image | **High** | Large container image, Node/npm dependency tree, Nginx/Node base images |
| **Zoraxy** | 25 direct + 201 indirect Go modules | 113.5 MB linux/amd64 binary | **Medium–high** | Large module graph, plugins, community features |

## Mitigations already present

- No third-party Go modules in DevProxy; no runtime package download or plugin system.
- Pinned dev-only analyzers run in CI; they are not runtime dependencies.
- GitHub Actions pinned to commit SHAs instead of moving tags.
- Release assets get SHA-256 checksums, SPDX SBOMs, and GitHub artifact attestations.
- CI runs tests on Linux, macOS, and Windows, vet and race detection on Linux, and cross-builds the release matrix.
- Tests are hermetic: isolated `HOME`/`XDG_CONFIG_HOME`, local loopback only, no external
  network required for the Go suite.
- Management API validates Host, Origin/Sec-Fetch-Site, and JSON Content-Type, bounds
  request bodies, and supports a bearer token; non-loopback binds refuse to start without
  a token.
- README and [OPEN_SOURCE_STATUS.md](OPEN_SOURCE_STATUS.md) state the local-only security
  model and remaining limits.

## Recommended next steps

1. Add a pinned `govulncheck` CI job (currently not installed/run).
2. Publish the first release (the SBOM/attestation workflow is already wired) and
   document the verification commands in the release notes.
3. Pin pre-commit hook repositories to immutable revisions.
4. Re-check the size/dependency numbers after each comparable major release and after
   DevProxy code changes; update [COMPARISON.md](COMPARISON.md) accordingly.
5. Keep the optional external-tool list explicit in the README so users do not mistake the
   static binary for a zero-external-tool runtime.

## Measurement commands

```bash
# DevProxy binary size (from the repository)
tmp=$(mktemp -d "$PWD/.devproxy-measure.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
CGO_ENABLED=0 GOCACHE="$tmp/gocache" GOPATH="$tmp/gopath" \
  go build -trimpath -ldflags='-s -w' -o "$tmp/devproxy" .
stat -c '%s' "$tmp/devproxy"
go list -m all
```

Comparable-tool measurements on 2026-12-30:

```text
Caddy v2.11.9 linux/amd64 tar.gz:       18,020,988 bytes (55 direct / 112 indirect)
Traefik v3.8.3 linux/amd64 tar.gz:      60,342,416 bytes (122 direct / 289 indirect)
Zoraxy v3.3.5 linux/amd64 binary:      113,537,186 bytes (25 direct / 201 indirect)
Portless v0.19.0 npm unpackedSize:       1,103,063 bytes (0 runtime npm deps)
nginx:stable Docker image full_size:    63,742,048 bytes
Nginx Proxy Manager 2.17.1 image:      494,510,624 bytes (50 direct npm deps)
```

Sources: GitHub release assets (Caddy, Traefik, Zoraxy), npm registry metadata (Portless),
Docker Hub tag metadata (Nginx and Nginx Proxy Manager), and the tagged `go.mod` /
`package.json` files for dependency counts.
