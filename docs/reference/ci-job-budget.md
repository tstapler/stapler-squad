# CI job budget

Every job in a triggered workflow is a check run, and a job skipped by `if:` still counts. GitHub-hosted runners cap concurrent jobs per plan (Free 20, Pro 40, Team 60; this account's tier is unconfirmed, see [Limits](#github-actions-limits-and-measured-usage) and `project_plans/e2e-test-parallelization/decisions/concurrency-ceiling-finding.md`), so the number of checks per PR run is the budget, not just runner minutes.

Count it from the YAML (no API, no run needed):

```bash
uv run --with pyyaml python tools/ci/count-pr-checks.py          # current workflows
uv run --with pyyaml python tools/ci/count-pr-checks.py <dir>    # any workflows dir, e.g. a `git archive` of an older ref
```

The script is an upper bound for jobs whose skip comes from `needs:` or a `detect-changes` output.

## Where each check runs

| Trigger | Workflow | Notes |
|---|---|---|
| Every PR | `bazel.yml` | Job `bazel`, split on a PR into two runners: `bazel` (affected build and test under `//server/...`) and `bazel-rest` (everything else, freshness gates, platform and weave-key checks, plus the otel overlay check when its inputs changed). `bazel` waits for `bazel-rest` and fails unless it passed, so the required check covers both; a `server` half with nothing selected stops before its cache wait. A push or dispatch stays one `bazel` job, because two writers on one remote-cache prefix would drop each other's manifest. Plus the `coverage` shards behind the `bazel-coverage` aggregator (delivery guards and git oracle run concurrently in one step, then scanner; scoped race with `server/mcp` in the same Bazel run; release smoke, this workflow's only PR build of the woven binary; jest). A shard with nothing affected stops before its cache restore. Both blocking unless `vars.BAZEL_ADVISORY == 'true'` |
| PR touching Go, web, proto, e2e or build paths (`bazel-e2e.yml` `paths:`) | `bazel-e2e.yml` | `binary` (the Bazel build of the uninstrumented `//:stapler-squad_plain`, on `ubuntu-latest` because the remote cache is keyed by the runner image), 1-4 `e2e shard N` jobs (by planned spec time, `tools/ci/gatescope shards`) and the `e2e` status that joins them (S9: blocking unless `vars.BAZEL_ADVISORY == 'true'`). Targeted specs plus a rotating fifth, `accessibility.spec.ts` on the Axe paths; see [The `e2e` job](#the-e2e-job-bazel-e2eyml). Path-filtered, so a docs-only PR gets no `e2e` status |
| Push to main (path-filtered); `workflow_call` from `nightly.yml`; manual | `e2e-full.yml` | The full e2e suite on the Bazel-built binary: `e2e-env`, `e2e-binary` (the same `bazel build --config=ci --stamp` as `bazel-e2e.yml`, revision guard included), 5 `e2e (full) shard N` jobs, the `e2e (full)` gate (merge, confirmation rerun, `scripts/e2e-baseline-compare.ts`), and `e2e secondary browsers` when `secondary-browsers` is set (nightly). Never on a PR |
| PR not touching docs, `project_plans/`, `website/`, `web-app/` or `tests/e2e/` | `bazel-autofix.yml` | `paths-ignore` (S6). Never a gating check: the `bazel` job's freshness steps are the backstop for an input not listed |
| Every PR | `backlog-scaffolding-guard.yml` | One always-run job, `pr-guards`, no `paths:` filter (it replaced `pr-diff-guards`, `promo-guards` and `bazel.yml`'s `bazel-guards`). API-only diff checks (backlog scaffolding, generated protos), then the promo guards (depth-2 checkout, prebuilt `promoguard`, banned-term scan, binary-media guard with the `allow-media` label override, docs coverage; every gate input read from the base blob), then the Bazel repo guards (guard scripts, graph analysis when the `bazel` job does not do it, skill/docs/reviewability, Gazelle-directive and PR-title checks, `services-cap` pin). The workflow also fires on `labeled`/`unlabeled` (the job runs only for `allow-media`) and on `edited`, so a fixed PR title re-runs the check. The dependency-change note is a job-summary annotation, not a PR comment, so permissions stay read-only |
| PR touching Go/web/proto/registry/web-build paths or any workflow | `lint.yml` | three jobs, `gates (golangci-lint)` (the full pass then the complexity gate, on a PR over the changed packages and their importers), `gates` (the Go and repo gates) and `gates (web)` (the web gates in background steps, plus advisory kibitzer on the changed lines); `tools/ci/gatescope` decides what a diff touches: Go, web, ShellCheck, buf breaking, `make vet-tags` for opt-in build tags, `make test-ssqstock` (pack-move packages on stock go-git, fork `replace` dropped), the `tools/ci/workflowguards` guards (blobless checkouts, `CI-BUDGET-EXCEEDED` markers, no direct `buf breaking`), the `services-cap` CI wiring pin, which `pr-guards` also runs, the Jest suites `//web-app:jest` ignores, and the web build checks (smoke, size and growth, Storybook, `TestBuiltAssets`, lockfile, dependency screen), `tools/ci-gates` tests and registry drift (moved here from the retired `build.yml` `web-checks` and `test-affected`). On push to main it also uploads the `web-build-bun-stats` baseline artifact the PR growth gate downloads, and the `docs-coverage-trend` row |
| PR touching `.goreleaser.yaml`, `Formula/**`, `tools/bzl/checkformula/**`, `go.mod`, `go.sum` or the release scripts; push to main; weekly cron (`41 5 * * 1`); manual | `goreleaser-check.yml` | config check + CGO_ENABLED=0 build smoke in one job. Plain `.go` PRs no longer run it (S6): `bazel-coverage`'s release smoke builds the pure-Go (Linux) otelc-woven binary and runs `version`, `list` and the `--mcp` handshake; the push run and the weekly cron catch a release-build regression after merge |
| PR labelled `run-ux-analysis`; nightly (`53 6 * * *`); push to main touching the web build paths; manual | `ux-analysis.yml` | Lighthouse and the Claude screenshot analysis (S9, ACCEPTED coverage change); the Axe step still runs here, but per-PR Axe is `accessibility.spec.ts` inside `e2e`. Non-PR runs write a job summary, only the labelled PR run comments. A label other than `run-ux-analysis` starts the workflow and skips the job |
| PR labelled `run-benchmarks` | `benchmark.yml` | also runs on every push to main; a failing main run opens an issue |
| PR labelled `record-video` | `e2e-video.yml` | non-gating feature videos |
| Push to main | `bazel.yml` (extra steps) | `bazel` runs `//...` and cross-compiles Windows; the `race` coverage shard also runs the full `-race` Go suite (`Full race suite (main)`); the `guards` shard also runs the native tymux fidelity corpus and PTY-triple stress against Bazel-generated code. These steps are push-only, so they add no PR check |
| PR touching `website/**`, `tests/e2e/website-demos/**`, `tests/demo/**` or docs sources | `website-ci.yml` | `website unit`, `website build` (server binary from the PR, the `dashboard-lifecycle` clip, `TOURS_MEDIA_MODE=smoke` site), three browser jobs on the built site (Lighthouse desktop, Lighthouse mobile, a11y and UX tests) and the `checks` status that joins them |
| Push to main touching website or promo paths; weekly cron; manual | `deploy-website.yml` | `decide`, `binary`, `record` (matrix: 2 shards, one check each), `build`, `mediafresh`, `termcheck-dist`, `deploy`, `publish-lkg`, `notify`. Never a PR check. A content-only push skips `binary` and `record` and ships the `promo-media-lkg` artifact |
| Nightly (`43 6 * * *`) / manual | `nightly.yml` | `e2e-full-chromium` (calls `e2e-full.yml` with `secondary-browsers: true`: the whole suite, comparator and confirm-rerun, concurrency group `e2e-full-nightly`, never cancelled), and `integration`, an advisory Bazel `--config=integration` run of every Go test |
| Nightly / manual | `css-differential.yml`, release workflows | `demo-publish.yml` is retired (its `demo-gifs-latest` release is no longer written) |

**Branch protection (S9).** Per the owner on 2026-12-16 the required checks are `bazel`, `bazel-coverage` and `pr-guards`: the three workflows with no `paths:` filter. Do not add `e2e` or `gates`. Both workflows are path-filtered, so a docs-only PR gets no status for them and GitHub would wait for a check that never reports. They still gate in practice: merge only when `gh pr checks` is green. Re-verify with `gh api repos/tstapler/stapler-squad/branches/main/protection` before relying on this.

**Rollback.** `gh variable set BAZEL_ADVISORY --body true --repo tstapler/stapler-squad` makes `bazel`, `bazel-coverage` and `e2e` advisory (re-run the PR; the expression is read per run). `ux-analysis.yml`, `goreleaser-check.yml` and the widened `AXE_PATHS` are restored by reverting their hunks. The legacy make/buf/go workflows (`build.yml`, `main-ci.yml`, `mcp-integration.yml`, `fallback-canary.yml`), `tools/ci/legacy-ci`, `tools/ci/testshards` and `tools/ci/compare-affected` were deleted at S10; restoring them means reverting that commit (see the ledger below).

### S9 check counts (`tools/ci/count-pr-checks.py`)

| | Code PR touching every filtered path | Docs-only PR |
|---|---|---|
| Before S9 | 26 | 3 |
| After S9 | 13 | 3 |

The plan predicted 12 and 2: the script counts `bazel-coverage` (added at S4b) as a second check in `bazel.yml`, so both figures are one higher than the plan's. The 13 are `bazel` 2, `pr-guards`, `autofix`, `e2e`, `gates`, `goreleaser`, `ghostty-wasm`, `css-differential`, `website-ci` and 3 `bazel-cache-proxy-trial`. A typical Go PR runs 6 (`bazel`, `bazel-coverage`, `pr-guards`, `autofix`, `gates`, `e2e`), plus `goreleaser` when `go.mod` or release config changes. Skipped and path-filtered workflows give no status, so the counts are an upper bound for any one PR.

**What left the PR path, and where it went.** `build.yml`'s PR jobs: `detect-changes`/`prepare`/`e2e-env`/binary/5 shards/`e2e (Bun build)` are replaced by `e2e`; `web-checks` by `gates`; `test-shard`/`test-affected` by `bazel`, `bazel-coverage` and the `gates` registry steps; `go-guards` by `bazel-coverage`, except the PTY stress, which now runs on push and nightly. ACCEPTED trades: Lighthouse and the Claude screenshot analysis are label/nightly/push only; PTY stress is push and nightly; a PR runs its targeted specs plus one fifth of the suite (`PR number % 5 + 1`), so a regression in the other four fifths shows on a later PR, a main push or the nightly. Test failures were already report-only on the old PR shards; `e2e` is stricter (an unexpected failure after retries fails it). Also accepted, found in review: the tymux fidelity oracle and pinned tmux 3.8 no longer run on PRs (the fidelity golden test skips without `FIDELITY_REQUIRE_ORACLE=1`; it still runs on push); PR `-race` is limited to `//server/...` and `//session/...` (the rest races on main); `test-affected`'s advisory registry test-ID coverage report and incremental coverage report were dropped. Not covered: spec-level escapes are not attributed (no escape detector exists yet).

Since 2026-12-24 (e2e shards; lint and website CI in parallel jobs) a code PR touching every filtered path has at most 29 checks, up from 20 (the script prints 26 because it counts the dynamic e2e matrix once), and a docs-only PR 7, down from 9. A typical Go PR peaks at about 14 concurrent jobs, within the 20-job rule below. The `bazel-rest` half (2026-12-25) adds one check and one concurrent job to every PR; `count-pr-checks.py` counts its `fromJSON` matrix once.

### S10: the legacy make/buf/go workflows are deleted (coverage ledger)

Deleted: `build.yml`, `main-ci.yml`, `mcp-integration.yml`, `fallback-canary.yml`, `.github/scripts/mcp-suite.sh`, `.github/actions/fetch-tymuxd`, `tools/ci/legacy-ci`, `tools/ci/testshards` (its two generic workflow guards live on as `tools/ci/workflowguards`), `tools/ci/compare-affected`. Kept because other workflows still use them: `_prepare.yml` (`e2e-video.yml`), `.github/actions/prepare` (`ux-analysis`, `website-ci`, `deploy-website`, `release*`) and `prepare-stub` (`lint.yml`, `goreleaser-check.yml`). Per-PR check counts (`tools/ci/count-pr-checks.py`, measured on `origin/main` and on this tree): 16 on a code PR touching every filtered path and 6 on a docs-only PR, both unchanged.

| Retired job | What it checked | Where it runs now (PR / main) |
|---|---|---|
| `build.yml` `detect-changes`, `prepare` | PR relevance gate; `buf generate`, `ent generate`, web build | Not needed: Bazel builds from a clean checkout with no generated code |
| `web-checks` | `make web-build` smoke, Storybook, minified size and budget, growth vs main, `TestBuiltAssets`, frozen install, lockfile stability, dependency screen | `lint.yml` `gates (web)`, same steps, PR and push. The growth baseline artifact `web-build-bun-stats` is now uploaded by `lint.yml` on push (the PR download reads `lint.yml` runs). Dropped (report only): the build-stats step summary and the unminified `stats.json` upload |
| `e2e-env`, `e2e-binary-bun`, `e2e-bun-shard`, `e2e-bun` | Full 5-shard suite, comparator, confirmation rerun, PTY-heavy stress pass | `e2e-full.yml` (push to main, nightly): binary from the Bazel build, otherwise the same jobs. PR: `bazel-e2e.yml` `e2e` |
| `test-shard`, `test-affected` (tests) | Affected-package `-race -short` Go tests, coverage artifacts | PR: `bazel` (affected targets) and `bazel-coverage` `race` (server/ and session/ raced). Main: `bazel` `//...` and `Full race suite (main)` in the `race` shard. Dropped (advisory): the incremental coverage report |
| `test-affected` (gates) | CI comment-gate unit tests, registry drift, new-RPC test check, typed catalog, docs coverage and trend row, registry test-ID report, feature E2E coverage report | `lint.yml` `gates` (comment-gate tests, registry, new-RPC) and `gates (web)` (catalog); docs coverage in `pr-guards` (PR) and `lint.yml` (push, with the `docs-coverage-trend` artifact). Dropped: the advisory registry test-ID report and the feature E2E coverage report with its PR comment (that comment already left the PR path at S9) |
| `go-guards` | sinkguard delivery guards, git oracle, scanner tests, native build and `version`, PTY-triple race stress | `bazel-coverage` `guards` shard: delivery guards, git oracle, scanner tests, release-shaped smoke (Bazel-built binary: `version`, `list`, `--mcp`). PTY stress: push-only step of the same shard (native `go test -race -c` against Bazel-generated code, tmux from `.github/actions/build-tmux`) |
| `main-ci.yml` `test-tmux`, `test-rest` | Full `-race` suite with pinned tmux 3.8 and the xterm.js oracle | `Full race suite (main)` (Bazel `--config=race`, every `go_test`, no `-short`). ACCEPTED GAP: the pinned tmux 3.8 and socat are not passed to these tests (only the fidelity and PTY steps build them), so tmux- and socat-dependent tests use the runner's tmux or skip, plus the push-only tymux fidelity corpus and first-paint e2e step with `FIDELITY_REQUIRE_ORACLE=1` (the oracle's `node_modules` are not in the Bazel sandbox, so it runs natively like the PTY stress) |
| `main-ci.yml` `test` (global 60% coverage gate) | `go-test-coverage` threshold over `server`, `session`, `config` | ACCEPTED GAP: no Bazel coverage gate exists yet. `make test-coverage` stays for local use |
| `main-ci.yml` `build` (5-platform matrix) | Cross-compile linux amd64/arm64, darwin amd64/arm64, windows amd64 | `bazel` on main builds linux amd64 and windows amd64/arm64 (and the PE header test). `bazel-macos.yml` builds darwin arm64 and amd64 but only on macOS-specific paths, non-blocking, and has never run. ACCEPTED GAP: linux/arm64 and a Go-change-triggered darwin build (no Bazel platform for either) |
| `mcp-integration.yml` | `server/mcp` (`-race`) and `server/services` integration suites | `bazel-coverage` `race` shard (`server/mcp` raced; on push by `Full race suite (main)`) and `//tests/mcphandshake:mcphandshake_test` in the `bazel` job. The services integration step was removed (2026-12-24): no file under `server/services` has an `integration` build tag, so it reran ordinary unit tests |
| `fallback-canary.yml` | Weekly `make ready` and `make build` plus e2e shard 1 without Bazel; `pass-set-equality` | Retired by owner decision: the make fallback is no longer proven in CI (ACCEPTED). The Makefile and the native `go build`/`go test` loop stay for local development |
| `nightly.yml` `integration-coverage` | `go test -race -tags integration ./...` with a coverage profile (advisory) | `nightly.yml` `integration`: Bazel `--config=integration` over every `go_test` (advisory, no `-race`). ACCEPTED GAP: no coverage profile artifact, and tymuxd-backed `-tags integration` tests (`session/tymux`) skip because no `TYMUXD_BIN`, tmux or socat is provided |
| `nightly.yml` `e2e-secondary-browsers` | Firefox and WebKit projects (advisory) | `e2e-full.yml` `e2e secondary browsers`, against the Bazel-built binary (now with the seed tools set) |

Still make/native-go in CI, outside this change: `lint.yml` (lint, vet, codegen-dependent gates), `goreleaser-check.yml`, `release*.yml`, `deploy-website.yml`, `ux-analysis.yml`, `e2e-video.yml` and `benchmark.yml` build with `make` or `buf`/`go`. The three native steps in `bazel.yml` (fidelity, PTY stress, and the existing delivery-guard and scanner steps) run `go test` against Bazel-generated code because they need the `go` tool, tmux or node modules that the sandbox lacks.

## Adding a job without blowing the budget

1. **Prefer a step over a job.** A new gate that needs the same checkout, Go setup, and generated code as an existing job is a step in that job (`go-guards`, `web-checks`, `lint`). Give later steps `if: ${{ !cancelled() }}` so one failure does not hide the rest.
2. **Keep it off PRs if it is not gating.** Benchmarks, video capture, and Lighthouse-style advisory runs belong on main, nightly, or behind a label (`pull_request: types: [labeled]` plus a job `if:` on `github.event.label.name`). If a main-only job protects a real regression class, add an alert (see `alert-on-main-failure` in `benchmark.yml`).
3. **Use a workflow-level `paths:` / `paths-ignore:` filter, not a job `if:`.** A filtered-out workflow creates no checks; an `if:`-skipped job creates a skipped one. Do not filter out `docs/registry/**`: `test-affected` diffs it.
4. **Put main-only work in a push-only step or its own push-only workflow** (`e2e-full.yml`, the `bazel.yml` coverage shards), not behind `if: github.event_name != 'pull_request'` on a job in a PR workflow: a skipped job is still a check.
5. **Do not use a matrix for fan-out you do not need.** A matrix leg is a check. Cross-compile and OS/arch matrices run on main only.
6. **Add `concurrency` with `cancel-in-progress: ${{ github.ref != 'refs/heads/main' }}`** so a superseded PR run frees its jobs.
7. Re-run `tools/ci/count-pr-checks.py` and put the before/after in the PR description.

**promo-guards, now steps of `pr-guards` (promo-materials-refresh Tasks 1.1.4b0, 1.1.4b, 2.1.1b).** One job was added to the always-run guard workflow rather than steps in `guard`: `guard`'s old baseline comment (avg 4m, max 10.1m; the median measured later is about 4 s) put it at the 5-minute budget before a checkout, Go setup and build are added, so the plan's hard gate selects a separate job (numbers: `project_plans/promo-materials-refresh/implementation/spike-notes.md`). Measured with `uv run --with pyyaml python tools/ci/count-pr-checks.py` on the merged tree: 30 checks on a code PR touching every filtered path and 4 on a docs-only PR before, 31 and 5 after. The job always reports; its first step exits early (skipping the rest) only for an empty diff. Docs coverage runs here on PRs (it was a `build.yml` `test-affected` step, which made every `web-app/public/docs/**` PR run the full `build.yml`); `build.yml`'s `detect-changes` is back to `main`'s path list and the step there runs on `push` only. `pr-guards` is a required status check on `main` (see Branch protection above); code-owner review is still not required (ADR-003).

For the promo-materials-refresh workflow change (Story 2.4.1) the PR-side count is unchanged by design: `website-ci.yml` stays one job and `demo-publish.yml` never ran on PRs. The new jobs live in `deploy-website.yml`, which has no `pull_request` trigger. Measured with `tools/ci/count-pr-checks.py`: 20 checks on a code PR touching every filtered path and 1 on a docs-only PR, before (spike notes) and after (figures predate the `origin/main` merge, which added the Bazel workflows; the current counts are in the `promo-guards` paragraph above). Put the numbers in the PR description; the matrix is 2 shards on `push` to main until the Task 0.1.1b measurement shows headroom for 4.

**Ghostty double-send e2e on dependency changes (mobile-input-layer Task 5.1.1d).** `tests/e2e/mobile-input-layer.spec.ts` runs for both renderers inside the existing `e2e-bun-shard` jobs, and `detect-changes` already marks a PR touching `web-app/package.json`, `web-app/bun.lock` or `web-app/src/**` as relevant, so a ghostty-web bump runs it with no new job or check. Nothing here is a required status check (see above); the PR-time e2e check is the `e2e` job (see the branch-protection note above), and the full-suite aggregate is `e2e-bun` in `build.yml` on push and nightly.

The e2e shard count is a separate knob (`E2E_SHARD_TOTAL` in `e2e-full.yml`) and is the largest remaining contributor.

Within a shard, spec files are assigned by recorded duration (`tests/e2e/shard-timings.json`, `tests/e2e/scripts/shard-assign.ts`) rather than Playwright's count-based `--shard`, which once left one shard at 36 min next to others at 16. Refresh the file from the `e2e-shard-timings` artifact the `e2e (Bun build)` job uploads, taken from a full uncut run (a cut-off shard has no durations for the specs it never reached). Each shard also stops itself with `--global-timeout` inside `E2E_SHARD_BUDGET_S` (default 38 min), so an overrunning shard still writes its reports instead of being killed with none. It still fails loudly (`assert-e2e-report.mjs` names the global-timeout cut-off), and the confirmation rerun does not run for a failed shard. A missing or unusable shard plan also fails the shard; there is no count-based fallback, because mixing schemes across shards would lose and duplicate tests.

### Affected-spec selection (PRs only)

The old `build.yml` PR path ran `tests/e2e/scripts/select-specs.ts` in its `e2e-env` job. That workflow is gone; `bazel-e2e.yml` calls `select-specs.ts` directly, and `e2e-full.yml` always runs the full suite (main pushes and `workflow_dispatch` never selected). The rules and their unit tests are in `select-specs.ts` and `tests/e2e/baseline/select-specs.test.ts`; replay them against recent PRs with `cd tests/e2e && bun scripts/replay-selection.ts --prs 60`.

### S4a measurements for the `bazel` job (2026-12-11 to 2026-12-13)

Source: the `bazel` job of every completed `bazel.yml` run since 2026-12-11 07:00 UTC, read with `gh api repos/tstapler/stapler-squad/actions/runs/<id>/jobs` and the job logs (38 PR runs and 16 push runs with the advisory steps present; cancelled and `action_required` runs excluded). Warm means the Bazel disk cache restored; the cache fix in #2027 made that the normal case for PRs from 2026-12-11 19:50.

| Measure | Value |
|---|---|
| PR job wall time, green runs, warm (9 runs) | p50 22.8 min, p95 28.7 |
| PR job wall time, green runs, cold (27 runs) | p50 43.3 min, p95 49.8, max 52.5 |
| Push job wall time, green runs (14) | p50 47.5 min, p95 68.1, max 68.6 (includes the 11-17 min Windows cross-compile, push only) |
| "Build and test the full graph", PR runs where it passed (23) | p50 19.2 min, p95 29.6; warm 9.5, cold 25.0 |

Advisory steps, PR runs where the full graph passed (23 runs, all 23 green for every step):

| Step | p50 min | p95 min | Evidence it is not vacuous |
|---|---|---|---|
| Delivery guards | 3.9 | 4.8 | runs `make test-delivery-guards-run` |
| Git oracle | 1.5 | 2.3 | `bazel test` of the oracle targets |
| MCP integration | 5.5 | 8.1 | `--- PASS: TestMCPHandshakeSubprocess (38.06s)` in run 48861667523; Bazel part `Executed 3 out of 3 tests` |
| Release-shaped smoke | 0.2 | 0.4 | `version` and `list` |
| Scanner tests | 0.0 | 0.0 | `ok .../tools/scanner/backend` |
| Race on affected targets | 0.0 | 0.3 | **see below** |

**The race step is effectively unmeasured.** Of those 23 PR runs it skipped 19 because the selection was `//...` (change affects every target), found nothing affected in 3, and raced in 1 (run 49066380681, 5 targets, 7 min). That run FAILED with every test passing: `//macos:infoplist_test` is platform-incompatible, so `bazel test` ends with `ERROR: command succeeded, but not all targets were analyzed`. Before S4b the step needs `--skip_incompatible_explicit_targets` (or the query must drop non-Linux targets), and the 19 `//...` skips mean the sample is mostly CI-config PRs, not representative of Go changes. One real run is not enough to promote it.

Failures of the job's blocking part (13 of 38 PR runs failed, 12 at "Build and test the full graph", 1 at the freshness gates; 11 of 23 PR runs failed since S3 merged on 2026-12-12 17:49). Causes read from the logs, not yet classified as real versus flaky:
- Real, caught by Bazel: compile failures (`FAILED TO BUILD` on 49006696782, 49018851090, 49046153866, 49051486608), a deterministic `//session/domain/movespec:movespec_test` failure across 6 runs on the `sdd/session-move` branches, `//tools/bzl/scoping:scoping_test` on #2039 (a data dependency, fixed).
- The four single failures first listed as flake candidates, classified from the job logs (the failing test, its message and how often it appears across the 56 logs):
  - `//server/services:services_test` shard 4 (49008025672): **real PR failure, not a flake.** `config_surface_proof_test.go:485`: `ConfigSurface flag:ssh_command_remotes has no ConfigSurfaceProof` (and `ssh_config_remotes`). The PR added flags without proofs.
  - `//session/sshtransport:sshtransport_test` (49025831857, main push): **flake, root cause confirmed in the source, fixed in #2044.** `NewSession() over custom conn: ssh: rejected: unknown channel type`. The test sshd's handler maps were filled only inside `gliderssh.Server.Serve`, which runs in a goroutine, while `HandleConn` was called directly. One occurrence in 56 logs; the race did not reproduce in 400 local runs.
  - `//server/services/contentsearch:contentsearch_test` (49066251212): **flake, root cause verified from the job log, fix in #2045.** It ran 49-86 s in the other runs and hit the 300 s limit once. The heap test itself had finished its checkpoints; its stack was in `t.TempDir` cleanup (`os.RemoveAll`) while the package builds about 7 trees of 70,000 files and removes them serially (`TestGenFixtureTree` took 185 s on that run). #2045 shares one tree per shape (7 builds down to 4; 12.4 s to 4.7 s per run locally). Not run under CPU contention or under Bazel.
  - `//web-app:jest` shard 2 (49014408110): **flake, root cause inferred (not reproduced), fix in #2047.** `BoardPage.stuckItems` expected 7 cards and found 10; the test rendered twice without unmounting the first tree, so a late re-render of the first tree adds its 5 cards to the second's 5. #2047 unmounts it and asserts exactly 5 (mutation-checked). The test file and the branch's web-app tree were unchanged and it passed in about 55 other runs.
- Also deterministic, same run as the jest failure: `//server/services/remote:remote_test` (`TestMcpToolRegistry_should_HaveNoRemoteCreationTool_When_Listed`), a real failure on `sdd/remote-command-transport-3-runtime`.
- Not verified: whether the legacy jobs failed on the same commits. With the fixes in #2044, #2045 and #2047 unmerged, the gate's "0 infra-free flakes" cannot be claimed until both land and a run window passes without a repeat.

What this supports for S4b: delivery guards, git oracle, MCP integration (with the handshake line), release smoke and scanner tests each passed in all 23 eligible PR runs, p95 under 9 min, so promoting them is supported by the data, subject to the two open flake fixes above. Race should stay advisory until the incompatible-target fix (#2043) lands and several runs have actually raced. Job `timeout-minutes` is 180; p95 push wall time is 68 min, so the plan's 75 min cap leaves little headroom on cold pushes.

### Bazel PR job: affected-only tests and a parallel advisory job (`bazel.yml`)

On a PR the `bazel` job runs the `select` step (`tools/ci/affected-targets`, base = PR base sha) and then `bazel test --target_pattern_file=affected-builds.txt`: every test among the reverse deps of the diff plus the non-test rules (binaries, bundles) that depend on it, so `--build_tests_only` is deliberately not used. A global input (`tools/bzl/global-inputs.txt`: MODULE and lockfile, `.bazelrc*`, `tools/bzl/**`, `go.mod`, `proto/**`, and `.github/workflows/bazel.yml` itself; the other `bazel-*.yml` workflows are not global), a selector error, a push, a dispatch or a schedule runs `//...`; a diff that touches nothing Bazel builds skips the step with a notice. A changed BUILD file or a `.bzl` outside `tools/bzl/` selects only the rules whose `bazel query --output=build` text differs between the merge base and HEAD (`tools/ci/affected-targets/definitions.go`); a toolchain, platform or constraint kind, a `.bzl` that is a repository rule or module extension, a statement `--output=build` does not print (`exports_files`, `package`), or any query error selects `//...`. The graph-wide analysis (`bazel build --nobuild //...`) is `tools/bzl/check-platform-targets.sh` in the `bazel` job; `pr-guards` runs its own only when that job skips its build (plans, website or root `*.md` only) or `BAZEL_ADVISORY` is true (`tools/ci/workflowguards` keeps the two scope rules identical).

The coverage steps (delivery guards, git oracle, affected race, MCP integration, scanner, release smoke) moved to the parallel `bazel-coverage` job (one more check per PR; named `bazel-advisory` and non-blocking until S4b, now `bazel-coverage` and blocking, see below). It restores the disk cache but never saves it (only `bazel` on main saves; a second saver would not fit the 10 GB repo quota), and on a PR skips each step the selection does not touch (`mcp`, `guards`, `oracle`, `smoke`, `scanner` gates; an empty output means run).

Selector fixes found by replaying 28 merged PRs (#1996-#2052; `git diff --name-status -M <merge>^1 <merge>` against the current graph): paths under `.bazelignore` (`project_plans/`) no longer widen to `//...`; files that also feed a non-Bazel job (`.github/**`, `docs/registry/**`, `tests/e2e/**`, testdata) now also seed Bazel reverse deps because Bazel tests read them (`wfcachecheck`, `legacy-ci`, `testshards`, docscoverage, jest); `tools/bzl/**` Go sources, `BUILD.bazel` and the scoping budget files no longer force `//...`; a changed `BUILD.bazel` selects its package (rules have no edge to their BUILD file).

Selection sizes (tests / buildable rules; `//...` = widened): 4 of 28 PRs still widen (#2003 and #2049 touch proto, #2005 the root BUILD.bazel, #2006 go.mod); the other 24 select 0 to 269 tests. Examples: web-only #2052 10/18, Go leaf #2045 9/11, #2044 3/4, #2046 24/54, widely used `github` package #2013 159/434, workflow-only #2043 3/4, #1999 (dependabot workflow) 0/0, #2032 (plans plus one tools/bzl list) 4/6. Before the fixes 14 of 28 widened to `//...`. No changed `*_test.go` or web test in the 28 PRs went unselected.

Measured (PR runs, warm disk cache): before, job p50 22.8 min (`Build and test` 4.5-11.4 min plus advisory 9-27 min serial; on 12 recent PR runs delivery guards 190-300 s, MCP 63-334 s, affected race 460-1244 s on the PRs where it ran). Run on this change (a global-input diff, so it ran `//...`): `bazel` 12.1 min, `bazel-advisory` 16.1 min in parallel. Restoring the 13 GB (6.7 GB compressed) disk cache costs 130-320 s per job; shrinking it was not attempted because the hit-rate cost is unmeasured.

### S4b: `bazel-coverage` is blocking (2026-12-15)

`bazel-advisory` became `bazel-coverage`. The job and its steps no longer carry `continue-on-error: true`; the job uses the same lever as `bazel` (`continue-on-error: ${{ vars.BAZEL_ADVISORY == 'true' }}`), so a failed step turns the PR red. The check count is unchanged (`tools/ci/count-pr-checks.py`: 31 code PR, unchanged; docs-only reads 4 both before and after, the plan's 5 predates an earlier merged change). A step skipped because the selection does not touch it stays green. The `Coverage results` step only summarises; the failed step itself fails the job (later steps still run, `!cancelled()`).

Source: every `bazel.yml` run created since 2026-12-14T19:00Z with a `bazel-advisory` job (36 jobs: 25 pull_request, 10 push, 1 workflow_dispatch; 9 cancelled by concurrency or superseded, 27 completed). Step results were read from the job logs' `advisory: gen=... race=...` line, not from the jobs API: the API reports a `continue-on-error` failure as `success`, so API-only counts show zero failures wrongly.

| Step | Ran (of 27) | Failed | Duration p50 / max (min) | Decision |
|---|---|---|---|---|
| Generate code for the native tests | 27 | 0 | 1.1 / 2.9 | blocking |
| Delivery guards | 26 | 0 | 4.0 / 5.4 | blocking |
| Git oracle | 19 | 0 | 1.8 / 2.5 | blocking |
| Race on affected targets (PR only) | 16 | 3 | 13.2 / 25.0 (11 runs that raced: p50 18.1) | blocking, scoped to `//server/...` and `//session/...` on PRs |
| MCP integration | 26 | 0 | 6.7 / 9.6 | blocking |
| Scanner tests | 16 | 0 | under 0.1 | blocking |
| Release-shaped smoke | 26 | 0 | 6.2 / 8.9 | blocking |

Race failures (all 2026-12-15, before the 8 consecutive passes that follow): run 49616818443 `//session/cmdtransport:cmdtransport_test` failed (a real test failure on that PR's branch); run 49636945052 `//server:server_test` hit the 300 s Bazel test timeout under `-race`; run 49622503251 raced 245 targets and hit the 25 min budget. Race therefore did not meet the zero-failure threshold as stated, so it is promoted only with a scope cut: on a PR it races only `go_test` targets under `//server/...` (including `server/mcp`; there is no top-level `mcp/` directory) and `//session/...`. The full `-race -short` suite keeps running on push to main in `build.yml`. Accepted coverage change: a PR touching only other packages (for example `github/`, `config/`, `pkg/`) is no longer raced before merge, only after. The `server_test` timeout under race is the remaining unquantified flake risk; if it recurs, set `BAZEL_ADVISORY=true` and fix it rather than re-excusing it.

**Race root causes and fixes.** (1) `//server:server_test` ran 123-289 s under `-race` on the PR runs that raced it (the 300 s default timeout hit once, at 301 s; 27-57 s without race), so it now has `size = "large"` and 2 shards via the `go_test.bzl` table; locally 6 sharded race runs passed in 54-78 s each. (2) The 245-target run came from a selection before the `//server/...` and `//session/...` scope cut; even scoped, 280 `go_test` targets exist there, and the measured wall time is about 12 min plus 3.7 s per target (a two-point fit: 127 targets 19.9 min, 168 targets 22.4 min), so the step now skips with a notice above 130 targets (full `-race` runs on main), the same way it skips a `//...` selection. (3) `cmdtransport_test` assumed `/bin/sh` resolves to itself; it is a symlink to dash on the runner. Fixed in 498cc39a1, not a data race. Recent PR race step wall times (14 raced runs): p50 about 10 min, max 22.4 min, against the 25 min inner and 27 min step budgets.

Job wall time, successful runs: PR n=16 p50 34.0, p95 50.1, max 51.0 min; all events n=27 p50 27.8, p95 50.1. `timeout-minutes` is 75 (p95 x 1.5, the plan default); the per-step budgets and `CI-BUDGET-EXCEEDED` wrappers are unchanged.

Run ids. pull_request: 49682995331 49682986131 49682980348 49678653772 49678160981 49677464964 49677052090 49675901690 49671724479 49667144434 49663212410 49662302431 49658951427 49658071080 49636945052 49636910849 49632355234 49631459316 49622503251 49616818443 49515366000 49514576390 49471539760 49386477903 49367776406. push: 49684326876 49681394248 49640116121 49628891186 49592697562 49403055943 49386436096 49371737328 49371054773 49370981200. workflow_dispatch: 49622924038. Only the 27 successful jobs have step data; the rest were cancelled.

Owner sign-off needed: race missed the plan's zero-failure threshold (3 of 16) and is promoted with the scope cut above instead of demoted to push-only. Rollback: `gh variable set BAZEL_ADVISORY --body true --repo tstapler/stapler-squad` (re-run the PR) makes the whole `bazel-coverage` job non-blocking along with `bazel`; for one step only, re-add `continue-on-error: true` to that step in `bazel.yml`.

### The `e2e` job (`bazel-e2e.yml`)

Since 2026-12-24 the specs run on up to 4 shards (`run-ci-shard.sh N <total>`, selected terminal-stress specs split across them too) and the server is the uninstrumented `//:stapler-squad_plain`, because the otelc weave was most of the binary build. PRs still exercise the woven `//:stapler-squad` in `bazel.yml`'s release-shaped smoke (`coverage (smoke)`: `version`, `list`, `--mcp`), but no longer through the UI; `e2e-full.yml` (push to main, nightly) is unchanged and runs the woven binary.

The job that runs Playwright (on `ubuntu-24.04`) against the binary built by the `binary` job on `ubuntu-latest`: the remote cache the `bazel` job fills is keyed by the runner image, and a 24.04 build hit about 1-10% of its ~3250 actions against about 92% on `ubuntu-latest` (cutover stages S8a, S9). The shards run no apt step: tmux, git, unzip and Chromium's libraries are on the runner image (so no `--with-deps`, and none of its CJK/Thai fonts, unlike the Playwright container `e2e-full.yml` uses). The browser cache (`playwright-Linux-X64-<version>`, about 270 MB) is written on main by `e2e-full.yml`'s `playwright-cache-seed`. It is blocking unless `vars.BAZEL_ADVISORY == 'true'`; the full suite is `e2e-full.yml` on push to main and in `nightly.yml`. It fails when a non-`none` selection is empty. It runs what `select-specs.ts` targets, plus the smoke specs, a fifth of the suite chosen by PR number, and `accessibility.spec.ts` when the UI changed (`tests/e2e/scripts/plan-pr-e2e.ts`). The workflow is path-filtered, so a docs-only PR gets no `e2e` status at all. That is deliberate: do not make it a required check.

### S8b: the main `e2e (Bun build)` verdict (2026-12-16; the job is now `e2e (full)` in `e2e-full.yml`)

Gate: three consecutive green `build.yml` push runs on main in which the `e2e (Bun build)` job ran every shard and the baseline comparator: [49696603806](https://github.com/tstapler/stapler-squad/actions/runs/49696603806), [49705277219](https://github.com/tstapler/stapler-squad/actions/runs/49705277219), [49722186472](https://github.com/tstapler/stapler-squad/actions/runs/49722186472). Each ran 5 shards (12 to 21 min wall each, against the 38 min `E2E_SHARD_BUDGET_S`), then the comparator (JSON `exitCode: 0`, no `fail` finding, at most 3 `warn`). The confirmation rerun absorbed 4, 8 and 6 tests that failed once under load and passed in isolation; none confirmed. Over the 30 completed push runs from 49035881386 through 49722186472: 11 success, 15 comparator failures (all on or before 2026-12-16 01:51 UTC, none since), 4 cancelled (3 with no failed job, 1 runner `Initialize containers` failure). No run failed on a shard or a test outside the comparator.

Baselines: `bun-expected-diff.json` has 0 entries (it may only shrink). `next-e2e-baseline.json` held 2691 rows; the three runs agreed on 174 stale ones, removed here: 112 `fail` rows that pass on Bun in all three runs, and 62 rows whose spec file or test title no longer exists. Another 16 rows reported as missing stay because their title leaf is still in the spec file, and 2 `fail` rows did not pass in all three runs. Removing a `fail` row means PR runs (which skip `fail` rows) now run those tests. Replaying run 49722186472's report against the new file gives the same 6 unconfirmed failures as the old file, with REPORT findings down from 191 to 17.

`tests/e2e/shard-timings.json` was regenerated by `shard-assign.ts timings` from run 49722186472's `e2e-shard-timings` artifact; the planned loads are now 2442 to 2443 s per shard (run 49705277219 measured the old plan's heaviest shard at 1.16x the mean). The old "2293 s of 2280 s" figure no longer applies: wall time per shard is under 22 min. Refresh again from a full uncut main run when `shard assign drift` reports it stale. Last refreshed 2026-12-27 from run [52210157353](https://github.com/tstapler/stapler-squad/actions/runs/52210157353) (planned loads 2294 to 2295 s). `drift` judges the full-suite plan only; PR plans triple stress-spec seconds, so one stale stress entry can unbalance PR shards without it firing.

## Checkout

A checkout with `fetch-depth: 0` must also set `filter: blob:none`: historical blobs are about 16 GB, commits and trees about 35 MB, and missing blobs are fetched on demand. `tools/ci/workflowguards` fails a workflow that omits it; the release workflows and `bazel-parity.yml` (its fresh-clone row clones the checkout) are exempt.

A tool that runs a plain `git clone` of a blobless checkout cannot fetch the missing blobs. `buf breaking --against .git#...` does that, and comparing with main's tip also fails every branch that is behind a proto addition. So `lint.yml` and `make proto-breaking` run `go run ./tools/ci/protobreaking`, which exports the merge base's proto tree with `git archive` (on a push, the previous tip). `tools/ci/workflowguards` fails a workflow or Makefile that calls `buf breaking` itself.

## Full-suite Go tests (main only)

S10 deleted `tools/ci/testshards` and the three-shard `go test` plans. Every push to main now runs all Go tests under Bazel: `bazel` runs `//...`, and the `race` coverage shard of `bazel.yml` runs every `go_test` target under `--config=race --test_arg=-test.short` (`Full race suite (main)`, 95 min budget inside a 120 min job). Bazel's own `size`/`shard_count` per target (`tools/bzl/go_test.bzl`) replace the hand-maintained package shards, so a new package cannot be skipped.

## Cache policy

The Actions cache is capped at 10 GB per repo and evicts oldest-first past it. A PR run can read caches from its own ref and from main, never from sibling PRs, so a PR that saves a cache only ever feeds itself. Before this policy 7 `setup-go-*` entries (five of them 1.1 GB copies saved from PR refs) plus 3.3 GB of Bazel entries from one PR pushed the repo to 11.2 GB of 48 entries, and every key was a content hash only, so a saved cache was never refreshed.

- **Only main writes.** `.github/actions/cache-main-writes` runs `actions/cache` on the default branch and `actions/cache/restore` everywhere else (the post-save step is skipped, and a log line says "not saving"). Use it for any cache bigger than a few MB; do not add a bare `actions/cache`.
- **Dated keys.** `rolling: true` appends the UTC date, so the first main run of each day saves a fresh entry and PRs restore the newest one by prefix (`restore-keys`). Same-day reruns hit the exact key and do not re-save.
- **One owner per entry.** `setup-go-cached` restores two entries: the module cache (`gomod-<os>-<arch>-<go.sum hash>`, shared by every job and runner image) and, only when `scope` is set, a dated build cache (`lint`, which also holds the golangci-lint cache). The other jobs restore modules only: the `test` family lost its writer at S10, and an estimated 1.2 GB entry would push the total past the pruner's 7.5 GB target. The writer job (`save: 'true'`: `lint.yml` `golangci`) ends with `save-go-cache`, which runs `tools/ci/trim-go-cache.sh` (drop entries unused for 7 days, cap at 5120 MB) and then `actions/cache/save`. The save is a step because `actions/cache`'s post step gets the wrong inputs when nested two composites deep ([actions/runner#2030](https://github.com/actions/runner/issues/2030): `Input required and not supplied: path`, nothing saved). `cache-main-writes` saves only when a workflow step calls it directly, so caches that go through `setup-bun` (seen in job logs) and `bazel-cache` (inferred from the same nesting) are still not saved.
- **No replayed test results.** `setup-go-cached` exports `GOFLAGS=-count=1` to the rest of the job.
- **Size.** `go list -race -deps -test -export` (2026-11-26, linux/amd64, go1.26.6): `./server/...` is 3100 MB of archives, 514 MB under zstd; server, session and config together 3838 MB, 653 MB; the module directories 520 MB, 144 MB (download zips of those modules are another 177 MB); non-race `./...`, what `lint` compiles, 3974 MB, 690 MB; a local golangci-lint cache 209 MB. The 5120 MB cap leaves room above those. Estimated entries: about 1.2 GB (`test`, not saved) and 1.3 GB (`lint`), so `prune-actions-caches.py` keeps one per `go-*` and `gomod-*` family on main. The module cache left the dated entries on 2026-12-24 (the old per-job `setup-go-*` entries held 7 KB, so every native step downloaded modules), so the repo total is about unchanged and the pruner target stays 7.5 GB. Only `GOCACHE` is trimmed: each day's entry is seeded from the last, so superseded module versions accumulate.
- **Quota is tight.** On 2026-11-26 the repo was already over the 10 GB cap (11.07 GB), mostly Bazel disk entries saved from PR refs (4.2-4.5 GB each, `bazel.yml`). About 2.5 GB of Go entries adds to that pressure, so expect Bazel PR entries to be evicted sooner. That hurt: on 2026-12-11 the only Bazel disk entry in the cache was a PR's, so other PRs ran cold (25 min against 9 min warm). `bazel.yml` now saves only on main (`cache-save`), and the `e2e` job in `bazel-e2e.yml` restores the same entry without saving. Drop the `lint` save step if pressure returns. The sizes are estimates until main has saved once: check `gh api repos/tstapler/stapler-squad/actions/caches`.
- **Runner image.** The key includes the image, and the writers run on `ubuntu-latest`, so jobs pinned to older images never hit.
- **Bazel.** `bazel-cache` restores/saves the disk and repository caches and exports `BAZEL_FLAGS`. To use a remote cache later, pass its URL as that action's `remote-cache` input; nothing else changes.
- **Bounded size.** `cache-cleanup.yml` (daily, after each `Bazel` run on main, or by hand) runs `tools/ci/prune-actions-caches.py`: newest 2 entries per family on main (1 for `go-*`), closed or 3-day-idle PR entries, then oldest-used-first down to 7.5 GB (bazel-cache-proxy `-pack-`/`-manifest-` entries are one chain, not a family: they expire only after 7 idle days and go last under the size target); it never deletes a family's newest main entry. A manual run is a dry run unless `apply` is set. Check the total with `gh api repos/tstapler/stapler-squad/actions/cache/usage`.

## Runner utilization

Heavy jobs (`lint`, `ux-analysis`, `prepare` in `_prepare.yml`; the `build.yml`, `mcp-integration.yml` and `main-ci.yml` jobs that also carried the sampler were deleted at S10) run a background sampler (`.github/actions/runner-utilization`, `tools/ci/runner-utilization.py`) and a final `if: always()` report step. Each job's summary shows cores busy, iowait, steal, peak memory, and PSI stall share, and uploads a tiny `util-<label>` artifact (7 days). Both steps swallow their own errors and cannot fail a job.

Aggregate across recent runs (needs `gh`; artifacts expire after 7 days):

```bash
python3 -I tools/ci/utilization-report.py --workflow Lint --event push --runs 20
python3 -I tools/ci/utilization-report.py --workflow Lint --runs 20
# owner's machine only, never CI:
python3 -I tools/ci/utilization-report.py --workflow Lint --prom-out /var/lib/node_exporter/textfile/ci.prom
python3 -I tools/ci/utilization-report.py --workflow Build --push-vm http://localhost:8428
```

Verdicts: `under-used` (median CPU avg < 40%), `right-sized`, `saturated` (>= 90% CPU or >= 40% CPU PSI stall), `io-bound` (iowait > 20%). Add a new heavy job by placing the sampler step right after checkout and the report step last, with a unique `label` per matrix leg.

## GitHub Actions limits and measured usage

Source: <https://docs.github.com/en/actions/reference/limits>, checked 2026-10-31. The repo is public, so standard-runner minutes are free (<https://docs.github.com/en/actions/administering-github-actions/usage-limits-billing-and-administration>); only the limits below bind.

| Limit | Value |
|---|---|
| Concurrent jobs, standard runners | Free 20, Pro 40, Team 60, Enterprise 500 |
| Concurrent macOS jobs | 5 on Free/Pro/Team (we run none: every `runs-on` is `ubuntu-*`) |
| Job matrix | 256 jobs per workflow run |
| Re-runs | 50 per workflow run |
| Workflow runs queued | 500 per 10 s; trigger events 1500 per 10 s per repo |
| Job execution time | 6 h |
| Cache | 10 GB per repo (73 entries / 5.4 GB on 2026-10-31); 200 uploads/min, 1500 downloads/min |
| `GITHUB_TOKEN` API rate | 1,000 requests per hour per repo |

**Plan tier is unconfirmed.** `gh api user` exposes no `plan` and the token lacks the `user` scope. Across 102 sampled runs on 2026-10-31 running jobs reached exactly 40 repeatedly and never exceeded it, which suggests a 40-job cap (Pro), but that is inferred; a Free account would cap at 20. Design for 20, treat 40 as headroom.

Measured on 2026-10-31 (`gh run list --limit 400`, job data for 102 runs; runners are 4 vCPU / 16 GB):

| Trigger | Concurrent jobs | Critical path (median wall) |
|---|---|---|
| One PR (all workflows) | about 18 (Build 13 max, 11 median, plus Lint, MCP, GoReleaser, UX, Diff Guards at 1 each) | Build 17.8 min, Lint 15.3 min |
| One push to main | about 36 after retiring `Benchmark Gate` (was about 37: Build 21, Main CI 8 then 7, Benchmarks 5, Lint 1, others) | Main CI was 47.8 min, the 45-min timeout of `Benchmark Gate (main only)`; without it the longest job is `Test (server/session/config)` at an estimated 14 min on a green run (the first of two passes in one sampled log took 816 s; the 1848 s figure included a failure rerun) |

Queue wait over 819 jobs: median 2 s, p90 57 s, p99 212 s; 17.8% waited over 30 s. That is runner starvation at the cap.

**Rule: a PR run must stay at or under 20 concurrent jobs, and so must a push to main** (so two PRs plus a main push fit under 40, and one run fits under a Free 20). PRs meet it today; a push to main does not and is the target for the main-CI work. Re-count with `tools/ci/count-pr-checks.py` and measure peaks from the Actions API (`started_at`/`completed_at` per job).

`Benchmark Gate (main only)` in the (since deleted) `main-ci.yml` was retired: it ran `go test -bench=. -count=5 ./...`, hit its 45-minute timeout and was cancelled on every one of the 7 Main CI runs checked on 2026-10-31, so it never saved a baseline and never compared anything. What remains on push to main is `benchmark.yml`: it runs the Go Tier 1/Tier 2, E2E perf, RPC latency and terminal throughput jobs and saves their baselines, and `alert-on-main-failure` opens an issue when a main run fails outright. Regression comparison (`benchdiff`, `fail-on-regression: 20`) runs only on `run-benchmarks`-labelled PRs, so a main-vs-previous-main Go benchmark regression is not gated anywhere today; adding a main-time compare step to `benchmark.yml` is a separate change.

### `bazel-coverage` split into parallel shards (2026-12-17)

A PR's critical path was the serial `bazel-coverage` job (52 min in run 49972640170: select 4.5, race 22, services 8, MCP 6, smoke 6, guards 3). It is now three matrix jobs on separate runners, `coverage (race)`, `coverage (integration)` (MCP + services) and `coverage (guards)` (guards, oracle, scanner, smoke), plus a small aggregator job that keeps the required check name `bazel-coverage`. Expected PR wall: about 28 min (select + race) instead of 52. Cost: three runners instead of one, each repeating checkout and select. Branch protection is unchanged because only the aggregator is required; `count-pr-checks.py` now reports three more non-required checks. Rollback: revert the commit.

### Non-e2e wall-clock cuts (2026-12-23)

Measured on 147 successful PR runs since 2026-12-22 (`gh api repos/tstapler/stapler-squad/actions/runs/<id>/jobs`, step medians). Root causes and fixes:

| Job | Cause (median) | Fix |
|---|---|---|
| `pr-guards` | `Guard scripts` 160 s, of which `tools/bzl/check-test-tags.sh` ran about 100 s: a bash loop forking `grep`/`tr` per line of every BUILD file | One awk pass, 0.1 s; fails closed if awk errors; `check-test-tags_test.sh` unchanged and passing |
| `coverage (*)` | `Select the affected targets` 100 s in each shard: 44 toolchain actions run locally with 0 remote cache hits | Proxy and cache flags now start before the selector, but this did not help (still 74-110 s on run 51289463061); root cause open. The `bazel` job's select takes 1 s because its freshness step already built the same tools, so sharing one selection across shards is the next lever |
| `coverage (integration)` | MCP 600 s + services 570 s run serially in one shard (1361 s median wall, the PR critical path) | Split into `coverage (mcp)` and `coverage (services)`; the required `bazel-coverage` aggregator is unchanged (one more non-required check) |
| `gates` | Every PR ran the Go and web gate families | `scope` step: a Go-only diff skips jscpd, Storybook and codemod tests (about 90 s); a `web-app/`-only diff skips golangci-lint (both passes), custom lint, vet-tags, ssqstock (about 200 s). Non-Go files under `docs/`, `project_plans/`, `website/`, `tests/e2e/` and `*.md` (except `CHANGELOG.md` and `testdata/`) do not count as Go. On a PR, `vet-tags` covers only packages with opt-in tagged files that the diff can affect, and `test-ssqstock` runs only when `session/git`, `session/movegit`, their in-module dependencies, `go.mod`, `go.sum`, `Makefile` or `lint.yml` (with its actions) change. Push, dispatch and other non-PR events run everything |
| `trial (*)` | Baseline ran before cold, serially | Baseline is its own job (same check name) beside cold; warm still follows cold |

Not changed: the integration and race configs compile cold on PRs (330 of 2788 actions remote hits) because main never populates the remote cache for those configs; fixing it needs a second cache prefix and the 10 GB quota has no room. `autofix` is 2 minutes and not on the critical path.

Measured on PR #2185 (run 51289463061, code diff touching a global input so everything ran): `coverage (mcp)` 828 s, `(services)` 643 s, `(guards)` 921 s, `(race)` 180 s, `bazel` 994 s, against a 1361 s median for the old combined shard. `pr-guards` Guard scripts 160 s to 38 s; the job still varied 316-318 s because `Analyze the full graph` ran 149-202 s here against a 67 s median (bun install and module resolution, network-bound; not changed).

### Fewer repeated builds on PRs (2026-12-24)

`coverage` shards are `race`, `guards`, `smoke` and `jest`; the required names are unchanged. On a pull request the `bazel` job leaves out `//:stapler-squad` and `//web-app:jest`, which `smoke` and `jest` run; a push to main still runs both in `bazel`. Each shard selects affected targets first and stops before the cache restore if it has nothing to run.

Packing was set from `vmstat` samples on two PR runs (4 vCPU, 16 GB): `jest` peaks at 12.5-12.9 GB so it runs alone; `guards` averages 2.6-2.8 vCPU over its whole job; `race` (skipped or small) and `server/mcp` (0.7-2.1 vCPU, under 3 GB) share one `--config=race` Bazel invocation and the `bazel-main-race` cache prefix, which only main's `race` shard writes. Guarded by `tools/ci/workflowguards`.
