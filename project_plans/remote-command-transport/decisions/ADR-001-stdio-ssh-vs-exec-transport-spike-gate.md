# ADR-001: Gate the transport on a `--stdio` spike (Path A: SSH over stdio, Path B: exec per command)

**Status**: Accepted (2026-12-10): Path A. Owner Tyler approved after the Epic 0 harness run (results below).
**Date**: 2026-12-08 (gate made exhaustive in the Phase 3 repair pass; accepted 2026-12-10)

## Context

Measured (VERIFIED, `research/stack.md` section B): the wrapper's `<wrapper> ssh <workspace> -- cmd` streams stdin and keeps stdout clean, but costs about 5 s per invocation and collapses every nonzero exit code to 1. An exec-per-command Runner is therefore a poor fit for git-heavy session creation and loses exit codes.

`<wrapper> ssh --stdio <workspace>` exists ("emit SSH output over stdin/stdout", a ProxyCommand-style mode) but is UNTESTED: the workspace was stopped during research. Unknown: whether it emits an SSH banner to a real sshd, which identity authenticates, whether the host key is stable across connections and restarts, whether `direct-streamlocal` is permitted, whether `socat` exists remotely, and SIGTERM/orphan behavior. The launcher is a self-updating script and a stopped workspace may autostart, so a first run can be slow for reasons unrelated to the gate.

## Decision

Run an explicit spike (Epic 0) and branch on it:

- **Path A (preferred if it works)**: run the wrapper's stdio mode as a process, wrap its stdin/stdout as a `net.Conn` (`ProcessConn`), and call `ssh.NewClientConn` through the existing native client (`sshtransport` owns the handshake and host-key policy; ADR-006). Pooling, TOFU on the final hop, `direct-streamlocal` approvals and real exit statuses are kept, and the same adapter is stage 2's ProxyCommand dial. Remote kind `stdio`.
- **Path B (fallback)**: exec-based `session/cmdtransport` Runner behind the seam (ADR-006), with in-band exit codes and a persistent shell pool (ADR-003), bridge-based approvals (ADR-004). Remote kind `command`.

### Measurements (harness output, Task 0.1.1a). Every value is tri-state: pass, fail or `unmeasured`

| Id | Measurement | pass | fail | unmeasured (rerun) |
|---|---|---|---|---|
| G1 | Banner. A warm-up run first (spawn, wait up to 60 s for a banner or exit, discard), then a measured run with a 30 s read timeout; record `time_to_banner` | first bytes are `SSH-2.0-` | the process exits, or emits non-SSH bytes first | timeout with the process alive and silent (a stopped or autostarting workspace, a launcher download) |
| G2 | A non-interactive authentication stapler-squad can perform: `none`, an app-keychain key, or (Task 4.1.2b) the SSH agent at the server's `SSH_AUTH_SOCK` or an operator-named identity file path | one succeeds | all methods rejected | the connection dropped before auth |
| G3 | `exec "exit 7"` reports exit status 7 | status 7 | any other status | the connection dropped |
| G4a | Host key presented on two back-to-back connections | identical | differs | fewer than two connections completed |
| G4b | Host key across one workspace restart (optional) | identical | differs | not run |
| G5 | `direct-streamlocal@openssh.com` to a probe path, classified by the SSH channel-open reason code | `accepted`, or `no_path` (reason CONNECT_FAILED: the server supports the channel type and the path was merely absent) | `refused` (reason ADMINISTRATIVELY_PROHIBITED or UNKNOWN_CHANNEL_TYPE) | RESOURCE_SHORTAGE or dropped connection |
| G6 | `command -v socat`, `timeout`, `sh`, `base64` and `mktemp` over an exec channel (Path A) or exec form (Path B), reported as `g6_socat`, `g6_timeout`, `g6_sh`, `g6_base64`, `g6_mktemp` | present | absent | exec unavailable |
| O | SIGTERM/orphan: kill the local wrapper mid `sleep <marker>`; count remote markers with `ps -eo args \| grep -c` | `dies` | `survives` | not run |

