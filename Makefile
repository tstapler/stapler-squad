# Stapler Squad Makefile
# Comprehensive development and analysis toolchain

# Variables
UNAME_S := $(shell uname -s)
PROFILE_FLAGS ?=
PROFILE_PORT ?= 6060
SERVER_FLAGS ?= --remote-access --tmux-keep-server
ifeq ($(shell uname -s),Darwin)
  export CGO_CFLAGS := -Wno-ignored-qualifiers
else
  export CGO_CFLAGS := -Wno-discarded-qualifiers -Wno-ignored-qualifiers
endif
export CGO_ENABLED := 1

# Version reported by `stapler-squad version`, injected via ldflags to match
# GoReleaser's `-X main.version={{.Version}}`. Falls back to a dev marker
# when building outside a git checkout (e.g. from a source tarball). Stripped
# to a safe charset: git tag names may legally contain shell metacharacters
# (e.g. `` ` `` or `$()`), and this value is later embedded in a
# double-quoted shell argument, where those characters are NOT neutralized.
VERSION := $(shell (git describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo dev) | tr -cd 'A-Za-z0-9.+_-')

# Branch/commit/worktree provenance for a LOCAL build only — not set by
# GoReleaser's release build (see pkg/buildinfo's doc comment for why
# that's intentional). This exists so `make install-service` run from a
# feature-branch worktree can be told apart from a `main` build before it
# silently becomes someone's persistent service — see
# scripts/install-service.sh's provenance banner and the web UI's version
# display (server/server.go's /api/server-info), both of which read
# pkg/buildinfo. Same charset-stripping as VERSION above: branch names are
# as attacker/typo-controlled as tag names and land in the same
# double-quoted shell argument downstream.
GIT_BRANCH := $(shell (git rev-parse --abbrev-ref HEAD 2>/dev/null || echo unknown) | tr -cd 'A-Za-z0-9.+_/-')
GIT_COMMIT := $(shell (git rev-parse --short HEAD 2>/dev/null || echo unknown) | tr -cd 'A-Za-z0-9')
GIT_WORKTREE := $(shell [ "$$(git rev-parse --git-dir 2>/dev/null)" != "$$(git rev-parse --git-common-dir 2>/dev/null)" ] && echo true || echo false)

BUILDINFO_PKG := github.com/tstapler/stapler-squad/pkg/buildinfo
LDFLAGS := -X main.version=$(VERSION) \
	-X $(BUILDINFO_PKG).Version=$(VERSION) \
	-X $(BUILDINFO_PKG).Branch=$(GIT_BRANCH) \
	-X $(BUILDINFO_PKG).Commit=$(GIT_COMMIT) \
	-X $(BUILDINFO_PKG).Worktree=$(GIT_WORKTREE)

# File dependencies
GO_FILES := $(shell find . -maxdepth 3 -name "*.go" -not -path "./vendor/*" -not -path "./node_modules/*")
WEB_FILES := $(shell find web-app/src -type f 2>/dev/null)
PROTO_FILES := $(shell find proto -name "*.proto" 2>/dev/null)
PROTO_STAMP := .proto-gen.stamp
PROTO_OUT_DIRS := gen/proto/go web-app/src/gen
ASDF_STAMP := .asdf-install.stamp
ENT_STAMP := .ent-gen.stamp

# gotestsum wraps `go test -json` for readable, machine-parsable test output
# (pass/fail per test instead of a wall of raw go test stdout) -- default
# runner for every test target below except the profiling/benchmark/harness
# one-offs, which pipe raw go test output to files or need -bench/-trace/
# -cpuprofile flags gotestsum doesn't add value for.
GOTESTSUM_BIN := $(shell go env GOPATH)/bin/gotestsum
$(GOTESTSUM_BIN):
	@echo "Installing gotestsum..."
	@go install gotest.tools/gotestsum@v1.13.0

.PHONY: ready-vt-conformance-gate ensure-tools
# ensure-tools runs asdf install only when .tool-versions changes
ensure-tools: $(ASDF_STAMP) ## Automatically install missing system tools (go, buf, node) via asdf or Homebrew

$(ASDF_STAMP): .tool-versions
ifneq ($(wildcard .tool-versions),)
	@if which asdf >/dev/null 2>&1; then \
		echo "🔍 asdf detected, ensuring versions from .tool-versions are installed..."; \
		asdf plugin add nodejs || true; \
		asdf plugin add bun || true; \
		asdf install; \
	fi
endif
	@which rg >/dev/null 2>&1 || { which brew >/dev/null 2>&1 && brew install ripgrep; } || echo "⚠️  ripgrep (rg) not found; codemod verification commands in project_plans use it"
	@if which go >/dev/null 2>&1 && which buf >/dev/null 2>&1 && which bun >/dev/null 2>&1; then \
		touch $(ASDF_STAMP); \
	else \
		if which brew >/dev/null 2>&1; then \
			echo "🔍 Missing tools, installing via Homebrew..."; \
			brew install go buf nodejs; \
			brew install bun; \
		else \
			echo "❌ Error: go/buf/bun not found. Install asdf or Homebrew."; \
			exit 1; \
		fi; \
		touch $(ASDF_STAMP); \
	fi

.PHONY: setup-git help test-tymux-pin ports build test benchmark install-tools lint lint-custom actor-lint analyze nil-safety security format fmt-check check-deps clean all proto-gen proto-lint proto-build proto-breaking ent-gen web-build test-web-build verify-eval-patch lint-workflows web-dev restart-webrestart-web-profile qr demo-video demo-post-process demo-gif benchmark-baseline benchmark-compare benchmark-tier1 profile-goroutines profile-block profile-mutex profile-trace build-mux install-mux build-ssq install-ssq install-service install-service-preflight install-hooks rollback backup-binary uninstall-service setup-codesign _codesign-binary verify-codesign tcc-reset preview dev-stack coverage-func coverage-gaps coverage-pkg coverage-refactor registry-generate-backend registry-generate-frontend registry-generate registry-diff e2e-report e2e-lighthouse build-tmux build-tmux-embed build-ghostty-wasm test-ghostty-wasm verify-ghostty-wasm fetch-ghostty-wasm build-embedded build-embedded-tymux clean-tmux init-submodules fetch-tymuxd build-tymuxd-embed test-with-pinned-tmux test-trace test-profile vet-architecture vet-rpc-markers coverage-integration actor-field-guard pr-field-guard pr-state-write-guard ptmx-field-guard checklocks ensure-otelc otel-auto-smoke otel-auto-smoke-suppression otel-auto-smoke-no-collector otel-auto-test

