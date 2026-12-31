# Implementation Plan: remote-command-transport

**Feature**: Let a stapler-squad remote reach its machine through an operator-supplied command (stage 1, e.g. `<wrapper> ssh <workspace> --`) and through `~/.ssh/config` aliases (stage 2), without changing direct remotes.
**Date**: 2026-12-08 (Phase 4 patch 2026-12-09: consistency check and pre-mortem P1s applied)
**Status**: Ready for implementation. **Path A chosen** (ADR-001 Accepted 2026-12-10, owner Tyler): stdio SSH with streamlocal approvals. NOT built under Path A: Story 2.1.1, Story 4.0.1, Task 4.1.3b (bridge) and Epic 4.2 (exec transport, kind `command`). The socat-absent finding does not matter: approvals rely on `direct-streamlocal`, not the bridge.
**ADRs** (`project_plans/remote-command-transport/decisions/`):
- `ADR-001-stdio-ssh-vs-exec-transport-spike-gate.md` - Path A (SSH over `--stdio`) vs Path B (exec per command), gate criteria G1-G6 (tri-state) and the exhaustive outcome table
- `ADR-002-command-remote-security-and-provenance.md` - argv only, flag, provenance, trust wording
- `ADR-003-exec-transport-exit-codes-and-latency.md` - Path B in-band exit codes, persistent shell
- `ADR-004-approval-channel-without-streamlocal.md` - parked socat bridge, degrade path
- `ADR-005-ssh-config-resolution-via-ssh-G.md` - `ssh -G`, `ssh -W`, final-hop pinning
- `ADR-006-transport-seam-and-registry-placement.md` - Isolate via seam, registry in `server/services/remote`

Placeholders only: `<wrapper>`, `<workspace>`. No company hostnames anywhere in this repo.

---

## Step 0.5 - Creative pass: three approaches

| Approach | Strength | Weakness |
|---|---|---|
| 1. Exec-per-command Runner over the wrapper (Path B) | Needs nothing from the wrapper beyond measured stdin/stdout behavior; fits `tmux.CommandRunner` directly | About 5 s per call and exit codes collapse to 1 (both measured); git-heavy session creation is slow; approvals need a bridge |
| 2. Wrapper `--stdio` as a ProcessConn into the native SSH client (Path A) | Keeps pooling, TOFU, `direct-streamlocal` approvals and real exit statuses; same adapter serves stage 2 ProxyCommand | Untested: banner, identity, host-key stability and streamlocal are unknown until the owner starts the workspace |
| 3. Run stapler-squad on the workspace and federate | Already works for the owner | Does not use the remote-session UI from a local instance; out of scope per requirements |

**Chosen**: Approach 2 if the spike passes, Approach 1 as the designed fallback (ADR-001). Approach 3 rejected (requirements, Alternatives).

## Evidence base (what is measured vs not)

| Fact | Status | Source |
|---|---|---|
| `<wrapper> ssh <ws> -- cmd`: stdin streams, 1 MiB binary round-trips, stdout clean, no tty by default (`-t` allocates) | VERIFIED | `research/stack.md` B |
| Exit 0 reliable; any nonzero collapses to 1 (real code only in a stderr line) | VERIFIED | same |
| About 5 s per invocation | VERIFIED (3-4 runs) | same |
| `/usr/local/bin/<wrapper>` is a self-updating script that can block on a download; cached binary does not | VERIFIED | same |
| `<wrapper> ssh --stdio` content, auth identity, host-key stability, streamlocal, SIGTERM/orphan | UNMEASURED (workspace stopped) | Epic 0 |
| `<wrapper> config-ssh` generated block | UNOBSERVED (unsupported in this build) | Story 6.1.6 uses fixtures only |
| `kevinburke/ssh_config` has no `Match`; `ssh -G` works locally (OpenSSH 10.5p1) | VERIFIED | `research/build-vs-buy.md` |

---

## Domain Glossary

| Term | Definition | Notes |
|------|-----------|-------|
| `RemoteKind` | Enum `ssh` (default, empty string) / `stdio` / `command` / `sshconfig` selecting how a remote is reached | String-typed newtype in `session/domain/remotespec`; no `switch` or `case` on a kind outside the registry and tests (converters may copy `rc.Kind`; the registry and the capability table key on it) |
| `CommandArgv` | `[]string` argv prefix for kinds `stdio` and `command`; never a shell string | Newtype with `Validate()`, in dependency-free `session/domain/remotespec` (below `config`) |
| `remotespec` | Stdlib-only package `session/domain/remotespec`: `RemoteKind`, `CommandArgv`, `TargetName`, `SSHConfigAlias`, `Expand`, kind capability table, `ProbeReport`/`ProbeStep` | `config` and `cmdtransport` both import it; it imports nothing from the repo |
| `Placeholder` | Closed set `{name}` and `{target}` expanded into whole argv elements | Unknown tokens rejected at save |
| `TargetName` | Validated workspace identifier (`^[A-Za-z0-9][A-Za-z0-9._@:/-]{0,127}$`, no `..` segment); UI label "Workspace" | Newtype; no leading `-` |
| `ResolvedBinary` | Absolute, verified path of `CommandArgv[0]`, re-checked at exec (`cmdtransport.ResolveBinary`) | Shown in Settings |
| `WrapperProcess` | One local child process started from a `CommandArgv`, in its own process group, with allow-listed env | Owned by `cmdtransport` |
| `ProcessConn` | `net.Conn` over a `WrapperProcess` stdin/stdout; Close kills the group; deadlines via timers. `cmdtransport` exposes only `StartProcessConn`; the SSH handshake and host-key policy live in `sshtransport` | Used by Path A and stage 2 |
| `StreamConn` | `net.Conn` over the `(stdin, stdout, wait)` triple of `tmux.CommandRunner.Start` | The approval bridge adapter (Path A' and B) |
| `StdioDial` | `SSHTarget.Dial` returning a `ProcessConn`; `sshtransport` then runs `ssh.NewClientConn` with the final-hop callback | Path A and stage 2 |
| `Transport` | Bundle `{Runner, Pty, Approval UnixDialer, Liveness LivenessTransport, Probe(ctx) ProbeReport, Drain, Close}`, one cached instance per remote (name + config fingerprint) owning the limiter, shells, bridges | Lives in `server/services/remote` |
| `Factory` / `TransportRegistry` | Per-kind builder (`Validate`, `Build`; capabilities come only from the `remotespec` table) and the registry that caches transports, evicts and drains them, and hands them to every call site; one registration per factory in `server/dependencies.go` | No `switch Kind`; test-pool seam is a registry option |
| `UnixDialer` | Consumer-side port in `session/sshremote`: `DialUnix(ctx, path)` + `Reconnects()` | SSH adapter and bridge adapter |
| `LivenessTransport` | Port the health prober uses: `CommandRunner` + `Reconnects()` (no `Reset`: the SSH adapter evicts a dead client itself) | Replaces `*SSHRunner`+`*SSHClientPool` |
| `ErrKindDisabled` | Typed error when a command-bearing kind is built while `ssh_command_remotes` is off | Maps to `FailedPrecondition` / prober `Disconnected` |
| `InBandExit` | Path B exit status carried as a `__SSQ_RC_<nonce>=N__` final stderr line with a per-call 128-bit nonce | ADR-003 |
| `PersistentShell` | Path B pool (default 3) of long-lived remote `sh`, one call at a time each, serving framed short commands | ADR-003 |
| `AuthenticatedCaller` | A request carrying the local API token (bearer) or a signed-in session (cookie), checked by `requireAuthenticatedCaller(ctx)` regardless of `require_local_auth` | Fences command-bearing kinds (ADR-002 item 6). A token-holding agent session passes: accepted residual |
| `NeedsTrust` | Prober state of a remote whose table row has `RequiresHostKeyTrust` (kind `stdio`, alias remotes) with no known-hosts entry; the wrapper is not spawned until an entry exists | ADR-002 item 6, Task 4.0.4a |
| `remote trust` | CLI `stapler-squad remote trust <name>`: trust-on-first-use for a saved remote that requires host-key trust (`stdio`, alias) without the fenced RPC | Story 4.0.4 |
| `Frame` | Length-prefixed reply `SSQ <nonce> <rc> <nout> <nerr>` followed by stdout then stderr bytes | Binary safe |
| `CommandLimiter` | Per-remote weighted semaphore (default 4; 1 reserved for approvals; separate stream budget) | ctx-aware, metrics |
| `StderrRing` | Bounded (8 KiB) buffer of the last wrapper stderr bytes | Surfaced in errors, never logged as stdout |
| `ApprovalBridge` | Parked `socat` process bridging to the hook's Unix socket (Path B / Path A') | ADR-004 |
| `ProbeReport` | Structured test-connection result: ordered `ProbeStep`s, resolved path, argv preview, stderr tail | Domain type in `remotespec`, returned by `Transport.Probe`, mapped to a proto message |
| `ProbeStep` | Enum: `wrapper_found`, `command_ran`, `stdout_clean`, `exit_roundtrip`, `shell_tools` (`sh` required, `base64`/`mktemp` warn), `base_path`, `tmux_git`, `approvals`; kind `stdio` prepends `ssh_banner`, `ssh_auth`, `host_key` (Story 4.1.1) | Each pass/fail/warn with named cause; the types live in `remotespec` (Task 1.1.1c), the shared capability steps in Story 4.0.2, not in Epic 4.2 |
| `SSHConfigAlias` | A `Host` name from the operator's ssh config, newtype (no leading `-`), membership-checked, always passed after `--` | Stage 2, kind `sshconfig` |
| `ResolvedSSHConfig` | Parsed `ssh -G` result limited to the supported keys, plus `Unsupported []string` | `session/sshconfig` |
| `UnsupportedDirective` | Effective directive that changes connection semantics and is not supported; reported, never ignored | Warning on Test connection |
| `FinalHop` | The destination host whose key TOFU pins, never a jump host | `HostKeyAlias` else `[hostname]:port` |
| `SpikeReport` | Measured outcome of Epic 0 (G1-G6, orphan, latency, concurrency) | Recorded in ADR-001 |
| `PathA` / `PathA'` / `PathB` / `-D` | Gate outcomes: stdio SSH / stdio SSH with bridge approvals / exec transport / either with approvals degraded (owner sign-off) | ADR-001 |

---

## Pattern Decisions

| Component | Pattern Chosen | Source | Alternative Rejected | Reason |
|-----------|---------------|--------|---------------------|--------|
| Transport selection | Registry of Factories with capabilities and per-remote cached transports (Strategy + Factory + Flyweight) | GoF | `switch Kind` in five files; a fresh transport per `Build` | Open-closed rule in CLAUDE.md; shared limiter and shell |
| SSH coupling | Ports and adapters at consumers (`UnixDialer`, `LivenessTransport`) | PoEAA Gateway | Concrete `*SSHClientPool` in relay/prober | Needs two implementations |
| Transport spike | Decision gate with measured criteria | ADR-001 | Build Path B unconditionally | Avoids building around a 5 s/exit-1 limitation that stdio may remove |
| Kind | Explicit sum type `RemoteKind` | type-driven-design | Infer from presence of `command` | A stray field silently flips the trust model |
| `CommandArgv`, `TargetName`, `ResolvedBinary` | Newtypes with validating constructors | type-driven-design | raw `[]string`/`string` | Prevent injection and option confusion |
| Process spawn | Exec/`Start`/ProcessConn: `safeexec.CommandContextPG` with a handle-owned cancel, stdin close then SIGTERM, 5 s grace. PTY: its own `creack/pty` spawn (`Setsid`, no `Setpgid`, master close sends SIGHUP) | `executor/safeexec/safeexec_pg.go` (its doc forbids PG for tty processes) | One kernel for all four modes | Zombies, orphans, SIGTTIN, `norawexec` lint |
| ProcessConn | Adapter (GoF) from process stdio to `net.Conn` | GoF | Third-party dependency | About 80 lines, no maintained library |
| Persistent shell | Request/response framing with nonce | ADR-003 | stdout-encoded exit code | Corrupts `-z` output |
| ssh_config | Delegate to `ssh -G` | ADR-005 | Bespoke or `kevinburke` parser | Silent wrong host/key risk |
| Proxy hops | Delegate to `ssh -W` + ProcessConn | ADR-005 | `sh -c` of ProxyCommand | We would own tokens and quoting |
| Test result | Structured `ProbeReport` | ux.md 4.5 | Single `error_message` string | Per-step causes needed |
| Feature gating | `featureflags.Spec` `ssh_command_remotes` / `ssh_config_remotes`, config-file only (non-UI-mutable) + `ErrKindDisabled` + `token or session` fence (token-holding agent is an accepted residual) | `flagsvc/feature_flag_specs.go`, ADR-002 | UI-toggled flag; `acknowledge_trust` as control | Rollback keeps saved remotes visible; an unauthenticated listener cannot enable or create |
| Approvals without streamlocal | Parked socat bridge over `Start`, degrade path | ADR-004 | HTTP callback | Different trust path |
| Settings form | Kind-gated subcomponents | Refactoring (Extract Component) | One growing form | `AddRemoteForm` assumes key + TOFU |

---

## Tech Debt Disposition

| Area | Existing Issue | Disposition | Justification |
|------|----------------|--------------|----------------|
| `session/proccontract/execution_target.go` | Concrete `*sshtransport.SSHRunner` field (:100,:109) | Isolate via seam (Task 2.1.2a) | `tmux.CommandRunner` already exists; removes a layering import |
| `session/pane/io.go:63` | Type assertion to `*SSHRunner` | Isolate via seam (2.1.2b) | PTY port exists |
| `session/sshremote/health_prober.go`, `approval_relay.go` | Hold `*SSHRunner` / `*SSHClientPool` | Isolate via seam (2.1.3) | Rewriting the pool gains no consumer |
| `server/services/remote/remote_service.go`, `sessioncreate/remote.go`, `server/server.go:874` | Construct SSH types directly | Isolate via seam: registry (2.1.4) | Avoid per-kind branches |
| `sshtransport` `shellQuote`/`buildRemoteCommand` unexported | Needed by a second transport | Refactor-first (2.1.1a) | Small move to `session/tmux`, no duplication |
| `SSHPtyFactory` reads unexported runner fields | Cannot be reimplemented outside package | Extend as-is | Stays in `sshtransport`; consumers use the port |
| `CreateRemote` host-key gate (`remote_service.go:314`) | Assumes TOFU | Isolate via seam (3.1.1c) | Ask `remotespec.Capabilities(kind).RequiresHostKeyTrust` through the registry; no kind branch in the service |
| `server/dependencies.go` (1080 lines, composition root) | Hotspot | Extend as-is | Registry registration is a single append per factory |
| `remote_service.go` (667 lines, revive limit 1000 at last line) | Already mixes TOFU, test-connection, prober construction | Extend only by call-site edits | New code goes in `registry.go`, `factory_*.go`, `auth_fence.go`, `probe_rpc.go`, `sshconfig_rpc.go`; whole-package `gocognit,gocyclo` run per `leaf-packages.md` |
| `AddRemoteForm.tsx` | Test = save, identity lock, keypair copy are direct-only | Refactor-first (5.1.1a) | Extract kind-gated fields before adding a kind |

