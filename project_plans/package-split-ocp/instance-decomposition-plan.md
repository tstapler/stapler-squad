# `session/instance` decomposition under 10,000 lines (2026-11-30)

Owner decision (2026-11-30): decompose `session/instance` architecturally so that it and every new package is under 10,000 non-test lines. This replaces section 3 and decision D1 of [remaining-packages-plan.md](remaining-packages-plan.md); its moves I1-I7 are kept as steps here. Measured on `origin/main` at `dac75ef1b`.

## Verdict

- Today: **23,543** lines in 86 non-test files (`wc -l`). The cap row is [`budget.txt:6`](../../tools/bzl/scoping/budget.txt) (`files=89 loc=24186 imports=42`).
- Planned end: **about 9,370** (about 9,570 if each forwarder costs 8 lines instead of 5), in 23 PRs. This is a simulation, not a compiled result.
- The margin is only about 430-630. Two reserve moves (about 420 lines) cover a short step.
- No new package exceeds about 1,500 lines.

```
cd session/instance && ls *.go | grep -v _test.go | xargs cat | wc -l   # 23543
```

## How the numbers were measured

A throwaway `go/types` pass over the package (default tags, linux) recorded each top-level declaration's line span including its doc comment, the package symbols it references and the `Instance` fields it touches. A second pass over `./...` recorded outside users, and a third which module interfaces `*Instance` satisfies. Each declaration was then assigned to a step, and the residual computed as: lines today, minus moved declarations and emptied file headers, plus forwarders (5 or 8 lines per exported `Instance` method that moves), plus an allowance for port wiring (30 per component, 80 for `launch`), plus the lock shells that stay (below), minus moved struct-field comments.

Measured facts the design rests on:

- `Instance` has 516 methods (378 exported), 8,748 declaration lines in 43 files.
- 86 packages and 268 non-test files outside the package use its symbols.
- Declarations that do not reach `Instance` even transitively total 7,730 lines, so file and declaration moves alone cannot reach 10,000.
- In the code that stays after the moves, comment blocks longer than 5 lines hold 650 lines beyond that ceiling.

Not verified: nothing was moved, compiled or tested.

## Design: functional core in leaves, actor shell in `Instance`

Moving code to another package makes `i.mu`, `i.snapshot`, `*instanceState` and `sendSyncErr` unreachable from it, so the compiler enforces rule 1; review and tests enforce the rest.

