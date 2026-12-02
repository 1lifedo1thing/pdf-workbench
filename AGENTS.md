# Repository Guidelines

## Project Structure

- `app/` contains the shared nsgo UI, page editor, platform adapters, locale files, and app icon in `app/assets/`.
- `internal/document/` implements PDF operations and defines requests and limits. `internal/preview/` renders thumbnails, and `internal/catalog/tools.json` tracks tool availability.
- `cmd/pdf-worker/` and `cmd/pdf-preview/` are the browser WASM entry points. `scripts/web/` contains worker and offline-cache JavaScript. `site/` contains the bilingual static site and user docs.
- Go tests live alongside their packages. Reusable PDF fixtures are in `testdata/`. See `docs/` for architecture and platform verification.

## Build, Test, and Run

Use the Go version pinned in `go.mod` and run these commands from the repository root.

- `make test` runs `go test ./...`, the same test command used in CI.
- `make web` builds `dist/web/` and `dist/pdf-workbench-web.zip`. It requires Make, Python 3, and Brotli.
- `make native` packages the Linux x64 app under `dist/native/`. Running it requires GTK 4.10 or newer.
- `docker compose up --build -d` serves the web app locally at `http://127.0.0.1:8080/app/`.

## Coding Style

Format Go changes with `gofmt` and follow the existing build tags and `_web.go` / `_native.go` suffixes for platform adapters. Match the two-space indentation in the browser JavaScript. Keep PDF processing on-device. Update both `app/locales/en.yaml` and `app/locales/zh-Hans.yaml` when changing UI text, then regenerate bindings from `app/` with `go run github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0 i18n`.

## Testing

Use Go's `testing` package for engine behavior and `nsgotest` for UI flows. Name tests like `TestMerge` in `*_test.go` files. Run `go test ./internal/document ./app` for focused checks. CI has no numeric coverage threshold. For editor changes, check the on-screen preview and verify the affected properties in the exported PDF, such as page order or rotation.

## Commits and Pull Requests

Use short, imperative commit subjects with prefixes seen in history, such as `feat: add ...` or `refactor: move ...`. Describe the change and verification in the pull request, link related issues, and attach screenshots for visible UI changes. List the platforms you exercised for platform-specific changes.
