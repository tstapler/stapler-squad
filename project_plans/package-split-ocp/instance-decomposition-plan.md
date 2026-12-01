# `session/instance` decomposition under 10,000 lines (2026-11-30)

Owner decision (2026-11-30): decompose `session/instance` architecturally so that it and every new package is under 10,000 non-test lines. This replaces section 3 and decision D1 of [remaining-packages-plan.md](remaining-packages-plan.md). Measured on `origin/main` at `dac75ef1b`.

## Verdict

- Today: **23,543** lines in 86 non-test files ([`budget.txt:6`](../../tools/bzl/scoping/budget.txt) caps it at `files=89 loc=24186 imports=42`).
- Two moves are needed:
  1. **Components** with their own state or role, used directly by consumers (`inst.Shells()`, `inst.Terminal()`) instead of through forwarders. This ends at about **11,350** (12,050 pessimistic), so it is not enough.
  2. **A record layer**, embedded by `Instance`: a public data-only package `session/instance/fields` and an internal package `session/instance/internal/record` with the lock, the actor, the snapshot and the writers. This ends at about **8,550** (9,600 pessimistic).
- Margin: about 1,450 lines, 400 pessimistic. No comment trimming is counted.
- `record` is about 2,700 lines and `fields` about 440; no other new package exceeds about 1,300.
- Apart from the pilot, this is a simulation: nothing else was moved or compiled.
- The record split is gated on a compile spike (PR 3) and needs the owner's approval (see the last section).

```
cd session/instance && ls *.go | grep -v _test.go | xargs cat | wc -l   # 23543
```

## How the numbers were measured

A throwaway `go/types` pass over the package (default tags, linux) recorded each top-level declaration's line span including its doc comment, the package symbols it references and the `Instance` fields it touches. A pass over `./...` with tests recorded outside users and every place a `*Instance` is converted to, or asserted against, an interface. Each declaration was assigned to a step.

Residual = lines today, minus moved declarations and emptied file headers, plus forwarders, accessors, port wiring and the lock shells that stay, minus struct fields that move into a component.

| Allowance | Nominal | Pessimistic |
|---|---|---|
| forwarder | 5 lines | 8 |
| port wiring per component (`launch` 80, `pane` 60, `pi` 70) | about 30 | doubled |
| lock shells | measured regions plus 6 per split writer | times 1.5 |
| record glue (accessors, commit methods) | 150 | 400 |
| thin unexported wrappers in `instance` over the record's package functions | 175 | 245 |

## Corrections to the first version of this plan

- `backlog.go` cannot move to `session/domain`: `session/domain/backlogdto` already imports `domain`, and `HasActiveJulesSession` takes a `backlogdto` type. `IsBacklogOriginatedSession` is also called from `server/services`. It stays; a new `session/backlogrole` leaf is a reserve (58 outside non-test files use its symbols).
- The conversation-state split did not obey the lock rule, and the pi split had no ports. Both are redesigned below.
- `instancecodec`, `instanceopts`, `instancevalues` and `instancehooks` are dropped.
- The target no longer depends on trimming comments.

## Shape

```
consumers ──► component values returned by Instance accessors
                    ▲
session/instance  (runtime: construction, start/restart/pause/destroy, hibernate,
                   hot restore, crash, workspace switch, process wiring)
      │ embeds                                  │ owns component state, calls
      ▼                                         ▼
internal/record + fields                   component leaves (session/<leaf>)
      │                                         │
      └──────────► value leaves ◄───────────────┘
(record also imports the pure parts of prset and tagging, and one shells interface)
```

## Rules