Only `socat` and `timeout` drive the outcome table below, and the bridge outcome needs both. `sh` absent makes Path B and the bridge unusable (the transport fails closed, `ProbeStep shell_tools`); `base64` or `mktemp` absent only disables the ADR-003 persistent-shell pool (exec per command remains). `unmeasured` is never a fail: the harness reruns it once after a warm-up, and an owner-confirmed second `unmeasured` on G1-G3 is recorded as fail with the owner's sign-off.

### Outcome table (three steps; apply in order)

**Step 1: choose the transport (first matching row wins).**

| Condition | Outcome |
|---|---|
| Any of G1-G3 is `fail` | **Path B** |
| Any of G1-G3 `unmeasured` after rerun | owner decides (the default below) |
| G1-G3 pass, G4a `fail` (key differs between back-to-back connections: TOFU would prompt on every connect) | **Path B**. Path A with an operator-supplied pinned identity is not built (it needs a new UI surface); recorded as deferred. |
| G1-G3 pass, G4a `unmeasured` after one rerun (fewer than two connections completed) | owner decides. Recommended: Path B, because a wrapper that mints a fresh host key per connection would prompt on every connect and only a second connection can tell; the owner may instead accept Path A and let Story 7.1.3's real run measure G4a, knowing a failure there means switching to Path B late. |
| G1-G3 pass, G4a `pass` | **Path A family**: go to step 2a |
| (Path B selected) | go to step 2b |

**Step 2a: approvals for the Path A family (first matching row wins).**

| Condition | Outcome |
|---|---|
| G5 `accepted` or `no_path` | **Path A** |
| G5 `refused` or `unmeasured`, G6 socat **and** timeout present | **Path A'** (exec over stdio SSH, approvals through the ADR-004 bridge over `Start`) |
| G5 `refused` or `unmeasured`, any other G6 combination (socat absent, timeout absent, or either `unmeasured`) | **Path A-D**: Path A with approvals degraded (sessions run without approvals, "approvals unavailable on this remote"). Requires explicit owner sign-off (requirements Feasibility Risks allow a smaller stage 1). |

**Step 2b: approvals for Path B (first matching row wins).**

| Condition | Outcome |
|---|---|
| G6 socat **and** timeout present | **Path B** (bridge approvals) |
| any other G6 combination (socat absent, timeout absent, or either `unmeasured`) | **Path B-D**: same degrade, same sign-off. An `unmeasured` tool is treated as absent, as in step 2a; a later measurement can upgrade B-D to B without redoing the gate. |

**Modifiers (apply after the steps above; they never change the chosen path, only add work).**

| Condition | Effect |
|---|---|
| G4b `fail` (Path A family only) | No extra work: the re-trust flow after a workspace rebuild is unconditional (Story 4.0.4, all paths). `pass` or not run: no change. |
| O `survives` | Remote commands started by the bridge and by Path B wrap in `timeout` (G6 must show `timeout` present, else the bridge is not offered and the outcome degrades to the D variant of the chosen path); Path A's `Close` relies on SSH channel close and gets a test. `dies`: no change. `unmeasured` (not run): treated as `survives`, the conservative reading; a later `dies` measurement removes the `timeout` wrapping without redoing the gate. |

The spool-and-tail approval fallback is **not built**: degrading without approvals is the defined outcome (ADR-004). Reason: it adds a polling channel with its own trust surface for a case the real workspace may never hit.

### Default when the owner run does not happen or stays `unmeasured`

The agent never selects a path silently. Phases 0-2 (the spike harness, kernel, flag, fence, seam and registry) are path-independent apart from Story 2.1.1 and are built regardless. At the end of Phase 2 the agent stops and asks the owner (Tyler) with a recommended answer: proceed with **Path B-D**, the only path that depends on nothing still unmeasured. Phases 3.2 onward are blocked until the owner answers or the measurement is recorded.

