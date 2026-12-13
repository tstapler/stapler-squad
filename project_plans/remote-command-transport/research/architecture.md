# Architecture research: remote-command-transport

**Scope**: how a remote reaches each consumer today, the minimal seam a command transport must satisfy, package placement, the approval relay without `direct-streamlocal`, config/proto shape, and tech-debt disposition.
**Confidence labels**: VERIFIED = opened in this worktree; INFERRED = reasoned, not run. Line numbers are from the worktree at `f6b798896`. No command was executed against a real wrapper; wrapper behavior (stdin, tty, exit codes) belongs to the measurement research, not this file.

## 1. How a remote reaches each consumer today

```
config.RemoteConfig{name,host,user,base_path,identity_ref}      config/types.go:830 (list on Config: config/config.go:318, RemoteByName :874)
   |
   +-- server/services/remote  (RemoteService, BuildRemoteHealthProber)
   |      TestRemoteConnection: sshtransport.DialFresh + knownHosts.HostKeyCallback     remote_service.go:94-101
   |      BuildRemoteHealthProber: builds SSHTarget+ssh.ClientConfig, NewSSHRunner      remote_service.go:629-666
   |      called from server/server.go:874 with sshtransport.DefaultSSHClientPool()
   |
   +-- server/services/sessioncreate/remote.go  (session creation)
   |      resolveRemoteTarget -> proccontract.RemoteTarget (copies Host/User/BasePath/IdentityRef)   :344-355
   |      ResolveDialIdentity (keystore + known_hosts) -> SSHTarget + ssh.ClientConfig -> NewSSHRunner -> runner.Dial   :170-186
   |      NewRemoteApprovalRelay(h.d.SSHClientPool(), h.d.PermissionHandler(), ...)    :314
   |
   +-- session/sshtransport  (leaf; imports only tmux + log + x/crypto/ssh + creack/pty; .golangci.yml:651)
   |      SSHClientPool (ssh_pool.go:76): GetOrDial, Subscribe(:118), Evict(:393), Peek(:416), Release*
   |      SSHRunner (ssh_runner.go:158): IsRemote(:278), Dial(:287), Run(:423), Start(:484)
   |      SSHPtyFactory (ssh_runner.go:563): reads runner.client/newSession/pool/target directly (same package)
   |
   +-- session/proccontract/execution_target.go
   |      RemoteExecutionTarget{target, runner *sshtransport.SSHRunner}                :100, ctor :109, Runner() :119
   |      LocationFor(...) hands t.Runner() to git as backend.RepoLocation.Remote       (below :140)
   |
   +-- session/git/backend  Runner (location.go:58) / StdoutRunner (:68)
   |      cli backend: runner.(StdoutRunner) type-switch, else combined-output + noise strip   cli/cli.go:128
   |      session/gitwiring/wiring.go:23 asserts (*sshtransport.SSHRunner)(nil) satisfies backend.Runner
   |
   +-- session/pane/io.go:63  Terminal.GetPTYSession
   |      remote.Runner().(*sshtransport.SSHRunner) type assertion, then sshtransport.NewSSHPtyFactory(sshRunner)   :63-79
   |
   +-- session/sshremote
          known_hosts.go: TOFU store; aliases sshtransport.ErrUnknownHostKey/HostKeyFingerprint (:39,:44)
          health_prober.go: holds *SSHClientPool + *SSHRunner (:103-104); liveness = runner.Run(ctx,"","true") (:329);
                            pool.Subscribe (:199), pool.Evict (:287), pool.Peek (:289)
          approval_relay.go: holds *SSHClientPool (:221); pool.Subscribe (:435); client.DialContext(ctx,"unix",socketPath) (:555)
```

Remote-side half of approvals (VERIFIED, `server/services/approvals/hook_injector.go:247`): the injected hook runs on the remote, not a curl to localhost. It `socat`-**listens** on a Unix socket (`UNIX-LISTEN:<path>,unlink-early,mode=0600`), writes the token and request there, and prints the reply. The local relay is the *connecting* side, polling `direct-streamlocal` to that path. So a remote-side `socat` is already a dependency of remote approvals; a command transport adds no new remote dependency if it reuses it.

### Concrete type vs interface, per consumer

