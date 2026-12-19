# Implementation Plan: bazel-pr-speed

**Feature**: Cut time-to-green for a typical Go PR on `.github/workflows/bazel.yml` (p50 under 25 min, p95 under 35 min) without weakening a gate or renaming `bazel`, `bazel-coverage`, `pr-guards`.
**Date**: 2026-12-17
**Status**: Ready for S1 (offline profile analysis), 0.1.1, 1.1.2 and 2.1.1; Stories 1.1.1 and 3.3.1 wait on owner answers, and the "targets met" claims wait on S1 (Complexity 2; planning only, no workflow code changed). Revised after the adversarial review (`adversarial-review.md`, 2 blockers).
**ADRs**: None. The one non-standard choice (remote cache) is an owner decision, listed under Unresolved Questions.

Sources: [requirements.md](../requirements.md); [bazel.yml on this branch](../../../.github/workflows/bazel.yml); [affected-targets](../../../tools/ci/affected-targets/main.go); [ci-job-budget.md](../../../docs/reference/ci-job-budget.md); [ci-cutover-plan.md](../../bazel-conversion/implementation/ci-cutover-plan.md) (remote cache "deferred by the owner", line 338); [use-bazel-cache-proxy-in-ci.md](../../../docs/how-to/use-bazel-cache-proxy-in-ci.md).

---

## 1. Measurements this plan stands on

All numbers come from `gh run list/view` and job logs of `bazel.yml` pull_request runs since 2026-12-16T15:00Z (the layout where `bazel-coverage` is a separate job). Raw data and scripts were kept in the planning scratchpad; Story 0.1 turns them into a committed, re-runnable tool. n = 17 code-bearing runs with a build step (3 more were docs-only and took 4.5 to 5.7 min wall). **Small n: p90 and max are reported; p95 needs the 10+ new runs the success criterion already asks for.**

### 1.1 Where the time goes (VERIFIED, step durations from the jobs API)

`bazel` job, p50 / p95 over 17 runs: Set up Bazel 3.0 / 3.7 min (restoring the 7.3 GB disk cache at ~95 MB/s, log of job 153763180142), freshness gates 0.7 / 1.6, select 1.0 / 12.9, **build and test 13.1 / 23.7**, platform check 0.5, free disk + `clean --expunge` 0.5 / 1.2. Job total p50 24.9, p90 30.8, max 37.2.

