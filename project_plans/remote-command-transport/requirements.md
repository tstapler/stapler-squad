# Requirements: remote-command-transport

**Date**: 2026-12-07
**Type**: feature addition (extends ssh-remote-workspaces)
**Complexity**: 3 — system design (new transport behind an existing seam, trust-model change, two delivery stages)

## Problem Statement

A stapler-squad SSH remote is a native Go SSH client (`session/sshtransport`, `golang.org/x/crypto/ssh`) configured with `config.RemoteConfig{name, host, user, base_path, identity_ref}`: a keychain private key, a TOFU host-key flow, `host` with no port. It cannot use a wrapper such as `work ssh <workspace> --`, which tunnels through Coder with no directly reachable sshd, no key the app manages, and no port 22. The owner's dev workspace is reachable only that way, so they cannot dispatch sessions to it from the UI as a remote even though `work ssh` works in their terminal. The same limit applies to any remote that needs `ProxyCommand`, a non-default port, a jump host or an `IdentityFile` already in `~/.ssh/config`: the app asks for a hostname and a key the user's own `ssh` does not need.

## Baseline

- Federation (peer hosts) runs over HTTPS between enrolled hosts. It is separate from SSH remotes and out of scope here.
- SSH remotes: only direct `host` + `user` + keychain key + TOFU (ADR-001..004 in `project_plans/ssh-remote-workspaces`). A workspace behind `work ssh` is driven by hand (`work ssh <ws> -- ...`) and by the app running locally on that workspace.
- The owner dispatches to the workspace today through the workspace's own stapler-squad instance reached via the trusted proxy, not through a remote registered on the local instance.

## Users / Consumers

The owner (single operator) configuring remotes in Settings; the session-creation flow that resolves `RemoteTarget.remote_name`; the git backend (`session/git/backend` `Runner`), tmux/PTY streaming (`SSHPtyFactory`), the approval relay (`session/sshremote`) and the health prober, all of which currently take an `*SSHRunner`.

## Success Metrics

- Creating a session on a `work ssh` workspace from the UI works end to end: worktree, tmux, terminal stream and approvals, with no hand-entered host, user, key or fingerprint. Baseline: not possible.
- Adding a remote takes one field set (a command prefix, the workspace that fills `{target}`, and a base path) and one "Test and save" click, **provided the caller is authenticated** (see the authenticated-caller constraint: `require_local_auth` on or the `:8444` listener). On the default config (`require_local_auth` off) the UI cannot add a command-bearing remote, by design: the operator edits `config.json` and, for kind `stdio`, runs `stapler-squad remote trust <name>`. This is an accepted deviation from "one click", recorded here so verification does not fail on it.
- Session-create wall time is measured, not assumed equal to a direct remote: Path A (kind `stdio`) target is at most 2x a direct remote's session-create time on the same host; Path B (kind `command`, exec per command) has a stated limit of 60 s for session create (measured at the Story 4.2.7 checkpoint) and is expected to be slower than direct. Both thresholds are INFERRED and tuned by the owner at the checkpoint.
- A remote that resolves through `~/.ssh/config` (alias, `ProxyCommand`, `ProxyJump`, `Port`, `IdentityFile`, `User`) works by name only, with the host-key check still enforced on the final hop. Baseline: only literal `host` works.
- No regression: direct remotes behave exactly as today (existing `sshtransport` and `sshremote` tests pass unchanged).

## Size

Large (3–15M CU) — INFERRED: two stages (command transport, then SSH-config resolution), a proto/config change, UI in Settings, and tests for the stream, PTY and approval paths. Full scope is the default; this is not a gate.

**Wall-clock blockers**: owner runs a real `work ssh` remote end to end (device/workspace run) after stage 1; owner decision on the trust-model wording in the Settings dialog; CI soak for the tmux/approval paths. None of these are code.

## Constraints

- Stage order is fixed by the owner: (1) command transport, (2) SSH-config alias resolution.
- **Authenticated-caller fence (owner decision: "token or session, state limits").** Creating, updating, testing or trusting a command-bearing remote (kinds `stdio`, `command`, `sshconfig`), resolving an alias, and reading a command's argv all require the local API token (bearer) or a signed-in session, independent of `require_local_auth`; the feature flags `ssh_command_remotes` and `ssh_config_remotes` are set in the config file only and cannot be flipped through the listener. Accepted residual: an agent session that holds the token passes the fence (it can already edit `config.json`). UI prerequisite: `require_local_auth` on, or the `:8444` listener. A hand-edited `stdio` or alias remote is trusted with the CLI `stapler-squad remote trust <name>`. `acknowledge_trust` is a UX confirmation only, never authorization. Source of truth: ADR-002 item 6.
- Must fit the existing seams: `backend.Runner`/`StdoutRunner`, the `Start` streaming API, `SSHPtyFactory`, `RemoteApprovalRelay`; no per-feature forks of those callers.
- The public repo must contain no company hostnames or workspace names; examples use placeholders.
- `work ssh` "does not have full parity with standard SSH" (its own help), so what it supports (stdin piping, PTY allocation, exit codes, stderr separation) must be measured, not assumed.

## Non-functional Requirements