# Default target
help: ## Show this help message
	@echo "Stapler Squad Development Makefile"
	@echo "================================="
	@echo "precondition: Bazel needs no generated code; plain go and gopls need 'make sync' (check this host with 'make bazel-doctor')."
	@echo "  gen/ is not a Bazel input; 'make go-build' / 'make go-test' (when present) run the sync first."
	@grep -hE '^[a-zA-Z0-9._-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk -v c="$$([ -t 1 ] && printf '\033[36m')" -v r="$$([ -t 1 ] && printf '\033[0m')" 'BEGIN {FS = ":.*?## "}; {printf "%s%-20s%s %s\n", c, $$1, r, $$2}'

# BUILD_SYSTEM switch, Bazel skeleton targets and the Bazel repo guards. Included after `help`
# so the default goal stays `help`; BUILD_SYSTEM validation runs at parse time.
include make/bazel.mk

# Promo-materials-refresh targets (after `help` so it stays the default goal).
include make/promo.mk

.PHONY: git-soak-status
git-soak-status: ## Print the git backend shadow-soak counters and flip verdict (running service; exit 1 = not ready)
	@scripts/git-soak-status.sh

.PHONY: workflow-engine-soak-status
workflow-engine-soak-status: ## Print the workflow engine shadow-soak verdict per caller class (running service; ARGS=--config-diff for the live-config diff, ARGS="--class agent" for one class; exit = worst class: 2 unreachable, 1 not ready)
	@case "$(ARGS)" in \
		*--class*) exec scripts/workflow-engine-soak-status.sh $(ARGS) ;; \
	esac; \
	rc=0; \
	for c in operator agent system; do \
		scripts/workflow-engine-soak-status.sh --class $$c $(ARGS) || { r=$$?; [ "$$r" -gt "$$rc" ] && rc=$$r; }; \
	done; \
	exit $$rc

.PHONY: workflow-engine-replay
workflow-engine-replay: ## Replay the caller registry against a COPY of the database: make workflow-engine-replay DB=<copy> (made with sqlite3 <live> ".backup <copy>"; a path inside ~/.stapler-squad is refused; exit 1 = a fixed agent/system edge is denied with no gate)
	@test -n "$(DB)" || { echo "usage: make workflow-engine-replay DB=<path to a COPY of the database>" >&2; exit 2; }
	@WORKFLOW_ENGINE_REPLAY_DB="$(DB)" go test ./session/workflowengine -run '^TestWorkflowEngineReplayCommand$$' -count=1 -v

.PHONY: verify-manual-instance
verify-manual-instance: ## Guarded manual instance for slot N (make verify-manual-instance N=1 [CHECK=1 for a dry run that starts nothing])
	@test -n "$(N)" || (echo "usage: make verify-manual-instance N=<1-5> [CHECK=1]" && exit 2)
	@scripts/verify-manual-instance.sh $(if $(CHECK),--check) $(N)

.PHONY: ports
ports: ## Show reserved manual dev port block (see CLAUDE.md's "Manual dev port block")
	@base=$$(python3 -c "import zlib; print(61000 + zlib.crc32(b'stapler-squad') % 4525)" 2>/dev/null || echo 62871); \
	echo "Manual dev port block (base $$base = 61000 + CRC32(\"stapler-squad\") % 4525):"; \
	echo "  $$base = manual instance #1 - PORT"; \
	echo "  $$((base+1)) = manual instance #1 - --remote-port"; \
	echo "  $$((base+2)) = manual instance #2 - PORT"; \
	echo "  $$((base+3)) = manual instance #2 - --remote-port"; \
	echo "  $$((base+4))-$$((base+9)) = spare"; \
	echo ""; \
	echo "Fixed (documented, do not reassign): :8543 main service, :8444 remote-access default"

# Registry targets
# Per-feature files live under docs/registry/features/ — one file per RPC/component.
# They are the committed source of truth; the monolithic aggregate files are generated.
BACKEND_FEATURES_DIR := docs/registry/features/backend
FRONTEND_FEATURES_DIR := docs/registry/features/frontend
REGISTRY_OUTPUT_DIR ?= docs/registry
BACKEND_SCANNER_BIN := tools/scanner/backend/cmd/scanner
FRONTEND_SCANNER := tools/scanner/frontend/src/main.ts

registry-generate-backend: ## Scan proto+markers → write per-feature files under docs/registry/features/backend/
	@echo "Building backend scanner..."
	@cd tools/scanner && go build -o backend/cmd/scanner ./backend/cmd/
	@echo "Scanning backend features..."
	@protos="$$(tools/scanner/list-backend-protos.sh)" || exit 1; \
	for proto in $$protos; do \
		./$(BACKEND_SCANNER_BIN) "$$proto" server/services/ $(BACKEND_FEATURES_DIR) || exit 1; \
	done
	@# Generation is additive; prune files whose RPC no longer exists so the
	@# committed set stays in sync with the proto (avoids registry-validation drift).
	@bash tools/scanner/prune-stale-backend.sh $(BACKEND_FEATURES_DIR)
	@echo "✅ Backend per-feature files written to $(BACKEND_FEATURES_DIR)/"

registry-generate-frontend: ## Generate frontend feature registry from React component markers
	@echo "Installing frontend scanner dependencies..."
	@cd tools/scanner/frontend && bun install --silent
	@echo "Scanning frontend features..."
	@tools/scanner/frontend/node_modules/.bin/ts-node \
		tools/scanner/frontend/src/main.ts \
		web-app/src \
		$(REGISTRY_OUTPUT_DIR)/frontend-features.json \
		$(REGISTRY_OUTPUT_DIR)/backend-features.json \
		$(REGISTRY_OUTPUT_DIR)/coverage-gaps.json
	@echo "✅ Frontend registry written to $(REGISTRY_OUTPUT_DIR)/frontend-features.json"

registry-aggregate: ## Assemble per-feature files → monolithic JSON (for tooling that needs the flat format)
	@python3 tools/scanner/aggregate.py $(BACKEND_FEATURES_DIR) $(REGISTRY_OUTPUT_DIR)/backend-features.json
	@python3 tools/scanner/aggregate.py $(FRONTEND_FEATURES_DIR) $(REGISTRY_OUTPUT_DIR)/frontend-features.json
	@echo "✅ Monolithic registries aggregated from per-feature files"

registry-generate: registry-generate-backend registry-generate-frontend registry-aggregate ## Generate per-feature files and aggregate monolithic registries

registry-diff: ## Show what would change in registry without writing files (dry run)
	@echo "Comparing current code against committed registries..."
	@./tools/scanner/validate-registry.sh

docs-features: ## Generate per-feature Markdown docs from the typed catalog
	@echo "Generating feature docs..."
	@mkdir -p docs/api/features
	@cd tools/docs-gen && bun install --silent && bunx ts-node --project tsconfig.json generate.ts

changelog-since: ## Print features introduced since a version: make changelog-since VERSION=1.4.0
	@cd tools/docs-gen && bunx ts-node --project tsconfig.json changelog.ts $(VERSION)

e2e-report: ## Generate Allure HTML report from last test run
	@cd tests/e2e && npx allure generate allure-results --clean -o allure-report
	@echo "✅ Report generated at tests/e2e/allure-report/index.html"

e2e-lighthouse: ## Run Lighthouse CI performance audit
	@cd tests/e2e && npx lhci autorun --config=lighthouse.config.js

# Build targets
ifneq ($(BUILD_SYSTEM),bazel)
build: gen-gate build-embedded-tymux ## Build the Go application with tmux + tymuxd embedded (Bazel: bazel build //:stapler-squad, copied to ./stapler-squad; otel-instrumented under both). Use `make stapler-squad` for the plain, un-embedded binary.
	@echo "[build-system=make] make build-embedded-tymux"
endif

# Also invoked directly by tests/e2e/helpers/test-server.ts (`make stapler-squad`)
# to build the binary Playwright's global-setup spawns — relying on this
# target's own dependency chain (server/web/dist) is what keeps e2e runs from
# serving a stale frontend after only web-app/src changes.
ifneq ($(BUILD_SYSTEM),bazel)
stapler-squad: ensure-tools ensure-otelc proto-gen ent-gen server/web/dist $(GO_FILES) | gen-gate ## Build the Go binary, always otelc auto-instrumented (Bazel: bazel build //:stapler-squad, copied to ./stapler-squad)
	@echo "[build-system=make] ./scripts/otel-auto-build.sh go build -ldflags \"$$LDFLAGS\" -o stapler-squad ."
	@echo "Building Go application (otelc auto-instrumented)..."
ifeq ($(UNAME_S),Darwin)
	CGO_LDFLAGS="-sectcreate __TEXT __info_plist $(CURDIR)/macos/Info.plist" \
		$(OTEL_BUILD) go build -ldflags "$(LDFLAGS)" -o stapler-squad .
	@# Verify Info.plist was actually embedded (catches silent CGO_ENABLED=0 failures)
	@otool -s __TEXT __info_plist "$(CURDIR)/stapler-squad" | grep -q "Contents of" || \
		(echo "ERROR: Info.plist was not embedded. Ensure CGO_ENABLED=1 and try again." && exit 1)
else
	$(OTEL_BUILD) go build -ldflags "$(LDFLAGS)" -o stapler-squad .
endif
	@echo "✅ stapler-squad built successfully (otelc auto-instrumented)"
endif

# Install web-app Bun dependencies when bun.lock changes. Delegates to
# tools/shared-node-modules, which symlinks node_modules into a dir shared
# across every git worktree with the same lockfile (keyed by lockfile +
# local file:-dependency content) instead of a full per-worktree install --
# see that tool's doc comment and docs/explanation/package-management-evaluation.md.
# Opt out with STAPLER_SQUAD_SHARED_NODE_MODULES=0.
#
# A worktree whose node_modules predates this mechanism is a real directory
# with its own already-fresh .modules.yaml -- mtime-only prerequisites below
# would call that "up to date" and never invoke the script, leaving its
# backfill-migration logic dead. Force a re-run whenever node_modules exists
# but isn't a symlink into the shared store; the script's own fast path
# settles back into normal mtime caching once it is (verified via `make -n`
# against both states).
NEEDS_NODE_MODULES_MIGRATION := $(shell [ -e web-app/node_modules ] && [ ! -L web-app/node_modules ] && echo force)

web-app/node_modules/.ssq-install-stamp: web-app/package.json web-app/bun.lock $(if $(NEEDS_NODE_MODULES_MIGRATION),FORCE-node-modules-migration)
	@echo "Installing web-app Bun dependencies..."
	@go run ./tools/shared-node-modules web-app

.PHONY: FORCE-node-modules-migration
FORCE-node-modules-migration: ;

# Bun builds are minified unless this is 0. Unminified until PR 8b turns minification on (plan Story 8.6, which deletes this line).
WEB_MINIFY ?= 0

BUN_BUILD_INPUTS := web-app/index.html web-app/bunfig.toml $(shell find web-app/build web-app/patches -type f -not -path '*/__tests__/*' 2>/dev/null)

# Stamp for the own ghostty wasm fetch; see fetch-ghostty-wasm below.
GHOSTTY_WASM_STAMP := web-app/build/ghostty-own/.fetched

# Build the web UI to web-app/out with Bun (web-app/build/, ADR-006)
web-app/out: ensure-tools proto-gen web-app/node_modules/.ssq-install-stamp $(WEB_FILES) $(BUN_BUILD_INPUTS) $(GHOSTTY_WASM_STAMP)
	@# Guard: re-install if node_modules was wiped by external tools without touching bun.lock
	@test -d web-app/node_modules/@vanilla-extract/integration || { \
		echo "⚠️  node_modules incomplete, re-installing..."; \
		go run ./tools/shared-node-modules web-app; \
	}
	@echo "Building web UI with Bun (WEB_MINIFY=$(WEB_MINIFY))..."
	@cd web-app && WEB_MINIFY=$(WEB_MINIFY) bun build/build.ts
	@touch web-app/out # Update timestamp to mark completion

# Copy web-app/out to server/web/dist (used by Go embed)
server/web/dist: web-app/out
	@echo "Copying built files to server/web/dist..."
	@rm -rf server/web/dist
	@mkdir -p server/web/dist
	@cp -r web-app/out/* server/web/dist/
	@touch server/web/dist # Update timestamp
	@echo "✅ Web UI built and copied successfully"

ifneq ($(BUILD_SYSTEM),bazel)
web-build: server/web/dist ## Build the web UI with Bun (Bazel: bazel build //server/web:dist_staged, copied to server/web/dist)
	@echo "[build-system=make] make server/web/dist"
endif

build-all: build ## Build both web UI and Go application
	@echo "✅ Full build complete (web + server)"

qr: ensure-tools proto-gen ## Print remote access QR codes for phone setup
	@[ -f ./stapler-squad ] || $(MAKE) build
	@./stapler-squad print-qr-codes

restart-web: build-all ## Rebuild and restart the web server
	@echo "Stopping existing stapler-squad dev processes (leaves the installed service alone)..."
	@./scripts/dev-restart-guard.sh 8543 8444 $(PROFILE_PORT)
	@echo "Starting server..."
	@./stapler-squad $(SERVER_FLAGS) $(PROFILE_FLAGS) &
	@sleep 2
	@echo "✅ Server restarted at http://localhost:8543"
	@if [ -n "$(PROFILE_FLAGS)" ]; then \
		echo "📊 Profiling enabled at http://localhost:$(PROFILE_PORT)/debug/pprof/"; \
	fi

restart-web-profile: ## Rebuild and restart web server with profiling enabled
	@$(MAKE) restart-web PROFILE_FLAGS="--profile --trace" PROFILE_PORT=$(PROFILE_PORT)
	@echo ""
	@echo "📊 Profiling Endpoints:"
	@echo "  Goroutines: http://localhost:$(PROFILE_PORT)/debug/pprof/goroutine?debug=1"
	@echo "  Block:      http://localhost:$(PROFILE_PORT)/debug/pprof/block?debug=1"
	@echo "  Mutex:      http://localhost:$(PROFILE_PORT)/debug/pprof/mutex?debug=1"
	@echo ""
	@echo "📝 Trace file will be saved to /tmp/stapler-squad-trace-*.out on exit"
	@echo "   Analyze with: go tool trace /tmp/stapler-squad-trace-*.out"

web-dev: build-all ## Build web UI and server, then restart (detects file changes automatically)
	@echo "Stopping existing stapler-squad dev processes (leaves the installed service alone)..."
	@./scripts/dev-restart-guard.sh 8543 8444 $(PROFILE_PORT)
	@echo "Starting server..."
	@./stapler-squad $(PROFILE_FLAGS) &
	@sleep 2
	@echo "✅ Server restarted at http://localhost:8543"
	@if [ -n "$(PROFILE_FLAGS)" ]; then \
		echo "📊 Profiling enabled at http://localhost:$(PROFILE_PORT)/debug/pprof/"; \
	fi

install: ensure-tools install-hooks ## Install stapler-squad locally
	go install .

install-hooks: ## Build and install ssq-hooks + ssq-hook-handler to ~/.local/bin (called by install and install-service)
	mkdir -p ~/.local/bin
	@# Static: a pinned hook must not be stoppable by loader variables (session/launch/pin.go).
	CGO_ENABLED=0 go build -o ~/.local/bin/ssq-hooks ./cmd/ssq-hooks/
	@# Stable path for the notification hook handler so the server can register
	@# it during onboarding (InstallHooks RPC). See internal/claudehooks.
	install -m 0755 scripts/ssq-hook-handler ~/.local/bin/ssq-hook-handler
	@# ssq-hook-handler looks for ssq-notify in its own directory (scripts/ssq-hook-handler:51)
	@# — without this, every Stop/Notification hook silently no-ops (exit 0, "don't block Claude
	@# on hook errors") and no notification is ever sent.
	install -m 0755 scripts/ssq-notify ~/.local/bin/ssq-notify

build-mux: ensure-tools ## Build the ssq-mux PTY multiplexer binary (Bazel: //cmd/ssq-mux)
	@echo "Building ssq-mux..."
	go build -o ssq-mux ./cmd/ssq-mux
	@echo "✅ ssq-mux built to ./ssq-mux"

install-mux: ensure-tools ## Build and install ssq-mux to ~/.local/bin
	@./scripts/install-mux.sh

build-ssq: ensure-tools proto-gen ## Build the ssq API CLI (commands come from the proto descriptors at runtime) (Bazel: //cmd/ssq)
	go build -o ssq ./cmd/ssq
	@echo "✅ ssq built to ./ssq"

install-ssq: ensure-tools proto-gen ## Build and install the ssq API CLI to ~/.local/bin (Bazel: //cmd/ssq)
	go build -o ~/.local/bin/ssq ./cmd/ssq

# ── Pinned tmux binary (for test isolation) ────────────────────────────────
# Builds tmux 3.8 from the third_party/tmux git submodule.
# Tests use TMUX_BIN=bin/tmux to run against the pinned binary instead of the
# system tmux, ensuring reproducible results across developer machines and CI.

BIN_TMUX        := bin/tmux
# Keep TMUX_PIN in step with the third_party/tmux submodule and scripts/build-tmux.sh;
# it is in the stamp name so bumping the pin forces a rebuild (and rebuilds bin/tmux
# before build-tmux-embed copies it into a release).
TMUX_PIN := 3.8
TMUX_BUILD_STAMP := .tmux-build-$(TMUX_PIN).stamp

# Stamp-file approach: only rebuild when submodule source changes
$(BIN_TMUX): $(TMUX_BUILD_STAMP)
	@true

# scripts/build-tmux.sh self-heals an uninitialized/empty submodule (fresh
# worktrees don't auto-init submodules), so it must run unconditionally
# rather than gating on configure.ac already existing.
$(TMUX_BUILD_STAMP):
	@$(MAKE) build-tmux
	@touch $(TMUX_BUILD_STAMP)

init-submodules: ## Initialize git submodules (required once after clone)
	git submodule update --init --recursive

ifneq ($(BUILD_SYSTEM),bazel)
build-tmux: ## Build pinned tmux 3.8 binary from third_party/tmux submodule (Bazel: bazel build //tools/bzl/tmux:tmux_bin, copied to bin/tmux)
	@echo "[build-system=make] ./scripts/build-tmux.sh"
	@./scripts/build-tmux.sh
endif

build-tmux-embed: build-tmux ## Copy built tmux into the embed dir for go build -tags embed_tmux
	@mkdir -p session/tmux/embed
	@cp $(BIN_TMUX) session/tmux/embed/tmux
	@echo "✅ session/tmux/embed/tmux ready ($(shell $(BIN_TMUX) -V 2>/dev/null || echo unknown))"

# ── Own ghostty-vt.wasm (see docs/explanation/own-ghostty-wasm-build.md) ─────
# Bazel (//third_party/ghostty:ghostty_vt_wasm): pinned Ghostty fork + checksum-verified
# Zig, all in MODULE.bazel. Opt-in: not part of `make build`, because Bazel downloads a Zig
# toolchain. Output is gitignored; the web build falls back to ghostty-web's stock wasm when
# web-app/build/ghostty-own/ghostty-vt.wasm is absent.
build-ghostty-wasm: ## Build ghostty-vt.wasm with Bazel into web-app/build/ghostty-own
	@./scripts/build-ghostty-wasm.sh

test-ghostty-wasm: ## Run the Zig unit tests for our Ghostty patches, then build
	@./scripts/build-ghostty-wasm.sh --test

verify-ghostty-wasm: ## Build and fail unless the wasm sha256 matches scripts/ghostty-wasm.sha256
	@./scripts/build-ghostty-wasm.sh --verify

fetch-ghostty-wasm: ## Download the CI-built, sha256-verified wasm for the pin (the macOS path; fails if unavailable)
	@./scripts/fetch-ghostty-wasm.sh

# Stamp for the web build: re-fetches when the pin or record changes. A failed fetch only warns (the web
# build then ships the stock wasm, loudly) and leaves no stamp, so the next make tries again.
$(GHOSTTY_WASM_STAMP): MODULE.bazel scripts/ghostty-wasm.sha256 scripts/fetch-ghostty-wasm.sh
	@if [ "$(GHOSTTY_WASM_REQUIRE_OWN)" = 1 ]; then ./scripts/fetch-ghostty-wasm.sh && touch $@; \
	elif ./scripts/fetch-ghostty-wasm.sh; then touch $@; \
	else echo "⚠️  Continuing with ghostty-web's stock wasm (see the warning above)"; fi

# ── Pinned tymuxd binary (fetched, not compiled — see ADR-001) ─────────────
# Fetches a prebuilt tymuxd release binary from github.com/tstapler/tymux
# instead of requiring a cargo/rustc toolchain anywhere in this repo.

# Bump this and the github.com/tstapler/tymux/clients/go/gen/tymux/v1 require
# in go.mod together — tools/ci/check-tymux-pin.sh enforces it; see ADR-001
# (project_plans/tymux-bundled-integration/decisions/ADR-001-prebuilt-tymuxd-binary-download.md).
# v1.3.0 bump (from v1.1.0): go.mod's client pin (clients/go v0.1.0) is
# unchanged — it's still the only tagged Go client version that exists, and
# the full integration suite (session/tymux/supervise_integration_test.go)
# passes against the embedded v1.3.0 server.
# v1.3.0 fixes BUG-112 gap 1: the Unix-socket control plane
# (TYMUXD_SOCKET_PATH/--socket-path) is now present in a tagged release —
# confirmed via `strings tymuxd | grep TYMUXD_SOCKET_PATH` on the v1.3.0
# binary (landed upstream in tstapler/tymux#44, first tagged in v1.2.0).
# See docs/bugs/open/BUG-112-*.md, which this bump closes gap 1 of.
TYMUX_VERSION ?= v1.17.0
BIN_TYMUXD        := session/tymux/embed/tymuxd
TYMUXD_FETCH_STAMP := .tymuxd-fetch.stamp

# Stamp-file approach: only re-fetch when TYMUX_VERSION changes. Unlike
# TMUX_BUILD_STAMP (gated on submodule source files changing), the fetch
# input here is a variable, not a file, so the stamp records the last-fetched
# version and FORCE re-evaluates that comparison on every invocation.
$(BIN_TYMUXD): $(TYMUXD_FETCH_STAMP)
	@true

$(TYMUXD_FETCH_STAMP): FORCE
	@if [ ! -f $(BIN_TYMUXD) ] || [ "$$(cat $@ 2>/dev/null)" != "$(TYMUX_VERSION)" ]; then \
		TYMUX_VERSION=$(TYMUX_VERSION) ./scripts/fetch-tymuxd.sh && \
		echo "$(TYMUX_VERSION)" > $@; \
	fi

.PHONY: FORCE
FORCE:

fetch-tymuxd: $(BIN_TYMUXD) ## Fetch pinned tymuxd release binary (no cargo/rustc required)

build-tymuxd-embed: fetch-tymuxd ## Confirm tymuxd is present in the embed dir for go build -tags embed_tymux
	@echo "✅ session/tymux/embed/tymuxd ready ($(shell du -h $(BIN_TYMUXD) 2>/dev/null | cut -f1 || echo unknown))"

ifneq ($(BUILD_SYSTEM),bazel)
build-embedded: ensure-tools ensure-otelc proto-gen ent-gen server/web/dist build-tmux-embed | gen-gate ## Build stapler-squad with tmux bundled inside the binary (Bazel: bazel build --config=embed_tmux //:stapler-squad)
	@echo "[build-system=make] ./scripts/otel-auto-build.sh go build -tags embed_tmux -o stapler-squad ."
ifeq ($(UNAME_S),Darwin)
	CGO_LDFLAGS="-sectcreate __TEXT __info_plist $(CURDIR)/macos/Info.plist" \
		$(OTEL_BUILD) go build -tags embed_tmux -ldflags "$(LDFLAGS)" -o stapler-squad .
	@otool -s __TEXT __info_plist "$(CURDIR)/stapler-squad" | grep -q "Contents of" || \
		(echo "ERROR: Info.plist was not embedded in embedded build." && exit 1)
else
	$(OTEL_BUILD) go build -tags embed_tmux -ldflags "$(LDFLAGS)" -o stapler-squad .
endif
	@echo "✅ stapler-squad built with embedded tmux"
endif

# build-embedded-tymux: kept separate from build-embedded (tags "embed_tmux
# embed_tymux" instead of changing build-embedded's tag set) so existing
# CI/release artifacts depending on -tags embed_tmux alone are unaffected.
# Darwin CGO_LDFLAGS/Info.plist branch mirrors build-embedded unchanged —
# tymuxd embedding doesn't touch TCC entitlement plumbing.
ifneq ($(BUILD_SYSTEM),bazel)
build-embedded-tymux: ensure-tools ensure-otelc proto-gen ent-gen server/web/dist build-tmux-embed build-tymuxd-embed | gen-gate ## Build stapler-squad with tmux AND tymuxd bundled inside the binary (Bazel: bazel build --config=embed_tymux //:stapler-squad)
	@echo "[build-system=make] ./scripts/otel-auto-build.sh go build -tags \"embed_tmux embed_tymux\" -o stapler-squad ."
ifeq ($(UNAME_S),Darwin)
	CGO_LDFLAGS="-sectcreate __TEXT __info_plist $(CURDIR)/macos/Info.plist" \
		$(OTEL_BUILD) go build -tags "embed_tmux embed_tymux" -ldflags "$(LDFLAGS)" -o stapler-squad .
	@otool -s __TEXT __info_plist "$(CURDIR)/stapler-squad" | grep -q "Contents of" || \
		(echo "ERROR: Info.plist was not embedded in embedded build." && exit 1)
else
	$(OTEL_BUILD) go build -tags "embed_tmux embed_tymux" -ldflags "$(LDFLAGS)" -o stapler-squad .
endif
	@echo "✅ stapler-squad built with embedded tmux + tymuxd"
endif

# The one stapler-squad binary is always built with otelc compile-time auto-instrumentation
# (owner decision, ADR-005 amendment; project_plans/go-auto-instrumentation). Every
# `go build` of the shipped binary goes through scripts/otel-auto-build.sh, which weaves,
# builds, and restores go.mod/go.sum. Tests stay on plain `go test` (a woven test run is a
# machine-load risk); otel-auto-test below is the one designed woven test path.
OTEL_BUILD := ./scripts/otel-auto-build.sh
OTELC_VERSION := v1.0.1

.PHONY: ensure-otelc
ensure-otelc: ## Install the pinned otelc tool if missing (external binary, not a go.mod dependency)
	@which otelc >/dev/null 2>&1 || [ -x "$$(go env GOPATH)/bin/otelc" ] || (echo "Installing otelc $(OTELC_VERSION)..." && go install go.opentelemetry.io/otelc/tool/cmd/otelc@$(OTELC_VERSION))

otel-auto-smoke: ## Verify the built ./stapler-squad actually emits a db.system span (Collector Smoke Test; needs a local OTLP collector on :4317)
	@./scripts/otel-auto-smoke.sh

otel-auto-smoke-no-collector: ## Verify ./stapler-squad logs no 'connection refused' when no OTLP collector is listening (no Docker needed)
	@./scripts/otel-auto-smoke.sh --no-collector

otel-auto-smoke-suppression: ## Verify ./stapler-squad emits nothing when OTEL_ENABLED=false (Suppression Smoke Test; needs a local OTLP collector on :4317)
	@./scripts/otel-auto-smoke.sh --suppression

# otel-auto-test: the only repeatable way to run
# instrumentation/otelc/safeexec's hook_test.go, since that package is gated
# behind the otelcauto build tag AND requires the transient `otelc setup`
# scaffolding hook.go's go.opentelemetry.io/otelc/pkg/hook import depends on
# (see hook.go's package doc). Mirrors (rather than directly shells out to)
# otel-auto-build.sh's module-backup/GOFLAGS/cleanup lifecycle via
# scripts/otel-auto-test.sh — see that script's header comment for why it
# can't just call otel-auto-build.sh with the test packages directly (a
# genuine `otelc setup` chicken-and-egg failure when the rule-implementation
# package itself is a setup target). go.mod/go.sum end up byte-identical to
# HEAD afterward, same as the stapler-squad build. Never a prerequisite of
# ci/ready/quick-check/pre-commit/install-service (woven test runs are a load risk).
otel-auto-test: ensure-tools ensure-otelc ## Run instrumentation/otelc/safeexec + telemetry tests under the otelcauto build tag (not part of ci)
	@./scripts/otel-auto-test.sh
	@echo "✅ otelc auto-instrumentation hook tests passed"

clean-tmux: ## Remove the built tmux binary and submodule build artifacts
	@./scripts/build-tmux.sh --clean
	@rm -f $(TMUX_BUILD_STAMP)
	@rm -f session/tmux/embed/tmux
	@echo "✅ tmux artifacts cleaned"

backup-binary: ## Snapshot the current binary to stapler-squad.prev before a new build (called by install-service)
	@if [ -f ./stapler-squad ]; then \
		cp -f ./stapler-squad ./stapler-squad.prev; \
		echo "==> Saved current binary to ./stapler-squad.prev"; \
	fi

# Story 8.5 (project_plans/web-app-bun-build): restart-safety precondition.
# Paths are overridable (a command-line `VAR=...` wins over a makefile `?=`)
# so scripts/install-service-preflight.test.sh can point these at fake unit
# files instead of the real deployed one.
INSTALL_SERVICE_LINUX_UNIT ?= $(HOME)/.config/systemd/user/stapler-squad.service
INSTALL_SERVICE_MACOS_PLIST_GLOB ?= $(HOME)/Library/LaunchAgents/*stapler-squad*.plist
ifeq ($(UNAME_S),Darwin)
INSTALL_SERVICE_KEEP_SERVER_FLAG := $(shell grep -l -- '--tmux-keep-server' $(INSTALL_SERVICE_MACOS_PLIST_GLOB) 2>/dev/null)
else
INSTALL_SERVICE_KEEP_SERVER_FLAG := $(shell test -f "$(INSTALL_SERVICE_LINUX_UNIT)" && grep -- '--tmux-keep-server' "$(INSTALL_SERVICE_LINUX_UNIT)" 2>/dev/null)
endif

install-service-preflight: ## Story 8.5 guard: fail before install-service builds anything if the deployed unit lacks --tmux-keep-server (override with ACCEPT_SESSION_LOSS=1)
	@:$(if $(filter 1,$(ACCEPT_SESSION_LOSS)),,$(if $(strip $(INSTALL_SERVICE_KEEP_SERVER_FLAG)),,$(error install-service preflight: the deployed stapler-squad unit does not pass --tmux-keep-server. Restarting it now would destroy every live tmux session, including any session this command runs from -- see docs/explanation/tmux-keep-server-on-restart.md. Re-deploy with the flag first, or re-run with ACCEPT_SESSION_LOSS=1 to explicitly accept the loss)))

# The BUILD_SYSTEM=bazel recipe lives in make/bazel.mk; it is the same flow with a --config=release build,
# a copy to ./stapler-squad and install-service.sh's post-build assertions (docs/how-to/build-with-bazel.md).
ifneq ($(BUILD_SYSTEM),bazel)
install-service: install-service-preflight backup-binary build-embedded-tymux install-hooks ## Install stapler-squad as a system service (systemd on Linux, LaunchAgent on macOS); Bazel: bazel build --config=release //:stapler-squad, copied to ./stapler-squad, verified, then installed (owner-run)
ifeq ($(UNAME_S),Darwin)
	@$(MAKE) _codesign-binary
endif
	@STAPLER_SQUAD_BIN="$(CURDIR)/stapler-squad" ./scripts/install-service.sh $(if $(NO_PROFILE),--no-profile) $(if $(PROFILE_PORT),--profile-port $(PROFILE_PORT))
endif

sync-worktrees: ## Merge main into every worktree (skips dirty ones, reports conflicts for manual resolution)
	@./scripts/sync-worktrees.sh

rollback: ## Restore the previous build (stapler-squad.prev) and restart the service
	@if [ ! -f ./stapler-squad.prev ]; then \
		echo "✗ No previous build found (./stapler-squad.prev does not exist)"; \
		exit 1; \
	fi
	@echo "==> Restoring previous build..."
	@cp -f ./stapler-squad.prev ./stapler-squad
	@echo "✓ Binary restored from stapler-squad.prev"
ifeq ($(UNAME_S),Darwin)
	@$(MAKE) _codesign-binary
endif
	@STAPLER_SQUAD_BIN="$(CURDIR)/stapler-squad" ./scripts/install-service.sh $(if $(NO_PROFILE),--no-profile) $(if $(PROFILE_PORT),--profile-port $(PROFILE_PORT))

BIN ?= $(CURDIR)/stapler-squad
_codesign-binary: ## Sign the binary with StaplerSquadDev cert (called by install-service on macOS); BIN=<path> signs another copy, e.g. a Bazel-built one
	@if ! ./scripts/check-codesign.sh; then \
		echo "  StaplerSquadDev signing cert not found."; \
		echo "   Run 'make setup-codesign' once to create it, then retry."; \
		exit 1; \
	fi
	@echo "Signing binary..."
	codesign --force \
		--sign "StaplerSquadDev" \
		--entitlements "$(CURDIR)/entitlements.plist" \
		"$(BIN)"
	@echo "Binary signed"

uninstall-service: ## Remove the system service and disable auto-start on login
	@./scripts/install-service.sh --uninstall

setup-codesign: ## (macOS only) Create self-signed codesign certificate for stable TCC identity
	@# Requires OpenSSL (not LibreSSL). Set OPENSSL_BIN to override, e.g.:
	@#   OPENSSL_BIN=$(brew --prefix openssl)/bin/openssl make setup-codesign
	@./scripts/setup-codesign.sh

verify-codesign: ## Verify binary code signing status and TCC identity
	@echo "=== Code Signature ==="
	@codesign -dv --verbose=4 "$(CURDIR)/stapler-squad" 2>&1
	@echo ""
	@echo "=== Designated Requirement (must be cert-anchored, not cdhash-anchored) ==="
	@codesign -d --requirements - "$(CURDIR)/stapler-squad" 2>&1
	@# PASS: DR contains "anchor trusted" or "anchor H\"<cert-sha1>\""
	@# FAIL: DR contains only "cdhash H\"<binary-hash>\"" — means ad-hoc or no cert
	@echo ""
	@echo "=== Entitlements ==="
	@codesign -d --entitlements - "$(CURDIR)/stapler-squad" 2>&1
	@echo ""
	@echo "=== Embedded Info.plist ==="
	@# NOTE: otool -s output is offset+hex+ASCII interleaved; strip offsets and ASCII
	@# before feeding to xxd. The awk extracts the 2nd-5th columns (hex groups only).
	@otool -s __TEXT __info_plist "$(CURDIR)/stapler-squad" | \
		tail -n +2 | \
		awk '{for(i=2;i<=NF&&length($$i)==8;i++){s=$$i; printf "%s%s%s%s",substr(s,7,2),substr(s,5,2),substr(s,3,2),substr(s,1,2)}; print ""}' | \
		tr -d '\n' | xxd -r -p | plutil -p - 2>&1 || \
		echo "(no embedded plist — Info.plist not embedded; check CGO_ENABLED=1)"

tcc-reset: ## Reset TCC grants for stapler-squad (causes one-time re-prompt; use during development only)
	@echo "Resetting TCC grants for com.stapler-squad..."
	@# Must use sudo; without it the system TCC DB (FDA) reset is silently skipped.
	@# Do NOT add || true: sudo failure should surface as an error, not silently succeed.
	sudo tccutil reset All com.stapler-squad
	@echo "Done. Grants will be re-prompted on next launch."

# Isolated preview instance — does NOT touch the running global service.
# Auto-picks a free port and uses a branch-scoped STAPLER_SQUAD_INSTANCE so
# state never bleeds into your real sessions.
#
# Usage:
#   make preview          # build + start; press Ctrl-C to stop
#   make preview PORT=8599
#
# The instance name is derived from the current git branch, so switching
# branches and running `make preview` again starts a completely separate
# workspace.  All data lives under ~/.stapler-squad/<instance>/.
preview: build ## Build and run an isolated preview instance (auto-picks port, branch-scoped instance)
	$(eval PREVIEW_PORT := $(or $(PORT),$(shell python3 -c "import socket,random; s=socket.socket(); s.bind(('',0)); p=s.getsockname()[1]; s.close(); print(p)")))
	$(eval PREVIEW_INSTANCE := preview-$(shell git rev-parse --abbrev-ref HEAD 2>/dev/null | tr '/' '-'))
	@echo "▶  Starting isolated preview: STAPLER_SQUAD_INSTANCE=$(PREVIEW_INSTANCE)"
	@echo "▶  URL: http://localhost:$(PREVIEW_PORT)"
	@echo "▶  Press Ctrl-C to stop."
	STAPLER_SQUAD_INSTANCE=$(PREVIEW_INSTANCE) \
	STAPLER_SQUAD_USE_CONTROL_MODE=false \
	  ./stapler-squad --listen localhost:$(PREVIEW_PORT) --tmux-keep-server

# Isolated backend + Bun dev server DevStack for manual testing (Epic 3.2,
# scripts/dev-stack/launch.ts). Distinct from `make preview` (which runs the
# built Go binary alone against the static-exported web UI) — this spins up
# BOTH a backend and the Bun dev server (web-app/build/dev.ts) on separately allocated ports, wired
# together via STAPLER_SQUAD_EXTRA_ORIGINS/NEXT_PUBLIC_API_URL, and tears
# both down (plus any orphaned grandchildren) on Ctrl-C.
#
# Usage:
#   make dev-stack NAME=my-feature-test
DEV_STACK_TS_NODE := web-app/node_modules/.bin/ts-node
DEV_STACK_TSC_OPTS := {"module":"commonjs","moduleResolution":"node","esModuleInterop":true}

dev-stack: build ## Start an isolated backend+Bun-dev-server DevStack: make dev-stack NAME=my-feature-test
	@if [ -z "$(NAME)" ]; then \
		echo "Usage: make dev-stack NAME=<instance-name>"; \
		exit 1; \
	fi
	$(DEV_STACK_TS_NODE) --compiler-options '$(DEV_STACK_TSC_OPTS)' scripts/dev-stack/launch.ts $(NAME)

# Protocol Buffer code generation
ifneq ($(BUILD_SYSTEM),bazel)
proto-gen: ensure-tools web-app/node_modules/.ssq-install-stamp ## Generate Go and TypeScript code from proto files (Bazel: alias of make sync, bazel run //:sync-gen)
	@echo "[build-system=make] buf generate proto"
	@echo "Checking if proto files need regeneration..."
	@if [ ! -f $(PROTO_STAMP) ] \
	   || [ "$$(find proto -name '*.proto' -newer $(PROTO_STAMP) -print -quit)" ] \
	   || [ web-app/node_modules/.bin/protoc-gen-es -nt $(PROTO_STAMP) ] \
	   || [ ! -f gen/proto/go/session/v1/session.pb.go ] \
	   || [ ! -f web-app/src/gen/session/v1/session_pb.ts ]; then \
		echo "Generating protocol buffer code..."; \
		buf generate proto; \
		echo "✅ Code generation complete"; \
		echo "  Go code:         gen/proto/go/"; \
		echo "  TypeScript code: web-app/src/gen/"; \
		touch $(PROTO_STAMP); \
	else \
		echo "✅ Proto files unchanged, skipping generation"; \
	fi
endif

ifneq ($(BUILD_SYSTEM),bazel)
ent-gen: ensure-tools ## Generate ent ORM code from session/ent/schema (Bazel: alias of make sync, bazel run //:sync-gen)
	@echo "[build-system=make] go run entgo.io/ent/cmd/ent generate ./session/ent/schema"
	@if [ ! -f $(ENT_STAMP) ] \
	   || [ "$$(find session/ent/schema -name '*.go' -newer $(ENT_STAMP) -print -quit)" ]; then \
		echo "Generating ent ORM code..."; \
		go run -mod=mod entgo.io/ent/cmd/ent generate $$(cat tools/bzl/ent/ent_flags.txt) ./session/ent/schema; \
		touch $(ENT_STAMP); \
		echo "✅ ent ORM code generated"; \
	else \
		echo "✅ ent schema unchanged, skipping generation"; \
	fi
endif

proto-lint: ensure-tools ## Lint protocol buffer files
	buf lint proto

proto-build: ensure-tools ## Build/validate protocol buffer files
	buf build proto

proto-breaking: ensure-tools ## Fail on breaking proto changes since the merge base with origin/main (needs a reachable origin/main)
	go run ./tools/ci/protobreaking

proto-clean: ## Clean generated protocol buffer code
	rm -rf gen/proto/go
	rm -rf web/src/gen

# Testing targets
ifneq ($(BUILD_SYSTEM),bazel)
test: gen-gate-strict ensure-tools proto-gen $(BIN_TMUX) $(GOTESTSUM_BIN) ## Run all tests, skipping slow integration tests; PKG=./x RUN=TestFoo (Bazel --test_filter, not go test -run) TAGS= TEST_TAGS= RACE=1 FORCE=1 (Bazel: bazel test //... or //pkg:all with the mapped flags)
	@echo "[build-system=make] gotestsum -- -short -timeout=20m (see Makefile test)"
	# session, session/mux, and session/tmux fork real tmux subprocesses at high
	# t.Parallel() fan-out. Running them under the suite's default per-package
	# parallelism let those tmux-heavy tests compete for scheduler time against
	# fixed wall-clock budgets (destroyChainTimeout, mux list-session timeouts),
	# causing intermittent failures under `make test` that never reproduced in
	# isolation -- same root cause as test-integration's existing -p 1 scoping
	# below and CI's old -race -p 1 coverage step (now Bazel's race config). -p 1
	# serializes just these three packages against each other; everything else
	# still runs in parallel via the second invocation.
	# STAPLER_SQUAD_TMUX_CREATE_TIMEOUT_SECONDS=30 matches CI's existing override
	# so local runs get the same tmux-create timeout headroom (production
	# default is 10s -- see session/tmux/tmux.go's sessionCreateTimeoutDefault).
	# testutil also forks real tmux subprocesses (TestRealTmuxSessionLifecycle) and
	# hit the same contention under full-suite load -- included in the -p 1 group.
	STAPLER_SQUAD_TMUX_CREATE_TIMEOUT_SECONDS=30 TMUX_BIN=$(CURDIR)/$(BIN_TMUX) $(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -short -timeout=20m -p 1 ./session ./session/mux ./session/sshtransport ./session/tmux ./testutil
	STAPLER_SQUAD_TMUX_CREATE_TIMEOUT_SECONDS=30 TMUX_BIN=$(CURDIR)/$(BIN_TMUX) $(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -short -timeout=20m $$(go list ./... | grep -vE '^github\.com/tstapler/stapler-squad/(session|session/mux|session/sshtransport|session/tmux|testutil)$$')
endif

test-verbose: ensure-tools proto-gen ## Run tests with verbose output
	go test -short -v ./...

ifneq ($(BUILD_SYSTEM),bazel)
test-affected: ensure-tools proto-gen $(GOTESTSUM_BIN) ## Run tests only for packages transitively affected by changes vs BASE (default origin/main) (Bazel: bazel test on the labels scripts/test-affected.py selects); usage: make test-affected [BASE=some-ref]
	@echo "[build-system=make] scripts/test-affected.py then gotestsum"
	@pkgs="$$(python3 scripts/test-affected.py $(or $(BASE),origin/main))"; \
	if [ -z "$$pkgs" ]; then \
		echo "No Go packages affected by changes vs $(or $(BASE),origin/main)"; \
	elif [ "$$pkgs" = "__ALL__" ]; then \
		echo "A change vs $(or $(BASE),origin/main) can't be safely narrowed (proto/go.mod/go.sum/Makefile/.golangci.yml/the affected-test script itself) -- running the full suite"; \
		$(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -short -timeout=20m ./...; \
	else \
		echo "Affected packages:"; echo "$$pkgs"; \
		$(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -short -timeout=20m $$pkgs; \
	fi
endif

test-affected-web: ## Run only the web-app Jest tests transitively affected by changes vs BASE (default origin/main); usage: make test-affected-web [BASE=some-ref]
	cd web-app && BASE=$(or $(BASE),origin/main) bun run test:affected
	cd web-app && bun run test:codemods

test-web-build: web-app/node_modules/.ssq-install-stamp ## Run the web-app `build` Jest project (Bun-side tests, shells out to the pinned bun)
	cd web-app && bunx jest --selectProjects build --no-coverage

verify-eval-patch: web-app/node_modules/.ssq-install-stamp ## Fail if the vanilla-extract `eval` bun patch (ADR-008) is not applied
	cd web-app && bun run verify:eval-patch

test-coverage: ensure-tools proto-gen $(BIN_TMUX) $(GOTESTSUM_BIN) ## Run tests with coverage report (HTML)
	# Same tmux-contention root cause as the test target above -- see its comment.
	# Split into two invocations and merge the resulting coverage profiles since
	# go test only writes one -coverprofile per invocation.
	STAPLER_SQUAD_TMUX_CREATE_TIMEOUT_SECONDS=30 TMUX_BIN=$(CURDIR)/$(BIN_TMUX) $(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -short -timeout=20m -p 1 -cover -coverprofile=coverage.tmux.out ./session ./session/mux ./session/sshtransport ./session/tmux ./testutil
	STAPLER_SQUAD_TMUX_CREATE_TIMEOUT_SECONDS=30 TMUX_BIN=$(CURDIR)/$(BIN_TMUX) $(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -short -timeout=20m -cover -coverprofile=coverage.rest.out $$(go list ./... | grep -vE '^github\.com/tstapler/stapler-squad/(session|session/mux|session/sshtransport|session/tmux|testutil)$$')
	head -n 1 coverage.tmux.out > coverage.out
	tail -q -n +2 coverage.tmux.out coverage.rest.out >> coverage.out
	rm -f coverage.tmux.out coverage.rest.out
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

coverage-func: ensure-tools proto-gen ## Show function-level coverage sorted by % (all non-100% functions)
	@go test -short -coverprofile=coverage.out -covermode=atomic ./... 2>/dev/null
	@echo ""
	@echo "=== Function Coverage (sorted, lowest first) ==="
	@go tool cover -func=coverage.out | grep -v "^total" | sort -t'%' -k1 -n | head -60
	@echo ""
	@go tool cover -func=coverage.out | grep "^total"

coverage-gaps: ensure-tools proto-gen ## Show only functions with 0% coverage (completely untested)
	@go test -short -coverprofile=coverage.out -covermode=atomic ./... 2>/dev/null
	@echo ""
	@echo "=== Untested Functions (0.0% coverage) ==="
	@go tool cover -func=coverage.out | grep " 0.0%" | grep -v "_test.go"
	@echo ""
	@echo "=== Total ==="
	@go tool cover -func=coverage.out | grep "^total"

coverage-pkg: ensure-tools proto-gen ## Show per-package coverage summary sorted by % (lowest first)
	@go test -short -coverprofile=coverage.out -covermode=atomic ./... 2>&1 | \
		grep -E "^(ok|FAIL|\?)" | \
		awk '{for(i=1;i<=NF;i++) if($$i ~ /coverage:/) {pct=$$i+0; print pct"% "$$1" "$$2}}' | \
		sort -n
	@echo ""
	@go test -short -coverprofile=coverage.out -covermode=atomic ./... 2>/dev/null; \
		go tool cover -func=coverage.out | grep "^total"

coverage-refactor: ensure-tools proto-gen ## Show coverage for the 4 files targeted by the backend refactor
	@go test -short -coverprofile=coverage.out -covermode=atomic ./... 2>/dev/null
	@echo ""
	@echo "=== session/instance/instance.go ==="
	@go tool cover -func=coverage.out | grep "session/instance/instance.go" | sort -t'%' -k1 -n
	@echo ""
	@echo "=== server/services/session_service.go ==="
	@go tool cover -func=coverage.out | grep "session_service.go" | sort -t'%' -k1 -n
	@echo ""
	@echo "=== session/storage.go ==="
	@go tool cover -func=coverage.out | grep "session/storage.go" | sort -t'%' -k1 -n
	@echo ""
	@echo "=== session/review_queue_poller.go ==="
	@go tool cover -func=coverage.out | grep "review_queue_poller.go" | sort -t'%' -k1 -n
	@echo ""
	@echo "=== server/adapters/review_queue_adapter.go ==="
	@go tool cover -func=coverage.out | grep "review_queue_adapter.go" | sort -t'%' -k1 -n
	@echo ""
	@go tool cover -func=coverage.out | grep "^total"

ifneq ($(BUILD_SYSTEM),bazel)
test-race: gen-gate-strict ensure-tools proto-gen $(BIN_TMUX) $(GOTESTSUM_BIN) ## Run tests with race detector enabled, skipping slow integration tests (Bazel: bazel test --config=race)
	@echo "[build-system=make] gotestsum -- -race -short -timeout=20m (see Makefile test-race)"
	# Same tmux-contention root cause as the test target above -- see its comment.
	STAPLER_SQUAD_TMUX_CREATE_TIMEOUT_SECONDS=30 TMUX_BIN=$(CURDIR)/$(BIN_TMUX) $(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -race -short -timeout=20m -p 1 ./session ./session/mux ./session/sshtransport ./session/tmux ./testutil
	STAPLER_SQUAD_TMUX_CREATE_TIMEOUT_SECONDS=30 TMUX_BIN=$(CURDIR)/$(BIN_TMUX) $(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -race -short -timeout=20m $$(go list ./... | grep -vE '^github\.com/tstapler/stapler-squad/(session|session/mux|session/sshtransport|session/tmux|testutil)$$')
endif

ifneq ($(BUILD_SYSTEM),bazel)
# Directories holding a //go:build ...integration test file (git grep, so node_modules and generated trees never match).
INTEGRATION_PKGS := $(shell git grep -lE '^//go:build.*integration' -- '*_test.go' 2>/dev/null | xargs -n1 dirname | sort -u | awk '{ if ($$0 == ".") print "."; else print "./"$$0 }')

test-integration: gen-gate-strict ensure-tools proto-gen server/web/dist $(GOTESTSUM_BIN) ## Run integration tests, requires real tmux (Bazel: bazel test --config=integration --config=race)
	@echo "[build-system=make] gotestsum -- -race -tags integration (see Makefile test-integration)"
	# ./session and ./session/tmux are the only integration-tagged packages that
	# fork real tmux servers (server/mcp and session/headless don't touch tmux).
	# Running the full suite's default per-package parallelism let those two
	# packages' tmux-heavy tests fork/poll real tmux servers concurrently and
	# compete for scheduler time -- root cause of intermittent failures like
	# TestTmuxServerRegistry_ConcurrentSubscriptions/PaneExitDetectedDespiteElevatedBackoff
	# missing their timing budgets under `make ci` while always passing in
	# isolation (see registryPollTimeout's comment in
	# session/tmux/server_registry_integration_test.go). -p 1 serializes just
	# these two packages against each other; everything else still runs in
	# parallel via the second invocation.
	$(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -race -tags integration -timeout 20m -p 1 ./session ./session/tmux
	# Only packages that actually carry integration-tagged test files: the tag adds nothing to the rest, so running
	# them again here duplicated the whole unit suite (~17.6k tests, 1233 s of a 4657 s `make ready`).
	$(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -race -tags integration -timeout 20m $(filter-out ./session ./session/tmux,$(INTEGRATION_PKGS))
	@go test -count=1 ./tests/mcphandshake # skipped under -short, so make test does not cover it
endif

# Differential oracle tests (go-git fork plan Story 1.3.3): files tagged `//go:build gitoracle`
# run a candidate git backend against the real git CLI over temp repositories. Needs git only,
# no generated code, so CI calls it directly.
.PHONY: test-oracle
ifneq ($(BUILD_SYSTEM),bazel)
test-oracle: $(GOTESTSUM_BIN) ## Run the gitoracle-tagged differential tests against real git (Bazel: bazel test --config=gitoracle --config=race on the oracle packages)
	@echo "[build-system=make] gotestsum -- -race -tags gitoracle (see Makefile test-oracle)"
	$(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -race -tags gitoracle -timeout 10m ./testutil/gitoracle/... ./session/git/backend/gogit/... ./session/gitwiring/... ./session/git/native/gitconfig/... ./session/git/native/capability/...
endif

# Type-based delivery-gate and terminal-write guards (Story 2.6 / Story 5.1d).
# Runs only the Test* funcs declared in files tagged `//go:build sinkguard`
# (selected per package with -run), so it does not re-run the untagged suite.
.PHONY: test-delivery-guards test-delivery-guards-run
ifneq ($(BUILD_SYSTEM),bazel)
test-delivery-guards: ensure-tools proto-gen ent-gen ## Run the sinkguard-tagged type-based guard tests (Bazel: bazel test --config=sinkguard per directory with --test_filter)
	@echo "[build-system=make] make test-delivery-guards-run"
	@$(MAKE) --no-print-directory test-delivery-guards-run
endif

# The run half has no tool/codegen prerequisites so CI can call it directly
# after `bazel run //:sync-gen` (bazel.yml's coverage shards).
# One `go test` over every guarded directory: the packages compile and run in parallel. -run is the union of the guard
# names, so a same-named test elsewhere in those directories also runs.
test-delivery-guards-run: $(GOTESTSUM_BIN)
	@set -e; files=$$(grep -rl --include='*_test.go' '^//go:build sinkguard' server session cmd pkg); \
	dirs=$$(echo "$$files" | xargs -r -n1 dirname | sort -u | sed 's|^|./|'); \
	names=$$(grep -h -oE '^func (Test[A-Za-z0-9_]+)' $$files | sed 's/^func //' | sort -u | paste -sd'|' -); \
	[ -n "$$names" ] || { echo "no sinkguard tests found" >&2; exit 1; }; \
	$(GOTESTSUM_BIN) --format pkgname-and-test-fails -- -tags sinkguard -timeout 20m -run "^($$names)$$" $$dirs

test-triage-harness: proto-gen ## Run all backlog triage harness phases (no UI/browser needed)
	go test -v -tags=harness -run TestTriageHarness ./server/services/backlogsvc/

test-triage-gate: proto-gen ## Phase 1: verify TriggerTriage is blocked when repoPath is empty
	go test -v -tags=harness -run TestTriageHarness/Gate ./server/services/backlogsvc/

test-triage-trigger: proto-gen ## Phase 2: trigger triage and poll until item reaches ready status
	go test -v -tags=harness -run TestTriageHarness/TriggerAndPoll ./server/services/backlogsvc/

test-triage-parser: proto-gen ## Phase 3: verify parser tolerates LLM preamble before JSON block
	go test -v -tags=harness -run TestTriageHarness/ParserRobust ./server/services/backlogsvc/

test-triage-flow: proto-gen ## Phase 4: full flow — create, gate, set repoPath, trigger, verify
	go test -v -tags=harness -run TestTriageHarness/FullFlow ./server/services/backlogsvc/

test-triage-real: proto-gen ## Run triage with a REAL Claude session (requires claude in PATH, ~30s)
	go test -v -tags=harness -run TestTriageHarness_RealClaude ./server/services/backlogsvc/ -timeout 5m

coverage-integration: ensure-tools proto-gen ## Run integration tests, emit integration.out
	go test -race -tags integration -coverprofile=integration.out -covermode=atomic ./...
	@echo "✅ Integration coverage written to integration.out"

test-ux-polish: ## Run tests registered in docs/registry/features/ (no server/tmux required)
	@RUN=$$(python3 -c "import json,glob; ids=[t for p in glob.glob('docs/registry/features/backend/**/*.json',recursive=True) for t in json.load(open(p)).get('testIds',[])]; print('|'.join(sorted(set(ids))))"); \
	echo "Running: $$RUN"; \
	go test ./server/services/... -run "$$RUN" -v -timeout 120s
	go test ./session/prompts/... -v -timeout 30s

test-with-pinned-tmux: ensure-tools proto-gen $(BIN_TMUX) ## Run tests using the pinned tmux binary (reproducible)
	TMUX_BIN=$(CURDIR)/$(BIN_TMUX) go test -race ./...

test-trace: ensure-tools proto-gen $(BIN_TMUX) ## Run session tests with execution trace (open trace with: go tool trace /tmp/ss-test-trace.out)
	@echo "Running session tests with execution trace..."
	TMUX_BIN=$(CURDIR)/$(BIN_TMUX) go test -v -trace /tmp/ss-test-trace.out -timeout 120s \
		github.com/tstapler/stapler-squad/session/... 2>&1 | tee /tmp/ss-test-trace.log
	@echo "Trace saved to /tmp/ss-test-trace.out — view with: go tool trace /tmp/ss-test-trace.out"

test-profile: ensure-tools proto-gen $(BIN_TMUX) ## Run session tests with CPU+block profiling
	@echo "Running session tests with profiling..."
	TMUX_BIN=$(CURDIR)/$(BIN_TMUX) go test -v -cpuprofile /tmp/ss-test-cpu.prof \
		-blockprofile /tmp/ss-test-block.prof -timeout 120s \
		github.com/tstapler/stapler-squad/session/... 2>&1 | tee /tmp/ss-test-profile.log
	@echo "CPU profile: go tool pprof /tmp/ss-test-cpu.prof"
	@echo "Block profile: go tool pprof /tmp/ss-test-block.prof"

# Performance benchmarks
benchmark: ensure-tools proto-gen ## Run all benchmarks
	@echo "Running comprehensive benchmarks..."
	go test -bench=. -benchmem -timeout=10m ./... > benchmark_results.txt 2>&1 &
	@echo "Benchmarks running in background. Results will be saved to benchmark_results.txt"

# benchmark-soak runs just this one benchmark; `make benchmark`'s -bench=. matches it too.
# CI runs it only when gogitstore or go-git changes (.github/workflows/benchmark.yml).
benchmark-soak: ensure-tools proto-gen ## Run the gogitstore sustained-load soak benchmark (~20-25s, not part of make test/test-integration/ci)
	go test -bench=BenchmarkGogitstoreSoakUnderSustainedLoad -benchtime=1x -run '^$$' -v -timeout=2m ./session/unfinished/gogitstore/

# Development tools installation
install-tools: ensure-tools ## Install all development and analysis tools
	@echo "Installing Go development tools..."
	go install go.uber.org/nilaway/cmd/nilaway@latest
	go install honnef.co/go/tools/cmd/staticcheck@latest
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	go install github.com/securego/gosec/v2/cmd/gosec@latest
	go install github.com/jtbonhomme/go-nilcheck/cmd/nilcheck@latest
	go install golang.org/x/tools/cmd/deadcode@latest
	go install golang.org/x/perf/cmd/benchstat@latest
	go install gvisor.dev/gvisor/tools/checklocks/cmd/checklocks@latest
	go install github.com/mibk/dupl@latest
	go install gotest.tools/gotestsum@v1.13.0
	@echo "Checking web-app codemod tooling (ast-grep is a pinned web-app devDependency; never use the shadow-utils sg)..."
	@which rg >/dev/null 2>&1 || (echo "❌ ripgrep (rg) missing: brew install ripgrep" && exit 1)
	@cd web-app && bun install --frozen-lockfile >/dev/null && node_modules/.bin/ast-grep --version
	@echo "All tools installed successfully!"

# Code quality and analysis
.PHONY: vet-architecture
vet-architecture: ## Run all architectural lint checks (depguard + import cycle check)
	golangci-lint run --enable depguard ./...
	go build ./...

.PHONY: vet-rpc-markers
vet-rpc-markers: registry-generate-backend ## Check that all RPC handlers have a // +api: marker (advisory)
	@missing=0; \
	for f in $$(find $(BACKEND_FEATURES_DIR) -name "*.json"); do \
		if jq -e '.markerFound == false' "$$f" > /dev/null 2>&1; then \
			id=$$(jq -r '.id' "$$f"); method=$$(jq -r '.method' "$$f"); \
			echo "MISSING MARKER  $$id  ($$method)"; \
			echo "  Add:  // +api: $$id  to the handler in server/services/"; \
			missing=$$((missing + 1)); \
		fi; \
	done; \
	if [ "$$missing" -gt 0 ]; then \
		echo ""; \
		echo "$$missing RPC handler(s) missing // +api: marker."; \
		exit 1; \
	else \
		echo "✅ All RPC handlers have +api: markers."; \
	fi

# Keep in sync with golangci-lint-action `version:` in .github/workflows/lint.yml; an unpinned install picks up
# newer staticcheck rules (e.g. Go 1.26 SA1019 on ecdsa.PrivateKey.D) that the required Lint check does not run.
GOLANGCI_LINT_VERSION ?= v2.11.4

lint: gen-gate-strict ensure-tools proto-gen ent-gen server/web/dist lint-custom lint-shell ## Run golangci-lint with comprehensive checks
	@GOBIN=$$(go env GOBIN); \
	if [ -z "$$GOBIN" ]; then GOBIN=$$(go env GOPATH)/bin; fi; \
	if ! which golangci-lint >/dev/null 2>&1; then \
		echo "Installing golangci-lint v2..."; \
		go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION); \
	fi; \
	CGO_ENABLED=0 golangci-lint run --enable=nilnil,staticcheck,ineffassign,govet