1. **Component state lives in a value field; the component is a view over it** returned by an accessor (`func (i *Instance) Shells() shells.Shells`). An accessor name must not collide with a field: `PRs` is a data field ([`instance.go:275`](../../session/instance/instance.go)), so the PR component's accessor is `PRTracker()`. Zero values work, so `&Instance{}` literals in tests need no constructor. A component keeps its mutex type.
2. **Consumers use the component, not forwarders.** An interface whose methods all live in one component is satisfied by that component. A forwarder stays only where one interface mixes components.
3. **Components declare their own ports** (consumer-side). A component never imports `instance` or `record`; the status value it needs comes through its port.
4. **A component never calls its host while holding its own lock.** One existing exception is carried over: `persistPRAttach` holds `prPersistMu` across an actor send ([`instance_pr_set.go:286`](../../session/instance/instance_pr_set.go)), and storage holds it across `ToInstanceData` ([`storage.go:176-178`](../../session/storage.go)). So `prPersistMu` is never taken inside an actor command.
5. **A port reached from inside an actor command never reaches an actor-routed method.**
6. **Inputs are built from the same live fields, at the same moment, as today**, not from `Snapshot()`: inside a command the snapshot is one command old, and its slow path takes `i.mu.RLock`, which is not reentrant.
7. **No component or record method starts, restarts or revives a session.** `startLocked`, `transitionToLocked`, `HotRestoreIfLive`, `recoverFromStaleResume`, `switchWorkspaceLocked`, `SwitchProgram` and `RetryNow` stay in the runtime. A scan of the declarations assigned to components and to `record` found no such call.
8. **No type aliases to preserve old paths.** Outside users import the leaf that now owns a symbol. The only aliases are the two unexported embedding aliases under the record layer.
9. **Leaves are siblings (`session/<leaf>`), except `fields` and `internal/record`,** which are nested on purpose: `make pr-field-guard`'s `session/instance/*` exclusion and the [instance-lock-free-reads](../../.claude/rules/instance-lock-free-reads.md) glob (`session/instance/**`) then cover them without editing either.

## The record layer

**Membership is a closure, not a list:** a declaration belongs if it touches only data, lock, actor and snapshot fields and references only other record declarations or pure component symbols; what passes that test but is not record content (`InstanceOptions`, the program-extension registry, load migrations, hibernate and metric helpers) is then taken out by hand. Result: 212 declarations (2,692 lines), plus about 440 lines of struct data fields that go to `fields`. It holds the actor, `BuildSnapshot` ([`instance_snapshot.go:42`](../../session/instance/instance_snapshot.go)), the setters, `loadStatus`, the `*Locked` PR writers (`attachPRLocked`, `reconcilePRMirrorLocked`) and the Claude conversation writers. `AttachPR`, `ReconcilePRMirror` and `AttachScannedPR` persist through `prset` and stay in `instance`.

**Shape that keeps the lock private to the compiler.**

```go
// session/instance/fields: exported data fields only, no methods.
type Data struct{ Title string /* ... */ }

// session/instance/internal/record
type data = fields.Data          // unexported embedded name
type Record struct {
    data
    core CoreState               // mu, snapshot, mailbox, other private state
}
func Core(r *Record) *CoreState  // private surface: package functions, not methods
func (r *Record) SetTitle(t string)   // public setters stay methods

// session/instance
type rec = record.Record         // unexported embedded name
type Instance struct{ rec /* runtime and component fields */ }
func (i *Instance) mu() *sync.RWMutex { return &record.Core(&i.rec).Mu }
```

A throwaway probe of this shape on go1.26.6 showed, from a package outside `session/instance`:

- importing `internal/record` is a build error;
- `i.rec`, `i.core`, `i.mu` and `i.data` do not compile, so the embedded record and data cannot be replaced wholesale;
- promoted fields, public setters and JSON output of the promoted fields work;
- `*Instance` is not a `sync.Locker` and no interface assertion reaches the private surface.

With exported embedded names, `a.Record = b.Record` compiled (only `vet` objected), hence the two aliases. They exist to keep names unexported, not to preserve import paths. No analyzer is needed. `*i = *j` stays possible, as it is today.

**Measured surface between `instance` and `record`** (an upper bound; some symbols belong in the runtime instead):

- 31 runtime declarations take `i.mu` (41 sites); 50 use an actor send or store the snapshot (57 sites). With the wrappers these call sites keep their text.
- 11 unexported record fields and 31 unexported record symbols are used by the runtime. The symbols become exported functions of the internal package, each behind a thin unexported wrapper.

**The actor does not move as is.** `command` is `func(i *Instance)` ([`actor.go:20`](../../session/instance/actor.go)) and `instanceState` holds `*Instance` ([`actor.go:27`](../../session/instance/actor.go)); `record` can name neither. Design:

- `record` owns the mailbox: `command` becomes `func()`; `StartMailbox(r)` publishes the first snapshot and starts the goroutine, which after each command rebuilds the snapshot under `RLock` as `runActor` does now. `record.Call[T](ctx, r, func(*record.Tx) (T, error))` runs inline when there is no mailbox, as `callActor` does now.
- `instance` keeps `instanceState{inst *Instance}` and wrappers (`sendSyncValue`, `sendCtxValue`, `sendSyncErr`, `send`, `sendCtx`) whose closures capture `i`, so command bodies do not change.
- `LiveInstance` embeds `*Instance` and holds the record's mailbox handle. The `liveInstance` back-pointer stays in `instance`. Today it is stored before the goroutine starts ([`live_instance.go:49`](../../session/instance/live_instance.go)); the spike must show what ordering the two pointers need.

