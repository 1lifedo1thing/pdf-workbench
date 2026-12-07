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

export GOWORK=off
build_time=$(date -u +%Y-%m-%dT%H:%M:%SZ)
app_ldflags="-X main.buildChannel=${PDF_WORKBENCH_BUILD_CHANNEL:-dev} -X main.buildRevision=${PDF_WORKBENCH_BUILD_REVISION:-} -X main.buildTime=$build_time"
go_flags=$(go env GOFLAGS)
(
  cd app
  go build -o "$stage/nsgo-cli" github.com/nsgo-dev/nsgo/cmd/nsgo
  # Disabling inlining reduces the compressed UI download. Caller flags
  # follow the default so they can override it for matching packages.
  GOFLAGS="-gcflags=all=-l${go_flags:+ $go_flags}" "$stage/nsgo-cli" build \
    -target web -output "$stage/nsgo" -ldflags "$app_ldflags"
)
packages=("$stage"/nsgo/*-web)
[[ ${#packages[@]} -eq 1 && -f ${packages[0]}/nsgo.json ]]

export GOOS=js GOARCH=wasm
go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$stage/engine.wasm" ./cmd/pdf-worker
go build -tags conversion -trimpath -buildvcs=false -ldflags='-s -w' -o "$stage/conversion.wasm" ./cmd/pdf-worker
go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$stage/preview.wasm" ./cmd/pdf-preview
pdfium=$(go list -m -f '{{.Dir}}' github.com/klippa-app/go-pdfium)
cp "$pdfium/internal/pdfium_wasm/pdfium.wasm" "$stage/pdfium.wasm"
format='{{with .Module}}{{if not .Main}}{{.Path}}{{"\t"}}{{.Dir}}{{end}}{{end}}'
{
  go list -deps -f "$format" ./cmd/pdf-worker ./cmd/pdf-preview
  go list -tags conversion -deps -f "$format" ./cmd/pdf-worker
} | sort -u > "$stage/engine-modules"

python3 scripts/pack-web.py "${packages[0]}" "$stage" "$output"