LINTER_BIN := $(CURDIR)/bin/linter
# Every non-testdata .go file under tools/lint — a real prerequisite list, not
# just $(LINTER_BIN)'s own existence, so editing or adding an analyzer (e.g.
# nolegacylog) triggers a rebuild instead of `make lint-custom` silently
# running a stale binary that predates the change forever.
LINTER_SRC := $(shell find $(CURDIR)/tools/lint -name '*.go' -not -path '*/testdata/*')

lint-custom: $(LINTER_BIN) ## Run project-specific custom linters (entfullscan, hotpolllog, noarchivedrevival, nocommandpattern, nolegacylog, noliveinstanceraw, norawdb, norawexec, norawghrequest, norawgitcli, norawgitopen, nosessiondrivertest, nowrongdbentity, notimesleeptest, novartestseam, silenttransition, tmuxsocketscope) in a single pass
	@echo "Running custom lint..."
	@$(LINTER_BIN) ./...
	@go run ./tools/bzl/nogotwins
	@go -C tools/lint test -count=1 ./norawgitcli/...
	@echo "custom lint: ok"

# For PRs: Bazel nogo already runs these analyzers on what the PR builds, so only the directories
# tools/bzl/nogo/nogo_config.json excludes need the native pass.
lint-custom-pr: $(LINTER_BIN) ## Custom linters on the directories Bazel nogo excludes (CI pull requests)
	@$(LINTER_BIN) ./tools/ci/... ./tools/bzl/...
	@go run ./tools/bzl/nogotwins
	@go -C tools/lint test -count=1 ./norawgitcli/...
	@echo "custom lint (nogo-excluded directories): ok"

