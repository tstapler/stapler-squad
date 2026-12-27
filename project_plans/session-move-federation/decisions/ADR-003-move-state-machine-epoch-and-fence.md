# ADR-003: Move state machine with a single durable commit point on the source, a per-session epoch, a fence-first activation grant and an operator-only forced takeover

**Status**: Proposed (imported-record state and the quiesce method are gated by spike SP-6, Story 0.6). Amended 2026-12-10 by the Phase 4 gate repair (backend-neutral `PaneAlive`, grant TTL on the source's monotonic clock, `ACTIVATING` re-drive and release, `MoveHold` restored at boot, sub-states instead of phase-like terms) and earlier by the review repair: target `ACTIVATING` phase and CAS, ordered commit point through the live archive path, `MoveHold`, pre-fence re-check, verified-claim `SelfFence`, probe before forced takeover.
**Date**: 2026-12-10
**Related**: ADR-001, ADR-002, `research/architecture.md` sections 5, 6, 8 and 9, `research/pitfalls.md` D-1 to D-10, `.claude/rules/noarchivedrevival.md`.

## Context

Requirements success metric 3 says a kill at any step leaves the session "either still running on X ... or running on Y with X archived and tombstoned; never lost, never both". Research shows this cannot hold literally. Archive kills the pane (`server/services/archived_session_reaper.go`), so after the source is fenced nothing runs on X; and the two-generals problem at the confirm step means the source cannot know whether the target started after a lost ack. Fencing the source first, then telling the target, is required for "never two live copies" (pitfalls D-1). Pause or quiesce also stops the pane before any confirm (D-10). The requirement must be reworded (plan RA-1 to RA-5) and the guarantee stated precisely.

## Decision

### The guarantee (R)

At every instant each session is in exactly one of:
- **(a) pre-commit**: active on the source, or paused by an unfinished move with its record, branch, worktree and transcript intact; resumable automatically (abort) or by one operator action;
- **(b) fenced awaiting activation**: neither host runs it; the source is archived, tombstoned and held from retention; the target holds an inert import; resolved by one operator action: `ResumeMove` (roll forward) or `RollbackMove`;
- **(c) active on the target**, source archived and tombstoned.

Never lost. Never two live panes, with one stated exception: an operator-chosen **forced takeover** while the target is unreachable (RA-2).

### Phases and commit point

Source phases: `PREPARING`, `QUIESCING`, `TRANSFERRING`, `IMPORT_REQUESTED`, `IMPORTED`, **`FENCED`** (commit point), `ACTIVATING`, `FINALIZED`; terminals `ABORTED` (pre-commit), `ROLLED_BACK`, `FORCED_TAKEOVER`. Target phases: `PREPARED`, `RECEIVING`, `RECEIVED`, `IMPORTED`, `ACTIVATING`, `ACTIVE`, `ABORTED`. **`IMPORTED -> ACTIVATING` and `IMPORTED -> ABORTED` are one compare-and-set each on the same row, so activate and abort are mutually exclusive**: `abort` is a CAS from `IMPORTED` only and answers `409 already_activating` once the row is `ACTIVATING` or `ACTIVE`; the `NeverStartedAttestation` is signed only from a row read back in `ABORTED` after the CAS; `ACTIVATING` is written in the same transaction as the ledger row, before `Start`. A target row found `ACTIVATING` at boot adopts a live pane (to `ACTIVE`) or stays `ACTIVATING` and never auto-starts from a stored grant; only a fresh signed `/activate` (re-signed by `ResumeMove`) starts it. Both hosts persist `session_move` rows with the same `move_id`. Every transition is write-then-act: the row is committed before the side effect it authorises, so a crash re-reads its last state and re-drives idempotently (the ledger stores the response per `(move_id, step)`).

The **commit point** is one ent transaction on the source (`movestore.CommitFence`): `session_ownership{owner=target, epoch=e+1, state=fenced_awaiting_activation}` + tombstone (`moved_to_host_id`) + retention hold + `phase=FENCED` + `archived_at` written **through `instancestore`'s writer** by a port inside the same transaction (the `movestore` leaf never writes the hub column). It is preceded by the live archive CAS `Instance.SetArchivedAtIfNilAndStop`, which stops the pane and makes the in-memory instance read as archived so the `noarchivedrevival` guards hold; if the transaction does not commit, the annotated `UnarchiveForMoveAbort` compensates. After a crash the boot loader applies the archive from ownership state `fenced_awaiting_activation`/`moved` before any automation registers. Between the transaction and the grant the source synchronously runs `releaseArchivedProcesses` and asserts `PaneAlive` is false; only then is an `ActivationGrant{move_id, session_uuid, from, to, epoch=e+1, bundle_sha256, nbf, exp}` signed (domain tag `ssq-move-grant-v1`, default TTL 15 min, enforced by the source against its own monotonic clock and re-signed with the same `move_id` and epoch by `ResumeMove`; the target's wall-clock check of `exp` is defence in depth with a skew allowance, never a safety input, ADR-002 item 4a) and sent to `/activate`. The target's acknowledgement is liveness, not safety: "both active" would require the source to have signed a grant it did not fence for, which the order forbids.

