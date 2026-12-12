# Architecture Review: remote-command-transport
**Date**: 2026-12-08
**Verdict**: CONCERNS (final re-review 2026-12-09: no remaining BLOCKER; see "Final re-review" at the end)

Method: read `plan.md`, `requirements.md`, ADR-001..006 and `research/architecture.md`, then checked plan citations against the worktree at `f6b798896`. `docs/adr/ADR-000-architecture-constitution.md` does not exist, so there are no constitution violations to list. `kibitzer` was not run; this review rests on direct code reads and grep.

## Citation check (VERIFIED against code)

- `RemoteExecutionTarget` holds `*sshtransport.SSHRunner` at `session/proccontract/execution_target.go:100`; ctor arg at `:109`; `Runner()` at `:119`.
- `session/pane/io.go:63` asserts `remote.Runner().(*sshtransport.SSHRunner)`, then `sshtransport.NewSSHPtyFactory(sshRunner)` at `:79`.
- Health prober holds `*SSHClientPool` / `*SSHRunner` at `session/sshremote/health_prober.go:103-104` and uses `Subscribe`/`Evict`/`Peek` at `:199`, `:287`, `:289`.
- Approval relay holds `*SSHClientPool` at `session/sshremote/approval_relay.go:221` and subscribes at `:435`.
- Construction sites hold: `server/server.go:874`, `sessioncreate/remote.go:170-186` and `:314`, `remote_service.go:68`.
- `shellQuote` / `buildRemoteCommand` are unexported at `session/sshtransport/ssh_runner.go:687,695`. `WrapRemoteCommand` is at `session/tmux/remote_env.go:55`.
- `SSHTarget` has no dial hook today (`ssh_pool.go:22-33`), so Story 3.2.1 is real work, not a rename.
- `sessioncreate` already imports `server/services/remote` and its depguard row allows it (`.golangci.yml:1750+`), so the registry placement in ADR-006 causes no cycle.

The plan's claims about the current code are accurate. The problems are in the design the plan builds on top of it.

## Blockers

- [x] **Story 2.1.4 / Epic 4.1 / Story 1.2.1 (path-conditional scope and ordering)** — The Effort section says Path A skips Stories 2.1.1, 2.1.2 and 2.1.4. But Story 4.1.1 builds the stdio kind through `registry.Build`, and ADR-006's "no `switch Kind`" rule needs the registry for any second kind, including `stdio` under Path A. Story 1.2.1 (Phase 1) also asserts `registry.Build` returns `ErrKindDisabled`, yet the registry is only created in Phase 2 (Story 2.1.4). As written, Path A has no component to host the `stdio` factory, and Phase 1 has an unbuildable acceptance test. — Make Story 2.1.4 (Transport, Factory, registry, ssh factory, caller switch) path-independent and move it before Story 1.2.1's `registry.Build` assertion, or split 1.2.1 into the spec and a registry-level test that lands with 2.1.4. Fix the Path A task list and the effort totals (Path A keeps 2.1.3 and 2.1.4; only 2.1.1 and 2.1.2 are conditional, and 2.1.2 is only needed if `Runner` is not an `*SSHRunner`).

- [x] **Story 3.1.1a (`config/types.go` `Validate` by kind)** — Per-kind validation needs `CommandArgv`, `TargetName` and `Expand`, which the plan places in `session/cmdtransport/argv.go`. `config` is the lowest layer (`server -> session -> config/pkg`), and today it imports only `session/domain` and `log` (`config/types.go:3-10`). Making `config` import `session/cmdtransport` inverts the dependency rule and drags `creack/pty` and `safeexec` into `config`. — Put the pure value types and grammar (`CommandArgv`, `TargetName`, `Placeholder`, `Validate(kind)`) in a dependency-free location below both (e.g. `session/domain` or a small `pkg/` package), with `cmdtransport` importing it. Keep process-dependent pieces (`ResolveBinary`, `AllowedEnv`) in `cmdtransport`. Update Stories 1.1.1 and 3.1.1 file lists and the `isolate_cmdtransport` allow list accordingly.