$(LINTER_BIN): $(LINTER_SRC)
	@mkdir -p $(CURDIR)/bin
	@go -C tools/lint build -o $(LINTER_BIN) ./cmd/linter

# Excludes third_party/ (vendored tmux source — not ours to lint),
# node_modules/, and .claude/worktrees/ (each entry there is itself a full
# repo checkout with its own nested third_party/ -- *third_party/* rather
# than ./third_party/* catches those regardless of depth, but worktrees are
# excluded outright since scanning them just re-lints scripts already
# covered by their own branch). Includes scripts/ssq-hook-handler, which has
# no .sh extension but is a real bash script (installed as a hook handler).
SHELL_SCRIPTS := $(shell find . -type d \( -name third_party -o -name node_modules -o -path './.git' -o -path './.claude/worktrees' \) -prune -o -type f \( -name '*.sh' -o -name ssq-hook-handler \) -print)

lint-shell: ## Run shellcheck over all first-party shell scripts
	@which shellcheck >/dev/null 2>&1 || (echo "shellcheck not installed; run 'brew install shellcheck' (macOS) or see https://github.com/koalaman/shellcheck#installing" && exit 1)
	@echo "Running shellcheck on $(words $(SHELL_SCRIPTS)) first-party shell script(s)..."
	@shellcheck -x $(SHELL_SCRIPTS)
	@echo "shellcheck: ok"

