# Run on dev-build (scripts/remote.sh make <target>) or in CI; dev-code
# has neither Go nor Node.

DIST    := dist
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
PKG     := github.com/nebuloss/pipelette/internal/version
LDFLAGS := -s -w -buildid= -X $(PKG).Version=$(VERSION)
# -trimpath and -buildvcs=false keep paths and git state out of the
# binary: the same source and VERSION give the same bytes (make repro).
GOFLAGS := -trimpath -buildvcs=false
WEBDIST := internal/admin/webdist
# Published by a release. The binary is pure Go (modernc.org/sqlite), so
# every platform is a cross-compile from one machine.
PLATFORMS := linux/amd64 linux/arm64

.PHONY: all build web web-deps typecheck test vet fmt fmt-check tidy-check verify dist repro clean

all: verify build

## web-deps: install the UI's dependencies from the lockfile
web-deps:
	cd web && npm ci --no-audit --no-fund

# Reinstalled only when the lockfile changes.
web/node_modules/.package-lock.json: web/package-lock.json
	cd web && npm ci --no-audit --no-fund

## web: build the admin UI where go:embed picks it up
web: web/node_modules/.package-lock.json
	cd web && npm run build
	@find $(WEBDIST) -mindepth 1 ! -name .gitkeep -delete
	@cp -r web/dist/. $(WEBDIST)/

## typecheck: tsc over web/ (vite strips types without checking them)
typecheck: web/node_modules/.package-lock.json
	cd web && npm run typecheck

## build: dist/pipelette for this machine, static, the admin UI built in
build: web
	@mkdir -p $(DIST)
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $(DIST)/pipelette ./cmd/pipelette

## dist: dist/release/pipelette-<os>-<arch> for every platform, and SHA256SUMS
dist: web
	@rm -rf $(DIST)/release && mkdir -p $(DIST)/release
	@set -e; for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		echo "pipelette-$$os-$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build $(GOFLAGS) -ldflags '$(LDFLAGS)' \
			-o $(DIST)/release/pipelette-$$os-$$arch ./cmd/pipelette; \
	done
	@cd $(DIST)/release && sha256sum pipelette-* > SHA256SUMS && cat SHA256SUMS

## repro: build twice, in different directories, and prove the bytes match
repro: web
	@set -e; a=$$(mktemp -d); b=$$(mktemp -d); \
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $$a/pipelette ./cmd/pipelette; \
	go clean -cache; \
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $$b/pipelette ./cmd/pipelette; \
	if cmp -s $$a/pipelette $$b/pipelette; then echo "reproducible: $$(sha256sum < $$a/pipelette | cut -c1-16)"; \
	else echo "NOT reproducible: two builds of the same source differ"; rm -rf $$a $$b; exit 1; fi; \
	rm -rf $$a $$b

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

fmt-check:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "not gofmt-ed:"; echo "$$out"; exit 1; fi

## tidy-check: go.mod and go.sum already agree with the imports
tidy-check:
	go mod tidy -diff

## verify: what must pass before a commit (and what CI runs)
verify: fmt-check vet test typecheck

clean:
	rm -rf $(DIST) web/dist
	@find $(WEBDIST) -mindepth 1 ! -name .gitkeep -delete
