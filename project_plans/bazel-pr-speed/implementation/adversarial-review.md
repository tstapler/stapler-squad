# Adversarial Review: bazel-pr-speed

**Date**: 2026-12-17
**Verdict**: BLOCKED (2 narrow, doc-level blockers; 10 concerns; 6 minors)

Scope: `plan.md` against `requirements.md`. Read-only on code. Method: re-pulled the jobs API for the 17 code-bearing `bazel.yml` PR runs since 2026-12-16T15:00Z, downloaded 5 `bazel-profile` and 17 `bazel-bep` artifacts, read `bazel.yml`, `affected.go`, `main.go`, `BUILD.bazel`, `bazel-e2e.yml`, `.bazelrc`. Scratch scripts and raw data are in the reviewer scratchpad, not committed.

Stories 0.1.1 (after the AC fix), 1.1.2, 2.1.1 and the S1 spike are safe to start while the blockers are repaired; the blockers concern what the plan claims, not what it asks the first stories to do.

## What held up (VERIFIED)

- Job and step timings. Recomputed from the jobs API: `bazel` job p50 24.9 (plan 24.9), `Build and test` p50 13.2 (plan 13.1), `Set up Bazel` about 3.0 warm, expunge step 0.5 p50, coverage-job steps (select 2.3, race 7.7, services 8.4, smoke 4.2, guards 3.5) all match. 4 of 17 runs are cold (49834551664, 49851895831, 49971670835, 49972640170). Select max 17.1 min in 49933786265 and 12.9 in 49894267573 match.
- Plan's wall model reproduces: my max(race, integration, guards, bazel) over the 17 runs gives p50 24.9 / p90 31.2 / max 37.2 (plan 25.8 / 31.4 / 42.2 with queue). `bazel` is the longest leg in 12 of 17 runs.
- Weave dominance: profile of run 49957206171 has critical path 488.8 s, of which `OtelWeaveHermetic stapler-squad` is 464.4 s (plan: 489 / 464). Weave is the top critical-path component in all 5 profiles I pulled.
- Cache facts: 7,715,206,536 bytes active, one 6.81 GiB `disk-Bazel-...` entry created 2026-12-17T04:28:21Z; repo owner type `User`. The "3 of 4 cold runs started while a main push run was in flight" holds for 49851895831, 49971670835, 49972640170 (push runs 49845162327 16:22-17:11 and 49970568403 03:48-04:28).
- e2e p50 about 24 (plan 24.1; I get 23.5 over 16 runs), Lint p50 about 12.9 (plan 12.3).
- Effort table arithmetic: 17 tasks, 1,060k raw, about 1.6M CU, about 2.4M with x1.5.
- **Coverage claim for lever 1 holds.** `grep` over every `BUILD.bazel` and `.bzl` finds `//:stapler-squad` only in `macos/BUILD.bazel:25` (`infoplist_test` data, macOS-only) and `tools/bzl/windows/BUILD.bazel:34,73` (`manual` cross targets). `tests/e2e/BUILD.bazel` has no binary dep (`tools/bzl/e2eslice/gen.go:118` forbids one). `bazel-e2e.yml:165`, `bazel-macos.yml`, `bazel-determinism.yml` and the upgrade canary each build the binary themselves; none consumes an artifact from the `bazel` job. `smoke=true` in all 17 runs' `affected-gates.txt`, and `Gates()` computes it from `res.Builds` (`affected.go:325-350`), so filtering only the `-builds-out` file (as the plan specifies, with a test asserting `smoke=true` survives) keeps the guards shard's smoke step on. The `//server/web:dist_staged`, `ent_gen` and `gen_go` deps of the weave stay in the builds list on their own when their sources change.
- Gates and names: no story removes a step from a required path, adds `continue-on-error`, or renames `bazel`, `bazel-coverage` or `pr-guards`. Nothing in the repo keys on the shard names `coverage (...)` (grep), so Story 5.1.1's new leg names are safe. `CLAUDE.md:212` confirms the three required names.

## Blockers