- [x] **Story 2.1.4 / Story 4.2.2 / Story 4.2.5 (Transport lifetime and sharing)** — `registry.Build(rc)` is described as called from `TestRemoteConnection`, `BuildRemoteHealthProber`, `sessioncreate` and `server.go`, each producing a `Transport`. Today every one of those shares state through `SSHClientPool` keyed by remote **name** (`remote_service.go:68`; `session_service.go:1210-1220` also injects a test pool). The plan never says who owns the shared per-remote state for the new kinds: the `CommandLimiter`, the `PersistentShell` (Story 4.2.2 requires "20 `Run` calls share one tunnel" and one process start), the parked approval bridge, and `Reconnects()`. A per-call `Build` yields a fresh limiter and a second persistent shell per call site, so the per-remote cap (R7), the latency mitigation (R13) and the reserved approval slot are all unenforceable. The relay is also built later with only a remote name (`sessioncreate/remote.go:314`), so it cannot receive a `Transport` unless the registry hands back the cached one. — State in ADR-006 and Story 2.1.4 that `Registry.Transport(rc)` returns a per-remote cached instance (keyed by name plus a config fingerprint, evicted on config change, like `SSHTarget.Fingerprint`), with a `Close`/`Evict` path. Replace `SSHClientPool func()` in sessioncreate `Deps` with that accessor and keep the test-pool injection seam as a registry option. Add an acceptance criterion: two `Build` calls for the same remote return the same limiter and shell.

- [x] **Story 3.1.1a/c, 3.1.1 `CreateRemote`, Story 2.1.4 AC (`grep -rn "rc.Kind"`)** — The plan says no `switch Kind` exists outside the registry and makes that a grep acceptance test. But Task 3.1.1a adds a per-kind `Validate` in `config`, Task 3.1.1c "branches by kind inside the service" to skip the host-key gate for `command`, `DraftRemoteTarget` rejects `command` by kind, and the UI shows kind-gated fields. This reintroduces the kind switch in at least `config`, `remote_service.go` and the converters, and makes the 2.1.4 acceptance test fail by construction. — Move kind-specific behaviour behind the `Factory` (Open-Closed): e.g. `Factory.Validate(rc) error`, `Factory.Capabilities()` (`RequiresHostKeyTrust`, `CommandBearing`, `SupportsDraftTest`), and let `CreateRemote` and `TestRemoteConnection` ask the registry. Narrow the grep AC to the intended set (registry, config schema validation delegating to the factory) once the capability seam exists.

## Concerns

- [ ] **Glossary `Transport.Probe` vs Story 5.1.2 `ProbeReport`** — `Transport.Probe` is `func(ctx) error` (architecture.md section 2), but the UI needs an ordered `ProbeReport` of `ProbeStep`s with a stderr tail and a hex dump. An `error` cannot carry that without a side channel. — Declare `Probe(ctx) ProbeReport` (domain type in the shared value package above) on the transport, and have the SSH adapter map its dial/host-key results into the same report.

- [ ] **Story 3.1.1b / 3.2.2 (who performs the SSH handshake)** — Story 3.2.1 adds `SSHTarget.Dial func(ctx) (net.Conn, error)` so the pool does the handshake; Story 3.2.2 has `cmdtransport.Dial(ctx, argv, identity, cfg)` implement a handshake timeout and the final-hop host-key callback. Two components both own handshake, timeout and host-key policy. — Pick one. Recommended: `cmdtransport` exposes only `DialProcess(ctx, argv) (net.Conn, error)` (a `ProcessConn`); `sshtransport` owns `ssh.NewClientConn`, handshake timeout and callback; `sshremote.KnownHosts` supplies the callback with the final-hop identity. That also keeps `cmdtransport` free of `x/crypto/ssh` outside tests.

- [ ] **Story 1.1.4 depguard allow list** — `isolate_cmdtransport` allows `$gostd`, `creack/pty`, `log$`, `session/tmux$`, `executor/safeexec$` but not `golang.org/x/crypto/ssh`, which Story 3.2.2 and the `ProcessConn` test import. Either the dial code moves (above) or the allow list and `boundaries.txt` row need the ssh import, plus a Bazel `deps` consequence. Also confirm `executor/safeexec` is an allowed import for `session/*` leaves in the existing rows (only `session/goalrunner` imports it in non-test code today).

- [ ] **Stories 2.1.2 / 2.1.4 depguard edits** — The plan names the `proccontract` row only. `isolate_pane` (`.golangci.yml:499`) and `isolate_sessioncreate` (`:1750`, which lists `session/sshtransport$` and `golang.org/x/crypto/ssh`) also change when their direct `sshtransport`/`ssh` imports disappear; leaf rule 4 requires "lists nothing unused". Add them to the Files lists and the lint gate.

- [ ] **`RemoteService` growth (`server/services/remote/remote_service.go`, 667 lines)** — Epic 3, 4, 6 add registry, factories, `ResolveSSHAlias`/list RPCs, flag checks, probe report and startup WARN to a package whose service already mixes TOFU, test-connection and prober construction. The revive 1000-line file limit is reported at the last line, so appending to this file is the risky move. — Keep new code in the files the plan names (`transport.go`, `factory_*.go`, `sshconfig_rpc.go`) and add an explicit task note not to add kind logic to `remote_service.go`; run whole-package `gocognit,gocyclo` as `leaf-packages.md` advises.

