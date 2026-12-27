# PR test selection: fan-in ranking

Measured 2026-12-22 on `origin/main` @ 659c12608 with `go run ./tools/ci/selectionfanin` (it reads
`bazel query 'kind(".* rule", //...)'` as graph and label_kind output). A change to a library's `.go` files
selects every test that reaches the library or its package's `go_sources` filegroup, which is what
`tools/ci/affected-targets` does with file seeds.

Re-run: `go run ./tools/ci/selectionfanin -top 40 -edges 5 -rank 40` (about 15 s once Bazel is warm). Add
`-graph`/`-kinds` to reuse saved query output.

## Metric that decides what is worth doing

Counting every library equally overweights packages nobody edits. The tool also prints the churn-weighted mean
number of tests selected per library change (commits touching each package in the last 180 days): 77.2 on
`origin/main`. Results so far: narrowing the three MCP guards (this PR) 75.8; `config` no longer importing
`session/domain` (#2170) 76.1; `server/analytics` no longer importing `session` (#2171) 76.3. Taking the
module-wide `go_sources` data off `session_test` and `services_test` would only reach 75.0, because
high-churn libraries select those tests through real imports anyway; that refactor is not worth its cost.

## Baseline

450 test targets, 567 go_libraries. Total (go_library, test) selections: 36197. Libraries and filegroups
selecting under 10 tests: 628 of 1050.

## Widest libraries (tests selected)

| rule | tests |
|---|---|
| //config/workspacepath | 291 |
| //log | 290 |
| //telemetry | 270 |
| //session/domain | 247 |
| //executor/safeexec | 243 |
| //executor, //session/domain/remotespec | 225 |
| //pkg/credfiles | 224 |
| //config | 223 |
| //session/git/redact | 214 |
| //pkg/ansi | 211 |
| //session/git/backend | 208 |
| //session/lifecycle, //session/launchcmd | 205 |
| //session/tmux | 204 |
| //session/git | 193 |
| //session/ent/schema and every //tools/bzl/ent:* entity | 176 |

Most of these are low-level types reached through `config` and `log`, which nearly everything imports, so
cutting one edge usually frees the small packages beneath it, not `config` or `log` themselves.

## Finding 1: module-walking guard tests (largest, fixed in this PR)

Eight test targets list another package's `go_sources` as data, so any `.go` change anywhere selects them
(libraries selecting the test, of 567):

| test | before | without cross-package data |
|---|---|---|
| //session:session_test | 522 | 198 |
| //server/services:services_test | 522 | 318 |
| //server/mcp:mcp_test | 496 | 320 |
| //server/services/remote:remote_test | 466 | 210 |
| //server/services/notify:notify_test | 458 | 212 |
| //server/deliverygate:deliverygate_test | 421 | 151 |
| //session/markerstore:markerstore_test | 352 | 62 |
| //tools/ci/guardpaths:guardpaths_test | 298 | 2 |

`remote_test`, `notify_test` and `markerstore_test` only scan `server/mcp`, but took the whole-module
`//tools/bzl/scandata:module_go_sources`. They now take `//server/mcp:tree_go_sources` (4 filegroups):
selections 352/466/458 -> 66/211/216, total pairs 36197 -> 35420. The planted-violation check still fails
under Bazel (mutation run on `server/mcp/mcpkit`).

The other five scan the whole module on purpose. Narrowing them means moving the scanners out of the big
package tests (`session` has 8 scan files, `server/services` 6) into a guard-only package, so a leaf change
selects a small guard test instead of `session_test`/`services_test`. Not done here: the scan files and
the path-keyed guards (`guardpaths`, `leaf-packages.md` rows) need re-keying together.

## Finding 2: ent is not an over-selection

`//tools/bzl/ent:*` entity targets are generated from `session/ent/schema`. They have no source files, so
only a schema change seeds them, and then every ent consumer (176 tests) really is affected. Generation is
one pass over the whole schema directory, so the codegen cannot be split per entity.

## Edge cuts (one importing file each; tests freed on the imported package)

Churn-weighted = tests freed x commits touching the package in the last 180 days.

| edge | freed | files | note |
|---|---|---|---|
| tools/promolib/gitbase -> session/git | 13 | 1 | promo tool |
| config -> session/domain | 48 | 1 | one type |
| server/analytics -> session | 5 | 1 | |
| server/services/fsops -> server/analytics | 32 | 1 | "L0 kernel" importing analytics |
| session/internal/sessiontest -> session/git | 13 | 1 | |
| config -> session/domain/remotespec | 201 | 1 | rarely changes, low weight |
| config -> pkg/credfiles | 174 | 2 | rarely changes, low weight |
| log -> config/workspacepath | 63 | 1 | rarely changes, low weight |

`pkg/events -> session/instance` and `session/instance -> *` edges belong to another worker and are not
listed as work here.
