# Implementation Plan: bazel-pr-speed

**Feature**: Cut time-to-green for a typical Go PR on `.github/workflows/bazel.yml` (p50 under 25 min, p95 under 35 min) without weakening a gate or renaming `bazel`, `bazel-coverage`, `pr-guards`.
**Date**: 2026-12-17
**Status**: Ready for implementation (Complexity 2; planning only, no workflow code changed)
**ADRs**: None. The one non-standard choice (remote cache) is an owner decision, listed under Unresolved Questions.

Sources: [requirements.md](../requirements.md); [bazel.yml on this branch](../../../.github/workflows/bazel.yml); [affected-targets](../../../tools/ci/affected-targets/main.go); [ci-job-budget.md](../../../docs/reference/ci-job-budget.md); [ci-cutover-plan.md](../../bazel-conversion/implementation/ci-cutover-plan.md) (remote cache "deferred by the owner", line 338); [use-bazel-cache-proxy-in-ci.md](../../../docs/how-to/use-bazel-cache-proxy-in-ci.md).

---

## 1. Measurements this plan stands on

All numbers come from `gh run list/view` and job logs of `bazel.yml` pull_request runs since 2026-12-16T15:00Z (the layout where `bazel-coverage` is a separate job). Raw data and scripts were kept in the planning scratchpad; Story 0.1 turns them into a committed, re-runnable tool. n = 17 code-bearing runs with a build step (3 more were docs-only and took 4.5 to 5.7 min wall). **Small n: p90 and max are reported; p95 needs the 10+ new runs the success criterion already asks for.**

### 1.1 Where the time goes (VERIFIED, step durations from the jobs API)

`bazel` job, p50 / p95 over 18 runs: Set up Bazel 3.0 / 3.7 min (restoring the 7.3 GB disk cache at ~95 MB/s, log of job 153763180142), freshness gates 0.7 / 1.6, select 1.0 / 12.9, **build and test 13.1 / 23.7**, platform check 0.5, free disk + `clean --expunge` 0.5 / 1.2. Job total p50 24.9, p90 30.8, max 37.2.