**Struct literals.** Outside packages cannot set promoted fields in a literal, and cannot name the embedded types. They build with `instance.NewWithData(fields.Data{...})`, which like a bare literal publishes no snapshot and starts no actor; runtime fields are assigned afterwards. In-package literals cannot set `record`'s unexported field either, so they use the same helper.

- 1,027 keyed `instance.Instance{...}` literals in 278 files (9 non-test) need a codemod. One outside literal sets a runtime field (`ExecutionTarget`, `server/adapters/instance_adapter_test.go:156`).
- The plan stays on Go 1.26 and upgrades no toolchain. Go 1.27's promoted-field keys in composite literals are an alternative to revisit later (not verified here, including how they treat unexported embedded names).

**In-package tests that reach private state** move with it or go through `record.Core` and the wrappers: 86 code lines (111 with comments) in 20 files touch `mu`, `snapshot`, `statusMirror` or `claudeSession`; another 95 lines in 30 files use other record-private names (actor helpers, `loadStatus`, `started`); `Instance{` appears 286 times in 54 in-package test files.

**Claude conversation state.** The mutex, the data and every section that takes `claudeSessionMu` before `i.mu` move together into `record`, so that lock order ([`instance_claude.go:36-41`](../../session/instance/instance_claude.go)) never crosses a package:

- Move whole: `ClearConversationState` (`instance_claude.go:325`), `SetHistoryInfo` (`:580`), `SetClaudeConversationUUID` and the locked readers.
- Runtime code that writes under both locks calls a record commit function: `CommitConversation(uuid, historyPath)` for `TryExtractConversationUUID` (`:362`), `CommitReviveOutcome` for `startLocked` ([`instance.go:1716`](../../session/instance/instance.go)).
- Runtime code in six files reads or writes `claudeSession` without the lock today. It gets an explicitly unsynchronized function, so behaviour is unchanged.
- If the record split is rejected, all of this stays in `Instance`.

## Components

| Package | Owns | Consumers use | Stays in `Instance` | Port |
|---|---|---|---|---|
| `writelease` (pilot, committed) | the `Slot` value field, flag, registry, wedge scan | the package's types; lease acquisition through `Instance` | delegators in `instance_pane_write.go` | `writelease.Holder` |
| `pane` (**a file split with a port**, not a component with state) | nothing: the process manager is swapped on restart, so the runtime owns it | `inst.Terminal()`; satisfies 15 of today's interfaces (`streamhub.SessionController`, `wsconn.panePTY` and `resyncTarget`, ...) | `pm()`, status gate, `CaptureCurrentState`, 7 forwarders | process manager, gate, tmux name, controller preview. Widest port |
| `shells` | registry, wait group, repository | `inst.Shells()` | nothing | path, title, tmux socket and name |
| `sessiongoal` | cached goal | `inst.Goal()` | nothing | none |
| `display` | VNC and CDP managers | `inst.Display()` | nothing | stable ID, status-change callback |
| `driverrun` | driver mutex, stopper, wait group, counts | `inst.Driver()` | `destroyed` | title |
| `restartguard` | restart counters, window, mutex | runtime only | nothing | title for logs |
| `statusmgr` | status and controller managers | unchanged type, new import path | accessors | below |
| `pisession` | `piSession`, `piSessionMu`, status source, start mutex | `inst.Pi()` | adapter and extension registry | below |
| `launch` | trust store, prompt-file path | runtime only | builds `launch.Input` | input value |
| `scrollfwd` | scroll lease, adapters, version check | `inst.Scroll().Forward(...)` | one kick-off call in `FinishInstanceConstruction` | capture, send input, scrollback, detected status |
| `prset` (**partial**) | persister, `prPersistMu`, pending bits, action client | `inst.PRTracker()` | `AttachPR`, `ReconcilePRMirror`, `AttachScannedPR`; `*Locked` writers go to `record` | snapshot, tombstone-detach callback |
| `tagging` (**partial**) | rules and tag manager (a service) | through `Instance` writers | public tag methods; every step that writes `Tags` or provenance ends up in `record` | tag context value, engine, recorder |
| `gitwt` (existing) | the worktree manager it already owns, plus setup | through `Instance` | `Branch`, `Path` writes | values, git backend |