test-shell: ## Run shell-script regression tests (*.test.sh) — currently: dev-restart-guard.sh
	@echo "Running shell regression tests..."
	@for t in $$(find scripts -name '*.test.sh'); do \
		echo "-- $$t --"; \
		"$$t" || exit 1; \
	done

actor-lint: ## Detect actor self-deadlock patterns using ast-grep (sg)
	@which sg >/dev/null 2>&1 || (echo "sg (ast-grep) not installed; run: cargo install ast-grep" && exit 1)
	sg scan --rule session/.sg-rules/actor-lint.yml session/

lint-css-tokens: ## Fail if any component .css.ts file uses hardcoded hex colors instead of vars.color.*
	@echo "Checking for hardcoded colors in component .css.ts files..."
	@violations=$$(find web-app/src -name '*.css.ts' \
	  ! -name 'theme.css.ts' \
	  ! -name 'theme-contract.css.ts' \
	  ! -name 'ThemePicker.css.ts' \
	  ! -path '*/debug/escape-codes/page.css.ts' \
	  | while read f; do \
	    if grep '#[0-9a-fA-F]\{3,8\}' "$$f" 2>/dev/null | grep -v '^[[:space:]]*\*' | grep -qv '//.*#[0-9a-fA-F]\{3,8\}'; then echo "$$f"; fi; \
	  done); \
	if [ -n "$$violations" ]; then \
	  echo "❌ Hardcoded hex colors found in component .css.ts files (use vars.color.* instead):"; \
	  for f in $$violations; do \
	    grep -n '#[0-9a-fA-F]\{3,8\}' "$$f" | grep -v '^[0-9]*:[[:space:]]*\*' | grep -v '//.*#[0-9a-fA-F]\{3,8\}' | head -3 | sed "s|^|  $$f line |"; \
	  done; \
	  exit 1; \
	fi
	@echo "✅ No hardcoded colors in component .css.ts files"

