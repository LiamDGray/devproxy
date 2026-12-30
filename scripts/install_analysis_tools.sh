#!/usr/bin/env bash
# Install pinned Go static-analysis tools into .tools/bin.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TOOLS_DIR="${DEVPROXY_ANALYSIS_TOOLS_DIR:-$ROOT/.tools}"
BIN_DIR="$TOOLS_DIR/bin"
export GOBIN="$BIN_DIR"
export CGO_ENABLED=0
mkdir -p "$BIN_DIR"

go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
go install github.com/securego/gosec/v2/cmd/gosec@v2.31.0
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0

echo "installed analysis tools in $BIN_DIR"