Value leaves (dependencies, not components): `programkind` (`IsClaude`, `IsPi` and the other program predicates and auto-approve flags), `repopath`, `claudeproc` (history files, adoption, session-ID parsing), `proccontract` (process manager contract, execution target, backend resolution), `canonical`, `sessionevents`, `retrypolicy`. Names do not collide with existing `session/` directories.

**Ports that need care**

- **`pisession`.** `piSessionMu` guards the `piSession` writes made by `SetPiSessionID` from the status reader goroutine, and `Restart` nils and restores the pointer ([`instance.go:2645-2654`](../../session/instance/instance.go)). All of it moves into the component. API: `SessionID()`, `SetSessionID(id)`, `WithSession(fn)`, `Suppress(hide bool) (restore func())` (same semantics: restore overwrites an ID set inside the window), `Supported(program)`, `Running()`, `Start(Host)`, `Stop(Host)`, where `Host` is title, path, program and a status registrar. The `launch` input is built inside the suppress window, from `SessionID()`.
- **Program extensions.** `programExtension` methods take `*Instance` ([`instance_program_extension.go:19`](../../session/instance/instance_program_extension.go)). The interface and registry stay in `instance`; a small adapter implements it over `pisession`. The test that pins `&i.piExtension` ordering changes.
- **`statusmgr`.** `GetStatus(*Instance)` ([`instance_status.go:123`](../../session/instance/instance_status.go)) becomes `GetStatus(StatusSubject)` with `GetTitle()` and `Snapshot()`. It reads the live title today, and `GetTitle` is that same raw read (`instance_terminal.go:26-28`). Callers still pass `*Instance`. `statusmgr` declares its own interface for the pi status source: `pisession` imports `statusmgr`, so the reverse import would be a cycle.
- **`scrollfwd`.** `ForwardScroll` calls `kickOffClaudeVersionMismatchCheck`, so the version check moves with it, not into `launch` (which would form a cycle). It imports `programkind` and `statusmgr`.
- **Leaf edges.** `retrypolicy` to `claudeproc`; `driverrun` to `retrypolicy`; `pisession` to `programkind`, `statusmgr`; `launch` to `programkind`; `pane` to `proccontract`; `scrollfwd` to `programkind`, `statusmgr`; `prset` to `repopath`; `gitwt` to `repopath`. `record` calls `reclassifyTagsLocked` from its setters and `tagging` cannot import `record`, so PR 17 must split it into a value-in, value-out reducer; any part that cannot be goes to `record` instead (either way it leaves `instance`). `record` imports `canonical`, `sessionevents`, `programkind`, `prset`, `repopath`, `shells` (one repository interface) and `tagging`, so none of those may import `record`. With the `statusmgr` interface above there is no cycle. `launch` and `pane` also import `writelease`, where the pilot put `MaxInlinePromptBytes`.

## Ordered PRs

Residual is `session/instance` after the PR merges. "Outside" counts non-test and test files that use a moved symbol, which is the call-site churn. Cost classes are price-weighted (S codemod; M codemod plus port or guard re-key; L shared-state change with several review rounds).

| PR | Content | Moved | Nominal | Pessimistic | Outside (non-test / test) | Class |
|---|---|---|---|---|---|---|
| 1 | pilot: `session/writelease` (committed, measured) | 860 in the new package | 22,760 | 22,760 | 97 files changed | L |
| 2 | delete the second start path | 278 | 22,479 | 22,479 | 0 / 9 default tags (10 files with `integration`) | M |
| 3 | record spike: compile a throwaway split, not merged; gates PRs 19-21 | 0 | 22,479 | 22,479 | none | M |
| 4 | `programkind`, `canonical`, `sessionevents` | 321 | 22,158 | 22,158 | 12 / 6 | S |
| 5 | `repopath` | 1,271 | 20,887 | 20,887 | 35 / 25 | M |
| 6 | `claudeproc` | 1,213 | 19,704 | 19,734 | 12 / 18 | M |
| 7 | `proccontract` | 611 | 19,093 | 19,123 | 18 / 39 | M |
| 8 | `shells` | 770 | 18,359 | 18,419 | 7 / 2 | M |
| 9 | `sessiongoal`, `display` | 461 | 17,966 | 18,086 | 12 / 15 | M |
| 10 | `retrypolicy`, `driverrun`, `restartguard` | 518 | 17,478 | 17,658 | 7 / 13 | L |
| 11 | `statusmgr` | 485 | 17,013 | 17,213 | 19 / 60 | M |
| 12 | `pisession` | 1,143 | 15,946 | 16,216 | 2 / 5 | L |
| 13 | `launch` | 1,130 | 14,888 | 15,238 | 6 / 8 | M |
| 14 | `pane` | 915 | 14,074 | 14,505 | 31 / 26 | L |
| 15 | `scrollfwd` | 942 | 13,166 | 13,627 | 1 / 0 | M |
| 16 | `prset` | 1,004 | 12,241 | 12,772 | 23 / 26 | L |
| 17 | `tagging` | 402 | 11,963 | 12,572 | 3 / 6 | L |
| 18 | worktree setup into `gitwt` | 735 | 11,345 | 12,033 | 4 / 3 | L |
| 19 | record 1: `fields`, `NewWithData` and the literal codemod | 440 | 10,905 | 11,643 | 278 files with literals | M |
| 20 | record 2: lock, actor, mailbox, snapshot, state, wrappers | 855 | 10,375 | 11,433 | runtime only | L |
| 21 | record 3: writers | 1,837 | **8,538** | **9,596** | runtime only | L |

