# `session/instance` decomposition under 10,000 lines (2026-11-30)

Owner decision (2026-11-30): decompose `session/instance` architecturally so that it and every new package is under 10,000 non-test lines. This replaces section 3 and decision D1 of [remaining-packages-plan.md](remaining-packages-plan.md). Measured on `origin/main` at `dac75ef1b`.

## Verdict

- Today: **23,543** lines in 86 non-test files ([`budget.txt:6`](../../tools/bzl/scoping/budget.txt) caps it at `files=89 loc=24186 imports=42`).
- Two moves are needed:
  1. **Components** with their own state or role, used directly by consumers (`inst.Shells()`, `inst.Terminal()`) instead of through forwarders. This ends at about **11,350** (12,050 pessimistic), so it is not enough.
  2. **A record layer**, embedded by `Instance`: a public data-only package `session/instance/fields` and an internal package `session/instance/internal/record` with the lock, the actor, the snapshot and the writers. This ends at about **8,550** (9,600 pessimistic).
- Margin: about 1,450 lines, 400 pessimistic. No comment trimming is counted.
- `record` is about 2,700 lines and `fields` about 440; no other new package exceeds about 1,300.
- The numbers in this section and in [Ordered PRs](#ordered-prs) are the original simulation.
- The compile spike (PR 3) has run: **GO WITH CHANGES** ([results](#pr-3-spike-results)). The record layer still needs the owner's approval (see the last section).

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
8. **No type aliases to preserve old paths.** Outside users import the package that now owns a symbol, including the record vocabulary in [Changes 2](#changes-the-plan-needs). The only aliases are the two unexported embedding aliases under the record layer.
9. **Leaves are siblings (`session/<leaf>`), except `fields` and `internal/record`,** which are nested on purpose: `make pr-field-guard`'s `session/instance/*` exclusion and the [instance-lock-free-reads](../../.claude/rules/instance-lock-free-reads.md) glob (`session/instance/**`) then cover them without editing either.

## The record layer

**Membership is a closure, not a list:** a declaration belongs if it touches only data, lock, actor and snapshot fields and references only other record declarations or pure component symbols; what passes that test but is not record content (`InstanceOptions`, the program-extension registry, load migrations, hibernate and metric helpers) is then taken out by hand. Result: 212 declarations (2,692 lines), plus about 440 lines of struct data fields that go to `fields`. It holds the actor, `BuildSnapshot` ([`instance_snapshot.go:42`](../../session/instance/instance_snapshot.go)), the setters, `loadStatus`, the `*Locked` PR writers (`attachPRLocked`, `reconcilePRMirrorLocked`) and the Claude conversation writers. `AttachPR`, `ReconcilePRMirror` and `AttachScannedPR` persist through `prset` and stay in `instance`.

**Shape that keeps the lock private to the compiler.**

```go
// session/instance/fields: exported data fields, plus the public vocabulary (Changes 2).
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

- The simulation counted 31 runtime declarations taking `i.mu` and 50 using an actor send or storing the snapshot. Actor-send sites keep their text behind the wrappers; **field sites do not** ([Changes 1](#changes-the-plan-needs)).
- The spike found 12 core fields used by non-test runtime code and 28 unexported record functions and methods needing a package function plus a wrapper.

**The actor does not move as is.** `command` is `func(i *Instance)` ([`actor.go:20`](../../session/instance/actor.go)) and `instanceState` holds `*Instance` ([`actor.go:27`](../../session/instance/actor.go)); `record` can name neither. Design:

- `record` owns the mailbox: `command` becomes `func()`; `StartMailbox(r)` publishes the first snapshot and starts the goroutine, which after each command rebuilds the snapshot under `RLock` as `runActor` does now. `record.Call[T](ctx, r, func(*record.Tx) (T, error))` runs inline when there is no mailbox, as `callActor` does now.
- `instance` keeps `instanceState{inst *Instance}` and wrappers (`sendSyncValue`, `sendCtxValue`, `sendSyncErr`, `send`, `sendCtx`) whose closures capture `i`, so command bodies do not change.
- `LiveInstance` embeds `*Instance` and holds the record's mailbox handle. The `liveInstance` back-pointer stays in `instance`. The spike replaced `StartMailbox(r)` with two steps: `record.NewMailbox()` (not yet visible), then set `li.mb`, then `inst.liveInstance.Store(li)`, then `record.Attach(&inst.rec, mb)`, which publishes the mailbox pointer, the first snapshot and the goroutine. A command on the actor therefore always sees `LiveInstance()`.

**Struct literals.** Outside packages cannot set promoted fields in a literal, and cannot name the embedded types. They build with `instance.NewWithData(fields.Data{...})`, which like a bare literal publishes no snapshot and starts no actor; runtime fields are assigned afterwards. In-package literals cannot set `record`'s unexported field either, so they use the same helper.

- The spike's codemod rewrote 1,036 keyed `Instance{...}` literals in 281 files (6 non-test); empty literals need no change. 32 of them set a runtime or core field (31 in-package, one outside: `ExecutionTarget`, `server/adapters/instance_adapter_test.go`), which became a function literal that assigns after `NewWithData`. None was a by-value literal.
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
- **PR 6.** Done: `session/instance` measures 19,782 lines in 75 files, `session/claudeproc` 1,204 in 6. Adoption moved as `claudeproc.PickAdoptable` over an `AdoptionFilter` value; `Instance.detectAdoptableByPath` builds the filter from the same live fields as before. Log calls in the moved files are now under the `session/claudeproc` path for `STAPLER_SQUAD_LOG_LEVELS`.
- **PRs 7 and 8** landed as one PR. Done: `session/instance` measures 18,391 lines in 69 files, `session/proccontract` 612 in 5, `session/shells` 824 in 3. `ShellLaunch`, `ShellString` and the factory hook moved with the contract; `pinResolvedBackend` and `InitialPromptRepository` stayed. `Instance` holds a `shells.State` and exposes `Shells()`.
- **PRs 9 and 10** landed as one PR. Done: `session/instance` measures 17,466 lines in 68 files (12 under the 17,478 above); `session/sessiongoal` 183, `display` 294, `retrypolicy` 284, `driverrun` 200, `restartguard` 85. Differences from the table: `DriverControl` takes `*Instance`, so it stays in `instance` and `driverrun` has no `retrypolicy` edge; the continuation prompt takes a `PromptSource` that `instance` implements; `driverrun`'s port is title and join timeout; `ent/sessiongoal` is imported as `entsessiongoal` where both are needed.
- **PRs 11 and 12** landed as one PR. Done: `session/instance` measures 15,906 lines in 62 files (40 under the 15,946 above); `session/statusmgr` 449, `pisession` 1,128. The status type names are unchanged; `statusmgr.PiSource` is the pi port. `Instance` holds a `pisession.State`, exposes `Pi()` and dispatches to it through the `piController` adapter. `session.StatusProvider.GetStatus` takes a `statusmgr.StatusSubject`.
- **PR 13.** Done: `session/instance` measures 14,846 lines in 60 files (42 under the 14,888 above); `session/launch` 1,177 in 7. `Instance` holds a `launch.State` (trust store, prompt-file path) and builds a `launch.Input` in `launchInput`, with the session fields taken from one `Snapshot()` (unlike rule 6: raw reads raced with the setters, and every setter republishes the snapshot before returning). The MCP proof vocabulary, `SetMCPProofProvider` and the `PermissionMode*` constants moved with it and outside users import `launch`; `InitialPromptRepository` stayed. `Instance.Pi()` now returns a `PiConversation` view (`SessionID`, `WithSession`).
- **PR 14.** Done: `session/instance` measures 14,025 lines (49 under the 14,074 above); `session/pane` 980 in 5. `Instance.Terminal()` returns a view over `pane.Host`, implemented by an unexported adapter so `Instance` gains no port methods. The seven forwarders below stayed; `RestoreProcess`, `SetTmuxSession`, the kill methods and `GetTmuxSessionName` stayed with the runtime, and `BuildSubmittableInput` moved with the pane. `*Instance` no longer satisfies `streamhub.SessionController`; the hub gets `Terminal()` plus the instance's escape-analytics methods, which it asserts for at runtime.
- **PR 15.** Done: `session/instance` measures 13,120 lines in 52 files (46 under the 13,166 above); `session/scrollfwd` 989 in 11. `Instance` holds a `scrollfwd.State` (the lease) and exposes `Scroll()` over a `scrollHost` adapter, so the port has the program, title, alt-screen flag, detected status, send, capture and scrollback the plan names, and no `statusmgr` import. `IsIdleStatus` moved to `session/detection` (the gate needs it and `instance` cannot be imported); `autonomous` imports it from there. The golden captures moved with their tests, so the `session/instance/testdata` package is gone. `ErrScrollForwardResizeRaced` is exported for the instance wiring test.
- **PR 16.** Done: `session/instance` measures 12,164 lines in 48 files (77 under the 12,241 above); `session/prset` 1,064 in 7. `Instance` holds a `prset.State` and exposes `PRTracker()` over a `prHost` adapter. The in-memory writers and the `*Locked` functions stayed for the record layer; `FindPR`, `IndexOfPR`, `MirrorDiffers` and the metric recorders are exported from prset for them. `PRMirror`, the persister interfaces, the mirror outcome constants and the error sentinels are imported from prset. `prset.SetEditor` is asserted at runtime, so `session/prset_seams_test.go` pins `*Storage` against all three storage seams. The persist lock keeps the one documented exception, and prset's package comment states the order.
- **PR 17.** Done: `session/instance` measures 11,910 lines in 48 files (53 under the 11,963 above); `session/tagging` 406 in 4. Smaller than the 402 moved lines the table counts, because the tag writes themselves stay with the lock in `Instance`: `tagging.State` takes the tag, provenance and suppression fields as pointers and the lock-holding methods (`AddTag`, `SetTags`, `ApplyLLMTagResult`, `reclassifyTagsLocked`) remain as shells that call it and publish the snapshot. `TagBacklogWork`, `TagBacklogRevision`, `TagBacklogReview`, `UnclassifiedTag`, `LlmSentinelRuleID`, `IsReservedTag` and the tag error types are imported from `tagging`; `TagAutonomous` stayed with the backlog role constants.
- **PR 18.** Done: `session/instance` measures 12,015 lines in 48 files, 224 fewer than main's 12,239 (`wc -l` over the non-test `.go` files, the same count `scoping budget` uses); `session/gitwt` grows to 1,093 lines. The setup moved as `gitwt.Provision(ProvisionInput) (ProvisionResult, error)`, which holds no lock and reads no `Instance`; `Instance.applyProvision` records the worktree, branch and divergence warning and republishes the snapshot in one `i.mu` section, and `setupFirstTimeWorktree` reads its inputs under `i.mu`. That fixed a race: `CreationWarning` used to be written outside `i.mu` (`TestSetupFirstTimeWorktree_NewWorktree_should_NotRaceWithSnapshotWriters_When_CreationWarningIsSet` fails under `-race` on the old code). `applyProvision` now assigns the warning every time, so a retried setup that no longer diverges clears it. `EnsureDirectorySessionPath` moved to `gitwt` because `Provision` needs it. `CreateBacklogWorktree` and the backlog branch helpers stayed in `instance`.
- **PR 19.** Done: `session/instance` measures 11,695 lines in 49 files (323 fewer than main's 12,018); `session/instance/fields` 409 in 1. `fields.Data` holds 98 exported field declarations (including the embedded `ReviewState` and `RetryState`); `ExecutionTarget` and `GitBackend` stayed in `Instance` because they are runtime objects. `Instance` embeds `data = fields.Data` under the unexported alias (the only alias, as in the design above) and `NewWithData(fields.Data) *Instance` replaces keyed literals: 1,085 literal sites in 293 files were rewritten by a type-aware codemod (empty literals need no change), none by value. Sites that also set a runtime or unexported field became a function literal that assigns after `NewWithData`. Build, `go vet` (default and the CI tag set) and the `-race` tests of every touched package pass; `go vet` for darwin passes; `go vet` for windows could not load the touched package graph (`testutil/tmuxreap` excludes every file there; not compared with main). The legacy-PR-reader scan gained a row for `fields/data.go` and `scandata -fix` added `fields:go_sources` to the `session` and `server/services` test data; mutation checks (row removed, label removed) fail both scans.
- **PR 20 is split in two at the lock.** **20a (this entry):** `internal/record.Record` now embeds the data block and a private `core` (lock, snapshot pointer, status mirror, started flag); `Instance` embeds it as `rec` and reaches the core through four accessors, so 523 selector uses of `.mu`, `.snapshot`, `.statusMirror` and `.started` in 61 existing files of `session/instance` (tests included) became calls (`i.mu()`); the PR changes 68 files there counting the new, renamed and BUILD files (both counts from `git diff` of the PR's first commit). A type-aware codemod made the change; it needed no second pass in any tag set or on darwin. A reflection test (`TestInstanceRecord_should_ExposeNoLockShapedMember`) fails if any exported method result or field of `Instance` or `LiveInstance` is a mutex, a sync/atomic type, a `sync.Locker` or a `record` type. `session/instance` still measures 11,700 lines in 49 files, because the four field declarations and their comments moved to `record` (57 lines) and the accessors and `NewWithData` take their place; this step buys the compiler-private lock, not lines. **20b (next):** the actor and mailbox (`callActor`, `runActor`, the `command` type changed to `func()`), `BuildSnapshot`, the status and state reads and the `LiveInstance` attach order, which is where the 830 lines move.
- **PR 20b-1 (actor, mailbox, snapshot).** Done: `session/instance` measures 11,125 lines in 49 files (350 fewer than main's 11,475, `wc -l` over the non-test `.go` files); `internal/record` grows to 436 lines in 3 files (`mailbox.go` 155, `snapshot.go` 217, `record.go` 64). Moved: the mailbox and its goroutine, `callActor`'s transport (`record.Call`), `Send`, `SendSync`, `BuildSnapshot` and the lazy `Snapshot` path; `command` inside the mailbox is `func()`. `actor.go` keeps `instanceState` and the instance-typed wrappers. The attach order is `NewMailbox`, the handle's `mb`, `liveInstance.Store(li)`, `record.Attach`; senders pick the mailbox from the `LiveInstance`, not from the record, so a sender that sees the back-pointer always queues (`TestNewLiveInstance_should_QueueCommandsSentBetweenTheBackPointerAndTheActorStart` fails when the back-pointer is stored after the window). `creationProgressUpdatedAt` moved into the core (8 sites) because `BuildSnapshot` reads it. The legacy-PR projection `record` needs (`ProjectLegacyPRMirror`, `LegacyPRMirror`, `PRWebURL`, `PRsAllTerminal`) moved from `prset` to `session/domain`, so `record` imports only `domain` and `fields` and keeps its `!github` boundary; a prset test pins `domain.PRWebURL` against `github.ParsedGitHubRef.HTMLURL`. **20b-2 remains:** the status and state reads (`instance_state.go`), `state_machine.go` and the review/turn-end helpers, which are exported methods on `Record` that promote onto `Instance`.
- **PR 20b-2 (state and status reads).** Done: `session/instance` measures 10,583 lines in 49 files (369 fewer than main's 10,952, `wc -l` over the non-test `.go` files); `internal/record` is 816 lines in 4 files. 42 exported methods that read or write only the data block and the core (status and started reads, the legacy writers such as `MarkViewed` and `SetRetryProgress`, and the plain getters) moved to `record/state.go` as methods on `Record`, so they promote onto `Instance` with unchanged names and no wrappers. **Not moved**, because they call the actor, the transitions or other packages: `Approve`/`Deny`, `Touch`, `ForceStatus`, `RecoverFromStopped`, `StatusAndFailureReason`, `CreationProgressUpdatedAt`, `FailureReason`, `GetEffectiveStatus` and the detected-status reads, `AcquireTerminalView`, `HibernateAutomatically`, the `GitHub()` view and its predicates (`repopath`), `SupportsTranscript` (`programkind`), `state_machine.go` (its guards take `*Instance`) and `status_mapping.go` (`detection`).
- **PR 21 (writers).** Done: `session/instance` measures 9,215 lines in 49 files (`wc -l` over the non-test `.go` files, after merging #1964, which added 30), 1,368 fewer than the 10,583 after #1958, **under 10,000**; `internal/record` is 1,845 lines in 9 files (from 816), `session/domain` 6,242 in 53, `session/prset` 990. Moved into `record`: the field setters that need nothing outside the data and the core (`setters.go`), the status primitives and the creation fence with `failureReason`, `creationEpoch` and `creationCancelFunc` now in the core (`status.go`; `LoadStatus` is the only writer of `Status`), the Claude conversation state with `claudeSessionMu` and every section that nests the instance lock inside it (`claude.go`), and the in-memory PR set writers with `UpdatePRStatus` (`prs.go`). The core now holds the mailbox pointer: `record.Bind` publishes it and then runs the callback that stores the `liveInstance` back-pointer, and `callActor`, `send` and the record's own setters all route through `record.Do`/`Post`, so there is one publication point. The PR writers report logging and the link-count metric through `record.PRHooks`. `PRStatusUpdate`, `PRUpdateResult`, `FindPR`, `IndexOfPR` and `ErrCannotPinArchivedSession` moved to `session/domain`; `PRMirror` and the outcome constants stayed in `prset` (`record.ReconcilePRMirror` takes the drift verdict as a function). **Not moved**, because they need a package `record` may not import or runtime state: the tag writers and `reclassifyTagsLocked` (`tagging`, `pkg/classifier`), so `SetProgram`, `SetTitleDirect` and `SetGitHubResolution`; `applyWorktreeDetectionLocked` (`repopath`); `AttachPR`, `AttachScannedPR`, `ReconcilePRMirror` and `SetGitHubPR`/`SetGitHubPRNumber` (persist); the archive family (pi, transitions); `SetAutoApprove` (restart); `SetInitialPromptSentAt` (persist); `UpdateTerminalTimestamps` and `Touch` (`sessionevents`); `RecoverFromStopped` and `RetryNow` (revival); `TryBeginRetry`, `retryExhausted` and `IsRetryPending` (`retryInFlight`). Guards re-keyed: the status-write scan allows only `record/status.go:LoadStatus`, the captured-write gate covers `record`'s `ask`, `exec`, `write`, `Do`, `Post`, `MutatePR`, the `ReconcilePRMirror` drift func and the `PRHooks` funcs (and fails if any of those names stops matching), a new scan rejects a write to a tag-relevant field in `record`, and `legacy_pr_readers_test.go` lists `record/prs.go` and `setters.go`. `UpdatePRStatus` now stores its snapshot before releasing the lock (it stored after on main, so an older snapshot could overwrite a newer one). The remaining reserves are not needed for the size goal.
- **Reserves 1-3 (PR #1950).** Done: `session/instance` measures 11,791 lines in 48 files (`wc -l` over the non-test `.go` files, the count `scoping budget` uses), 227 fewer than main's 12,018. The first estimate for these three reserves was about 1,580 lines and was wrong: it summed declaration lines (`UpdateDiffStats` 91, the registry 60, the PTY vocabulary 100 and so on), but the public methods stay on `Instance` as thin adapters (`UpdateDiffStats` is now about 15 lines plus a 14-line pause helper), the `HistoryAdapter` interface and the hooks stay because they name `*Instance`. Moved: diff-stat refresh into `gitwt.Manager.RefreshDiffStats` (`session/gitwt` 1,093 -> 1,189), the history registry into the new generic `session/historyregistry` (55; it cannot join `historyadapters`, which imports `instance`), and `PTYDiscoveryConfig` and `DiscoveryMode` into `session/ptydiscovery` (866 -> 957) with `GetMuxExternalPermissions` going to `session/domain`.
- **Reserve 4 (PR #1952).** Done: `session/instance` measures 11,302 lines (11,475 on main before, 173 fewer; the new `session/workspacequery` is 160, so total code is about flat). `GetVCSInfo`, `ListAvailableTargets`, `validatePathSecurity` and the result types moved; the four `Instance` methods stay as adapters, and `switchWorkspaceLocked` stayed. It also fixed unlocked reads and writes of the worktree wrapper and `MainRepoPath` behind `getRepoPath`.
- **PR 3 exit criteria**, all compiled: the two-alias embedding with an outside package that fails to reach `mu`; the mailbox, `Tx`, wrappers and `LiveInstance` (including pointer publication order and the bare-instance inline path); the Claude commit functions; `NewWithData` with one codemodded test file; a clean `go vet` (copylocks); `-race` on a concurrency test. PRs 19-21 start only after it passes. No-go means they are dropped and the target is missed, so decide before spending the L-class PRs.
- **PR 14.** The 7 forwarders are `CapturePaneContent`, `GetPTYReader`, `HasUpdated`, `Preview`, `SendKeys`, `SendKeysN`, `WriteToPTY`, because `claudectl.InstanceContext` and the lease-carrying submit interfaces mix pane and other methods.

PRs 19-21 start after PRs 16 and 17, not only after the spike ([Changes 3](#changes-the-plan-needs)).

## PR 3 spike results

**Verdict: GO WITH CHANGES.** The split compiles against the real code. The spike was a throwaway on `origin/refactor/instance-moves-1` at `ef951dbf9` ([#1913](https://github.com/tstapler/stapler-squad/pull/1913), PRs 4 and 5, open at the time), go1.26.6. It is not committed, so the numbers below cannot be re-run from this repository.

It moved a closure of 246 declarations plus the struct's data and core fields, using `go/types`-driven rewriting and hand fixes. The components of PRs 6-18 were not extracted first, so their pure parts that `record` needs went into `record` or `fields`. The private surface used one package function per core field (`record.MuRef(r)`), not `record.Core(r).Mu`, which was not compiled.

### Exit criteria

| Criterion | Result |
|---|---|
| Two-alias embedding; outside package cannot reach the lock | Met. Importing `internal/record` fails; `a.rec`, `a.core`, `a.data`, `a.mu`, `a.muRef()`, `a.Record`, `a.Data` and `var _ sync.Locker = a` fail to compile |
| Mailbox, `Tx`, wrappers, `LiveInstance`, publication order, bare inline path | Met |
| Claude commit functions | Met: `CommitConversation`, `CommitReviveOutcome` |
| `NewWithData` with codemodded tests | Met, on every literal |
| Clean `go vet` | Met: `go vet ./session/instance/...` and `go vet -copylocks ./...` exit 0 |
| `-race` on a concurrency test | Met: 11 actor and spike tests, `-count=20`, 220 of 220 passed |

### Build and cycles

- All 1,204 packages and test variants type-check with no errors for: linux with `integration,gitoracle,sinkguard,harness,live_github,e2e_ghsignal`; darwin/arm64 with the same tags (cgo off, so `darwin && cgo` files were excluded). With `race,otelcauto,s14_failing` on linux, 1,203 packages, no errors.
- windows/amd64 with `integration` reports 24 errors, none naming `session/instance` (not compared with the base).
- No import cycle. `record` imports `fields`, `session/domain`, `programkind`, `repopath`, `sessionevents`, `pkg/classifier` and `log`. The `prset`, `tagging` and `shells` edges in [Components](#components) do not exist yet, so they are **not verified**.
- `go test -race ./session/instance/...`: no data race; the only two failures are source-scanning guards (below). Tests in other packages were type-checked but, apart from guard subsets, not run.

### Size

Non-test lines, `wc -l`:

| Package | Before | After |
|---|---|---|
| `session/instance` | 20,942 | **17,443** (81 files) |
| `internal/record` | 0 | **3,295** (plan: about 2,700) |
| `fields` | 0 | 645 (311 data, the rest vocabulary; plan: about 440) |

The wrappers in `instance` are 167 lines (plan allowance 175, 245 pessimistic).

`instance` lost 3,499 lines. Some of that belongs to component rows already in the table: tag manager, PR rules and PR metrics (207) certainly, and PR writers, retry setters, turn-end and review-state code (438) possibly. Taking 2,850 to 3,290 as the record layer's own share, and adding the 55 lines PRs 4-5 landed above their row, the projected end state is **8,100 to 8,550 nominal and 8,800 to 9,250 pessimistic**, against the plan's 8,550 and 9,600. This projection is inferred.

### Churn

- 342 tracked files modified: 95 under `session/instance` (58 tests) and 247 outside it (230 tests, 17 non-test), plus about 40 new files.
- 384 core-field sites in 48 files (29 tests) were rewritten to accessors. Afterwards non-test runtime code had 264 accessor calls, 114 of them for the lock.
- Outside files naming a moved vocabulary symbol: 14 non-test, 21 tests.
- Tests that reached `LiveInstance`'s `mailbox`, `ctx` or `cancel` use mailbox methods (`Pending`, `Err`, `Cancel`).

### Actor ordering

Preserved. Both send paths, the runtime wrappers and `record`'s own setters, load one mailbox pointer and use one buffered channel of capacity 32; the loop still runs one command, then republishes the snapshot under `RLock`; the inline and stopped-actor paths are unchanged. `send` stays unordered, as today (one goroutine per call).

Checked by: the existing `TestActor*` and `TestSend*` tests; 30 commands alternating between the two paths, queued one at a time behind a blocked actor, ran in enqueue order; 8 concurrent senders of 200 commands each kept per-sender order; a command on the actor saw `LiveInstance()`; a stopped actor returned `context.Canceled`. All under `-race`. One difference not covered by a test: a sender racing `NewLiveInstance` between the back-pointer store and `Attach` runs inline.

### Changes the plan needs

1. **Field sites change text.** An accessor is a method, so `i.mu.Lock()` becomes `i.muRef().Lock()` (any name), and a value field becomes `*i.failureReasonRef()`. PR 20 carries a codemod of about 380 sites as well as the mailbox.
2. **Public vocabulary needs a public home.** Outsiders cannot name anything in `internal/record`, and rule 8 forbids aliases. 17 symbols are used outside the package: `PRMirror`, `PRStatusUpdate`, `MirrorInSync`, `MirrorCorrected`, `MirrorUnrepresentedSkipped`, `FindPR`, `PRsAllTerminal`, `ProjectLegacyPRMirror`, `InitialPromptRepository`, `ErrCannotPinArchivedSession`, `LlmSentinelRuleID`, `UnclassifiedTag`, `TagBacklogWork`, `CounterByLabel`, `NewCounterByLabel`, `ComputeContentSignature`, `TransitionDef`. Put each in `prset`, `tagging` or `fields`. `ErrDuplicateTag`, `ErrTagTooLong`, `ErrTooManyTags` and `MaxTagLength` need one too (the spike aliased them). `TransitionDef.Guard` and `After` take `*Instance`, which `record` cannot name: drop the parameter (nothing sets either hook) and move `TransitionDefs` with the type.
3. **Order after the component PRs.** `record` calls PR rules, PR metrics and the tag manager. PRs 16 and 17 must expose them with exported APIs first (`record` cannot call the unexported `prMetrics.observeSessionPRCount`). The tagging value-in, value-out reducer was **not** tried.
4. **Keep a `Tx` constructor.** In-package code and tests build `&instanceState{inst: i}` directly, so the wrappers need `record.TxFor(r)`. The capability token stays a convention, as today.
5. **Guards.** See the updated rows for 19-21 below.

**Checkpoints.** Re-measure after PR 11 (projected 17,013) and PR 18 (11,345). If `instance` is more than 300 over, take reserves.

**PR 18 checkpoint: hit.** `instance` measures 12,015 against the 11,345 projection, 670 over (18 under the pessimistic 12,033), so the rule above says take reserves. The row's 735 moved lines were not reproduced: PR 18 removed 224 net. In `instance_worktree.go` I can account for about 500 of the 735 (the 224, the backlog worktree helpers at lines 102-221, 120 lines, and the diff-stat group at lines 392-550, about 160 lines); the rest is unidentified. To get under 10,000 from here `instance` must still lose 2,015 lines. The table's PRs 19-21 move 3,132 (440 + 855 + 1,837), which would end near 8,883 if every moved line left `instance`; the pessimistic column ends at 9,596, or about 9,578 after the 18-line gap, leaving roughly 420 lines of margin, and the record layer's wrappers (167 lines) and the PR 3 spike are the unmeasured part. Reserves to take next, largest first: checkpoint and fork service (244), Claude reattach decisions into `claudeproc` (153), `session/backlogrole` (130; the 120-line backlog worktree helpers above fit here), then the comment ceiling. The first three total 527. Numbers: `wc -l` of the non-test files in `session/instance/` at each commit.

**Baseline drift.** PR 17's entry says 11,910 (its branch before merging main); main measured 12,239 at the #1946 merge and `budget.txt` still said 12,601. Counted per commit over `session/instance` non-test files: 12,254 at 056deb065 (main before PR 17); 11,910 at PR 17's head (-344); #1934 (session lifecycle) added 318 and #1935 (snapshot and Claude locking) added 29 on main; the #1946 merge diff then shows -362 against main's 12,601, which was 12,254 + 318 + 29 = 12,601 (the row was exact before #1946 and the merge did not lower it). 12,239 - 11,910 = 329, which is those 347 lines less 18 that I attribute to merge resolution (inferred, not traced). So the 586 "saved" first quoted for PR 18 compared against a stale row; the real saving is 224.

**Reserves** (not counted in the table). Done: reserves 1-3 (-227) and reserve 4 (-174). Reserve 8 (the hermetic no-ops) is dropped: `instance`'s own `main_test.go` cannot import a package that imports `instance`. Remaining, with sizes carried from the first plan and not re-measured (declaration counts, so expect the removable part to be smaller, as it was for reserves 1-4): checkpoint and fork service (244; `instance_checkpoint.go` is 303 lines in total), Claude reattach decisions into `claudeproc` (153), `session/backlogrole` (130), and finishing the comment ceiling (about 500 lines after the record split).

**Distance after #1949 through #1954 (from commands).** On the merged tree (#1952 and #1954 together), `wc -l` over the non-test `.go` files in `session/instance` gives 10,952 (main alone is 11,302; #1954 removes 350 net), so 953 lines remained at that point; 20b-2 removed 369, so 584 remain (10,583 by the same count). PR 21 (above) closed that gap on its own: 9,215 with #1964 merged. `session/instance/internal/record` is a separate package. Re-measure after the next merge.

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
| 19-21 | `instance_status_gate_test.go`, `TestAllTagRelevantSetters` (both failed in the spike) | move to `record` and also scan `instance` |
| 19-21 | `actor_cancel_test.go` `TestActorCommandsDoNotWriteCapturedVariables` (**passed silently** in the spike; it globs only `session/instance/*.go`) | scan `record` too; mutation-check |
| 19-21 | `session/legacy_pr_readers_test.go` (failed: `fields/data.go` and five `record` files name the PR scalars) | add rows |
| 19-21 | scoping budget: 18 lines over in 12 packages (an import row each, +1; `instance` +2 imports and 2 files; 5 small LOC overruns) | raise rows, add `fields` and `record` rows |
| 19-21 | `server/deliverygate/sink_guard_test.go:254-263` (matches selections whose receiver type is `Instance`) | no change expected: a promoted `inst.Hidden` still has receiver `Instance`; only a read through a bare `fields.Data` value would not match |
| 19 | `make actor-field-guard` and `pr-field-guard` regexes (`inst.<Field> =`) | they would miss a two-level write such as `inst.Record.Path =`; the unexported embedded names make that uncompilable outside `instance`. Extend the regexes if a name is ever exported |
| 16, 18 | `make pr-field-guard`, `session/pr_state_writer_guard_test.go` | leaves must not assign `inst.<field>` |
| 6, 21 | `noarchivedrevival` file list | listed files lose declarations but must not be emptied |

Passed unchanged on the spike tree: `make actor-field-guard`, `pr-field-guard`, `ptmx-field-guard`, `lint-custom`, depguard over `./session/...` and `./server/...`, `tools/ci/guardpaths`, and the `sinkguard` tests in `server/deliverygate` and `server/services` (filtered by name). Not run: Bazel, gazelle, `scandata`, the complexity gate, whole-tree lint and `registry-generate`.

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
| The record split does not compile as drawn, or the wrapper surface is too wide | retired by the spike for compilation; apply [Changes 1-5](#changes-the-plan-needs) |
| The component packages `record` imports form a cycle or need a wider API | not tried by the spike; check in PRs 16 and 17 |
| A later change exports an embedded name and reopens wholesale replacement | a compile-failure check from an outside package, added in PR 19 |
| A write and its snapshot store end up in different commands or locks | rules 6 and 7; one reviewer checklist item per L step |
| `pane`'s port stays as wide as the type it came from | review in PR 14; it holds no state, so folding it back is cheap |
| Call-site churn conflicts with other work | one PR at a time for PRs 14, 16, 19 |
| Per-package log levels are keyed by path (`STAPLER_SQUAD_LOG_LEVELS`) | note in each PR that moves log calls |

## Verified and inferred

**Verified:** totals, declaration spans, outside-user counts, interface conversion sites, the field and symbol references behind each port and the record closure, the literal count, leaf edges other than the broken `statusmgr` cycle, and no revival call in component or record declarations.

**Inferred:** every simulated residual and allowance, and the spike's end-state projection; that the component packages compose with `record`; that `scandata` handles a nested package. The simulation passes used default linux tags; the spike covered the tags listed in [Build and cycles](#build-and-cycles).

## Open question for the owner

**Approve the record layer?** It is the only measured route under 10,000: components alone end at 11,350-12,050, and adding every reserve and the whole comment ceiling (724 lines) still leaves about 10,100-10,800. Its price is two extra packages, two unexported embedding aliases, a layer of thin wrappers, a mailbox rewrite in the most sensitive code, and mechanical rewrites of about 1,000 literals and 380 field sites. The lock stays private to the compiler. The alternative is to stop after PR 18 with a standing cap exception.
