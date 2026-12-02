#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
output=${1:-"$root/dist"}
mkdir -p "$output" "$root/tmp"
output=$(cd "$output" && pwd)
stage=$(mktemp -d "${TMPDIR:-$root/tmp}/web-build-XXXXXX")
trap 'find "$stage" -depth -delete' EXIT
trap 'exit 130' HUP INT TERM

(cd app && go run github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0 build -target web -output "$stage/nsgo")
packages=("$stage"/nsgo/*-web)
[[ ${#packages[@]} -eq 1 && -f ${packages[0]}/nsgo.json ]]

export GOOS=js GOARCH=wasm
go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$stage/engine.wasm" ./cmd/pdf-worker
go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$stage/preview.wasm" ./cmd/pdf-preview
pdfium=$(go list -m -f '{{.Dir}}' github.com/klippa-app/go-pdfium)
cp "$pdfium/internal/pdfium_wasm/pdfium.wasm" "$stage/pdfium.wasm"
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/pdf-worker ./cmd/pdf-preview |
  sort -u > "$stage/engine-modules"

python3 scripts/pack-web.py "${packages[0]}" "$stage" "$output"