- **PR 1.** Measured at `ec9d0f69e` on `refactor/instance-writelease` (local, not merged): `session/instance` is 22,760 lines in 84 files, `session/writelease` 860. The simulation had 22,715, so every later row is the simulated one plus 45 (nominal) or 30 (pessimistic). The branch was read, not built or tested here. It follows rule 1 (a value field plus a `Holder` port), added the new entry points to the caller guards, and needed import-budget raises in 7 caller packages; expect both in later PRs.
- **PR 2.** `Instance.start` ([`instance.go:1747`](../../session/instance/instance.go)), `StartWithCleanup` and `NewInstanceWithCleanup` have no production caller. Ten test files in `session/` and three in the package use them (one needs the `integration` tag). Remove `startMu` and rewrite the comments that still reason about it (`instance.go:1295-1314` and `:1472-1473`, `instance_claude.go:106`, `session/gitwt/manager.go:25`, `session/instance_tagging_race_test.go`). The two paths differ, so list each assertion that depends on the old one first. Done: `session/instance` measures 22,466 lines (13 under the 22,479 above); line references in this bullet predate the deletion.
- **PRs 4 and 5** landed as one PR, ahead of the spike. Done: `session/instance` measures 20,920 lines in 79 files (33 over the 20,887 above), `session/repopath` 1,271, `canonical` 125, `programkind` 105, `sessionevents` 85. `Instance.WorkspaceKey` stayed behind.
- **PR 3 exit criteria**, all compiled: the two-alias embedding with an outside package that fails to reach `mu`; the mailbox, `Tx`, wrappers and `LiveInstance` (including pointer publication order and the bare-instance inline path); the Claude commit functions; `NewWithData` with one codemodded test file; a clean `go vet` (copylocks); `-race` on a concurrency test. PRs 19-21 start only after it passes. No-go means they are dropped and the target is missed, so decide before spending the L-class PRs.
- **PR 14.** The 7 forwarders are `CapturePaneContent`, `GetPTYReader`, `HasUpdated`, `Preview`, `SendKeys`, `SendKeysN`, `WriteToPTY`, because `claudectl.InstanceContext` and the lease-carrying submit interfaces mix pane and other methods.

**Checkpoints.** Re-measure after PR 11 (projected 17,013) and PR 18 (11,345). If `instance` is more than 300 over, take reserves.

**Reserves** (not counted): checkpoint and fork service (244), Claude reattach decisions into `claudeproc` (153), `session/backlogrole` (130), finishing the comment ceiling (about 500 lines after the record split).

## Guards each step must re-key

Every PR: lower the `session/instance` budget row; add `scoping-budget-raise:` lines where the import cap (42) or `gitwt`'s row (`files=5 loc=913 imports=9`) is exceeded; raise the import rows of caller packages; add the leaf's budget, `boundaries.txt` and `isolate_` rows and the depguard allow-lists that admit `session/instance`; `make gazelle`, `scandata -fix`, `make registry-generate`, `go test ./tools/ci/guardpaths`, the whole-tree lint and complexity checks.

