#!/usr/bin/env bash
# Install every tool needed to record the DevProxy demo.
#
# Everything Python/browser-related is installed under .tools/ in this repo.
# Missing system packages (Python 3, Go, ffmpeg) are installed with the host
# package manager; this script may ask sudo for those packages.
#
# Usage:
#   ./demo/install_tools.sh          # install/check dependencies, write .tools/env.sh
#   ./demo/install_tools.sh --run    # install, then run demo/record_demo.py
#   source .tools/env.sh             # use the installed tools in your shell
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TOOLS_DIR="${DEVPROXY_DEMO_TOOLS_DIR:-$ROOT/.tools}"
VENV="$TOOLS_DIR/venv"
GO_ROOT="$TOOLS_DIR/go"
BROWSERS_DIR="$TOOLS_DIR/ms-playwright"
PLAYWRIGHT_VERSION="${PLAYWRIGHT_VERSION:-1.60.0}"
EDGE_TTS_VERSION="${EDGE_TTS_VERSION:-7.4.3}"
export PATH="$GO_ROOT/bin:$PATH"

RUN_DEMO=0
if [ "${1:-}" = "--help" ] || [ "${1:-}" = "-h" ]; then
  sed -n '2,11p' "$0" | sed 's/^# \{0,1\}//'
  exit 0
fi
if [ "${1:-}" = "--run" ]; then
  RUN_DEMO=1
  shift
fi

log() { printf '\n==> %s\n' "$*"; }
have() { command -v "$1" >/dev/null 2>&1; }
die() { echo "error: $*" >&2; exit 1; }

as_root() {
  if [ "$(id -u)" -eq 0 ]; then
    "$@"
  elif have sudo; then
    sudo "$@"
  else
    die "root or sudo is required for: $*"
  fi
}

install_packages() {
  if have apt-get; then
    as_root env DEBIAN_FRONTEND=noninteractive apt-get update
    as_root env DEBIAN_FRONTEND=noninteractive apt-get install -y "$@"
  elif have dnf; then
    as_root dnf install -y "$@"
  elif have yum; then
    as_root yum install -y "$@"
  elif have pacman; then
    as_root pacman -Sy --noconfirm "$@"
  elif have zypper; then
    as_root zypper --non-interactive install "$@"
  elif have brew; then
    brew install "$@"
  else
    die "no supported package manager; install manually: $*"
  fi
  hash -r 2>/dev/null || true
}

python_ok() {
  have python3 && python3 -c 'import sys; sys.exit(0 if sys.version_info >= (3, 10) else 1)' >/dev/null 2>&1
}

ensure_python() {
  if python_ok; then
    return
  fi
  log "Installing Python 3.10+"
  if have brew; then
    brew install python
  else
    install_packages python3
  fi
  python_ok || die "python3 >= 3.10 is still unavailable"
}

ensure_ffmpeg() {
  if have ffmpeg && have ffprobe; then
    return
  fi
  log "Installing ffmpeg/ffprobe"
  if have brew; then
    brew install ffmpeg
  else
    install_packages ffmpeg
  fi
  have ffmpeg && have ffprobe || die "ffmpeg/ffprobe are still unavailable"
}

go_ok() {
  have go || return 1
  local version number major minor
  version="$(go version | awk '{print $3}')"
  number="${version#go}"
  major="${number%%.*}"
  minor="${number#*.}"
  minor="${minor%%.*}"
  case "$major:$minor" in
    *[!0-9:]*) return 1 ;;
  esac
  if [ "$major" -gt 1 ]; then
    return 0
  fi
  [ "$major" -eq 1 ] && [ "$minor" -ge 26 ]
}

ensure_go() {
  if go_ok; then
    return
  fi
  log "Installing Go from go.dev (verified SHA-256)"
  mkdir -p "$TOOLS_DIR" "$WORK_TMP"
  local goos goarch meta version filename sha tarball
  case "$(uname -s)" in
    Linux) goos=linux ;;
    Darwin) goos=darwin ;;
    *) die "automatic Go installation supports Linux and macOS; install Go 1.26+ manually" ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64) goarch=amd64 ;;
    arm64|aarch64) goarch=arm64 ;;
    *) die "unsupported CPU architecture for automatic Go installation: $(uname -m)" ;;
  esac
  meta="$(python3 - "$goos" "$goarch" <<'PY'
import json
import sys
import urllib.request

goos, goarch = sys.argv[1:]
with urllib.request.urlopen("https://go.dev/dl/?mode=json", timeout=60) as response:
    releases = json.load(response)
release = next((r for r in releases if r.get("stable", True)), releases[0])
for file in release["files"]:
    if file.get("os") == goos and file.get("arch") == goarch and file.get("kind") == "archive":
        print(release["version"])
        print(file["filename"])
        print(file["sha256"])
        break
