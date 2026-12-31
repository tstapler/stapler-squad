# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Development Commands

### Build and Run

```bash
go build .                  # Plain, uninstrumented build (quick local compile check only)
make build                  # The real binary: otelc auto-instrumented ./stapler-squad (installs otelc if missing)
./stapler-squad             # Run (web server on localhost:8543)

make install-service        # Build web UI + Go binary + install/restart system service (ALWAYS use this)
make uninstall-service      # Remove the service
make setup-codesign         # (macOS, one-time) Create self-signed cert for TCC grant persistence
make verify-codesign        # Check binary signing status
make tcc-reset              # Reset TCC grants (development/debugging only)

See `docs/how-to/macos-codesigning.md` for first-time setup and cert backup instructions.

STAPLER_SQUAD_USE_CONTROL_MODE=false ./stapler-squad   # Disable tmux control mode (legacy polling)
./stapler-squad --tmux-keep-server                     # Keep tmux server alive after sessions close
```

**Note:** `make install-service` restarts the running service, but this does not kill live tmux sessions — `scripts/install-service.sh` has deployed the unit with `--tmux-keep-server` on both platforms since #180, so the tmux server and every session (including the one you're working in) survive the restart. See `docs/explanation/tmux-keep-server-on-restart.md` for the historical bug this fixed and how to re-verify the deployed unit if you ever suspect regression.

### Bazel (build of record)

Bazel is the build of record (provisional until cutover); native `go build`/`go vet`/`go test` and gopls stay supported after `make sync` for editor tooling and quick loops, but a native result is not authoritative.

- Invoke Bazel only through `tools/bazel` (Bazelisk runs it; it queues host-wide slots and caps memory). Skill: `bazel-stapler-squad`.
- `make gazelle` after any import or file add/remove; never hand-edit Gazelle-managed `BUILD.bazel` (rule: `.claude/rules/bazel-build-files.md`).
- `make sync` generates `gen/` and `session/ent` for plain go/gopls; Bazel needs no generated code.
- `make bazel-doctor` first when something looks wrong; error states: `docs/how-to/troubleshoot-bazel.md`.
- Never `bazel run //:stapler-squad` against `:8543`; use the manual-instance recipe below.
- Docs: `docs/how-to/build-with-bazel.md`, `docs/how-to/set-up-bazel-worktree-caches.md`, `docs/how-to/first-build-in-a-fresh-worktree.md`, `docs/reference/bazel-targets-and-configs.md`, `docs/explanation/why-bazel.md`.

### Profiling

```bash
./stapler-squad --profile --trace
```

See `docs/how-to/profile-lockups.md` for full pprof/goroutine dump instructions.
OpenTelemetry (Datadog/OTLP) setup: `docs/how-to/enable-opentelemetry.md`

### Bundling tmux

Single-binary deployment with embedded tmux: `docs/how-to/bundle-tmux.md`

### Testing

`make test`/`test-race`/`test-coverage`/`test-integration`/`test-affected` run via
[`gotestsum`](https://github.com/gotestyourself/gotestsum) (auto-installed on first
use) instead of raw `go test`, for readable pass/fail-per-test output — see
Makefile's `GOTESTSUM_BIN`. One-off single-package/single-test runs below still use
plain `go test`.

**Parallel by default.** Every new Go test calls `t.Parallel()` (and its subtests too) unless it mutates process-global state (`t.Setenv`, global caches, a fixed file path, `os.Chdir`); inject those dependencies instead of mutating them so the test stays eligible. `make test`'s `-p 1` is package-level serialization for a few contention-prone packages, not a reason to skip `t.Parallel()` inside a package. See the `deterministic-fast-tests` skill.

```bash
make build && make test     # Build (generates protos) then test
make quick-check            # Build + test + lint (fast validation)
make ci                     # Full CI pipeline (definitive pre-push check)

go test ./server/services -timeout=20m   # Specific packages (requires make build first)
go test ./ui -run TestFoo   # Specific test
make test-coverage

# Frontend tests (not part of make ci)
cd web-app && bunx jest --no-coverage
cd web-app && bunx jest --testPathPatterns="<pattern>" --no-coverage
```

Benchmark reference (all benchmarks MUST be run with `&`): `docs/reference/benchmarks.md`

### Code Quality

```bash
make lint          # Linting — REQUIRED; make build fails if this fails
make quick-check   # Build + test + lint
make pre-commit    # Full pre-commit validation
make analyze       # All static analysis tools
make nil-safety    # Nil safety (NilAway + go vet -nilness)
make security      # gosec security scan
make install-tools # Install all dev tools
gofmt -w .         # Format before committing
```

Nil safety and static analysis tool reference: `docs/how-to/run-nil-safety-analysis.md`

### Duplication and hotspot checks — required before pushing

`make ready` (superset of `make ci`) runs two **blocking** duplication gates —
both fail the build, not just report:

- **Go — `dupl`** (`.golangci.yml`'s settings block, `.github/workflows/lint.yml`):
  new-code-only via `--new-from-rev=origin/main`, mirroring the existing
  gocyclo/gocognit/funlen/revive complexity gate — only duplication introduced
  by your own diff fails; the repo's unmeasured pre-existing pool is never in
  scope. Run locally with `make ready-complexity-gate` (needs `dupl` from
  `make install-tools`). Fix what it finds in your diff before pushing —
  usually an Extract/Move Function refactor (see `quality:reflect-and-fix`'s
  Level 0 consolidation gate), not a suppression.
- **web-app — `jscpd`** (`web-app/.jscpd.json`; `make ready-duplication-gate-web`
  or `bun run lint:duplicates` in `web-app/`): jscpd has no git-diff scoping
  like `--new-from-rev`, so this gates on an absolute `threshold` (0.14%,
  raised from 0.1% to 0.12% on 2026-09-12 after PR #785's new Omnibar test
  file added one more irreducible `jest.mock(...)` block and tripped the old
  ratchet, then to 0.14% as later heavily-mocked test files landed — see below) instead of new-code-only — a ratchet against a cleaned-up
  baseline, not zero-tolerance. `minLines`/`minTokens` are tuned to 20/200:
  verified empirically (2026-08-24 repo-wide sweep + fix) that at that size
  every finding was real, actionable duplication — component forks,
  copy-pasted hooks/effects, shared style/test-fixture blocks — not
  boilerplate noise, which dominates at jscpd's noisy 5-line/50-token
  defaults. Most of the baseline is `jest.mock(...)` registration lines that
  can't be extracted into a shared function (babel-jest hoists them per test
  file), so it grows by a small, predictable amount every time a new
  heavily-mocked test file is added — irreducible, not unfixed debt. Long-term,
  true diff-aware cross-file duplicate detection belongs in `kibitzer`
  (github.com/tstapler/kibitzer) — see `tstapler/kibitzer#28`.

For "which files are actually risky to touch" (complexity × git-churn, not
literal duplication), see the `code-hotspot-analysis` skill and
`tstapler/kibitzer#15` (not yet implemented in kibitzer).

### Go Skills — Always Invoke for Go Work

When writing, reviewing, or refactoring Go code, invoke the relevant skill(s):

| Task | Skill |
|---|---|
| General idioms, error handling, interfaces, naming, project structure | `/golang-development` |
| Concurrency primitive selection (mutex vs atomic vs channel vs lock-free) | `/golang-concurrency` |
| pprof profiling — CPU, memory, goroutine, mutex profiles | `/golang-profiling` |
| Fix a specific pprof hotspot (atomic shadow, RWMutex, TTL cache, etc.) | `/go:optimize` |

Invoke proactively — do not wait to be asked. If a task involves any `.go` file, load the appropriate skill before starting.

Subtle patterns (double-checked locking, etc.): `docs/explanation/concurrency-patterns.md`

## Application Data

State and logs live in `~/.stapler-squad/`:
- `logs/staplersquad.log` — main log (JSON-lines, one `slog` record per line); check here for session creation issues. `logs/service.log` is a different file — raw systemd stdout/stderr (startup banners, panics before logging init) — see `docs/how-to/debug-with-logs.md` for the full file breakdown, log-level controls, and volume-reduction guidance.
  Logs always land next to config/session state — `log.GetConfigDir()` mirrors
  `config.GetConfigDir()`'s full priority list, so `STAPLER_SQUAD_INSTANCE=<name>`
  logs to `instances/<name>/logs/staplersquad.log`, an opted-in
  `STAPLER_SQUAD_WORKSPACE_MODE=true` or a `SwitchDatabase`-set workspace
  preference logs to `workspaces/<hash-or-name>/logs/staplersquad.log`, and
  unset/`shared` uses the path above, unchanged. See
  `docs/reference/state-isolation.md` for the full priority list.
- `worktrees/` — git worktrees for isolated sessions
- `config.json`, `sessions.json`

**Key log patterns:** `Starting tmux session`, `timed out waiting for tmux session`, `DoesSessionExist()` polling

State isolation (workspace mode is opt-in, not default): `docs/reference/state-isolation.md`
External session monitoring (ssq-mux for IDE terminals): `docs/how-to/monitor-external-terminal-sessions.md`

## Architecture Overview

Go web server on `localhost:8543` + React SPA. Manages AI agent sessions (Claude Code, Aider, etc.) in isolated tmux sessions with git worktrees.

| Layer | Path | Purpose |
|---|---|---|
| Web Server | `server/` | HTTP + ConnectRPC handlers, middleware |
| Session Mgmt | `session/` | Lifecycle, storage, tmux, git worktrees, scrollback |
| Config | `config/` | JSON config, state persistence |
| Web UI | `web-app/` | React SPA, real-time terminal via ConnectRPC |

### Package layout (domain-driven design + PoEAA)

Full mapping, recipes and status: `docs/explanation/package-layout.md`. The rules, in short:

- **Dependency rule.** Dependencies point downward: `server/` -> `session/` -> `config/`/`pkg/`. `session` never imports `server`; `pkg/` never imports `session` (except `pkg/events`). Depguard (`.golangci.yml`) and `tools/bzl/scoping/boundaries.txt` enforce this.
- **Layers and patterns.** Domain model and value types in `session/domain`; aggregates like `session.Instance` read via `Snapshot()`; persistence is Repository + Data Mapper (`Storage`/`EntRepository`, ent rows converted to DTOs only in `ent_repository_*.go`); use cases are the Service Layer (`server/services`, `session/backlog`); the ConnectRPC API is the Remote Facade with proto messages as DTOs; git, tmux, GitHub and push sit behind Gateway/Adapter ports; `server/dependencies.go` is the one composition root that names concrete types.
- **Where new code goes.** A new package under the owning layer (`session/<concept>`, `server/<concept>`), not another file in `session/` or `server/services/` (top-level non-test lines today: about 9.5k and 42.6k, being split: `project_plans/package-split-ocp/`). A leaf is imported by its owning hub (for embedded stores, `session.EntRepository`), the composition root and tests, never by a sibling leaf except where its `isolate_` row lists it; leaf-extraction standards and the pre-push checks are in `.claude/rules/leaf-packages.md` (auto-loads under `session/`, `server/services/`).
- **Interfaces.** Define them where they are consumed; add one only for a real consumer and either two implementations (adapter + fake) or a genuine test seam (`interface-pollution-checklist`).
- **Open-closed.** A new tracker, migration, stuck detector, process backend or history adapter is a new file plus one registration at the composition root, never another `case` in a kind switch.
- **Persistence.** Return domain DTOs, wrap `ent.IsNotFound` as `session.ErrNotFound`, and import `session/ent` only where depguard allows it.
- **No lasting type aliases** to preserve old import paths; moves are `git mv` plus a codemod, one cluster per PR, with `make gazelle` clean and any budget raise carried in a `scoping-budget-raise:` commit line.

