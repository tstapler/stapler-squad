# Slow CI suites and how each is selected (ADR-009, Story 12.7)

Per-suite p50 comes from `tools/bzl/baseline/measured.json` (`ci_per_workflow`, whole workflow wall time); `-` means
no per-suite measurement exists yet. Classification values: `rdeps` (a Bazel test selected by `bazel query rdeps`),
`manifest` (a Playwright spec selected by the Epic 12 observed-dependency manifest), or `full: <reason>`.
`e2eslice check-slow-suites` fails when a suite over 300 s p50 has no classification.

`go run ./tools/bzl/e2e/slowsuites` (or `bazel run //tools/bzl/e2e/slowsuites`) fails when a suite stops running in its
own CI job (only the suites still outside Bazel have a row of their own after S10). The "Own CI job" column is `workflow.yml#job`, optionally `~text` for a command that must still appear in
a non-comment workflow line, or `-` for a suite with no workflow of its own (not checked). The checker fails when:

- the workflow file or the named job is missing, or the `~text` marker is gone;
- that workflow invokes `bazel`/`bazelisk` in a non-comment line (the suite moved into the Bazel path);
- a `bazel*.yml` workflow reuses it with `uses:`.

Jest has no workflow of its own: the suites `//web-app:jest` ignores run as the `npx jest` step of the `web-gates` job (check name `gates (web)`) in `lint.yml`, so that is its row.

| Suite | p50 s | Classification | Status | Own CI job |
|---|---|---|---|---|
| Go unit and integration tests (`bazel.yml`) | 2230 | rdeps | Bazel-native tests; PRs select the affected targets with `tools/ci/affected-targets` | - |
| Full e2e suite shards (`e2e-full.yml`) | 2230 | manifest | Manifest not yet captured; the `e2e` job in `bazel-e2e.yml` (blocking since S9) uses path-rule selection plus a rotating fifth instead, and `e2e-full.yml` runs every shard on push to main and nightly | - |
| lint.yml npx jest step | - | rdeps | Bazel Jest targets from Epics 3-4; the step runs only the suites `//web-app:jest` ignores | `lint.yml#web-gates~npx jest` |
| lint.yml | 1033 | full: golangci-lint and custom analyzers stay outside Bazel (ADR-005) | unchanged | `lint.yml#lint` |
| MCP and services integration suites (`bazel.yml` coverage shards) | 590 | rdeps | Bazel `--config=integration` targets under `//server/mcp` and `//server/services`, selected by the `mcp` and `services` gates | - |
| ux-analysis.yml axe sweeps | - | manifest | Playwright specs (`a11y-*.spec.ts`); NOT wired, same dependency | `ux-analysis.yml#ux-analysis` |
| ux-analysis.yml Lighthouse | - | full: performance score needs a full page set, not a slice | unchanged | `ux-analysis.yml#ux-analysis` |
| benchmark.yml | - | full: benchmarks measure the whole binary | unchanged | `benchmark.yml#go-tier1` |
| Secondary browsers (`e2e-full.yml`, called by `nightly.yml`) | - | full: run only nightly by design (ADR-009 amendment) | unchanged | - |
| RealClaude harness | - | full: external service, no declared inputs | unchanged | - |