| PR | Guard | Action |
|---|---|---|
| 1 | `terminal_write_guards_test.go`, `terminal_write_callers_test.go`, `terminal_write_pins_test.go`, `session/pane_submit_wiring_test.go:69` | the pilot's; confirm each still scans `writelease` |
| 5, 16 | `session/legacy_pr_readers_test.go:32-49` | re-key moved files |
| 8, 9, 11 | `instance_status_gate_test.go` (globs one directory) | drop stale allow rows; scan the leaves |
| 12 | `instance_program_extension_test.go` | pin the adapter |
| 14 | `terminal_write_callers_test.go:212` (`exemptFiles`, `exemptUnits`), write primitives by method name, `feature_flag_service_test.go:683` | key on the `pane` type; mutation-check |
| 15 | `testdata/BUILD.bazel` (`hand-build-files.txt:18`), the e2e scroll fixture script, `buf-lint-baseline.txt`; `ForwardScroll` is a write primitive | move together; extend the write guards |
| 17 | `instance_actor_setters_internal_test.go:24` | match the new call name; a stale name can pass |
| 19-21 | `//session/instance:go_sources` does not glob subdirectories, and `session`, `server/services` and `guardpaths` tests read it | add the `fields` and `record` sources to their data, or the scans miss them |
| 19-21 | `actor_cancel_test.go`, `instance_status_gate_test.go`, `TestAllTagRelevantSetters` | move to `record` and also scan `instance` |
| 19-21 | `server/deliverygate/sink_guard_test.go:254-263` (matches selections whose receiver type is `Instance`) | no change expected: a promoted `inst.Hidden` still has receiver `Instance`; only a read through a bare `fields.Data` value would not match |
| 19 | `make actor-field-guard` and `pr-field-guard` regexes (`inst.<Field> =`) | they would miss a two-level write such as `inst.Record.Path =`; the unexported embedded names make that uncompilable outside `instance`. Extend the regexes if a name is ever exported |
| 16, 18 | `make pr-field-guard`, `session/pr_state_writer_guard_test.go` | leaves must not assign `inst.<field>` |
| 6, 21 | `noarchivedrevival` file list | listed files lose declarations but must not be emptied |

Assume this list is incomplete; grep for every moved symbol and file name before each PR.

## Test strategy

The package has 76 test files (15,316 lines).

- Pin behaviour first where thin: launch strings per program, `ToInstanceData` round trip, PR reducer and tag fixpoint tables, `Restart` with a pi session ID arriving inside the suppress window.
- Move pure and component tests with their code; keep lifecycle tests on `Instance`. Budget the in-package test churn listed under the record layer into PRs 19-21.
- A static use of a removed method fails the build; a runtime type assertion silently returns false. Before PRs 8-18, grep for assertions naming each removed method, including build-tagged files.
- After every writer split, assert `Snapshot()` shows the new value, on actor-backed and bare instances.
- `-race` on leaf, `record` and `instance`; one test per lock order (`claudeSessionMu` then `i.mu`; `prPersistMu` then actor).
- Hermetic setup in any leaf that starts processes; `t.Parallel()`; mutation-check moved branches and extended guards.

## Risks

| Risk | Mitigation |
|---|---|
| The record split does not compile as drawn, or the wrapper surface is too wide | PR 3 spike before the component work; it gates PRs 19-21 |
| A later change exports an embedded name and reopens wholesale replacement | a compile-failure check from an outside package, added in PR 19 |
| A write and its snapshot store end up in different commands or locks | rules 6 and 7; one reviewer checklist item per L step |
| `pane`'s port stays as wide as the type it came from | review in PR 14; it holds no state, so folding it back is cheap |
| Call-site churn conflicts with other work | one PR at a time for PRs 14, 16, 19 |
| Per-package log levels are keyed by path (`STAPLER_SQUAD_LOG_LEVELS`) | note in each PR that moves log calls |

## Verified and inferred

**Verified:** totals, declaration spans, outside-user counts, interface conversion sites, the field and symbol references behind each port and the record closure, the literal count, leaf edges other than the broken `statusmgr` cycle, and no revival call in component or record declarations.

**Inferred:** every residual and allowance; that any split of the real package compiles (only the embedding shape was probed); that `scandata` handles a nested package; windows and build-tagged code (the passes used default linux tags).

## Open question for the owner

**Approve the record layer?** It is the only measured route under 10,000: components alone end at 11,350-12,050, and adding every reserve and the whole comment ceiling (724 lines) still leaves about 10,100-10,800. Its price is two extra packages, two unexported embedding aliases, a layer of thin wrappers, a mailbox rewrite in the most sensitive code, and a mechanical rewrite of about 1,000 literals. The lock stays private to the compiler. The alternative is to stop after PR 18 with a standing cap exception.