1. **Only the core takes `i.mu`, runs actor commands and publishes snapshots.** `Instance` stays at [`instance.go:86`](../../session/instance/instance.go); the actor at [`actor.go:55`](../../session/instance/actor.go) and `:169`; `Snapshot()` at `instance.go:1206`; `BuildSnapshot` at [`instance_snapshot.go:42`](../../session/instance/instance_snapshot.go).
2. **Data fields stay flat on `Instance`.** Exported fields (`GitHub*`, `PRs`, `Tags`, `HistoryFilePath`, `Branch`, `Path`) do not move into structs, so composite literals, `BuildSnapshot` and `domain.InstanceSnapshot` are unchanged. A leaf receives values and returns new values; the core assigns them under the same lock, in the same command, then stores the snapshot as today.
3. **Leaf inputs are built from the live fields the old code read, not from `Snapshot()`.** Inside an actor command the published snapshot is one command old, and the `Snapshot()` slow path takes `i.mu.RLock`, which is not reentrant. Code that reads `Snapshot()` today keeps reading it; no `*Locked` read changes to it. Timing matters too: `Restart` clears `piSession` under `piSessionMu` only for the duration of its launch-command build ([`instance.go:2645-2654`](../../session/instance/instance.go)), so the `launch` input must be built inside that window. See [instance-lock-free-reads.md](../../.claude/rules/instance-lock-free-reads.md).
4. **A component that owns synchronization is a value field or embedded value with a usable zero value**, as `shellRegistryEmbed` and `writeLeaseState` are now. Many tests build `&Instance{}` literals, so no step may require a constructor to wire a component. It keeps its mutex type (`deadlock.Mutex` stays `deadlock.Mutex`).
5. **Lock order is carried over, not redesigned.** `claudeSessionMu` is outside `i.mu` ([`instance_claude.go:36-41`](../../session/instance/instance_claude.go)). `prPersistMu` is held across an actor send in `persistPRAttach` ([`instance_pr_set.go:286`](../../session/instance/instance_pr_set.go)) and storage holds it across `ToInstanceData` ([`storage.go:176-178`](../../session/storage.go)), so it must never be taken inside an actor command. Any other component never calls its host while holding its own lock.
6. **A port invoked from inside an actor command never reaches an actor-routed method** (`callActor` would send to its own mailbox).
7. **No port exposes `Start`, `Restart`, `RecoverFromStopped`, a status transition or archival state changes.** Revival and status writes stay in the core. A text scan of every moved declaration found no `Instance` start, restart, recovery, transition or archive-write call. `noarchivedrevival`'s three instance files ([`analyzer.go:42-44`](../../tools/lint/noarchivedrevival/analyzer.go)) therefore keep their revival sites; for this reason `recoverFromStaleResume`, `switchWorkspaceLocked`, `SwitchProgram`, `HotRestoreIfLive` and `startLocked` do not move.
8. **Ports are consumer-side and narrow.** `*Instance` satisfies them with exported methods where possible; a pure function takes an input struct instead.
9. **Import direction.** Leaves are siblings (`session/<leaf>`), never under `session/instance/`, because `make pr-field-guard` excludes `session/instance/*` and that pathspec also matches subdirectories. `instance` imports leaves; a leaf never imports `instance`. Leaf-to-leaf edges are listed below, form no cycle in the PR order, and each needs the sibling in that leaf's `isolate_` row ([leaf-packages.md](../../.claude/rules/leaf-packages.md) rule 4). Because of rule 10, outside users of a moved exported symbol import the leaf directly, so these leaves have importers beyond `instance`.
10. **No type aliases.** Moved exported types and functions are re-pointed by codemod. Exported methods keep a one-line forwarder on `Instance`, which preserves call sites and implicit interface satisfaction. Methods whose whole state moves into an embedded value (lifecycle listeners, driver run) are promoted and need none; any unexported one the core still calls (`hasLifecycleListeners`) must be exported.

## What stays in the core

Struct, options-based construction and load (`NewInstance`, `instanceFromData`); actor and `LiveInstance`; every actor setter and `*Locked` writer; `BuildSnapshot`; the state machine and `loadStatus`; `startLocked`, `Restart`, `Resume`, pause, stop and destroy; hot restore, crash, hibernate; `StartController`; `switchWorkspaceLocked`, `SwitchProgram`; process-manager construction and tmux wiring; the short terminal I/O methods that interfaces name; the forwarders.

Lock shells stay beside moved logic and are counted in the residual: about 270 lines. Of these, 185 are measured lock regions (worktree setup 46, PR set 38, tagging 60, Claude conversation 21, checkpoint 14, pane I/O 6); the rest is an allowance of about 6 per split writer.

## Components

"Source lines" is the measured size moved, before forwarders. New names do not collide with existing `session/` directories.

