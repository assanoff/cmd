.DEFAULT_GOAL := help

GO ?= go

# NOT named LINT: GNU make defines LINT = lint among its built-in variables, and
# `?=` only assigns when a variable is undefined — so `LINT ?= golangci-lint`
# silently kept make's value and the lint target ran a program named "lint" that
# does not exist here. The gate reported "command not found" and `make check`
# had never actually linted anything.
LINT_BIN ?= golangci-lint

# Build tags applied to every Go invocation. Empty by design: a plain
# `go install github.com/assanoff/cmd/<name>@latest` has to produce the same
# binary this builds, and a tag that only the Makefile passes would quietly
# make the two differ. Override on the command line if you ever need one.
TAGS   ?=
GOTAGS := $(if $(TAGS),-tags $(TAGS),)

# Every directory with a go.mod is a command and its own module, so the module
# list is discovered rather than maintained by hand.
MODULES := $(sort $(patsubst %/go.mod,%,$(wildcard */go.mod)))

# MOD narrows every target to one command: `make test MOD=fm`. Left empty,
# the per-module targets run over all of them.
MODS := $(if $(MOD),$(MOD),$(MODULES))

# Dev tool versions (override to pin, e.g. GOFUMPT=mvdan.cc/gofumpt@v0.6.0).
GOLANGCI ?= github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
GOFUMPT  ?= mvdan.cc/gofumpt@latest
TPARSE   ?= github.com/mfridman/tparse@latest

.PHONY: help
help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'
	@echo ""
	@echo "  Most targets take MOD=<command> to work on one module:"
	@echo "    make test MOD=fm"

.PHONY: list
list: ## List the commands in this repository
	@for m in $(MODULES); do echo $$m; done

# ---------------------------------------------------------------- development

.PHONY: tidy
tidy: ## Run go mod tidy
	@for m in $(MODS); do echo ">> tidy $$m"; (cd $$m && $(GO) mod tidy); done

.PHONY: build
build: ## Build each command's binary into ./bin (gitignored)
	@for m in $(MODS); do echo ">> build $$m"; (cd $$m && $(GO) build $(GOTAGS) -o ../bin/ .); done

.PHONY: install
install: ## go install each command into GOBIN
	@for m in $(MODS); do echo ">> install $$m"; (cd $$m && $(GO) install $(GOTAGS) .); done

.PHONY: vet
vet: ## go vet
	@for m in $(MODS); do echo ">> vet $$m"; (cd $$m && $(GO) vet $(GOTAGS) ./...); done

.PHONY: test
test: ## Run tests (short, race, per-package coverage)
	@for m in $(MODS); do echo ">> test $$m"; (cd $$m && $(GO) test $(GOTAGS) -race -short -cover ./...); done

.PHONY: test-json
test-json: ## Tests with a pretty pass/fail + coverage summary (tparse)
	@for m in $(MODS); do echo ">> test $$m"; \
		(cd $$m && bash -o pipefail -c '$(GO) test $(GOTAGS) -short -race -cover ./... -json | $(GO) run $(TPARSE) -all'); done

.PHONY: cover
cover: ## Write a coverage profile per module and render the HTML
	@for m in $(MODS); do echo ">> cover $$m"; \
		(cd $$m && mkdir -p coverdata \
			&& $(GO) test $(GOTAGS) -short -covermode=atomic -coverprofile=coverdata/coverage.out ./... \
			&& $(GO) tool cover -func=coverdata/coverage.out | tail -n1 \
			&& $(GO) tool cover -html=coverdata/coverage.out -o coverdata/coverage.html \
			&& echo ">> wrote $$m/coverdata/coverage.html"); done

.PHONY: lint
lint: ## Run golangci-lint
	@for m in $(MODS); do echo ">> lint $$m"; (cd $$m && $(LINT_BIN) run); done

.PHONY: fmt
fmt: ## Format code
	@for m in $(MODS); do (cd $$m && $(GO) run $(GOFUMPT) -w . 2>/dev/null || gofmt -w .); done

.PHONY: fmt-check
fmt-check: ## Fail if any file is unformatted (CI gate)
	@for m in $(MODS); do \
		out=$$(cd $$m && $(GO) run $(GOFUMPT) -l . 2>/dev/null || gofmt -l .); \
		if [ -n "$$out" ]; then echo "unformatted in $$m:"; echo "$$out"; exit 1; fi; done
	@echo ">> formatting OK"

# fm and media both read the .pl descriptor, with the same code: one file and
# its test, copied into both modules, which import nothing from each other. A
# change that reached one copy and missed the other would read one file two
# ways — the drift radio and chapters had — so the copies must stay equal.
PL_SHARED := internal/pl/pl.go internal/pl/pl_test.go

.PHONY: pl-check
pl-check: ## Fail if fm's and media's copies of the .pl reader differ
	@for f in $(PL_SHARED); do 		cmp -s fm/$$f media/$$f || { echo "fm/$$f and media/$$f differ: change both" >&2; exit 1; }; 	done
	@echo ">> pl copies identical"

.PHONY: check
check: fmt-check pl-check vet lint test ## Everything a release must pass

# eval needs an index over a real archive and ai embed, so no gate runs it:
# it is what a change to seek's search is measured with, before and after.
.PHONY: eval
eval: ## Measure seek's search on an archive: make eval SEEK_EVAL=~/Music/gta/radio
	@if [ -z "$(SEEK_EVAL)" ]; then 		echo "make eval SEEK_EVAL=<a directory under a seek index>" >&2; exit 2; fi
	@cd seek && SEEK_EVAL="$(SEEK_EVAL)" $(GO) test -tags eval -run '^TestEval$$' -count=1 -v .

.PHONY: tools
tools: ## Install the dev tools (golangci-lint, gofumpt, tparse)
	$(GO) install $(GOLANGCI)
	$(GO) install $(GOFUMPT)
	$(GO) install $(TPARSE)
	@echo "installed: golangci-lint, gofumpt, tparse"

.PHONY: clean
clean: ## Remove built binaries and coverage data
	@for m in $(MODS); do rm -f bin/$$m bin/$$m.exe; rm -rf $$m/coverdata; done
	@rmdir bin 2>/dev/null || true
	@echo ">> cleaned"

# ------------------------------------------------------------------ releasing
#
# Versions are per command: a release is a <command>/vX.Y.Z tag pushed to
# origin, cut by rel (.rel.yaml holds what it verifies):
#   go install github.com/assanoff/cmd/rel@latest
#   rel version               what every command is at
#   rel --module fm next   the version the commits touching fm call for
#   rel --module fm auto   verify, tag and push that version
#   rel --module fm patch  the next patch version, chosen by hand
