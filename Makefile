NSGO = go run github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0
.PHONY: web build native test
web:
	cd client && $(NSGO) build -target web
	@set -eu; set -- client/dist/*-web; test $$# -eq 1; dir=$$1; test -f "$$dir/index.html"; find cmd/pdfworkbench/web -type f ! -name BUILD.txt -delete; cp -R "$$dir/." cmd/pdfworkbench/web/
build: web
	go build -trimpath -o dist/pdfworkbench ./cmd/pdfworkbench
native:
	cd client && $(NSGO) build -target linux_x64
test:
	go test ./...
	cd client && go test ./...