- [ ] **The plan's headline (both targets "modeled as met after rank 1", L1 = -5.6 min p50) is contradicted by the profiles it cites, and S1's 8.0 min threshold and the whole ranked table inherit it.** The plan's own bound is "slowest jest shard (p50 310 s)", but jest shards run two at a time, so the non-weave chain is the sum of a pair. From the profiles (seconds from build start; weave = `OtelWeaveHermetic`):

  | run | mode | jest chain ends | weave ends | profile ends | upper-bound saving from dropping weave |
  |---|---|---|---|---|---|
  | 49957206171 | subset | 491 | 515 | 545 | about 25-50 s |
  | 49950904121 | subset | 477 | 546 | 565 | about 65 s |
  | 49936033501 | subset | 743 | 767 | 793 | about 25-50 s |
  | 49894655855 | all | 1117 | 1138 | 1142 | none (lever does not apply) |
  | 49927824365 | all | 1116 | 1139 | 1141 | none (lever does not apply) |

  In 49957206171 jest shards 1+3 and 2+4 chain to 450 s by themselves (`Testing //web-app:jest` events: 38-181, 181-488, 38-247, 247-491). Weave is the longest chain by Bazel's accounting only because everything else ends 20-70 s before it. Unless freeing the weave's CPU lets more than two jest shards run (nothing in `.bazelrc`, `web-app/BUILD.bazel` or `tools/bzl/bun/bun.bzl` explains why only two run at once), the saving is about 0.5-1.2 min, not 5.6.

  The model also credits the saving to all runs, but the lever does nothing for `mode=all` runs (5 of 17: 49851895831, 49858867199, 49894655855, 49914168720, 49927824365; `Gates()` keeps `//...`). Replaying my model: saving applied to subset runs only is 21.6 / 27.9 / 33.5 at 5.6 min, 24.9 / 30.2 / 36.2 at 1 min, 24.3 / 29.2 / 35.2 at 2 min. At the likely saving the p50 target is missed or borderline and the max is over 35.

  Fix before sign-off: (1) compute the saving offline from all 17 stored `bazel-profile` artifacts (zero CI cost; the method above), put the range in the plan, and restate the headline; (2) set S1's threshold from that range instead of 8.0; (3) say which other lever reaches p50 under 25 if S1's stop rule (under 2.0 min) fires, because select p50 (1.0) and expunge (0.5) cannot; (4) add a lever for the actual constraint, the 4-vCPU `bazel` job running jest and Go work together (requirements lever 4, test sharding and target scope, currently gets only the weave exclusion). Splitting jest and `//web-app` into their own leg behind the existing `bazel` name is the obvious candidate.

- [ ] **Story 0.1.1's acceptance criterion cannot be satisfied.** It asks `prspeed -n 17` to print a wall p50 "within 0.5 min of the post-#2091 model in section 1.1 (25.8)". The 17 runs predate #2091 (serial coverage job). Measured wall p50 for them is about 32-34 (my jobs-API recomputation; plan section 1.1 says 32.0 for the job). A measuring tool prints 32, not the modeled 25.8. Also `gh run view` on 49952876896 reports 126 min because of a rerun, so the tool must use the latest attempt only (jobs `filter=latest`, `run_attempt`), and must key on layout (presence of `coverage (` jobs) to avoid mixing pre- and post-#2091 runs. Rewrite the AC to reproduce the pre-#2091 table (p50 about 32, 4 cold runs, 5 `all` / 12 `subset`) and add a layout filter.

## Concerns