---

## Migration Plan

Additive only. `config.RemoteConfig` gains `kind`, `command`, `target`, `alias` and `env_passthrough` (names only), all `omitempty`; `kind` is immutable after creation (`UpdateRemote` rejects a change with `InvalidArgument`). The ssh config path is **not** a per-remote field: it is one global setting (top-level `config.json` key `ssh_config_path` or env `STAPLER_SQUAD_SSH_CONFIG`, default none) and appears on no proto message (ADR-005 item 2); `remote.proto` `RemoteConfigProto` gains `kind`, `command`, `target`, `alias`, `env_passthrough`, `resolved_binary`, `command_redacted`, a `capabilities` message and `acknowledge_trust` (on the Create/Update requests, UX only), at the next free numbers (verify at edit time; `has_identity = 6` is the last today, so 7 onward); no field carries the auth state, the Settings form reads `GET /auth/status` for that (Story 5.1.1). `DraftRemoteTarget` gains **no** new fields (no command, alias, target or env), so command-bearing kinds can be tested only after save. Existing `config.json` and clients behave as today (`kind` empty = `ssh`). No ent schema change, no `ConfigVersion` bump, no backfill. Run `make proto-gen` and `make registry-generate`; do not commit generated proto output.
- **Reversibility**: fields are ignorable; removing them leaves unknown JSON keys that older binaries drop.
- **Rollback**: flag `ssh_command_remotes` off (config file); saved remotes stay listed and are refused at connect.

## Observability Plan

- **Logs**: structured, tagged `remote` and `kind`: connect (first successful probe), command start/exit with exit code and duration, probe failure with the step enum, startup WARN listing command remotes (name + resolved path). Never stdout, never argv values, never env.
- **Metrics**: `cmdtransport.process_starts{kind,remote,result}`, `cmdtransport.limiter_in_use`, `cmdtransport.limiter_waits`, `cmdtransport.limiter_timeouts`, `cmdtransport.persistent_shell_restarts` (Path B), `sshconfig.resolve_duration` (spawns >100 ms), `remote.probe{kind,step,result}`.
- **Alerts**: no new alerts (operator tooling); health state surfaces in the existing per-remote status indicator.

## Risk Control

- **Feature flag**: `ssh_command_remotes`, default off, set in the config file only (Spec non-mutable; `UpdateFeatureFlag` returns `PermissionDenied`). Gates kinds `stdio` and `command` (create, test, connect). Stage 2 `sshconfig` gets `ssh_config_remotes` with the same rules (Task 1.2.1b). Independently of the flags, command-bearing and alias kinds require the local API token or a signed-in session (Story 1.2.3), so the default config denies unauthenticated callers. Residual, accepted by the owner: an agent session that holds the token passes the fence (it can already edit `config.json`). Using the UI to add a command remote needs `require_local_auth` on or the `:8444` listener; a hand-edited `stdio` remote is trusted with `stapler-squad remote trust <name>` (Story 4.0.4).
- **Rollback**: flag off; saved remotes stay in config and show "Disabled" with a reason; `ErrKindDisabled` at connect. Revert PR otherwise.
- **Staged rollout**: owner only. Flag stays off in defaults until the owner's real end-to-end run (Story 7.1.3) passes; flipping the default is a separate owner-approved PR.

## Stage ordering (owner-visible)

| Stage | Delivered by | Owner-visible behavior |
|---|---|---|
| Measurement gate | Phase 0 | Owner starts the workspace and runs one script; no product change |
| Stage 1: wrapper command support | Phases 1-5 | Settings option "Command"/"SSH via command" works end to end |
| Stage 2: ssh_config alias resolution | Phase 6 | Alias by name; `work config-ssh` output (fixture-verified) |

The owner decision "do both stages, in this order" is kept. Epic 0 changes only how stage 1 is built. Under Path A the stdio dial adapter (Epic 3.2) is built during stage 1 and reused by stage 2; the resolver, alias UI and final-hop trust still ship in stage 2.

## Unresolved Questions

- [x] RESOLVED 2026-12-10: spike run, ADR-001 Accepted as Path A (G1-G3, G4a pass; G5 no_path; socat absent; orphan survives)
- [ ] Trust-model wording: long or short variant (ADR-002) - blocks Story 5.1.2 - owner: Tyler
- [x] RESOLVED (owner decision, recorded in the round 2 repair): command-bearing and alias kinds are gated by "token or session, state limits": the local API token or a signed-in session is required regardless of `require_local_auth`; a token-holding agent session is an accepted residual; flags are config-file only; `acknowledge_trust` is UX only (ADR-002 items 6-8). A CLI `remote trust` command covers hand-edited `stdio` remotes (Story 4.0.4).
- [ ] If no owner measurement exists at the end of Phase 2, proceed with Path B-D? (ADR-001 default; the agent asks, never self-selects) - blocks Phase 3.2 onward - owner: Tyler
- [ ] Should "Save without testing" exist (recommended yes, a stopped workspace is routine) - blocks Task 5.1.3a - owner: Tyler
- [x] RESOLVED BY DEFAULT (pre-mortem P1-1; owner may object, non-blocking): the how-to and the form example use the wrapper's no-autostart flag so a probe never wakes a stopped workspace; wake-on-connect is documented as an opt-in with a longer first-connect timeout. Prober cost control (Story 4.0.3) bounds spawns regardless.
- [ ] Path B session-create latency budget: 60 s wall time, measured at the Story 4.2.7 checkpoint; the persistent-shell pool (Story 4.2.2) is built only if exec-per-command misses it - INFERRED threshold - owner: Tyler may tune at the checkpoint
- [x] RESOLVED: stable across back-to-back connections (G4a pass); across a restart unmeasured, and the re-trust flow is unconditional anyway
- [x] RESOLVED: `socat` absent, `timeout`, `sh`, `base64`, `mktemp` present; streamlocal supported, so no bridge is needed under Path A
- [ ] Placeholder set: plan fixes `{name}` and `{target}` (UI label "Workspace" maps to `target`); `{user}` dropped because no command kind has a user field. Owner may object - non-blocking
- [ ] Whether `ssh` absent on PATH is acceptable for stage 2 (clear error vs `kevinburke` fallback) - non-blocking

## Dependency Visualization

```
Phase 0: Epic 0.1 spike (harness -> OWNER RUN [blocker] -> gate ADR-001)
Phase 1: Epic 1.1 kernel (remotespec types, argv, process, ProcessConn, wiring)   <- parallel with Phase 0
         Epic 1.2 flags (config-only) + provenance guards + authenticated-caller fence
Phase 2: Epic 2.1 seam, ALL paths: 2.1.0 characterization tests FIRST -> 2.1.2, 2.1.3, 2.1.4 as three separate pure-refactor PRs
         (authored in parallel, merged in order) -> 2.1.5 direct-remote smoke run [EXIT GATE before Phase 3]   <- parallel with Phases 0-1
         Story 2.1.1 (shell helper move) only for Path B and A'
                         |
         [GATE: Path A / A' / A-D / B / B-D]  (no result => agent stops after Phase 2 and asks, ADR-001)
                         |
Phase 3: Epic 3.1 config/proto/validation (needs 1.1, 1.2.3, 2.1.4) ; Epic 3.2 SSHTarget.Dial + handshake in sshtransport
          (3.2.1 has no dependency on Phase 2 and may start early under Path A)
                         |
Phase 4:  Epic 4.0: 4.0.2 shared probe steps + 4.0.3 prober cost control (all paths); 4.0.1 limiter + StreamConn (B, A')
          +-- Epic 4.1 Path A integration (A, A', A-D)
          +-- Epic 4.2 Path B: SLICE 4.2.1 + 4.2.4 + 4.2.6 -> 4.2.7 owner checkpoint (budget 60 s) -> 4.2.2 pool ONLY if over budget -> 4.2.5, 4.2.3
                         |
Phase 5: Epic 5.1 Settings UI (5.1.1 needs only 3.1; the Test-connection stories need the 4.x probes) --> Epic 5.2 docs
                         |
Phase 6: Epic 6.1 stage 2 (resolver -> alias wiring -> final-hop TOFU -> RPC -> UI -> fixtures)
                         |
Phase 7: Epic 7.1 observability, hermetic e2e, OWNER REAL RUN [blocker], rollout
```

## Requirement IDs (used in Validates lines and the matrix)

R1 session on `<wrapper>` workspace end to end; R2 one field set + one Test click; R3 alias by name with host-key check; R4 no regression for direct remotes; R5 Run/RunStdout/Start/PTY/probe; R6 approval relay decision; R7 bounded concurrency; R8 trust explicit, prefix operator-supplied only; R9 no company names; R10 wrapper behavior measured; R11 stdout clean, stderr separate; R12 exit codes, cancellation, orphans; R13 connection reuse/latency; R14 final-hop pinning; R15 placeholder injection; R16 observability; R17 flag and rollback; R18 PTY semantics; R19 stage order visible; R20 Settings UI and docs.

---

## Phase 0: Spike and decision gate

### Epic 0.1: Measure `--stdio`, decide Path A or B
**Goal**: Replace the unmeasured `--stdio` assumptions with evidence and pick the transport.

#### Story 0.1.1: Spike harness
**As the** owner, **I want** one script that measures the wrapper, **so that** the gate is decided by data.
**Acceptance Criteria**:
- The harness reports G1-G6, host-key stability, exit-status round trip, SIGTERM/orphan result and latency without printing secrets.
  - *Given* `<wrapper> ssh --stdio <workspace>` as argv and a running workspace, *When* the owner runs `go run project_plans/remote-command-transport/spike/stdio_probe.go -- <argv>`, *Then* it prints JSON where every gate is tri-state (`pass|fail|unmeasured`, ADR-001): `g1_banner` with `time_to_banner`, `g2_auth_method`, `g3_exit_status`, `g4a_hostkey_same`, `g4b_hostkey_same_after_restart`, `g5_streamlocal=accepted|no_path|refused|unmeasured` classified by the SSH channel-open reason code, `g6_socat`, `g6_timeout`, `g6_sh`, `g6_base64`, `g6_mktemp`, `orphan=survives|dies|unmeasured`.
- The harness never prints key fingerprints or the banner text beyond the `SSH-2.0-` prefix check.
  - *Given* a fake stdio server in a unit test, *When* the harness runs, *Then* output contains no fingerprint substring.
**Files**: `project_plans/remote-command-transport/spike/stdio_probe.go` (`//go:build ignore`), `project_plans/remote-command-transport/spike/README-run.txt`

##### Task 0.1.1a: Harness (M)
- Warm-up run first (spawn, wait up to 60 s for banner or exit, discard), then the measured run with a 30 s banner timeout; a silent live process is `unmeasured`, not fail. Keep the harness out of `make ready` (`//go:build ignore`, under `project_plans/`); spawn argv; `ssh.NewClientConn` over the stdio; `none` auth to list methods; try agent key and `-i`; run `exit 7`; open `direct-streamlocal` to `/tmp/ssq-probe.sock`; repeat connect twice for G4; time N=4 and N=16 parallel `true` through the exec form.
- Files: `spike/stdio_probe.go`. Tests: the harness is `//go:build ignore`, so its handshake and exit-status logic is verified by the Task 1.1.3a ProcessConn test against an in-process `x/crypto/ssh` server (deterministic, `t.Parallel`); the harness itself is exercised by the owner run. Validates: R10, R13.
##### Task 0.1.1b: Owner runbook (XS)
- Steps: start workspace (wait until it is up; note any autostart), run harness for stdio and exec forms, run the SIGTERM test using `ps -eo args | grep -c '^sleep <marker>'` (not `pgrep -f`, which self-matches), record output. Files: `spike/README-run.txt`. Validates: R10, R12.

#### Story 0.1.2: Owner run and record
**As the** owner, **I want** to run the spike once, **so that** results land in the repo.
**Acceptance Criteria**:
- Results recorded with each gate marked pass/fail/unmeasured.
  - *Given* a harness JSON from a running workspace, *When* Task 0.1.2b runs, *Then* `ADR-001` contains a filled result table with G1-G6 each `pass|fail|unmeasured` and orphan result `survives|dies|unmeasured`; an `unmeasured` G1-G3 is rerun once, then needs owner sign-off to count as fail.
**Files**: `project_plans/remote-command-transport/decisions/ADR-001-stdio-ssh-vs-exec-transport-spike-gate.md`, `project_plans/remote-command-transport/research/stack.md`

##### Task 0.1.2a: Owner executes (blocker, XS agent cost)
- Wall-clock blocker: the owner starts the workspace and runs the harness; an agent only parses the output. Validates: R10.
##### Task 0.1.2b: Record results (XS)
- Add a "Spike results" table to ADR-001 and update `research/stack.md` open items 1-3. No fingerprints or workspace names. Validates: R9, R10.

#### Story 0.1.3: Gate decision
**As a** maintainer, **I want** a recorded Path decision, **so that** Phases 2-4 build one branch.
**Acceptance Criteria**:
- ADR-001 status becomes Accepted with the chosen path, applying its three steps (transport, approvals, modifiers) in order.
  - *Given* G1-G3 pass, G4a pass and G5 `refused` and G6 socat and timeout present, *When* the gate is applied, *Then* the ADR says `Path A'` and Story 2.1.1 (shell helper move), Epic 4.0 and Task 4.1.3b are added; Epic 2.1's other stories were already built. *Given* the same with socat or timeout absent or `unmeasured`, *Then* `Path A-D` with owner sign-off.
  - *Given* G1-G4a pass and G5 `unmeasured` (RESOURCE_SHORTAGE or a dropped connection), *When* the gate is applied, *Then* it is treated exactly like `refused`: `Path A'` with socat and timeout present, `Path A-D` otherwise (ADR-001 step 2a); a later G5 `accepted` upgrades A'/A-D to A without redoing the gate.
  - *Given* G1 fails (process exited or non-SSH bytes first), *When* the gate is applied, *Then* the ADR says `Path B` and Epic 4.1 is marked not executed.
  - *Given* G1-G3 pass and G4a fails (host key differs between back-to-back connections), *Then* `Path B`; *Given* G4a passes and G4b fails, *Then* `Path A` and nothing extra: re-trust is unconditional in Story 4.0.4.
  - *Given* G1-G3 pass and G4a is still `unmeasured` after one rerun, *Then* the agent stops and asks the owner, recommending Path B.
  - *Given* Path B is selected and G6 socat or timeout is absent or `unmeasured`, *Then* `Path B-D` with owner sign-off; *Given* G6 socat and timeout both present, *Then* `Path B`.
  - *Given* no result or G1-G3 still `unmeasured`, *When* Phase 2 completes, *Then* the agent stops and asks the owner, recommending Path B-D; it never selects a path silently.
  - *Given* orphan `survives` or `unmeasured` (a modifier, applied after the path is chosen; `unmeasured` is treated as `survives`), *Then* bridge and Path B remote commands run under `timeout`.
