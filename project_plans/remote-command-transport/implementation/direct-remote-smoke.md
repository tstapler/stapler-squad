# Direct-remote smoke run (Story 2.1.5)

**Date**: 2026-12-10
**Build**: `go build` of branch `sdd/remote-command-transport` at `81fa13573` (post Story 2.1.4 and the `remoteregistry` split)
**Verdict**: PASS for session create, approval answered and terminal open. `UpdateRemote` step is N/A until Epic 3.1 (no such RPC exists yet).

## Setup (isolated; live `:8543`/`:8444` untouched)

- Binary `~/.stapler-squad/manual-builds/manual-2/stapler-squad`, `PORT=62873 --remote-port 62874 --tmux-keep-server`, `STAPLER_SQUAD_INSTANCE=claude-manual-remote-transport`, `STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-2`. Ports were free (`lsof`) before start.
- Remote: a real OpenSSH `/usr/sbin/sshd` run as the current user on `127.0.0.1:62876` with a temp config (`AllowStreamLocalForwarding yes`, key auth, `ForceCommand` wrapper that sets `PATH` and `TMUX_TMPDIR` so the remote tmux is isolated). The repo's `tests/e2e/sshd` was not used: it has no `direct-streamlocal` handler, so the approval relay cannot round-trip against it (see `session/sshtransport` characterization test header).
- Driven with `ssq` (`./cmd/ssq`) and a throwaway WebSocket client for `StreamTerminal` (deleted, not committed).

## Results

| Step | Evidence |
|---|---|
| Generate identity, trust host key, create remote, test connection | `TestRemoteConnection(draft)` returned `hostKeyUnknown` with `SHA256:OvGvfm3p...` equal to `ssh-keygen -lf hostkey.pub`; `TrustRemoteHostKey` -> `success: true`; `CreateRemote` -> `hasIdentity: true`; `TestRemoteConnection(saved)` -> `success: true` |
| Session create | `CreateSession` with `remote.remoteName=smoke` -> `SESSION_STATUS_ACTIVE`, `remoteName: "smoke"`; remote worktree created; remote tmux session present on the remote socket (`tmux -L ssq-manual-2 ls` under the remote `TMUX_TMPDIR`: `staplersquad_smoke4: 1 windows`); log lines `attached to remote git worktree`, `remote approval relay started`, `[InjectHookConfigRemote] wrote hook config` |
| Terminal open | `StreamTerminal` over WebSocket (CurrentPaneRequest handshake) then input `echo SMOKE_$((6*7))_OK`: client printed `FOUND SMOKE_42_OK in terminal output`; the remote pane capture shows the same line |
| Approval answered | The injected remote hook (`socat UNIX-LISTEN`) was run on the remote with a PermissionRequest body; the relay dialed it through `direct-streamlocal`. Rule answers: `echo approval-smoke` -> allow (`seed-allow-bash-ls-pwd`), `git push --force` -> deny (`seed-deny-git-push-force`). Human answer: `terraform apply -auto-approve` appeared in `ListPendingApprovals` with `sessionId` of the remote session; `ResolveApproval deny` returned to the hook as `{"behavior":"deny","message":"smoke: denied by operator"}` |
| `UpdateRemote` then new session | N/A: no `UpdateRemote` RPC before Story 3.1.1 |

## Observations (not caused by this branch's diff; INFERRED, no A/B run on `origin/main`)

1. The session health checker marks a remote session `Instance marked as started but tmux session doesn't exist` about 2 s after create, then cold-starts a local tmux session about 15 s later. The checker evaluates a throwaway `LoadInstances()` copy (`session/autonomous/health.go:415`), and nothing on this branch touches deserialization (`git diff origin/main...HEAD -- session/autonomous session/instance` shows only the 3-line Destroy fix). The terminal check above ran inside that window, before the local restart. Worth a separate ticket.
2. The remote tmux command inherits the local `STAPLER_SQUAD_TMUX_SOCKET` (`-L ssq-manual-2` on the remote). Harmless here; recorded for the Path B wrapper design.
3. `socat` had to be installed on this host (`brew install socat`) for the remote hook.

## Cleanup

Instance killed, `tmux -L ssq-manual-2 kill-server` run (local and remote socket), sshd stopped, remote deleted via DeleteRemote (keychain entry removal not separately verified), ports 62873/62874/62876 verified free.
