# Path to a 10-minute PR: final recommendation

Confidence labels: VERIFIED = measured or read in repo/gh by a research or critique pass. INFERRED = estimate, not measured. Nothing here was re-measured by the synthesis step.

## 1. Diagnosis

### Where time went (minutes, PR time-to-green)

| Period | Time | What changed | Label |
|---|---|---|---|
| Apr 2026 | ~5 (build 4.5, lint 1.1, mcp 4.1, parallel) | No e2e on PRs | VERIFIED |
| Jun 2026 | ~10.5 (Go `Test` job 488s) | Test/package growth | VERIFIED |
| Jul-Aug | 14 (build), lint 12.7, mcp 13.7 | Jest in lint, dupl/jscpd gates | VERIFIED dates, causes INFERRED |
| Oct-Nov (legacy) | p50 45 (e2e 33 of it) | Bun e2e on PRs, 5-10 shards, slowest shard 31.6 | VERIFIED |
| Nov-Dec (Bazel) | 25-31 (run 50195088765: bazel 25.8, coverage-integration 27.3, e2e 20.8, lint 16.5) | Bazel cutover, woven binary, full-graph | VERIFIED |

So the "<10 min" era was the pre-e2e, pre-Bazel era. The loss was e2e on PRs, suite growth, then Bazel jobs that run under several configs and rebuild a woven binary three times.

### Owner's question: source builds to cache, or cache size?

Answer: neither is the main lever; the dominant cost is a first-party action plus per-job rebuilds under different Bazel configs. Evidence:

- Third-party builds (tmux, zig/ghostty wasm, bun, node, protoc) cost ~0 min on a typical PR: they are repository-cache hits or off the PR path (VERIFIED, thirdparty report). Zig fetch (420-461s) is concurrent. Extracting them saves 0-3 min on cold runs only.
- The warm cache already works: 53% action hits, build step 1119s warm vs 1493s cold (VERIFIED, BEP). Warm saves only 25%.
- `OtelWeaveHermetic //:stapler-squad`: 174-690s (median 478s), critical path in all 17 profiles, never hits on a PR, runs 3x per PR (bazel job, guards smoke 284-503s, e2e build 311s) (VERIFIED). It is first-party, so it cannot be a published prebuilt.
- Integration shard (27.3 min, the real long pole): tests are under 100s; the rest is cold compile under `--config=integration`/`--config=race`, which cannot hit main's default-config cache (VERIFIED log; the no-hit reasoning is INFERRED). Native `go test -tags integration` adds 245s of its own build.
- Cache size is a real but secondary problem: 10.475 GB used, over the 10 GB cap; one 6.15 GB Bazel entry plus 2.64 GB of Go caches (VERIFIED). 12 of 30 `bazel` jobs restored nothing (VERIFIED); hit 18.1 min vs miss 23.0 (VERIFIED). Eviction as the cause is INFERRED. Restore costs 2.2-4.1 min in each of 5 jobs (VERIFIED).
- Fixed overhead in the `bazel` job is ~7 of 25.8 min (restore 2:44, gates 0:42, checks 1:05, expunge 2:07 which is waste on PRs) (VERIFIED).
- Both profiled runs were `//...` (mode=all). A typical PR may select far less (plan says 0-269 targets); p50 selection was never measured (gap).

## 2. Target topology and budget

All jobs parallel. Required checks stay named `bazel`, `bazel-coverage`, `pr-guards` (VERIFIED branch protection). Every new job must roll up into the `bazel-coverage` aggregator via `needs` with an explicit result check, else a skipped job reads as green.

| Job | Change | Budget (min, INFERRED) |
|---|---|---|
| select (new, optional) | selector once; keep failure propagation | 1.5 (gain on critical path only 0-1) |
| bazel | remote-cache read (no tarball restore), no expunge on PR, weave excluded explicitly, jest `cpu:2` | 0.3 setup + 7-9 build/test + 1 gates = ~9-10 |
| coverage-integration | MCP handshake into Bazel target (`local`/`no-sandbox`), remote-cache read, main warms integration config | ~9-11 |
| coverage-guards | smoke on woven binary only when woven inputs affected; otherwise skip | ~8 |
| coverage-race | unchanged, 25-min cap kept | 3.5 |
| e2e | Playwright cache; woven binary built once with smoke folded in; later 3 shards | 15-17 now; ~10-11 after sharding |
| gates (lint, not required) | split golangci-lint from the rest | ~7-8 |