- **Performance SLO**: each command costs a process start plus the wrapper's own tunnel setup; no SLO beyond: a burst of concurrent session creation must not spawn an unbounded number of wrapper processes (bounded concurrency, as the SSH pool bounds dials).
- **Scalability**: one operator, a handful of remotes.
- **Security classification**: confidential (executes commands on a remote host and relays agent approvals). Kind `command` (Path B, exec per command) has no app-managed host-key pinning; trust is delegated entirely to the wrapper, and the config must make that explicit. Kind `stdio` (Path A, SSH over the wrapper's stdio) pins the host key (TOFU, fingerprint dialog or `remote trust`). Which kind ships is decided by the Epic 0 spike gate. The command prefix is operator-supplied, never taken from a request or from a remote.
- **Data residency**: no special requirements.

## Scope

### In Scope

- **Stage 1: command transport.** A remote kind whose connection is a user-set command prefix (argv, not a shell string) with placeholders (the remote name `{name}` and the workspace `{target}`, edited as the "Workspace" field), implementing `Run`, `RunStdout`, `Start` (streaming stdin/stdout), PTY start and a liveness probe by exec'ing prefix + remote command. A remote carries a kind; direct remotes are unchanged. Test-connection and health probing for the new kind. Settings UI and `docs/how-to` for adding a `work ssh` remote. A decision on how the approval relay reaches the remote agent without a `direct-streamlocal` channel.
- **Derived scope** (not in the original ask; required by the constraints above and by Phase 4 review, each traced in `implementation/plan.md`): a measurement spike and decision gate (Epic 0, ADR-001); a transport seam and per-remote cached registry so no caller branches on kind (Epic 2.1, ADR-006) with characterization tests and a direct-remote smoke gate before it lands; the authenticated-caller fence, redaction and config-only flags (ADR-002); the `stapler-squad remote trust` CLI; prober cost control for wrapper-backed remotes (minimum interval, backoff, per-probe timeout, hourly start cap) because every probe spawns the wrapper; a structured `ProbeReport` for Test connection; a bounded-concurrency limiter and stream plumbing; observability and a content gate for company names.
- **Stage 2: SSH-config resolution** for direct remotes: resolve alias, `HostName`, `Port`, `User`, `IdentityFile`, `ProxyCommand`/`ProxyJump` from `~/.ssh/config` (and `Include`), keeping TOFU/known-hosts behavior; `work config-ssh` output must work.

### Out of Scope

- Session federation between enrolled hosts (separate transport, unchanged).
- Replacing the native Go client for direct remotes; mosh; SSH agent forwarding changes; managing or generating the wrapper's own credentials.
- Auto-detecting `work` or installing it.
- Windows remotes.

## Rabbit Holes

- **Approval relay.** ADR-003 multiplexes approvals as a `direct-streamlocal@openssh.com` channel on the same `*ssh.Client`. A command transport has no such channel; the alternative (a second long-lived wrapper process running a socket bridge such as `socat`/`nc -U` on the remote, or an HTTP callback over the proxy) is unproven and may need a remote-side dependency.
- **PTY semantics.** `SSHPtyFactory` allocates an SSH pty and resizes it; a wrapper's tty handling, window-size signals and raw mode differ, and `work ssh` may allocate a tty only for interactive shells.
- **stdin/stdout cleanliness.** Wrapper banners, MOTD or `work` status lines on stdout would corrupt `RunStdout` parses (git `-z` output); stderr must stay separate.
- **Exit codes and cancellation.** Killing the local wrapper process must stop the remote command; orphaned remote tmux/git processes after a dropped tunnel.
- **Connection reuse.** The SSH pool shares one connection across many channels; a command transport pays a tunnel per command unless the wrapper multiplexes, which affects git-heavy session creation and the throttle (`MaxStartups`) argument in the original pre-mortem.
- **Host-key trust in stage 2.** `ProxyCommand` and `ProxyJump` change who the host key belongs to; TOFU must pin the final hop, not the proxy.
- **Placeholder injection.** A workspace name inserted into argv must be validated (no shell, no option injection such as a leading `-`).

## Alternatives Considered

- Honor `~/.ssh/config` only (stage 2 alone): rejected as the first step because `work ssh` has no ssh_config entry by default and its tunnel is not a `ProxyCommand` the Go client can drive; kept as stage 2.
- Shell out to the system `ssh` binary for every remote: rejected; loses the pooled connection, the TOFU UI and the existing tests.
- Run a stapler-squad instance on the workspace and federate (peer hosts): already possible and the owner's current path, but it does not give dispatch of sessions from a local instance onto that host's repos through the existing remote-session UI.

## Feasibility Risks

- `work ssh` may not support clean non-tty stdin piping or a stable exit code, which would block `Start`/`RunStdout`; measure first.
- The approval path may need a remote-side helper or a different mechanism, which could force a smaller stage 1 (remote sessions without approvals) if it is not solvable.
- SSH-config parsing: `ProxyCommand` token expansion (`%h`, `%p`, `%r`) and `Match` blocks are easy to get subtly wrong.

## Observability Requirements

Structured log lines at remote connect, command start/exit and probe failure, tagged with remote name and kind (never the command's stdout). A counter for command-transport process starts and failures by kind, and a gauge or counter for the bounded-concurrency limiter. Standard alerting only; this is operator tooling.

## Risk Control

New remote kind is additive and defaults to the existing direct kind; a remote without the new field behaves as today. Ship stage 1 behind a feature flag (`ssh_command_remotes`, default off) so the Settings option and the runner are inert until enabled. Rollback: flag off; saved command remotes stay in config and are refused at connect time with a clear error. Stage 2 is a resolver in front of the existing dial path; rollback is a flag or by removing the alias from the remote.

## Open Questions

- What does `work ssh <ws> -- <cmd>` guarantee for stdin streaming, exit codes, stderr and tty allocation (and is there a `-T`/`--no-tty` style flag)?
- Which mechanism carries approvals for a command transport, and does it need a remote helper?
- Where does the placeholder grammar stop (name only, or also user, base path)?
- For stage 2, which `ssh_config` directives are in the supported subset, and how are unsupported ones reported?
- Is the direct-vs-command choice per remote (a `kind` field) or inferred from the presence of a command?
