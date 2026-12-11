# Build and package the virtdock "Updates & maintenance" plugin.
#
#   make dev       backend for this machine + UI, for virtdock's plugins.dev
#   make package   release archives for Linux amd64/arm64 in dist/
#   make test      Go tests + UI type check

VERSION ?= $(shell sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' plugin.json | head -1)
GOOS    ?= $(shell go env GOOS)
GOARCH  ?= $(shell go env GOARCH)
LDFLAGS := -s -w -X main.version=$(VERSION)
PLATFORMS := linux/amd64 linux/arm64

.PHONY: dev backend ui test package clean

dev: backend ui

backend:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/maintenance_$(GOOS)_$(GOARCH) ./cmd/maintenance

ui/node_modules: ui/package.json
	cd ui && npm ci --no-audit --no-fund
	touch $@

ui: ui/node_modules
	cd ui && npm run build

test: ui/node_modules
	go vet ./...
	go test -race ./...
	cd ui && npm run check

package: ui
	rm -rf dist/stage dist/*.tar.gz dist/checksums.txt
	mkdir -p dist
	@set -e; for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		mkdir -p dist/stage/bin dist/stage/ui/dist; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags '$(LDFLAGS)' -o dist/stage/bin/maintenance_$${os}_$${arch} ./cmd/maintenance; \
		cp plugin.json LICENSE README.md dist/stage/; \
		cp ui/dist/index.js dist/stage/ui/dist/; \
		tar -C dist/stage -czf dist/maintenance_$(VERSION)_$${os}_$${arch}.tar.gz .; \
		rm -rf dist/stage; \
		echo "built dist/maintenance_$(VERSION)_$${os}_$${arch}.tar.gz"; \
	done
	cd dist && (command -v sha256sum >/dev/null && sha256sum *.tar.gz || shasum -a 256 *.tar.gz) > checksums.txt
	@cat dist/checksums.txt

clean:
	rm -rf bin dist ui/dist