else:
    raise SystemExit(f"no Go archive for {goos}/{goarch}")
PY
)"
  version="$(printf '%s\n' "$meta" | sed -n '1p')"
  filename="$(printf '%s\n' "$meta" | sed -n '2p')"
  sha="$(printf '%s\n' "$meta" | sed -n '3p')"
  [ -n "$version" ] && [ -n "$filename" ] && [ -n "$sha" ] || die "could not resolve a Go release"
  tarball="$WORK_TMP/$filename"
  log "Downloading $filename ($version)"
  python3 - "https://go.dev/dl/$filename" "$tarball" <<'PY'
import sys
import urllib.request

urllib.request.urlretrieve(sys.argv[1], sys.argv[2])
PY
  python3 - "$tarball" "$sha" <<'PY'
import hashlib
import sys

expected = sys.argv[2]
digest = hashlib.sha256()
with open(sys.argv[1], "rb") as handle:
    for chunk in iter(lambda: handle.read(1 << 20), b""):
        digest.update(chunk)
if digest.hexdigest() != expected:
    raise SystemExit("Go archive SHA-256 mismatch")
PY
  rm -rf "$GO_ROOT"
  tar -C "$TOOLS_DIR" -xzf "$tarball"
  export PATH="$GO_ROOT/bin:$PATH"
  hash -r 2>/dev/null || true
  go_ok || die "installed Go is still not usable"
}

ensure_venv() {
  mkdir -p "$TOOLS_DIR"
  if [ -x "$VENV/bin/python" ]; then
    return
  fi
  log "Creating demo virtualenv at $VENV"
  if ! python3 -m venv "$VENV"; then
    log "venv creation failed; installing Python venv support"
    if have apt-get; then
      install_packages python3-venv
    else
      die "cannot create a Python virtualenv; install the Python venv package"
    fi
    python3 -m venv "$VENV"
  fi
}

ensure_python_packages() {
  log "Installing pinned Python demo tools (playwright==$PLAYWRIGHT_VERSION, edge-tts==$EDGE_TTS_VERSION)"
  "$VENV/bin/python" -m pip install --quiet --disable-pip-version-check \
    "playwright==$PLAYWRIGHT_VERSION" "edge-tts==$EDGE_TTS_VERSION"
}

ensure_browsers() {
  log "Installing Playwright Chromium under $BROWSERS_DIR"
  PLAYWRIGHT_BROWSERS_PATH="$BROWSERS_DIR" "$VENV/bin/playwright" install chromium
  if PLAYWRIGHT_BROWSERS_PATH="$BROWSERS_DIR" "$VENV/bin/python" - <<'PY' >/dev/null 2>&1
from playwright.sync_api import sync_playwright
with sync_playwright() as p:
    browser = p.chromium.launch(headless=True)
    browser.close()
PY
  then
    return
  fi
  log "Chromium failed to launch; installing matching system dependencies"
  if have apt-get || have dnf || have yum; then
    "$VENV/bin/playwright" install-deps chromium
  else
    die "Chromium could not launch; install its system dependencies manually"
  fi
  PLAYWRIGHT_BROWSERS_PATH="$BROWSERS_DIR" "$VENV/bin/python" - <<'PY'
from playwright.sync_api import sync_playwright
with sync_playwright() as p:
    browser = p.chromium.launch(headless=True)
    browser.close()
PY
}

write_env() {
  cat > "$TOOLS_DIR/env.sh" <<EOF
# Generated by demo/install_tools.sh
export PATH="$VENV/bin:$GO_ROOT/bin:\$PATH"
export PLAYWRIGHT_BROWSERS_PATH="$BROWSERS_DIR"
export VIRTUAL_ENV="$VENV"
export DEVPROXY_DEMO_TOOLS_DIR="$TOOLS_DIR"
EOF
}

mkdir -p "$TOOLS_DIR"
WORK_TMP="$(mktemp -d "$TOOLS_DIR/.tmp.XXXXXX")"
trap 'rm -rf "$WORK_TMP"' EXIT

ensure_python
ensure_ffmpeg
ensure_go
ensure_venv
ensure_python_packages
ensure_browsers
write_env

log "Demo toolchain ready"
echo "  source $TOOLS_DIR/env.sh"
echo "  $VENV/bin/python $ROOT/demo/record_demo.py"
if [ "$RUN_DEMO" -eq 1 ]; then
  log "Recording demo"
  export PATH="$VENV/bin:$GO_ROOT/bin:$PATH"
  export PLAYWRIGHT_BROWSERS_PATH="$BROWSERS_DIR"
  "$VENV/bin/python" "$ROOT/demo/record_demo.py" "$@"
fi
