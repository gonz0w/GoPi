GO ?= go
VERSION ?= dev
COMMIT ?= unknown
BUILD_DATE ?= unknown
DIST ?= dist
MACOSX_DEPLOYMENT_TARGET ?= 12.0

HOST_GOOS := $(shell $(GO) env GOHOSTOS)
TARGET_GOOS := $(if $(strip $(GOOS)),$(strip $(GOOS)),$(shell $(GO) env GOOS))
ifeq ($(HOST_GOOS)/$(TARGET_GOOS),darwin/darwin)
MACOS_BUILD_ENV := MACOSX_DEPLOYMENT_TARGET="$(MACOSX_DEPLOYMENT_TARGET)"
else
MACOS_BUILD_ENV := env -u MACOSX_DEPLOYMENT_TARGET
endif

# Keep release metadata stable by default. Release callers can override all
# three values without changing the command line or binary layout.
VERSION_LDFLAGS = -X forge/internal/buildinfo.Version=$(VERSION) -X forge/internal/buildinfo.Commit=$(COMMIT) -X forge/internal/buildinfo.Date=$(BUILD_DATE)
BUILD_FLAGS = -trimpath -buildvcs=false -ldflags="$(VERSION_LDFLAGS)"
GO_FILES := $(shell find . -type f -name '*.go' -not -path './.git/*')

.PHONY: all format fmt check check-format mod-check vet test race build build-cli build-gui smoke clean

all: check test build smoke

format:
	gofmt -w $(GO_FILES)

fmt: format

check: check-format mod-check vet

check-format:
	@files="$$(gofmt -l $(GO_FILES))"; test -z "$$files" || { printf 'gofmt required:\n%s\n' "$$files" >&2; exit 1; }

mod-check:
	$(GO) mod verify
	$(GO) mod tidy
	git diff --exit-code -- go.mod go.sum

vet:
	$(GO) vet ./...

test:
	bash scripts/test-deploy.sh
	$(GO) test -count=1 ./...

race:
	$(GO) test -race -count=1 ./...

build: build-cli build-gui

build-cli:
	mkdir -p "$(DIST)"
	$(MACOS_BUILD_ENV) $(GO) build $(BUILD_FLAGS) -o "$(DIST)/forge" ./cmd/forge

build-gui:
	mkdir -p "$(DIST)"
	$(MACOS_BUILD_ENV) $(GO) build $(BUILD_FLAGS) -o "$(DIST)/forge-app" ./cmd/forge-app

smoke: build-cli
	bash scripts/smoke.sh "$(DIST)/forge"

clean:
	rm -rf "$(DIST)"