format: ensure-tools ## Format code with gofmt
	go fmt ./...

fmt-check: ## Verify all Go files are gofmt-formatted (non-destructive; exits 1 if any are not)
	@UNFORMATTED=$$(gofmt -l . | grep -v vendor | grep -v "^\.claude/"); \
	if [ -n "$$UNFORMATTED" ]; then \
		echo "The following files are not gofmt formatted:"; \
		echo "$$UNFORMATTED"; \
		echo "Fix with: gofmt -w ."; \
		exit 1; \
	fi
	@echo "✅ All Go files are properly formatted"

# Opt-in feature tags whose files `go vet ./...` never compiles; a tagged file
# that stops compiling is otherwise silently dead (the harness suite rotted so).
# The tag list is derived from the tracked sources so a new tag is covered
# automatically. Excluded: GOOS/GOARCH/race constraints (not opt-in), embed_tmux
# and embed_tymux (need built embed/ artifacts), tools (clashes with package
# main), ignore (never built).
space := $(subst ,, )
VET_TAGS_EXCLUDE := darwin linux unix windows race embed_tmux embed_tymux tools ignore
VET_TAGS = $(shell git ls-files -z '*.go' | xargs -0 grep -hoE '^//go:build [a-z0-9_]+$$' | awk '{print $$2}' | sort -u | grep -vxE '$(subst $(space),|,$(VET_TAGS_EXCLUDE))' | paste -sd, -)

# CI narrows this to the tagged packages a PR can affect (tools/ci/gatescope).
VET_PKGS ?= ./...

.PHONY: print-vet-tags
print-vet-tags:
	@echo $(VET_TAGS)

.PHONY: vet-tags
vet-tags: ## go vet every opt-in feature build tag in one pass (needs gen/, session/ent and server/web/dist already present; make vet provides them)
	@test -n "$(VET_TAGS)" || { echo "vet-tags: derived build-tag list is empty (is this a git checkout?)" >&2; exit 1; }
	@echo "go vet -tags=$(VET_TAGS) $(VET_PKGS)"
	go vet -tags=$(VET_TAGS) $(VET_PKGS)

# Rollback guard: with the fork's `replace` dropped, the ssqstock build of the pack-move packages must
# still compile and pass (docs/how-to/roll-back-go-git-fork.md). A -modfile under .cache/ (git-ignored,
# rewritten each run) keeps go.mod untouched; -mod=mod lets it record stock go-git's checksums in that
# copy's go.sum only. Needs network for stock go-git; neither package imports gen/ or session/ent, so no prerequisites.
SSQSTOCK_DIR := .cache/ssqstock
.PHONY: test-ssqstock
test-ssqstock: ## build, vet and test ./session/git ./session/movegit with -tags ssqstock against stock go-git (no fork replace)
	@mkdir -p $(SSQSTOCK_DIR) && \
	grep -v '^replace github.com/go-git/go-git/v5 =>' go.mod > $(SSQSTOCK_DIR)/go.mod && cp go.sum $(SSQSTOCK_DIR)/go.sum && \
	! grep -q 'tstapler/go-git' $(SSQSTOCK_DIR)/go.mod && \
	for c in build vet test; do \
		echo "go $$c -tags ssqstock (stock go-git) ./session/git/ ./session/movegit/"; \
		GOFLAGS=-mod=mod go $$c -modfile=$(SSQSTOCK_DIR)/go.mod -tags ssqstock ./session/git/ ./session/movegit/ || exit 1; \
	done

vet: gen-gate-strict ensure-tools proto-gen server/web/dist vet-tags ## Run go vet with all analyzers, default build and every opt-in feature tag
	go vet ./...

# Nil safety analysis
nil-safety: ensure-tools ## Run comprehensive nil safety analysis
	@echo "🔍 Running nil safety analysis..."
	@echo "================================"
	@echo "1. NilAway (Advanced nil flow analysis):"
	@-nilaway -include-pkgs="github.com/tstapler/stapler-squad" ./... 2>&1 | head -20
	@echo ""
	@echo "2. Built-in nilness analyzer:"
	@-go vet -nilness ./... 2>&1 | head -10
	@echo ""
	@echo "3. go-nilcheck (Function pointer validation):"
	@-go-nilcheck ./... 2>&1 | head -10
	@echo ""
	@echo "For detailed analysis, run individual tools:"
	@echo "  make nilaway"
	@echo "  make staticcheck"

nilaway: ensure-tools ## Run NilAway nil safety analyzer
	nilaway -include-pkgs="github.com/tstapler/stapler-squad" ./...

staticcheck: ensure-tools ## Run staticcheck comprehensive analysis
	staticcheck ./...

# Security analysis
security: ensure-tools ## Run security analysis with gosec
	@echo "🔒 Running security analysis..."
	gosec ./...

# Dead code detection
deadcode: ensure-tools ## Find unreachable/dead code
	@echo "💀 Finding dead code..."
	deadcode -test ./...

# Mutex discipline enforcement via gVisor checklocks
# Uses go vet -vettool to enforce explicit +checklocks: field annotations.
# -inferred=false: only report violations of explicit annotations, not suggestions.
# -atomic=false: skip atomic-inside-lock checks (handled by race detector in tests).
# Skips packages where deadlock.Mutex wrapping causes false-positive "return with
# unexpected locks held" reports (./session top-level, ./server/...).
# Install: go install gvisor.dev/gvisor/tools/checklocks/cmd/checklocks@latest
checklocks: ## Enforce +checklocks: mutex-discipline annotations (explicit violations only)
	@if ! which checklocks >/dev/null 2>&1; then \
		echo "Installing checklocks..."; \
		go install gvisor.dev/gvisor/tools/checklocks/cmd/checklocks@latest; \
	fi
	checklocks -inferred=false -atomic=false ./session/git/... ./session/detection/... ./session/artifacts/... ./session/cdp/... ./session/scrollback/... ./session/mux/... ./executor/... ./log/... ./config/... ./pkg/...

# Comprehensive analysis
analyze: install-tools vet lint staticcheck nil-safety security deadcode checklocks ## Run all static analysis tools

# Dependency management
check-deps: ensure-tools ## Check for outdated dependencies
	go list -u -m all

tidy: ensure-tools ## Tidy and verify go modules
	go mod tidy
	go mod verify

# Cleanup
clean: ## Clean build artifacts and temporary files
	go clean
	rm -f stapler-squad ssq-mux coverage.out coverage.html benchmark_results.txt
	rm -rf analysis_results/