Status: the `Instance` family (`session/instance`) and the twelve `EntRepository`-embedded stores (`session/instancestore`, `session/backlogstore`, `sessionpr`, `guidancestore`, `webhookstore`, `wakestore`, `markerstore`, `shellstore`, `projectstore`, `rulestore`, `analyticsstore`, `credentialstore`), plus the non-embedded `session/flowstore` reader and the upper leaves `session/external` (external-session approval, discovery, tmux streaming), `session/driver` (the session driver loop: dialogs, initial prompt, stall detection, retry), `session/sweeper` (hibernation and orphaned-tmux sweepers), `session/autonomous` (autonomous driver, session health checker, nudge gates, review transcript), `session/diagnose` (the Diagnose & Nudge context-bundle assembler), `session/paneactivity` (the driver pane-activity capture gate), `session/registry` (the live-instance registry), `session/pipelinemode` (pipeline-mode seed, validation and shared prompt sections), `session/claudehistory` (the Claude history.jsonl reader and conversation-file finder), `session/nudgeoutcomes` (the durable nudge-outcome counter), `session/steertext` (sanitizing untrusted text before it is typed into a terminal), `session/conflictretry` (the conflict-only PR fix retry ledger), `session/itemlink` (item-link ownership check and hidden-session background outcome), `session/slowops` (the slow terminal-op recorder, slow-call counter and hang watchdog), `session/procbackend` (the tmux, tymux and native process backends and their registry; `session/backend_wiring.go` registers the factory hook) and the services leaf `server/services/webhooktrigger` (inbound GitHub and generic webhook trigger handlers), `server/services/sessionretention` (the archived-session retention sweeper), `server/services/federation` (cross-host session mirror, federated watch, deep-link resolver), `server/services/uploads` (the session image, clipboard file, backlog and workflow attachment upload handlers), `server/services/summaryrpc` (the SessionSummaryService and HandoffSummaryService RPC handlers), `server/services/claudesettings` (the Claude settings.json permissions parser and its hot-reload watcher), `server/services/completionreview` (the backlog completion reviewer: done-transition subscriber, tool-less AI call, append-only per-repo learnings file), `server/services/hookrecv` (the non-approval Claude Code hook receivers: stop, pre/post-tool-use, prompt-submit and the branch-drift steering hook), `server/services/forwardsync` (the backlog GitHub forward-sync and progress-comment bus subscribers), `server/services/piextension` (the pi approval-extension health tracker and the `/api/pi-extension-status` handler), `server/services/searchrpc` (the history `SearchService` RPC handlers and index sync loop, the local file browser, the command path matcher, the artifact-search metrics and the VCS status proto converter), `server/services/adminmisc` (the circuit-breaker debug, client-log beacon and runtime log-level HTTP handlers and the `TymuxRolloutService` RPC handler), `server/services/escapecode` (the escape-code analytics debug REST handler), `server/services/triggerlimit` (the per-Workflow trigger fire rate limiter), `server/services/webhooks` (the credential-authenticated webhook registration and lifecycle API with its SSRF guard and auth-failure limiter, and the outbound lifecycle-callback config service and dispatcher), `server/services/gatestats` (the delivery-gate stats file store, writer, response builder and pid-liveness probe), `server/services/quota` (the account-wide session-quota gate, its headroom estimate and the `QuotaService` settings handler), `server/services/taggingrules` (the session-tagging rules store, CRUD service and RPC conversions), `server/services/fsops` (the L0 file-I/O kernel: worktree-confined path resolver, atomic writes, file backends, codec and telemetry) and `session/ptydiscovery` (PTY discovery behind the `test-pty` debug command), `session/workspacepeers` (workspace-peer listing, tmux liveness and the session-start peer nudge) and `session/jsonmigrate` (the one-shot JSON-to-Ent import behind the `cmd/migrate_*` scripts), `session/prmirror` (the session PR-mirror drift reconciler) and `session/terminalstate` (the terminal-status and terminal read-only predicates, the settled-sweep tracker), and the hub-split kernels `server/services/secretscan`, `server/services/credkit` (credential chain and provider-limit types, stdlib plus `config`/`jules`/`log`), `server/services/anthropicwire` (Anthropic, Gemini and CLI AI wire clients and the rules-generation AI ports) and `server/services/approvalkit` (the pending-approval store and its decision channel, `log` plus `session/domain`), `server/services/auditkit` (the hidden-session audit sink: `AuditSink`, `AuditLine`, the append-only JSONL file) `server/services/access` (terminal write access, request record, local-write verdict, human-activity and nudge guards, terminal input metrics) and `server/services/flagsvc` (the feature-flag service, the registry specs, the flag readers and the attention, notification-action and multi-PR flags), `server/services/questionkit` (the pending-question pipeline: question store and claim, AskUserQuestion parser, hook mirror, delivery tracking, reply idempotency, `ActionResult`) the Stage 2 handler leaf `server/services/remote` (the `RemoteService` ConnectRPC handler: SSH remote TOFU host-key flow, remote CRUD and the health-prober builder) and the Stage 2 leaf `server/services/backlogmisc` (the backlog item event publisher, the e2e debug-mutate endpoints, the headless-call RPC and the LLM-backend settings RPC), the later leaves `server/services/healthnotify` (stale-session and memory-pressure operator notifications), `server/services/streamhubrollout` (the StreamHub staged-rollout RPC handler and stream session key), `server/services/domainage` (newly-registered-domain detection for the approval hook), `server/services/guidance` (guidance requests, answers, peer help and the reaper) and `server/services/notify` (the notification service and Slack integration), are already leaves; `Storage`, `EntRepository` and `SessionService` still bind most of what remains in `session` and `server/services`. Next step (backlogsvc; flags stage 2 slices 1-7 have landed): `project_plans/package-split-ocp/roadmap.md`.

