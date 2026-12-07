#!/usr/bin/env bash
# Build the helper with a pinned Go toolchain.
#
# Usage: scripts/build.sh [OUTPUT_DIR]      (default: dist/)
#
# Writes into OUTPUT_DIR:
#   widevine-license-helper         the executable
#   widevine-license-helper.sha256  its SHA-256, in `sha256sum` format
#
# The build uses -trimpath and CGO_ENABLED=0. Go records the source revision
# and a dirty flag in the binary; read them with `go version -m <binary>`.
# Set GOTOOLCHAIN to build with another toolchain; the default is the one the
# project verifies against (the toolchain may be downloaded once).
set -euo pipefail

NAME=widevine-license-helper
export GOTOOLCHAIN="${GOTOOLCHAIN:-go1.26.11}"
export CGO_ENABLED=0
export GOWORK=off

[ $# -le 1 ] || { echo "usage: scripts/build.sh [OUTPUT_DIR]" >&2; exit 2; }
cd "$(dirname "$0")/.."
out="${1:-dist}"

mkdir -p "$out"
go build -trimpath -o "$out/$NAME" "./cmd/$NAME"

cd "$out"
if command -v sha256sum >/dev/null; then
    sha256sum "$NAME" > "$NAME.sha256"
else
    shasum -a 256 "$NAME" > "$NAME.sha256"
fi
cat "$NAME.sha256"