**Files**: `project_plans/remote-command-transport/decisions/ADR-001-stdio-ssh-vs-exec-transport-spike-gate.md`

##### Task 0.1.3a: Apply the gate and get owner approval (S)
- Apply the table; update the Effort section's selected-path total. Validates: R19.

---

## Phase 1: Path-independent foundation (starts immediately, parallel with Phase 0)

### Epic 1.1: `session/cmdtransport` kernel
**Goal**: A dependency-free value-type package plus a leaf that safely starts operator-supplied wrapper processes; used by Path A, stage 2 and (with Epic 4.0) Path B and the bridge.

#### Story 1.1.1: Argv and placeholder grammar
**As the** operator, **I want** my argv validated, **so that** a workspace name cannot inject options.
**Acceptance Criteria**:
- Placeholders expand only as whole elements from the closed set.
  - *Given* `CommandArgv{"/opt/<wrapper>","ssh","{target}","--"}` and `TargetName("dev-1")`, *When* `Expand` runs, *Then* it returns `["/opt/<wrapper>","ssh","dev-1","--"]`.
- Values that could become options or contain separators are rejected.
  - *Given* `TargetName("-oProxyCommand=x")`, *When* `NewTargetName` runs, *Then* it returns an error naming the leading `-`; likewise for `"a b"`, `"a\nb"` and a NUL byte.
- Unknown tokens and unbalanced braces are rejected at save.
  - *Given* `{foo}` or `{target`, *When* `Validate` runs, *Then* error `unknown placeholder {foo}` / `unbalanced brace`.
- Kind `command` requires a literal `--` element; kind `stdio` does not.
  - *Given* `["/opt/<wrapper>","ssh","{target}"]` for kind `command`, *When* `Validate` runs, *Then* error `missing "--" before remote command`.
  - *Given* `["/opt/<wrapper>","ssh","--stdio","{target}"]` for kind `stdio`, *When* `Validate` runs, *Then* it passes (no `--` rule); a stdio argv that also contains `--` is accepted.
- A path-traversal-shaped target is rejected.
  - *Given* `TargetName("a/../b")`, *When* `NewTargetName` runs, *Then* error naming the `..` segment; `"owner/ws"` is accepted.
- An alias cannot be an option.
  - *Given* `SSHConfigAlias("-oProxyCommand=x")`, *When* `NewSSHConfigAlias` runs, *Then* error naming the leading `-`.
- The kind table is data, not a switch.
  - *Given* every `RemoteKind`, *When* `remotespec.Capabilities(kind)` is read, *Then* it returns allowed fields, `RequiresHostKeyTrust`, `CommandBearing`, `SpawnsProcess` (the prober spawns a local wrapper or `ssh` for it; drives Story 4.0.3; per kind for `stdio` and `command`, `per-remote` for `sshconfig`, where it is true only for an alias that resolves to a proxy command, and false for `ssh`), `SupportsDraftTest`, the flag name and `PathConditional`; this table is the only source of capabilities (the Factory has none); `config` imports `remotespec` and never `cmdtransport`.
**Files**: `session/domain/remotespec/{kind,argv,alias,capabilities,probe}.go` and tests (stdlib only); `session/cmdtransport/resolve.go`, `session/cmdtransport/resolve_test.go`

##### Task 1.1.1a: argv.go (S)
- In `remotespec`: `CommandArgv`, `TargetName`, `SSHConfigAlias`, `Expand`, `Validate(kind)`; table tests with `t.Parallel()`. Validates: R15, R8.
##### Task 1.1.1c: Kind capability table and `ProbeReport` types (S)
- Data table keyed by kind (field shape, capabilities, flag name; rows for `stdio`, `command` and `sshconfig` marked `PathConditional`) and the `ProbeReport`/`ProbeStep` domain types (all steps, including `shell_tools` and the `stdio` leading steps; these are the shared types, nothing probe-typed is defined in Epic 4.2). The registry test lives in Story 2.1.4 and asserts registered kinds are a subset of the table keys. Validates: R2, R8.
##### Task 1.1.1b: resolve.go (S)
- In `cmdtransport` (stays process-dependent): `ResolveBinary(argv0)` -> absolute path; checks regular file, executable, not group/other-writable; injectable `fs` interface for tests (no real PATH mutation). Env allow-list builder `AllowedEnv(passthroughNames)` (`PATH`, `HOME`, `USER`, `LANG` plus operator-named `env_passthrough` names read from the process env; `TERM` only via an explicit PTY option).
- Tests: bare name resolves via injected lookup; world-writable file rejected; relative result (`ErrDot`) rejected. Validates: R8.

#### Story 1.1.2: Process kernel
**As a** maintainer, **I want** one safe way to start and reap wrappers, **so that** nothing leaks.
**Acceptance Criteria**:
- Cancel kills the process group and `Wait` returns.
  - *Given* a helper-process wrapper that spawns a grandchild holding stdout open, *When* ctx is cancelled, *Then* both exit within `WaitDelay` and `goleak` reports no goroutines.
- Spawn modes follow ADR-003 item 6: exec/`Start`/ProcessConn use `safeexec.CommandContextPG` with a handle-owned cancel (stdin closed first, then SIGTERM, 5 s grace accepted); PTY spawns use their own `creack/pty` start with no `Setpgid`.
  - *Given* a `Start` handle and no ctx cancel, *When* `Close` runs, *Then* stdin closes, the group gets SIGTERM and is gone within the grace.
- Stderr is drained into an 8 KiB ring.
  - *Given* a child that writes 200 KiB to stderr then `exit 1`, *When* it runs, *Then* it does not block and the ring holds the last 8192 bytes.
- Exactly one `Wait` per started child even if the caller never calls `wait()`.
  - *Given* `Start` then ctx cancel with no caller wait, *When* the test counts children, *Then* zero zombies.
**Files**: `session/cmdtransport/process.go`, `session/cmdtransport/stderrring.go`, `session/cmdtransport/testmain_test.go`, `session/cmdtransport/helper_process_test.go`

##### Task 1.1.2a: process.go (M)
- `Start(ctx, argv, opts)` using `safeexec` (PG variant) with `Setpgid`, `WaitDelay`, neutral `Dir`, allow-listed env; reaper goroutine with `sync.Once` result; streaming mode is cancelled by the handle's own cancel (not the caller ctx; mirrors `SSHRunner.Start`, `ssh_runner.go:465`). The limiter is not built here: it moves to Story 4.0.1 because only Path B, A' and the bridge use it (Path A and stage 2 are bounded by the SSH pool). Validates: R12, R8.
##### Task 1.1.2c: goleak testmain and helper-process fake wrapper (S)
- Helper-process pattern (`os.Args[0]` re-exec with explicit `cmd.Env`, no `t.Setenv`) that can emulate: lossy exit (nonzero -> 1 + stderr line), stderr noise, orphaned grandchild, stdout banner. Validates: R10, R11, R12.

#### Story 1.1.3: ProcessConn
**As a** maintainer, **I want** process stdio as a `net.Conn`, **so that** the native client can dial through it.
**Acceptance Criteria**:
- Read/Write round-trips and Close kills the group.
  - *Given* a helper process echoing stdin, *When* `Write("abc")` then `Read`, *Then* it returns `abc`; *When* `Close`, *Then* the process is gone and a further `Read` returns `io.EOF`/closed error.
- Deadlines work via timers.
  - *Given* a helper that never writes and `SetReadDeadline(now+50ms)` on a fake clock, *When* the clock advances 50 ms, *Then* `Read` returns a timeout `net.Error` with `Timeout()==true`.
- A real `ssh.NewClientConn` handshake completes over it.
  - *Given* an in-process `x/crypto/ssh` server piped through a helper that relays stdio, *When* `NewClientConn` runs, *Then* it completes and `exec "exit 7"` reports status 7.
- Only the process-to-`net.Conn` adapter lives here; the handshake, its timeout and the host-key callback live in `sshtransport` (Story 3.2.2).
**Files**: `session/cmdtransport/conn.go` (`StartProcessConn`), `session/cmdtransport/conn_test.go` (the in-process `x/crypto/ssh` server is test-only)

##### Task 1.1.3a: conn.go (S)
- Validates: R13, R12, R10.

#### Story 1.1.4: Leaf wiring
**As a** maintainer, **I want** lint and build wiring, **so that** CI stays green.
**Acceptance Criteria**:
- depguard, boundaries, budget and Bazel are in place.
  - *Given* the new package, *When* `golangci-lint run --enable-only=depguard ./session/...` runs, *Then* no findings; *When* `go run ./tools/bzl/scoping budget --base origin/main` runs, *Then* it prints nothing; *When* `make gazelle` runs, *Then* no diff.
**Files**: `.golangci.yml` (`isolate_cmdtransport`: allow `$gostd`, `creack/pty`, `log$`, `session/tmux$`, `session/domain/remotespec$`, `executor/safeexec$`, and for tests `golang.org/x/crypto/ssh` and `go.uber.org/goleak`; the `config` row for `session/domain/remotespec`; confirm `executor/safeexec` is allowed for `session/*` leaves, only `session/goalrunner` imports it today), `tools/bzl/scoping/boundaries.txt` (rows for `cmdtransport` and `remotespec`), `tools/bzl/scoping/budget.txt`, `session/cmdtransport/BUILD.bazel` (generated), scandata `go_sources` lists

##### Task 1.1.4a: Wiring (S)
- Follow `.claude/rules/leaf-packages.md` standards 4-6; add the runner shape to `tools/lint/norawgitcli/analyzer.go` once the Runner exists (Task 4.2.1a). Budget row from `budget --init`, never hand-picked. Validates: R4.

### Epic 1.2: Flag and provenance
**Goal**: Gate and fence command remotes before any command can be stored: flags that an unauthenticated caller cannot flip, and an authenticated-caller check that is deny by default.

#### Story 1.2.1: Feature flags
**As the** owner, **I want** `ssh_command_remotes` and `ssh_config_remotes` off by default, **so that** nothing executes until I enable them in my config file.
**Acceptance Criteria**:
- Flags registered, default false.
  - *Given* a fresh config, *When* `FeatureFlags` is read, *Then* `ssh_command_remotes == false` and `ssh_config_remotes == false` (golden test updated).
- `ErrKindDisabled` exists; the registry-level assertion (a saved `Kind="command"` or `sshconfig` remote with its flag off returns `ErrKindDisabled` and `ListRemotes` still lists it) is an acceptance criterion of Story 2.1.4, where the registry is built, not here.
**Files**: `server/services/flagsvc/feature_flag_specs.go`, `server/services/flagsvc/testdata/*`, `server/services/remote/errors.go`

##### Task 1.2.1a: `ssh_command_remotes` Spec and `ErrKindDisabled` (S)
- Validates: R17.
##### Task 1.2.1b: `ssh_config_remotes` Spec, golden, error mapping for kind `sshconfig` (S)
- Validates: R17, R3.

#### Story 1.2.2: Provenance guards
**As a** security reviewer, **I want** a test that no request path can carry a command, **so that** the rule cannot regress.
**Acceptance Criteria**:
- Descriptor reflection finds no `command`/`proxy_command`/`argv`/`alias`/`ssh_config_path`/`config_path`/`identity_file`/`env_passthrough` field in forbidden messages.
  - *Given* the proto descriptors, *When* the test walks `CreateSessionRequest`, `RemoteTarget`, federation session specs, webhook and backlog messages, *Then* none has such a field.
- `DraftRemoteTarget` has no such fields at all.
  - *Given* the proto descriptor of `DraftRemoteTarget`, *When* walked, *Then* it has no `command`, `target`, `alias`, `env_passthrough` field; *Given* a draft for a command-bearing kind, *When* `TestRemoteConnection` runs, *Then* `InvalidArgument` "command remotes are tested after saving".
- The walk also covers alias fields and the saved-remote message.
  - *Given* the descriptors, *When* the test walks `RemoteConfigProto`, *Then* `command`, `alias` appear only on saved-remote messages, never on session, federation, webhook, backlog or MCP messages, and `ssh_config_path` appears on **no** proto message (it is a global config/env setting, ADR-005 item 2).
- No MCP tool calls `CreateRemote`.
  - *Given* the MCP tool registry, *When* the test lists tools, *Then* no tool name or handler references remote creation.
**Files**: `server/services/remote/provenance_test.go`, `server/services/remote/remote_service.go`

##### Task 1.2.2a: Reflection and MCP guard test (S)
- Validates: R8.

#### Story 1.2.3: Authenticated-caller fence and non-UI-mutable flags
**As a** security reviewer, **I want** command-bearing kinds denied to unauthenticated callers by default, **so that** a prompt-injected agent or second local user cannot store a command that reruns on every probe.
**Acceptance Criteria**:
- Deny by default, independent of `require_local_auth`.
  - *Given* the default config (`require_local_auth` off) and a request with no API token or session, *When* `requireAuthenticatedCaller(ctx)` runs, *Then* it returns `Unauthenticated`; *Given* a valid API token or signed-in session, *Then* it passes. If the context carries no verified identity the check fails closed.
