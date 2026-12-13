# ADR-004: Approvals without `direct-streamlocal` use a parked socket bridge over `Start`; degrade rather than block

**Status**: Proposed; needed for Path B and for Path A' (ADR-001), not for Path A.
**Date**: 2026-12-08 (rewritten in the Phase 3 repair pass)

## Context

The `ssh-remote-workspaces` design multiplexes approvals as a `direct-streamlocal@openssh.com` channel on the pooled `*ssh.Client` (`session/sshremote/approval_relay.go:555`). The injected remote hook `socat`-listens on a Unix socket (`server/services/approvals/hook_injector.go:247`) with `UNIX-LISTEN,...,unlink-early`: the listener serves exactly one connection per approval, and the hook retries with its own timeout and 1 s sleeps. So a bridge is one fresh `DialUnix` per approval, not one parked connection per session.

## Decision

1. `session/sshremote` owns a consumer-side port `UnixDialer{DialUnix(ctx, path) (net.Conn, error); Reconnects() (<-chan struct{}, func())}`; the relay uses it instead of `*SSHClientPool`. The SSH adapter keeps today's behavior byte for byte. The health prober uses `LivenessTransport` (ADR-006), which has no `Reset`.
2. **Bridge adapter.** `cmdtransport.StreamConn(stdin, stdout, wait) net.Conn` adapts the `(stdin, stdout, wait)` triple of `tmux.CommandRunner.Start` to a `net.Conn` (Task 4.0.1b). The bridge dialer is `NewStreamBridge(start, limiter)` and runs `sh -c 'until [ -S "$P" ]; do sleep 1; done; exec socat - UNIX-CONNECT:"$P"'` under a remote `timeout` (path single-quoted by the shared builder). Source of `start` per kind: for A', the cached transport's own `SSHRunner.Start` over the pooled stdio SSH client (a new exec channel on the existing connection, no new wrapper process); for Path B, a `Start` through the wrapper using the same `CommandArgv` as the exec runner. Both are built by the same factory from the same `RemoteConfig`, and both draw from the one per-remote limiter held in the cached `Transport`.
3. **Per-approval cost and budget.** Path A': one exec channel per approval (milliseconds on a live connection, plus up to 1 s of the poll loop). Path B: one wrapper start per approval (about 5 s measured) plus the poll, which can exceed the hook's retry window, so Path B keeps one warm spare bridge per active session (started right after the session's hook socket path is known, replaced as soon as it is consumed). Stream budget numbers: limiter 4 short slots with 1 reserved for approvals; separate stream budget of 8 (tmux control `Start`, PTY, bridges); at most 3 warm spares per remote, further sessions fall back to on-demand dial (slower, may degrade a single approval, never blocks git). Task 4.2.5c reads the hook's attempt and timeout values from `hook_injector.go` and asserts the bridge connect latency fits them; if it cannot on Path B, the outcome degrades (item 4).
4. **Degrade (path D)**: if `socat` or `timeout` is absent, the bridge cannot start, or the Path B latency budget cannot be met, the session runs without approvals; `setupRemoteApprovalHooks` logs a WARN and the UI shows "approvals unavailable on this remote". This is a defined, tested outcome (ADR-001 rows A-D and B-D, owner sign-off), not an accident.
5. Rejected: HTTP callback over the proxy (a different trust path for the permission endpoint); spool-and-tail (not built, ADR-001).

## Consequences

Parked and spare processes count against the limiter and stream budget. Remote orphan loops are bounded by the remote `timeout` plus `unlink-early`; confirmed or refuted by the O measurement (ADR-001).