| Consumer | Takes | Citation |
|---|---|---|
| git backend | `backend.Runner` (+ optional `StdoutRunner`) interface; SSHRunner has **no** `RunStdout`, so remote git uses the combined-output fallback | location.go:58-70, cli.go:128 |
| tmux/session lifecycle, `remote_worktree.go` | `tmux.CommandRunner` interface | session/tmux/command_runner.go:59-75; remote_worktree.go:34 |
| `RemoteExecutionTarget` | **concrete** `*sshtransport.SSHRunner` field and ctor arg (exposes it as the interface only through `Runner()`) | execution_target.go:100,109 |
| PTY attach | **concrete**, via type assertion in `GetPTYSession`; the factory ctor takes `*SSHRunner` | pane/io.go:63; ssh_runner.go:568 |
| health prober | **concrete** `*SSHRunner` and `*SSHClientPool` | health_prober.go:103-104,147-148 |
| approval relay | **concrete** `*SSHClientPool` (needs `*ssh.Client` for streamlocal) | approval_relay.go:221,356 |
| session creation, `BuildRemoteHealthProber`, `TestRemoteConnection` | construct SSH types directly (the factory sites) | remote.go:175-182; remote_service.go:94,629-666 |
| `gitwiring` | compile-time assertion only | wiring.go:23 |

`tmux.CommandRunner` and `tmux.RemotePtyFactory` (`session/tmux/pty.go:47`) are **already** the consumer-side seams for the exec and PTY paths. The concrete-type leaks are exactly four: the `RemoteExecutionTarget` field, the `pane/io.go` assertion, the health prober, and the approval relay. Everything else is construction.

### Methods consumers call on `*SSHRunner`

- `Run(ctx, dir, name, args...) ([]byte, error)` (combined stdout+stderr): git, tmux, health probe, hook-settings read/write.
- `Start(ctx, dir, name, args...) (stdin, stdout, wait, err)`: tmux control mode, `git cat-file`-style streaming, `InjectHookConfigRemote`.
- `IsRemote() bool`: the single "is remote" predicate.
- `Dial(ctx) error`: only `sessioncreate/remote.go:182` and tests (eager connect + host-key check).
- Unexported, used only by `SSHPtyFactory` in-package: `client()`, `newSession()`, `pool`, `target`. These are why PTY cannot be reimplemented outside `sshtransport` without a new port.
- Not implemented: `RunStdout`. A command transport should implement it (stderr genuinely separate), which is an improvement for git `-z` parsing, but the `*exec.ExitError{Stderr}` contract (location.go:62-67) must hold on non-zero exit.

## 2. Minimal interface and where the seam goes

Three small ports, each defined where consumed, each with exactly two implementations (SSH, command) plus the existing fakes:

1. **Exec**: `tmux.CommandRunner` (exists). Optional `backend.StdoutRunner` (exists). No change.
2. **PTY**: `tmux.RemotePtyFactory` (exists). Change: `RemoteExecutionTarget` carries it (`PtyFactory() tmux.RemotePtyFactory`) so `pane/io.go` stops asserting `*SSHRunner`. The target field becomes `tmux.CommandRunner` (drops the `sshtransport` import from `proccontract`, which is a layering improvement).
3. **Approval channel + liveness events**, consumed by `session/sshremote`:
   ```go
   // defined in session/sshremote (consumer)
   type UnixDialer interface {            // replaces *SSHClientPool in RemoteApprovalRelay
       DialUnix(ctx context.Context, socketPath string) (net.Conn, error)
       Reconnects() (<-chan struct{}, func())   // generation signal + unsubscribe
   }
   type LivenessTransport interface {     // replaces *SSHRunner + *SSHClientPool in RemoteHealthProber
       tmux.CommandRunner
       Reconnects() (<-chan struct{}, func())
       Reset()                             // SSH: Evict(current client); command: no-op
   }
   ```
   The relay's `watchReconnects` today consumes `<-chan *ssh.Client` (approval_relay.go:435-470); it only needs "a reconnect happened, wake the poll loop", so the channel element type becomes `struct{}` and `*ssh.Client` stays inside the SSH adapter. The prober's use of `Peek`/`Evict` (health_prober.go:287-289) is SSH-pool bookkeeping and moves into the SSH adapter's `Reset`.

A bundle returned by a per-kind factory carries all three:

```go
// session/remotetransport (new, imports only session/tmux and stdlib)
type Transport struct {
    Runner   tmux.CommandRunner
    Pty      tmux.RemotePtyFactory
    Approval UnixDialer      // interface shape may live here and be satisfied structurally by sshremote's port
    Probe    func(ctx context.Context) error   // eager connect/host-key check (replaces SSHRunner.Dial)
}
type Factory interface { Kind() string; Build(ctx context.Context, rc config.RemoteConfig) (Transport, error) }
```

