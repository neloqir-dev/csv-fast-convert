#!/bin/sh
# ブラウザのデモ（docs/）を作る。外からは何も取ってこない（GOPROXY=off）。
set -eu
cd "$(dirname "$0")/.."
export GOPROXY=off GOFLAGS=-mod=mod
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o docs/csvconv.wasm ./wasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" docs/wasm_exec.js
cp examples/pos-to-uriage.json docs/config.json
go run ./cmd/csvconv gen -rows 2000 -seed 1 -broken 0.002 -out docs/sample-pos-sjis.csv -overwrite
ls -la docs/csvconv.wasm docs/sample-pos-sjis.csv