Sessions support tag-based multi-dimensional organization with 8 grouping strategies (Category, Tag, Branch, Path, Program, Status, Session Type, None). Full reference: `docs/reference/tag-organization.md`

## Git Remotes

| Remote | Repo | Role |
|---|---|---|
| `origin` | `tstapler/stapler-squad` | Canonical (upstream-fanatics deprecated, development stopped there) |

`tstapler-ssh` is a duplicate of `origin` (same repo, explicit SSH URL); `mainrepo` points at this same local checkout, used for worktree cross-referencing.

## Pull Request Requirements

Use [Conventional Commits](https://www.conventionalcommits.org/):

| Prefix | Effect |
|---|---|
| `fix:` | Patch bump |
| `feat:` | Minor bump |
| `feat!:` / `BREAKING CHANGE:` footer | Major bump |
| `chore:`, `docs:`, `refactor:`, `test:` | No bump (hidden from changelog) |

Releases are not automatic — release-please opens a "Release PR"; merge when ready to ship.

**`gh pr merge` always needs `--repo owner/repo`** — this repo's worktrees make `gh` misresolve `main` otherwise. See `docs/how-to/merge-prs-with-gh-cli.md`.

**Merge on green `gh pr checks`.** Required: `bazel`, `bazel-coverage`, `pr-guards`. `e2e` and `gates` are path-filtered and must never be required, but a red one still blocks the merge by convention. `e2e-full.yml` (full 5-shard e2e on the Bazel-built binary) (nightly and push to main) and the full `-race` suite in `bazel.yml` (push to main only) do not run on PRs. Rollback: `gh variable set BAZEL_ADVISORY --body true`; the legacy make/buf/go workflows are deleted (S10), see `docs/reference/ci-job-budget.md`.

**PRs in this repo default to ready for review, not draft.** This overrides the global "Draft PRs by default" instruction specifically for `tstapler/stapler-squad` — open with `gh pr create` (no `--draft`) unless the user asks for a draft.

## Adding New Features

### New Web UI Features
1. Create React components in `web-app/src/components/`
2. Add ConnectRPC endpoints in `server/services/`
3. Update protobuf definitions in `proto/session/v1/` if needed → `make proto-gen`
4. Test with `make install-service`

**New page:** also add a row to `web-app/src/app/route-meta.ts` (title and optional feature-flag `guard`); `route-meta.test.ts` fails with the fix instruction if it is missing or differs from the page's `metadata`. Gate a subtree with `<FeatureGuard>` in its layout. See `.claude/rules/nav-facade.md`.

### New Omnibar Capabilities
Two registries must stay in sync — see `docs/reference/feature-testing-registry.md`:
- **OmnibarAction union** (`types.ts` + `dispatch.ts` + `dispatch.test.ts`) for user-triggerable actions
- **DetectorRegistry** (`detector.ts` + `detector.test.ts`) for auto-detected input patterns
- New session creation modes also require 7 touchpoints — see `docs/reference/session-creation-registry.md`

### New Session Filters
1. Add filter params to ConnectRPC service definitions
2. Implement logic in `session/storage.go` or service layer
3. Update web UI filter components

### New API Endpoints
1. Define RPC in `proto/session/v1/session.proto` → `make proto-gen`
2. Implement handler in `server/services/`, register in `server/server.go`

### Modifying the ent ORM Schema

**CRITICAL:** Use the command from `session/ent/generate.go` — the `--feature sql/upsert` flag is required:

```bash
# CORRECT
go run -mod=mod entgo.io/ent/cmd/ent generate --feature sql/upsert ./session/ent/schema

# WRONG — breaks UpsertRule and similar methods
go run entgo.io/ent/cmd/ent generate ./session/ent/schema
```

Workflow: edit schema → run correct generate → `go build ./...` to confirm it compiles. **Do not commit the generated output** — `.gitignore` deliberately excludes `session/ent/*.go` and `session/ent/*/` (everything except `schema/` and `generate.go`, which are hand-written), the same policy as the `gen/`-prefixed proto output above. Every Make target that needs it (`build`, `test`, `lint`) already depends on `ent-gen`, which regenerates from a stamp file — commit only the `session/ent/schema/` change itself. Force-adding generated ent code (`git add -f`) has caused real breakage before (missing/incomplete package left main broken until someone ran `make ent-gen` and noticed) — don't do it even to unblock a build.

## Feature Registry

Per-feature JSON files in `docs/registry/features/` map RPCs and components to feature IDs. One file per feature prevents merge conflicts.

```bash
make registry-generate   # Scan source → update per-feature files
make registry-diff       # Dry run: show what would change
make registry-aggregate  # Assemble monolithic JSON (local use only)
```

Run `make registry-generate` and commit changed files whenever you: add/rename a proto RPC, add a React page/component, or add/move a `// +api:` or `// +feature:` marker.

Markers: `// +api: session:create` in Go handlers; `// +feature: session-list` in first 10 lines of React files.

## E2E Tests

Tests in `tests/e2e/` use Playwright + Allure. **Do not manually start a server first** — `tests/e2e/global-setup.ts` does this automatically for every run, fully isolated from any already-running instance:

- Spawns `E2E_WORKERS` (default 1) isolated `stapler-squad --test-mode --test-dir <dir> --tmux-keep-server` servers, one per Playwright worker slot, each with `PORT=<dynamically-assigned free port>` (ports are reserved together in `helpers/server-pool.ts`; `findFreePort()` in `helpers/test-server.ts` is the single-server path) — never a fixed port, so it can never collide with the live dev instance on `:8543`.
- Each server has its own `--test-dir` (`/tmp/stapler-squad-test-<pid>` at one worker, `...-w<slot>` otherwise; `TEST_SERVER_DIR` overrides the base) — completely separate from `~/.stapler-squad/`, so it shares no session/backlog state with the deployed service or with another slot — and its own private tmux socket (`ssq-e2e-<random>`).
- A worker finds its server through `TEST_PARALLEL_INDEX` (Playwright sets it before loading config and specs): use `baseUrl()` / `testDir()` / `slotTmp(name)` from `tests/e2e/helpers/base-url.ts`, never `process.env.TEST_SERVER_URL` / `BASE_URL` / `TEST_SERVER_TESTDIR` (a jest guard fails on those). `playwright.config.ts`'s `baseURL` and storage state are per-slot too; at one worker the hardcoded `:8544` fallback only applies if you set `TEST_SERVER_URL` yourself to point at a server you started by hand.
- Global teardown (`global-teardown.ts`) kills the isolated servers and cleans up their temp dirs when the run ends.

```bash
cd tests/e2e && bun run test                                # runs the full suite (isolated instance auto-managed)
cd tests/e2e && E2E_WORKERS=4 bun run test                  # same suite, 4 workers each with its own server
cd tests/e2e && npx playwright test session-lifecycle.spec.ts
make e2e-report
make e2e-lighthouse
```

**Conventions (enforced in CI):**
1. Every spec file starts with `// @feature session:create, ...`
2. No `waitForTimeout` — use `expect(locator).toHaveValue(...)` or `waitForSelector`
3. Locators use `data-testid` or ARIA roles only (no CSS class selectors)
4. New page helpers go in `tests/e2e/pages/`

**UX analysis CI** runs on PRs touching `web-app/src/`: Axe Core (blocks on WCAG AA violations), Lighthouse CI (warns if score < 70).

### Manual/interactive testing without touching the live deployed instance

Backlog items and other automation depend on the systemd-managed instance at `:8543` staying up — **never use `make install-service` to try out an in-progress change** (it briefly takes the live server down during the restart and ships your in-progress build to every session/backlog item in flight; tmux sessions themselves survive the restart — see the Note above — but the binary swap and restart-window downtime are still real). To click around a change by hand instead, run a second, fully separate instance:

```bash
mkdir -p ~/.stapler-squad/manual-builds/manual-1
go build -o ~/.stapler-squad/manual-builds/manual-1/stapler-squad .
ss -ltnp | grep -E '62871|62872'   # must print nothing — stale manual instances can still hold these ports
PORT=62871 STAPLER_SQUAD_INSTANCE=claude-manual-test STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-1 ~/.stapler-squad/manual-builds/manual-1/stapler-squad --tmux-keep-server &
# ...test in a browser at http://localhost:62871...
# for --remote-access, also pass: --remote-port 62872   (its default, 8444, collides with the live instance)
kill %1   # stop it when done
tmux -L ssq-manual-1 kill-server   # drop its private tmux server (touches only that socket, never the live one)
```

- Build to `~/.stapler-squad/manual-builds/manual-<N>/stapler-squad` — never `./stapler-squad` (the live launchd/systemd unit's `ExecStart` binary; overwriting it in place is confusing even though a running process keeps its old inode open) and never a bare `/tmp/ssq-manual-test` path (no per-instance separation, so a second concurrent manual build silently overwrites the first instance's running binary, and `/tmp` can be cleared by the OS between reboots, unlike `~/.stapler-squad/`). Number the directory to match the port-block instance (`manual-1` ↔ `62871`/`62872`, `manual-2` ↔ `62873`/`62874`) so the binary path and the port it's bound to stay obviously paired.
- Use ports from the **manual dev port block** below — `PORT` must differ from `:8543` (and `--remote-port` from `:8444`) or the bind will fail.
- `STAPLER_SQUAD_INSTANCE=<name>` gives it its own state dir under `~/.stapler-squad/instances/<name>/` (see `docs/reference/state-isolation.md`) — config, DB, logs, sessions and backlog are separate from the live instance. This is separate from the build directory above: `instances/<name>/` holds runtime state (sessions, config, worktrees), `manual-builds/manual-<N>/` holds the binary.
- **`STAPLER_SQUAD_TMUX_SOCKET=<unique-name>` is what isolates tmux** (name: 1–64 chars of `[A-Za-z0-9._-]`, not starting with `-`; an invalid value makes startup fail). `STAPLER_SQUAD_INSTANCE` and `--test-mode`/`--test-dir` do **not** — without the socket var the instance shares the live service's default tmux server, sees its sessions, and its leaked-control-mode sweeper (`session/tmux/leaked_control_mode_sweeper.go`) can kill the live service's control clients. Use a different name per concurrent instance (e.g. `ssq-manual-2` for `manual-2`). Startup logs `Using private tmux socket` when it is active.
- `--tmux-keep-server` still applies here: without it, stopping this manual instance kills its tmux server too (fine for a throwaway instance, but keep the flag if you want to leave sessions running between restarts of it).

#### Manual dev port block

Per `local-dev-port-management`'s Sequential Batch Strategy: a fixed block reserved for this project's manual/interactive dev instances, so ad hoc `PORT=8999`-style choices stop colliding with each other and with the live instance's fixed ports (`:8543` main, `:8444` remote-access — those two are user-facing and documented elsewhere, so they stay put). Base `62871` = `61000 + CRC32("stapler-squad") % 4525`, run `make ports` to recompute/display.

| Port | Use |
|---|---|
| 62871 | Manual instance #1 — `PORT` |
| 62872 | Manual instance #1 — `--remote-port` |
| 62873 | Manual instance #2 — `PORT` (when a second concurrent instance is needed, e.g. comparing before/after) |
| 62874 | Manual instance #2 — `--remote-port` |
| 62875 | Bun dev server (`web-app/build/dev.ts`; localhost only) |
| 62876–62880 | Spare |

`tests/e2e/` doesn't use this block — it allocates a free ephemeral port per run via `findFreePort()` (`tests/e2e/helpers/test-server.ts`), which needs no fixed reservation.

---

## Documentation Placement

General project documentation goes under `docs/` in a Diataxis-style hierarchy
(`docs/how-to/`, `docs/reference/`, `docs/explanation/` — see `docs/README.md`
for the full layout), never under `.claude/docs/`. That directory no longer
exists — it was migrated wholesale in 2026-08.

AI-authorship code-review checklists and guardrails that apply broadly (the
kind of thing that used to live in `.claude/rules/*.md`) become project
skills under `.claude/skills/<slug>/SKILL.md` instead. The reason is context
cost, not organization: an always-loaded `.claude/rules/*.md` file's entire
content loads into every session regardless of relevance, while a skill's
full body only loads when actually invoked via the Skill tool — the skill
list itself shows just a one-line description the rest of the time. See the
`interface-pollution-checklist`, `primitive-obsession-checklist`,
`e2e-test-conventions`, `prefer-go-git-over-subshells`, and
`fix-flaky-tests-dont-defer` skills for the converted examples.

`.claude/rules/*.md` **does** exist again for the narrower case a skill can't
cover: a guardrail scoped to specific file paths via glob frontmatter
(`globs: ["session/instance/**"]`), auto-loaded only when Claude touches a
matching path rather than every session — the context-cost objection above
doesn't apply since it isn't always-loaded. See `instance-lock-free-reads.md` and `leaf-packages.md`.

## Reference Documents Index

| Topic | File |
|---|---|
| Package layout (DDD + PoEAA mapping, rules for new code, recipes, status of the hub split) | `docs/explanation/package-layout.md` |
| Profiling / lock-up debugging | `docs/how-to/profile-lockups.md` |
| Find and reduce blocking/locking: triage CPU starvation vs mutex vs channel vs exec vs network HOL, deadlock playbook, fix catalog | `profile-blocking-and-locking` skill |
| OpenTelemetry / Datadog setup | `docs/how-to/enable-opentelemetry.md` |
| Compile-time auto-instrumentation (otelc weave: always on in the one `stapler-squad` binary; install/smoke/test recipes) | `docs/how-to/enable-otel-auto-instrumentation.md` |
| Enabling pi coding-agent support (flag, extension install, health badge) | `docs/how-to/enable-pi-support.md` |
| Build the web UI (Bun): `WEB_MINIFY`, `WEB_DEV_HMR`, ports, debug build, patch runbook | `docs/how-to/build-web-app.md` |
| Rebuild ghostty-web's WASM with native DECSTR (unbuilt patch, Zig 0.15.2, rollback); ghostty-vs-xterm differential harness lives in `web-app/src/lib/terminal/__tests__/differential/` | `docs/how-to/rebuild-ghostty-web-wasm.md` |
| macOS code signing / TCC | `docs/how-to/macos-codesigning.md` |
| PTY multiplexing (ssq-mux) | `docs/how-to/monitor-external-terminal-sessions.md` |
| State file isolation / multi-instance | `docs/reference/state-isolation.md` |
| Tag-based session organization | `docs/reference/tag-organization.md` |
| Backlog completion gate (AC-completeness check) + synchronous terminal-transition cleanup | `docs/reference/backlog-completion-gate-and-cleanup.md` |
| Backlog dependencies: RPCs, MCP tools, `/api` prefix for direct Connect calls | `docs/reference/backlog-dependencies.md` |
| Benchmark reference | `docs/reference/benchmarks.md` |
| CI job budget: checks per PR run, where each check runs, how to add a job without growing it | `docs/reference/ci-job-budget.md` |
| Terminal WebSocket pool (`terminal_ws_pool`: flag, size knobs, wire format, limits, metrics) | `docs/reference/terminal-ws-pool.md`, `docs/how-to/tune-terminal-ws-pool.md`, `docs/adr/ADR-033-terminal-websocket-pool.md` |
| Unary request batching (`batch_unary` flag, `POST /api/batch/unary`, allow-list, fallback) | `docs/reference/unary-request-batching.md` |
| Hidden-session delivery gate (policy, counters, latency, guards) | `docs/reference/notification-delivery-gate.md` |
| Nil safety & static analysis tools | `docs/how-to/run-nil-safety-analysis.md` |
| Go concurrency patterns | `docs/explanation/concurrency-patterns.md` |
| Bundling tmux (single-binary) | `docs/how-to/bundle-tmux.md` |
| Bundling tymuxd (single-binary, supervised) | `docs/reference/bundling-tymuxd.md` |
| Own ghostty-vt.wasm: why, layout, pins, patches, serving, rollback (ADR-039) | `docs/explanation/own-ghostty-wasm-build.md`, `docs/adr/ADR-039-own-ghostty-wasm-build.md` |
| Build/verify the wasm (`make build-ghostty-wasm`), record its sha256, bump the pin | `docs/how-to/build-own-ghostty-wasm.md` |
| `tstapler/ghostty` fork: seed `ssq/main`, upstream sync, contribute patches upstream | `docs/how-to/ghostty-fork-workflow.md` |
| CSS architecture (vanilla-extract) | `docs/reference/css-architecture.md` |
| Feature registry rules | `docs/reference/feature-registry.md` |
| Omnibar feature testing registry | `docs/reference/feature-testing-registry.md` |
| Session creation mode registry (7 touchpoints) | `docs/reference/session-creation-registry.md` |
| systemd user service (restart, logs, D-Bus issues) | `docs/how-to/manage-systemd-service.md` |
| Interface pollution checklist (leaky abstractions in LLM-generated Go) | `interface-pollution-checklist` skill |
| Primitive obsession checklist (same-typed parameter piles in LLM-generated Go) | `primitive-obsession-checklist` skill |
| E2E test conventions (annotation, locators, no waitForTimeout) | `e2e-test-conventions` skill |
| Commit SDD planning artifacts before ending a session | `docs/how-to/commit-sdd-planning-artifacts.md` |
| Prefer go-git over shelling out to git CLI | `prefer-go-git-over-subshells` skill |
| Graceful tymuxd handoff: upgrade/downgrade the daemon without killing panes (D1-D6, compat matrix, rollback, squad vs daemon) | `docs/explanation/graceful-tymuxd-handoff.md` |
| Why service restarts no longer kill tmux sessions (`--tmux-keep-server`, fixed in #180) | `docs/explanation/tmux-keep-server-on-restart.md` |
| `ssq` CLI for the API: commands built from proto descriptors at runtime, aliases, `--json`, auth token, timeouts | `docs/how-to/use-ssq-cli.md` |
| Package manager: always Bun (every JS project), never npm/yarn/pnpm | `docs/how-to/use-bun-in-web-app.md` |
| macOS restart can leave orphaned processes racing over tmux/session state | `docs/explanation/service-restart-orphan-process.md` |
| A terminal one-shot session (triage/review) can be revived and respawned forever | `docs/explanation/oneshot-session-respawn-loop.md` |
| Why autonomous-mode sessions stop early: every driver exit path, cited, with verdicts | `docs/explanation/autonomous-stall-causes.md` |
| Profile DB usage from Grafana/VictoriaMetrics (pool wait, SQLite contention, slow queries, ent-read sizing, decision tree, verified PromQL) | `profile-db-usage` skill |
| Fix flaky tests when found, don't just re-defer as "known pre-existing" | `fix-flaky-tests-dont-defer` skill |
| Prefer deterministic, fast tests over real sleeps/timeouts/t.Setenv fixtures | `deterministic-fast-tests` skill |
| Test I/O/storage isolation strategy: in-memory DB, config-dir-resolved state directories, `envtest` env helpers | `docs/explanation/test-io-storage-isolation.md` |
| Read *Instance fields via Snapshot(), not the raw field (avoids actor-write races) | `.claude/rules/instance-lock-free-reads.md` (glob-scoped to `session/instance/**`) |
| Slack Phase 2 interactive-approvals public reachability (scoping a tunnel to one path) | `docs/how-to/expose-slack-interactive-endpoint.md` |
| GitHub webhook (`/webhooks/github`, incl. PR-fix events) public reachability | `docs/how-to/expose-github-webhook-endpoint.md` |
| SQLite free-space reclaim: `auto_vacuum`, background `incremental_vacuum` loop, env knobs, `/actuator/db` maintenance stats, offline VACUUM remedy | `docs/how-to/reclaim-sqlite-free-space.md` |
| Escape events: batched writes, short raw window, hourly/daily rollups, backfill, range-edge rules | `docs/explanation/escape-events-rollups.md` |
| Operate escape-event rollups: check state, metrics, backup, rollback | `docs/how-to/operate-escape-event-rollups.md` |
| Log debugging: file locations, global/per-package log levels, reducing log volume, pattern-clustering tool | `docs/how-to/debug-with-logs.md` |
| `gh pr merge` needs `--repo owner/repo` | `docs/how-to/merge-prs-with-gh-cli.md` |
| Give a registry feature docs (`help` + `website` sidecar) or an `exempt` reason; `make docs-coverage`, `make docs-coverage-baseline`, many-to-one rule, sync-generated pages | `docs/how-to/add-docs-coverage-for-a-feature.md` |
| Roll back the `tstapler/go-git` fork (`replace` directive) to stock upstream | `docs/how-to/roll-back-go-git-fork.md` |
| `session/git` policy: complete git parity, fix the go-git fork instead of working around it, how to verify against the git CLI and ship a fork change | `session/git/AGENTS.md` |
| Unfinished-scanner caches: `/actuator/unfinished-scanner` counters, shadow verify, per-flag rollback | `docs/how-to/tune-unfinished-scanner-caches.md` |
| Start a git backend cohort shadow soak (`git_backend_cohorts`), read counters (`/actuator/git-backend`, `make git-soak-status`), flip criteria, revert | `docs/how-to/flip-git-backend-cohort.md` |
| Up Next PR tab, "Ask to fix" button, `STAPLER_SQUAD_PR_POLL_DEGRADED`, nudge/funnel log lines | `docs/how-to/use-up-next-pr-tabs-and-ask-to-fix.md` |
| Capture the terminal stream (raw output, drops, resizes) to diagnose garbled terminals — records secrets | `docs/how-to/capture-terminal-stream-tap.md` |
| Playwright Chromium install hangs during extraction | `docs/how-to/fix-playwright-chromium-install-stall.md` |
| Regenerate visual-regression snapshots in the CI image and update their baseline classes | `docs/how-to/update-visual-snapshots.md` |
| Add a custom UI theme (`~/.stapler-squad/themes/*.json`, `GET /api/themes`) | `docs/how-to/add-user-themes.md` |
| Attach images to a workflow run (Run dialog for `{{input}}` workflows, upload route, `attachment_paths` validation) | `docs/how-to/attach-images-to-workflow-runs.md` |
| Dispatch backlog work to Google Jules (prerequisites, badge states, escape hatch) | `docs/how-to/dispatch-work-to-google-jules.md` |
| Use inline notification actions (flags, Tier A/B, Undo, desktop-only, away-operator dependency) | `docs/how-to/use-inline-notification-actions.md` |
| Client network telemetry: `client_*` / `ws_unary_*` metrics, beacon path, label bounds, `ssq-client-network` dashboard | `docs/reference/client-network-telemetry.md` |
| Terminal input/output latency per stage, backend and listener: `/actuator/terminal-latency`, `terminal_latency.stage_duration`, echo p95 alert | `docs/reference/terminal-latency-telemetry.md` |
| Find where terminal input lag sits with the `ssq-terminal-experience` dashboard (echo split, capture decomposition, HOL per hop, drops) | `docs/how-to/find-terminal-input-lag.md` |
| Notification-actions metrics, queries, alerts, wake cost baseline (Task 5.1f) | `docs/reference/notification-actions-observability.md` |
| Why AskUserQuestion answers route hook_reply / live keystroke / stored (ADR-005) | `docs/explanation/askuserquestion-answer-routing.md` |
| Wake triggers, peer help, MCP session credential, wake limits | `docs/reference/wake-triggers-and-agent-messaging.md` |
| Verify the notification-actions rollout on an isolated instance, per flag | `docs/how-to/verify-notification-actions-rollout.md` |
| Flag-default flip PR checklist for the four notification-actions flags | `docs/how-to/flag-default-flip-pr-template.md` |
| Run the notification usability script (T1-T10) and read the soak metrics | `docs/how-to/run-notification-usability-script.md` |
| Flip workflow engine enforcement per caller class (soak criteria, ack file, replay, `transition_denied`, rollback) | `docs/how-to/flip-workflow-engine-enforcement.md` |
| Filesystem watchers: FSEvents-backed `internal/dirwatch`, `STAPLER_SQUAD_DIRWATCH=fsnotify` rollback, `fs.watches`/`fs.streams` gauges, stream cap, decision record | `docs/how-to/tune-fs-watchers.md` |
| Per-worker e2e backend server seam (deferred N-server design) | docs/explanation/e2e-per-worker-server-seam.md |
| Bazel build of record: build, test, add a dependency, regenerate BUILD files | `docs/how-to/build-with-bazel.md`, `bazel-stapler-squad` skill |
| Bazel shared caches, `user.bazelrc`, idle shutdown, orphan output-base timer | `docs/how-to/set-up-bazel-worktree-caches.md` |
| First Bazel build in a fresh worktree (cold time, queue, where state lands) | `docs/how-to/first-build-in-a-fresh-worktree.md` |
| Bazel error states and remedies (11 states, same text as the wrapper hints) | `docs/how-to/troubleshoot-bazel.md` |
| Protect the live service from a Bazel memory spike (owner-run) | `docs/how-to/protect-live-service-from-bazel.md` |
| Bazel configs, TagConfigs, make-to-bazel map, PermanentExceptions | `docs/reference/bazel-targets-and-configs.md` |
| Why Bazel (drivers, supersession of the ci-speed ADR) | `docs/explanation/why-bazel.md` |
| Phone keyboard input layer: seam contract, flags, `?mobile_input=0\|1`, input-site table, `cm.input`/`cm.ime_anomaly` metrics, `/actuator/terminal-input` (debug procedure in `docs/how-to/debug-phone-typing.md`) | `docs/reference/mobile-input-layer.md` |
| Session multi-PR model: SessionPR/PullRequestState/tombstone, ActivePR, legacy mirror, flags and scopes, RPCs, metrics | `docs/reference/session-pull-requests.md` |
| Roll out session multi-PR tracking: backup, first deploy with scopes off, enabling order, rollback | `docs/how-to/roll-out-session-multi-pr.md` |
| Dispatch sessions over MCP from an agent on the same machine and return a UI link (`STAPLER_SQUAD_PUBLIC_URL`, `ui_url`) | `docs/how-to/dispatch-sessions-over-mcp-and-return-ui-links.md` |
| Sign in to the UI through a trusted proxy with a one-time link (token mode, `require_local_auth`), sign-out scope, phone sign-in, `/auth/status` fields, real-proxy owner checklist | `docs/how-to/sign-in-through-a-trusted-proxy.md` |
| Roll out or roll back batched questions (`ask_owner`): flag stage order, prerequisites, what to watch | `docs/how-to/roll-out-ask-owner.md` |
| Roll out or roll back the dense review-queue layout (`review_queue_dense_layout`, viewport frame, what is and is not built) | `docs/how-to/roll-out-review-queue-dense-layout.md` |