INFERRED trade-off: to avoid an import cycle and a duplicate interface, `UnixDialer`/`LivenessTransport` are declared once in `sshremote` and `Transport` lives in the composition package (`server/services/remote`) rather than a new leaf. Go's structural typing lets both leaves satisfy the ports with no import of `sshremote`. Recommendation: **no new `remotetransport` package**; put `Transport`, `Factory` and the registry in `server/services/remote`, which already imports `sshremote` and `sshtransport` (it is the hub that builds both runners today).

### Placement per CLAUDE.md package-layout rules

- **New leaf `session/cmdtransport`** (name: the concept, not the kind). Imports: stdlib, `log`, `session/tmux` (for the interfaces and `PtySession`), `creack/pty` (local PTY around the wrapper). Never `session`, `server`, `github`, `sshtransport`. It is a sibling of `sshtransport`, never an importer of it.
- **Dependency direction preserved**: `server/services/remote` (hub/factory) -> `cmdtransport`, `sshtransport` -> `tmux`. `sshremote` depends on ports it owns. `proccontract` -> `tmux` only (loses `sshtransport`).
- **Open-closed registration**: a new `Factory` per kind, registered once at the composition root (`server/dependencies.go`, the single place naming concrete types). `sessioncreate`, `remote_service.TestRemoteConnection`, `BuildRemoteHealthProber` and `server.go:874` then call `registry.Build(rc)` instead of constructing SSH types; no `switch rc.Kind` in any of them. `sessioncreate`'s `Deps` gains a `Transports` accessor beside `SSHClientPool` (handler.go:71).
- **Shared shell-quoting**: `shellQuote`/`buildRemoteCommand` are unexported in `sshtransport` (ssh_runner.go:687,695) and the command transport needs identical `cd dir && exec name args` semantics. Move them to `session/tmux` next to `WrapRemoteCommand` (already there) rather than duplicating or importing a sibling leaf.
- **depguard**: add `isolate_cmdtransport` (`list-mode: strict`, files `**/session/cmdtransport/*.go`, not tests; allow `$gostd`, `creack/pty`, `log$`, `session/tmux$`), modeled on `isolate_sshtransport` (.golangci.yml:649-660). Add `session/cmdtransport` to the `session/sshremote` row only if `sshremote` ever imports it (it should not). Remove `session/sshtransport` from `proccontract`'s allow list (the lines near :372/:513/:1800 list it for several packages; recount with grep when editing) and from `sshremote`'s only if its import disappears (it will not; `known_hosts.go` still aliases `ErrUnknownHostKey`).
- **boundaries.txt**: add `session/cmdtransport !server` (also `!session` if the file syntax supports it; mirror `session/sshtransport !server` at boundaries.txt:23).
- **budget.txt**: new row from `go run ./tools/bzl/scoping budget --init session/cmdtransport` after the leaf exists, never hand-picked; `session/sshtransport` row is `files=3 loc=1369 imports=2` (budget.txt:8) and shrinks if shell helpers move out, so run `budget --base origin/main` and carry a `scoping-budget-raise:` line only for growth.
- **Bazel/gazelle**: `make gazelle` creates `session/cmdtransport/BUILD.bazel`; `go run ./tools/bzl/scandata -fix .` adds its `go_sources` filegroup to `//session:session_test` and `//server/services:services_test` `data` lists (rule 6 in `.claude/rules/leaf-packages.md`); never hand-edit BUILD files. A `testmain_test.go` with goleak is worth mirroring from `sshtransport`.
- **Not an EntRepository store**, so leaf-package rules about `initStores()` and `Ports{}` do not apply; the "no lasting type aliases" and "ports are consumer-side" rules do.
- **Lint hazards to check before coding**: `tools/lint/norawgitcli` already knows `sshtransport.SSHRunner` as a runner shape (analyzer.go:146); add the command runner's type so a raw `git` call on it is flagged the same way. Confirm whether a depguard/`forbidigo` rule bans `os/exec` outside `safeexec`; if so the leaf uses `safeexec.CommandContext` and the allow list gains it.

## 3. Approval relay without `direct-streamlocal`

Constraint recap: ADR-003 reuses one `*ssh.Client` and dials `unix` over it (approval_relay.go:555). The injected hook already listens with `socat` on the remote (hook_injector.go:247). A command transport has no channel layer, but it has something equivalent: a **second long-lived wrapper process that runs a socket bridge on the remote**.

**Recommended (A): per-session parked bridge.** `CommandUnixDialer.DialUnix(ctx, path)` calls `Start` on the same prefix with a remote script that waits for the hook's listener and then bridges it:

```
sh -c 'until [ -S "$P" ]; do sleep 1; done; exec socat - UNIX-CONNECT:"$P"'     # P = quoted socket path
```

