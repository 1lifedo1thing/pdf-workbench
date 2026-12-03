NSGO = go run github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0
OUTPUT_DIR ?= $(CURDIR)/dist

.PHONY: web native test
web:
	./scripts/build-web.sh "$(OUTPUT_DIR)"

native:
	cd app && $(NSGO) build -target linux_x64 -output "$(OUTPUT_DIR)/native" \
		-ldflags "-X main.buildTime=$$(date -u +%Y-%m-%dT%H:%M:%SZ)"

test:
	go test ./...
