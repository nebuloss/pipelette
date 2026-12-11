# Run on dev-build (scripts/remote.sh make <target>); dev-code has neither
# Go nor Node.

DIST    := dist
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
PKG     := github.com/nebuloss/pipelette/internal/version
LDFLAGS := -s -w -buildid= -X $(PKG).Version=$(VERSION)
# -trimpath and -buildvcs=false keep paths and git state out of the
# binary: the same source and VERSION give the same bytes.
GOFLAGS := -trimpath -buildvcs=false
WEBDIST := internal/admin/webdist

.PHONY: all build web typecheck test vet fmt fmt-check verify clean

all: verify build

# The UI's dependencies, reinstalled only when the lockfile changes.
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

## build: dist/pipelette, static, the admin UI built in
build: web
	@mkdir -p $(DIST)
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $(DIST)/pipelette ./cmd/pipelette

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

fmt-check:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "not gofmt-ed:"; echo "$$out"; exit 1; fi

## verify: what must pass before a commit
verify: fmt-check vet test typecheck

clean:
	rm -rf $(DIST) web/dist
	@find $(WEBDIST) -mindepth 1 ! -name .gitkeep -delete
