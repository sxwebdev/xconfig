MODULES := . decoders/xconfigdotenv decoders/xconfigjson decoders/xconfigyaml \
	sourcers/xconfigvault sourcers/xconfiglocal cli/urfavecli cmd/xconfig cmd/xconfig-keychain watchers/xconfigfsnotify tests/integration

GO_TOOL := GOWORK=off go tool -modfile=dev/tools/go.mod
PACKAGES := ./... $(foreach m,$(filter-out .,$(MODULES)),./$(m)/...)

.PHONY: build verify-install fmt fmt-check tools update-tools vuln workspace lint test all release-check release-snapshot

fmt:
	$(GO_TOOL) gofumpt -l -w .

fmt-check:
	@files="$$($(GO_TOOL) gofumpt -l .)" || exit $$?; \
	if [ -n "$$files" ]; then \
		printf '%s\n' 'Run make fmt to format these files:' "$$files"; \
		exit 1; \
	fi

tools:
	GOWORK=off go -C dev/tools mod download
	GOWORK=off go -C dev/tools build -o /dev/null tool

update-tools:
	GOWORK=off go -C dev/tools get tool
	GOWORK=off go -C dev/tools mod tidy
	$(MAKE) tools

# Resolve the pinned binary outside the workspace, then scan the local
# modules with go.work enabled so unreleased dependencies resolve locally.
vuln: workspace
	@scanner="$$($(GO_TOOL) -n govulncheck)" || exit $$?; \
	GOWORK="$(CURDIR)/go.work" "$$scanner" -test -tags=integration $(PACKAGES)

workspace:
	go run tools/dev.go workspace

lint: workspace
	for m in $(MODULES); do (cd $$m && golangci-lint run ./...) || exit 1; done

test:
	go run tools/dev.go check

all: fmt-check lint test vuln

release-check:
	go run tools/release.go
	go test -race -count=1 tools/release.go tools/release_test.go
	go test -race -count=1 tools/dev.go tools/dev_test.go
	goreleaser check

release-snapshot:
	@tag="$$(go run tools/release.go)" && \
	GORELEASER_CURRENT_TAG="$$tag" goreleaser release --snapshot --clean --parallelism 2

build: workspace
	go build -o build/xconfig ./cmd/xconfig

verify-install:
	go run tools/dev.go verify-install