### Source quiesce (not full Pause)

`QUIESCING` commits dirty work, cancels pending approvals, stops the pane and **confirms it dead** (`SessionPort.PaneAlive` false, backend-neutral over `session/procbackend` so tymux and native sessions are covered, no control-mode client; pre-mortem P-2), **retains the worktree and the Claude UUID** (new `Instance.QuiesceForMove`, behind `SessionPort`), so a pre-commit abort resumes with `--resume` in the same worktree and no path change. From `PREPARING` the session carries a `MoveHold` (snapshot state) that the health checker, driver, review-queue poller, boot loop, hot restore and wake revive treat like `IsArchived()`, and that every mutating user RPC refuses, so nothing can restart the quiesced pane or change the transcript before commit (review B4, C12). If SP-6 shows `QuiesceForMove` is infeasible without a hub refactor, fall back to `Pause` semantics (worktree removed, UUID cleared on restart) and add the abort cost to the UI copy. A move is refused unless the session is idle (bucket `safe_idle|idle`, no pending approval or question) or the operator passes `--interrupt`; immediately before `FENCED` a `PreFenceRecheck` verifies the pane is dead and that `sha256(transcript)` and the branch tip equal the manifest, and a mismatch aborts pre-commit (TOCTOU, pitfalls T-12).

### Target inertness and the single activation path

The imported record is created **archived with `import_pending`** (default; SP-6 may allow `Paused` only if every automation skips it), so the existing `noarchivedrevival` guards protect the target from boot loops, health checks, drivers and wakes. At `prepare` the target records `ExpectedEpoch` from the source's `epoch_next` (refusing `stale_epoch` if it is not above its recorded epoch for that uuid). Activation is exactly one function, `sessionmove.activate`, in `server/services/sessionmove/activate.go`, whose only parameter of authority is an opaque `*ActivationToken` returned only by `ActivationGrant.Verify`; the grant types, `Sign`, `Verify` and the token live in one package (`movespec`), and `activate` rejects `nil` and the zero token. Honest scope: the token gates `activate`, while `Start(false)` is callable elsewhere, so the fence is token + the `ACTIVATING` CAS + the analyzer. Before the single annotated `Start(false)` (`//nolint:noarchivedrevival user-initiated move activation, grant verified`) it re-checks: `grant.epoch == ExpectedEpoch` and `> ownership.epoch`, no live pane (`PaneAlive`), move row `IMPORTED` then CAS to `ACTIVATING`, grant unexpired, `move_id` not in the abort-tombstone set, and, when the source is reachable, a signed `status` showing the source epoch is not above the grant's. The analyzer file set covers `activate.go`, `recover.go`, `rollback.go`, `import.go`, `adapter_session.go` and `session/instance/instance_move.go`, each with a mutation test. `UnarchiveSession` refuses a session whose ownership is `moved` unless called from the move rollback path. A return move over an existing tombstone for the same uuid revives it in place (`moved -> import_pending -> owned`) only if the stale local tip is an ancestor of the incoming tip and the stale transcript is a prefix of the incoming one.

### Failure matrix (summary; full table in the plan's Story 8.8)