## Spike results (Epic 0 harness, owner run 2026-12-10)

Produced by `project_plans/remote-command-transport/spike/stdio_probe.go` against the owner's running dev workspace (`<workspace>`) through `<wrapper> ssh --stdio <workspace>`. No fingerprints, workspace names or wrapper paths are recorded.

| Id | Result | Detail |
|---|---|---|
| G1 | pass | `SSH-2.0-` banner, `time_to_banner` 3695 ms |
| G2 | pass | authentication method `none` accepted; no agent or identity file was needed. The app-keychain key was not tested |
| G3 | pass | `exit 7` reported status 7 |
| G4a | pass | identical host key on back-to-back connections |
| G4b | unmeasured | workspace restart not run; the re-trust flow (Story 4.0.4) is unconditional, so no extra work |
| G5 | no_path | `direct-streamlocal` is supported (CONNECT_FAILED for the absent probe path) |
| G6 socat | fail | absent on the workspace |
| G6 timeout, sh, base64, mktemp | pass | all present |
| O (orphan) | survives | `orphan_stdio` survives; `orphan_exec` unmeasured |
| Latency, N=4 parallel `true` (exec form) | pass | wall 5534 ms, 0 failed |
| Latency, N=16 parallel `true` (exec form) | fail | wall 150009 ms, 3 of 16 failed; relevant only to Path B |

## Accepted decision: Path A

Applying the outcome table in order:

1. **Transport**: G1-G3 pass and G4a pass, so the Path A family.
2. **Approvals (step 2a)**: G5 is `no_path`, so streamlocal is supported and the outcome is **Path A**. Approvals use `direct-streamlocal` over the stdio SSH client. The missing `socat` (G6 fail) does not matter: the socat bridge (ADR-004) is not built, and no probe step may report approvals unavailable because of `socat` for kind `stdio`.
3. **Modifiers**: G4b unmeasured adds no work. Orphan `survives`: the ADR modifier wraps commands started by the bridge and by Path B in `timeout`; Path A has neither, so nothing is wrapped (`timeout` is present should a bridge ever be added). Path A's `Close` relies on SSH channel close and gets a test (Story 4.1.1).

Consequences for the plan: Stories 2.1.1 (shell helper move), 4.0.1 (limiter and StreamConn), Task 4.1.3b (bridge) and Epic 4.2 (exec transport, kind `command`) are **not built**. Path B's N=16 latency failure is recorded but moot. The owner stays on Path A even though a later `orphan_exec` or G4b measurement could add information; neither changes the path.

## Owner real run through the product (Story 7.1.3, 2026-12-10)

Measured through a built binary on an isolated instance against the same dev workspace (`<workspace>`, `<wrapper>`), `none` authentication. No fingerprints, names or paths are recorded. G4b was skipped by the owner (no workspace restart).

| Id | Result | Detail |
|---|---|---|
| G1 | pass | `SSH-2.0-` banner, `time_to_banner` 4.03 s and 4.09 s (two direct wrapper runs); a full Test connection took 5.4 s |
| G4b | unmeasured | workspace restart not run |
| G5 | pass | the `approvals` probe step passed; the probe counts `accepted` and `no_path` alike, so it does not tell them apart |
| G6 | socat absent; timeout, sh, base64, mktemp present | the `shell_tools` step passed; `command -v socat` on the workspace returns 1 |
| O | unmeasured | closing a session through the product left the remote tmux session (and the process running in it) alive, so a clean orphan count was not possible; see the how-to's "Recorded real run" |

Open conflict with the decision above: the approval hook the product injects on the remote is a `socat UNIX-LISTEN` command wrapped in `timeout` (read from the remote `.claude/settings.local.json`). With `socat` absent on this workspace the hook cannot run, even though the `approvals` step passes. The "socat does not matter" reasoning in step 2 holds for the relay's `direct-streamlocal` leg only. Approvals on this workspace are unproven; the approval round trip was not run.

