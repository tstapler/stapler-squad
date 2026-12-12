# Research: Feature Landscape — remote-command-transport

Confidence labels: VERIFIED = opened in this repo or ran a command; INDUSTRY = from prior knowledge of the tools, not re-fetched this session (re-verify before citing in an ADR); UNVERIFIED = needs measurement.

Placeholders used: `<wrapper>` (the operator's command, e.g. a Coder-style `<wrapper> ssh <workspace> --`), `<workspace>`, `<remote>`.

## 1. How SSHRunner is consumed today (VERIFIED by grep)

Files naming `SSHRunner` (non-test): `session/sshtransport/{ssh_runner,ssh_pool,ssh_runner_backoff}.go`, `session/pane/io.go:63`, `session/proccontract/execution_target.go:100` (`RemoteExecutionTarget` holds a concrete `*sshtransport.SSHRunner`), `session/gitwiring/wiring.go:23` (asserts `backend.Runner`), `session/git/remote_worktree.go`, `session/git/backend/cli/cli.go`, `session/tmux/{remote_env,tmux_session_start}.go`, `session/sshremote/{health_prober,approval_relay,known_hosts}.go`, `server/services/remote/remote_service.go:656-665`, `server/services/sessioncreate/{create,remote}.go:181`, `server/services/session_service.go`, `server/server.go`, `server/services/approvals/approval_handler.go`, `tests/e2e/sshd/main.go`.

Consequences for design:

- **Concrete-type coupling is the main seam problem.** `pane/io.go:63` type-asserts `remote.Runner().(*sshtransport.SSHRunner)` and errors otherwise; `RemoteExecutionTarget` and `RemoteHealthProber` store `*SSHRunner`. A command transport needs these to depend on an interface (Run, RunStdout, Start, StartPty, IsRemote) defined at the consumer, with `SSHRunner` and a new command runner as the two implementations (satisfies the repo's "two implementations" interface rule).
- **Method surface** (`ssh_runner.go`): `Run` (:423), `Start` (:484, returns stdin, stdout, wait), `SSHPtyFactory.StartPty` (:584, resize via `sshPtySession.Resize`), `Dial` (:287), `IsRemote` (:278). `buildRemoteCommand(dir, name, args)` (:695) builds a shell string with `shellQuote`; the command transport reuses this string and appends it as the final argv element after the prefix.
- **Pool coupling.** `SSHClientPool` shares one `*ssh.Client` per remote with refcounts and backoff/circuit-breaker (`ssh_runner_backoff.go`). The health prober's liveness check is `runner.Run(ctx, "", "true")` (`health_prober.go:~326`). A command transport has no pool; per-command process start replaces channel-open.
- **No-PTY assumption is baked in.** `tmux_session_start.go:395-425` documents that `Run` never requests a PTY and `tmux new-session -A` fails over a non-PTY channel with "open terminal failed: not a terminal"; `EnsureRemoteSession` does has-session, create, recheck. A wrapper that allocates a tty for non-interactive commands (or not) changes which branch is hit; the race-recheck logic must still hold.
- **Approvals** ride `direct-streamlocal@openssh.com` on the same `*ssh.Client` (ADR-003, `project_plans/ssh-remote-workspaces/decisions/ADR-003-...md`). No such channel exists over a wrapper process; this is the one capability that cannot be ported by a runner swap.
- **Test-connection** in `server/services/remote/remote_service.go` (comment at :196, :568) deliberately bypasses the shared pool and runs its own dial; the command kind needs its own probe path with the same "does not share state with live sessions" property.

## 2. Industry landscape

| Tool | Mechanism | Lesson for this design |
|---|---|---|
| VS Code Remote-SSH (INDUSTRY) | Shells out to system `ssh`; honors `~/.ssh/config` including `ProxyCommand`/`ProxyJump`; `remote.SSH.path` and a per-host config; installs a server on the remote | Config-by-alias is the expected UX (stage 2). Orphaned remote server processes and "wrapper not found on PATH" are its top support issues. |
| Coder (INDUSTRY) | `coder config-ssh` writes `Host coder.<workspace>` entries whose `ProxyCommand` is `coder ssh --stdio <workspace>`; `coder ssh` also usable directly; JetBrains/VS Code gateways use the same entries | The `ProxyCommand` form is a stdio-bridge into a real sshd on the workspace. If the wrapper offers a `--stdio`-style mode, a Go `ssh.Client` over that pipe would restore pooling, TOFU and `streamlocal` approvals, and would make "command transport" unnecessary for that wrapper. This is the highest-value thing to measure. |
| `gh codespace ssh` (INDUSTRY) | Wraps system `ssh` through a tunnel; `gh cs ssh --config` emits ssh_config stanzas with a `ProxyCommand` | Same pattern: wrapper offers both exec and config emission. Autostart of a stopped codespace happens inside the command. |
| `gcloud compute ssh` (INDUSTRY) | Builds and runs system `ssh`; `--tunnel-through-iap` adds a `ProxyCommand`; manages keys and host-key aliases (`compute.<id>`) | Host-key pinning is keyed by an alias, not the proxy hop — the stage 2 "pin the final hop" requirement. `--dry-run` prints the command for inspection. |
| Teleport `tsh ssh` (INDUSTRY) | Certificate-based; host verification via cluster CA, not known_hosts; `tsh config` emits ssh_config | Trust is delegated entirely to the wrapper and its CA; matches this feature's "trust delegated to wrapper" model. Short-lived certs mean auth-expiry is the normal failure mode, not the exception. |
| Emdash / cmux (from `ssh-remote-workspaces/research/features.md` §1) | SFTP / scp over an existing ControlMaster connection; browser panes through the remote | Both reuse an already-authenticated connection rather than re-auth per operation. A command transport pays auth/tunnel per command unless the wrapper multiplexes. |

## 3. Edge cases and failure modes the design must handle

Status of wrapper behavior is UNVERIFIED: `<wrapper> ssh --help` hung past a 120 s timeout in this session (probably an auth or network prompt), so nothing below about its stdin, exit-code, tty or stderr behavior has been measured. Measure with a timeout and `< /dev/null` before the ADR.

| Failure mode | Handling to specify |
|---|---|
| Wrapper not on PATH of the stapler-squad service | The service (launchd/systemd) has a minimal PATH, unlike the operator's shell. Resolve with `exec.LookPath` at save and at Test-connection; show the resolved absolute path; offer an absolute-path prefix. Error text names PATH, not "connection failed". |
| Wrapper auth expired (SSO/cert) | Wrapper likely prompts on a tty or exits non-zero with a message on stderr. Must run with no tty and closed stdin so it fails fast instead of hanging; classify as `auth-required` (distinct from `unreachable`), surface the wrapper's stderr tail, and do NOT retry in a tight loop (reuse backoff/circuit-breaker semantics). Health prober state `Disconnected` with reason. |
| Workspace stopped / autostart | The wrapper may start the workspace (long first command, tens of seconds to minutes) or fail. Use a separate, longer first-connect timeout than steady-state probe timeout; the Test-connection button needs a progress state ("waking workspace"); decide whether autostart is allowed (a session create on a stopped workspace silently costing money/time). |
| Stdout noise (banners, MOTD, status lines) | Corrupts `RunStdout`/git `-z` parsing. Mitigation options: a sentinel handshake (`echo <nonce>` then payload), or discard bytes up to a start marker on every command; at minimum Test-connection runs a clean-output check and warns. stderr kept separate. |
| Concurrent process limits | Bounded limiter per remote (requirements NFR); queue with context cancel; metric for in-flight and waiting. Also the remote side: sshd `MaxStartups`/per-user process caps, and the wrapper's own rate limits or per-call auth cost. |
| Orphaned remote processes | Killing the local wrapper process may not signal the remote command (no pty, no SIGHUP). Options: run remote commands under `timeout`/a process group with a stdin-EOF watcher; long-lived `Start` streams wrap the remote command so stdin close terminates it; tmux sessions are intentionally long-lived and must NOT be killed with the stream. Add an orphan sweep on connect (existing reconciliation need, `ssh-remote-workspaces/research/features.md` §4.2). |
| PTY / resize | Wrapper may allocate a tty only for interactive shells, may not propagate SIGWINCH. Fallback: tmux resize via `tmux resize-window`/`refresh-client -C` as a command instead of PTY resize. |
| Exit code fidelity | If the wrapper collapses remote exit codes to 0/1, `has-session` checks in `EnsureRemoteSession` mis-classify. Probe with `exit 7`; if lossy, encode status in output (`; echo __rc=$?`). |
| Partial/oversized output and cancellation | Context cancel must kill the process group, reap, and close pipes; no goroutine leak (wrap with goleak in tests). |
| Env propagation | `session.Setenv` needs sshd AcceptEnv (`cli.go:142` comment); over a command transport env must go in the remote command string (`env K=V ...`), already the established contract. |
| Wrapper version drift / flag changes | Pin nothing; run a capability probe at Test-connection and record result; show wrapper `--version` output. |
| Credential/secret leakage | Never log argv expansions that include tokens; log remote name, kind, exit code, duration only (matches observability requirement). |
| Feature flag off with saved command remotes | Refuse at connect with explicit message; remote still listed, marked disabled. |

## 4. Test-connection UX

- Steps shown, not one spinner: (1) wrapper found at `<path>`; (2) command ran (auth ok, workspace awake); (3) stdout clean; (4) exit code round-trips; (5) `base_path` exists; (6) `tmux` and `git` present with versions; (7) approval channel available (yes/no, with consequence "approvals will not work").
- Each step fails with a named cause and a one-line fix. Show the wrapper's stderr tail (bounded, scrubbed).
- Show the exact argv that will run (placeholders expanded) so the operator can paste it in a terminal; this is the cheapest debugging aid and mirrors `gcloud --dry-run`.
- Timeout distinct from failure ("still waking workspace after 60 s").
- Probe path must not touch the shared pool (as today).

## 5. Trust-model messaging

- Direct kind: "Host key pinned by stapler-squad on first use (fingerprint shown)."
- Command kind: "stapler-squad does not verify the host. Identity and encryption are provided entirely by `<wrapper>`; anyone who can change this command can run code on the remote." Show it in the dialog at save time, not only in docs, and require an explicit acknowledgment checkbox the first time.
- Command prefix is operator-supplied, argv array, never from a request or a remote (requirements). Placeholders substituted only from a validated name charset; reject leading `-` and any whitespace/shell metacharacters; no `sh -c` on the local side.
- Command-remote configs are code-execution config: restrict editing to the authenticated local operator path and exclude them from federation/sync and from MCP create/update tools.

## 6. Approval relay options (needs decision, not measured)

1. **Stdio bridge, if wrapper supports it**: use `<wrapper> ... --stdio`-style ProxyCommand to build a real `*ssh.Client`; keeps ADR-003 unchanged. Depends on workspace sshd and a key the app can use (the requirements say that is exactly what is unavailable, so verify).
2. **Second long-lived wrapper process** running a remote socket bridge (`socat`/`nc -U`) to the approval Unix socket. Needs a remote dependency; one extra process per remote; liveness tied to the stream.
3. **Remote agent polls / local pulls**: local runs `cat`/`tail -F` of the approval spool file through the existing `Start` stream; no socket, no remote dependency beyond coreutils, and fits the "`Start` streaming API" seam. Probably the smallest change; response written back via a `Run` that appends to a reply file the hook waits on.
4. **Ship stage 1 without approvals** and mark it clearly in the UI (agents then need pre-approved permissions).

Recommendation to carry into the ADR: prototype option 3 first (no new dependency), keep option 1 as the preferred outcome if measurement shows the wrapper has a stdio mode.

## 7. Owner's unstated needs (INFERRED)

- **It must keep working across the wrapper's re-auth cycle** with a clear "re-auth needed" state and a one-click "run this in a terminal" hint, not silent session breakage.
- **Cost of waking the workspace** (time, quota) is visible before a session starts on a stopped one.
- **No secrets or company identifiers in the repo or config exports**; remotes with command prefixes should be easy to keep out of any shared/exported settings.
- **Parity with the existing per-remote status indicator** (connected/reconnecting/disconnected + reason) and orphan cleanup, since the workspace is long-lived and shared across sessions.
- **Stage 2 value for the same operator**: `<wrapper>`'s config-emitting subcommand output (ssh_config with `ProxyCommand`) should work by alias; this may make stage 1 redundant for wrappers that provide it, so measure first and consider re-ordering only with the owner's consent (stage order is owner-fixed).
- **Escape hatch**: ability to see/copy the exact command, and a per-remote concurrency cap override.

## 8. Measurement checklist before the ADR (UNVERIFIED items)

Run each with a hard timeout, stdin from `/dev/null` unless testing stdin: stdin pipe of 10 MB binary round trip; `exit 7` code fidelity; stderr separation; tty allocation with and without a `-T`-style flag; stdout banner on a cold start; behavior on a stopped workspace; kill of local process vs remote process survival; N parallel invocations (N = 4, 16) latency and failure rate; whether a stdio/ProxyCommand mode exists.