`bazel-coverage` (serial, before PR #2091): select 2.3 / 9.9, race 7.7 / 19.9, services 8.4 / 10.7, MCP 6.2 / 8.2, smoke 4.2 / 6.7, guards 3.5 / 4.4; job p50 32.0, max 56.2.

Measured wall for these 17 runs is pre-#2091 (serial coverage job): p50 about 32 to 34 min (job p50 32.0 above; the reviewer's jobs-API recomputation gives 32 to 34 depending on queue), measured on the latest attempt only (`gh run view` on 49952876896 reports 126 min because of a rerun). Modeled wall after PR #2091 (each shard = its own fixed cost + its steps, wall = max(`bazel`, shards) + queue): **p50 25.8, p90 31.4, max 42.2** (was p50 32.0, p90 49.3, max 57.4). The reviewer's no-queue model, max(race, integration, guards, `bazel`) over the same 17 runs, gives 24.9 / 31.2 / 37.2; `bazel` is the longest leg in 12 of 17. #2091 is still OPEN, so these are modeled: re-run `prspeed` on its first 10 merged runs and re-baseline before Epic 1 verification. Shard p50s: race 15.6, integration 18.5, guards 15.4; `bazel` job 24.9. So after #2091 the critical path is the `bazel` job, then the integration shard. Runner-minutes rise from p50 ~59 to ~69 because every shard repeats setup (3.0) and select (2.3).

Other checks bound whole-PR green: `Bazel e2e` p50 24.1 / p90 28.0 (n=11), `Lint` p50 12.3 / p90 20.7 (n=16). See Unresolved Questions.

### 1.2 Finding A: the woven binary is the critical path of the `bazel` job (VERIFIED from 17 `bazel-profile` artifacts)

`OtelWeaveHermetic stapler-squad` is the largest critical-path component in all 17 profiles: 174 to 690 s, median 478 s, against a critical path of 186 to 725 s. Example, run 49957206171: critical path 489 s, of which weave 464 s. The weave never hits the cache on a PR (a Go change anywhere in the closure changes its key), and it runs three times per PR: in the `bazel` job (selected because `//:stapler-squad` is a buildable non-test rule), in the guards shard (`Release-shaped smoke`, p50 4.2 min uncontended), and in `Bazel e2e` (stamped variant). No Linux test depends on `//:stapler-squad`: the only `data` references are `//macos:infoplist_test` (macOS-only) and the `manual` Windows cross targets (`grep` of `BUILD.bazel` files). Duplicate (weave in `bazel`) is therefore removable without dropping coverage, because the smoke gate is true exactly when `affected-builds.txt` contains `//:stapler-squad` (`gatePrefixes` in `affected.go`).

CPU is the contention: a 4-vCPU runner runs the weave and 4 jest shards together. Jest shards run two at a time, so the non-weave chain is the sum of a pair, not the slowest shard: in run 49957206171 shards 1+3 and 2+4 chain to about 450 s by themselves (`Testing //web-app:jest` events 38-181, 181-488, 38-247, 247-491). Weave is the longest chain by Bazel's accounting only because everything else ends 20 to 70 s before it. Nothing in `.bazelrc`, `web-app/BUILD.bazel` or `tools/bzl/bun/bun.bzl` explains why only two run at once (see Story S1).

Adversarial-review re-reading of 5 profiles (seconds from build start; upper bound on what dropping the weave saves is profile end minus jest-chain end):

| run | mode | jest chain ends | weave ends | profile ends | upper-bound saving |
|---|---|---|---|---|---|
| 49957206171 | subset | 491 | 515 | 545 | about 25-50 s |
| 49950904121 | subset | 477 | 546 | 565 | about 65 s |
| 49936033501 | subset | 743 | 767 | 793 | about 25-50 s |
| 49894655855 | all | 1117 | 1138 | 1142 | none (lever 1 as first written does not apply) |
| 49927824365 | all | 1116 | 1139 | 1141 | none (same) |

So the saving on `subset` runs is **about 0.5 to 2 min, not the 5.6 min the first draft modeled**, unless removing the weave frees CPU for more than two concurrent jest shards (UNVERIFIED; S1). On the 5 of 17 `mode=all` runs it is nothing unless lever 1 is extended to `//... -//:stapler-squad` (Story 1.1.1). The weave's duration (median 478 s) was never the right bound; the 4-vCPU `bazel` job running jest and Go work together is the real constraint, which is why Story 1.1.3 (jest/web split) exists.

### 1.3 Finding B: select cost is the `bazel query`, not the tool build, and it is bimodal (VERIFIED from logs; cause UNVERIFIED)

`affected-targets` per-run work: `bazel build //tools/ci/affected-targets` (33 s with a warm disk cache, 70 s cold; 0.6 s after the gates step primed the `bazel` job), then one `bazel query` per changed file (`InGraph`) and two to three `rdeps(//..., seeds)` queries (`Tests`, `Builds`; `Builds` repeats the rdeps expression twice, [affected-targets/main.go:176-184](../../../tools/ci/affected-targets/main.go)). The tool swallows query stderr (`cmd.Output()`), so the log shows nothing between "Build completed" and the result line.

| mode (from `affected-gates.txt`) | runs | select in `bazel` job | select in coverage job |
|---|---|---|---|
| `all` (global input, no queries) | 5 | 0.0 p50 | 0.7 p50 (tool build only) |
| `subset` | 12 | p50 2.4, mean 5.2, **max 17.1** | p50 3.1, max 12.0 |

(Counts per the 17 `affected-gates.txt` artifacts: 5 `all`, 12 `subset`. The timing columns were computed on the earlier 6 / 13 split and are not recomputed here; `prspeed` regenerates them.)

Within `subset`, the time does not follow the diff: runs with 10 or 11 selected tests took 1 min (49957206171: 02:16:55 to 02:17:57) and 17 min (49933786265: 23:44:29 to 00:01:32). The same diff run by the two jobs of one run differed by up to 1.9x (12.9 vs 6.5 min in 49894267573), and the slow ones cluster in time (23:37 to 23:55 on 12-16). That points at an external or runner-local factor, not the algorithm. Candidate causes, in test order:

- H1: `rdeps(//..., x)` loads the whole universe, including external repositories no build needs (all Go modules, npm), forcing fetch and extraction that the repository cache only partly covers. Test: let stderr through and count `Fetching` lines; run `bazel fetch //...` before query on main and compare.
- H2: `startup --host_jvm_args=-Xmx2g` in [.bazelrc](../../../.bazelrc) caps the server heap on CI (setup-bazel's `~/.bazelrc` does not override it); the universe plus the analysis cache from the prior build may thrash GC. Test: query with `--host_jvm_args=-Xmx6g`.
- H3: `query` does not read `build:ci`, so it runs with `--lockfile_mode=update` while the build used `error`, which can re-evaluate module extensions (`go_deps` printed its "implicitly updated" DEBUG block in the cold select of run 154036650231). Test: pass `--lockfile_mode=error` to the query.
- H4: shared-runner or network noise. Residual if H1 to H3 are ruled out.

Cheap fix independent of cause: replace live `rdeps` on every PR with a graph dumped once per main push (see Story 2.3).

### 1.4 Finding C: cold disk cache runs cost 10 to 15 min (VERIFIED), cause of the gap UNVERIFIED

4 of 17 code runs restored no disk cache (`Set up Bazel` under 30 s; log of 49972640170: `Failed to restore disk-Bazel cache`). Their `Build and test` step took 990 to 1597 s (the 1597 s run executed 7,515 actions in the sandbox with 0 disk hits), against 500 to 823 s on warm subset runs (25 to 688 executed, 4,685 to 5,534 disk hits). Three of the four (49851895831, 49971670835, 49972640170) started while a main push run of `bazel.yml` was in flight (16:22-17:11, 03:48-04:28; the replacement 6,983 MB entry was created 04:28:21Z, `gh cache list`). The fourth, 49834551664 (created 15:35 on 12-16), had **no main push run in flight** (none was created between 04:55 and 16:22), so the entry was already gone for an extended window and an in-flight save does not explain it. Repo cache usage is 7.67 GB of 10 GB with one 7 GB disk entry, so a second generation cannot coexist. Also, `.bazelrc:23` already sets `--experimental_disk_cache_gc_max_size=100G` with `gc_idle_delay=10s`, and the job runs `bazel clean --expunge` right after the build, which may stop the server before GC ever runs, so a smaller cap may never take effect before the tar. Cause of the gap: **unproven** (eviction or replacement of the single entry is one hypothesis); Story 3.1.1a (logging) comes first and 3.1.1b is gated on what it shows.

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
S1 offline profile analysis + jest-concurrency read ──► (A/B confirm) ──► 1.1.1 weave off bazel job (subset and all)
                                                   └─ saving small ──► 1.1.3 jest/web split inside `bazel` ──► 5.1 shard layout
1.1.2 no expunge on PR (independent; cache saves only on main, can ship first)
3.1.1a cache state logging ─► 3.1.1b cap (gated on what 3.1.1a shows) ─► (3.3 remote-cache trial, owner-gated)
                                                              └► 5.2 shards skip restore (spike S5)
```

---

## Phase 0: Measure

### Epic 0.1: Make every claim re-checkable
**Goal**: one command reproduces the tables in section 1 and gates later stories.

#### Story 0.1.1: PR speed report
**As a** maintainer, **I want** a committed report of p50/p90/max wall and per-step medians for `bazel.yml` PR runs, **so that** each lever is judged on its own metric.
**Acceptance Criteria**:
- Reports wall (createdAt to last completedAt) and per-step p50/p90/max for the last N successful code-bearing runs, excluding docs-only runs (no `Build and test` step). Uses the latest attempt only (jobs API `filter=latest` / `run_attempt`, so a rerun such as 49952876896 does not report 126 min) and filters by job layout: pre-#2091 runs (serial coverage job) and post-#2091 runs (presence of `coverage (` jobs) are never mixed in one table.
  - *Given* the 17 pre-#2091 runs listed in section 1 as the input window, *When* `go run ./tools/ci/prspeed -workflow bazel.yml -n 17` runs, *Then* it reproduces the pre-#2091 table: wall p50 about 32 to 34 min (the plan's measured 32.0 for the job; the modeled 25.8 is a post-#2091 number and is not an acceptance target), 4 cold runs (49834551664, 49851895831, 49971670835, 49972640170), 5 `all` / 12 `subset`.
  - *Given* the first 10 merged post-#2091 runs, *When* `prspeed` runs on them, *Then* it prints their measured wall p50/p90/max, which replace the modeled 25.8 / 31.4 / 42.2 as the baseline before Epic 1 verification. State the p95 estimator used (max of 10, or pool 20): over 10 runs p95 is the maximum.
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
- Offline first (zero CI cost): from all 17 stored `bazel-profile` artifacts, compute per run the end time of the last non-weave action and the saving upper bound (profile end minus that), split by `mode`. Put the resulting range in this plan and restate the headline (section "Ranked levers") from it.
  - *Given* the 17 profiles, *When* the analysis runs, *Then* the plan states the saving range for `subset` and for `all` runs, replacing the 0.5 to 2 min estimate above with the measured one.
- Explain why only 2 of 4 jest shards run concurrently: read `--local_resources`, `--local_test_jobs`, test `size` defaults and memory settings in `.bazelrc`, `web-app/BUILD.bazel` and `tools/bzl/bun/bun.bzl` (none sets a `cpu:` tag or `resource_set` today).
  - *Given* the reading, *When* S1 reports, *Then* it says whether more shards could run once the weave is gone.
- Then confirm one number on CI with warm-cache pairs only (log `Set up Bazel` under or over 30 s; discard cold pairs): a throwaway draft PR re-runs one fixed `session/`-only diff three times with and without `//:stapler-squad` in the `bazel` job's target file, and compares the end time of the last non-weave action. Three pairs on shared runners cannot resolve a difference under about 2 min, so the offline analysis is the primary evidence.
  - *Given* the pairs, *When* compared, *Then* `profile.gz` has no `OtelWeaveHermetic` event in the filtered runs and the `Build and test the affected graph` saving is reported as a range, not a p50 point.
- Decision rule (replaces the fixed 8.0 min threshold): go to Story 1.1.1 as the main lever if the measured subset saving is at least 3.0 min; if it is between 1.0 and 3.0 min, still ship 1.1.1 (low risk, also covers `mode=all`) but treat Story 1.1.3 (jest/web split) as the lever that reaches the p50 target; under 1.0 min, keep the weave on subset runs and go straight to 1.1.3. Select p50 (1.0 min) and expunge (0.5 min) cannot reach the target on their own.
**Files**: none merged (spike branch only).
##### Task S1a: offline profile analysis of the 17 artifacts (S)
##### Task S1b: jest-concurrency read (XS)
##### Task S1c: warm-pair A/B on CI to confirm one number (S)

#### Story 1.1.1: `-builds-exclude` flag and workflow wiring
**As a** PR author, **I want** the `bazel` job to skip the woven binary that the guards shard already builds, **so that** the job's critical path no longer includes the weave. The saving is a range from S1 (about 0.5 to 2 min on `subset` runs by the profile re-reading, up to 5.6 min only if freed CPU lets more jest shards run); it is not assumed to meet the p50 target by itself.
**Acceptance Criteria**:
- `affected-targets` gains `-builds-exclude //:stapler-squad` applied to `-builds-out` only; `affected.txt` and the gates are unchanged.
  - *Given* seeds whose rdeps include `//:stapler-squad` and `//server:server_test`, *When* run with the flag, *Then* `affected-builds.txt` lacks the first, keeps the second, and `affected-gates.txt` still has `smoke=true`.
- If the filtered file has no `//` lines, the step reports "nothing for the bazel job" and succeeds instead of passing an empty pattern file.
  - *Given* a diff whose only buildable result is `//:stapler-squad`, *When* the step runs, *Then* it exits 0 with the notice and the guards shard still runs `Release-shaped smoke`.
- Push and dispatch still build `//...` (weave included) so main keeps full coverage. On PRs, `mode=all` builds `//... -//:stapler-squad` instead of `//...`: the weave is coverage-neutral there too (smoke is on in `all` mode via `Gates()`, and no Linux test depends on `//:stapler-squad`), and the five `all` runs have the slowest `bazel` jobs (27.9, 11.3, 24.9, 19.2, 24.9 min).
  - *Given* a push to main, *When* the job runs, *Then* the step's target is `//...`.
  - *Given* a PR run with `mode=all`, *When* the job runs, *Then* the target is `//... -//:stapler-squad` and the guards shard still runs `Release-shaped smoke`.
- Success metric (conditional on S1): over 10 PR runs after merge, `bazel` job p50 drops by at least the S1 range's low end; the profile has no weave on `mode=subset` runs and no weave on `mode=all` PR runs (the "no weave" check is not applied to push or dispatch runs, where it must remain). `Release-shaped smoke` ran and passed in every run where `smoke=true`. The earlier "at most 19 min" target is withdrawn until S1 sets it.
- PR body notes: a weave failure now shows only in `coverage (guards)` (still blocking via `bazel-coverage`), and a transient weave infra failure needs a shard rerun, not a `bazel` rerun. The smoke step keeps its inner 10 min `CI-BUDGET-EXCEEDED` timeout (max seen 6.8 min).
**Files**: `tools/ci/affected-targets/main.go`, `tools/ci/affected-targets/affected_test.go`, `.github/workflows/bazel.yml`, `docs/reference/ci-job-budget.md`.
##### Task 1.1.1a: flag + unit tests incl. mutation check (S)
##### Task 1.1.1b: workflow step edit + empty-file branch + `mode=all` exclusion (S)

#### Story 1.1.3: split jest and `//web-app` into their own leg (fallback lever, if S1 shows a small saving)
**As a** PR author, **I want** jest and Go work not to share the 4-vCPU `bazel` job, **so that** the job's critical path is the longer of the two instead of their sum.
**Acceptance Criteria**:
- The `bazel` check name is unchanged; `//web-app` targets run in a separate leg (matrix shard or job) that the required `bazel` result aggregates, with no `continue-on-error` and no gate removed.
  - *Given* a PR touching both Go and `web-app/`, *When* the run finishes, *Then* the Go leg's profile has no `Testing //web-app:jest` events, the jest leg has no Go compile, and `bazel` is green only if both are.
- Peak concurrent jobs per PR run (all workflows) stays at or under 20, re-counted with `tools/ci/count-pr-checks.py`; the extra leg's fixed cost (setup 3.0 min, select 1.0 to 2.3 min) is measured against the saving before adoption.
  - *Given* 10 PR runs after merge, *When* `prspeed` reports, *Then* `bazel` p50 and wall p50 fall by more than the added fixed cost, else revert.
- Do not start before S1 reports; if S1's saving is at least 3.0 min, defer this story until the 1.1.1 result is in.
**Files**: `.github/workflows/bazel.yml`, `docs/reference/ci-job-budget.md`.
##### Task 1.1.3a: split, aggregate, job-count check (S)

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
- `Builds` evaluates the rdeps once, which also removes the duplicate expression. `--output=label_kind` is not enough: it carries no tags, so the `except attr(tags, manual, ...)` in `bazelGraph.Builds` ([main.go:176-180](../../../tools/ci/affected-targets/main.go)) cannot be reproduced in Go from it. Use `--output=streamed_proto` (or `xml`) and read tags and kind in Go, or keep the `except` inside one query.
  - *Given* the replay of 28 merged PRs recorded in ci-job-budget.md, *When* old and new selectors run on each diff, *Then* `affected-builds.txt` is identical for all 28, including no `manual`-tagged target appearing.
- The 28-PR replay has no committed harness today (`tools/ci/compare-affected` compares against the legacy selector; `e2eslice/replay.go` replays e2e spec selection; the 28-PR replay is described only in ci-job-budget.md). Task 2.1.1a includes building that harness, or names an existing one in its PR.
**Files**: `tools/ci/affected-targets/main.go`, `tools/ci/affected-targets/affected_test.go`, `.github/workflows/bazel.yml` (artifact path), and the replay harness.
##### Task 2.1.1a: timing + stderr + single-query builds (proto or xml output) + replay harness (M)

#### Story 2.1.2: pick the cause from data
**Acceptance Criteria**:
- After 10 subset runs carrying timing, the cause is stated as H1, H2, H3 or H4 with the per-query seconds that support it, appended to this plan.
  - *Given* 10 subset runs, *When* the slowest query exceeds 120 s, *Then* the log either shows repository fetch lines (H1) or does not (not H1); the note says which.
##### Task 2.1.2a: read the timing artifacts and write the verdict (S)

#### Story 2.2.1: apply the matching fix (one of)
**Acceptance Criteria**:
- H1: main's job runs `bazel fetch //...` (or the query once) before the repository-cache save; PRs then read it. H2: `--host_jvm_args=-Xmx` raised for CI only. H3: the query gets `--lockfile_mode=error`.
  - *Given* 10 subset PR runs after the fix, *When* `prspeed` reports select seconds, *Then* p90 is at most 60 s in the `bazel` job (was 774 s p95) and max under 180 s.
- H3 caveat: `--lockfile_mode=error` on the query makes a stale lockfile an error, the selector fails, and the step falls back to `mode=all`, so a speed fix could become a regression.
  - *Given* the same 10 runs, *When* `prspeed` counts `mode=all`-by-fallback runs, *Then* the count is unchanged from the pre-fix window.
**Files**: `.github/workflows/bazel.yml`, `.bazelrc` (CI-scoped only) or `tools/ci/affected-targets/main.go`.
##### Task 2.2.1a: implement the one matching fix (S)

#### Story 2.3.1: contingency, graph snapshot from main (only if 2.2.1 leaves p90 above 60 s)
**Acceptance Criteria**:
- `push` on main uploads a reverse-dependency dump (`bazel query --output=streamed_proto //...`) as an artifact; PR select reads it and falls back to the live query when the diff touches any `BUILD.bazel`, `*.bzl`, `MODULE.bazel*` or the snapshot is older than the base.
  - *Given* a diff of two `.go` files and a snapshot of the base commit, *When* select runs, *Then* it finishes in under 15 s and equals the live query's output.
  - *Given* a diff that edits `session/BUILD.bazel`, *When* select runs, *Then* it takes the live path.
- The PR jobs that download the main-run artifact need `actions: read` added to their permissions (the `bazel` job has `contents: read, pull-requests: read` today), including shard jobs if they read it.
**Files**: `tools/ci/affected-targets/graphdump.go`, `tools/ci/affected-targets/affected_test.go`, `.github/workflows/bazel.yml`.
##### Task 2.3.1a: snapshot writer + reader (M)
##### Task 2.3.1b: staleness and fallback tests (S)

## Phase 3: Keep the disk cache present

### Epic 3.1: stop cold runs

#### Story 3.1.1: log cache state, then reduce the entry
**Acceptance Criteria**:
- Each run prints restore result, key, size, and `gh cache list` for the family before the build, so a cold run is explainable from its own log.
  - *Given* a run that restores nothing, *When* the log is read, *Then* it names the missing key and the newest existing key (or none) and the main runs in flight.
- Task 3.1.1b (cap) is gated on what 3.1.1a's logging shows: the fourth cold run (49834551664) had no main push in flight, and `.bazelrc:23` already sets `--experimental_disk_cache_gc_max_size=100G`, so a smaller cap may never run GC if `clean --expunge` stops the server before the tar. Do not ship a cap on the in-flight-save theory alone.
- On main, cap the disk cache before the save (`build:ci --experimental_disk_cache_gc_max_size`, chosen from Story 3.1.2's size data) so two generations fit in 10 GB.
  - *Given* main saved twice in a row, *When* `gh cache list` runs, *Then* two disk entries exist and total usage is at most 9 GB, and the saved entry's size (not just the flag value) is at or under the chosen cap.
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
- Do this only after 1.1.1 (or 1.1.3) and 2.2.1 land and the `bazel` job p50 is measured below the integration shard p50 (18.5); otherwise the `bazel` job still gates wall and this story cannot move it.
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

Wall figures are modeled on the 17-run window (n = 17; 12 `subset`, 5 `all`). **Modeled, not measured; S1, 2.2.1 and 3.1.1 replace each assumption with a run metric.** The first draft's L1 (-5.6 min p50, "weave removal relieves 80% of the weave's duration") is withdrawn: jest shards run two at a time, so the non-weave chain bounds the saving (Finding A). Rank 1 is restated as the reviewer's re-model, replaying the 17 runs with the saving applied to `subset` runs only (baseline in that model: 24.9 / 31.2 / 37.2 without queue):

| L1 saving on `subset` runs | Wall p50 / p90 / max |
|---|---|
| 5.6 min (first-draft assumption; needs freed CPU to run more than two jest shards) | 21.6 / 27.9 / 33.5 |
| 2 min | 24.3 / 29.2 / 35.2 |
| 1 min (about the profile upper bound for 2 of 3 subset profiles) | 24.9 / 30.2 / 36.2 |

At the likely saving (1 to 2 min) p50 is borderline and max exceeds 35. Extending L1 to `mode=all` (`//... -//:stapler-squad`) adds an unmodeled saving on 5 of 17 runs; S1 measures it.

| Rank | Lever | Wall effect | Runner-min change per PR | Risk | Verification (run metric) |
|---|---|---|---|---|---|
| 0 | PR #2091 shards (in flight) | modeled 25.8 / 31.4 / 42.2 (was 32.0 / 49.3 / 57.4); re-baseline on measured post-#2091 runs | +10 (setup and select repeat per shard) | low | `prspeed` wall over 10 runs |
| 1 | 1.1.1 weave off the PR `bazel` job (subset and `all`) | range per table above, set by S1; **not** assumed to meet p50 under 25 | about -5 to -8 (weave stays once, in smoke) | low-medium (S1 gates it) | `bazel` job p50 falls by at least S1's low end; no `OtelWeaveHermetic` in `subset` and PR-`all` profiles; smoke ran and passed |
| 1b | 1.1.3 jest/web split (only if S1 shows a small saving) | replaces rank 1 as the lever for the 4-vCPU contention; modeled after S1 | + one fixed cost (setup 3.0, select) | medium | `bazel` p50 and wall p50 fall by more than the added fixed cost |
| 2 | 1.1.2 no expunge on PR | -0.4 to -1.2 min on `bazel` (step p50 0.5, p95 1.2) | -0.5 | very low | step shows `skipped` on PR runs |
| 3 | 2.1 to 2.3 select at or under 1 min | mostly tail: p50 select is 1.0, so p50 gain is small; p90/max gain up to about 4 min | -4 (3 shards x 1.3 plus bazel job) | medium (cause unproven) | `prspeed`: select p90 at most 60 s, max under 180 s over 10 subset runs |
| 4 | 3.1 stop cold runs | tail only (about 1 in 4 runs, 10 to 15 min each when cold) | -5 per cold run | low-medium | 0 cold runs while main in flight; hit rate at least 90% |
| 5 | 5.1 split integration shard | **only reachable after the `bazel` job shrinks below the shard p50s** (race 15.6, integration 18.5, guards 15.4); until then wall is bounded below by `bazel`. Helps only runs where a shard is the longest leg (5 of 17, four of them `integration`) | +5.4 (one more fixed cost) | low (job count) | integration shard p50 at most 14, and wall falls where a shard was the longest leg |
| 6 | 5.2 shards skip restore (spike) | same condition as rank 5; effect depends on race/integration slowdown (x1.0 to x2.0) | -9 | medium (spike decides) | per-shard step p50 vs the 3.0 min saved |
| 7 | 3.3 remote cache | not modeled | not modeled | owner-deferred | trial numbers; removes 3.0 min restore if the proxy hit rate holds |

The earlier cumulative wall column (20.2 / 27.7 / 34.7 after rank 1 down to 13.8 to 19.9 at rank 6) is withdrawn: it inherited the 5.6 min assumption, and rows 5 and 6 claimed 15.2 and 13.8 to 19.9 from shard changes alone while the plan itself had the `bazel` job at about 19. Neither success target (p50 under 25, p95 under 35) is claimed as met until S1 reports and, after that, until `prspeed` shows it on measured post-#2091 runs; the p95 estimator over 10 runs is the maximum (pool 20 to get a real p95). Whole-PR green is bounded below by `Bazel e2e` (p50 24.1).

## Effort estimate

Bands and weights INFERRED (ESTIMATION.md); recalibrate after the first implementer run. Output share assumed 12% for code tasks, 8% for spikes and reports.

| Story | Tasks | Class | Raw tokens | Output share | CU (approx) | Wall-clock blocker |
|---|---|---|---|---|---|---|
| 0.1.1 prspeed | 2 | S + S | 110k | 12% | 170k | none |
| S1 weave spike (offline profiles, jest read, warm-pair A/B) | 3 | S + XS + S | 80k | 8% | 115k | CI runs: 6 PR runs (draft PR, 3 warm pairs) |
| 1.1.1 exclude flag | 2 | S + S | 100k | 12% | 155k | 10 PR runs to verify |
| 1.1.3 jest/web split (contingent on S1) | 1 | S | 60k | 12% | 90k | 10 PR runs to verify |
| 1.1.2 no expunge | 1 | XS | 20k | 10% | 30k | 2 runs |
| 2.1.1 selector instrumentation | 1 | M | 120k | 12% | 185k | 10 subset PR runs to collect |
| 2.1.2 verdict | 1 | S | 40k | 8% | 55k | after the 10 runs |
| 2.2.1 fix | 1 | S | 60k | 12% | 90k | 10 runs |
| 2.3.1 graph snapshot (contingent) | 2 | M + S | 200k | 12% | 310k | 10 runs |
| 3.1.1 / 3.1.2 cache | 3 | XS + S + S | 130k | 10% | 190k | observe across main pushes (cold runs are intermittent) |
| 3.3.1 remote-cache trial | 1 | M | 100k | 10% | 150k | owner decision first |
| 5.1.1 shard split | 1 | S | 60k | 12% | 90k | 10 runs |
| 5.2.1 skip restore | 1 | S | 60k | 8% | 85k | 5 PR runs |
| **Total** | 20 | | about 1.14M raw | | about 1.7M CU raw, about 2.6M with the 1.5x verification multiplier | |

Size band: Medium (0.5 to 3M CU), informational. Critical path in agent waves: wave 1 = 0.1.1 + S1 + 2.1.1 + 3.1.1a in parallel (disjoint files except `bazel.yml`, so serialize edits to that file: 3 PRs, one per story); wave 2 = 1.1.1 (or 1.1.3) after S1; 1.1.2 is independent (cache saves only on main) and can ship in wave 1; wave 3 = 2.1.2 / 2.2.1 after data; wave 4 = 5.x after waves 2 and 3. Overrun checkpoint: pause and report if spend exceeds 25% over the table for completed stories (about 0.3M CU at the half-way point).

Wall-clock blockers (CI, not agent speed), with owners: collecting 10 PR runs per verification (Tyler's normal PR flow); S1's six draft-PR runs; the main-push windows for Story 3.1; owner decisions in Unresolved Questions (Tyler); the e2e definition question.

## Owner constraints honored

No gate weakened, failures stay blocking, check names `bazel` / `bazel-coverage` / `pr-guards` unchanged; cost is reported as runner-minutes beside wall; every claim cites a run id, a log or a command; remote cache stays deferred until the owner answers; PR concurrency rule of 20 jobs is re-checked wherever a job is added.