## Owner real re-run after the lifecycle fixes (2026-12-11)

Same dev workspace (left running), same isolated-instance recipe, `none` authentication, on the fixed build. No fingerprints, names or paths are recorded. Details are in the how-to's "Recorded real run".

| Id | Result | Detail |
|---|---|---|
| G1 | pass | a full Test connection took 8.6 s after trust (4.7 s before trust, which stops at `host_key`) |
| G4b | unmeasured | the workspace was not restarted |
| G5 | pass (accepted) | an approval hook run on the remote reached the local relay through `direct-streamlocal`, and rule and human answers came back; this is `accepted`, not just `no_path` |
| G6 | socat absent; timeout, sh, base64, mktemp present | the injected hook ran through its `nc -U` fallback; the approval round trip passed with `socat` absent |
| O | survives | a `sleep` started through an exec channel over the wrapper's stdio stream outlived SIGTERM of the local wrapper (count 1 at 6 s and 26 s) and was removed by hand; closing a session through the product removed the remote tmux session and the pane's `sleep` |

The conflict recorded above (hook needs `socat`) is closed on this workspace. Session create reached `ACTIVE` in about 3 s and stayed `ACTIVE`; close removed the worktree, branch and tmux session.

## Preliminary spike result (owner's agent, 2026-12-09; superseded by the Epic 0 results above)

Measured by the owner's agent against the owner's running dev workspace (`<workspace>`); not yet produced by the Epic 0 harness, so it does not close the gate (INFERRED until Task 0.1.2a records it).

| Id | Result | Evidence |
|---|---|---|
| G1 | pass | `<wrapper> ssh --stdio <workspace>` emits an `SSH-2.0-Go` banner |
| G2 | pass for a user-held key | system `ssh` with `ProxyCommand=<wrapper> ssh --stdio %h` authenticated with an existing user key (`id_ed25519` or the agent; not distinguished) and ran commands; the app keychain key was not tested |
| G4a | pass | identical host key across two back-to-back connections |
| G4b | unmeasured | restart stability not measured |
| G5, G6, O | unmeasured | streamlocal, `socat`/`timeout`, SIGTERM/orphan and workspace-restart host key are left to the Epic 0 harness |

Per-call latency of `<wrapper> ssh` is about 6 s (consistent with the research figure of about 5 s). Because G2 passed with a user-held key, not an app-keychain key, Path A needs agent / identity-file authentication (Task 4.1.2b), which the code does not have today. Conclusion: Path A (or A'/A-D, depending on G5 and G6) is the expected outcome; the formal gate is still pending.

## Consequences

- Stage order is unchanged and owner-visible: stage 1 = wrapper command support (Phase 4), stage 2 = ssh_config alias resolution (Phase 6). Under Path A the stdio dial plumbing (Epic 3.2) lands during stage 1 and stage 2 reuses it.
- The registry and seam (Epic 2.1, except Story 2.1.1) are built under every path; they host kind `stdio` as much as `command` and `sshconfig`.
- Cost (the plan's Effort table is the source; INFERRED, a floor): Path A about 5,835k raw tokens, A-D about 5,890k, A' about 6,130k, Path B about 6,280k without the pool and 6,595k with it. Path A is smaller than Path B by roughly 0.45M to 0.76M raw tokens, mostly the avoided Epic 4.2 exec transport; the trust CLI and prober needs-trust state (Story 4.0.4) are in every path, and Path A additionally pays for agent / identity-file authentication (Task 4.1.2b).
- Work independent of the outcome proceeds while the owner starts the workspace.

## Alternatives rejected

- Build Path B unconditionally: pays the latency and lossy-exit cost for a problem a stdio stream may remove.
- Build Path A unconditionally: untested; a wrapper that does not speak SSH on stdio would strand stage 1.