- [ ] **`LivenessTransport.Reset()` (ADR-004, Story 2.1.3b)** — `Reset` exists only so the SSH adapter can absorb `Peek`/`Evict`; for `command` it is a no-op. A method that half the implementations ignore is an Interface Segregation smell and hides the SSH-specific "dead client" logic (`health_prober.go:278-289`) inside the port. — Alternative: the prober asks for `Reconnects()` only and the SSH adapter performs eviction itself on client death; drop `Reset` from the port, or document why the prober must trigger it.

- [ ] **Story 4.1.3b / A' bridge placement** — `CommandUnixDialer` lives in `cmdtransport` and uses `Start` on the wrapper prefix, but under A' the runner is an `*SSHRunner`. The plan does not say how the dialer gets the argv/limiter for a `stdio`-kind remote, since `Transport.Approval` is built by the stdio factory from `RemoteConfig.Command`. Specify that the stdio factory builds both a `ProcessConn`-backed runner and a bridge dialer from the same `CommandArgv`, and that the bridge draws from the same per-remote limiter (ties to blocker 3).

## Nitpicks

- Glossary says `RemoteKind` has an "exhaustive switch only in the registry"; with the capability seam above, state that rule as "no switch, registry map only".
- `sshremote` still imports `sshtransport` for the `ErrUnknownHostKey` alias (`known_hosts.go`); the plan's depguard note says the import stays, but the `isolate_sshremote` row needs a check that `UnixDialer`/`LivenessTransport` do not leave unused entries.
- `TargetName` regex permits `/` and `:`; with `{target}` expanded into argv, add a test that a value like `a/../b` is acceptable to the wrapper contract or tighten the pattern.
- Story 1.2.2 reflection test over proto descriptors is good; consider the same descriptor walk for `RemoteConfigProto` to assert `command` is read-only on responses where the UI only displays it.
- Tech Debt Disposition covers the concrete-type leaks well; add one row for `server/dependencies.go` (1080 lines, composition root) stating the registry registration is a single append, to pre-empt hotspot concerns.

## Lens summary

- Lens 1 (structure): seam choice is sound and the `Isolate via seam` decision is honest; blockers are the config layering, Transport lifetime and the contradiction with the no-switch rule.
- Lens 2 (types): newtypes are right; they must sit below `config`. `RemoteKind` as a string with a `switch` in `config` leaks the sum type.
- Lens 3 (patterns): Registry of Factories is appropriate; it needs a capability surface and per-remote caching to be more than a lookup.
- Lens 4 (debt): table entries match the hotspots in `research/architecture.md`, with sized refactor-first/seam tasks; the gap is the Path A scoping above.

## Re-review (fresh reviewer, 2026-12-08, after repair pass)

**Verdict**: CONCERNS (A-B1..4 resolved; no new structural blocker; see the adversarial file for the two remaining blockers on the auth fence).