| Package | What moves | Source lines | Owned state and lock | Stays in core | Port or input | Imports among the new leaves |
|---|---|---|---|---|---|---|
| pilot (in flight) | write lease, pane submit, lease metrics | 853 | `writeLeaseState`, its own semaphore and registry mutex | accessors on `Instance` | owner UUID, tmux session, title for logs | none |
| `prrules` | `pr_set_rules`, `pr_poll_metrics`, `pr_set` | 372 | metrics | nothing | values | none |
| `pistatus` | `pi_status_source*`, `pi_events`, `pi_exported` | 904 | `PiStatusSource` | nothing | values | none |
| `claudeproc` | history detector and fork, session manager, stale-resume detector, `stripANSISimple` | 1,079 | detector, manager | nothing | values | none |
| `repopath` | `repo_path`, worktree enricher, GitHub metadata, `ResolveSessionPath`, `PathEscapesRoot` | 1,271 | enricher queue | one 5-line method | values | none |
| `procport` | process manager and capabilities, execution target, shells registry, `ShellLaunch` | 751 | `ShellRegistry` | nothing | interfaces | none |
| `instancevalues` | canonical turn, session goal, event recorder, status mapping, tag manager, types, review state | 777 | `TagManager` (needs an exported check for `instance_tags.go`'s direct read) | nothing | values | none |
| `scrollfwd` | scroll adapters, `ForwardScroll`, scroll gate, `IsClaude` | 834 | `scrollLease` | forwarder | capture, send-input, detected status | `instancevalues` |
| `launch` | launch builders, MCP config and proof, prompt delivery, trust store, version check | 1,381 | trust store and `trustStoreMu`, prompt-file path | the builder that reads live fields into `launch.Input` | input struct, conversation UUID, effective root, stable ID | `scrollfwd`, `procport` |
| `retrypolicy` | backoff, classification, retry decision, continuation prompts | 271 | none | `SetRetryProgress`, `RetryNow`, `Mark*` | values | `claudeproc` |
| `statusmgr` | `InstanceStatusManager`, controller manager | 430 | manager maps and locks | accessors | snapshot values | `pistatus` |
| `pibridge` | pi controller start/stop, program-extension registry | 328 | `piExtension`, `piSessionMu` | embedded field, `PiSessionID` writes | path, program, title, status manager | `pistatus`, `launch`, `statusmgr` |
| `backendselect` | backend resolution, backend and worktree-mismatch metrics (`backlog.go` goes to `session/domain`) | 358 | metrics | `pinResolvedBackend`'s field write | values | `procport` |
| `display` | VNC and CDP glue | 287 | the two managers | forwarders | stable ID, status-change callback | none |
| `shells` | spawn, watch, stop, restart, reconcile | 472 | registry, wait group, repository | forwarders | path, title, tmux socket and name | `procport` |
| `instancehooks` | lifecycle listeners, rate-limit and status callbacks, driver run state, restart-storm window | 386 | each group's own mutex, atomics and wait group | embedded value, `destroyed` | title, stable ID, controller | `retrypolicy` |
| `paneio` | capture, resize, preview, pane exit and PTY session methods of 10 lines or more | 646 | none | `pm()`, status gate, `CaptureCurrentState`'s write | gate, process manager, tmux name (18 symbols: the widest port) | `procport`, `repopath` |
| `worktreesetup` | first-time worktree setup, backlog worktree, VCS info and targets, switch worktree/revision | 735 | none | `Branch`, `Path`, git-manager assignment; `switchWorkspaceLocked` | values and git backend | `repopath` |
| `historyport` | history adapter registry | 106 | registry | `SwitchProgram` | adapter interface | `instancevalues` |
| `checkpointing` | checkpoint capture and fork file work | 260 | none | `NewInstance` call, `Checkpoints` writes | values; options built by the core | `claudeproc`, `instancevalues`, `historyport`, `backendselect` |
| `prset` | PR set reducers, PR actions, persistence of links | 844 | persister, `prPersistMu`, pending bits, action client | PR field writes and snapshot store | `[]domain.PRView` in and out; detach callback | `prrules`, `repopath` |
| `tagging` | rule reclassification, provenance, `SetTags`, LLM tag results | 317 | none | `Tags` and provenance writes | tagging context value, engine, recorder | `instancevalues` |
| `claudeconv` | reattach, conversation UUID discovery and adoption, session-ID parsing | 529 | `claudeSessionMu`, `claudeSession`, cleared-at | history-field writes and snapshot store | detector, ownership guard, paths | `claudeproc` |
| `instancecodec` | the snapshot-to-`InstanceData` literal | 127 | none | the actor read in `ToInstanceData` | snapshot plus the live values the literal reads | none |
| `instanceopts` | `InstanceOptions` | 131 | none | `NewInstance` | none | `procport` |

## Ordered PRs

Residual is the projected `session/instance` size after the PR merges, at 5 and 8 lines per forwarder. Cost classes are price-weighted (S mechanical codemod; M codemod plus a port or guard re-key; L shared-state change with several review rounds). "Outside files" counts non-test files that use a moved symbol.

| PR | Content | Moved | Residual (5) | Residual (8) | Outside files | Class |
|---|---|---|---|---|---|---|
| 1 | pilot: write lease and pane submit | 853 | 22,715 | 22,730 | 19 | L |
| 2 | delete the second start path (below) | 278 | 22,442 | 22,460 | 0 | M |
| 3 | `prrules`, `pistatus` (I1, I2) | 1,276 | 21,166 | 21,184 | 16 + 2 | S |
| 4 | `claudeproc` (I3) | 1,079 | 20,087 | 20,105 | 11 | S |
| 5 | `repopath` (I4) | 1,271 | 18,821 | 18,842 | 35 | M |
| 6 | `procport` (I5) | 751 | 18,070 | 18,091 | 16 | M |
| 7 | `instancevalues` (I7) | 777 | 17,293 | 17,314 | 19 | M |
| 8 | `scrollfwd` (I6 plus forward and gate) | 834 | 16,494 | 16,518 | 1 | M |
| 9 | `launch` | 1,381 | 15,184 | 15,211 | 8 | M |
| 10 | `retrypolicy`, `statusmgr` | 701 | 14,543 | 14,570 | 5 + 18 | M |
| 11 | `pibridge` | 328 | 14,260 | 14,296 | 1 | M |
| 12 | `backendselect`, `display` | 645 | 13,688 | 13,739 | 19 + 4 | M |
| 13 | `shells` | 472 | 13,296 | 13,377 | 5 | M |
| 14 | `instancehooks` | 386 | 12,895 | 12,985 | 8 | L |
| 15 | `paneio` | 646 | 12,420 | 12,591 | 20 | L |
| 16 | `worktreesetup` | 735 | 11,822 | 11,999 | 4 | L |
| 17 | `historyport`, `checkpointing` | 366 | 11,541 | 11,721 | 2 + 1 | M |
| 18 | `prset` | 844 | 10,863 | 11,091 | 10 | L |
| 19 | `tagging` | 317 | 10,670 | 10,904 | 3 | L |
| 20 | `claudeconv` | 529 | 10,224 | 10,470 | 8 | L |
| 21 | `instancecodec`, `instanceopts` | 258 | 9,976 | 10,222 | 4 for the options | M |
| 22 | comment ceiling in what stays (400 of the 650 available) | 400 | 9,576 | 9,822 | 0 | S |
| 23 | short terminal I/O methods that no satisfied interface names, behind `inst.Pane()` | 136 plus forwarders | **9,370** | **9,574** | 10 + 15 | M |

Notes on specific steps:

- **PR 1.** Another agent is implementing it. The numbers are simulated from `main`'s three files, not read from its branch. Re-measure when it lands; if it keeps everything in `instance`, the end moves to about 10,200-10,400 and both reserves are needed, leaving only about 30-220 lines. The pilot and `launch` both use `EnterKeySequence` and `MaxInlinePromptBytes`; whichever lands first decides their home.
- **PR 2.** `Instance.start` ([`instance.go:1747`](../../session/instance/instance.go)), `StartWithCleanup` (`:1735`) and `NewInstanceWithCleanup` (`:1368`) have no production caller: `grep -rnE 'StartWithCleanup|NewInstanceWithCleanup|\.start\(' --include='*.go' . | grep -v _test.go` matches in this package only their definitions and comments (its other matches are other types' `start`). Tests in 9 outside files and 3 in-package files migrate to `Start` plus `Destroy`. `startMu` is used only by `start`, so it goes too. The two paths differ, so first list each assertion that depends on the old one and keep or port it.
- **PR 5.** Also takes `PathEscapesRoot`, which `paneio` needs.
- **PR 21.** `InstanceOptions` has 47 outside test files.
- **PRs 3 and 5.** The test hooks in `instance_testing.go` that are methods on `PiStatusSource` and `WorktreeEnricher` move with their types and stay non-test, since other packages call them. No test hook in `instance_testing.go` or `instance_hermetic_testing.go` can move into a `_test.go` file: each is used from outside the package or by a hook that is.
- **PR 23.** `*Instance` satisfies module interfaces that name 16 of the 33 short terminal methods and 13 of the 28 `paneio` methods; those stay. The yield is the other 17 short methods (136 lines) plus the forwarders of 14 moved methods (70 at 5 lines each).
- **PRs 3-8** are independent of each other except 7 before 8.

**Checkpoints.** Re-measure after PR 8 (projected 16,494) and PR 14 (projected 12,895). If the real number is more than 300 over, schedule a reserve then.

**Reserves, in order.** R1 (250 lines available): finish the comment ceiling. R2 (about 170, the least certain figure here): make the actor mailbox a generic leaf over its owner type; this touches the concurrency core, so it is last.

## Guards each step must re-key

Every PR: lower the `session/instance` budget row to the measured value. Each new leaf raises the package's direct-import count (42 today), so carry a `scoping-budget-raise:` line when it exceeds the cap; add the leaf's budget, `boundaries.txt` and `isolate_` rows; add the leaf to the depguard allow-lists that admit `session/instance` (31 lines of `.golangci.yml` name it); `make gazelle` and `go run ./tools/bzl/scandata -fix .`; `make registry-generate`; `go test ./tools/ci/guardpaths`; the whole-tree lint and complexity checks in `leaf-packages.md`.

| PR | Guard | Action |
|---|---|---|
| 1 | `server/services/terminal_write_guards_test.go` (`HeldLease` bound to a file name), `terminal_write_callers_test.go`, `terminal_write_pins_test.go`, `session/pane_submit_wiring_test.go:69` (`sendkeysguard`) | owned by the pilot; confirm each still scans the new package |
| 3, 18 | `session/legacy_pr_readers_test.go:32-49` | re-key `pr_set_rules`, `instance_pr_edit`, `instance_pr_set`, `instance_terminal` rows |
| 6, 7 | `session/instance/instance_status_gate_test.go` (`TestStatusWrites_should_GoThroughLoadStatus`) | it globs one directory; drop the `shell_registry` and `session_goal` allow rows and scan the new leaves |
| any new leaf these reach | `server/mcp/import_set_guard_test.go`, `server/deliverygate/sink_guard_test.go` (keys on the `Instance` type) | confirm unaffected or add the leaf |
| 8 | `testdata/BUILD.bazel` is hand-written (`tools/bzl/hand-build-files.txt:18`); `tests/e2e/fixtures/alt-screen-scroll-fixture.sh` and `tools/bzl/proto/buf-lint-baseline.txt` name the paths; `ForwardScroll` is a terminal-write primitive by method name | move fixtures and rows together; extend the write guards to the leaf |
| 15, 23 | `terminal_write_callers_test.go:212` (`exemptFiles` has `instance_tmux.go`); resize primitives in `terminal_write_guards_test.go:70-73`; `feature_flag_service_test.go:683` (`instance_tmux.go\|<flag>`) | forwarders become the callers of the moved primitives; add exempt units and re-key |
| 16 | `terminal_write_pins_test.go` lifecycle rows | `changeDirectory` and `switchWorkspaceLocked` stay in core, so no change is expected |
| 19 | `instance_actor_setters_internal_test.go:24` (parses one file for `reclassifyTagsLocked` calls) | match the new call; mutation-check, since a stale name can pass |
| 18 | `make pr-field-guard`, `session/pr_state_writer_guard_test.go` | the new leaf is not excluded, so reducers must not assign `inst.<field>` |
| 20, 21 | `noarchivedrevival` file list (`instance_claude.go`, `instance_serialization.go` lose declarations) | no listed file may be emptied or renamed; `guardpaths` checks existence |
| all lock-touching | `actor_cancel_test.go` (globs the package for actor-helper misuse) | unchanged, because leaves cannot call the helpers |

This list comes from searching for path and symbol names; assume it is incomplete and grep for every moved symbol and file name before each PR.

## Test strategy

The package has 76 test files (15,316 lines).

- **Before moving**, pin behaviour where it is thin: launch-command strings per program, `ToInstanceData` round trip, PR reducer tables, tag fixpoint tables. A move PR changes no expected value.
- **Facade tests stay in `instance`** and keep testing through `*Instance`; pure tests move with their code.
- **Interface satisfaction:** a static use of a dropped method fails the build of `./...` with tests, but a runtime type assertion just returns false. Before dropping a forwarder (PR 23), grep for type assertions that name the method, including build-tagged files, and add a test per hit.
- **Snapshot coverage:** after every write-shell split, assert `Snapshot()` shows the new value after the call, on both an actor-backed and a bare instance.
- **Concurrency:** run the leaf and `instance` with `-race`; keep `instance_concurrency_test.go`, `instance_status_race_test.go` and `wire_callbacks_concurrency_test.go`; add a test per documented lock order (`claudeSessionMu`, `prPersistMu`).
- **Hermeticity:** a leaf whose tests start processes needs the equivalent of `main_test.go`'s setup. Use `t.Parallel()`.
- **Prove the gates:** mutation-check each moved branch and each extended guard; count RUN and PASS lines for any `-run` filter.

## Risks

| Risk | Mitigation |
|---|---|
| A write shell is split so that assignment and snapshot store leave the command or lock | design rule 2; one reviewer checklist item per L step |
| A leaf input is built from a stale snapshot or reads a field without the lock the old code held | design rule 3; `-race` |
| Self-send or lock inversion through a port | rules 5 and 6; ports are listed per leaf |
| A directory-scoped guard silently stops covering moved code | the guard table; plant a violation in the leaf |
| Forwarders cost more than estimated, or `main` grows the package | the 8-line column, checkpoints, reserves, lower the cap after every PR |
| Wide ports (`paneio`, 18 symbols; `prset`, `claudeconv` about 10) make a leaf that is a file move with indirection | review the port in the PR; if it does not narrow, use PR 23's accessor shape instead |
| About 25 new packages, some small and many named after `Instance` concerns | merge two before creating them if their ports coincide; the size rule only needs the total moved |
| Per-package log levels are keyed by package path (`STAPLER_SQUAD_LOG_LEVELS`, [debug-with-logs.md](../../docs/how-to/debug-with-logs.md)), so a `session/instance` setting stops covering moved log lines | note it in each PR that moves log calls |
| Merge conflicts on `.golangci.yml`, `budget.txt`, BUILD files | land one PR at a time after PR 8 |

## Verified and inferred

**Verified:** the totals, interface satisfaction for the terminal methods, declaration spans, method counts, outside-user counts, the references and field accesses behind each component's port, no cycle among the new leaves in this order, and no revival or status-transition call in any moved declaration.

**Inferred:** every residual; forwarder, wiring and lock-shell sizes; that each split compiles as drawn; the comment-trim yield; the `backlog.go` move into `session/domain`; windows and build-tagged callers (the pass used default linux tags).

## Open questions

None blocks the work. One judgement the owner may want to reverse: PR 22 counts about 400 lines of comment trimming (to the repository's 5-line comment ceiling) toward the target. Without it (and without reserve R1, which is the same kind of work) the end is about 9,770 to 9,970: still under, with only R2 (about 170) left as cover.
