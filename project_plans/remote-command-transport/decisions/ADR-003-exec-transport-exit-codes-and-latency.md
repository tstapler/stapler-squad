# ADR-003: Exec transport (Path B only) carries exit codes in-band and amortizes tunnel setup with a bounded persistent-shell pool

**Status**: Proposed; applies only if ADR-001 selects Path B. Items 1-2 and 6-7 (in-band exit code, retry classes, process spawn, limiter) are built first as the vertical slice (Stories 4.2.1, 4.2.4, 4.2.6); items 3-5 and 8 (the persistent-shell pool, Story 4.2.2) are built only if the Story 4.2.7 checkpoint measures session create above the 60 s budget with exec-per-command.
**Date**: 2026-12-08 (rewritten in the Phase 3 repair pass)

## Context

Measured: about 5 s per wrapper invocation; every nonzero exit becomes 1 (the real code appears only in a stderr log line); stdout is clean; stdin streams; no tty by default. Git-heavy session creation issues dozens of remote commands.

## Decision

1. **In-band exit code with a per-call nonce.** Each remote command is wrapped as `sh -c '<cmd>; rc=$?; printf "\n__SSQ_RC_<nonce>=%d__\n" "$rc" >&2; exit "$rc"'`, where `<nonce>` is 128 random bits generated per call. The runner accepts only a sentinel line carrying that nonce, and only as the final line of the stderr ring; any other `__SSQ_RC` text (agent output, a hook, a hostile repo) is data. The wrapper's own exit code is never trusted beyond zero versus nonzero. The nonce stops static or replayed text from forging a result; it does not stop a command that reads the script text, which is accepted.
2. **Retry rules (consistent with never replaying `git worktree add` on ambiguity).** Result classes: *sentinel present* (`*exec.ExitError`-compatible, real code; never retried by the transport, mapped so `session/git/backend/location.go` classification works); *not started* (the wrapper exited or failed before any byte reached the remote command's stdin or stdout, or a read-only probe: `ErrTransport`, retryable by the existing backoff); *ambiguous* (no sentinel after the command may have started: `ErrAmbiguous`, not retried by the transport, surfaced to the caller). Callers mark idempotent commands (`rev-parse`, `status`, probes) and only those may be retried on ambiguity.
3. **Persistent shell pool, not one shell.** One shell is sequential, so a single slow `git` would block approvals and probes. The router keeps up to `ShellSlots` shells (default 3, each holding one limiter slot; the fourth limiter slot stays reserved for approvals). A shell serves one call at a time. Calls wait on the limiter with `ctx`.
4. **Frame protocol and quoting.** The remote command text is sent as base64 and decoded into a per-shell temp dir, then run with `sh`, so there is no second `eval` quoting layer on top of `buildRemoteCommand`; the remote needs `base64` and `mktemp` (G6 and `ProbeStep shell_tools`; absent means the pool is not offered). Reply frame: `SSQ <nonce> <rc> <nout> <nerr>` then stdout then stderr bytes (binary safe). Each shell owns `D=$(mktemp -d)`; per-call output files `$D/o.<n>`, `$D/e.<n>` are removed after each frame; a disk-full failure before the command starts is class *not started*.
5. **Cancellation.** Cancelling one call's `ctx` kills only that shell's wrapper process group (the other shells and their calls are unaffected) and returns the ctx error to that call. Without a tty the remote command may keep running, so each call records its pid under `$D`, and the replacement shell's first frame runs a cleanup of the dead shell's directory (kill recorded pids' process group, `rm -rf "$D"`). A neighbour-isolation test is required: one cancelled call does not fail concurrent calls on other shells.
6. **Process spawn.** Exec and `Start` use `safeexec.CommandContextPG` (SIGTERM, then SIGKILL after the package `sigkillGrace` of 5 s, accepted for `Close` latency) with a handle-owned cancel (a context derived from `Background`, cancelled by the handle's `Close`), stdin closed first then SIGTERM. PTY spawns do not use it (ADR-006 and Story 4.2.3).
7. **Bounded.** Per-remote `CommandLimiter` (default 4 slots, 1 reserved for approvals, separate stream budget, ADR-004), shared through the cached `Transport` (ADR-006). Acquisition honors `ctx`.
8. **Fallback inside Path B**: if the pool proves unreliable in the real run (shells die on idle timeout), the router falls back to exec-per-command with batching of the session-creation git sequence, a runtime degradation logged at WARN.

## Alternatives rejected

- Exec-per-command only: about 5 s multiplied by the git-command count per session create.
- Encode the exit code on stdout: corrupts `-z` output.
- A single persistent shell: head-of-line blocking and all-or-nothing cancellation.
- Run a helper binary on the remote: new deployable artifact.

## Consequences

More code than a plain Runner (framing, nonce, pool, cleanup) but one tunnel per shell for short commands; contract-tested against a helper-process fake wrapper and confirmed once against the real wrapper (Story 7.1.3).