Honest numbers: p50 11-13 min once the remote cache and the integration fix land; p50 about 10 only if e2e sharding and weave GOCACHE also land. p95 is 15-20 min (cache outage/miss adds ~5 min to `bazel`). Cold-miss is currently ~40% of runs, so it is p50-relevant until the cache work lands.

## 3. Ranked rollout

Savings are critical-path minutes (INFERRED unless marked). Runner-min delta is per PR.

1. **Free wins** (low risk). Gate "Free disk + expunge" to main (VERIFIED waste, 127s on `bazel`); Playwright browser cache keyed on version from `tests/e2e/bun.lock`, saved from main only; jest `cpu:2` (or `--maxWorkers=1` with 8 shards; do not mix `cpu:2` x 8 on a 4-vCPU runner). Saves 2-4 on bazel/e2e. Runner-min -5. Metric: step durations, jest wait in profile (134s today). Owner decision: none.
2. **Measure before building** (low risk, enables everything). (a) `aquery` output size by mnemonic (plan story 3.1.2). (b) Two-run remote-cache trial: write from a main run, read from a PR run, record full-graph remote hit count. (c) Confirm `prune-actions-caches.py` fires (its 7.5 GB target is below actual 10.5 GB). (d) Check why goreleaser ran on #2101 (go.mod/go.sum triggers). Saves 0 directly; decides steps 3-5.
3. **Remote cache, main writes, PRs read-only, forks uncached** (medium; the critique's reordering: this goes first among structural steps). Removes the quota problem and the 92-164s tarball restore in every job. Configs `ci-cache-read`/`ci-cache-write` already exist (.bazelrc:50-67, VERIFIED). Add `--remote_upload_local_results=false` on PRs; tag network/env-dependent actions (modcache, `external` tests) `no-remote-cache`. Saves 2-3 per job plus removes the cold-miss mode (+5 on bazel). Runner-min -10 to -18. Metric: hit rate, restore time. Owner decision: backend (see section 6). Prefer R2/BuildBuddy with a read-only key over onyx: onyx is a personal machine, adds a tailnet path from PR-executing runners and is a single point of failure.
4. **Integration shard** (medium). Move the native MCP handshake into a Bazel target (-245s; needs `local`/`no-sandbox` plus same assertions, so not cacheable). Main builds `--config=integration` (and race) in a separate non-required job, uploading to the remote cache (no quota issue once step 3 lands). Do not split into 3 jobs until cold compile is cached: each job would recompile the same config. 27 to ~10 on that shard (INFERRED, gate on step 2b). Runner-min -15.
5. **Weave, scoped and path-filtered** (medium). Make `//:stapler-squad` an explicit exclude from the `bazel` job build set and decouple the `smoke` gate from `affected-builds` (hidden coupling in `tools/ci/affected-targets/affected.go:317`). Run woven smoke on PRs only when `instrumentation/otelc/**`, `tools/bzl/otel*`, `go.mod`, `go.sum`, Go version or `BUILD.bazel` are affected, plus main, nightly, release-please. Keep e2e on the woven binary (owner decision S15b/ADR-005: shipped binary is always woven); build once and run the smoke in the e2e job. Do NOT switch PR e2e to `:stapler-squad_plain`. Saves 0.5-2 on bazel (use this number, not 2.6), off-path on guards. Runner-min -7. Metric: no OtelWeave action in PR BEP.
6. **Weave deps-only GOCACHE layer** (high effort, optional). Seed the Go build cache for third-party/stdlib keyed on go.sum + otelc + Go version; verify with `tools/bzl/determinism.sh`. Needed only if woven-on-PR must stay; this is the only way to cut the e2e 311s weave itself. Unverified feasibility.
7. **e2e** (medium). Playwright cache (step 1), then 3 shards sharing a built binary (not 4 until flake data exists; spec shards still need Bazel for seed tools, so restore cost matters; upload/download of the binary adds time). Realistic 10-11, not 9. Runner-min roughly neutral to +10.
8. **Lint split** (low). golangci-lint (468-648s) separate from complexity/custom/vet-tags. Not required, off the critical path unless it is the max. 16.5 to ~8. Runner-min ~0. Keep the `go-lint` cache save unless quota is still tight after step 3.
9. **GHA cache hygiene** (low, only if step 3 is declined). Main-only saves with run-unique keys plus restore-key prefix (GHA keys are immutable; a hash-only key never re-saves), prune old generations, budget for two generations at peak, `disk-cache: false` on integration/race shards (they cannot hit a default-config cache; keep `repository-cache: true`). Size targets of 2.3-2.5 GB are unproven: do not promise them.
10. **Selector once** (low, small win). Single `select` job; saves 4-8 runner-min, only 0-1 min on the critical path. Preserve the aggregator and `if: always()` semantics.

Dropped: goreleaser path-filter (already done in commit 99ab7b565; verify instead why it triggers); plain-binary PR e2e (conflicts with owner decision); ghostty wasm via `http_file` and zig `manual` (saves 0 at p50, weakens honest-build coverage); published seeded GOCACHE for main only; larger-runner purchase (not required for this plan; revisit only if step 3-5 miss target).

## 4. Extractions

Third-party extraction does not move PR time. Ranked by value:

1. **First, concretely: Playwright chromium** (not a repo, a cache): 30-90s on e2e (INFERRED). Cache keyed on Playwright version; `--with-deps` still needs apt, so expect less.
2. **tmux 3.8 as a per-platform release asset** consumed with `http_file` (sha256 in `tools/bzl/tmux/PIN`): ~0s PR saving (only linked under `embed_tmux`/release), release hygiene only.
3. **ghostty wasm**: already published as a release asset (ghostty-wasm-publish.yml, sha-pinned). Leave as is.
4. zig, bun, node, Go SDK, protoc: already repository-cache hits. Do nothing.
5. The woven binary and otelc are first-party; "own repo" does not apply. The only prebuilt candidate is the deps-only GOCACHE (step 6), pinned by sha256 with a fallback.

## 5. What will not reach 10 minutes

- Without the remote cache, p50 stays ~15-18: cold miss is ~40% of runs and integration/race configs never hit a default-config cache.
- Woven-on-every-PR e2e keeps a ~5 min weave unless the deps GOCACHE (step 6) works; with it excluded, e2e floors near 10-11.
- Jest is `no-remote-cache` (530-710 CPU-s per PR) until node_modules reproducibility (Story 7.7) is proven: floor ~3 min of the `bazel` job on any PR touching or selecting web-app.
- The max-of-6-jobs effect: each job carries 1-2 min of fixed setup, so the p50 of the max sits above the per-job median. Realistic: 11-13 p50, 15-20 p95.
- Quota arithmetic does not allow main to warm integration and race configs in the GHA cache (4+ GB each). Only a remote cache fixes this.
- A typical-PR selection (vs the two `//...` samples) was never measured; real p50 could be lower or the same.

## 6. Open owner decisions

1. Remote cache: un-defer (ci-cutover-plan.md:338/:357 has no recorded answer). Backend: R2-backed bazel-remote (<$1/month, free tier 10 GB tight), BuildBuddy (free-tier limits unconfirmed), or onyx via Tailscale ($0, SPOF, widens attack surface). Write credential main-only, read-only for same-repo PRs, forks uncached.
2. Woven-binary scope: approve path-filtered woven smoke on PRs plus main/nightly/release-please for the rest. Do not approve plain binary for PR e2e unless the S15b/ADR-005 owner decision is explicitly revisited.
3. e2e: approve 3 shards sharing one built binary (flake risk).
4. Drop the `go-lint` cache save only if quota still binds after step 3.
5. Larger runners: not recommended now; revisit after steps 3-5.

Gaps: no full-graph remote hit rate, no `aquery` sizing, no e2e profile, no typical-PR selection sample, goreleaser trigger cause on #2101 unconfirmed, weave share of the e2e 311s unmeasured.