clean-tools: ## Remove all installed development tools (use with caution)
	@echo "This will remove development tools from GOPATH/bin"
	@echo "Cancel with Ctrl+C if you want to keep them"
	@sleep 3
	rm -f $(GOPATH)/bin/nilaway $(GOPATH)/bin/staticcheck $(GOPATH)/bin/golangci-lint $(GOPATH)/bin/gosec $(GOPATH)/bin/go-nilcheck $(GOPATH)/bin/deadcode

# Comprehensive workflows
all: clean build test lint analyze ## Clean, build, test, and analyze everything

dev-setup: install-tools ## Set up development environment
	@echo "Development environment setup complete!"
	@echo "Run 'make help' to see available commands"

ci: build $(BIN_TMUX) test test-race vet lint lint-css-tokens test-integration test-delivery-guards test-oracle test-shell fmt-check registry-generate actor-field-guard pr-field-guard pr-state-write-guard ptmx-field-guard check-no-generated-committed ## Full CI pipeline: proto→web→build→tests→lint→fmt→registry

# ready: everything `make ci` runs, plus the CI-only checks that have no local
# equivalent yet — .github/workflows/lint.yml's complexity gate (gocyclo/
# gocognit/funlen/revive, new-code-only) and web-app's ESLint/CSS lint/scanner/
# ci-gates suites. Skips checks that need live PR/GH-Action context with no
# local equivalent (the external go-test-coverage action, the E2E-coverage PR
# comment) — those only run in CI. `--new-from-rev=origin/main` requires a
# reachable origin/main; `git fetch origin main` first if it's stale.
ready: $(if $(filter bazel,$(BUILD_SYSTEM)),sync,) ci ready-bazel-guards proto-breaking ready-complexity-gate ready-test-inversions ready-scoping-budget ready-scoping-boundaries ready-duplication-gate-web ready-vt-conformance-gate verify-eval-patch test-web-build lint-workflows gazelle-check buildifier-check gen-freshness ## Local approximation of every required PR check (make ci + complexity/duplication gates + web-app lint/scanner suites; BUILD_SYSTEM=bazel adds make sync first and the gazelle-check, buildifier-check and gen-freshness Bazel gates at the end)
	cd web-app && bun run lint:eslint
	cd web-app && bun run lint:css && bun run lint:css-vars
	tools/ci/check-tymux-pin.sh
	tools/ci/check-tymux-pin_test.sh
	cd tools/scanner && go test ./...
	cd tools/ci-gates && bun install --silent && bun run test
	@echo "✅ ready: local approximation of PR checks complete"

setup-git: ## Per-clone git setup: pre-push hook that rejects non-fast-forward pushes and main deletion (idempotent)
	git config core.hooksPath scripts/hooks
	chmod +x scripts/hooks/pre-commit scripts/hooks/pre-commit-gazelle.sh
	@echo "git hooks: core.hooksPath=$$(git config core.hooksPath)"
	git config merge.bazel-lockfile-merge.name "Merge driver for the Bazel lockfile (MODULE.bazel.lock)"
	git config merge.bazel-lockfile-merge.driver "scripts/git-merge-bazel-lock.sh %O %A %B"
	git config merge.bazel-regen.name "Merge driver for BUILD.bazel (keep ours, rerun Gazelle after the merge)"
	git config merge.bazel-regen.driver "go run ./tools/bzl/merge-bazel-regen %O %A %B %P"
	@scripts/git-merge-bazel-lock.sh --check || echo "WARNING: jq 1.5+ is required by the MODULE.bazel.lock merge driver"
	@echo "note: these git config entries are per clone; re-run 'make setup-git' after every fresh git clone"

test-tymux-pin: ## Test tools/ci/check-tymux-pin.sh against a local fixture remote (no network)
	tools/ci/check-tymux-pin_test.sh

.PHONY: ready-test-inversions
ready-test-inversions: ## Fail on a new test-layering inversion (a package's tests importing a package that depends on it); the allowlist only shrinks
	go run ./tools/bzl/scoping inversions --allow tools/bzl/scoping/inversions-allowed.txt

.PHONY: ready-scoping-budget
ready-scoping-budget: ## Fail when a budgeted package outgrows tools/bzl/scoping/budget.txt, or a cap was raised without a `scoping-budget-raise:` commit line
	go run ./tools/bzl/scoping budget --base origin/main

.PHONY: ready-scoping-boundaries
ready-scoping-boundaries: ## Fail when a scoped package depends (transitively) on a package listed in tools/bzl/scoping/boundaries.txt
	go run ./tools/bzl/scoping boundaries

# 10m as in lint.yml: a cold runner took 5m33s to report "0 issues".
ready-complexity-gate: ensure-tools ## New-code-only gocyclo/gocognit/funlen/revive/dupl gate, mirroring lint.yml's PR-only complexity/duplication check
	@GOBIN=$$(go env GOBIN); \
	if [ -z "$$GOBIN" ]; then GOBIN=$$(go env GOPATH)/bin; fi; \
	if ! which golangci-lint >/dev/null 2>&1; then \
		echo "Installing golangci-lint v2..."; \
		go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION); \
	fi; \
	golangci-lint run --timeout=10m --max-issues-per-linter=0 --max-same-issues=0 \
		--enable=gocyclo,gocognit,funlen,revive,dupl --new-from-rev=origin/main

# Blocking (2026-08-24): web-app/.jscpd.json sets minLines/minTokens to a precision-tuned
# 20/200 (empirically verified: every finding at that size was real, actionable duplication —
# not test-boilerplate/token noise) and a 0.1% threshold. jscpd exits non-zero via its own
# --threshold flag when duplication exceeds that. The threshold is a RATCHET, not zero-tolerance:
# jscpd has no git-diff scoping like golangci-lint's --new-from-rev (kibitzer is the intended
# long-term fix for that gap, tstapler/kibitzer#28), so blocking on literal zero would fail
# every PR the moment two Jest files legitimately need the same set of jest.mock(...)
# registrations (those calls can't be extracted into a shared function — babel-jest hoists them
# per-file — so a small amount of that specific duplication is irreducible, ~0.09% today).
# 0.1% leaves a small buffer above that irreducible baseline while still failing on any
# meaningfully-sized new duplication.
lint-workflows: ## Lint GitHub Actions workflows and the web-app script tests (a misnamed needs: or bad expression fails here, not in CI)
	@which actionlint >/dev/null 2>&1 || { echo "actionlint not found; brew install actionlint"; exit 1; }
	@# -shellcheck= : the embedded-script shellcheck findings in older workflows predate this gate; syntax, expression and needs: checks are what it guards.
	actionlint -shellcheck=
	cd web-app && bun run test:codemods

ready-duplication-gate-web: ## Blocking web-app duplication gate (jscpd, see web-app/.jscpd.json)
	cd web-app && bun run lint:duplicates

.PHONY: check-no-generated-committed
check-no-generated-committed: ## Fail if generated ent or gen/ output is tracked (only session/ent/schema/ and generate.go may be)
	@bad="$$(git ls-files session/ent gen | grep -v -E '^session/ent/(schema/|generate\.go)')"; \
	if [ -n "$$bad" ]; then \
	    echo "❌ check-no-generated-committed: generated output is tracked (untrack it; .gitignore excludes it):"; \
	    echo "$$bad" | head -20; \
	    exit 1; \
	fi
	@echo "✅ check-no-generated-committed: no generated ent or gen/ output tracked"

.PHONY: plan-check-session-multi-pr
plan-check-session-multi-pr: ## Validate the session-multi-pr-tracking plan's task dependency table
	python3 scripts/plan-check/session_multi_pr_table.py

ready-vt-conformance-gate: ## Blocking VT conformance gate: xterm.js and ghostty-web vs tests/terminal-conformance/ (docs/how-to/vt-conformance-runbook.md)
	cd web-app && bunx jest --no-coverage src/lib/terminal/__tests__/conformance src/lib/terminal/__tests__/ghosttyAdapter.test.ts

# --- files-viewer-revamp gates (project_plans/files-viewer-revamp, Story 0.2.4) ---
# Package elapsed (go test -json, compile excluded) of `go test -race -short ./server/services` on origin/main at the
# branch merge base 51132ee23, measured 2026-10-16 on a loaded 127%-CPU machine: 270.229s, 2813 tests, all pass.
# Refresh these two values only by re-measuring on a clean checkout, never to make a gate pass.
# The gate now sums FILES_VIEWER_RACE_PACKAGES (run with -p 1); the baseline predates that split and was not re-measured.
FILES_VIEWER_RACE_PACKAGES = ./server/services ./server/services/contentsearch ./server/services/fileops ./server/services/pathcomplete ./server/services/fsops ./server/services/sessioncreate
FILES_VIEWER_RACE_BASELINE_SECONDS ?= 270
FILES_VIEWER_RACE_BUDGET_PERCENT ?= 10
FILES_VIEWER_JSCPD_THRESHOLD ?= 0.14
FILES_VIEWER_JSCPD_MIN_HEADROOM ?= 0.02
# Fixed list of test-name prefixes owned by the files viewer; extend as stories land.
FILES_VIEWER_GO_TEST_RUN ?= ^(TestOsRoot|TestResolveInWorktree|TestResolveFileRequest|TestFilesFlags|TestFilesViewerGoTests|TestGenFixtureTree|TestStreamingSpike|TestTransportSpike|TestGetFileContent|TestListFiles|TestSearchFiles|TestContent|TestWriteFile|TestFileCodec|TestNewFileVersionToken|TestParseFileVersionToken|TestClassifyReadOnly|TestTruncateOnRuneBoundary|TestStatFile|TestFileAtomic|TestFilesTelemetry|TestAtomicReplace|TestSearchContentHandler|TestStreamLimiter|TestSearchRegistry|TestPathMutexRegistry|TestNewSearchOptions|TestAnalyze|FuzzAnalyze|TestAnalysisCache|TestReadRange|TestFileOps|TestCapabilities|TestSessionServiceWriteFile|TestSessionService_ShouldServePathCompletions|TestWorkspaceService_ShouldEvictVcsStatusCache|TestNewGatedSessionService_ShouldInjectRegistryIntoFileService|TestRangeLimiter|TestFileService_SetFlagRegistry|TestListPathCompletions|TestNewFileService|TestNewFileOps|TestListWorktrees|TestSplitPathPrefix|TestWorktreeEntries|TestExpandTilde|TestDirCache)

.PHONY: files-viewer-go-tests files-viewer-perf files-viewer-gates files-viewer-server-length-probe

files-viewer-go-tests: ensure-tools proto-gen ## Iterate on the files-viewer Go tests only, with -race (fixed -run prefix list)
	go test -race -short -timeout=20m -run '$(FILES_VIEWER_GO_TEST_RUN)' ./server/services ./server/services/contentsearch ./server/services/fileops ./server/services/pathcomplete ./server/services/fsops ./server/services/sessioncreate ./tools/sourceguards/services

files-viewer-perf: ensure-tools proto-gen ## Files-viewer benchmarks on full 50k-file fixtures (non-race, run in the background)
	go test -run '^$$' -bench 'ContentSearch|Transport|Scan64MiB' -benchtime=1x -timeout=30m ./server/services ./server/services/contentsearch

# Probe for Task 0.2.4f: does revive(file-length-limit) report an edit to server/server.go?
files-viewer-server-length-probe: ensure-tools
	@echo "server/server.go non-blank, non-comment lines: $$(grep -vE '^[[:space:]]*(//|$$)' server/server.go | wc -l)"
	@mkdir -p .cache && cp server/server.go .cache/server.go.bak && echo "// files-viewer-gates probe" >> server/server.go; \
	out=$$(golangci-lint run --enable revive --new-from-rev=origin/main ./server/ 2>&1); \
	cp .cache/server.go.bak server/server.go && rm -f .cache/server.go.bak; \
	if echo "$$out" | grep -q 'file-length-limit'; then echo "revive file-length-limit: REPORTED -> run Task 0.2.4f before Wave 5"; else echo "revive file-length-limit: not reported"; fi