- A-B1 RESOLVED: Story 2.1.4 is path-independent and precedes any `registry.Build`/`Transport` assertion; the `ErrKindDisabled` registry AC moved from 1.2.1 into 2.1.4. Path A cost now includes it (recomputed: 41 stories, story rows sum 6,220k; A 4,760k, A-D 4,815k, A' 5,055k, B 5,740k raw, all re-derived by script).
- A-B2 RESOLVED, no cycle: `session/domain/remotespec` is stdlib-only; `config/types.go:3-10` already imports `session/domain`; no file under `session/domain` imports `config` (grep empty); `session/domain/backlogdto` is a precedent for a depguard-listed sub-package.
- A-B3 RESOLVED in design (registry-cached per name+fingerprint, `WithSSHPool`, accessor for the relay). Gaps: (a) nothing says who calls `Evict` on `DeleteRemote`/`UpdateRemote` (the registry only sees config via `RemoteLookup`, so delete is invisible unless the service calls it) or `CloseAll` at shutdown; (b) closing the cached transport on a config edit kills live session streams and parked bridges of that remote; say edit-in-use is refused or the old transport drains.
- A-B4 RESOLVED in intent (capabilities via Factory). Defects: Factory `Capabilities()` and the `remotespec` table both carry `RequiresHostKeyTrust/CommandBearing/...` (two sources of truth; make the table the only one and have Factory return it); the AC `grep -rn "rc.Kind" server/ session/ config/` matches only registry+table cannot hold (config `Validate` and the proto converters read/copy `rc.Kind`); narrow the grep to `switch`/`case` on Kind.
- NEW (Story 1.1.1c / 2.1.4 AC): "table keys equal registered factory kinds" fails in Phase 2 (only `ssh` registered) and permanently under Path A (`command` never registered) or Path B (`stdio` never). Assert registered kinds are a subset of table keys, and mark table rows path-conditional.

## Final re-review (fresh unanchored reviewer, 2026-12-09, after two repair rounds and the Phase 4 patch)

**Verdict**: CONCERNS. No BLOCKER. Epics 1.1 (remotespec), 2.1 (seam) and 3.1 (config/proto) are implementable as written; the items below are fixes to make while writing 2.1.4 and before Phase 4. Auth-fence and gate findings are in `adversarial-review.md` (Final re-review).

### Re-verified

- Registry lifecycle (A-B3 gaps a, b): CLOSED in text. Story 2.1.4 now has ACs for `Evict` after `UpdateRemote`/`DeleteRemote` writes, drain of idle shells and spares, in-flight completion, a 5 min stream deadline on a fake clock, and `CloseAll(ctx)` from graceful shutdown with `goleak`; Task 2.1.4e and ADR-006 agree. The existing pool already has `Remove`/`Evict`/`Peek`/`Subscribe` (`session/sshtransport/ssh_pool.go:118,364,393,416`), and `Subscribe` delivers `*ssh.Client` (`:118`), so Story 2.1.3's `Reconnects() <-chan struct{}` is a real conversion, covered by the 2.1.0 characterization tests.
- Single source of capabilities: plan glossary, Story 1.1.1, Story 2.1.4 and ADR-006 all say the `remotespec` table only; the subset assertion and narrowed `switch`/`case` grep are in Story 2.1.4.
- No `config` -> `cmdtransport` import; `remotespec` is stdlib-only. Epics/stories/tasks recounted: 13/47/89 (see adversarial file).
- Cross-document consistency of kinds, placeholders, flag names and every story/task reference: clean (script check).

### Remaining

- [ ] **A1. Who builds the registry, and how the CLI reaches it.** The three construction points are split across two composition roots: `RemoteService` at `server/server.go:838-839`, the prober at `server/server.go:874`, and `sessioncreate` `Deps` in `server/dependencies.go`. Story 2.1.4 says "one registration append in `server/dependencies.go`" but never says where the single `Registry` is constructed or how `server.go` receives it, and Task 4.1.4a has the CLI "build the transport through the registry with the same factory" while factories are registered only inside the composition root (unreachable from `cmd/`). Fix in Task 2.1.4b: export `remote.NewRegistry(opts)` and `remote.RegisterBuiltinFactories(reg, deps)`; build once in `dependencies.go`, pass to `server.go`; the CLI calls the same functions.
- [ ] **A2. Trust path for `sshconfig` is Path-A-only.** `remote trust` (Story 4.1.4) and `NeedsTrust` (Task 4.1.1e) sit in Epic 4.1, which is not executed under Path B, yet stage 2 alias remotes need host-key trust on every path (`RequiresHostKeyTrust`), the fence refuses `TrustRemoteHostKey` on the default config, and Story 5.1.3 shows "Saved, not yet trusted" for aliases. Fix: move 4.1.4 and 4.1.1e to Epic 4.0 (all paths), keyed on `RequiresHostKeyTrust` and not on kind `stdio`.
- [ ] **A3. Host-key identity design** (name charset, shared known_hosts, edit-then-mismatch): see S4 in the adversarial file; it affects Story 3.2.2 and 4.1.1a, not Epic 2.1.
- [ ] **A4. Stale numbers.** `implementation/pre-mortem.md:19` still says "13 epics, 42 stories, 81 tasks" (plan: 47 stories, 89 tasks). `decisions/ADR-001-...md:79` costs (A 5.1M, A-D 5.2M, A' 5.4M, B 5.8M raw) disagree with the plan's table (A 5,705k, A-D 5,760k, A' 6,000k, B 6,040k to 6,355k); its "Path A is smaller by roughly 0.7M" is about 0.3M to 0.65M by the plan's own numbers. ADR-006's capability list omits `SpawnsProcess`, which Story 1.1.1 includes.
- [ ] **A5. Under-specified in Epic 3.1 / 1.1 (fill in before the stories start).** Story 3.1.1b says the proto gains "a `capabilities` message" with no fields; list them (mirror the `remotespec` table) so the converter has no kind branch. State the `ssh` and `sshconfig` rows of the table: `sshconfig` sets `SpawnsProcess` only for proxied aliases, so a per-kind boolean cannot express it; either make it per-remote (resolved) or treat `sshconfig` as `SpawnsProcess=true`. Add the `featureflags.Spec` attribute and `flagsvc/feature_flag_mutation.go` to Story 1.2.3's Files (see S1).

### Verdict detail

BLOCKED/CONCERNS -> CONCERNS. The seam, registry, lifecycle and depguard/placement design hold against the code; A1 and A2 are the two items most likely to cause rework if left for the implementer to discover.