- [ ] **Rows 5 and 6 of the ranked table are unreachable.** Wall is at least the `bazel` job. After ranks 1-4 the plan itself has the job at about 19 (Story 1.1.1 metric) and wall 18.9; row 5 then claims 15.2 and row 6 13.8-19.9 from shard changes alone. Shard work only helps runs where a shard, not `bazel`, is the longest leg (5 of 17 in my model, four of them `integration`). Recompute rows 5-6 or state the conditional.
- [ ] **`mode=all` PRs get nothing and are the slowest `bazel` jobs.** The five `all` runs have `bazel` job durations 27.9, 11.3, 24.9, 19.2, 24.9 (three are at or above the 24.9 p50). Smoke is on in `all` mode (`Gates()` `on()`), so building `//... -//:stapler-squad` on PRs is equally coverage-neutral. Either extend Story 1.1.1 or say why not. Its success metric "profile has no weave" must be restricted to `mode=subset` runs or it fails by design.
- [ ] **Why only 2 of 4 jest shards run concurrently is unexplained**, and it is the larger fixed block of the step (7.5 of 9.1 min in 49957206171). No `--local_test_jobs`, `cpu:` tag or `resource_set` appears in the repo. Add a spike (read `--local_resources`, test size `large` defaults, memory) before or inside S1.
- [ ] **Cold-run mechanism does not fit all the evidence, so Story 3.1.1b (cap for two generations) is premature.** The fourth cold run, 49834551664 (created 15:35), had no main push run in flight: the push list shows none created between 04:55 (a failed run) and 16:22 on 12-16. So the entry was already gone for an extended window, not only during an in-flight save. Also `.bazelrc:23` already sets `--experimental_disk_cache_gc_max_size=100G` with `gc_idle_delay=10s`; the job runs `bazel clean --expunge` right after the build, so a smaller cap may never get to run GC before the tar. Do 3.1.1a (logging) first and gate 3.1.1b on what it shows; make the AC check the saved entry's size, not just the flag.
- [ ] **Story 2.1.1 AC "single query with `--output=label_kind`, filter in Go" drops the `manual` exclusion.** `label_kind` output carries no tags; `except attr(tags, manual, ...)` in `bazelGraph.Builds` (`main.go:176-180`) cannot be reproduced in Go from it. Use `--output=streamed_proto`/`xml` or keep the `except` inside one query.
- [ ] **The 28-PR replay used as the equality check has no committed harness and no task builds it.** `tools/ci/compare-affected` compares against the legacy selector; `e2eslice/replay.go` replays e2e spec selection. The 28-PR replay is described only in `docs/reference/ci-job-budget.md`. Task 2.1.1a (M) should include the harness, or the AC should name an existing one.
- [ ] **H3 fix (`--lockfile_mode=error` on query) can convert a speed fix into a regression.** If the lockfile is stale for any reason the selector errors, the step falls back to `mode=all`, and the PR runs the full graph. Add to the 2.2.1 AC: `mode=all`-by-fallback count over the 10 runs is unchanged.
- [ ] **S1 as designed cannot measure the effect it must detect.** Three pairs of draft-PR runs on shared runners (24% cold, select 1-17 min) against a 2.0 min stop rule is within the noise. Use the offline profile analysis first (blocker 1), then use S1 only to confirm one number (end time of the last non-weave action), and require warm-cache pairs (log `Set up Bazel` under or over 30 s and discard cold ones).
- [ ] **p95 over 10 runs is the maximum.** The success criterion says p95 under 35 over 10 runs. State the estimator (max of 10, or pool 20), because with 12 subset runs the 37.2 and 42.2 maxima in the plan are single points.
- [ ] **Post-#2091 numbers are modeled and #2091 is still open** (`gh pr view 2091`: OPEN; its first runs, 49984337245 and 49984361316, are cancelled or empty). The plan acknowledges this in section 1.1; add a gate: re-run `prspeed` on the first 10 merged runs and re-baseline before Epic 1 verification.

## Minors

- Section 1.1 says "over 18 runs" for the `bazel` job; the window has 17.
- Section 1.3 says 6 `all` runs; the `affected-gates.txt` artifacts show 5 `all` and 12 `subset` for the 17 code runs.
- Dependency graph chains 1.1.2 after S1 and 1.1.1; it is independent (cache is saved only on main via `cache-save: ${{ github.ref == 'refs/heads/main' }}`) and could ship first. The step's `if` is correct as written.
- "Status: Ready for implementation" while Stories 1.1.1 and 3.3.1 are blocked on owner answers; say "ready for S1, 0.1.1, 1.1.2, 2.1.1".
- Story 2.3.1 downloads a main-run artifact from a PR job; the `bazel` job's permissions are `contents: read, pull-requests: read`, so `actions: read` must be added (and the shard jobs if they read it).
- A weave failure now shows only in `coverage (guards)`, which feeds the required `bazel-coverage`; that is still blocking. A transient infra failure in the weave now needs a shard rerun, not a `bazel` rerun; note it in the 1.1.1 PR body. The smoke step keeps its inner 10 min `CI-BUDGET-EXCEEDED` timeout (max seen 6.8 min).