`bazel-coverage` (serial, before PR #2091): select 2.3 / 9.9, race 7.7 / 19.9, services 8.4 / 10.7, MCP 6.2 / 8.2, smoke 4.2 / 6.7, guards 3.5 / 4.4; job p50 32.0, max 56.2.

Modeled wall after PR #2091 (each shard = its own fixed cost + its steps, wall = max(`bazel`, shards) + queue): **p50 25.8, p90 31.4, max 42.2** (was p50 32.0, p90 49.3, max 57.4). Shard p50s: race 15.6, integration 18.5, guards 15.4; `bazel` job 24.9. So after #2091 the critical path is the `bazel` job, then the integration shard. Runner-minutes rise from p50 ~59 to ~69 because every shard repeats setup (3.0) and select (2.3).

Other checks bound whole-PR green: `Bazel e2e` p50 24.1 / p90 28.0 (n=11), `Lint` p50 12.3 / p90 20.7 (n=16). See Unresolved Questions.

### 1.2 Finding A: the woven binary is the critical path of the `bazel` job (VERIFIED from 17 `bazel-profile` artifacts)

`OtelWeaveHermetic stapler-squad` is the largest critical-path component in all 17 profiles: 174 to 690 s, median 478 s, against a critical path of 186 to 725 s. Example, run 49957206171: critical path 489 s, of which weave 464 s. The weave never hits the cache on a PR (a Go change anywhere in the closure changes its key), and it runs three times per PR: in the `bazel` job (selected because `//:stapler-squad` is a buildable non-test rule), in the guards shard (`Release-shaped smoke`, p50 4.2 min uncontended), and in `Bazel e2e` (stamped variant). No Linux test depends on `//:stapler-squad`: the only `data` references are `//macos:infoplist_test` (macOS-only) and the `manual` Windows cross targets (`grep` of `BUILD.bazel` files). Duplicate (weave in `bazel`) is therefore removable without dropping coverage, because the smoke gate is true exactly when `affected-builds.txt` contains `//:stapler-squad` (`gatePrefixes` in `affected.go`).

CPU is the contention: a 4-vCPU runner runs the weave and 4 jest shards together (jest shards 143 to 440 s, started two at a time in run 49957206171). Go compiles for `//server` did not start until the jest shards ended (488 s) and the weave ended (514 s). **UNVERIFIED**: how much of the tail the weave alone gates. Lower bound on the new step time is the slowest jest shard (p50 310 s). Spike S1 measures it.

### 1.3 Finding B: select cost is the `bazel query`, not the tool build, and it is bimodal (VERIFIED from logs; cause UNVERIFIED)

`affected-targets` per-run work: `bazel build //tools/ci/affected-targets` (33 s with a warm disk cache, 70 s cold; 0.6 s after the gates step primed the `bazel` job), then one `bazel query` per changed file (`InGraph`) and two to three `rdeps(//..., seeds)` queries (`Tests`, `Builds`; `Builds` repeats the rdeps expression twice, [affected-targets/main.go:176-184](../../../tools/ci/affected-targets/main.go)). The tool swallows query stderr (`cmd.Output()`), so the log shows nothing between "Build completed" and the result line.

| mode (from `affected-gates.txt`) | runs | select in `bazel` job | select in coverage job |
|---|---|---|---|
| `all` (global input, no queries) | 6 | 0.0 p50 | 0.7 p50 (tool build only) |
| `subset` | 13 | p50 2.4, mean 5.2, **max 17.1** | p50 3.1, max 12.0 |

Within `subset`, the time does not follow the diff: runs with 10 or 11 selected tests took 1 min (49957206171: 02:16:55 to 02:17:57) and 17 min (49933786265: 23:44:29 to 00:01:32). The same diff run by the two jobs of one run differed by up to 1.9x (12.9 vs 6.5 min in 49894267573), and the slow ones cluster in time (23:37 to 23:55 on 12-16). That points at an external or runner-local factor, not the algorithm. Candidate causes, in test order:

- H1: `rdeps(//..., x)` loads the whole universe, including external repositories no build needs (all Go modules, npm), forcing fetch and extraction that the repository cache only partly covers. Test: let stderr through and count `Fetching` lines; run `bazel fetch //...` before query on main and compare.
- H2: `startup --host_jvm_args=-Xmx2g` in [.bazelrc](../../../.bazelrc) caps the server heap on CI (setup-bazel's `~/.bazelrc` does not override it); the universe plus the analysis cache from the prior build may thrash GC. Test: query with `--host_jvm_args=-Xmx6g`.
- H3: `query` does not read `build:ci`, so it runs with `--lockfile_mode=update` while the build used `error`, which can re-evaluate module extensions (`go_deps` printed its "implicitly updated" DEBUG block in the cold select of run 154036650231). Test: pass `--lockfile_mode=error` to the query.
- H4: shared-runner or network noise. Residual if H1 to H3 are ruled out.

Cheap fix independent of cause: replace live `rdeps` on every PR with a graph dumped once per main push (see Story 2.3).

### 1.4 Finding C: cold disk cache runs cost 10 to 15 min (VERIFIED), cause of the gap UNVERIFIED

4 of 17 code runs restored no disk cache (`Set up Bazel` under 30 s; log of 49972640170: `Failed to restore disk-Bazel cache`). Their `Build and test` step took 990 to 1597 s (the 1597 s run executed 7,515 actions in the sandbox with 0 disk hits), against 500 to 823 s on warm subset runs (25 to 688 executed, 4,685 to 5,534 disk hits). Three of the four started while a main push run of `bazel.yml` was in flight (16:22-17:11, 03:48-04:28; the replacement 6,983 MB entry was created 04:28:21Z, `gh cache list`). Repo cache usage is 7.67 GB of 10 GB with one 7 GB disk entry, so a second generation cannot coexist. Likely cause: eviction or replacement of the single entry; **not proven**.

### 1.5 What does not pay (VERIFIED where stated)

- Larger runners: the repo owner type is `User` (`gh api repos/tstapler/stapler-squad`), so org-level larger runners are not available without moving the repo (UNVERIFIED against GitHub's current rules). Standard runners are free (public repo); cost there is concurrency (rule: at most 20 concurrent jobs per PR run).
- Checkout (8 s p50) and setup-go (7 s): not worth touching.
- Race split (server | session): race is the slowest job in only 2 of 17 runs.

---

## Domain Glossary

| Term | Definition | Notes |
|---|---|---|
| `select` | The step running `tools/ci/affected-targets` on a PR | Output files: `affected.txt` (tests), `affected-builds.txt`, `affected-gates.txt` |
| `mode` | `all` / `subset` / `none` in `affected-gates.txt` | Sum type; `all` and `none` run no rdeps query |
| `woven binary` | `//:stapler-squad`, built by `OtelWeaveHermetic` | One binary, always otelc-woven (BUILD.bazel) |
| `smoke gate` | `steps.select.outputs.smoke`, true iff builds contain `//:stapler-squad` | Guards shard builds and runs the woven binary |
| `shard` | A matrix leg of the `coverage` job: race, integration, guards | Aggregated by job `bazel-coverage` |
| `cold run` | A PR run whose `Set up Bazel` found no disk-cache entry | Detected by step duration under 30 s |
| `time-to-green` | createdAt of the run to the last job's completedAt | Includes runner queue wait |

## Pattern Decisions

| Component | Pattern Chosen | Source | Alternative Rejected | Reason |
|---|---|---|---|---|
| Alternatives round | Chosen: (1) remove duplicated work (weave) and fix the select tail, (2) harden the cache, (3) re-shard last | CREATIVE pass | (a) buy bigger runners; (b) remote cache first; (c) shard everything wider | (a) unavailable on a user-owned repo; (b) owner deferred it and the full-graph benefit is unmeasured; (c) adds fixed cost per shard (5.4 min p50 each) while the tail is dominated by duplicated work |
| Build exclusion | Filter in the Go tool behind a flag | affected-targets already owns the file contract | `grep -v` in YAML | Go is testable offline; repo preference is Go for scripts |
| Select sharing | Fix the query first; share only if it stays above 1 min | measured | Dedicated select job now | A job that `needs:` select adds its runtime serially to every shard; no gain unless select is cheap, and then sharing gains little |
| Metrics | New Go tool `tools/ci/prspeed` | repo convention | ad hoc python | Re-runnable, Bazel-cached, tested |

## Tech Debt Disposition

| Area | Existing Issue | Disposition | Justification |
|---|---|---|---|
| `tools/ci/affected-targets/main.go` | `query` discards stderr and has no timing; `Builds` repeats the rdeps expression | Refactor-first (Story 0.2, then 2.1) | Cannot diagnose the 17-min tail without it |
| `bazel.yml` select + setup blocks | Same ~40 lines duplicated across the `bazel` job and the shard job | Extend as-is | Merging them into a composite action is cleanup, not a speed lever; do it only if Story 2.3 touches both |

## Observability Plan

- Every task's proof is a metric from real runs, produced by the Story 0.1 tool: p50 / p90 / max wall, per-step p50, cold-run count, per-query seconds.
- New log lines: `affected-targets: query <kind> took Ns` per query (Story 0.2), `disk-cache restore: hit|miss, key, size` (Story 3.1).
- No new alerts. Regressions show in the report; the existing `CI-BUDGET-EXCEEDED` wrappers stay.

## Risk Control

- **Gate preservation:** every moved or removed step is re-asserted in a place that still blocks (`bazel-coverage` aggregator for shard steps). No `continue-on-error` is added.
- **Rollback:** each story is one commit on its own PR; `git revert` restores the prior layout. `BAZEL_ADVISORY=true` remains the existing kill switch.
- **Job budget:** run `tools/ci/count-pr-checks.py` before and after any story that adds a job; PR concurrency must stay at or under 20 (docs/reference/ci-job-budget.md).
- **Feature flag:** not gated.

## Unresolved Questions

- [ ] Is the target "time-to-green" the `bazel.yml` wall or the whole PR? `Bazel e2e` has p50 24.1 / p90 28.0 and `Lint` p50 12.3, so a whole-PR p50 under 25 leaves almost no margin after Epic 1. If whole-PR, add an e2e epic (the stamped weave runs again there) — blocks the success metric definition for Story 0.1 — owner: Tyler.
- [ ] Un-defer the GitHub-Actions-cache-backed remote cache (`bazel-cache-proxy`) for the `bazel` job? Needed only if Epic 3 cannot keep the disk cache present; the proxy would also remove the 3.0 min tar restore per job, but its benefit on the full graph is **not measured** — blocks Story 3.3 — owner: Tyler (deferral recorded in ci-cutover-plan.md:338,357).
- [ ] Accept that a PR's `bazel` job no longer builds `//:stapler-squad`, which the guards shard's smoke step builds and runs instead — blocks Story 1.1 — owner: Tyler (coverage-neutral by the smoke gate definition, but it changes where a weave failure shows up).
- [ ] Larger runners or moving the repo to an org — not planned; blocks nothing.

## Dependency Visualization

```
0.1 prspeed report ──────────────────────────────┐ (measures every later story)
0.2 select diagnostics ──► 2.1 select root cause ─► 2.2 fix (fetch/heap/lockfile) ─► 2.3 graph snapshot (if 2.2 > 1 min p90)
S1 weave A/B spike ──► 1.1 weave off bazel job ──► 1.2 no expunge on PR ──► 5.1 shard layout
3.1 cache state logging ─► 3.2 shrink entry / key policy ─► (3.3 remote-cache trial, owner-gated)
                                                              └► 5.2 shards skip restore (spike S5)
```

---

## Phase 0: Measure

### Epic 0.1: Make every claim re-checkable
**Goal**: one command reproduces the tables in section 1 and gates later stories.

#### Story 0.1.1: PR speed report
**As a** maintainer, **I want** a committed report of p50/p90/max wall and per-step medians for `bazel.yml` PR runs, **so that** each lever is judged on its own metric.
**Acceptance Criteria**:
- Reports wall (createdAt to last completedAt) and per-step p50/p90 for the last N successful code-bearing runs, excluding docs-only runs (no `Build and test` step).
  - *Given* the 17 runs listed in section 1 as the input window, *When* `go run ./tools/ci/prspeed -workflow bazel.yml -n 17` runs, *Then* it prints wall p50 within 0.5 min of the post-#2091 model in section 1.1 for those runs and lists the 4 cold runs.
- Classifies a run as cold when `Set up Bazel` is under 30 s and as subset/all/none from the `bazel-bep` artifact's `affected-gates.txt`.
  - *Given* run 49957206171, *When* classified, *Then* it prints `subset`, `warm`.
**Files**: `tools/ci/prspeed/main.go`, `tools/ci/prspeed/main_test.go`, `tools/ci/prspeed/BUILD.bazel` (via `make gazelle`).

##### Task 0.1.1a: parse jobs JSON and classify (S)
- Table-driven test over a checked-in trimmed fixture of 3 jobs-API payloads; `t.Parallel()`.
##### Task 0.1.1b: fetch via `gh` and print the table (S)
- Shell out to `gh run list` / `gh run view --json jobs` only; no tokens in args.

## Phase 1: Take the duplicate weave off the PR critical path

### Epic 1.1: `bazel` job stops building the woven binary on PRs

#### Story S1 (spike, first): measure the weave removal before committing to it
**Acceptance Criteria**:
- A throwaway draft PR re-runs one fixed Go diff three times with and without `//:stapler-squad` in the `bazel` job's target file.
  - *Given* a subset PR touching `session/` only, *When* `affected-builds.txt` is filtered of `//:stapler-squad` and the job runs, *Then* the `Build and test the affected graph` p50 is at most 8.0 min (unfiltered p50 on warm subset runs is 11.3 min) and `profile.gz` contains no `OtelWeaveHermetic` event.
- If the saving is under 2.0 min, stop and keep the weave; report why (the tail was gated by jest, not the weave).
**Files**: none merged (spike branch only).
##### Task S1a: A/B runs and compare profiles (S)

#### Story 1.1.1: `-builds-exclude` flag and workflow wiring
**As a** PR author, **I want** the `bazel` job to skip the woven binary that the guards shard already builds, **so that** the job's critical path drops from the weave to the slowest test.
**Acceptance Criteria**:
- `affected-targets` gains `-builds-exclude //:stapler-squad` applied to `-builds-out` only; `affected.txt` and the gates are unchanged.
  - *Given* seeds whose rdeps include `//:stapler-squad` and `//server:server_test`, *When* run with the flag, *Then* `affected-builds.txt` lacks the first, keeps the second, and `affected-gates.txt` still has `smoke=true`.
- If the filtered file has no `//` lines, the step reports "nothing for the bazel job" and succeeds instead of passing an empty pattern file.
  - *Given* a diff whose only buildable result is `//:stapler-squad`, *When* the step runs, *Then* it exits 0 with the notice and the guards shard still runs `Release-shaped smoke`.
- Push, dispatch and `mode=all` still build `//...` (weave included) so main keeps full coverage.
  - *Given* a push to main, *When* the job runs, *Then* the step's target is `//...`.
- Success metric: over 10 PR runs after merge, `bazel` job p50 is at most 19 min (was 24.9) and its profile has no weave; `Release-shaped smoke` ran and passed in every run where `smoke=true`.
**Files**: `tools/ci/affected-targets/main.go`, `tools/ci/affected-targets/affected_test.go`, `.github/workflows/bazel.yml`, `docs/reference/ci-job-budget.md`.
##### Task 1.1.1a: flag + unit tests incl. mutation check (S)
##### Task 1.1.1b: workflow step edit + empty-file branch (S)

#### Story 1.1.2: no `clean --expunge` on PR runs
**Acceptance Criteria**:
- `Free disk and stop Bazel before the cache save` runs only where the cache is saved (`github.ref == 'refs/heads/main'`).
  - *Given* a PR run, *When* the job ends, *Then* that step shows `skipped` and the job is 0.4 to 1.2 min shorter (p50 step was 0.5, p95 1.2).
  - *Given* a push to main, *When* the job ends, *Then* the step still runs and the cache save has room (no `tar exit 2`).
**Files**: `.github/workflows/bazel.yml`.
##### Task 1.1.2a: add the `if` and verify skipped/ran in two runs (XS)

## Phase 2: Make select cheap and stable

### Epic 2.1: diagnose, then fix the 17-minute tail

#### Story 2.1.1: instrument the selector
**Acceptance Criteria**:
- Each `bazel query` logs its kind, seed count and seconds; query stderr is forwarded; timing is also written to `select-timing.txt` and uploaded in the `bazel-bep` artifact.
  - *Given* a subset PR, *When* `affected-targets` runs, *Then* the log has one line per query (`InGraph`, `Tests`, `Builds`) with seconds and any `Fetching` progress lines.
- `Builds` evaluates the rdeps once (single query with `--output=label_kind`, filter in Go), which also removes the duplicate expression.
  - *Given* the replay of 28 merged PRs recorded in ci-job-budget.md, *When* old and new selectors run on each diff, *Then* `affected-builds.txt` is identical for all 28.
**Files**: `tools/ci/affected-targets/main.go`, `tools/ci/affected-targets/affected_test.go`, `.github/workflows/bazel.yml` (artifact path).
##### Task 2.1.1a: timing + stderr + single-query builds (M)

#### Story 2.1.2: pick the cause from data
**Acceptance Criteria**:
- After 10 subset runs carrying timing, the cause is stated as H1, H2, H3 or H4 with the per-query seconds that support it, appended to this plan.
  - *Given* 10 subset runs, *When* the slowest query exceeds 120 s, *Then* the log either shows repository fetch lines (H1) or does not (not H1); the note says which.
##### Task 2.1.2a: read the timing artifacts and write the verdict (S)

#### Story 2.2.1: apply the matching fix (one of)
**Acceptance Criteria**:
- H1: main's job runs `bazel fetch //...` (or the query once) before the repository-cache save; PRs then read it. H2: `--host_jvm_args=-Xmx` raised for CI only. H3: the query gets `--lockfile_mode=error`.
  - *Given* 10 subset PR runs after the fix, *When* `prspeed` reports select seconds, *Then* p90 is at most 60 s in the `bazel` job (was 774 s p95) and max under 180 s.
**Files**: `.github/workflows/bazel.yml`, `.bazelrc` (CI-scoped only) or `tools/ci/affected-targets/main.go`.
##### Task 2.2.1a: implement the one matching fix (S)

#### Story 2.3.1: contingency, graph snapshot from main (only if 2.2.1 leaves p90 above 60 s)
**Acceptance Criteria**:
- `push` on main uploads a reverse-dependency dump (`bazel query --output=streamed_proto //...`) as an artifact; PR select reads it and falls back to the live query when the diff touches any `BUILD.bazel`, `*.bzl`, `MODULE.bazel*` or the snapshot is older than the base.
  - *Given* a diff of two `.go` files and a snapshot of the base commit, *When* select runs, *Then* it finishes in under 15 s and equals the live query's output.
  - *Given* a diff that edits `session/BUILD.bazel`, *When* select runs, *Then* it takes the live path.
**Files**: `tools/ci/affected-targets/graphdump.go`, `tools/ci/affected-targets/affected_test.go`, `.github/workflows/bazel.yml`.
##### Task 2.3.1a: snapshot writer + reader (M)
##### Task 2.3.1b: staleness and fallback tests (S)

## Phase 3: Keep the disk cache present

### Epic 3.1: stop cold runs

#### Story 3.1.1: log cache state, then reduce the entry
**Acceptance Criteria**:
- Each run prints restore result, key, size, and `gh cache list` for the family before the build, so a cold run is explainable from its own log.
  - *Given* a run that restores nothing, *When* the log is read, *Then* it names the missing key and the newest existing key (or none) and the main runs in flight.
- On main, cap the disk cache before the save (`build:ci --experimental_disk_cache_gc_max_size`, chosen from Story 3.1.2's size data) so two generations fit in 10 GB.
  - *Given* main saved twice in a row, *When* `gh cache list` runs, *Then* two disk entries exist and total usage is at most 9 GB.
- Success metric: over 10 PR runs, 0 cold runs while a main run is in flight, and the warm hit rate (disk hits / actions) on subset runs stays at or above 90% (now about 95%: 5,329 of 5,629).
**Files**: `.github/workflows/bazel.yml`, `.bazelrc`.
##### Task 3.1.1a: logging step (XS)
##### Task 3.1.1b: size cap + two-generation check (S)

#### Story 3.1.2: size attribution (spike)
- Report which mnemonics own the 7 GB (`bazel aquery` sizes of outputs by mnemonic on a main run), to choose the cap without losing the hits that matter.
##### Task 3.1.2a: aquery-based size breakdown (S)

#### Story 3.3.1: remote-cache trial (owner-gated)
- Run `bazel-cache-proxy-trial.yml`'s baseline / cold / warm phases against the `bazel` job's target set, record wall, hits and the effect on `Set up Bazel` (3.0 min restore removed?). Decide only with the numbers.
##### Task 3.3.1a: extend the trial matrix, report (M)

## Phase 5: Shards

### Epic 5.1: re-shard after the critical path moves

#### Story 5.1.1: split integration into MCP and services shards
**Acceptance Criteria**:
- Matrix gets `integration-mcp` (`mcp`, gen) and `integration-svc` (`services`); the aggregator still reports `bazel-coverage` as the required check.
  - *Given* a run where both gates are true, *When* shards finish, *Then* neither exceeds fixed + 8.4 min and the aggregator is green only if both are.
- Peak concurrent jobs per PR run (all workflows) stays at or under 20, re-counted with `tools/ci/count-pr-checks.py` and the Actions API.
- Do this only after 1.1.1 and 2.2.1 land (otherwise the `bazel` job still gates wall).
**Files**: `.github/workflows/bazel.yml`, `docs/reference/ci-job-budget.md`.
##### Task 5.1.1a: matrix split + job-budget doc (S)

#### Story 5.2.1: shards skip the 7 GB restore (spike S5, then change)
**Acceptance Criteria**:
- A/B on 5 PRs: shards with `disk-cache: false` vs restored. Adopt per shard only where the step times grow by less than the 3.0 min saved.
  - *Given* the race shard, *When* run without restore, *Then* adopt only if `Race on affected targets` p50 stays under 10.7 min (now 7.7; cold runs showed 15 to 22, so this may fail, which is why it is a spike).
**Files**: `.github/workflows/bazel.yml`.
##### Task 5.2.1a: A/B and per-shard decision (S)

---

## Ranked levers (saved minutes per risk)

Wall figures are the model in section 1 (n = 17), applied cumulatively. L1 assumes 80% of the weave's duration is relieved on the `bazel` job but never below the slowest jest shard + 0.8 min. L4 is a rough model (cold runs made warm). **Modeled, not measured; S1, 2.2.1 and 3.1.1 replace each assumption with a run metric.**

| Rank | Lever | Wall p50 / p90 / max after (cumulative) | Runner-min change per PR | Risk | Verification (run metric) |
|---|---|---|---|---|---|
| 0 | PR #2091 shards (in flight) | 25.8 / 31.4 / 42.2 (was 32.0 / 49.3 / 57.4) | +10 (setup and select repeat per shard) | low | `prspeed` wall over 10 runs |
| 1 | 1.1.1 weave off the PR `bazel` job | 20.2 / 27.7 / 34.7 | about -5 to -8 (weave stays once, in smoke) | low-medium (S1 gates it) | `bazel` job p50 at most 19; no `OtelWeaveHermetic` in its profile; smoke ran and passed |
| 2 | 1.1.2 no expunge on PR | 20.2 / 26.9 / 33.7 | -0.5 | very low | step shows `skipped` on PR runs |
| 3 | 2.1 to 2.3 select at or under 1 min | 18.9 / 23.2 / 29.4 | -4 (3 shards x 1.3 plus bazel job) | medium (cause unproven) | `prspeed`: select p90 at most 60 s, max under 180 s over 10 subset runs |
| 4 | 3.1 stop cold runs | 18.9 / 22.7 / 24.2 | -5 per cold run (about 1 in 4 now) | low-medium | 0 cold runs while main in flight; hit rate at least 90% |
| 5 | 5.1 split integration shard | 15.2 / 19.0 / 23.4 | +5.4 (one more fixed cost) | low (job count) | integration shard p50 at most 14 |
| 6 | 5.2 shards skip restore (spike) | 13.8 to 19.9 depending on race/integration slowdown (x1.0 to x2.0) | -9 | medium (spike decides) | per-shard step p50 vs the 3.0 min saved |
| 7 | 3.3 remote cache | not modeled | not modeled | owner-deferred | trial numbers; removes 3.0 min restore if the proxy hit rate holds |

Both success targets (p50 under 25, p95 under 35) are modeled as met after rank 1 for the `bazel.yml` wall; the margin on p95 comes from ranks 1 to 4, not from #2091 alone (max 42.2). Whole-PR green is bounded below by `Bazel e2e` (p50 24.1).

## Effort estimate

Bands and weights INFERRED (ESTIMATION.md); recalibrate after the first implementer run. Output share assumed 12% for code tasks, 8% for spikes and reports.

| Story | Tasks | Class | Raw tokens | Output share | CU (approx) | Wall-clock blocker |
|---|---|---|---|---|---|---|
| 0.1.1 prspeed | 2 | S + S | 110k | 12% | 170k | none |
| S1 weave spike | 1 | S | 60k | 8% | 85k | CI runs: 6 PR runs (draft PR, 3 pairs) |
| 1.1.1 exclude flag | 2 | S + S | 100k | 12% | 155k | 10 PR runs to verify |
| 1.1.2 no expunge | 1 | XS | 20k | 10% | 30k | 2 runs |
| 2.1.1 selector instrumentation | 1 | M | 120k | 12% | 185k | 10 subset PR runs to collect |
| 2.1.2 verdict | 1 | S | 40k | 8% | 55k | after the 10 runs |
| 2.2.1 fix | 1 | S | 60k | 12% | 90k | 10 runs |
| 2.3.1 graph snapshot (contingent) | 2 | M + S | 200k | 12% | 310k | 10 runs |
| 3.1.1 / 3.1.2 cache | 3 | XS + S + S | 130k | 10% | 190k | observe across main pushes (cold runs are intermittent) |
| 3.3.1 remote-cache trial | 1 | M | 100k | 10% | 150k | owner decision first |
| 5.1.1 shard split | 1 | S | 60k | 12% | 90k | 10 runs |
| 5.2.1 skip restore | 1 | S | 60k | 8% | 85k | 5 PR runs |
| **Total** | 17 | | about 1.06M raw | | about 1.6M CU raw, about 2.4M with the 1.5x verification multiplier | |

Size band: Medium (0.5 to 3M CU), informational. Critical path in agent waves: wave 1 = 0.1.1 + S1 + 2.1.1 + 3.1.1a in parallel (disjoint files except `bazel.yml`, so serialize edits to that file: 3 PRs, one per story); wave 2 = 1.1.1, 1.1.2 after S1; wave 3 = 2.1.2 / 2.2.1 after data; wave 4 = 5.x after waves 2 and 3. Overrun checkpoint: pause and report if spend exceeds 25% over the table for completed stories (about 0.3M CU at the half-way point).

Wall-clock blockers (CI, not agent speed), with owners: collecting 10 PR runs per verification (Tyler's normal PR flow); S1's six draft-PR runs; the main-push windows for Story 3.1; owner decisions in Unresolved Questions (Tyler); the e2e definition question.

## Owner constraints honored

No gate weakened, failures stay blocking, check names `bazel` / `bazel-coverage` / `pr-guards` unchanged; cost is reported as runner-minutes beside wall; every claim cites a run id, a log or a command; remote cache stays deferred until the owner answers; PR concurrency rule of 20 jobs is re-checked wherever a job is added.
