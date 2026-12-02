#!/usr/bin/env sh
# Builds the browser parser into viewer/: r6-dissect.wasm and Go's wasm_exec.js loader.
set -e
cd "$(dirname "$0")/.."
VERSION="${1:-dev}"
GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w -X main.Version=$VERSION" -o viewer/r6-dissect.wasm ./cmd/wasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" viewer/ 2>/dev/null || cp "$(go env GOROOT)/misc/wasm/wasm_exec.js" viewer/
ls -l viewer/r6-dissect.wasm