- The accepted residual is named and tested, not hidden.
  - *Given* a request carrying the local API token as a bearer header (what every agent session's MCP config holds, `session/launch/mcp.go:143-175`), *When* the fence runs, *Then* it passes, in a test named `TestAuthFence_should_AcceptBearerToken_When_CallerHoldsLocalToken_AcceptedResidual` whose comment states that a token-holding agent session is accepted because it can already edit `config.json`; the fence stops callers with no credential, not a prompt-injected agent that holds the token (ADR-002 item 6).
- The flags cannot be flipped through the listener.
  - *Given* any caller, *When* `UpdateFeatureFlag` targets `ssh_command_remotes` or `ssh_config_remotes`, *Then* `PermissionDenied`; the value changes only through the config file (`config.FeatureFlags` has no environment source and none is built).
- `acknowledge_trust` is never authorization.
  - *Given* an unauthenticated request with `acknowledge_trust=true`, *When* the fence runs, *Then* it is still refused.
**Files**: `server/services/remote/auth_fence.go`, `server/services/remote/auth_fence_test.go`, `server/services/featureflags/registry.go` (`Spec` gains the non-mutable attribute), `server/services/flagsvc/feature_flag_specs.go`, `server/services/flagsvc/feature_flag_mutation.go` (the refusal site; `session_service_events.go` only delegates), tests
##### Task 1.2.3a: `requireAuthenticatedCaller` (M)
- Reads `middleware.AuthCredentialKind(ctx)` (`bearer`, `cookie`, or empty = refuse); includes the bearer-case test above. Test seam: `credentialKindKey` is unexported (`server/middleware/auth.go:99`), so tests in `server/services/remote` drive the helper through `middleware.Auth(stubValidator)` wrapped around a test handler that calls it, with a bearer header, a cookie and no credential; no exported test-only constructor is added. First locate the existing auth middleware's verified-identity context value (token mode and trusted-proxy sign-in, `docs/how-to/sign-in-through-a-trusted-proxy.md`); do not invent a parallel mechanism. Wiring into the RPCs happens in Story 3.1.1; this story delivers the helper and its tests. Validates: R8.
##### Task 1.2.3b: Non-mutable flag Specs and `UpdateFeatureFlag` refusal (S)
- Validates: R8, R17.

---

## Phase 2: Seam and registry (Isolate via seam; built under every path, only Story 2.1.1 is Path B / A' only)

### Epic 2.1: No-behavior-change seam commits
**Goal**: Close the four concrete-type leaks so a second transport is a new file plus one registration (ADR-006) without regressing direct remotes (pre-mortem P1-2). Stories 2.1.2-2.1.4 are path-independent: kind `stdio`, `command` and `sshconfig` all build through the registry; none depends on the gate, so they run in parallel with Phases 0-1.
**Order and landing**: 2.1.0 (characterization tests, merged first and green on unmodified code) -> 2.1.2, 2.1.3 and 2.1.4 as **three separate PRs**, each a pure refactor that adds no kind and changes no assertion (authored in parallel, merged one at a time in that order) -> 2.1.5 (direct-remote smoke run), the **exit gate**: Phase 3 does not start until it is recorded.

#### Story 2.1.0: Characterization tests before the refactor
**As a** maintainer, **I want** the behaviors the refactor moves pinned by tests first, **so that** "assertions unchanged" proves more than the old coverage.
**Acceptance Criteria**:
- Pool and eviction behavior today is pinned.
  - *Given* the current `SSHClientPool` and the existing remote service on unmodified code, *When* a remote's target fingerprint changes (host, port, user or identity) and when the remote is deleted, *Then* a test asserts the observable behavior (the stale client is replaced or closed, a new dial uses the new target); *Given* a killed client, *Then* a test asserts redial and that `Reconnects()` fires exactly once.
- Relay wake-up is pinned.
  - *Given* the approval relay with a reconnect signal, *When* one reconnect is emitted, *Then* a test asserts its poll loop wakes once.
- The real-sshd session-create path is pinned.
  - *Given* the repo's test sshd (`tests/e2e/sshd/main.go`) as a direct remote, *When* `sessioncreate` creates a remote session, *Then* worktree, tmux session and an approval round trip succeed; this test is the same one Story 7.1.2 later extends for the wrapper path.
**Files**: `session/sshtransport/*_characterization_test.go`, `session/sshremote/*_characterization_test.go`, `server/services/sessioncreate/remote_direct_characterization_test.go`
##### Task 2.1.0a: Pool, eviction, redial and relay wake-up characterization (M)
- All new tests pass on unmodified code (run before any 2.1.x change); `t.Parallel()`, fake clocks. Validates: R4.
##### Task 2.1.0b: Real-sshd sessioncreate characterization (M)
- Validates: R4, R6.
#### Story 2.1.1: Shell helpers move (Path B and A' only) - NOT BUILT, Path A chosen
**Acceptance Criteria**:
- Quoting is byte-identical after the move.
  - *Given* `buildRemoteCommand("/w", "git", "log", "a b")`, *When* called from `session/tmux`, *Then* it returns exactly the string `sshtransport` returned before (golden captured pre-move).
**Files**: `session/tmux/remote_command.go`, `session/sshtransport/ssh_runner.go`, tests
##### Task 2.1.1a: Move `shellQuote`/`buildRemoteCommand` (S)
- Validates: R4, R15.

#### Story 2.1.2: Target and PTY seam (PR 1 of 3)
**Acceptance Criteria**:
- `RemoteExecutionTarget` holds interfaces.
  - *Given* a `RemoteExecutionTarget` built with a fake `tmux.CommandRunner` and fake `RemotePtyFactory`, *When* `pane.GetPTYSession` runs, *Then* it uses `PtyFactory()` and never type-asserts `*SSHRunner`.
- `proccontract` no longer imports `sshtransport`.
  - *Given* `go list -deps ./session/proccontract`, *When* grepped, *Then* no `sshtransport` (depguard row updated).
**Files**: `session/proccontract/execution_target.go`, `session/pane/io.go`, `.golangci.yml`, tests
##### Task 2.1.2a: Target field types and callers (M)
- `NewRemoteExecutionTarget(target, runner)` changes type; call sites are updated mechanically. Validates: R4, R5.
##### Task 2.1.2b: `pane/io.go` uses `PtyFactory()` (M)
- Includes the `isolate_pane` and `proccontract` depguard row edits. Validates: R18.

#### Story 2.1.3: sshremote ports (PR 2 of 3)
**Acceptance Criteria**:
- Relay and prober consume ports; SSH behavior unchanged.
  - *Given* existing `approval_relay_test.go` and `health_prober_test.go`, *When* run after the change with the SSH adapters, *Then* their assertions pass unchanged; constructor call sites (`NewRemoteApprovalRelay(pool, ...)` at about 9 sites, the prober constructors) are updated mechanically (Task 2.1.3c), the count taken by grep at edit time.
- The prober port has no `Reset`.
  - *Given* a dead SSH client, *When* the prober ticks, *Then* the SSH adapter evicts and redials itself (the logic formerly at `health_prober.go:278-289`) and `Reconnects()` fires; a fake `LivenessTransport` with only `CommandRunner` and `Reconnects()` satisfies the prober.
- Reconnect channel is `struct{}`.
  - *Given* a fake `UnixDialer` emitting one reconnect, *When* the relay is running, *Then* its poll loop wakes once (no `*ssh.Client` in the relay package API).
**Files**: `session/sshremote/ports.go`, `session/sshremote/approval_relay.go`, `session/sshremote/health_prober.go`, `session/sshtransport/ssh_adapter.go`, `.golangci.yml` (`isolate_sshremote`: no unused entries, `sshtransport` stays only for the `ErrUnknownHostKey` alias)
##### Task 2.1.3a: `UnixDialer` and relay (M)
- Validates: R6, R4.
##### Task 2.1.3b: `LivenessTransport` and prober (M)
- `LivenessTransport{CommandRunner; Reconnects()}`; the SSH adapter owns eviction on client death. Validates: R4.
##### Task 2.1.3c: Mechanical constructor call-site updates (S)
- Update the relay, target and prober constructor call sites and tests; no assertion edits. Validates: R4.

#### Story 2.1.4: Registry (every path; PR 3 of 3)
**Acceptance Criteria**:
- All callers go through the registry; no `switch Kind`.
  - *Given* kind `ssh`, *When* `registry.Transport(name)` runs, *Then* it returns a Transport equivalent to today's; `grep -rnE 'switch[^{]*[Kk]ind\b|case +(remotespec\.)?Kind[A-Z]' server/services/remote server/services/sessioncreate session/sshremote session/sshtransport session/proccontract session/pane session/cmdtransport config/types.go --include='*.go' --exclude='*_test.go'` matches nothing outside the registry (scoped to the remote paths because the repo has about 75 unrelated kind switches elsewhere) (reading `rc.Kind` to copy it or to key a map is allowed), and a test asserts every registered factory kind is a key of the `remotespec` table (subset, so it holds in Phase 2 with only `ssh` registered and under Path A or B where `command` or `stdio` is never registered); table rows for `stdio`, `command` and `sshconfig` are `PathConditional`.
- Unknown kind and disabled kind are typed errors.
  - *Given* `Kind="bogus"`, *Then* `ErrUnknownKind`; *Given* a saved `Kind="command"` or `sshconfig` remote with its flag off, *Then* `ErrKindDisabled` while `ListRemotes` still lists it.
- Transports are cached per remote.
  - *Given* two lookups for the same remote name and config, *When* compared, *Then* they return the same `Transport` (same `CommandLimiter`, persistent shells and `Reconnects()` source); *Given* the config changes or the remote is deleted, *Then* the cached transport is `Close`d and evicted and the next lookup builds a new one.
- The relay and prober obtain the cached transport by name.
  - *Given* the relay built with only a remote name (`sessioncreate/remote.go:314`), *When* it asks the registry, *Then* it gets the instance the session path uses; the sessioncreate `Deps.SSHClientPool func()` is replaced by this accessor and the test-pool injection (`session_service.go:1210-1220`) is a registry option (`WithSSHPool`).
- Kind behavior is behind the table and the Factory.
  - *Given* `remotespec.Capabilities(kind)` (the only capability source; `Factory` has `Validate` and `Build` only) and `Factory.Validate(rc)`, *When* `CreateRemote`, `TestRemoteConnection`, draft rejection and config validation need kind behavior, *Then* they ask the registry; `remote_service.go` gains call-site edits only.
- Edit, delete and shutdown drain instead of kill.
  - *Given* a cached transport with an in-flight `Run`, an idle shell and an unconsumed warm-spare bridge, *When* `RemoteService.UpdateRemote` changes the config (the service calls `registry.Evict(name)` after the write succeeds), *Then* the next lookup returns a new transport, the idle shell and spare close at once, the in-flight `Run` completes, and the old transport `Close`s when its in-flight count is zero.
  - *Given* a live session stream on the old transport, *When* the drain deadline (default 5 min, fake clock) elapses, *Then* the stream is closed and a WARN is logged; before it, the stream keeps running. *Given* `DeleteRemote`, *Then* `Evict` runs the same drain. *Given* server shutdown, *When* `registry.CloseAll(ctx)` runs from the graceful-shutdown path, *Then* every cached transport drains with a 5 s deadline and is closed, and `goleak` reports none.
  - Accepted: old and new transports have separate limiters during a drain, so the per-remote cap can be exceeded by up to 2x for at most the drain window.
**Files**: `server/services/remote/registry.go` (`Evict`, `CloseAll`, drain), `server/services/remote/transport.go`, `server/services/remote/kinds_validate.go`, `server/services/remote/factory_ssh.go`, `server/services/remote/remote_service.go` (call sites only, including the `Evict` calls after `UpdateRemote`/`DeleteRemote` writes), `server/services/sessioncreate/remote.go`, `server/services/sessioncreate/handler.go`, `server/server.go` (the `CloseAll` call in the graceful-shutdown path), `server/dependencies.go` (builds the single registry via `NewRegistry` and `RegisterBuiltinFactories`; one registration append per factory), `.golangci.yml` (`isolate_sessioncreate`: drop `session/sshtransport$` and `golang.org/x/crypto/ssh` if unused), tests
##### Task 2.1.4a: `Transport`, `Factory`, cached registry, ssh factory (M)
##### Task 2.1.4b: Switch the call sites and export the registry constructors (M)
- Export `remote.NewRegistry(opts)` and `remote.RegisterBuiltinFactories(reg, deps)`; `server/dependencies.go` builds the one `Registry` and passes it to `server/server.go`, which hands it to `RemoteService`, the prober and `sessioncreate` `Deps`; the CLI (Task 4.0.4b) calls the same two functions. Validates: R4.
##### Task 2.1.4c: Lint shapes, depguard rows, guard paths (S)
- `go test ./tools/ci/guardpaths`; `norawgitcli` analyzer knows new runner shapes; whole-package `gocognit,gocyclo` over `server/services/remote`; `go list -deps` checks. Validates: R4.
##### Task 2.1.4d: Capabilities (table) and `Validate` (Factory) behind the registry (S)
- Validates: R8, R17.
##### Task 2.1.4e: Evict, drain and CloseAll lifecycle (S)
- `Transport.Drain()`, `Registry.Evict(name)`, `Registry.CloseAll(ctx)`, the two `RemoteService` call-site edits and the shutdown hook; fake clock for the drain deadline. Validates: R7, R12, R4.
- Gate for each of the three PRs: `go test ./session/sshtransport/... ./session/sshremote/... ./server/services/remote/... ./server/services/sessioncreate/...` green, with the Story 2.1.0 characterization tests and the existing assertions unchanged (constructor call sites updated mechanically).

#### Story 2.1.5: Direct-remote smoke run (Epic 2.1 exit gate)
**Acceptance Criteria**:
- A direct remote still works end to end after all three PRs.
  - *Given* the post-2.1.4 build run as a separate manual instance (the isolated-instance recipe in `CLAUDE.md`: own port, `STAPLER_SQUAD_INSTANCE`, own tmux socket; never the live service) with a direct remote pointing at the repo's test sshd or, if the owner has one, a real direct remote, *When* a session is created, an approval is answered and the terminal is opened, *Then* all three succeed and a second `UpdateRemote` (config change) followed by a new session uses the new config; the result is recorded in this plan's Epic 2.1 entry.
**Files**: `project_plans/remote-command-transport/implementation/direct-remote-smoke.md` (checklist and result, produced by Task 2.1.5a)
##### Task 2.1.5a: Run the smoke checklist (XS)
- Exit gate: Phase 3 and Epic 4.x do not start until this is recorded. Validates: R4.

---

## Phase 3: Config, proto, and the stdio dial adapter

### Epic 3.1: Config, proto, validation

#### Story 3.1.1: Remote shape by kind
**As the** operator, **I want** one field set per kind, **so that** I never enter a host or key I do not have.
**Acceptance Criteria**:
- Config validation per kind.
  - *Given* `RemoteConfig{Kind:"command", Command:[...], Target:"dev-1", BasePath:"/home/<user>/code", Host:"x"}`, *When* `Validate` runs, *Then* error `host is not used by kind command`.
  - *Given* `Kind:"ssh"` with `Command` set, *When* `Validate` runs, *Then* error `command is not valid for kind ssh`.
  - *Given* a command-bearing remote (`stdio`, `command`, `sshconfig`) named `dev*`, `a b` or longer than 64 characters, *When* `Validate` runs, *Then* error naming the charset `^[A-Za-z0-9._-]{1,64}$` (the name feeds the known-hosts identity, ADR-002 item 6); a direct `ssh` remote keeps today's rules.
- Proto round-trip, argv only for authenticated callers.
  - *Given* a saved command remote and an authenticated caller, *When* `ListRemotes` returns it, *Then* `kind="command"`, `command` argv, `resolved_binary`, `env_passthrough` names (never values) and `capabilities` are present.
  - *Given* the same remote and an unauthenticated caller, *Then* `command` is empty and `command_redacted=true`.
- Unauthenticated callers on the default config cannot store or run a command.
  - *Given* the default config (`require_local_auth` off, flag set in the config file) and a request with no token or session, *When* `CreateRemote` or `UpdateRemote` carries kind `command`, `stdio` or `sshconfig`, *Then* `Unauthenticated`, even with `acknowledge_trust=true`; `TestRemoteConnection` and `TrustRemoteHostKey` on a saved command-bearing remote are refused the same way; `UpdateFeatureFlag` cannot enable the flags.
- The host-key gate is a capability, not a kind branch.
  - *Given* a table row with `RequiresHostKeyTrust=false` (kind `command`), *When* `CreateRemote` runs authenticated with the flag on, *Then* it saves with no pre-save gate; `acknowledge_trust=false` is rejected as a UX contract (`InvalidArgument`), never accepted as authorization.
  - *Given* `acknowledge_trust=false` on `CreateRemote` or `UpdateRemote` for any command-bearing kind (`stdio`, `command`, `sshconfig`), *Then* `InvalidArgument`; `true` is required for all three and is still never authorization.
  - *Given* kind `stdio`, *Then* `CreateRemote` also skips the pre-save gate (the key can only be fetched by spawning the saved remote) and saves as "needs trust"; trust is committed against the saved remote by name (Story 4.1.1).
- Kind is immutable.
  - *Given* a saved remote of kind `command` and an authenticated `UpdateRemote` that sets `kind` to `ssh`, `stdio` or `sshconfig`, *When* it runs, *Then* `InvalidArgument` ("kind cannot be changed; delete the remote and add it again") and the saved remote is unchanged; the fence and the capability table run first, so an unauthenticated caller still gets `Unauthenticated`.
  - *Given* an unauthenticated `UpdateRemote` against a saved `command` remote whose request omits `kind` (empty means `ssh`), *Then* `Unauthenticated`: the fence evaluates the saved remote's kind or the request's kind, whichever is command-bearing, and host or base-path are not edited.
- Probes are rate limited.
  - *Given* two `TestRemoteConnection` calls on one saved command remote inside the cooldown (default 10 s, injectable clock), *Then* the second returns `ResourceExhausted`.
**Files**: `config/types.go`, `config/config.go`, `proto/session/v1/remote.proto`, `server/services/remote/remote_service.go` (call-site edits), `server/services/remote/remote_convert.go`, `server/services/remote/auth_fence.go`, `server/services/remote/probe_rpc.go`, `docs/registry/features/*.json`
##### Task 3.1.1a: Types and `Validate` by kind (S)
- Config `Validate` delegates to the `remotespec` table (no `config` import of `cmdtransport`); includes `env_passthrough` name validation and the command-bearing name charset. Validates: R8, R15.
##### Task 3.1.1b: Proto, regen, converters (M)
- Fields on `RemoteConfigProto`: `kind`, `command`, `target`, `alias`, `env_passthrough`, `resolved_binary`, `command_redacted`, `capabilities` (a `RemoteCapabilities` message, below; next free numbers). `identity_file` is config-file only and is on no proto message; `acknowledge_trust` on Create/Update requests (UX only). `DraftRemoteTarget` gets no new fields. `RemoteCapabilities` mirrors the `remotespec` row field for field: `bool requires_host_key_trust`, `bool command_bearing`, `bool spawns_process`, `bool supports_draft_test`, `string flag_name`, `bool path_conditional`, `repeated string allowed_fields`; for `sshconfig`, `spawns_process` is per remote (resolved: true only for an alias with a proxy command), so the converter copies the resolved value and the table row says `per-remote`. Converters copy fields and do not branch on kind. Run `make proto-gen`, `make registry-generate`. Validates: R2, R8.
##### Task 3.1.1c: CreateRemote/UpdateRemote fence, redaction, flags, probe cooldown, kind immutability (M)
- Enforces ADR-002 items 5-8 and rejects a kind change on `UpdateRemote`: `requireAuthenticatedCaller` on command-bearing create/update/test/trust, `ListRemotes` redaction, flag check, host-key gate via the capability table, probe cooldown. Validates: R8, R17.

### Epic 3.2: Stdio dial adapter (stage 1 under Path A; start of stage 2 under Path B)

#### Story 3.2.1: Custom dialer in sshtransport
**Acceptance Criteria**:
- `SSHTarget` accepts a dial function; default is unchanged TCP.
  - *Given* a target with `Dial: func(ctx) (net.Conn, error)` returning an in-process pipe to a test sshd, *When* `GetOrDial` runs, *Then* the pool holds a working `*ssh.Client`, and a second `GetOrDial` reuses it.
  - *Given* no `Dial`, *When* the existing tests run, *Then* they pass unchanged.
**Files**: `session/sshtransport/ssh_pool.go`, `session/sshtransport/ssh_runner.go`, tests
##### Task 3.2.1a: `SSHTarget.Dial` through pool and `DialFresh` (M)
- Validates: R13, R4.

#### Story 3.2.2: Handshake, timeout and final-hop callback in `sshtransport`
**Acceptance Criteria**:
- Handshake has a timeout and the process is killed on failure.
  - *Given* a `ProcessConn` from a helper that never speaks, *When* `sshtransport` dials with a 100 ms fake-clock handshake timeout, *Then* error `handshake timeout` and the child is gone.
- Host key is checked against the final destination identity.
  - *Given* a `HostKeyIdentity` of `[stdio.dev-1.invalid]:22` passed as the address argument of `ssh.NewClientConn` (the store's callback keys on that argument and ignores `net.Addr`, `known_hosts.go:238-241`) and a server key not in the store, *When* dial runs, *Then* `ErrUnknownHostKey` with the fingerprint, and nothing is written until trusted. A test asserts the callback receives exactly that identity string.
**Files**: `session/sshtransport/ssh_pool.go` (handshake timeout, callback plumbing), `session/sshtransport/dial_over_conn.go`, `session/sshtransport/dial_over_conn_test.go`, `session/sshremote/known_hosts.go` (callback and key format only; `cmdtransport` does not import `sshremote`)
##### Task 3.2.2a: `DialOverConn(ctx, conn, identity, callback, timeout)` (M)
- Validates: R14, R13.
##### Task 3.2.2b: Known-hosts key format (`[host]:port`, alias) check (S)
- Validates: R14.

---

## Phase 4: Stage 1 delivery (execute 4.1 for Path A, A', A-D; Epic 4.2 for Path B/B-D; Stories 4.0.2, 4.0.3 and 4.0.4 for every path; Story 4.0.1 for Path B and A')

### Epic 4.0: Shared plumbing
**Goal**: The per-remote limiter and the `net.Conn` adapter for `Start` (Story 4.0.1, built only where used: Path B and A'), plus the probe steps and prober cost control every wrapper-backed kind needs (Stories 4.0.2 and 4.0.3, all paths).

#### Story 4.0.1: Limiter and StreamConn (Path B and A' only) - NOT BUILT, Path A chosen
**Acceptance Criteria**:
- The limiter bounds concurrency and is shared per remote.
  - *Given* limit 4 with 1 slot reserved for approvals and a stream budget of 8, and a fake clock, *When* three short slots are held, *Then* a fourth short acquire blocks until release or its ctx deadline and `limiter_waits` increments, while an approval acquire still succeeds.
  - *Given* two registry lookups for one remote, *Then* both draw from the same limiter.
- `StreamConn` adapts `Start`.
  - *Given* a fake `Start` returning `(stdin, stdout, wait)`, *When* `Write("abc")` then `Read` and `Close`, *Then* bytes round-trip, `Close` closes stdin and the handle exits.
**Files**: `session/cmdtransport/limiter.go`, `session/cmdtransport/streamconn.go`, tests
##### Task 4.0.1a: limiter.go (S)
- Weighted semaphore with reserved slot and separate stream budget; counters; injectable clock. Validates: R7.
##### Task 4.0.1b: streamconn.go (S)
- Validates: R6, R12.

#### Story 4.0.2: Shared probe steps (all paths)
**As a** maintainer, **I want** the capability steps written once over a `CommandRunner`, **so that** Path A, A', B and the CLI report the same causes.
**Acceptance Criteria**:
- Capability steps run over any runner.
  - *Given* a fake `CommandRunner` and a remote lacking `git`, *When* the shared steps run, *Then* `tmux_git` fails naming `git`; *Given* a missing base path, *Then* `base_path` fails; *Given* no `sh`, *Then* `shell_tools` fails (blocking); *Given* `base64` or `mktemp` missing, *Then* `shell_tools` is a warning naming the tool; *Given* no `socat` or `timeout`, *Then* `approvals` is a warning.
- A probe is cancellable and bounded.
  - *Given* a probe in flight and its `ctx` cancelled (the client aborted the RPC), *When* the cancel lands, *Then* the wrapper process group is killed, the report is returned or dropped without a leak (`goleak`), and no step runs after the cancel; *Given* a step that never returns, *Then* it times out at 30 s (fake clock) and the whole probe at 90 s.
**Files**: `session/cmdtransport/probe_common.go`, `session/cmdtransport/probe_common_test.go` (the types are in `remotespec`, Task 1.1.1c; this file is runner-agnostic and imports no Path B code)
##### Task 4.0.2a: Shared capability steps, timeouts, cancellation (S)
- Validates: R5, R10, R12.

#### Story 4.0.3: Prober cost control for wrapper-backed kinds (all paths; pre-mortem P1-1)
**As the** owner, **I want** the health prober to be cheap for a remote that spawns a wrapper, **so that** a saved remote is not a permanent respawn loop or a surprise wake-up of a stopped workspace.
**Acceptance Criteria**:
- Interval, backoff and timeout apply to kinds whose table row has `SpawnsProcess`.
  - *Given* a remote of kind `stdio` or `command` and a fake clock, *When* the prober runs, *Then* probes are at least 60 s apart (the direct-remote 15 s interval, `session/sshremote/health_prober.go:80`, is unchanged for kind `ssh`); *Given* consecutive failures, *Then* the interval doubles up to a 15 min cap and resets on success; *Given* a probe running when the next tick fires, *Then* no second probe starts (no overlap); *Given* a probe that does not return, *Then* it is cancelled at 30 s.
- Starts per hour are capped.
  - *Given* a counting helper wrapper that always fails or times out and a fake clock advanced across 3 hours, *When* the prober runs, *Then* the wrapper starts at most 20 times in any one hour (default; an explicit Test or `remote trust` is exempt) and the remote reports `Disconnected` with the cause; the process-start counter (Story 7.1.1) matches the helper's count.
- No autostart by default.
  - *Given* the how-to and the form's example argv, *Then* both include the wrapper's no-autostart flag (Story 5.2.1); wake-on-connect is documented as an opt-in.
**Files**: `session/sshremote/health_prober.go` (interval, backoff, cap; consumes `Capabilities(kind).SpawnsProcess` through the `LivenessTransport` port or a prober option), `session/sshremote/health_prober_cost_test.go`
##### Task 4.0.3a: Interval, exponential backoff, per-probe timeout, no overlap (M)
- Validates: R7, R12, R16.
##### Task 4.0.3b: Hourly start cap and fake-clock test (S)
- Validates: R7, R12.


#### Story 4.0.4: Host-key trust path for kinds that require it (all paths; needs-trust prober state and CLI trust)
**As the** owner on a default-config install, **I want** to trust a saved remote's host key from my terminal, **so that** a `stdio` or `sshconfig` remote I added by editing `config.json` works without the fenced RPC. Keyed on the capability table's `RequiresHostKeyTrust`, never on kind `stdio`, so it holds under Path B too (stage 2 alias remotes).
**Acceptance Criteria**:
- The prober does not respawn the wrapper while a remote needs trust.
  - *Given* a saved remote whose table row has `RequiresHostKeyTrust` (kind `stdio`; under Path B a fake or `sshconfig` kind) with no known-hosts entry and a counting helper wrapper, *When* the prober ticks 10 times (fake clock), *Then* the wrapper starts 0 times and the remote reports `NeedsTrust`; *When* an entry appears in the store (via RPC or the CLI below, which run in another process, so the prober re-reads the store file each tick), *Then* the next tick dials once and the state becomes `Connected`. An explicit Test or `remote trust` still spawns.
- Editing the target or command requires explicit re-trust, unconditionally.
  - *Given* a trusted `stdio` remote and an authenticated `UpdateRemote` that changes `target` or `command`, *Then* the remote returns to `NeedsTrust` (not a key-mismatch error); *When* the owner re-trusts, *Then* the old entry is replaced only after an explicit confirmation (RPC dialog or the CLI prompt).
- Interactive trust.
  - *Given* a saved `stdio` remote in `config.json` and the flag on in the config file, *When* `stapler-squad remote trust <name>` runs on a TTY, *Then* it spawns the wrapper, prints the SHA256 fingerprint and the identity `[stdio.<name>.invalid]:22`, and writes the known-hosts entry only after the user types `yes`; answering `no` or EOF writes nothing and exits non-zero.
- Non-interactive pin.
  - *Given* `--fingerprint SHA256:<value>`, *When* the presented key matches, *Then* it trusts without a prompt; *When* it differs, *Then* it exits non-zero and writes nothing.
- It tests as well as trusts.
  - *Given* a successful trust, *Then* it runs the transport probe and prints the ordered `ProbeReport` (step, result, cause), exit code non-zero if a step failed.
- It refuses what the fence would refuse.
  - *Given* the flag off, an unknown name, or a kind whose table row has `RequiresHostKeyTrust=false`, *Then* it exits non-zero with the reason and spawns nothing.
- The prober picks the new entry up.
  - *Given* the server running and the CLI run in another process, *Then* the remote leaves `NeedsTrust` within one prober tick (Story 4.1.1).
**Files**: `session/sshremote/health_prober.go` (needs-trust state), `session/sshremote/health_prober_trust_test.go`, `cmd/commands/remote_trust.go` (cobra subcommand, registered in `main.go`; verify the registration spot at edit time), `server/services/remote/trust_cli.go` (shared trust-and-probe function used by the RPC and the CLI), tests
##### Task 4.0.4a: Prober needs-trust state (S)
- Before each dial the prober checks the known-hosts store for the identity (a file read, no spawn); no entry means `NeedsTrust` with no wrapper start; a changed `target` or `command` clears trust (re-trust confirmation). Validates: R12, R7, R14.
##### Task 4.0.4b: `remote trust` command and shared trust function (M)
- Loads config, builds the transport through the registry with the same exported `remote.NewRegistry` and `remote.RegisterBuiltinFactories` the server uses (Task 2.1.4b), reuses the `TrustRemoteHostKey` write path; the terminal on the machine is the trusted channel (ADR-002 item 6). Validates: R14, R8.
##### Task 4.0.4c: `--fingerprint` pin, probe report output, refusal cases (S)
- Validates: R2, R14.

### Epic 4.1: Path A integration (kind `stdio`)
**Goal**: A `<wrapper> ssh --stdio {target}` remote that behaves like a direct remote.

#### Story 4.1.1: Factory and test-connection
**Acceptance Criteria**:
- Stdio remote builds an `SSHRunner` via `Dial`.
  - *Given* a saved `Kind="stdio"` remote with a helper-process wrapper fronting a test sshd, *When* `registry.Transport(name)` and `Runner.Run(ctx,"/w","git","--version")` run, *Then* stdout is the git version and real exit status 128 is preserved for a failing command.
- Save, test, trust, test, with no pre-save gate.
  - *Given* an authenticated `CreateRemote` for kind `stdio` (no pre-save host-key gate; the remote saves as "needs trust"), *When* `TestRemoteConnection` runs on the saved remote, *Then* `host_key_unknown=true` with the fingerprint; *When* `TrustRemoteHostKey` runs by remote name, *Then* a second test passes. Connecting before trust is refused with `ErrUnknownHostKey`.
- Saved-remote Trust and Test dial through the registry for stdio.
  - *Given* a saved `stdio` remote, *When* `resolveRemoteTarget` (`remote_service.go:151-196`, which builds a TCP target from host and port today) runs for `TestRemoteConnection` or `TrustRemoteHostKey` by name, *Then* it asks the registry for the factory's `SSHTarget` (with `Dial` set to the process conn and identity `[stdio.<name>.invalid]:22`) and never reads `Host`/`Port`; *Given* a `ssh` remote, *Then* the TCP target is unchanged (existing tests pass).
- Re-trust is covered by Story 4.0.4 (unconditional for `stdio`: an edited target or command, or a rebuilt workspace with a new key, needs explicit confirm-then-replace; G4b `fail` adds no further work).
**Files**: `server/services/remote/factory_stdio.go`, `server/services/remote/probe_rpc.go` (registry-resolved dial target for Trust and Test), `server/services/remote/remote_service.go` (call-site edit at `resolveRemoteTarget` only), tests
##### Task 4.1.1a: stdio Factory (M)
- Factory sets `SSHTarget.Dial` to `cmdtransport.StartProcessConn` over `Expand(CommandArgv, ...)`; `sshtransport` handshakes (Story 3.2.2); host-key identity `[stdio.<name>.invalid]:22` (name charset enforced, ADR-002 item 6). Builds the `SSHRunner`, the pty factory, the approval dialer and the bridge dialer from the same config. Validates: R1, R13, R14.
##### Task 4.1.1c: Trust after save (S)
- Acceptance test: save -> test (fingerprint) -> trust -> test passes. Validates: R14, R8.
##### Task 4.1.1b: Test connection for stdio (M)
- Path A probe steps, in order, each a `ProbeStep` with a named cause: `wrapper_found` (resolve and start the argv), `ssh_banner` (first bytes `SSH-2.0-` within the timeout; a silent live process is "wrapper did not respond"), `ssh_auth` (the method Story 4.1.2 chose), `host_key` (known, unknown with fingerprint, or changed), `command_ran` plus `exit_roundtrip` (exec `exit 7` and read the real status over the SSH session; no sentinel needed), then the shared `base_path`, `tmux_git` and `approvals` steps (Story 4.0.2; `approvals` here is the streamlocal dial, with the A' bridge check when streamlocal is refused). Validates: R2, R10.
##### Task 4.1.1d: Registry-resolved dial target for saved-remote Trust and Test (S)
- `Registry.DialTargetFor(name)` returns the factory's `SSHTarget`; `resolveRemoteTarget` calls it for kinds whose table row says `RequiresHostKeyTrust` and the target is not host/port based. Validates: R14, R2.

#### Story 4.1.2: Identity
**Acceptance Criteria**:
- Authentication uses the mode G2 proved.
  - *Given* G2 = none, *When* the factory builds, *Then* auth methods are `none`, then the agent; *Given* G2 = app keychain key, *Then* the existing `ResolveDialIdentity` path is used with no new UI.
- Agent and identity-file authentication exist for kinds `stdio` and `sshconfig` (the owner's measured result authenticates with an existing user key).
  - *Given* `SSH_AUTH_SOCK` set in the **server's** environment (not the wrapper child's, whose environment is allow-listed) and a test agent holding the key, *When* the factory builds and dials a test sshd that accepts it, *Then* authentication succeeds through the agent; *Given* the variable unset, *Then* the agent method is skipped with a named cause, not an error.
  - *Given* a remote with an operator-named identity file path (config-file only, never a request or proto field, so it joins the Story 1.2.2 forbidden list), *When* the factory builds, *Then* the key is parsed and offered after the agent; a missing, unreadable or group/other-readable file fails at save validation naming the path (never its contents); a passphrase-protected key is refused with a clear message.
**Files**: `server/services/remote/factory_stdio.go`, `server/services/remote/identity_agent.go` (agent and identity-file `ssh.AuthMethod`s), `config/types.go` (`identity_file` on `RemoteConfig`, file-only, kinds `stdio` and `sshconfig`), tests (the `ssh.PublicKeys` built from the app key store, `remote_service.go:483-525`, stays the keychain path)
##### Task 4.1.2a: Identity selection per spike (S)
- Validates: R1.
##### Task 4.1.2b: SSH agent auth via `SSH_AUTH_SOCK` and optional operator-named identity file (M)
- Builds `ssh.AuthMethods` from the agent and the identity file for kinds `stdio` and `sshconfig`; `identity_file` is read only from `config.json` (the trusted channel), is validated at config load, and is on no proto message (the Story 1.2.2 reflection guard already forbids the field name). Validates: R1, R8.

#### Story 4.1.3: Approvals
**Acceptance Criteria**:
- Streamlocal works unchanged (Path A).
  - *Given* a test sshd that allows streamlocal, *When* the relay dials the hook socket over the stdio client, *Then* an approval round-trips (existing relay test reused).
- Path A' bridge works (stdio factory builds the bridge from its own runner).
  - *Given* streamlocal refused, *When* the relay uses the bridge dialer built from the cached transport's `SSHRunner.Start` through `StreamConn` (Story 4.0.1), *Then* the same round-trip succeeds on a new exec channel of the existing connection, drawing from the same per-remote limiter; without `socat` or `timeout` the session starts with "approvals unavailable" (Path A-D).
**Files**: `session/cmdtransport/bridge.go`, `session/cmdtransport/bridge_test.go`, `server/services/remote/factory_stdio.go`
##### Task 4.1.3a: Streamlocal over stdio client integration test (S)
##### Task 4.1.3b: Bridge for A' - NOT BUILT, Path A chosen (M; only Path A'; under Path B the same file is built by Task 4.2.5a)
- Validates: R6.

### Epic 4.2: Path B exec transport (kind `command`) - NOT BUILT, Path A chosen
**Goal**: Run, RunStdout, Start, PTY, probe and approvals through exec of the wrapper (ADR-003, ADR-004), built as a **vertical slice first** (pre-mortem P1-3) so the first contact with the real wrapper happens early.
**Build order**: (1) the slice: Story 4.2.1 (exec plus in-band exit, no pool), the wrapper steps of Story 4.2.4 and Story 4.2.6 (factory, so a session can be created through the registry); (2) Story 4.2.7, the owner real-run checkpoint, which records the exit-code round trip, stdout cleanliness and real session-create wall time against the **60 s budget** (INFERRED, owner may tune); (3) Story 4.2.2 (persistent-shell pool) **only if** exec-per-command measured over budget; (4) Stories 4.2.5 (bridge) and 4.2.3 (PTY) after the checkpoint. The pool's framing, nonce sentinel and `base64`/`mktemp`/`sh` assumptions are therefore validated against the real wrapper before any pool code exists.

#### Story 4.2.1: Runner with in-band exit codes
**Acceptance Criteria**:
- `RunStdout` has clean stdout and separate stderr.
  - *Given* the lossy helper wrapper and remote `printf 'a\0b'; echo err >&2`, *When* `RunStdout` runs, *Then* stdout bytes are `61 00 62` and stderr is `err\n`.
- Real exit code is recovered.
  - *Given* remote `exit 7` and a wrapper that returns 1, *When* `Run` runs, *Then* the error is an `*exec.ExitError`-compatible with code 7.
- Three result classes (ADR-003 item 2).
  - *Given* a wrapper that exits 1 before any byte reached the remote command, *Then* `ErrTransport` (retryable); *Given* a wrapper that exits 1 with no sentinel after output began, *Then* `ErrAmbiguous` (not retried by the transport); *Given* a sentinel with code 128, *Then* an `*exec.ExitError`-compatible error that is never retried. Only calls marked idempotent may be retried on ambiguity, so `git worktree add` is never replayed.
- The sentinel carries a nonce and is not forgeable by output.
  - *Given* remote output that prints `__SSQ_RC_0__` text and a different real code, *When* `Run` runs, *Then* only the final line with the call's nonce is honored.
- `Start` streams and reports exit on `wait`.
  - *Given* `Start(ctx,"/w","cat")`, *When* 1 MiB is written and stdin closed, *Then* the same bytes read back and `wait()` returns nil.
**Files**: `session/cmdtransport/runner.go`, `session/cmdtransport/exit.go`, `session/cmdtransport/runner_test.go`
##### Task 4.2.1a: `Run`/`RunStdout` (M)
##### Task 4.2.1b: `Start` + sentinel wrapper + reaper (M)
##### Task 4.2.1c: Error classification, nonce, retry classes (S)
- Validates: R5, R11, R12.

#### Story 4.2.2: Latency mitigation (bounded shell pool; conditional on the Story 4.2.7 measurement)
**Acceptance Criteria**:
- Built only when the checkpoint measured session create over the 60 s budget with exec-per-command; otherwise this story is recorded as not executed and ADR-003 items 3-5 and 8 stay unbuilt.
- Short commands share a small pool of tunnels.
  - *Given* a helper wrapper counting process starts and 20 `Run` calls with `ShellSlots=3`, *When* they complete, *Then* the helper saw at most 3 starts (plus one per `Start`), every call returned its own rc and bytes, and the shells count against the limiter.
- A cancelled call does not fail its neighbours.
  - *Given* 3 concurrent calls on 3 shells, *When* one call's ctx is cancelled, *Then* that call returns the ctx error and the other two succeed; the cancelled shell's remote process group is killed by the replacement shell's cleanup frame and its temp dir is removed.
- Shell death recovers.
  - *Given* a shell process killed mid-run, *When* the next `Run` is issued, *Then* a new shell starts, `persistent_shell_restarts` increments, and the interrupted call returned `ErrTransport` or `ErrAmbiguous` per ADR-003 item 2.
- No second quoting layer.
  - *Given* commands containing quotes, newlines, `$()`, backslashes and a NUL-free binary-ish argument, *When* sent as base64 frames, *Then* each runs byte-identically to the direct `buildRemoteCommand` form.
**Files**: `session/cmdtransport/shell.go`, `session/cmdtransport/frame.go`, `session/cmdtransport/router.go`, tests
##### Task 4.2.2a: Shell and framing (M)
##### Task 4.2.2b: Router, pool and limiter reservation (S)
##### Task 4.2.2c: Cancellation, remote temp cleanup, quoting tests (M)
- Validates: R13, R7, R12.

#### Story 4.2.3: PTY
**Acceptance Criteria**:
- PTY via local pty plus the wrapper's tty flag.
  - *Given* a helper wrapper that records window size, *When* `StartPty(rows=24,cols=80)` then `Resize(40,120)`, *Then* the helper observes 24x80 then 40x120.
- Closing detaches.
  - *Given* a started PTY, *When* `Close`, *Then* the process group exits and no goroutines leak.
**Files**: `session/cmdtransport/pty.go`, `session/cmdtransport/pty_test.go`
##### Task 4.2.3a: PTY factory with `creack/pty` (M)
- Path adds `-t` only for PTY, never for exec; `TERM` is set only for this spawn. The PTY child is spawned with `creack/pty` (`Setsid`, no `Setpgid`); closing the master sends SIGHUP; it does not use `safeexec.CommandContextPG` (its doc forbids tty processes). Verify `norawexec` accepts the spawn or use a reasoned `//nolint:norawexec`. Validates: R18.

#### Story 4.2.4: Probe and liveness (wrapper steps; shared steps are Story 4.0.2)
**Acceptance Criteria**:
- Sentinel probe catches noise.
  - *Given* a wrapper printing a banner to stdout, *When* the probe runs, *Then* step `stdout_clean` fails with a hex dump of the first bytes.
- Capability steps are the shared ones.
  - *Given* a clean wrapper with tmux but no git, *When* the probe runs, *Then* `tmux_git` fails naming `git` (the step itself is Story 4.0.2; this probe composes `wrapper_found`, `command_ran`, `stdout_clean`, `exit_roundtrip` with them).
**Files**: `session/cmdtransport/probe.go`, `session/cmdtransport/liveness.go`, tests
##### Task 4.2.4a: Probe (S)
##### Task 4.2.4b: `LivenessTransport` and reconnect signal (S)
- Validates: R5, R11, R10.

#### Story 4.2.5: Approvals bridge and degrade
**Acceptance Criteria**:
- Bridge round-trip.
  - *Given* a fake remote shell with a listening Unix socket, *When* `DialUnix` runs, *Then* bytes round-trip and `Close` kills the local process group.
- Degrade.
  - *Given* no `socat` or `timeout` on the remote, *When* the session starts, *Then* it is active, a WARN is logged, and `ProbeStep approvals` is `warn` (outcomes B-D / A-D).
- Per-approval latency fits the hook.
  - *Given* the hook's attempt count and timeout read from `hook_injector.go`, *When* a Path B approval dials, *Then* the warm spare connects inside that window; *Given* no spare is available (more than 3 active sessions), *Then* the on-demand dial is attempted and, if it cannot fit, that approval degrades without blocking git or probes.
**Files**: `session/cmdtransport/bridge.go`, `server/services/approvals/hook_injector.go` (degrade branch), tests
##### Task 4.2.5a: Bridge dialer for Path B (M; carries the bridge cost under Path B)
- `bridge.go` is built once: by Task 4.1.3b under Path A' (Epic 4.1 runs, Epic 4.2 does not) and by this task under Path B (Epic 4.1 does not run), with the bridge's `start` sourced from the wrapper `Start` instead of `SSHRunner.Start`. Never both, so the Path B total includes it exactly once.
##### Task 4.2.5b: Degrade path (S)
##### Task 4.2.5c: Warm-spare bridge and hook latency budget (S)
- Validates: R6, R12.

#### Story 4.2.6: Factory and registration
**Acceptance Criteria**:
- `command` kind registered once.
  - *Given* flag on, *When* `registry.Transport(name)` runs for `command`, *Then* a Transport with Runner, Pty, Approval, Liveness and Probe; flag off gives `ErrKindDisabled`.
**Files**: `server/services/remote/factory_command.go`, `server/dependencies.go` (builds the single registry via `NewRegistry` and `RegisterBuiltinFactories`; one registration append per factory)
##### Task 4.2.6a: Factory (S)
- Validates: R17, R5.

#### Story 4.2.7: Vertical-slice checkpoint and latency budget (owner real run)
**As the** owner, **I want** one short real run of the slice before the rest of Path B is built, **so that** the pool, bridge and PTY are built on measured behavior.
**Acceptance Criteria**:
- The checkpoint is a short checklist, not Phase 7's full run.
  - *Given* a running `<workspace>`, the flag on and the slice built, *When* the owner runs the checklist, *Then* it records: the real wrapper's exit-code round trip (`exit 7`), stdout cleanliness (`stdout_clean`), `shell_tools` results, and the wall time of one session create through the registry.
- The budget decision is explicit.
  - *Given* the recorded session-create time, *When* it is at or under 60 s, *Then* Story 4.2.2 is marked not executed; *When* it is over 60 s, *Then* Story 4.2.2 is scheduled and the new number is the pool's acceptance target; *Given* exit codes or stdout fail on the real wrapper, *Then* the agent stops and asks the owner (ADR-001 default) before any later Path B story.
**Files**: `project_plans/remote-command-transport/implementation/path-b-checkpoint.md` (checklist and result)
##### Task 4.2.7a: Checklist and budget definition (XS)
##### Task 4.2.7b: Record the owner run and the pool decision (XS)
- Wall-clock blocker: owner real run. Validates: R10, R13.

---

## Phase 5: Settings UI and docs

### Epic 5.1: Settings UI

#### Story 5.1.1: Kind selector, argv editor, preview
**Acceptance Criteria**:
- Default is direct and untouched.
  - *Given* the existing `AddRemoteForm.test.tsx`, *When* run after the refactor, *Then* it passes without edits.
- Kind radios appear only when the flag is on.
  - *Given* flag off, *When* the dialog opens, *Then* only Direct SSH renders; flag on shows Command (and Alias in stage 2).
- Argv editor, kind-aware.
  - *Given* pasted `<wrapper> ssh {target} --` (kind `command`) or `<wrapper> ssh --stdio {target}` (kind `stdio`), *When* "Paste a command line" is used, *Then* four rows appear and the preview shows each argument delimited; kind `command` shows the hint "End with `--`" and rejects an argv with no `--`, kind `stdio` shows the `--stdio` example and has no `--` rule.
- The authenticated state comes from an existing endpoint, not a new field.
  - *Given* the dialog opens, *When* it reads `GET /auth/status` (`auth_enabled`, `authenticated`; `docs/how-to/sign-in-through-a-trusted-proxy.md`), *Then* an unauthenticated caller sees the Command radio disabled with the sign-in reason, and `auth_enabled=false` shows the config.json/`remote trust` reason; the server fence stays authoritative.
- Validation messages are field-linked.
  - *Given* argument 1 `"a b"`, *Then* the field has `aria-invalid="true"` and a Split button.
**Files**: `web-app/src/components/settings/AddRemoteForm.tsx`, `web-app/src/components/settings/RemoteKindFields.tsx`, `web-app/src/components/settings/ArgvEditor.tsx`, `web-app/src/components/settings/CommandPreview.tsx`, `.css.ts` siblings, tests
##### Task 5.1.1a: Extract kind-gated fields (M, refactor-first)
##### Task 5.1.1b: ArgvEditor, paste-split, preview (M)
- Validates: R2, R15, R20.

#### Story 5.1.2: Trust note and structured test result
**Acceptance Criteria**:
- Trust text per kind.
  - *Given* kind `command`, *Then* the owner-chosen note shows inline (info icon + "Note", no modal); *Given* kind `stdio`, *Then* the fingerprint dialog is used.
- Progress is a spinner plus a final report, not live steps.
  - *Given* `TestRemoteConnection` in flight, *When* the UI renders, *Then* it shows one status line with a spinner and an elapsed counter after 5 s and no per-step list; *When* the unary RPC returns, *Then* every `ProbeReport` step renders at once with icon and text and one terminal announcement. `TestRemoteConnection` stays unary (no streaming RPC, no polling).
- Cancel aborts the RPC and keeps the saved remote.
  - *Given* a running test, *When* the user clicks **Cancel test**, *Then* the client aborts the request, the server cancels the probe context (Story 4.0.2 kills the process group), and the already-saved remote stays in the list as "Saved, not yet verified".
- Step results.
  - *Given* a `ProbeReport` with `stdout_clean=fail`, *When* rendered, *Then* the failed step has icon and text, the stderr tail sits in a focusable `<pre aria-label>`, and stdout is never displayed.
**Files**: `web-app/src/components/settings/TrustNote.tsx`, `web-app/src/components/settings/ProbeResult.tsx`, `proto/session/v1/remote.proto` (`ProbeReport`)
##### Task 5.1.2a: Trust note and list badges (S)
##### Task 5.1.2b: ProbeReport rendering and proto (M)
- Validates: R8, R2, R11.

#### Story 5.1.3: List and save flow
**Acceptance Criteria**:
- Test and save is save-first.
  - *Given* a valid command-bearing form, *When* "Test and save" is clicked and the test fails or is cancelled, *Then* the remote stays saved ("Saved, not yet verified"; "Saved, not yet trusted" for `stdio` or an alias awaiting a host-key decision) with **Edit** and **Delete** offered; nothing is deleted on failure.
- Kind is read-only on edit, and the server agrees.
  - *Given* Edit on a saved remote, *Then* the kind control is read-only with "To change how this remote connects, delete it and add it again."; *Given* an `UpdateRemote` that changes kind (Story 3.1.1), *Then* the form maps `InvalidArgument` to that same text.
- A `stdio` remote with no known-hosts entry shows "Needs trust".
  - *Given* a `stdio` remote in `NeedsTrust` (Story 4.1.1), *Then* the row shows "Needs trust" with a **Trust** button (authenticated) or the `stapler-squad remote trust <name>` line, and the prober starts no wrapper.
- An unauthenticated viewer sees the command redacted.
  - *Given* `command_redacted=true` and `GET /auth/status` reporting `auth_enabled=true`, *Then* the row shows "Command hidden. Sign in to view it." and **Edit** and **Test** are hidden; *Given* `auth_enabled=false` (the default config with a hand-edited remote), *Then* the row shows "Command hidden. Turn on authentication (`require_local_auth`) or use the `:8444` listener to view it." with the same hidden actions.
- Save without testing (if approved).
  - *Given* a valid command form, *When* "Save without testing" is clicked, *Then* the remote saves as "not yet verified".
- Disabled rows.
  - *Given* flag off with a saved command remote, *Then* the row says "Disabled" with the reason.
**Files**: `web-app/src/app/settings/remotes/page.tsx`, `web-app/src/components/settings/AddRemoteForm.tsx`
##### Task 5.1.3a: List kind badge, disabled, needs-trust and redacted states, save-first flow, kind read-only (S)
- Validates: R17, R20.

#### Story 5.1.4: e2e and accessibility
**Acceptance Criteria**:
- Spec adds a command remote against a fake wrapper, signed in.
  - *Given* the isolated e2e server seeded with `require_local_auth` on and the flag on in its config file (`tests/e2e/helpers/test-server.ts`, which spawns each server and today sets neither), and the spec signed in through the existing sign-in helper (or the seeded API token), *When* the spec fills the form and clicks "Test and save", *Then* the list shows the remote "Connected"; Axe reports no AA violations.
  - *Given* the same server with `require_local_auth` off, *Then* the Command radio is disabled with the sign-in reason (Surface 6) and no remote is created.
**Files**: `tests/e2e/remote-command.spec.ts` (starts with `// @feature remote:create-command`), `tests/e2e/pages/remotes.ts`, `tests/e2e/helpers/test-server.ts` (seed `require_local_auth` and the flag via the server's config file, not a fixed port or env mutation)
##### Task 5.1.4a: Playwright spec (M)
- `data-testid`/ARIA locators only, no `waitForTimeout`. Validates: R2, R20.

### Epic 5.2: Docs

#### Story 5.2.1: How-to and reference
**Acceptance Criteria**:
- The how-to lets a new user add a wrapper remote.
  - *Given* only the page, *When* followed with a placeholder wrapper, *Then* the steps cover cached-binary path, `--` placement, trust model, and the `docs-coverage` check passes.
**Files**: `docs/how-to/add-a-command-remote.md`, `docs/registry/features/*.json` (help sidecar)
##### Task 5.2.1a: Write how-to (S)
- States: point at the wrapper's cached binary, not the self-updating launcher; the example prefix includes the wrapper's no-autostart flag by default (wake-on-connect is an opt-in with a longer first-connect timeout); `--` only for kind `command`, none for `stdio`; `-t` only for PTY; unmeasured items marked; the UI path needs `require_local_auth` on (or the `:8444` listener) because command-bearing remotes need the local API token or a signed-in session; on a default config edit `config.json` instead and, for a `stdio` remote, run `stapler-squad remote trust <name>`; a token-holding agent session is an accepted residual. Validates: R20, R9, R10.

---

## Phase 6: Stage 2 - ssh_config alias resolution

### Epic 6.1: Alias remotes

#### Story 6.1.1: Resolver
**Acceptance Criteria**:
- `ssh -G` output parsed.
  - *Given* canned output `hostname dev.example.com\nport 2222\nuser u\nidentityfile ~/.ssh/id_ed25519\nproxyjump jump.example.com`, *When* parsed, *Then* `ResolvedSSHConfig{Host:"dev.example.com",Port:2222,User:"u",ProxyJump:"jump.example.com"}`.
- Unsupported directives reported.
  - *Given* output with `certificatefile` and `stricthostkeychecking no`, *When* parsed, *Then* `Unsupported == ["certificatefile","stricthostkeychecking=no"]`.
- Spawn is injectable and bounded.
  - *Given* a fake runner that blocks, *When* the 5 s fake-clock timeout elapses, *Then* error `ssh -G timed out`.
- `Match exec` and `CanonicalizeHostname` are blocked (one behavior; ADR-005 item 2).
  - *Given* a config (or an `Include`d file) with `Match host x exec "cmd"`, *When* an alias is resolved, *Then* a blocking error naming `Match exec` is returned and `ssh -G` is **never spawned** (pre-scan, asserted on the fake runner); *Given* `ssh -G` output with `canonicalizehostname yes`, *Then* a blocking error naming `CanonicalizeHostname`; *Given* `Match host x` with no `exec`, *Then* it resolves normally.
  - *Given* `certificatefile` or `stricthostkeychecking no`, *Then* a warning (not a block), as above.
**Files**: `session/sshconfig/resolve.go`, `session/sshconfig/resolve_test.go`, depguard/boundaries/budget/Bazel wiring
##### Task 6.1.1a: `session/sshconfig` leaf (M)
##### Task 6.1.1c: Alias controls (S)
- `SSHConfigAlias` newtype use, `Host`-entry membership check (Host lines only, `Include` followed), `--` before the alias, no request-controlled `-F` (path from config.json/env only), cleaned env. Tests: alias `-oProxyCommand=x` rejected by the newtype; a well-formed alias with no matching `Host` entry rejected before any spawn; the spawned argv is exactly `ssh -G -- <alias>`. Validates: R3, R8.
##### Task 6.1.1b: Fallback with `Match` pre-scan (S)
- Test includes an `Include`d file containing `Match` and one containing `%` tokens; both refused.
- Validates: R3.

#### Story 6.1.2: Alias factory
**Acceptance Criteria**:
- Direct alias dials TCP with resolved port/user/key.
  - *Given* alias resolving to `localhost:<test port>`, *When* `Build` and `Run` run, *Then* it works against the test sshd.
- Proxied alias uses `ssh -W` through `ProcessConn`.
  - *Given* an alias with `proxyjump`, *When* `Build` runs, *Then* the spawned argv is exactly `ssh -W <hostname>:<port> -- <alias>` (no shell), and the final key is verified by our callback.
**Files**: `server/services/remote/factory_sshconfig.go`, `session/cmdtransport/dial.go`
##### Task 6.1.2a: Factory (M)
##### Task 6.1.2b: `ssh -W` proxy dial reuse (S)
- Validates: R3, R14.

#### Story 6.1.3: Final-hop trust and warnings
**Acceptance Criteria**:
- Pin the final hop (for `ProxyJump` and `ProxyCommand` alike; the UI shows no argv preview or "trust is the command's" note for an alias).
  - *Given* a proxied alias, *When* the first connect occurs, *Then* the trust prompt names the final `hostname:port` and "reached through <proxy>"; a key change on the jump host does not prompt.
- `StrictHostKeyChecking no` is a visible warning, not honored.
  - *Given* that directive, *When* Test runs, *Then* `ProbeReport` has a warn step and TOFU still enforces.
**Files**: `session/sshremote/known_hosts.go`, `server/services/remote/remote_service.go`
##### Task 6.1.3a: Known-hosts keying and prompt text (S)
##### Task 6.1.3b: Warnings (S)
- Validates: R14, R3.

#### Story 6.1.4: List and resolve RPCs
**Acceptance Criteria**:
- Explicit selection only.
  - *Given* `ResolveSSHAlias{alias:"dev-box"}` from the form after the user picked it from the parsed list, *Then* it resolves; *Given* a free-typed hostname never selected from the list (Enter with no highlighted item included), *Then* no `ssh -G` is spawned.
**Files**: `proto/session/v1/remote.proto`, `server/services/remote/sshconfig_rpc.go`
##### Task 6.1.4a: RPCs (M)
- `ResolveSSHAlias` requires an authenticated caller and the `ssh_config_remotes` flag (ADR-005 item 2), because `ssh -G` can run `Match exec`; `ssh_config_path` is not a request field and not a per-remote field (one global config/env setting, ADR-005 item 2).
- Validates: R3, R8.

#### Story 6.1.5: UI
**Acceptance Criteria**:
- Combobox and Resolved summary.
  - *Given* aliases `dev-box` and `ci-box`, *When* the user types `de`, *Then* `dev-box` is offered (ARIA 1.2 combobox) and the Resolved block shows host, port, user, identity, "reached via", and unsupported warnings.
**Files**: `web-app/src/components/settings/SshAliasFields.tsx`, tests
##### Task 6.1.5a: Alias fields (M)
- Validates: R3, R20.

#### Story 6.1.6: `work config-ssh` compatibility (fixture only)
**Acceptance Criteria**:
- Documented block shape resolves.
  - *Given* a fixture `Host <workspace>.work` with `ProxyCommand <wrapper> ssh --stdio <workspace>` per the wrapper's help text, *When* the canned `ssh -G` output is parsed and built, *Then* the dial argv is `ssh -W ... -- <alias>` and the test is labeled "unobserved against a real generated block".
**Files**: `session/sshconfig/testdata/config_ssh_wildcard.txt`, `session/sshconfig/resolve_test.go`
##### Task 6.1.6a: Fixture test (S)
- Validates: R3, R10 (flagged as unobserved).

---

## Phase 7: Verification and rollout

### Epic 7.1: Observability, hermetic e2e, owner run

#### Story 7.1.1: Observability
**Acceptance Criteria**:
- Metrics and logs exist and exclude stdout.
  - *Given* a failing probe on a helper wrapper that prints secrets to stdout, *When* logs are captured, *Then* no secret substring appears and `remote.probe{step="stdout_clean",result="fail"}` incremented.
**Files**: `session/cmdtransport/metrics.go`, `server/services/remote/startup_warn.go`
##### Task 7.1.1a: Metrics, startup WARN (S)
- Includes a probe-cooldown counter. Validates: R16.
##### Task 7.1.1b: R9 content gate (XS)
- CI check (script under `tools/`) that greps `project_plans/remote-command-transport/`, new Go files and docs for company hostnames and names; allows the `<wrapper>`/`<workspace>` placeholders. Validates: R9.

#### Story 7.1.2: Hermetic end to end
**Acceptance Criteria**:
- Session create on a fake-wrapper remote.
  - *Given* the repo's test sshd (`tests/e2e/sshd/main.go`) behind a helper wrapper, *When* `CreateSession` targets the remote, *Then* worktree, tmux session and an approval round-trip succeed, with the path chosen by the gate.
- Direct remotes unchanged.
  - *Given* the existing `sshtransport`/`sshremote` suites, *When* run, *Then* all pass unchanged.
**Files**: `server/services/sessioncreate/remote_command_integration_test.go`, `tests/e2e/sshd/main.go`
##### Task 7.1.2a: Integration test (M)
- Validates: R1, R4, R6.

#### Story 7.1.3: Owner real run and rollout
**Acceptance Criteria**:
- Real run recorded.
  - *Given* a running `<workspace>` and the flag on, *When* the owner creates a session from the UI, *Then* worktree, tmux, terminal stream and an approval work, and the result (including wall time of session creation) is added to the how-to.
**Files**: `docs/how-to/add-a-command-remote.md`, `project_plans/remote-command-transport/implementation/owner-run-checklist.md` (checklist only, produced by Task 7.1.3a)
##### Task 7.1.3a: Checklist (XS)
##### Task 7.1.3b: Flag-default review note (XS)
- The checklist's first step states the prerequisite: `require_local_auth` on (or the `:8444` listener) to add the remote from the UI, or a hand-edited remote plus `stapler-squad remote trust <name>` for `stdio`. Wall-clock blocker: owner run. Validates: R1, R10, R17.

---

## Validation Matrix

| Req | Covered by (stories) | Test type |
|---|---|---|
| R1 | 4.1.1, 4.1.2, 7.1.2, 7.1.3 | integration + owner run |
| R2 | 3.1.1, 4.1.1, 5.1.1, 5.1.2, 5.1.4 | unit, e2e |
| R3 | 6.1.1-6.1.6 | unit, fixture |
| R4 | 1.1.4, 2.1.0-2.1.5, 3.2.1, 7.1.2 | existing suites, assertions unchanged (constructor call sites updated) |
| R5 | 4.0.2, 4.2.1, 4.2.4, 4.2.6 | contract tests with helper wrapper |
| R6 | 2.1.3, 4.1.3, 4.2.5, 7.1.2 | unit + integration |
| R7 | 4.0.1, 4.0.3, 4.2.2 | unit with fake clock |
| R8 | 1.1.1, 1.2.2, 1.2.3, 3.1.1, 5.1.2, 6.1.1, 6.1.4 | reflection guard, unauthenticated-caller tests, unit |
| R9 | 0.1.2b, 5.2.1, 7.1.1b | grep gate in CI check |
| R10 | 0.1.x, 4.0.2, 4.2.4, 4.2.7, 6.1.6, 7.1.3 | spike + owner run |
| R11 | 1.1.2, 4.2.1, 4.2.4 | unit |
| R12 | 1.1.2, 1.1.3, 4.0.2, 4.0.3, 4.2.1, 4.2.5 | goleak, unit |
| R13 | 1.1.3, 3.2.x, 4.2.2, 4.2.7 | unit |
| R14 | 3.2.2, 6.1.2, 6.1.3 | unit |
| R15 | 1.1.1, 2.1.1, 3.1.1, 5.1.1 | table tests |
| R16 | 7.1.1 | unit |
| R17 | 1.2.1, 1.2.3, 2.1.4, 4.2.6, 5.1.3 | unit, golden |
| R18 | 2.1.2b, 4.2.3 | unit |
| R19 | Stage ordering section, 0.1.3 | review |
| R20 | 5.1.x, 5.2.1 | e2e, docs-coverage |

All new Go tests call `t.Parallel()`; no real sleeps (fake clocks, helper processes, in-process `x/crypto/ssh` server); no `t.Setenv`.

---

## Effort estimate

Weights: fresh input 1, cache write 1.25, cache read 0.1, output 5. Assumed mix for implementation runs: 12% output, 55% cache read, 8% cache write, 25% fresh, giving about 1.0 CU per raw token (INFERRED, no calibration source yet). Class midpoints: XS 20k, S 55k, M 130k raw tokens. Recomputed in the Phase 3 repair pass after the registry, seam, caller fence, limiter move and Path A costs were corrected (the earlier Path A total wrongly excluded the registry).

| Story | Tasks | Class | Raw tokens | Output share | CU | Blocker |
|---|---|---|---|---|---|---|
| 0.1.1 | 2 | M+XS | 150k | 12% | 150k |  |
| 0.1.2 | 2 | XS+XS | 40k | 8% | 40k | owner run |
| 0.1.3 | 1 | S | 55k | 8% | 55k | owner approval |
| 1.1.1 | 3 | S+S+S | 165k | 12% | 165k |  |
| 1.1.2 | 2 | M+S | 185k | 12% | 185k |  |
| 1.1.3 | 1 | S | 55k | 12% | 55k |  |
| 1.1.4 | 1 | S | 55k | 8% | 55k |  |
| 1.2.1 | 2 | S+S | 110k | 12% | 110k |  |
| 1.2.2 | 1 | S | 55k | 12% | 55k |  |
| 1.2.3 | 2 | M+S | 185k | 12% | 185k |  |
| 2.1.0 | 2 | M+M | 260k | 12% | 260k |  |
| 2.1.1 | 1 | S | 55k | 12% | 55k | Path B / A' only |
| 2.1.2 | 2 | M+M | 260k | 12% | 260k |  |
| 2.1.3 | 3 | M+M+S | 315k | 12% | 315k |  |
| 2.1.4 | 5 | M+M+S+S+S | 425k | 12% | 425k |  |
| 2.1.5 | 1 | XS | 20k | 8% | 20k | smoke gate |
| 3.1.1 | 3 | S+M+M | 315k | 12% | 315k |  |
| 3.2.1 | 1 | M | 130k | 12% | 130k |  |
| 3.2.2 | 2 | M+S | 185k | 12% | 185k |  |
| 4.0.1 | 2 | S+S | 110k | 12% | 110k | Path B / A' only |
| 4.0.2 | 1 | S | 55k | 12% | 55k |  |
| 4.0.3 | 2 | M+S | 185k | 12% | 185k |  |
| 4.0.4 | 3 | S+M+S | 240k | 12% | 240k |  |
| 4.1.1 | 4 | M+M+S+S | 370k | 12% | 370k | spike |
| 4.1.2 | 2 | S+M | 185k | 12% | 185k | spike |
| 4.1.3 | 2 | S+M | 185k | 12% | 185k | spike |
| 4.2.1 | 3 | M+M+S | 315k | 12% | 315k |  |
| 4.2.2 | 3 | M+S+M | 315k | 12% | 315k | only if 4.2.7 over budget |
| 4.2.3 | 1 | M | 130k | 12% | 130k |  |
| 4.2.4 | 2 | S+S | 110k | 12% | 110k |  |
| 4.2.5 | 3 | M+S+S | 240k | 12% | 240k | spike (socat) |
| 4.2.6 | 1 | S | 55k | 12% | 55k |  |
| 4.2.7 | 2 | XS+XS | 40k | 8% | 40k | owner real run |
| 5.1.1 | 2 | M+M | 260k | 15% | 260k |  |
| 5.1.2 | 2 | S+M | 185k | 15% | 185k | owner wording |
| 5.1.3 | 1 | S | 55k | 15% | 55k | owner Q |
| 5.1.4 | 1 | M | 130k | 12% | 130k |  |
| 5.2.1 | 1 | S | 55k | 20% | 55k | owner Q |
| 6.1.1 | 3 | M+S+S | 240k | 12% | 240k |  |
| 6.1.2 | 2 | M+S | 185k | 12% | 185k |  |
| 6.1.3 | 2 | S+S | 110k | 12% | 110k |  |
| 6.1.4 | 1 | M | 130k | 12% | 130k |  |
| 6.1.5 | 1 | M | 130k | 15% | 130k |  |
| 6.1.6 | 1 | S | 55k | 12% | 55k |  |
| 7.1.1 | 2 | S+XS | 75k | 12% | 75k |  |
| 7.1.2 | 1 | M | 130k | 12% | 130k |  |
| 7.1.3 | 2 | XS+XS | 40k | 8% | 40k | owner real run |

Counts (recounted with `grep` on this file after the final re-review fixes): 13 epics, 47 stories, 90 tasks (were 47 and 89 before: Story 4.1.4 became Story 4.0.4 with Task 4.1.1e folded in as Task 4.0.4a, a net +1 task counting Task 4.1.2b, agent / identity-file auth; every story row's task classes were re-derived against its raw tokens). Path-conditional: Epic 4.1 (Path A, A', A-D), Epic 4.2 (Path B; its Story 4.2.2 only if the Story 4.2.7 checkpoint is over budget), Story 4.0.1 (Path B and A'), Stories 4.0.2, 4.0.3 and 4.0.4 (every path; under Path B Story 4.0.4 serves stage 2 `sshconfig` remotes), Story 2.1.1 (Path B and A'), Task 4.1.3b (A' only; under Path B Task 4.2.5a carries the bridge once, so Path B is not understated).

- Raw sum, all stories: 7,335k (was 7,205k: Story 4.0.4 now 240k with the needs-trust task, Story 4.1.4's 185k removed, Story 4.1.1 down 55k, Task 4.1.2b adds 130k; earlier growth: +260k Story 2.1.0, +20k Story 2.1.5, +55k Story 4.0.2, +185k Story 4.0.3, +40k Story 4.2.7, +75k Task 4.1.1b raised from S to M). Which stories each path executes:

| Path | Executes | Raw tokens | CU (x1.75) |
|---|---|---|---|
| A (streamlocal accepted) | all except Epic 4.2, Story 4.0.1, Story 2.1.1 and Task 4.1.3b | about 5,835k | about 10.2M |
| A-D (approvals degraded) | Path A plus the shared degrade Task 4.2.5b | about 5,890k | about 10.3M |
| A' (bridge approvals) | all except Epic 4.2 (keeps 2.1.1, 4.0.1, 4.1.3b); the degrade branch is a small addition | about 6,130k | about 10.7M |
| B / B-D, pool built (checkpoint over budget) | all except Epic 4.1 (keeps Story 4.0.4) | about 6,595k | about 11.5M |
| B / B-D, no pool (checkpoint within the 60 s budget) | the row above minus Story 4.2.2 (315k) | about 6,280k | about 11.0M |

- Verification multiplier x1.75 (per-story review, 6-verify, CI reruns). All-stories CU about 12.8M. Size band: Large (3-15M). Informational only; treat each path figure as a floor, since the 1 CU per raw token mix and the 1.75 multiplier are INFERRED and the S/M midpoints are unvalidated.
- **Critical path in agent waves (INFERRED)**. Epic 2.1 does not wait for the gate, but it is now a serial landing sequence. Path A about 10 waves: W1 (0.1.1, 1.1.x, 1.2.x, 2.1.0) -> W2 (2.1.2 and 2.1.3 authored in parallel, merged in order) -> W3 (2.1.4, then the 2.1.5 smoke gate; gate recorded, owner) -> W4 (3.1.1, 3.2.1, 4.0.3) -> W5 (3.2.2, 4.0.2, 5.1.1) -> W6 (4.1.1) -> W7 (4.1.2, 4.1.3, 4.1.4, 6.1.1) -> W8 (5.1.2, 5.1.3, 5.1.4, 6.1.2, 6.1.4) -> W9 (6.1.3, 6.1.5) -> W10 (7.1.x). Path B about 13 waves: adds 2.1.1 before 2.1.2/2.1.3, 4.0.1 beside 3.x, then the slice 4.2.1 + 4.2.4 + 4.2.6 -> the 4.2.7 owner checkpoint -> 4.2.2 (only if over budget) -> 4.2.5 with 4.2.3 in parallel, and 5.1.2 waiting on the 4.2.4 probe. Epic 5.1 Test-connection stories wait on the 4.x probes; 5.1.1 needs only Epic 3.1.
- **Overrun checkpoint**: if spend on completed stories exceeds the table by more than 25%, pause and report the delta and cause (informational). Re-check after Epic 2.1 (its three PRs and the 2.1.5 gate) and after Epic 4.x, the two riskiest blocks.
- **Wall-clock blockers**: (1) owner starts the workspace and runs the spike (Task 0.1.2a), owner Tyler, ideally early and in parallel with Phases 1-2; under Path B also the Story 4.2.7 checkpoint run; if there is no result at the end of Phase 2 the agent stops and asks (ADR-001 default); (2) trust-model wording, owner Tyler; (3) owner decisions listed under Unresolved Questions; (4) owner real end-to-end run after stage 1 (Task 7.1.3a-b) and CI soak for tmux/approval paths; (5) human review latency on PRs. The blockers, not code, set the calendar.
- Basis: bands and weights INFERRED; recalibrate after the first implementer run.