# Set WAVE=4 to include the server.go length probe; FILES_VIEWER_SKIP_RACE=1 skips the (minutes-long) race timing.
files-viewer-gates: ensure-tools proto-gen ## End-of-wave gates: jscpd + headroom, complexity/dupl, 350-line budget, race wall-clock delta
	@set -e; rm -rf .cache/jscpd-files; mkdir -p .cache; \
	echo "== jscpd =="; \
	(cd web-app && bun run lint:duplicates --reporters json --output ../.cache/jscpd-files >/dev/null) && jscpd_rc=0 || jscpd_rc=$$?; \
	jq -r --argjson thr $(FILES_VIEWER_JSCPD_THRESHOLD) --argjson min $(FILES_VIEWER_JSCPD_MIN_HEADROOM) \
	  '.statistics.total | (.duplicatedLines / .lines * 100) as $$p | "jscpd: \($$p * 1000 | round / 1000)% (threshold \($$thr)%), headroom \(($$thr - $$p) * 1000 | round / 1000) pp" + (if ($$thr - $$p) < $$min then "  FLAG: headroom < \($$min) pp, next wave starts with a fixture extraction" else "" end)' \
	  .cache/jscpd-files/jscpd-report.json; \
	echo "jscpd gate exit: $$jscpd_rc"; \
	echo "== complexity/dupl (new code vs origin/main) =="; \
	$(MAKE) --no-print-directory ready-complexity-gate && echo "complexity gate: PASS" ; \
	echo "== 350-line budget =="; \
	if [ -f web-app/src/components/sessions/__tests__/FilesTabLineBudget.test.ts ]; then \
	  (cd web-app && bunx jest --testPathPatterns=FilesTabLineBudget --no-coverage) && echo "line budget: PASS"; \
	else echo "line budget: SKIPPED (FilesTabLineBudget.test.ts not created yet, Task 1.2.2d)"; fi; \
	echo "== server/server.go length =="; \
	echo "server/server.go non-blank, non-comment lines: $$(grep -vE '^[[:space:]]*(//|$$)' server/server.go | wc -l)"; \
	if [ "$(WAVE)" = "4" ]; then $(MAKE) --no-print-directory files-viewer-server-length-probe; fi; \
	echo "== files viewer race wall-clock =="; \
	if [ -n "$(FILES_VIEWER_SKIP_RACE)" ]; then echo "race timing: SKIPPED (FILES_VIEWER_SKIP_RACE set)"; else \
	  go test -p 1 -race -short -timeout=22m -json $(FILES_VIEWER_RACE_PACKAGES) > .cache/files-race.json && rc=0 || rc=$$?; \
	  secs=$$(jq -s '[.[] | select(.Test==null and (.Action=="pass" or .Action=="fail")) | .Elapsed] | add' .cache/files-race.json); \
	  base=$(FILES_VIEWER_RACE_BASELINE_SECONDS); \
	  delta=$$(awk -v s=$$secs -v b=$$base 'BEGIN{printf "%.1f", (s-b)/b*100}'); \
	  echo "files viewer -race -short summed package elapsed: $${secs}s (baseline $${base}s, delta $${delta}%, test exit $$rc)"; \
	  awk -v d=$$delta -v m=$(FILES_VIEWER_RACE_BUDGET_PERCENT) 'BEGIN{ if (d > m) print "FLAG: delta over " m "% budget, consider Task 0.2.4d" }'; fi; \
	exit $$jscpd_rc

# Quick development workflows
quick-check: build $(BIN_TMUX) test-coverage test-race lint lint-css-tokens registry-diff ## Quick development validation
	@echo "✅ Quick validation complete"

pre-commit: format vet test test-race lint vet-architecture ## Pre-commit validation
	@echo "✅ Pre-commit checks passed"

# Hard-coded on purpose; the recipe fails when a listed file is missing (a move out of server/services must update this list).
ACTOR_FIELD_GUARD_FILES := \
	server/services/session_service.go \
	server/services/workflowrpc/workflow_service.go \
	session/prpoller/pr_status_poller.go \
	session/review_queue_poller.go \
	session/autonomous/autonomous_driver.go \
	daemon/daemon.go

actor-field-guard: ## IAC Epic 5 guard: fail if direct Instance field writes exist outside session/instance/ (incl. actor.go)
	@echo "actor-field-guard: scanning for direct Instance field writes..."
	@for f in $(ACTOR_FIELD_GUARD_FILES); do \
	    [ -f "$$f" ] || { echo "❌ actor-field-guard: listed file $$f no longer exists; it moved or was deleted, so the guard would silently skip it — update ACTOR_FIELD_GUARD_FILES in the Makefile"; exit 1; }; \
	done
	@if grep -rEn '\b(inst|instance|liveInst)\.[A-Z][a-zA-Z0-9]+ = [^=]' $(ACTOR_FIELD_GUARD_FILES) \
	    | grep -vE ':[0-9]+:[[:space:]]*//' ; then \
	    echo "❌ actor-field-guard: direct Instance field writes found — route through actor setters (see IAC Epic 5)"; \
	    exit 1; \
	fi
	@echo "✅ actor-field-guard: no direct Instance field writes"

# Field-scoped, so unrelated Instance writes (inst.Status = ...) in session/driver/session_driver.go do not trip it.
# Receiver-name based: DTO paths named otherwise (i., instanceOpts.) are knowingly not covered.
pr-field-guard: ## session-multi-pr-tracking guard: fail if PR/repo fields on an Instance are assigned outside session/instance/ and session/session_pr_*.go
	@echo "pr-field-guard: scanning for direct PR field writes..."
	@if git ls-files '*.go' ':!:*_test.go' ':!:session/instance/*' ':!:session/session_pr_*.go' ':!:session/ent/*' ':!:gen/*' \
	    | xargs -r grep -EnH '\b(inst|instance|liveInst)\.(GitHubPRNumber|GitHubPRURL|GitHubPRStatusTerminal|GitHubOwner|GitHubRepo) = [^=]' \
	    2>/dev/null | grep -vE ':[0-9]+:[[:space:]]*//' ; then \
	    echo "❌ pr-field-guard: direct PR field write found — route through AttachPR / the actor setters (session-multi-pr-tracking)"; \
	    exit 1; \
	fi
	@echo "✅ pr-field-guard: no direct PR field writes"

# Invariant I1: only the repository file writes PullRequestState (session/sessionpr/session_pr_gc.go deletes only).
# Grep-based like pr-field-guard; a typed analyzer is the follow-up T2.2.6.
pr-state-write-guard: ## session-multi-pr-tracking guard: fail on a direct ent write to PullRequestState outside session/sessionpr/ent_repository_session_pr.go and session/sessionpr/session_pr_gc.go
	@echo "pr-state-write-guard: scanning for direct PullRequestState writes..."
	@if git ls-files '*.go' ':!:*_test.go' ':!:session/ent/*' ':!:gen/*' ':!:session/sessionpr/ent_repository_session_pr.go' ':!:session/sessionpr/session_pr_gc.go' \
	    | xargs -r grep -EnH 'PullRequestState\.(Create|CreateBulk|Update|UpdateOne|UpdateOneID|Delete|DeleteOne|DeleteOneID)\b|PullRequestState(Create|CreateBulk|Update|UpdateOne|Delete|DeleteOne|Client)\b' \
	    2>/dev/null | grep -vE ':[0-9]+:[[:space:]]*//' ; then \
	    echo "❌ pr-state-write-guard: direct PullRequestState write — only the PR status poller writes state (invariant I1); go through PRStore.UpdatePullRequestState (session/sessionpr)"; \
	    exit 1; \
	fi
	@echo "✅ pr-state-write-guard: no direct PullRequestState writes"

ptmx-field-guard: ## tmux-ptmx-race-fix guard: fail if ptmx/attachCmd/attachCmdWaitOnce are touched outside the ptmxMu helpers
	@echo "ptmx-field-guard: scanning session/tmux/*.go for direct PTY-triple field access..."
	@if grep -nE '\b[A-Za-z_][A-Za-z0-9_]*\.(ptmx|attachCmd|attachCmdWaitOnce)\b' session/tmux/*.go \
	    | grep -v '^session/tmux/shell_handle.go:' \
	    `# shell_handle.go declares its own unrelated ShellTmuxHandle.ptmx/attachCmd fields` \
	    `# (receiver "h", guarded by spawnMu, not ptmxMu) -- excluded by file, not by line marker,` \
	    `# because none of that file's lines ever legitimately touch the PTY triple this guards` \
	    | grep -vE ':[0-9]+:[[:space:]]*//' \
	    | grep -v 'allow-direct-ptmx-access' ; then \
	    echo "❌ ptmx-field-guard: direct PTY-triple field access found outside lockedPTMX/ptySnapshot/tryInstallPTYTriple/clearPTYTriple — route through the ptmxMu helpers (session/tmux/tmux.go)"; \
	    exit 1; \
	fi
	@echo "✅ ptmx-field-guard: no direct PTY-triple field access outside the guarded helpers"

# Debugging and profiling
profile-cpu: ensure-tools ## Run benchmarks with CPU profiling
	go test -bench=. -benchmem -cpuprofile=cpu.prof ./...
	@echo "Run 'go tool pprof cpu.prof' to analyze CPU profile"

profile-memory: ensure-tools ## Run benchmarks with memory profiling
	go test -bench=. -benchmem -memprofile=mem.prof ./...
	@echo "Run 'go tool pprof mem.prof' to analyze memory profile"

# Documentation
docs: ## Generate and open test coverage documentation
	make test-coverage
	@which open >/dev/null 2>&1 && open coverage.html || echo "Open coverage.html in your browser"

# File-target: re-post-process whenever the raw WebM is newer than the GIF.
# Both outputs (webm with chrome frame, gif) are produced by the script.
# `demo-post-process` is a .PHONY convenience alias; `assets/demo.gif` is the
# real file-level dependency target used by demo-video.
assets/demo.gif: assets/demo.webm scripts/demo-post-process.sh
	@./scripts/demo-post-process.sh assets/demo.webm

demo-post-process: assets/demo.gif ## Add browser chrome frame to assets/demo.webm and export assets/demo.gif
demo-gif: assets/demo.gif ## Alias for demo-post-process

# assets/demo.webm is produced by the Go test harness (Playwright recording).
# Declaring it as a file target lets make skip the recording when the webm is
# already newer than the stapler-squad binary and no source files changed.
assets/demo.webm: stapler-squad tests/e2e/demo.spec.ts tests/demo/helpers.go
	@cd tests/e2e && bun install --silent
	RECORD_DEMO=1 go test ./tests/demo/... -run TestRecordDemo -v -timeout 180s

demo-video: assets/demo.gif ## Record demo video, add browser chrome, and export GIF (assets/demo.webm + assets/demo.gif)

# Environment validation
validate-env: ensure-tools ## Validate development environment setup
	@echo "Validating development environment..."
	@go version
	@bun --version
	@buf --version
	@which nilaway >/dev/null 2>&1 && echo "✅ nilaway installed" || echo "❌ nilaway missing (run 'make install-tools')"
	@which staticcheck >/dev/null 2>&1 && echo "✅ staticcheck installed" || echo "❌ staticcheck missing (run 'make install-tools')"
	@which golangci-lint >/dev/null 2>&1 && echo "✅ golangci-lint installed" || echo "❌ golangci-lint missing (run 'make install-tools')"
	@which gosec >/dev/null 2>&1 && echo "✅ gosec installed" || echo "❌ gosec missing (run 'make install-tools')"
	@which deadcode >/dev/null 2>&1 && echo "✅ deadcode installed" || echo "❌ deadcode missing (run 'make install-tools')"
	@echo "Environment validation complete"

# Benchmark comparison (local A/B testing with benchstat)
benchmark-baseline: ensure-tools proto-gen ## Save current benchmark results as baseline for comparison
	@echo "Running benchmarks and saving as baseline..."
	go test -bench=. -benchmem -count=8 -timeout=30m ./... > bench-old.txt 2>&1
	@echo "✅ Baseline saved to bench-old.txt"

benchmark-compare: ensure-tools proto-gen ## Run benchmarks and compare against saved baseline
	@if [ ! -f bench-old.txt ]; then \
		echo "❌ No baseline found. Run 'make benchmark-baseline' first."; \
		exit 1; \
	fi
	@echo "Running benchmarks..."
	go test -bench=. -benchmem -count=8 -timeout=30m ./... > bench-new.txt 2>&1
	@echo "Comparing results (old vs new):"
	benchstat bench-old.txt bench-new.txt
	@echo ""
	@echo "Tip: Run 'make benchmark-baseline' to update the baseline to the current results."

benchmark-tier1: ensure-tools proto-gen ## Run Tier 1 critical-path benchmarks (fast, ~5 min)
	@echo "Running Tier 1 benchmarks..."
	go test \
		-bench='BenchmarkEventBus|BenchmarkDeltaGeneration|BenchmarkCircularBuffer|BenchmarkSessionService_List|BenchmarkSessionService_Get|BenchmarkSessionService_Stream' \
		-benchmem \
		-count=8 \
		-timeout=10m \
		./...

# Profiling helpers — capture profiles from a running server (make restart-web-profile first)
PROFILE_SERVER ?= http://localhost:6060

profile-goroutines: ## Capture goroutine dump from running server (requires --profile flag)
	@echo "Capturing goroutine dump..."
	curl -s "$(PROFILE_SERVER)/debug/pprof/goroutine?debug=2" > goroutines.txt
	@echo "✅ Saved to goroutines.txt"
	@echo "   Review: cat goroutines.txt | grep -A3 'goroutine [0-9]'"

profile-block: ## Capture block profile from running server (requires --profile flag)
	@echo "Capturing block profile..."
	curl -s "$(PROFILE_SERVER)/debug/pprof/block?debug=1" > block.prof
	@echo "✅ Saved to block.prof"
	@echo "   Analyze: go tool pprof -http=:8081 block.prof"

profile-mutex: ## Capture mutex profile from running server (requires --profile flag)
	@echo "Capturing mutex profile..."
	curl -s "$(PROFILE_SERVER)/debug/pprof/mutex?debug=1" > mutex.prof
	@echo "✅ Saved to mutex.prof"
	@echo "   Analyze: go tool pprof -http=:8081 mutex.prof"

profile-trace: ## Capture 30-second execution trace from running server (requires --profile flag)
	@echo "Capturing 30-second execution trace..."
	curl -s "$(PROFILE_SERVER)/debug/pprof/trace?seconds=30" > trace.out
	@echo "✅ Saved to trace.out"
	@echo "   Analyze: go tool trace trace.out"