The returned `net.Conn` is an adapter over the process's stdin/stdout (`Read/Write`, `Close` kills the local wrapper; deadlines via a timer that closes). The relay's existing poll loop, token check and `handleConnection` round trip (ADR-003 Addendum 1) are unchanged. Properties:

- One parked wrapper process per remote session while no approval is pending (not one per poll), which keeps the bounded-concurrency story: the limiter counts it as a held slot and the per-remote cap must leave headroom for it (cap default 4 per remote, with one reserved for approvals; INFERRED sizing).
- No new remote dependency beyond the `socat` the hook already needs. The wait loop is plain `sh`.
- Cancellation: closing the conn kills the local wrapper; whether the remote `sh`/`socat` die with it depends on the wrapper forwarding SIGHUP/closing the tunnel. Orphaned parked loops are bounded by also giving the remote script a `timeout` (reusing the hook's `remoteApprovalHookAttemptTimeoutSeconds+15` convention) and `unlink-early` already clears stale sockets. Needs the measurement agent's exit/cancel results to confirm.
- `Reconnects()` for a command transport is a local generation counter bumped when a bridge process dies unexpectedly; `ctx` cancellation from the relay's `Stop` ends it.

**Fallbacks, in order:**

- **B: spool + tail.** The hook writes the request to a file/FIFO under the per-session dir and the relay `tail -F`s it, writing the reply to a second file read by a polling hook. No `socat` dependency but needs the hook script rewritten and a second process per direction; only if `socat` is absent on workspaces.
- **C: HTTP callback over the proxy.** The remote hook `curl`s a URL the remote can reach. Requires the local server to be reachable from the workspace (it is via the trusted proxy for the owner's current federation path, but that is a different trust path and exposes the permission endpoint); reject for stage 1.
- **D: degrade.** If the bridge cannot start (no `socat`, wrapper kills the process), the remote session runs without approvals: `setupRemoteApprovalHooks` logs a clear warning and the session stays usable, and the UI shows "approvals unavailable on this remote". This makes the requirements' "smaller stage 1" risk (requirements.md:81) an explicit, tested path, not an accident.

Hook injection itself (`InjectHookConfigRemote`) already goes through `CommandRunner.Run/Start`, so it works over the command transport unchanged.

## 4. Config and proto shape

**Recommendation: explicit `kind` field, default ssh (empty string).** Inferring "command present => command kind" would make a stray `command` on an ssh remote silently flip the trust model (app-managed TOFU vs delegated) and cannot be gated by the flag at load time. An explicit kind is also what the registry keys on.

```go
type RemoteConfig struct {
    Name, Host, User, BasePath, IdentityRef string   // unchanged
    // Kind selects the transport. "" and "ssh" are the native SSH client; "command" runs Command.
    Kind    string   `json:"kind,omitempty"`
    // Command is the argv prefix for Kind=="command" (never a shell string).
    Command []string `json:"command,omitempty"`
}
```

- **Existing consumers**: `RemoteTarget`/`resolveRemoteTarget` (remote.go:344) copy the new fields so the factory has them; `Host`/`User`/`IdentityRef` are ignored for command remotes (validated empty or ignored; recommend **rejected** at save when set, so the dialog cannot imply a pin that is not enforced). `Host` stays required only for ssh. `BasePath` stays required for both.
- **Proto** (`remote.proto`): `RemoteConfigProto` and `DraftRemoteTarget` gain `string kind = 7; repeated string command = 8;` (next free numbers after `has_identity = 6`; recheck at edit time). Reply objects return `kind` so the dialog renders the right form; no secret ever involved. Existing clients that omit `kind` get ssh. Registry/feature JSON and `docs/registry` need `make registry-generate` after the proto change.
- **Placeholder grammar**: argv elements may contain `{name}` (RemoteConfig.Name) and `{base_path}` is **not** supported. The workspace identifier is a separate required value; add `Target string json:"target,omitempty"` (INFERRED need: the owner's workspace name and the remote's display name differ) exposed as `{target}`. Supported set is closed: `{name}`, `{target}`, `{user}` (only if set). Unknown placeholders and unbalanced braces are rejected at save time, not connect time. Substituted values must match `^[A-Za-z0-9][A-Za-z0-9._@:/-]*$` (no leading `-`, no whitespace, no shell metacharacters), which prevents option injection; substitution is per whole element, never concatenation across elements. `Command[0]` must be an absolute path or resolvable by `exec.LookPath` at save time; there is no shell. The remote command is appended after the prefix as one string argument built by the shared `buildRemoteCommand`, matching how `ssh host 'cd d && exec x'` is parsed; whether an explicit `--` separator is needed is a measurement question for `work ssh`.
- **Provenance**: `Command` is only ever read from `config.json` by the server and settable only via authenticated `CreateRemote`; no request path (session creation, MCP, wake) can supply or override it. `CreateRemote` is the place to enforce this and to require the flag.
- **Flag `ssh_command_remotes`** (default off): declared as a `featureflags.Spec` (pattern: server/services/flagsvc/feature_flag_specs.go:13-35; leaf-owned specs are appended at the composition root). Three enforcement points: (1) `CreateRemote`/`TestRemoteConnection` reject `kind=command` when off; (2) the registry's `Build` for kind `command` returns a typed `ErrKindDisabled` ("command remotes are disabled; enable ssh_command_remotes") so `sessioncreate` maps it to `FailedPrecondition` and the prober reports `Disconnected` with that reason instead of probing; (3) `ListRemotes` still lists saved command remotes (rollback keeps them visible) and the UI disables the kind option. This implements requirements.md:90 (saved remotes stay in config and are refused at connect time).
- **Test-connection and health**: command kind `Probe` = run prefix + `true` with a short deadline, plus a stdout-cleanliness check (output must be empty) to catch banners/MOTD early. Host-key trust and TOFU are not applicable; the Settings dialog states "trust is delegated to the wrapper; this host's key is not pinned by stapler-squad".

## 5. Concurrency, observability, failure modes (command transport)

- Per-remote semaphore in `cmdtransport` (default 4; one slot reserved for the approval bridge) bounding concurrent wrapper processes; acquisition honors `ctx`. Counter `cmdtransport.process_starts{kind,remote,result}` and gauge for in-use slots. Log lines: connect (first successful probe), command start/exit with exit code, probe failure; never stdout content.
- No connection pooling, so `SSHClientPool`'s Subscribe/Evict/refcount have no analogue; "reconnect" is a derived signal (successful probe after a failed one).
- Exit-code contract: map a wrapper non-zero exit to `*exec.ExitError` (keeping `Stderr` for `RunStdout`) so `cli.go` classification works; distinguish wrapper failure (tunnel, auth) from remote command failure only if the wrapper makes it possible (measurement).

## 6. Event-Command-Policy table

Not warranted. The new surface is a transport adapter behind existing synchronous seams with no new multi-step event flow or policy decision; the only decision logic (kind to factory, flag to `ErrKindDisabled`) is a registry lookup. A table would restate the registry.

## 7. Tech Debt Disposition

**Recommendation: Isolate via seam.** The area is a known complex one (pool, backoff, TOFU, relay, PTY all keyed to `*ssh.Client`), but the existing `tmux.CommandRunner`/`RemotePtyFactory`/`backend.Runner` seams already isolate most consumers, so the work is closing four concrete-type leaks (`RemoteExecutionTarget`, `pane/io.go`, health prober, relay) and adding a second implementation. A refactor-first pass would rewrite the SSH pool for no consumer gain; extending as-is would add `if kind == command` branches in five files and contradict the open-closed rule. Keep SSH behavior byte-for-byte (existing `sshtransport`/`sshremote` tests unchanged) and land the seam as a no-behavior-change commit before any command code.

Suggested sequence, each independently green:
1. Seam commit: `RemoteExecutionTarget` takes `tmux.CommandRunner` + `RemotePtyFactory`; `pane/io.go` uses it; `sshremote` ports (`UnixDialer`, `LivenessTransport`) with SSH adapters; move shell helpers to `session/tmux`; registry + `ssh` factory; callers use `registry.Build`. All existing tests pass.
2. `session/cmdtransport` leaf (Run, RunStdout, Start, PTY, probe, limiter) with depguard/boundaries/budget/Bazel wiring.
3. Bridge-based approval dialer; degrade path D.
4. Config/proto/flag, Settings UI, `docs/how-to`.

## 8. Open items for other research agents

- Wrapper behavior to measure: non-tty stdin piping, exit codes, stderr separation, `--` handling, tty allocation without a local tty, SIGWINCH propagation (decides whether `cmdtransport` PTY uses a local `creack/pty` around the wrapper and whether `Resize` works), whether killing the local process kills the remote command.
- Confirm `socat` presence on the target workspace (decides A vs B).
- Verify at edit time: exact `.golangci.yml` rows that list `session/sshtransport` (lines 372, 513, 1800 are three different `isolate_*` rows), whether `os/exec` is restricted outside `safeexec`, and the free proto field numbers.
