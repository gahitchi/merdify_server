#!/usr/bin/env bash
# Cross-compile the Windows server binary from any OS (no C compiler needed:
# the project is pure Go). Output: dist/musicserver.exe (amd64).
set -euo pipefail

cd "$(dirname "$0")/.."

OUT="deploy/musicserver.exe"

echo "Building $OUT for windows/amd64 ..."
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
    go build -trimpath -ldflags "-s -w" -o "$OUT" ./cmd/server

echo "Done:"
ls -lh "$OUT"
