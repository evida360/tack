# tack — one definition of green. `make help` lists the targets.
SHELL := /bin/bash
GOLANGCI_VERSION := v2.15.0
GOVULNCHECK_VERSION := v1.10.0
GITLEAKS_VERSION := v8.30.1
# v0.7.0 requires go 1.27.0, and the nightly runs Go 1.26 with GOTOOLCHAIN=local; v0.6.0 needs go 1.25.
GREMLINS_VERSION ?= v0.6.0
FUZZTIME ?= 10s
BIN := $(CURDIR)/bin
GOLANGCI := $(BIN)/golangci-lint
GOVULNCHECK := $(BIN)/govulncheck
GITLEAKS := $(BIN)/gitleaks

.PHONY: help check tools fmt lint test cover tidy vuln secrets fuzz-smoke fuzz-long mutation bench

help:
	@printf '%s\n' \
	  'check       fmt, lint, test, cover, tidy, vuln and secrets, failing fast' \
	  'tools       install golangci-lint, govulncheck and gitleaks into ./bin' \
	  'fmt         fail if gofmt would change a file' \
	  'lint        golangci-lint run ./...' \
	  'test        race-enabled, shuffled tests of every package' \
	  'cover       coverage floor of 85% on library packages' \
	  'tidy        fail if go.mod or go.sum are not tidy' \
	  'vuln        govulncheck ./...' \
	  'secrets     gitleaks over the git history' \
	  'fuzz-smoke  run every fuzz target for 10 seconds' \
	  'fuzz-long   run every fuzz target for 60 seconds (nightly)' \
	  'mutation    gremlins on the critical packages (nightly)' \
	  'bench       run the Go benchmarks once, with allocations' \
	  'demo-%      run scripts/demo/<epic>.sh, for example make demo-e04'

check: fmt lint test cover tidy vuln secrets
	@echo "check: ok"

tools:
	@mkdir -p $(BIN)
	curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b $(BIN) $(GOLANGCI_VERSION)
	GOBIN=$(BIN) go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	GOBIN=$(BIN) go install github.com/zricethezav/gitleaks/v8@$(GITLEAKS_VERSION)

fmt:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "$$out"; echo "fmt: run gofmt -w on the files above"; exit 1; fi

lint:
	@test -x $(GOLANGCI) || { echo "run make tools first"; exit 2; }
	$(GOLANGCI) run ./...

test:
	go test -race -shuffle=on -count=1 -timeout 10m ./...

cover:
	go test -count=1 -coverprofile=cover.out ./... > /dev/null
	go run ./internal/tools/coverfloor -min 85 cover.out

tidy:
	go mod tidy -diff

vuln:
	@test -x $(GOVULNCHECK) || { echo "run make tools first"; exit 2; }
	$(GOVULNCHECK) ./...

secrets:
	@test -x $(GITLEAKS) || { echo "run make tools first"; exit 2; }
	$(GITLEAKS) git --no-banner --redact

fuzz-smoke:
	@for pkg in $$(go list ./...); do \
	  for f in $$(go test -list '^Fuzz' $$pkg 2>/dev/null | grep '^Fuzz' || true); do \
	    echo "fuzz $$pkg $$f"; \
	    go test -run '^$$' -fuzz "^$$f$$" -fuzztime $(FUZZTIME) $$pkg || exit 1; \
	  done; \
	done

fuzz-long:
	@$(MAKE) --no-print-directory fuzz-smoke FUZZTIME=60s

mutation:
	@test -x $(BIN)/gremlins || GOBIN=$(BIN) go install github.com/go-gremlins/gremlins/cmd/gremlins@$(GREMLINS_VERSION)
	@for p in ./internal/loop ./schema ./tool ./permission ./provider/openaichat; do \
	  test -d $$p || continue; \
	  $(BIN)/gremlins unleash $$p || exit 1; \
	done

bench:
	go test -run '^$$' -bench . -benchmem -count 1 ./...

demo-%:
	@test -f scripts/demo/$*.sh || { echo "no demo for $*"; exit 2; }
	@sh scripts/demo/$*.sh