| Failure | Result |
|---|---|
| Link or target dies before `FENCED` | Source is still the owner; timeout aborts, source resumes with `--resume` in its worktree; target GC's by TTL |
| Source crashes after `FENCED`, before `/activate` delivered | On boot the recoverer re-sends the grant; session is stopped on both sides (liveness gap, safe); never auto-unfences |
| Target unreachable after `FENCED` | Rollback is not inferred. Path (i): target later returns a signed `NeverStartedAttestation` (only from a row read back in `ABORTED` after the CAS) and the source rolls back at epoch e+2. Path (ii): operator `RollbackMove --force-takeover` first probes the target over the v2 channel and **refuses if the target answers with any state at the next epoch**; only a failed probe lets the source unarchive with `owner=source, epoch=e+2`, and the UI states the dual-run risk first. On heal the lower epoch `SelfFence`s, but only after a verified `OwnerClaim` (below) |
| Concurrent forced takeovers at equal epoch | Deterministic tie-break `(epoch, lexicographically smaller host_id wins)`; the loser self-fences; `session_move_fence_conflict_total` |
| Partition during `TRANSFERRING` | Resumable by chunk offset; source stays owner |
| Ping-pong X to Y to X, or X to Y to Z to X | The target of move 2 holds a tombstone for the uuid; the protocol revives it in place at the next epoch under the ancestor and prefix checks, keeping `.orig` copies until finalize; activation requires `grant.epoch == ExpectedEpoch > recorded epoch` (not equality with a locally recorded owner epoch); a replay of an earlier bundle is rejected as a stale epoch; per-session cooldown (default 120 s) |
| `/activate` and `/abort` race on the target | One CAS from `IMPORTED` wins; the loser gets `409`/`403`; no attestation while `ACTIVATING` |
| Quiesced pane revived or transcript edited before commit | `MoveHold` blocks automation and RPCs; `PreFenceRecheck` aborts pre-commit if anything changed |
| Pane alive when the fence commits | Synchronous release and `PaneAlive` assertion before the grant; otherwise the `needs_attention` sub-state flag on `FENCED` (not a phase), no grant sent |
| Target crash after the `ACTIVATING` CAS, before `Start`, no pane | Row stays `ACTIVATING` with the `activating_no_pane` sub-state; nothing starts from the stored grant. A fresh signed `/activate` from `ResumeMove` for the same `move_id` and epoch is accepted as an idempotent re-drive; if the source cannot re-send, the operator-only local CLI `move release-activating` does the CAS `ACTIVATING -> IMPORTED` only when `PaneAlive` is false and the epoch matches (plan Story 8.15) |
| Source reboot during `QUIESCING..IMPORTED` | The boot loader re-enters `MoveHold` from the persisted non-terminal row before any automation registers (`applyMoveStateAtBoot`, plan Stories 4.2 and 8.12), so the quiesced pane is not restarted |
| Laptop sleeps between `CommitFence` and `/activate` | The target orphan sweeper does not delete while the source reports `FENCED`; when it does abort an import it takes the `IMPORTED -> ABORTED` CAS first so an attestation and abort tombstone exist (plan Story 8.8) |
| Higher `owner_epoch` seen in the unsigned federation snapshot | Hint only: notification plus one v2 `status` probe; `SelfFence` runs only if the response is signed by an `approved` peer, bound to our nonce and audience, and carries an `OwnerClaim` whose owner is the signer with `epoch >` recorded (or equal with the smaller host id) |

### Invariants (tested by the failure-injection matrix)

I1 at most one live pane per uuid (except forced takeover); I2 no loss: until `FENCED` the source holds everything, after it the source is archived and held, deletion of source artifacts is a separate later explicit step; I3 single commit point; I4 epoch monotone and persisted, a host never acts on a lower epoch than recorded; I5 every step idempotent and re-drivable; I6 bundle integrity: accepted only if the signed manifest hash chain verifies.

**Not guaranteed**: live turns and scrollback do not move; read-only federation lists may show both the tombstone and the new copy for one refresh interval (10 s poll); a transcript that cannot be resumed degrades to a summary start and says so (ADR-006).

## Alternatives considered

| Alternative | Why rejected |
|---|---|
| Confirm-then-archive (archive the source after the target acks) | Lost ack leaves both active or leaves the source unsure; unsafe under the two-generals problem |
| Consensus (Raft/Paxos) or a shared lock service | Two hosts, one operator; disproportionate; needs a third party |
| Temporal / durable workflow engine | Needs a shared cluster; recreates the problem (`research/build-vs-buy.md` 6) |
| Auto-unfence on timeout | Can create two live copies; recovery must be an explicit operator action |
| Gossiped lease with auto-expiry | Wall-clock dependence (D-3); more protocol than needed for one operator |
| Archive the source at `QUIESCING` | Moves the fence earlier than needed and turns pre-commit abort into an unarchive; kept only as a contingency if SP-6 shows no other way to stop automations from restarting the quiesced session |
| Full `Pause` as quiesce | Removes the worktree and clears the UUID on restart, making abort lossy |

## Consequences

- Safety does not depend on delivering any acknowledgement; liveness gaps are explicit and visible (`FENCED` unconfirmed banner, stuck-move notification).
- Requirements need the RA-1 to RA-5 amendments; success metrics 2 and 3 are reworded, not weakened silently.
- The commit point is a single-host durable write (one ent transaction, preceded by the live archive CAS and followed by a confirmed pane kill), so its correctness is a local property testable by crash-after-every-write injection, including the windows between the CAS, the transaction and the release.
- A new annotated start path increases the surface of `noarchivedrevival`; the type-gated token and the analyzer entry bound it to one function.
