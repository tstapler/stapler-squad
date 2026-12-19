# bazel-pr-speed: cut PR wall time on the Bazel CI

Complexity: 2

## Goal
Reduce time-to-green for a typical Go PR on `.github/workflows/bazel.yml` without weakening any gate or changing required check names (`bazel`, `bazel-coverage`, `pr-guards`).

## Baseline (run 49972640170, PR, success)
- `bazel-coverage` 52 min serial: select 4.5, race 22.4, services integration 8.4, MCP 6.3, release smoke 5.8, delivery guards 3.3.
- `bazel` 37 min: build+test affected 26.6, select 6.7, freshness gates 1.5, disk free+stop 1.2.
- Both run in parallel; the critical path was `bazel-coverage`.

## Already in flight
PR #2091 (branch ci/bazel-pr-speed-2): splits `bazel-coverage` into 3 parallel shards (race, integration, guards) behind an aggregator job named `bazel-coverage`. Expected wall about 28 min.

## Candidate levers to plan (evaluate, rank by saved minutes per risk)
1. `affected-targets` select costs 4.5-6.7 min and is repeated in every job/shard. Shared select job with outputs/artifact, or a faster path (prebuilt tool, cached analysis).
2. Remote or shared cache for PRs (disk cache is saved only by the `bazel` job; `bazel-cache-proxy-trial.yml` exists). Remote cache was deferred by the owner; see project_plans/bazel-conversion/implementation/ci-cutover-plan.md.
3. Race shard (22 min) scope or sharding: split server/ and session/ across two shards.
4. The `bazel` job's 27 min build+test of the affected graph: targets, test sharding, action cache hits.
5. Runner sizing (larger GitHub runners) and the cost trade-off.
6. Fixed overhead: checkout (blobless), setup-bazel caches, disk-free steps.

## Constraints
- No gate weakened; failures stay blocking. Required check names unchanged.
- Cost is a priced tradeoff, report runner-minutes alongside wall minutes.
- Measure from real runs (gh run view timings), not estimates.

## Success
Typical Go PR time-to-green p50 under 25 min, p95 under 35 min, measured over 10 PR runs after the changes land.
