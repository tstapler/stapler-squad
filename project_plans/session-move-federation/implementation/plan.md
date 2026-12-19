# Implementation Plan: session-move-federation

**Feature**: Move a stapler-squad session between federated hosts (stop on X, continue the same Claude conversation and branch on Y) over a new signed, body-covering, replay-protected, operator-approved peer write channel, with a fence-first ownership epoch, plus scripted enrolment of a fresh dev workspace as a peer.
**Date**: 2026-12-10
**Status**: Ready for implementation (defaults for the Unresolved Questions are in force; requirements amendments RA-1 to RA-14 are applied to `requirements.md` and marked owner-may-override; Phase 0 spikes gate named decisions; Phase B waits for the `remote-command-transport` merge, Gate M)
**Complexity**: 4 (full template, full rigor)
**Scope counts**: 17 epics, 91 stories, 176 tasks (recounted by grep after the Phase 4 gate repair; Effort table has 91 story rows)
**Revision**: 2026-12-10 repair pass resolves adversarial-review B1-B4, C1-C13 and architecture-review blocker and concerns; the Phase 4 gate repair (second pass) additionally resolves cross-artifact consistency B1-B2 and C1-C10, pre-mortem findings 1-8 and 10, adversarial re-review N1-N3 and the architecture re-review concerns; the per-finding map is in `## Review resolution log` at the end of this file.
**ADRs** (`project_plans/session-move-federation/decisions/`, all Proposed):
- `ADR-001-peer-trust-model-and-write-channel-auth.md` - approval gate, operator-only channel, reuse and limit of the token-or-session fence
- `ADR-002-signing-v2-and-transport-confidentiality.md` - `peer-request-v2`, nonce, audience, response signature, cert pin vs sealed box
- `ADR-003-move-state-machine-epoch-and-fence.md` - phases, single commit point, epoch, forced takeover, the recoverability guarantee
- `ADR-004-session-bundle-format-and-extraction-hardening.md` - framed bundle, closed member kinds, allow-list projection
- `ADR-005-branch-transport-dedicated-ref.md` - dedicated ref on origin, bundle fallback as owner opt-in
- `ADR-006-transcript-carry-and-handoff-summary-fallback.md` - placement, cwd decision, visible fallback
- `ADR-007-workspace-enrolment-and-peer-tunnel.md` - pairing, `peer-bridge` vs `direct-tcpip` (gated by spike SP-4)

Placeholders only: `<peer>`, `<workspace>`, `<wrapper>`, `host_01JEXAMPLESRC`, `host_01JEXAMPLETGT`. No company hostnames, no workspace names in code, docs or fixtures.

---

## Step 0.5 - Creative pass: alternative approaches

| Approach | Strength | Weakness |
|---|---|---|
| 1. Source-pushed move with fence-first epoch (checkpoint, push dedicated ref, framed bundle over a signed v2 channel, durable fence on source, then signed `ActivationGrant`) | Safety comes from write ordering, not consensus: the single commit point is one local durable write on the source, so the two-generals confirm problem never decides safety | Largest build (protocol, trust gate, state machine); a window exists where neither host runs the session |
| 2. Operator-copied bundle (v0): export a file on X, `scp`/hand-carry it, import on Y | Smallest build; no new network write surface | No fence protocol: nothing stops a second import, transport is manual and out of the signed channel; does not meet success metric 3 or 5 |
| 3. Re-home as an SSH remote session (architecture B) | Reuses ssh-remote-workspaces and remote-command-transport; no identity split | Source must stay online (the laptop sleeps), workspace is not an independent peer: fails the owner goal |
| 4. Target-initiated pull with a lease | Works from an offline-laptop workflow; target drives | Needs the source reachable anyway for the transcript; adds a second protocol direction before the push direction is proven |

**Chosen**: Approach 1, with the bundle built as a pure leaf first (so Approach 2 is a free by-product for tests and the support case) and Approach 4 left as a follow-up (A-7). Rejected approaches are carried into Pattern Decisions.

---

## Requirements amendments (APPLIED to `requirements.md` in Phase 3; the owner interview was waived, so each amended line there is marked `(amended in Phase 3, see plan RA-n; owner may override)`)

The pitfalls and architecture research show that several requirement sentences cannot all hold. The plan follows the amended wording and `requirements.md` now carries it; the "Current wording" column below is the original text, kept so the owner can revert any single amendment.

| # | requirements.md location | Current wording | Proposed wording | Why |
|---|---|---|---|---|
| RA-1 | Success Metric 3 | "Killing X, Y or the link at any step leaves the session either still running on X (move not yet confirmed) or running on Y with X archived and tombstoned; never lost, never both." | **Recoverability guarantee R**: at every instant a session is in exactly one of three states: (a) active on the source, or paused by an unfinished move with its record, branch, worktree and transcript intact and resumable by one automatic or operator action (state `pre-commit`); (b) fenced and awaiting activation: neither host runs it, the source is archived, tombstoned and held, the target holds an inert import, resolved by one operator action (`ResumeMove` or `RollbackMove`); (c) active on the target with the source archived and tombstoned. Never lost; never two live panes except a forced takeover (RA-2). | Two-generals: fencing the source before the target is told to start is required (ADR-003). Archive kills the pane, so "still running on X" is not literally true after the commit point. Pause/quiesce also stops the pane before confirm. |
| RA-2 | Success Metric 2 | "In every tested failure and retry interleaving there is at most one host with the session active." | Same, with one stated exception: an operator-chosen **forced takeover** while the target is unreachable can produce two live panes if the target did in fact start; on heal the lower epoch self-fences. The UI states the risk before the operator confirms. | A rollback after the commit point cannot be inferred when the target is unreachable (ADR-003). |
| RA-3 | Constraints, "Source must remain intact until target confirms; no destructive step before confirm" | as left | "No irreversible step before the commit point. Before it the source pane is stopped (quiesce) but its record, branch, worktree and transcript are retained; at the commit point the source is archived and held from retention, never deleted by the move." | Quiesce stops the pane; commit point is the source's own durable write, not the target's ack (ADR-003). |
| RA-4 | Scope item 4 "Ownership fence" | "source archived with a tombstone is the fence" | The fence is written on the source at the commit point **before** any activation message; the target import stays archived with `import_pending` until a verified `ActivationGrant` arrives. | Safety by ordering (ADR-003). |
| RA-5 | Risk Control, Rollback | "restores the source (unarchive via an explicit user-intent path) and deletes the target import" | Pre-commit: automatic local resume plus best-effort target abort. Post-commit: `RollbackMove` needs a target `NEVER_STARTED` attestation or an explicit forced takeover (epoch e+2). | Same as RA-2. |
| RA-6 | Scope item 1 and Success Metric 5 | "one command on the workspace plus one confirmation on the owner's instance" | "one command on the workspace (the bootstrap script: installs, **writes `session_move` and `peer_write_channel` into the workspace `config.json` and restarts**, runs `pair-offer`, prints a single-use 130-bit code and the full fingerprint) and one command on the owner's machine (`peer pair`, the owner enters the code at a prompt, never in argv). **One-time prerequisite outside the two commands:** `stapler-squad peer enable-moves` on the owner's own instance (a local config edit; the owner restarts the service), because both flags are config-only and default off (Story 13.5). The browser cannot approve a peer, and `peer approve` needs the full fingerprint typed from the other host's console." | Approval must use a channel a token-holding agent lacks (ADR-001); the flags cannot be set by any RPC, so enabling them has to be a documented onboarding step or the first move returns `404` (cross-artifact review B2). |
| RA-7 | Assumption A-3 | "move starts from an idle (or interrupted) session" | Add: "a move stops the running pane (quiesce); the conversation and branch continue on the target." | D-10 in pitfalls. |
| RA-8 | Observability | metric list | Add `peer_approval_denied_total{reason}`, `peer_signature_rejected_total{reason}`, `session_move_orphan_total`, `session_move_step_duration_seconds{step}`. | Research (architecture 7.2, pitfalls D-8). |
| RA-9 | Requirements OQ 6 (seed half), OQ7, OQ8, OQ9 | research items | OQ6 seed half **answered by research**: seed = `peer pair`/`peer add` (no seed list exists); the tunnel half stays open as **plan Q6** (spike SP-4). OQ7 **answered by research**: target mints its own MCP credential and hooks via `WirePostStart`. OQ8 (`ClaudeProjectDirName` / cwd tolerance) **stays open until spike SP-1** (Story 0.1, ADR-006). OQ9 **answered by research**: handoff summary is generated on the source always, best effort, before the fence. The full OQ-to-Q mapping table is in `requirements.md` `## Open Questions`. | `research/architecture.md` sections 1-2. |
| RA-10 | Flags | "config-file only" | Confirmed; additionally `peer_write_channel` and `session_move` read from config at startup and appear in no mutable RPC. Because they default off, onboarding enables them: the workspace bootstrap script writes them to the workspace `config.json`, and the owner runs `peer enable-moves` once on the owner's instance (RA-6, Stories 13.3 and 13.5). With either flag off, every move endpoint answers `404` (tested in Story 13.4). | stack.md section 7. |
| RA-11 | Out of Scope: "Changing read-only federation semantics for any other operation" | as left | Three small, additive touches of the read-only path are accepted explicitly: (a) the terminal GET signs its query with v2 for v2-capable peers (Story 10.4, T-5 hardening, v1 peers unchanged); (b) the federation snapshot gains an `owner_epoch` field that is a **hint only** and never triggers a destructive action by itself (Story 8.10); (c) mirrored cards hide Archive/Restart/Delete/Pause (Story 12.4). The git-bundle fallback (Story 6.3) is built only after Q2 is answered yes. | Review C13: these changes were justified in the plan but not owner-accepted in the amendments table. |
| RA-12 | Scope item 2 | "... handoff summary + scrollback optional ..." | Terminal scrollback is **not carried** in v1 and has no `MemberKind`; the move dialog says "Does not move: ... terminal scrollback". | ADR-004 item 1, glossary `MemberKind`, review M6; the requirement still listed it (cross-artifact review C1). |
| RA-13 | Scope item 5 and Assumption A-8 | "commit dirty work, push branch to a remote both hosts can reach ... origin is the branch transport" | The source scans the exact commit set for secrets (Story 6.4), commits, and publishes the branch tip to a **dedicated create-only ref `refs/ssq/moves/<move_id>`** on `origin`, never the session branch name and never forced (ADR-005). The target fetches that ref into a new worktree. A host-to-host git bundle remains an owner opt-in (plan Q2). | The requirement text said "push the branch"; the design never pushes the session branch (cross-artifact review C2) and a pre-mortem found that quiesce's auto-commit could publish a secret (P-1). |
| RA-14 | Scope items 8 and 9 | not listed | Two stories without an earlier requirement are recorded as in scope: the explicit operator cleanup of the retained source copy after `FINALIZED` (Story 8.11, justified by the "confidential" classification: a full transcript copy must not live forever) and the observability dashboard (Story 14.4, part of Scope 9 observability). Both are owner-decision items with defaults in plan Q19 and Q20. | Cross-artifact review C5 (scope drift): validation needs a requirement to map them to. |

---

## Domain Glossary
*(Exact names; use them in code, tests and comments. 65 terms.)*

| Term | Definition | Notes |
|------|-----------|-------|
| `MoveID` | ULID minted on the source for one move attempt | Newtype in `session/domain/movespec`; never a raw string |
| `MovePhase` | Sum type of source phases `PREPARING, QUIESCING, TRANSFERRING, IMPORT_REQUESTED, IMPORTED, FENCED, ACTIVATING, FINALIZED` plus terminals `ABORTED, ROLLED_BACK, FORCED_TAKEOVER` | Transition table is pure and exhaustively tested. The set is closed: `NEEDS_ATTENTION`, `*_TIMED_OUT` and `activating_no_pane` are `SubState` flags on a named phase, never phases |
| `SubState` | Closed set of flags carried on a phase row, not phases: `needs_attention` (on source `FENCED`: the pane was still alive after the fence on 3 release attempts, no grant sent), `timed_out` (on any non-terminal phase: its per-step deadline passed; replaces the `*_TIMED_OUT` wording), `activating_no_pane` (on target `ACTIVATING`: the row is `ACTIVATING` at boot with no live pane, nothing started) | UI wording: `needs_attention` and a `FENCED` row without the flag both read "Move not confirmed" and exit code `3`; the audit outcome "Needs attention" means `needs_attention` |
| `TargetPhase` | Target-side phases `PREPARED, RECEIVING, RECEIVED, IMPORTED, ACTIVATING, ACTIVE, ABORTED` | Persisted in the target's own `SessionMove` row; `IMPORTED -> ACTIVATING` and `IMPORTED -> ABORTED` are one CAS each, mutually exclusive (Story 8.15) |
| `MoveRole` | `source` or `target` for a `SessionMove` row | Both hosts persist a row with the same `MoveID` |
| `Epoch` | Per-session monotone integer, bumped only at the commit point (and by a forced takeover) | Newtype `uint64`; persisted, never in memory only |
| `SessionMove` | ent entity: durable state machine and audit record of one move on one host | Table `session_move` |
| `SessionOwnership` | ent entity `(session_uuid PK, owner_host_id, epoch, state, moved_to_host_id, tombstone_at)` | Table `session_ownership`; the fence read |
| `OwnershipState` | `owned`, `fenced_awaiting_activation`, `moved`, `import_pending` | Sum type |
| `SessionMoveStep` | ent entity: idempotency ledger row keyed `(move_id, step)` holding the stored response | Table `session_move_step`; shape of `WebhookRequestLedger` |
| `MoveStepKey` | `sha256(move_id \|\| step_name)` | Replays return the stored response; different body under a seen key is `409` |
| `CommitPoint` | The one durable source write: the `movestore.CommitFence` transaction (ownership `epoch e+1 fenced_awaiting_activation`, tombstone, retention hold, `phase=FENCED`, and `archived_at` written through `instancestore`'s writer via a port), preceded by the live archive CAS `Instance.SetArchivedAtIfNilAndStop` and followed by a synchronous release with a kill-confirm before any grant leaves | Everything before is abortable, everything after rolls forward or forces a takeover |
| `ActivationGrant` | Signed message `{move_id, session_uuid, from, to, epoch, bundle_sha256, nbf, exp}` authorising the target to start | Signed with the source `HostIdentity` under domain tag `ssq-move-grant-v1`. TTL 15 min, enforced by the **source against its own monotonic clock** (an older grant is never sent; `ResumeMove` re-signs with the same `move_id` and epoch); the target's wall-clock check of `exp` is defence in depth with a skew allowance, never a safety input (ADR-003) |
| `ActivationToken` | Opaque `*ActivationToken` (unexported fields) returned only by `movespec.ActivationGrant.Verify`; `activate` rejects `nil` and the zero value with `ErrNoToken` | Grant types, `Sign`, `Verify` and the token live in one package (`movespec`, stdlib `crypto/ed25519`); `hostclaim` only supplies the pinned public key through a `KeyResolver` port |
| `NeverStartedAttestation` | Target-signed statement that it wrote an abort tombstone for `move_id` and never started | Enables post-commit rollback without a forced takeover |
| `AbortTombstone` | Target-side durable record that makes any later `/activate` for that `move_id` fail | Written before the attestation is signed |
| `ForcedTakeover` | Operator action after the commit point with the target unreachable: source unarchives, `owner=source, epoch e+2` | UI states the dual-run risk first |
| `SelfFence` | A host stops, archives and tombstones its copy after a **verified** higher-epoch claim: a `ResponseSignature`-valid `status` response from an `approved` peer bound to our request nonce and audience, carrying an `OwnerClaim` whose owner is the signer | Never triggered by the unsigned snapshot hint (Story 8.10); counter `session_move_fence_conflict_total` |
| `MoveManifest` | Signed JSON first member of a bundle: version, `move_id`, source/target host ids, per-member kind, size, sha256, caps, CLI version, branch tip sha | Strict decode, size capped |
| `MoveBundle` | Framed, length-prefixed container of closed-kind members; no filenames except validated sidecar relative names | `session/movebundle`, pure |
| `MemberKind` | Closed enum `instance, handoff_summary, transcript, sidecar_file, pr_tombstone` (plus `git_bundle` only with ADR-005 bundle mode) | Receiver never maps archive names to paths; scrollback is not carried and has no kind |
| `InstanceProjection` | Allow-list data-only struct derived from `domain.InstanceData`; the only record shape a bundle carries | Reflection test forbids command-bearing fields |
| `ProgramKind` | Enum (`claude`, other kinds) in the bundle instead of `program`/`launch_command` text; target chooses its own command | Closes the `ShellLaunch(Program)` RCE path |
| `StagedUpload` | Target-side `<stagingDir>/<move_id>.part` file plus received-offset state | Mode 0600, dir 0700, TTL swept |
| `ChunkReceipt` | `{offset, length, sha256}` acknowledged by the target for one chunk | Offset-append idempotent |
| `PeerAddress` | `{Kind: direct\|tunnel, Host, Port \| RemoteName}`; tunnel kind is local-only and never gossiped | Held beside the registry entry |
| `TrustState` | `pending`, `approved`, `revoked` on a pinned peer, separate from the TOFU pin | Sum type; `Advertise` can never change it |
| `PeerTrust` | `{HostID, PublicKey, Fingerprint, TLSPin, State, MayMoveToPeer, MayAcceptFromPeer, DisplayName, ApprovedAt}` | `session/peertrust`, file-backed 0600. Directions are from the local host's view: `MayMoveToPeer` = I may send sessions to it, `MayAcceptFromPeer` = it may send sessions to me; pairing sets both |
| `Fingerprint` | SHA-256 of the Ed25519 public key shown as 16 groups of 4 hex characters (256 bits) | Same string in CLI and UI; there is no short code. The operator types it from the other host's console at the `peer approve` prompt. Display rule (ADR-001 item 3): any fingerprint printed on the owner's host (`peer list`, `peer add`, the Peers dialog) is the value the *other* host presented, labelled display-only, never a trust root, and never accepted as approval input |
| `TLSPin` | SHA-256 of the peer's TLS leaf SubjectPublicKeyInfo carried in the signed advertisement | Checked in `VerifyPeerCertificate` for move traffic only |
| `PairingOffer` | Single-use 130-bit code (26 base32 characters), TTL 300 s, printed by `peer pair-offer` with the host fingerprint | Stored only as a hash; entered on the owner side at a prompt or stdin, never argv |
| `PairingProof` | `HMAC(code, tag \|\| S_id \|\| S_pub \|\| S_pin \|\| T_id \|\| T_pub \|\| T_pin \|\| n_S \|\| n_T)` exchanged both ways with distinct direction tags; the code never crosses the wire | Binds both identities, both public keys, both TLS pins and both nonces, so a relay cannot substitute a pin or key |
| `PeerRequestV2` | The `peer-request-v2` signed request: method, path, canonical query, timestamp, nonce, audience, body sha256 | `session/hostclaim/peer_request_v2.go`; v1 untouched |
| `NonceCache` | Bounded in-memory map `(host_id, nonce)`, TTL 2x skew, process-start-time floor, per-host quota; `Peek` before the trust gate, `Commit` only after it | Eviction counted; one host can evict only its own entries |
| `SigVersionPolicy` | Table path to minimum signature version; read-only federation paths `1`, every move path `2` | v1 on a v2 path is rejected |
| `ResponseSignature` | `X-Peer-Resp-Sig` over `request_nonce \|\| status \|\| sha256(body)` by the responder | Client verifies before acting |
| `PreflightReport` | Ordered list of `PreflightCheck{Name, Result pass\|fail\|warn, Blocking, FixHint}` from `prepare` | Dry-run mode returns it and changes nothing |
| `FallbackReason` | Closed enum `transcript_too_large, transcript_missing, resume_not_found, program_unsupported, cli_version_older` | Metric label and UI copy source |
| `TranscriptMode` | `resumed` or `summary_fallback` reported by the target at activation | Never silent |
| `MoveRef` | Dedicated git ref `refs/ssq/moves/<move_id>` created create-only on `origin` | Deleted after `FINALIZED`; fallback name per ADR-005 |
| `TipSHA` | Branch tip commit sha recorded in the manifest and verified after fetch | Fails closed on mismatch |
| `QuiesceResult` | `{CommittedSHA, ApprovalsCancelled, SummaryReady, WorktreeRetained}` from the source quiesce | Quiesce keeps the worktree and Claude UUID |
| `SessionPort` | Consumer-side port in `sessionmove`: Quiesce, EnterHold, ExportProjection, ImportProjection, StartImported, Fence, ReleaseAndConfirm, PaneAlive, UnarchiveForMoveAbort, Resume | Adapter lives in `server/dependencies_sessionmove.go`. `Fence` step 1 is the in-memory live archive CAS only and must not persist `archived_at` (Story 4.2); `PaneAlive` is backend-neutral (Story 8.16) |
| `PaneAlive` | `SessionPort.PaneAlive(uuid) (alive bool, err error)`, implemented over `session/procbackend` (the registry that started the pane: tmux, tymux, native) | Every kill-confirm (quiesce, release before the grant) and every no-live-pane check (activate) uses it, never a literal `tmux has-session`; `prepare` refuses a backend with no liveness test as `backend_unsupported` |
| `SecretScanner` | Consumer-side port in `session/movegit`: scans the exact set the quiesce commit will stage and returns file paths only, never contents | Adapter in `server/dependencies_sessionmove.go` over `server/services/secretscan` (own `isolate_` depguard row) |
| `MoveSettings` | Config namespace `move_settings.*` (caps, deadlines, grant TTL, staging dir, `allow_bundle_transport`, `carry_ignored_globs`) | Renamed from `session_move.*` so it cannot collide with the boolean flag `session_move` in `config.json` (Story 0.7 item 2, Story 11.1) |
| `CapabilityReport` | Signed `status` payload `{flags, cli_version, resume_self_test, clock_offset_ms, backends, path_len_class}` | Lets `peer status`, `prepare` and `DryRunMove` show why a freshly bootstrapped workspace cannot receive (Story 13.6) |
| `EnableMoves` | Local CLI `stapler-squad peer enable-moves`: edits `session_move` and `peer_write_channel` to `true` in the local `config.json`, prints the restart instruction | Operator-only; no RPC, no route (Story 13.5) |
| `GitPort` | Port: CommitDirty, PublishRef, EnsureRepo, FetchIntoWorktree, Preflight | Adapter over `session/movegit` |
| `TranscriptPort` | Port: Snapshot, Place, SelfCheck | Adapter over `session/movetranscript` |
| `PeerClient` | Port: signed v2 POST/GET with pin and response verification | Adapter over `server/services/peerhttp` |
| `peerhttp` | Extracted kernel: TLS-pinned peer client, SSRF dial guard, `PeerAddress` dialers | Leaf extracted from `federation` |
| `authfence` | Extracted `requireAuthenticatedCaller` helper (token or session) | Leaf extracted from `remote` |
| `WirePostStart` | Extracted function: hook injection, MCP provider, listeners, status manager and controller after a start | Called by the create pipeline and by `sessionmove` |
| `AuthenticatedCaller` | Request carrying the local API token or a signed-in session | Same fence as remote-command-transport ADR-002 item 6; token-holding agent is the stated residual |
| `OperatorOnlyChannel` | The TTY CLI `stapler-squad peer ...` or a hand edit of the trust file; no RPC | ADR-001 |
| `SpikeReport` | Measured outcome of one Epic 0 spike with its decision | Recorded in the named ADR |
| `MoveAuditRecord` | The persisted per-move outcome (both hosts) shown in "Move details" | Includes `FallbackReason` and caller credential kind |
| `GateM` | Merge of `sdd/remote-command-transport` | Phase B starts after it |
| `MoveHold` | Per-session exclusive state `MoveHoldID` published in the instance snapshot from `PREPARING` until a terminal outcome; every start-deciding automation and every mutating user RPC refuses a held session | `Instance.EnterMoveHold`; checked next to `IsArchived()`. The snapshot field is in memory, but the hold is **restored at boot from the persisted non-terminal pre-`FENCED` `session_move` row** by `applyMoveStateAtBoot` before any automation registers (Story 8.12) |
| `PreFenceRecheck` | Check inside the fence sequence: pane dead, `sha256(transcript)` and branch tip equal the manifest | Failure aborts pre-commit; never fences a changed session |
| `OwnerClaim` | `{session_uuid, owner_host_id, epoch}` returned in a signed `status` response; valid only if `owner_host_id` equals the response signer **and the signer has a `MoveRelationship` to the uuid** | The only input that may trigger `SelfFence` |
| `MoveRelationship` | The signer is a counterparty (source or target, any terminal state) in a persisted `session_move` row for that `session_uuid` on this host, or is the host named by the ownership row's `moved_to_host_id` or by `moved_from` for it (the session's origin chain) | An approved peer with no relationship to the uuid cannot stop it (adversarial re-review N2) |
| `ExpectedEpoch` | Epoch the target records at `prepare` from the source's `epoch_next`; `activate` requires `grant.epoch == ExpectedEpoch` and `> ownership.epoch` | Replaces the circular `owner==self && epoch==grant.epoch` check |
| `PeerSnapshotSource` | Consumer-side port in `sessionmove` delivering mirrored-peer snapshots; adapter wraps `federation` in the composition root | Keeps `sessionmove` from importing `federation` |

---

## Pattern Decisions

| Component | Pattern Chosen | Source | Alternative Rejected | Reason |
|-----------|---------------|--------|---------------------|--------|
| Move protocol shape | Two-phase move with a single local commit point (fence-first), not consensus | Kleppmann DDIA (fencing tokens, epochs) | Exactly-once delivery; 2PC with a coordinator; "confirm then archive" | Two-generals: a lost ack must not decide safety (`research/architecture.md` 5.4, pitfalls D-1) |
| Move state | Persisted table-driven FSM with compare-and-set on `(move_id, phase, epoch)` | PoEAA State + Repository | `looplab/fsm`; Temporal; durable-workflow library | Persistence and epoch fence are the hard part and are not provided by libraries (`research/build-vs-buy.md` 6) |
| Phase and ownership types | Sum types (`MovePhase`, `OwnershipState`, `TrustState`, `MemberKind`) with exhaustive switches | type-driven-design | string constants checked ad hoc | Compiler/lint-enforced exhaustive handling |
| Identifiers | Newtypes `MoveID`, `Epoch`, `HostID` usage, `Fingerprint`, `TLSPin` | type-driven-design / primitive-obsession-checklist | raw strings and ints | Prevents mixing session uuid, move id, host id |
| Activation fence | Capability type: opaque `*ActivationToken` returned only by `ActivationGrant.Verify`, living with grant `Sign`/`Verify` in `movespec`; `activate` rejects nil and zero; plus the target `ACTIVATING` CAS and the `noarchivedrevival` file-set entries | type-driven-design (parse, don't validate) | A runtime `if grantOK` before `Start(false)` | The token gates `activate` only (`Start(false)` stays callable elsewhere), so the real fence is token + single CAS + analyzer ratchet, not the type alone |
| Activate/abort exclusion | One CAS from `IMPORTED` decides: `ACTIVATING` or `ABORTED`; attestation only from the post-CAS `ABORTED` row | PoEAA State + optimistic concurrency | Check-then-act on an abort-tombstone set | A slow `Start` plus a rollback otherwise signs "never started" while the target is starting (review B1) |
| Move window exclusion | `MoveHold` snapshot state + kill-confirmed quiesce + `PreFenceRecheck` + synchronous release before the grant | Pessimistic per-aggregate lock | Relying on `IsArchived()` alone | The pane could be revived or the transcript changed between quiesce and commit; archive in the DB alone kills nothing for up to 5 min (review B4) |
| Self-fence authority | Act only on a signed, request-bound `OwnerClaim` from an approved peer **that has a `MoveRelationship` to the uuid**; the snapshot field is a hint | least privilege, authenticated reads | Acting on the unsigned read-only snapshot; trusting any approved peer | The read-only channel has open enrolment and no response signature (review B2); any approved peer could otherwise stop any session (re-review N2) |
| Pane liveness | Backend-neutral `SessionPort.PaneAlive` over `session/procbackend`; `prepare` refuses a backend without a liveness test | Strategy over the existing backend registry | Literal `tmux has-session` in every kill-confirm | tymux and native sessions would pass a tmux check while the process lives (pre-mortem P-2) |
| Commit-set secret scan | Consumer-side `SecretScanner` port run over the exact set the quiesce commit stages, blocking unless a per-move explicit override | Ports and Adapters over `server/services/secretscan` | Scanning only ignored-file names | An untracked, non-ignored secret would be auto-committed and published to `origin` (pre-mortem P-1) |
| Peer approval | Operator types the full 256-bit fingerprint from the other console at a TTY prompt; no short code; UI never supplies the value | Syncthing device-ID comparison, SSH host-key practice | 6-digit code derived from the key | 20 bits is grindable in seconds (review B3) |
| Bundle record | Anti-corruption allow-list projection `InstanceProjection`, strict decode | PoEAA Data Transfer Object + Anti-Corruption Layer (DDD) | Carrying `domain.InstanceData` verbatim | `program`/`launch_command`/`existing_worktree` are executed or used as paths (pitfalls T-6) |
| Bundle container | Framed, closed-kind members, no archive names | security-by-construction | `tar` + `zstd` with an extractor | Most tar-slip cases become inexpressible (`research/build-vs-buy.md` 2) |
| Signing | Versioned bespoke Ed25519 payload with domain separation, nonce, audience, body hash | existing `hostclaim` pattern | RFC 9421 library; mTLS only; Tailscale | One codebase, no interoperability value; keeps v1 deployed peers working |
| Transport confidentiality | Leaf-cert pin in the signed advertisement | TOFU pinning | Sealed-box (kept as fallback); `InsecureSkipVerify` | Simplest, no dependency; fallback gated by SP-3 |
| Peer trust | Separate approval state next to TOFU pin, set only by an operator-only channel | Syncthing device approval | Gossip-inherited trust; approval via token-fenced RPC | A token-holding agent must not self-approve (ADR-001) |
| Persistence | Repository + Data Mapper: leaf store `movestore` embedded in `EntRepository`, DTOs in `session/domain` | PoEAA | New columns on the hub `Session` table | Leaf rules; no hub growth; both hosts run both tables |
| Idempotency | Request ledger keyed `(move_id, step)` written in the same tx as the effect | `WebhookRequestLedger` precedent | In-memory dedupe | Survives crash-restart |
| Service orchestration | Service Layer (`sessionmove`) with consumer-side ports and a Composition Root adapter file | PoEAA / Hexagonal | Calling `session/instance` and `git` directly from handlers | Testability, leaf import rule |
| Peer HTTP client | Extract-then-share kernel `peerhttp` | Refactoring (Extract Class) | Import `federation` from `sessionmove`; copy the code | Sibling-leaf import rule; drift |
| Post-start wiring | Extract Function `WirePostStart` | Refactoring | Copy ~60 lines into the import path | Drift risk documented in architecture 4.2 |
| Branch transport | Dedicated create-only ref, never the user's branch name, never force | git semantics | Push to the session branch; force-push; `git` CLI | G-1/G-2; policy forbids shelling out |
| Transcript on the target | Place a copy under `ClaudeProjectDirName(targetWorktree)`, verify before start; summary restart as Strategy fallback | Strategy (GoF) | Silent fresh conversation on stale UUID | Success metric 4 |
| Re-registration | Nothing carried; the target recomputes MCP URL, credential, hooks, listeners | least privilege | Carrying `mcp_server_url`, tokens, proofs | Pitfalls T-14; architecture 2.1 |
| Failure testing | Fault-injection seam at every persisted write plus kill-at-transition matrix | Chaos / property testing | Hand-written scenario tests only | Metric 2/3 require every boundary |
| Feature gating | `featureflags.Spec` `ConfigOnly` flags `session_move`, `peer_write_channel` | existing registry | UI-mutable flag | An unauthenticated listener must not be able to enable a write channel |
| UI operator surface | Separate Peers page, kind-neutral move dialog, polled unary `GetMoveStatus` | nav-facade rules, ux.md | Tab in Settings > Remotes; streaming progress | SSH remotes and peers are different models; `ssq` omits streaming RPCs |

---

## Tech Debt Disposition

| Area | Existing Issue | Disposition | Justification |
|------|----------------|--------------|----------------|
| `session` hub (about 9.5k top-level lines) | Hub still being split | **Isolate via seam** | All new logic in new leaves (`movespec`, `movebundle`, `movestore`, `peertrust`, `movegit`, `movetranscript`); the hub gets only `initStores()` registration and `Storage`/`Instance` calls through ports |
| `server/services` hub (about 42.6k top-level lines) | Hub | **Isolate via seam + two refactor-first extractions** | New leaves `server/services/sessionmove` and `server/services/peerrpc`; prerequisites `WirePostStart` (5.1) and `peerhttp`/`authfence` (5.2, 5.3). The hub gets one `UnarchiveSession` guard (Story 4.5), counted against its budget row with a `scoping-budget-raise:` commit line if it grows |
| `session/instance` (`Instance` hotspot) | `Instance` is the large aggregate | **Extend as-is** (not isolated behind a leaf) | `QuiesceForMove`, `ResumeAfterMoveAbort`, `EnterMoveHold`, `UnarchiveForMoveAbort` are methods on `Instance` because only the aggregate can stop its own pane and publish its snapshot. They live in two new files (`instance_move.go`, `move_hold.go`), read state only via `Snapshot()`, add one additive snapshot field (`MoveHoldID`), and add no branch to existing methods; the hotspot grows by those two files only. Logic that does not need the aggregate stays in `sessionmove` behind `SessionPort` |
| `server/services/sessioncreate/pipeline.go:286-345` | Create pipeline mixes Start with post-start wiring | **Refactor-first** | Extract `WirePostStart` before the import path exists (Story 5.1) |
| `server/services/federation` (`session_federation_dial.go`, `PeerTLSTransport`) | Client and SSRF guard live in a leaf another leaf needs | **Refactor-first** | Extract `peerhttp` with no behaviour change (Story 5.2); regression gate is the existing federation tests |
| `server/services/remote` `requireAuthenticatedCaller` | Helper lives in a sibling leaf | **Refactor-first** | Extract `authfence` after Gate M (Story 5.3) |
| `session/hostclaim` (17 files) | Small leaf, signing v1 | **Extend as-is** | New files only (`peer_request_v2.go`, `nonce_cache.go`, `grant.go`); `AuthorizePeerRequest` v1 untouched; adds no new violation |
| `server/middleware/auth.go` `exemptPeerPaths` | Exact-match allow-list | **Extend as-is** | Add exact paths only |
| `session/instance/instance_claude.go:20-50` | Stale `--resume` clears the UUID silently | **Isolate via seam** | Move-start path sets a `MoveStartContext` so the clear is replaced by an explicit `FallbackReason` (Task 7.4a); the silent behaviour for ordinary sessions is unchanged; the file stays in the analyzer set and keeps its lexical guard |
| `session/git` | 60 s fixed push timeout, no create-only push | **Extend as-is** (add methods) | Add `PushRef`, `FetchRef`, `ListRemoteRef` methods that take a context; not a new instance of an existing violation |
| `noarchivedrevival` analyzer file set | Lexical, in-scope list | **Extend as-is** | Add every new start/unarchive site: `server/services/sessionmove/{activate,recover,rollback,import,adapter_session}.go` and `session/instance/instance_move.go`, with a mutation test per file; re-key (drop) the `federation/session_federation_dial.go` entry when Story 5.2 moves it, and run `go test ./tools/ci/guardpaths` in that story |
| `server/dependencies.go`, `main.go` | Composition-root hotspots | **Extend as-is** | New file `server/dependencies_sessionmove.go`; one-line registrations in existing files |
| `session/sshremote/approval_relay.go`, `ExecutionTarget` remote model | Remote vs peer duality not unified | **None identified** for this project | A move converts to a peer-owned session only; remote sessions are refused with a clear reason (Story 9.4) |

---

## Migration Plan

Additive ent tables only; no change to the hub `Session` table; no `ConfigVersion` bump.
- **Migration file**: none. `client.Schema.Create` at startup (`session/ent_repository.go:205-222`) creates `session_move`, `session_ownership`, `session_move_step`. Schema files: `session/ent/schema/session_move.go`, `session_ownership.go`, `session_move_step.go`. Generated output is not committed (`.gitignore` already excludes it); run `go run -mod=mod entgo.io/ent/cmd/ent generate --feature sql/upsert ./session/ent/schema`.
- **Reversibility**: removing the binary change leaves three unused tables; no existing column is altered. Tombstoned sessions stay readable with the flag off.
- **Zero-downtime strategy**: tables are created on next start; the `session_move=false` default means no code path reads them except the retention hold and the `UnarchiveSession` guard, both of which treat an absent row as "not moved".
- **Config**: new keys `peer_trust_path` and the `move_settings.*` namespace (caps, deadlines, grant TTL, staging dir, `allow_bundle_transport`, `carry_ignored_globs`) read from `config.json`; absent keys use defaults. The namespace is `move_settings`, not `session_move`, so the boolean flag `session_move` and its settings object cannot collide as one JSON key (cross-artifact review C8; Story 0.7 item 2 confirms how `ConfigOnly` flags are read, Story 11.1 tests both shapes in one file).
- **Per-session fields**: `fallback_reason` and `moved_from` live only on the `session_move` row and are read through the store; nothing is added to `InstanceData` or the hub `Session` table (the one additive `MoveHoldID` is an in-memory snapshot field, not a column).
- **Peer wire**: additive proto/JSON fields only (`tls_pin` in the advertisement under a versioned signing payload; `owner_epoch` in the federation snapshot); older peers ignore unknown fields. `protobreaking` check passes on additive messages.
- **Rollback procedure**: (1) set `session_move=false` in config and restart; (2) in-flight moves stay in their persisted phase and show "Move paused: feature off"; (3) pre-commit rows are aborted by the recoverer on next enable; (4) tombstoned sources remain archived and held; (5) revert PR drops code, tables stay inert.

## Observability Plan

- **Logs**: one structured `slog` line per state-machine transition with `move_id`, `session_uuid` (never title), `peer_host_id`, `role`, `phase`, `error_class`; one line per rejected peer request with bounded `reason`. Never log bundle bytes, transcript text, signatures, nonces, tokens, grant bytes, remote URLs.
- **Metrics** (OpenTelemetry, bounded labels): `session_move_total{outcome,phase}`, `session_move_duration_seconds{phase}`, `session_move_step_duration_seconds{step}` (one per step over 100 ms: prepare, quiesce, chunk, commit, import, activate), `session_move_bundle_bytes`, `session_move_fallback_total{reason}`, `session_move_fence_conflict_total`, `session_move_orphan_total`, `peer_approval_denied_total{reason}`, `peer_signature_rejected_total{reason in bad_signature,replayed_nonce,body_mismatch,audience_mismatch,downgrade,untrusted,skew}`, `peer_nonce_cache_evictions_total`, `session_move_fence_probe_total{result}`, `session_move_activation_race_total{winner in activate,abort}`, `session_move_hold_skip_total{caller}`.
- **Audit**: `session_move` rows are the audit record on both hosts (outcome, fallback reason, caller credential kind `bearer|cookie|peer`); shown in "Move details".
- **Alerts**: no pages. A move non-terminal beyond its per-phase deadline raises a persistent notification (Story 14.3); an unconfirmed FENCED move beyond the activation deadline raises it with the `Finish move` / `Take it back here` actions.

## Risk Control

- **Feature flags**: `session_move` (default off) gates operator RPCs and peer endpoints; `peer_write_channel` (default off) gates the signed POST handlers and the pairing endpoint. Both `ConfigOnly: true`, read from the config file at startup, `UpdateFeatureFlag` refuses them. A peer endpoint returns `404` when its flag is off (no oracle), `403` for an unapproved peer. **Enabling is part of onboarding** (cross-artifact review B2): the bootstrap script sets both in the workspace `config.json` (Story 13.3), and the owner runs `stapler-squad peer enable-moves` once on the owner's instance (Story 13.5, a local config edit, never an RPC); Story 13.4 starts both instances with the flags off, asserts `404`, then enables them through exactly those two steps.
- **Dry-run**: `DryRunMove` runs `prepare` only (reachability, trust, claude present/authenticated, CLI version, disk, repo present or clonable, can-push, protected branch, LFS/submodules, ignored-file list, pending approvals, same-uuid/title/path collisions); secret scan of the exact commit set, backend liveness support, clock offset and CLI version from the target's `CapabilityReport`; no state change on either side except a TTL soft reservation that dry-run does not take.
- **Rollback**: pre-commit abort resumes the source pane automatically; post-commit `RollbackMove` needs a `NeverStartedAttestation` or `--force-takeover`, and a forced takeover first probes the target and refuses if it answers; flag-off leaves tombstones readable; PR revert for code.
- **Staged rollout**: (1) owner source and one peer, flag on, dry-run only; (2) one real move of a scratch session to a real workspace (owner device run); (3) soak of repeated ping-pong moves; (4) flag default stays off in defaults until the owner approves a separate default-flip PR.
- **Security gate**: independent `code:review` security pass plus owner sign-off on the v2 signer/verifier pair, the extractor, and the FSM CAS before the flag is ever enabled outside tests (build-vs-buy "riskiest places").

## Unresolved Questions
*(Each has a recommended default; the plan proceeds on the default and nothing blocks a start. The owner may override; the named story re-opens only if the answer differs.)*
- [ ] Q1 Trust gate scope: gate move capability only (default) vs also gate read-only federation by approval - affects Story 2.1 copy and 12.1 - owner: Tyler. Default: move capability only; read-only stays open.
- [ ] Q2 Branch transport: dedicated create-only ref on `origin` (default) with an opt-in host-to-host git bundle fallback (default off) - blocks Story 6.3 enablement, not build - owner: Tyler.
- [ ] Q3 Target-initiated pull ("bring here") in v1 - default no (A-7), follow-up; affects Story 12.4 mirrored-card action - owner: Tyler.
- [ ] Q4 Backlog links - default: item stays on the source, moved session stores a deep link `moved_from{host_id, backlog_item_id}` (Story 9.2) - owner: Tyler.
- [ ] Q5 Ignored files (`.env`) - default carry nothing, list them in preflight, config allow-list `move.carry_ignored_globs` empty (Story 6.2) - owner: Tyler.
- [ ] Q6 Tunnel for workspaces behind a command wrapper (the open half of requirements OQ6; the seed half is answered by research): `peer-bridge` subcommand (default) vs SSH `direct-tcpip` - blocks Story 13.2 variant - gated by spike SP-4 (0.4) - owner: Tyler runs the workspace spike.
- [ ] Q7 TLS pin (default) vs sealed-box bundle encryption - gated by spike SP-3 (0.3) - blocks Task 2.2a and ADR-002 final status - owner: agent decides from SP-3, Tyler confirms.
- [ ] Q8 Target title collision: default refuse in `prepare` naming the conflicting session; optional auto-rename recorded in audit (Story 8.2) - owner: Tyler.
- [ ] Q9 Defaults: chunk 4 MiB, bundle compressed cap 256 MiB and decoded cap 1 GiB, grant TTL 15 min (re-signed with the same `move_id` and epoch by `ResumeMove`; the earlier 24 h default widened the dual-run window of a stored grant, review C5b), per-step deadlines (prepare 30 s, chunk 60 s, import 5 min, activate 60 s), ping-pong cooldown 120 s - all config - owner: Tyler may tune.
- [ ] Q10 Quiesce keeps the worktree via a new `Instance.QuiesceForMove` (default) vs reusing full `Pause` - gated by spike SP-6 (0.6) - blocks Task 8.4b - owner: agent decides from SP-6.
- [ ] Q11 Peers page placement: separate page `settings/peers` (default) vs tab in `settings/remotes` - blocks Story 12.1 - owner: Tyler.
- [ ] Q12 Non-Claude program: default summary restart if `ProgramKind` supports it else refuse (Story 9.4) - owner: Tyler.
- [ ] Q13 External-claim citations in `research/features.md` 1.2 are EXTERNAL/unverified; not relied on by any ADR decision - owner: agent re-fetches before any citation.
- [ ] Q14 Split `sessionmove` further into a target-side receiver leaf (`server/services/movetarget`: prepare/chunk/commit/import/activate/staging) and the source driver - default: one leaf for v1 with `PeerService` already carved out to `peerrpc`; split when the scoping budget row for `sessionmove` is first exceeded (Story 16.1 reads the budget output) - owner: agent decides from `scoping budget --init`, Tyler confirms.
- [ ] Q15 Tombstone placement in lists (S5 of `design/ux.md`): default the moved source stays in the existing archived grouping with its "Moved to <peer>" badge; no "Recently moved" group - affects Story 12.4 - owner: Tyler.
- [ ] Q16 Trust direction at approval: default pairing and `peer approve` grant both directions (`MayMoveToPeer` and `MayAcceptFromPeer`) so move-back works; `peer approve --direction send|receive|both` narrows it - affects Stories 2.1, 2.4 - owner: Tyler.
- [ ] Q17 Workspace trust on the target: default never pre-seed trust for an untrusted repo identity (the standard trust dialog appears, `awaiting_trust`); pre-seed only when the repo identity is already trusted on the target (ADR-006 item 2, review C9) - affects Stories 8.6, 9.1 - owner: Tyler.
- [ ] Q18 Phase A landing: **default is the coordinated registration PR** (Story 16.0, append-only rows) landing as soon as the first Phase A leaf exists, coordinated with the owner of `sdd/remote-command-transport`; the alternative is a stacked, unmerged Phase A branch. Either way the overlap check is re-run at the start of each overlap-gated story and Phase A rebases onto `main` at every phase boundary, not once (pre-mortem P-6) - owner: Tyler.
- [ ] Q19 Source-copy cleanup (Story 8.11, `DeleteMovedSourceCopy` and `ssq sessions move-cleanup`): no requirement named it before; it is justified by the "confidential" classification (a full transcript copy must not live forever) and recorded as RA-14. Default: keep it, explicit operator action only, never automatic. Owner may drop it, which removes Story 8.11a and Task 12.5c and leaves the retained source artifacts to manual deletion - owner: Tyler.
- [ ] Q20 Observability dashboard (Story 14.4): part of Scope 9 observability (RA-14), not individually requested. Default: keep. Owner may drop it with no effect on any other story - owner: Tyler.
- [ ] Q21 Direct-tcpip tunnel adapter (Task 13.2b): built only if spike SP-4 shows it works and the owner prefers it over `peer-bridge`. Default: not built - owner: Tyler decides after SP-4.

## Dependency Visualization

```
Phase 0 (spikes, parallel)
 0.1 SP-1 resume/cwd --------> ADR-006, 7.3 scope
 0.2 SP-2 go-git fetch/ref --> ADR-005, 6.1/6.2 scope
 0.3 SP-3 tlscert/pin -------> ADR-002, 2.2a
 0.4 SP-4 tunnel (needs GateM + real workspace) -> ADR-007, 13.2
 0.5 SP-5 retention hold ----> 4.5
 0.6 SP-6 automation/quiesce -> ADR-003 imported-state, 8.4b
 0.7 SP-7 small confirmations -> 2.2, 3.3b, 9.x, 11.1
        |
Phase A (no overlap with the other branch's files; per-package BUILD.bazel by gazelle in each story; shared rows in 16.0)
 16.0 registration PR (append-only rows; coordinated, or rebased after Gate M)
 1.1 -> 1.2 -> 1.3          2.1 -> 2.2 -> 2.3 -> 2.4 -> 2.5 (flags via consumer-side FlagReader port)
 3.1 -> 3.2 -> 3.3 -> 3.4   3.1 -> 3.5        4.1 -> 4.2 -> 4.3 -> 4.4 -> 4.5
 6.1 -> 6.2 -> 6.4 secret scan -> (6.3 only if Q2=yes)   7.1 -> 7.2 -> 7.3 -> 7.4 -> 7.5
 5.1 WirePostStart, 5.2 peerhttp: overlap-gated (start when `git diff --name-only main...sdd/remote-command-transport` shares no file)
        |
   ===== GATE M: remote-command-transport merged (needed by 5.3, 11.x, 13.1, 10.4 and any story whose files overlap) =====
        |
Phase B
 5.3 authfence
 11.1 flags -> 11.2 wiring (wires FlagReader) -> 8.1 skeleton -> 8.2 prepare -> 8.3 chunk/commit
                      |            |             |
                      +-> 8.12 MoveHold -> 8.4 quiesce   8.6 target import -> 8.13 import over tombstone
                                \         /
                              8.16 PaneAlive (before 8.4, 8.14, 8.7b, 8.15)
                              8.5 drive loop -> 8.14 pre-fence recheck + release -> 8.7 commit+grant
                                                  -> 8.15 target ACTIVATING CAS + re-drive + release CLI -> 8.8 recovery
                                                      |                    |
                              9.1-9.4 re-registration |              8.9 operator RPC -> 8.10 detective (probe) -> 8.11 source cleanup
                                                      v
  10.1 proto -> 10.2 registry/ssq -> 10.3 peerrpc -> 10.4 terminal v2
  13.1 tunnel dialer (after 5.2) -> 13.2 peer-bridge -> 13.3 bootstrap -> 13.5 enable-moves -> 13.6 capability report -> 13.4 flags-off-then-enabled pairing e2e
  12.1..12.8 UI (after 10.1)      14.1..14.4 observability (parallel with 8.x)
  15.1 failure-injection (after 8.15) -> 15.2 security -> 15.3 integration -> 15.4 e2e -> 15.6 regression gate -> 15.5 real run/soak
  16.1 Phase B leaf rows (after each leaf stable) -> 16.2 docs -> 16.3 index/rules
```

---

## Phase 0: Spikes (measure before committing)

### Epic 0: Spikes
**Goal**: Replace each UNKNOWN in the research with a measured result and record the decision it gates. Spikes write only to `project_plans/session-move-federation/spikes/` and the named ADR; no product code.

#### Story 0.1: SP-1 Claude `--resume` across a path rename (gates ADR-006, Story 7.3)
**As a** planner, **I want** measured behaviour of `claude --resume` with a transcript copied under a renamed project dir, with and without the embedded `cwd`, with and without the sidecar dir, **so that** ADR-006 chooses copy-as-is, JSON-aware cwd rewrite, or summary-only.
**Acceptance Criteria**:
- A 4-variant outcome table on the installed CLI version is committed to ADR-006 Evidence.
  - *Given* CLI `2.1.341`, a fixture session `7f3c2a10-1111-4222-8333-944455556666` whose transcript contains the marker `ssq-marker-41`, source cwd `/tmp/ssq-src/wt-a`, and sidecar `7f3c2a10-.../subagents/a1.jsonl`, *When* the transcript is placed under `~/.claude/projects/-tmp-ssq-dst-wt-b/` and `claude --resume 7f3c2a10-1111-4222-8333-944455556666 -p "repeat the marker"` is run from `/tmp/ssq-dst/wt-b` for variants V1 (as-is), V2 (embedded cwd rewritten to `/tmp/ssq-dst/wt-b`), V3 (sidecar omitted), V4 (also `file-history` omitted), *Then* the table records for each variant whether stdout contains `ssq-marker-41` and the exit code.
**Files**: `project_plans/session-move-federation/spikes/sp1-resume.md`, `project_plans/session-move-federation/spikes/sp1-fixture/` (throwaway), `decisions/ADR-006-*.md` (Evidence section)
##### Task 0.1a: Build fixture and run four variants (S)
- Create the fixture in a throwaway dir, run each variant, capture only stdout markers and exit codes (never transcript text into the table).
- Files: `spikes/sp1-resume.md`, `spikes/sp1-fixture/`
##### Task 0.1b: Record decision (XS)
- Edit ADR-006 Evidence and set the cwd/sidecar decision; update Story 7.3 scope line in this plan's outcome table (below, "SP outcome table").
- Files: `decisions/ADR-006-transcript-carry-and-handoff-summary-fallback.md`

#### Story 0.2: SP-2 go-git fetch into a new worktree and push of a dedicated ref (gates ADR-005, Stories 6.1-6.2)
**As a** planner, **I want** proof of whether the fork can fetch an origin-only branch into a fresh clone's new worktree and push `refs/ssq/moves/<id>` create-only, **so that** ADR-005 picks the ref name and the fork-change scope.
**Acceptance Criteria**:
- Fetch/worktree and ref-push results recorded for a local bare remote and a scratch private GitHub repo.
  - *Given* a scratch repo with branch `claudesquad/spike-a` at tip `a1b2c3d` existing only on `origin`, and a fresh clone on the target with no local branch, *When* the go-git backend `Fetch` runs refspec `+refs/ssq/moves/01JEXAMPLEMOVE:refs/heads/claudesquad/spike-a` and a worktree is added, *Then* worktree HEAD is `a1b2c3d` and `git status` (oracle) is clean.
  - *Given* the same ref already at `a1b2c3d`, *When* a second push of `refs/ssq/moves/01JEXAMPLEMOVE` with tip `e4f5a6b` is attempted create-only, *Then* it is rejected and the remote ref is still `a1b2c3d`; and the report states whether GitHub accepted the custom ref namespace.
**Files**: `spikes/sp2-git.md`, `decisions/ADR-005-branch-transport-dedicated-ref.md`, throwaway `spikes/sp2-harness_test.go.txt`
##### Task 0.2a: Harness against local bare repo and the scratch GitHub repo (M)
- Read `backend.FetchRequest` fields and `GitWorktree.Setup`; use the CLI only as oracle (policy `session/git/AGENTS.md`). Needs a scratch private repo from the owner.
- Files: `spikes/sp2-git.md`, harness file
##### Task 0.2b: Record decision (XS)
- Set ADR-005 ref name (`refs/ssq/moves/<id>` or fallback branch `claudesquad/move/<id>`) and whether Story 6.1 needs a fork change.
- Files: `decisions/ADR-005-*.md`

#### Story 0.3: SP-3 tlscert persistence and cert pinning (gates ADR-002, Task 2.2a)
**As a** planner, **I want** to know if the served TLS leaf SPKI is stable across restarts and that `VerifyPeerCertificate` pinning works with the peer client, **so that** ADR-002 chooses pin or sealed box.
**Acceptance Criteria**:
- Stability and pin behaviour recorded.
  - *Given* the `--remote-port` server restarted twice, *When* the leaf SPKI SHA-256 is read before and after, *Then* the report states `stable` or `rotates` and, if it rotates, whether the CA persists and how re-pin on rotation works.
  - *Given* a pinned client with `VerifyPeerCertificate` expecting SPKI `3f9a...`, *When* it connects to a server presenting a different cert, *Then* the handshake fails before any HTTP byte is sent.
**Files**: `spikes/sp3-tls.md`, `decisions/ADR-002-*.md` (read-only code: `server/tlscert/`)
##### Task 0.3a: Read tlscert, prototype pin test (S)
- Throwaway test using `httptest` plus the tlscert generator.
- Files: `spikes/sp3-tls.md`
##### Task 0.3b: Record decision (XS)
- Files: `decisions/ADR-002-*.md`

#### Story 0.4: SP-4 Peer tunnel through a command wrapper (gates ADR-007, Story 13.2; waits for Gate M and a running workspace)
**As a** planner, **I want** to measure whether the peer port is reachable via `direct-tcpip` and via a `peer-bridge` over `StartProcessConn`, **so that** ADR-007 picks one.
**Acceptance Criteria**:
- Both approaches measured on a real workspace.
  - *Given* a running workspace `<workspace>` reachable by `<wrapper> ssh <workspace> --` with stapler-squad listening on `--remote-port 8444`, *When* (a) an SSH client over `StartProcessConn` requests `direct-tcpip` to `127.0.0.1:8444` and (b) `<wrapper> ssh <workspace> -- stapler-squad peer-bridge` is wired as a `net.Conn` with TLS on top, *Then* the report records for each whether a signed `GET /internal/session-federation/sessions` returns `200`, the sustained throughput of an 8 MiB POST, and orphan-process behaviour after the local side is killed.
**Files**: `spikes/sp4-tunnel.md`, `decisions/ADR-007-*.md`
##### Task 0.4a: Spike run (S) - wall-clock: Gate M plus owner starts a workspace
- Files: `spikes/sp4-tunnel.md`
##### Task 0.4b: Record decision (XS)
- Files: `decisions/ADR-007-*.md`

#### Story 0.5: SP-5 Retention hold API (gates Story 4.5)
**As a** planner, **I want** the exact shape of `session_retention_item_hold.go`, **so that** the tombstone hold reuses it.
**Acceptance Criteria**:
- Hold predicate shape and the sweeper call site recorded.
  - *Given* an archived session `s1` archived 40 days ago with a linked backlog item and a retention window of 30 days, *When* the sweeper evaluates it, *Then* the report names the function that returns "held" and the minimal interface a `movestore` hold must implement.
**Files**: `spikes/sp5-retention.md` (read-only: `server/services/sessionretention/`)
##### Task 0.5a: Read and document hold interface (XS)
##### Task 0.5b: Record the extension point in Story 4.5 notes (XS)

#### Story 0.6: SP-6 Automation behaviour on paused and archived-import_pending sessions, and quiesce feasibility (gates ADR-003 imported-state, Task 8.4b)
**As a** planner, **I want** to know which automations start a Paused session and whether a pane can be killed while retaining the worktree and Claude UUID, **so that** the imported record state and the quiesce method are chosen from evidence.
**Acceptance Criteria**:
- Matrix recorded for health checker, review-queue poller, driver, boot start loop, hot restore, wake.
  - *Given* a session in status `Paused`, another with `archived_at` set and `import_pending`, and a third that is **quiesced for a move** (pane dead, status and Claude UUID retained, `archived_at` nil), *When* each automation's start decision function is traced (`session/autonomous/health.go:256-266`, `server/dependencies_instances.go`, `server/wakes/revive.go`), *Then* the matrix lists `skips|starts` per automation for each of the three states (the quiesced row is the one that can revive a pane between quiesce and commit and is the basis of Story 8.12), and states whether `commit-dirty + kill pane without removing the worktree` is expressible on `Instance` without `pauseLocked`'s worktree removal.
**Files**: `spikes/sp6-automation.md`, `decisions/ADR-003-*.md`
##### Task 0.6a: Trace and record matrix (S)
##### Task 0.6b: Set imported-record state (archived+`import_pending` is default; Paused only if matrix says all automations skip it) and quiesce method (XS)

#### Story 0.7: SP-7 Small confirmations
**As a** planner, **I want** the remaining UNKNOWNs closed by reading code, **so that** later stories are not blocked on them.
**Acceptance Criteria**:
- A confirmations table answers eight items.
  - *Given* the repo at `HEAD`, *When* the eight items are read, *Then* each has `file:line` evidence: (1) `approvalrule` scope per-session or global, (2) how a `ConfigOnly` flag is sourced from `config.json` and that a boolean `session_move` and the object `move_settings` coexist as separate top-level keys (the collision of cross-artifact review C8 is closed by the rename), (3) whether `fsops` atomic replace accepts an `io.Reader`, (4) whether `HostRegistry.Advertise` rejects a changed key for a known id (`host_registry.go:205`), (5) pause staging of untracked/ignored files, (6) `go.mod` Go version supports `os.Root`, (7) `backend.FetchRequest` fields, (8) `grep` of the ADRs and this plan finds no citation of `research/features.md` 1.2 external claims (closes Q13).
**Files**: `spikes/sp7-confirmations.md`
##### Task 0.7a: Read and tabulate (S)
##### Task 0.7b: Patch affected stories' notes (XS)

### SP outcome table (filled by Wave 0; default shown, plan proceeds on the default)

| Spike | Outcome | Plan effect |
|---|---|---|
| SP-1 | cwd tolerated, sidecar not required | Story 7.3 reduces to a byte-equality regression test; sidecar carry stays optional |
| SP-1 | cwd validated, or sidecar required | Story 7.3 implements JSON-aware cwd rewrite and sidecar carry (default assumed: **rewrite needed = false**, sidecar carried when present) |
| SP-1 | `--resume` fails on renamed dir | ADR-006 flips default to `summary_fallback`; Epic 7 still ships placement for the retry case |
| SP-2 | go-git cannot fetch origin-only branch | Story 6.1 adds a fork change (new `ssq/v5` tag, steps `session/git/AGENTS.md:44-55`) |
| SP-2 | GitHub rejects `refs/ssq/...` | ADR-005 uses branch `claudesquad/move/<id>` |
| SP-3 | leaf SPKI rotates and CA not persisted | ADR-002 pins the CA SPKI instead, or switches to sealed box |
| SP-4 | `direct-tcpip` refused | `peer-bridge` (default) |
| SP-6 | some automation starts Paused | imported record stays archived+`import_pending` (default, already assumed) |
| SP-6 | health checker, driver or wake can restart a quiesced (dead-pane, not archived) session | `MoveHold` (Story 8.12) is mandatory and is the default design; archive-early stays a last resort |
| SP-6 | `QuiesceForMove` infeasible without a hub refactor | Task 8.4b falls back to `Pause` semantics (worktree removed, UUID cleared on restart) and the abort cost is added to the UI copy; archive-early is a last resort only if automations would restart the quiesced session (ADR-003 alternatives) |

---

## Phase A: Safe before Gate M
*(These stories avoid every file the other agent is editing on `sdd/remote-command-transport`: `server/services/remote*`, `session/sshtransport`, `session/cmdtransport`, `server/services/remoteregistry`, `config`, `proto/.../remote.proto`, `.golangci.yml`, `server/dependencies.go`, `server/server.go`, `main.go`, and the scoping budget file. **Done criterion**: native `go test` green AND the story's own package directory has a gazelle-generated `BUILD.bazel` (new files only, no conflict). The shared registration rows (`.golangci.yml` depguard rows, `boundaries.txt`, the scoping budget, `go_sources` data lists) are append-only and land through Story 16.0 as a small coordinated PR (Q18); until it merges, Phase A is a stacked, unmerged branch and 16.0 carries the planned rebase: the only expected conflicts are those four shared list files, resolved mechanically by re-appending the rows. CI is whole-tree (`leaf-packages.md`), so no Phase A package is mergeable without its rows.)*


### Epic 1: Signing v2 and replay protection in `hostclaim`
**Goal**: Body-, query-, nonce- and audience-covering requests that leave v1 verbatim.

#### Story 1.1: `peer-request-v2` payload, two-stage verifier and nonce cache
**As a** peer receiver, **I want** to verify a signature that covers method, path, query, body hash, nonce and audience without reading the body before trust is known, **so that** a captured or tampered request is rejected and an unapproved key can neither read nor spend resources.
**Acceptance Criteria**:
- Canonical string uses length-safe field separation and domain tag `peer-request-v2\n`.
  - *Given* `PeerRequestV2{Method:"POST", Path:"/internal/session-move/chunk", Query:"move_id=01JEXAMPLEMOVE&offset=0", Timestamp:"2026-12-10T10:00:00Z", Nonce:"AAAAAAAAAAAAAAAAAAAAAA==", Audience:"host_01JEXAMPLETGT", Body:"hello"}` signed by `host_01JEXAMPLESRC`, *When* the body changes to `hellp`, *Then* verification fails with reason `body_mismatch`.
- Two-stage verification: stage 1 reads no body.
  - *Given* a request whose header-claimed `X-Peer-Body-SHA256` is signed correctly, *When* stage 1 (`VerifyRequestV2Head`: signature over the claimed hash, audience, version, skew, read-only nonce `Peek`) runs, *Then* it returns a `BodyVerifier` and has consumed zero body bytes; *When* the handler later drains the body through `BodyVerifier` (after the trust gate) and the bytes hash differently, *Then* the reader fails at EOF with `body_mismatch` and the handler has committed no effect.
- Replayed nonce rejected; clock skew reported distinctly.
  - *Given* a valid v2 request accepted at `10:00:00Z`, *When* the same bytes arrive again at `10:00:05Z`, *Then* the second is rejected with `replayed_nonce`; and *Given* a request stamped `10:01:10Z` at receiver time `10:00:00Z`, *Then* the reason is `skew` with message "check the clock on host_01JEXAMPLESRC".
- Restart gap closed.
  - *Given* a receiver started at `10:00:00Z`, *When* a v2 request stamped `09:59:50Z` (within 30 s skew) arrives, *Then* it is rejected as `skew` because it predates process start.
- Nonce committed only after the trust gate; per-host quota.
  - *Given* a `NonceCache` with global cap 1,000 and per-host quota 100, *When* an enrolled `pending` key sends 10,000 validly signed requests, *Then* none commits a nonce (the trust gate sits between `Peek` and `Commit`) and a nonce of `host_01JEXAMPLESRC` accepted earlier still yields `replayed_nonce` on replay; *and when* an approved host exceeds its quota, *Then* only its own oldest entries are evicted and `peer_nonce_cache_evictions_total` increments. Test: `TestNonceCache_should_NotEvictOtherHostsNonces_When_UntrustedKeyFloods`.
**Files**: `session/hostclaim/peer_request_v2.go`, `session/hostclaim/peer_request_v2_test.go`, `session/hostclaim/nonce_cache.go`, `session/hostclaim/nonce_cache_test.go`, `session/hostclaim/body_verifier.go`, `session/hostclaim/testdata/peer_request_v2_golden.json`
##### Task 1.1a: Canonicalizer, signer, verifier, golden vectors, fuzz target (M)
- `CanonicalQuery` (sorted keys, percent-encoded), `SignRequestV2`, `VerifyRequestV2`, golden vectors, fuzz on canonicalizer, constant-time compares, bounded future-side timestamp.
- Files: `peer_request_v2.go`, `peer_request_v2_test.go`, `testdata/peer_request_v2_golden.json`
##### Task 1.1b: `NonceCache` (S)
- Bounded map `(host_id, nonce)`, TTL 2x skew, global cap with oldest-eviction metric hook, per-host quota, process-start floor, `Peek` (read-only) and `Commit` split.
- Files: `nonce_cache.go`, `nonce_cache_test.go`
##### Task 1.1c: Hook into `HostRegistry` authorize path via a new method, v1 untouched (S)
- `AuthorizePeerRequestV2` order: stage-1 signature and audience, nonce `Peek`, trust gate port (`TrustGate` interface satisfied later by `peertrust`), then nonce `Commit`; `AuthorizePeerRequest` unchanged; test asserts v1 byte-for-byte behaviour.
- Files: `session/hostclaim/federation_v2.go`, `session/hostclaim/federation_v2_test.go`
##### Task 1.1d: `BodyVerifier` hashing reader (S)
- Wraps the `http.MaxBytesReader` body, hashes while streaming, returns `body_mismatch` at EOF; handlers must drain through it.
- Files: `body_verifier.go`, `body_verifier_test.go`

#### Story 1.2: Response signature and outbound signer helper
**As a** source host, **I want** to verify the target's response signature, **so that** a forged `IMPORTED` or `STARTED` cannot drive the commit logic.
**Acceptance Criteria**:
- Response bound to the request nonce.
  - *Given* a request with nonce `N1` and a responder `host_01JEXAMPLETGT` replying `200` body `{"phase":"IMPORTED"}`, *When* an attacker swaps the body to `{"phase":"ACTIVE"}`, *Then* `VerifyResponse` fails and the client returns `ErrBadResponseSignature`.
**Files**: `session/hostclaim/peer_response_sig.go`, `session/hostclaim/peer_response_sig_test.go`, `session/hostclaim/peer_client_sign.go`
##### Task 1.2a: Response signer and verifier (S)
##### Task 1.2b: Outbound `SignOutgoing(req, audience, body)` helper that sets all v2 headers and hashes the body once (S)
- Files: `peer_client_sign.go`, `peer_client_sign_test.go`

#### Story 1.3: Path-to-minimum-version policy and downgrade rule
**As a** security reviewer, **I want** every move path to require v2 and read-only federation to stay on v1, **so that** a v1-signed POST can never reach a move handler.
**Acceptance Criteria**:
- Downgrade rejected.
  - *Given* `SigVersionPolicy` with `/internal/session-federation/sessions`=1 and `/internal/session-move/prepare`=2, *When* a v1-signed request hits `/internal/session-move/prepare`, *Then* the verifier returns reason `downgrade` and HTTP `426`, and the `peer_signature_rejected_total{reason="downgrade"}` hook fires once.
**Files**: `session/hostclaim/sig_version_policy.go`, `session/hostclaim/sig_version_policy_test.go`, `server/middleware/auth.go` (exact-path constants only, no handlers yet)
##### Task 1.3a: Policy table, mutation test (break rule, see test fail, restore) and middleware exact-path constants (S)

### Epic 2: Peer trust (approval gate, fingerprint, pairing, operator CLI)
**Goal**: A peer cannot send, receive or read transcripts until the owner approves it through a channel an agent over HTTP lacks.

#### Story 2.1: `peertrust` leaf store and gate
**As an** owner, **I want** per-peer `pending/approved/revoked` state kept apart from the TOFU pin, with explicit directions, **so that** open enrolment never confers write capability.
**Acceptance Criteria**:
- Advertise cannot change trust.
  - *Given* peer `host_01JEXAMPLETGT` `approved` with `MayAcceptFromPeer=true`, *When* it re-advertises with a changed address list, *Then* its `TrustState` and `ApprovedAt` are unchanged.
- Gate result for an enrolled but unapproved key.
  - *Given* `host_01JEXAMPLEENEMY` enrolled with state `pending`, *When* `Gate.AllowAcceptFrom(host_01JEXAMPLEENEMY)` is asked, *Then* it returns `false` with reason `untrusted`.
- Directions are explicit, so move-back works and a one-way approval does not.
  - *Given* `host_01JEXAMPLETGT` approved with `MayMoveToPeer=true, MayAcceptFromPeer=false`, *When* it tries to send a move to us, *Then* `Gate.AllowAcceptFrom` is false with reason `direction`; *When* pairing approved both directions, *Then* `Gate.AllowMoveTo` and `Gate.AllowAcceptFrom` are both true and a later move back is accepted.
- Fingerprint format shared by CLI and UI; no short code.
  - *Given* Ed25519 key bytes `00..1f`, *When* `Fingerprint.Display()` runs, *Then* it returns 16 groups of 4 hex chars separated by spaces (256 bits); a reflection test fails if the package exposes any `ShortCode` or numeric-code derivation of a key.
**Files**: `session/peertrust/store.go`, `session/peertrust/types.go`, `session/peertrust/fingerprint.go`, `session/peertrust/gate.go`, `session/peertrust/store_test.go`
##### Task 2.1a: Types, file-backed store (0600, atomic write, reread on each gate check so the CLI's edits are seen) (M)
##### Task 2.1b: `Fingerprint` (XS)
##### Task 2.1c: `Gate` implementing `hostclaim.TrustGate`, with `FlagReader` as a consumer-side port (the `peer_write_channel` and `session_move` flag readers are wired in Story 11.2) (S)

#### Story 2.2: TLS pin in the signed advertisement
**As a** source host, **I want** the target's TLS leaf pin carried in its signed advertisement and stored at pairing, **so that** move traffic is authenticated at the TLS layer.
**Acceptance Criteria**:
- Additive field under a versioned signing payload.
  - *Given* an advertisement from `host_01JEXAMPLETGT` carrying `tls_pin=3f9a...`, *When* a deployed v1-only peer parses it, *Then* it ignores the field and still verifies the original signature; and *When* a v2 receiver sees a `tls_pin` that differs from the one stored at approval, *Then* the peer is shown `Identity changed` and moves to it are blocked.
- Read-only federation does not regress (pre-mortem finding 9).
  - *Given* a build of the previous release acting as a v1-only peer, *When* this story's change is complete, *Then* the v1-interop test of Story 15.6b (Y09 re-run) passes as a done criterion of this story, not only at the end of the project.
**Files**: `session/hostclaim/host_registry.go` (additive), `session/hostclaim/advertisement_pin.go`, `session/hostclaim/advertisement_pin_test.go`
##### Task 2.2a: Versioned advertisement payload plus pin field per SP-3 outcome (S)
##### Task 2.2b: Test that `Advertise` preserves approval and rejects (or flags) a changed key (XS)

#### Story 2.3: Pairing protocol
**As an** owner, **I want** a single-use high-entropy code that proves both ends are mine and binds their keys and pins, **so that** I do not approve the wrong box on the LAN and a relay cannot swap an identity.
**Acceptance Criteria**:
- Code never crosses the wire or argv; success approves both sides in both directions.
  - *Given* workspace `T` ran `pair-offer` printing code `K9Q47WXM2ABCD5FGH6JKM3NPQ8` (26 base32 characters, 130 bits, TTL 300 s) and its fingerprint, *When* the owner's `S` reads the code at a prompt (or stdin) and sends `MAC_S = HMAC(K, "ssq-pair-v1\n" || S_id || S_pub || S_pin || T_id || T_pub || T_pin || n_S || n_T)` and `T` replies `MAC_T` over the same transcript with tag `ssq-pair-v1-resp`, *Then* `T` approves `S` and `S` approves `T` with `MayMoveToPeer` and `MayAcceptFromPeer` both set, `S` stores `T`'s `tls_pin`, and no request, log line or argv contains the code.
- Relayed MITM cannot substitute a key or pin.
  - *Given* a relay that forwards both MACs unchanged but substitutes its own `T_pin` (or `T_pub`) in the transcript, *When* pairing completes, *Then* MAC verification fails with `pairing_transcript_mismatch`, nothing is approved or pinned, and `peer_approval_denied_total{reason="pairing_transcript_mismatch"}` increments. Test: `TestPairing_should_FailPairing_When_RelayTampersPinOrKey`.
- Expired or reused code rejected.
  - *Given* the same offer used once, *When* a second pairing arrives or `301 s` have elapsed, *Then* `403 pairing_expired_or_used` and no state changes.
**Files**: `session/peertrust/pairing.go`, `session/peertrust/pairing_test.go`, `server/auth/peer_pairing.go`, `server/auth/peer_pairing_test.go`
##### Task 2.3a: Offer store (hash only), transcript-bound proof functions, expiry/single-use (M)
##### Task 2.3b: HTTP handler `POST /internal/peer-pair` (v2 policy path, exempt exact entry, gated by a consumer-side `FlagReader` port for `peer_write_channel`; the real flag spec lands in Story 11.1 and is wired in 11.2) (S)

#### Story 2.4: Operator-only CLI
**As an** owner, **I want** `stapler-squad peer pair-offer|pair|approve|list|revoke` that edit the trust file directly, **so that** no RPC an agent can call approves a peer and no value the browser shows can approve one.
**Acceptance Criteria**:
- Approval needs a TTY and the fingerprint typed from the other host's console.
  - *Given* a pending peer and stdin not a terminal, *When* `stapler-squad peer approve host_01JEXAMPLETGT` runs, *Then* it exits non-zero with `approval requires an interactive terminal` and the state stays `pending`; the command accepts no `--fingerprint` argument (nothing secret or comparable in argv or shell history).
  - *Given* a terminal and the prompt "Type the fingerprint shown on the other host's console (do not copy it from the browser):", *When* the operator types the 64 hex digits that equal the pending entry's fingerprint, *Then* state becomes `approved` (both directions unless `--direction` narrows it, Q16) and the command prints the fingerprint it approved; the command never prints the pending entry's fingerprint before the comparison.
- A key ground toward a collision is not approved.
  - *Given* an attacker-enrolled pending key whose fingerprint shares its first 24 hex digits with the fingerprint printed on the real workspace console (modelled by a test-constructed prefix collision), *When* the operator types the real console's fingerprint, *Then* the comparison fails with `fingerprint_mismatch`, state stays `pending`, and `peer_approval_denied_total{reason="fingerprint_mismatch"}` increments. Test: `TestApprove_should_RejectMismatchedFingerprint_When_KeyGroundToCollidingPrefix`.
- `pair` never takes the code in argv.
  - *Given* `peer pair <addr>`, *When* it runs, *Then* it reads the code from a prompt (no echo) or `--code-stdin`; a `--code <value>` argument is rejected with a hint.
- List shows state, last seen and fingerprint, labelled display-only (ADR-001 item 3 display rule).
  - *Given* two peers (`approved`, `pending`), *When* `peer list --json` runs, *Then* it prints two objects with `state` values `approved` and `pending`, each fingerprint carries `display_only:true` (and the table output the footer "Fingerprints shown here are what the peer presented. Compare with the other host's console; this list is not proof."), and `peer approve` ignores any value except the one typed at its own prompt. Test: `TestApprove_should_ComparePendingFingerprintOnlyAgainstTypedValue_When_ListOutputPrintedEarlier` (P36).
**Files**: `cmd/commands/peer.go`, `cmd/commands/peer_pair.go`, `cmd/commands/peer_approve.go`, `cmd/commands/peer_test.go`
##### Task 2.4a: Command group, `pair-offer`, `pair`, `approve` with TTY check and typed-fingerprint prompt (pattern `cmd/commands/remote_trust.go:20-45`) (M)
##### Task 2.4b: `list`, `revoke`, root registration, tests (S) - note: one registration line in the existing root command file; resolve conflicts at merge; config fields are read through the consumer-side `FlagReader`/config port, not by editing `config/` in Phase A

#### Story 2.5: Seed by direct address
**As an** owner, **I want** `stapler-squad peer add <host:port>` to send one advertisement, **so that** a fresh peer is seeded without a seed list.
**Acceptance Criteria**:
- One `SendAdvertisement` pairs both registries.
  - *Given* a reachable peer at `192.0.2.10:8444` unknown to the owner, *When* `peer add 192.0.2.10:8444` runs, *Then* both registries list the other host as `pending` and the command prints the fingerprint the peer presented under the label "Display only: compare with the other host's console, do not trust this value" (a key sitting in the pending slot is the attacker's value if the slot was raced; the printed value is never a trust root and `peer approve` never reads it).
**Files**: `cmd/commands/peer_add.go`, `cmd/commands/peer_add_test.go`
##### Task 2.5a: Command plus test with an in-process registry pair (S)

### Epic 3: Pure leaves `movespec`, `InstanceProjection`, `movebundle`
**Goal**: Everything correctness-critical and attacker-fed is pure and testable without network, tmux or a clock.

#### Story 3.1: `movespec` value types and transition table
**As a** developer, **I want** closed types and a pure transition function, **so that** illegal states are unrepresentable and exhaustively tested.
**Acceptance Criteria**:
- Transition legality enumerated.
  - *Given* `MovePhase=QUIESCING`, *When* event `UploadCommitted` is applied, *Then* it returns `ErrIllegalTransition`; *Given* `FENCED`, *When* `AbortRequested` is applied, *Then* it returns `ErrPostCommitAbort` (only roll-forward, rollback or forced takeover are legal).
- `MoveID` and `Epoch` validate.
  - *Given* the string `not-a-ulid`, *When* `ParseMoveID` runs, *Then* it returns `ErrInvalidMoveID`.
**Files**: `session/domain/movespec/ids.go`, `session/domain/movespec/phase.go`, `session/domain/movespec/transition.go`, `session/domain/movespec/errors.go`, `session/domain/movespec/transition_test.go`
##### Task 3.1a: Types, sum types, error sentinels, wire constants (M)
##### Task 3.1b: Exhaustive transition tests (every phase x every event) plus property test (illegal never advances, terminal never leaves) (S)

#### Story 3.2: `InstanceProjection` allow-list and strict decode
**As a** target host, **I want** only data-only fields to cross, **so that** a bundle cannot execute code or point at arbitrary paths.
**Acceptance Criteria**:
- Reflection test forbids command-bearing and host-local fields.
  - *Given* the `InstanceProjection` type, *When* the reflection test enumerates fields, *Then* it fails if any of `Program`, `LaunchCommand`, `Path`, `ExistingWorktree`, `TmuxPrefix`, `TmuxTitle`, `TymuxSessionID`, `Backend`, `MCPServerURL`, `HistoryFilePath`, `ClonedRepoPath`, `MainRepoPath`, `WorkflowID`, `ProjectID`, `AutoYes`, `AutoApprove`, `AutonomousMode` appears.
- Strict decode and field validation.
  - *Given* JSON `{"title":"a\nb","program_kind":"claude","extra":1}`, *When* `DecodeProjection` runs, *Then* it returns an error naming `unknown field "extra"` and, separately, a title containing a newline returns `ErrInvalidTitle`.
**Files**: `session/domain/movespec/projection.go`, `session/domain/movespec/projection_test.go`, `session/domain/movespec/program_kind.go`
##### Task 3.2a: `FromInstanceData`, `DecodeProjection` (`DisallowUnknownFields`), validators (length caps, control chars, branch name per `check-ref-format` rules, uuid regex) (M)
##### Task 3.2b: `ProgramKind` mapping and refusal list (XS)

#### Story 3.3: `movebundle` framed format and hardened extractor
**As a** target host, **I want** a framed container with closed member kinds and caps, **so that** extraction cannot write outside a directory I computed.
**Acceptance Criteria**:
- Round trip with hashes.
  - *Given* members `instance` (2 KB), `transcript` (20 MiB), `handoff_summary` (4 KB), *When* `Build` then `Open`+`Extract` into a temp dir run, *Then* each member's sha256 equals the manifest's and the transcript file mode is `0600`.
- Decoded-byte cap.
  - *Given* a zstd frame that decodes to 2 GiB with decoded cap 1 GiB, *When* `Extract` runs, *Then* it stops at the cap and returns `ErrDecodedTooLarge` with no file left behind.
- Manifest first.
  - *Given* a bundle whose manifest declares version `9`, *When* `Open` runs, *Then* it returns `ErrUnsupportedVersion` before reading any member.
**Files**: `session/movebundle/format.go`, `session/movebundle/build.go`, `session/movebundle/extract.go`, `session/movebundle/hashing.go`, `session/movebundle/bundle_test.go`
##### Task 3.3a: Manifest, framing, `Build` streaming (`io.Copy`, never `ReadFile`) (M)
##### Task 3.3b: `Extract` with `os.Root`, `O_EXCL|O_NOFOLLOW`, temp dir, fsync, hash check, atomic rename, duplicate-name rejection, `filepath.IsLocal` for sidecar names, mode forced 0600/0700 (M)
##### Task 3.3c: Streaming sha256 tee helper (XS)

#### Story 3.4: Malicious-bundle corpus and fuzz
**As a** security reviewer, **I want** an enumerated corpus, **so that** every known extraction failure class is a failing test before the feature is on.
**Acceptance Criteria**:
- Each class rejected without writing outside the root.
  - *Given* corpus cases `traversal_dotdot`, `absolute_path`, `symlink_then_write`, `hardlink`, `duplicate_name`, `oversize_header`, `zstd_bomb`, `name_collision_after_normalization`, `backslash_name`, `member_count_exceeded`, `unknown_member_kind`, *When* each is extracted into `/tmp/ssq-ext-<n>`, *Then* each returns its named sentinel and `/tmp/ssq-ext-<n>/..` contains no new file.
**Files**: `session/movebundle/corpus_test.go`, `session/movebundle/testdata/corpus/` (generated by builder funcs, not binary blobs), `session/movebundle/fuzz_test.go`
##### Task 3.4a: Corpus builders, table test, `FuzzExtract` seed corpus; mutation check (weaken one validator, see a case fail, restore) (M)

#### Story 3.5: `ActivationGrant` and `ActivationToken`
**As a** target host, **I want** a signed grant whose verification yields the only value `activate` accepts, **so that** no other code path can start an imported session through `activate`.
**Acceptance Criteria**:
- Verification binds audience, epoch, expiry and bundle.
  - *Given* a grant `{move_id:01JEXAMPLEMOVE, from:host_01JEXAMPLESRC, to:host_01JEXAMPLETGT, epoch:3, bundle_sha256:aa..., exp:2026-12-10T10:15:00Z}`, *When* verified on host `host_01JEXAMPLEOTHER`, *Then* `Verify` returns `ErrAudienceMismatch`; at `exp+1s` it returns `ErrGrantExpired`; with a tampered `epoch:4` it returns `ErrBadSignature`.
- Zero token cannot activate.
  - *Given* `activate` called with `nil` or `&movespec.ActivationToken{}`, *When* it runs, *Then* it returns `ErrNoToken` before any state read and a fake `Starter` records zero calls (mutation test: delete the guard, see the test fail, restore).
- One package owns grant, signature and token.
  - *Given* the package graph, *When* `go list -deps` runs for `session/domain/movespec`, *Then* it imports only the standard library (`crypto/ed25519` signs and verifies; the pinned public key arrives through a `KeyResolver` port implemented in `session/hostclaim/grant_keys.go`).
**Files**: `session/domain/movespec/grant.go`, `session/domain/movespec/grant_test.go`, `session/hostclaim/grant_keys.go`
##### Task 3.5a: Canonical grant encoding with domain tag `ssq-move-grant-v1`, `Sign`, `Verify` returning an opaque `*ActivationToken` with unexported fields and a `Valid()` that is false for nil and zero (S)
- Honest scope: the token gates `activate`; `Instance.Start(false)` is callable elsewhere, so the fence is token + target `ACTIVATING` CAS (Story 8.15) + `noarchivedrevival` file-set entries (Story 8.7).


### Epic 4: `movestore` leaf and retention hold
**Goal**: Durable move state, ownership epoch and idempotency ledger on both hosts, embedded per `leaf-packages.md`.

#### Story 4.1: ent schemas
**As a** developer, **I want** three additive tables, **so that** the FSM and fence persist.
**Acceptance Criteria**:
- Unique non-terminal move per session.
  - *Given* a non-terminal `SessionMove` for uuid `7f3c2a10-1111-4222-8333-944455556666`, *When* a second non-terminal row for the same uuid is inserted, *Then* the store returns `ErrMoveInProgress` (store check inside the creating tx, not a partial unique index: portable across SQLite versions).
**Files**: `session/ent/schema/session_move.go`, `session/ent/schema/session_ownership.go`, `session/ent/schema/session_move_step.go`
##### Task 4.1a: Schema files and `ent generate --feature sql/upsert`; `go build ./...` (S) (generated output not committed)

#### Story 4.2: `session/movestore` store, CAS, ordered fence and embedding
**As a** developer, **I want** compare-and-set transitions with a monotone epoch and a commit point that goes through the live archive path, **so that** crash re-drive is safe and no automation can revive a fenced source.
**Acceptance Criteria**:
- CAS and epoch monotonicity.
  - *Given* ownership `{uuid:7f3c..., owner:host_01JEXAMPLESRC, epoch:2}`, *When* `CommitFence` runs with `epoch:2` (not greater), *Then* it returns `ErrEpochNotMonotone` and no row changes; with `epoch:3` **one single ent transaction** writes all five effects: ownership, tombstone, retention hold, `phase=FENCED` and `archived_at` (the last through the injected `ArchiveSessionTx`, below). A failpoint on the fifth write rolls back all five (Test D21).
- `movestore` never writes the hub `archived_at` column; the live archive path does.
  - *Given* the fence sequence, *When* `Fence` runs, *Then* in this order: (1) `SessionPort.Fence` calls `Instance.SetArchivedAtIfNilAndStop` (the live CAS: pane stopped, in-memory archived, `noarchivedrevival` guard now true), (2) the single `movestore.CommitFence` tx (all five writes above) persists `archived_at` by calling `movestore.Ports.ArchiveSessionTx`, which `initStores()` sets to the exported tx-taking function `instancestore.ArchiveSessionTx(ctx, tx *ent.Tx, uuid, at)` (same direction and wiring as `sessionpr.UpsertSessionPRSetTx` into `instancestore.Ports` at `session/ent_repository.go:281`: the hub `session` wires it, `movestore` receives a function value and never imports `instancestore`); the commit point is step (2). **`SessionPort.Fence` step (1) is memory-only and must not persist `archived_at`** (`server/server.go:2427` shows callers elsewhere sometimes do), so the two crash windows stay distinguishable; test D22. A grep test fails if any non-`instancestore` file under `session/movestore` names the `archived_at` column.
- Crash windows are tested.
  - *Given* failpoint `fp_fence_after_cas_before_tx`, *When* the tx errors or the process dies, *Then* the annotated `UnarchiveForMoveAbort` (or, after a crash, boot recovery of phase `IMPORTED` with ownership still `epoch=2`) restores `archived_at=nil` in memory and DB and `ResumeAfterMoveAbort` restarts the pane; no ownership change exists.
  - *Given* a stale instance snapshot with `archived_at=nil` but ownership state `fenced_awaiting_activation` (tx committed, live instance not yet archived), a running health checker, driver and boot start loop, *When* the process boots, *Then* the boot loader applies the archive from ownership before any automation registers and a fake `Starter` records zero `Start` calls for the uuid. Test: `TestCommitFence_should_NotAllowRevive_When_CrashedAfterTxBeforeInstanceArchive`. **Named boot-load site**: `applyMoveStateAtBoot` in the new file `server/dependencies_sessionmove_boot.go` (composition root; the hub `session` does not import `movestore` for this), called from `server/dependencies_instances.go` after instances are loaded and **before** automations register and before the boot start loop; it reads ownership and non-terminal `session_move` rows through the `EntRepository`-promoted store methods and calls `Instance` to apply the archive (`fenced_awaiting_activation`/`moved`) or re-enter the `MoveHold` (Story 8.12d). It starts nothing, so it needs no `noarchivedrevival` entry, but `server/dependencies_instances.go` is already in the analyzer set and stays there. Test D23 asserts the order with an event log.
- Embedded on every constructor path.
  - *Given* `TestEntRepository_should_BuildEveryEmbeddedStore_When_ConstructedByAnyPath`, *When* it runs after the change, *Then* it passes with the new embedded store non-nil, and `movestore.Ports.ArchiveSessionTx` is non-nil on every constructor path (the `leaf-packages.md` standard 3 test is extended; test D20).
**Files**: `session/movestore/store.go`, `session/movestore/transitions.go`, `session/movestore/failpoint.go` (the pure failpoint registry used by tests in `session/` and `server/services/sessionmove`), `session/movestore/store_test.go`, `session/instancestore/archive_tx.go` (exported `ArchiveSessionTx`; `go list -deps` of `movestore` must not list `instancestore`, test D24), `session/movestore/ports.go` (`Ports{ArchiveSessionTx}`), `server/dependencies_sessionmove_boot.go` (boot-load site), `session/ent_repository.go` (embed + `initStores()` line wiring `movestore.Ports`), `session/ent_repository_webhook_registration_test.go` (list of embedded fields if enumerated)
##### Task 4.2a: Store type `New(client, Ports{})`, CRUD, CAS, `CommitFence` transaction, failpoint hooks (M)
##### Task 4.2b: Embed in `EntRepository`, `initStores()`, embedded-store test (S)
##### Task 4.2c: exported `instancestore.ArchiveSessionTx`, `movestore.Ports` wiring in `initStores()`, `applyMoveStateAtBoot` at the named site, crash-window tests (S)

#### Story 4.3: Domain DTOs and mapper
**As a** developer, **I want** DTOs in `session/domain`, **so that** ent rows convert only inside the store.
**Acceptance Criteria**:
- `ent.IsNotFound` wrapped.
  - *Given* a missing move id `01JEXAMPLEMISSING`, *When* `GetMove` runs, *Then* it returns an error that `errors.Is(err, session.ErrNotFound)`.
**Files**: `session/domain/move_record.go`, `session/domain/ownership_record.go`, `session/movestore/mapper.go`
##### Task 4.3a: DTOs and `ent_repository_*` style mapper (S)

#### Story 4.4: Step ledger
**As a** receiver, **I want** stored responses keyed by `(move_id, step)`, **so that** retries are idempotent and a different body under a seen key is `409`.
**Acceptance Criteria**:
- Replay returns the stored response; mismatch conflicts.
  - *Given* a stored response for `(01JEXAMPLEMOVE, prepare)` with request hash `aa`, *When* the same request arrives, *Then* the stored response is returned without side effects; *When* a request with hash `bb` arrives, *Then* `ErrStepConflict` (HTTP `409`).
**Files**: `session/movestore/ledger.go`, `session/movestore/ledger_test.go`
##### Task 4.4a: Ledger write in the same tx as the effect (S)

#### Story 4.5: Retention hold and `UnarchiveSession` guard
**As an** owner, **I want** tombstoned sources and pending imports held from retention, and a plain Unarchive refused on a tombstone, **so that** the fence cannot disappear or be undone by accident.
**Acceptance Criteria**:
- Held from the sweeper through a consumer-side port.
  - *Given* `sessionretention` declares `MoveHold{Held(uuid) (reason string, held bool)}` and `movestore` satisfies it through an adapter in the composition root, and a source session archived 400 days ago with `OwnershipState=moved` and a retention window of 30 days, *When* the sweeper runs, *Then* the session is not deleted and the hold reason is `moved_tombstone`; `depguard` shows `sessionretention` does not import `movestore`.
- Unarchive refused.
  - *Given* the same session, *When* the user calls `UnarchiveSession`, *Then* it returns `FailedPrecondition` "This session was moved to <peer>. Use Move back or Take it back." and `archived_at` is unchanged.
- Hub growth is accounted.
  - *Given* the `session_service_lifecycle.go` guard, *When* `go run ./tools/bzl/scoping budget --base origin/main` runs, *Then* it prints nothing, or the commit carries a `scoping-budget-raise: server/services files A -> B` line naming this story.
**Files**: `server/services/sessionretention/session_retention_move_hold.go`, `server/services/sessionretention/session_retention_move_hold_test.go`, `server/services/session_service_lifecycle.go` (one guard), `server/services/session_service_lifecycle_move_test.go`
##### Task 4.5a: `MoveHold` port, hold predicate per SP-5 and sweeper registration (S)
##### Task 4.5b: Unarchive guard with the move-rollback path as the only exception (S)


### Epic 6: Branch transport
**Goal**: Publish and fetch the session branch without force, without touching the user's branch name, with every failure found in `prepare`.

#### Story 6.1: `session/git` ref operations
**As a** developer, **I want** context-aware `PushRef`, `FetchRef`, `ListRemoteRef`, **so that** the move leaf needs no shell-out.
**Acceptance Criteria**:
- Create-only push.
  - *Given* a remote where `refs/ssq/moves/01JEXAMPLEMOVE` exists at `a1b2c3d`, *When* `PushRef(ctx, ref, newTip e4f5a6b)` runs, *Then* it returns `ErrRefExists` and the remote ref is unchanged; with a 5 s context and an unreachable remote it returns within the deadline.
- Oracle parity.
  - *Given* the git CLI as oracle in test, *When* `ListRemoteRef` runs on a repo with three refs, *Then* its output equals `git ls-remote origin 'refs/ssq/moves/*'`.
**Files**: `session/git/worktree_move_ref.go`, `session/git/worktree_move_ref_test.go`, `session/git/backend/` (additions only if SP-2 requires), `session/git/AGENTS.md` (cross-link)
##### Task 6.1a: Methods over the backend router, telemetry preserved (M)
##### Task 6.1b: Oracle tests; fork change only if SP-2 says so (S; becomes M+ with fork steps if triggered)

#### Story 6.2: `session/movegit` preflight, publish and fetch
**As an** owner, **I want** every git blocker found before the pane stops, **so that** a move never fails after a destructive step for a git reason.
**Acceptance Criteria**:
- Preflight blockers named.
  - *Given* a session on branch `main` (default), *When* `Preflight` runs, *Then* it fails with `refuse_default_branch`; *Given* branch `claudesquad/fix-login` with `.gitmodules` present and a submodule showing `+`, *Then* `blocking:submodule_unpushed` is returned; *Given* three ignored files (`.env`, `node_modules/`, `dist/`) and no allow-list, *Then* a `warn` check lists names only, capped at 20.
- The real failure is named (ux E5), not "push the branch yourself".
  - *Given* `origin` rejects creation of `refs/ssq/moves/*` (permission or ruleset), *When* `Preflight` runs, *Then* it returns blocking `cannot_create_move_ref` with the fix hint "Allow this host to create refs under refs/ssq/moves/ on origin, then Re-run" (pushing the session branch yourself does not satisfy the check, which tests ref creation and a fetch of that ref, Task 6.2a). Test G24.
- Tip verification fails closed.
  - *Given* manifest `TipSHA a1b2c3d` and a fetched branch tip `e4f5a6b`, *When* `VerifyTip` runs, *Then* `ErrTipMismatch` and the worktree is removed.
**Files**: `session/movegit/preflight.go`, `session/movegit/publish.go`, `session/movegit/fetch.go`, `session/movegit/movegit_test.go`
##### Task 6.2a: Preflight (default-branch assert, protected detection by dry-run push, LFS/submodule detection, ignored list, can-push, can-fetch via remote `List`) (M)
##### Task 6.2b: `PublishRef`, `FetchIntoWorktree` (create the local branch; reuse an equal-sha branch; fast-forward a stale local branch only when its tip is an ancestor of the incoming tip, else refuse `stale_tip_diverged`), `VerifyTip`, clean-status check after checkout (M)
##### Task 6.2c: `CleanupRef` on every terminal state (finalized, aborted, rolled back, forced takeover), idempotent, retried by the sweeper on failure and never blocking the state change (S)

#### Story 6.3: Git bundle fallback (owner opt-in, default off; conditional: work starts only when Q2 is answered yes, so no speculative fork change is built)
**As an** owner who cannot publish to `origin`, **I want** objects carried inside the move bundle, **so that** private work never reaches a remote.
**Acceptance Criteria**:
- Opt-in only.
  - *Given* `move_settings.allow_bundle_transport=false` and a branch that cannot be pushed, *When* `prepare` runs, *Then* it refuses with `branch_unpushable` and does not offer bundle mode; with the flag `true`, it proceeds and the bundle carries a `git_bundle` member relative to `base_commit_sha`.
- Verifiable on the target.
  - *Given* a bundle member for tip `a1b2c3d` with prerequisite `base 9c8d7e6`, *When* the target lacks `9c8d7e6`, *Then* it fetches the base from `origin` first or refuses with `base_commit_missing`.
**Files**: fork change in `go.mod` replace (new `ssq/v5` tag per `session/git/AGENTS.md:44-55`), `session/git/bundle.go`, `session/git/bundle_test.go`, `session/movegit/bundle_mode.go`, `docs/how-to/roll-back-go-git-fork.md` (update)
##### Task 6.3a: Fork bundle writer/reader (M)
##### Task 6.3b: `movegit` bundle mode and `MemberKind git_bundle` addition in `movespec`/`movebundle` (M)
##### Task 6.3c: Rollback doc update (XS)

#### Story 6.4: Secret scan of the commit set before anything is committed or published (pre-mortem P-1)
**As an** owner, **I want** the exact set quiesce will commit scanned for secrets before the pane stops, **so that** an agent-written `.env.local` or a pasted token in a scratch file is never auto-committed and published to `origin`, where deleting the ref does not remove the objects.
**Acceptance Criteria**:
- Untracked non-ignored secret blocks preflight.
  - *Given* an untracked, non-ignored file `scratch-creds.txt` containing a `secretscan`-detectable token and a clean tracked change, *When* `Preflight` runs (in `prepare` and in `DryRunMove`), *Then* it returns blocking `secret_in_commit_set` naming the file path only (never content, never the matched text), and `StartMove` refuses without the explicit per-move override (`--allow-secrets-in-commit` on the CLI, an unchecked-by-default confirm checkbox in the move dialog) and records the override in the move audit row with `caller_kind`. Test: `TestPreflight_should_Block_When_UntrackedFileHoldsSecret` (G19).
- The scan covers exactly what the commit will stage.
  - *Given* tracked modifications, an untracked non-ignored file and an ignored `.env`, *When* the scanner runs, *Then* it scans the first two (the set `CommitDirty` will stage) and lists the ignored file by name only under the existing ignored-files warning. Test G20.
- Re-scanned immediately before the quiesce commit.
  - *Given* a clean preflight and a secret written to a non-ignored file after `prepare`, *When* `Quiesce` reaches the commit step, *Then* it re-scans the same set, aborts pre-commit with `secret_in_commit_set` before the pane stops being the only copy (the session resumes via `ResumeAfterMoveAbort`), and nothing is committed or published. Test F94.
- Ports and registration.
  - *Given* `session/movegit` declares a consumer-side `SecretScanner` port, *When* `server/dependencies_sessionmove.go` wires the adapter over `server/services/secretscan`, *Then* `movegit` does not import `server`, the adapter has its own `isolate_secretscan_adapter` depguard row in `.golangci.yml`, and `golangci-lint run --enable-only=depguard` is clean (Test L26).
- Mutation check.
  - *Given* the scan call removed from `Preflight`, *Then* G19 fails (Test G23).
**Files**: `session/movegit/secret_scan.go`, `session/movegit/secret_scan_port.go`, `session/movegit/secret_scan_test.go`, `server/dependencies_sessionmove.go` (adapter), `.golangci.yml` (depguard row, registered in Story 16.1)
##### Task 6.4a: `SecretScanner` port and the scan over the exact commit set (tracked changes plus untracked non-ignored), path-only findings (S)
##### Task 6.4b: `secret_in_commit_set` blocker, per-move override plumbing (audit row field `allow_secrets_override`), re-scan hook for Story 8.4 (S)
##### Task 6.4c: Adapter over `server/services/secretscan` and the depguard row (XS)

### Epic 7: Transcript carry and visible fallback
**Goal**: The conversation moves, or the owner is told plainly that it did not.

#### Story 7.1: `session/movetranscript` locate and place
**As a** source/target, **I want** a stable snapshot on the source and a safe placement on the target, **so that** `--resume` finds the file and nothing escapes the project dir.
**Acceptance Criteria**:
- Placement computed by the target only.
  - *Given* target worktree `/home/dev/.stapler-squad/workspaces/ab12/worktrees/fix-login` and uuid `7f3c2a10-1111-4222-8333-944455556666`, *When* `Place` runs, *Then* the file lands at `~/.claude/projects/-home-dev--stapler-squad-workspaces-ab12-worktrees-fix-login/7f3c2a10-1111-4222-8333-944455556666.jsonl` with mode `0600`, dir `0700`.
- Refuses symlink and bad uuid.
  - *Given* the destination dir replaced by a symlink to `/etc`, *When* `Place` runs, *Then* it returns `ErrDestIsSymlink`; *Given* uuid `../../x`, *Then* `ErrInvalidConversationID`.
- Replace mode for a return move (ping-pong).
  - *Given* a stale tombstoned transcript `T0` (10 lines) at the destination from an earlier move and an incoming transcript `T1` whose first 10 lines equal `T0`, *When* `Place(replace=true)` runs, *Then* `T0` is renamed `<uuid>.jsonl.orig` (kept until `FINALIZED`) and `T1` lands with `O_EXCL`; and *Given* `T0` is not a byte prefix of `T1`, *Then* `ErrTranscriptDiverged` and nothing is replaced.
- Stable snapshot.
  - *Given* a transcript whose size changes between two reads 200 ms apart, *When* `Snapshot` runs, *Then* it returns `ErrTranscriptNotStable` (source must be idle).
**Files**: `session/movetranscript/snapshot.go`, `session/movetranscript/place.go`, `session/movetranscript/sidecar.go`, `session/movetranscript/place_test.go`
##### Task 7.1a: Snapshot (two-read stability, hash), `Place` (`O_EXCL`, tmp+rename, `Lstat`) (M)
##### Task 7.1b: Sidecar dir carry with validated relative names and caps (S)

#### Story 7.2: CLI version compare and lazy self-test
**As a** target host, **I want** to know the installed CLI version and whether `--resume` works here (checked lazily on the first `prepare` and cached per CLI version, so boot never needs network, auth or tokens), **so that** `prepare` can warn or fall back before the fence.
**Acceptance Criteria**:
- Older target CLI warns/falls back.
  - *Given* manifest CLI `2.1.341` and target `2.0.9`, *When* `prepare` runs, *Then* the check `cli_version` is `warn` with fallback `cli_version_older` selected unless the owner overrides.
- Self-test result cached.
  - *Given* a synthetic fixture transcript and a scratch dir, *When* the first `prepare` after a CLI version change triggers the self-test (bounded by a 30 s deadline; boot never runs it), *Then* it records `resume_ok=true|false` with the CLI version in memory and the `GetMoveStatus` capability report, later `prepare` calls reuse the cached result, and it never runs against real sessions.
- Same path-length class, and no stale cache across an upgrade (pre-mortem P-8).
  - *Given* a real target worktree path of 140 characters, *When* the self-test runs, *Then* its scratch directory has a path of the same length class (within 8 characters, hashed or truncated encodings included), so a long-path behaviour of the CLI shows up in the self-test and not only on a real session (Test R23); and *Given* the CLI version read at `activate` differs from the version cached by the self-test, *When* `/activate` runs, *Then* it aborts early to the visible `summary_fallback` path before `Start` instead of trusting the cached result (Test R24).
**Files**: `session/movetranscript/cliversion.go`, `session/movetranscript/selftest.go`, `session/movetranscript/selftest_test.go`
##### Task 7.2a: Version parse/compare and self-test with a fake-CLI test seam (M)
##### Task 7.2b: Capability report type for `prepare` (XS)

#### Story 7.3: cwd handling (scope set by SP-1)
**As a** target host, **I want** embedded paths handled exactly as SP-1 proved, **so that** fidelity is kept where tolerated and fixed where not.
**Acceptance Criteria**:
- If rewrite needed (SP-1 default branch assumed false: byte-equality regression).
  - *Given* a transcript whose lines carry `"cwd":"/tmp/ssq-src/wt-a"`, *When* the move places it for target `/tmp/ssq-dst/wt-b` and SP-1 says cwd is tolerated, *Then* the placed bytes equal the source bytes (sha256 equal); if SP-1 says rewrite is required, *Then* every line parses as JSON, `cwd` equals `/tmp/ssq-dst/wt-b`, line count is unchanged and the original is retained as `.orig` until finalize.
**Files**: `session/movetranscript/cwd.go`, `session/movetranscript/cwd_test.go`
##### Task 7.3a: Either regression test or JSON-aware streaming rewrite (per SP-1) (M)

#### Story 7.4: Visible fallback instead of silent stale-UUID clear
**As an** owner, **I want** a banner and an audit field when the conversation was not carried, **so that** I never get a silent fresh conversation.
**Acceptance Criteria**:
- Explicit fallback with reason.
  - *Given* an imported session whose placed transcript fails the post-place check, *When* activation runs, *Then* the session starts from the handoff summary, `TranscriptMode=summary_fallback`, `FallbackReason=resume_not_found`, the stale-UUID clear in `instance_claude.go` does not run silently, and `session_move_fallback_total{reason="resume_not_found"}` increments once.
- Ordinary sessions unaffected.
  - *Given* a non-moved session with a stale UUID, *When* it restarts, *Then* existing behaviour (clear and start fresh) is unchanged (existing test passes).
**Files**: `session/instance/instance_claude.go`, `session/instance/move_start_context.go`, `session/domain/move_record.go` (`fallback_reason` lives on the `session_move` row and is read through the store; nothing is added to `InstanceData` or the hub `Session` table), `session/instance/move_start_context_test.go`
##### Task 7.4a: `MoveStartContext` carried into the start, fallback seed from `HandoffSummary`, banner flag persisted (M)

#### Story 7.5: Handoff summary port
**As a** source host, **I want** a best-effort summary before the fence, **so that** the fallback exists when the source can no longer be asked.
**Acceptance Criteria**:
- Deadline bounded, never blocks the commit.
  - *Given* a summary generator that takes 120 s and a deadline of 20 s, *When* quiesce runs, *Then* the move continues without a summary and `SummaryReady=false`; and a session with no conversation skips generation.
**Files**: `server/services/sessionmove/summary_port.go` (interface only, adapter in 8.4), `session/movetranscript/summary_gate.go`, `session/movetranscript/summary_gate_test.go`
##### Task 7.5a: Deadline wrapper and skip rule (S)

---

## Gate M: `remote-command-transport` merged

Phase B stories that touch `server/services/remote*`, `server/services/remoteregistry`, `session/sshtransport`, `session/cmdtransport`, `config`, `server/dependencies.go`, `server/server.go`, `main.go`, `.golangci.yml`, the scoping budget file or `BUILD` data lists start only after Gate M and begin with a rebase of Phase A work onto the merged main. **Overlap rule**: before each Phase B story, run `git diff --name-only main...sdd/remote-command-transport` and intersect it with the story's Files list; an empty intersection means the story may start now (the check is **re-run at the start of every overlap-gated story**, because a one-time check goes stale within a week, and Phase A rebases onto `main` at every phase boundary, not once; pre-mortem P-6, Test L28; Stories 5.1 and 5.2 expect an empty intersection, since the other branch's changes are in `config`, `remote`, `remoteregistry`, `remotespec`, `.golangci.yml` and `remote.proto`), a non-empty one waits for Gate M. Only 5.3, 10.4's `hostclaim` use, 11.x, 13.1 and the shared registration rows are known to need Gate M. Dependency: branch `sdd/remote-command-transport` (another agent). Wall-clock blocker, owner: Tyler / the implementing agent for that branch.

---

## Phase B: After Gate M (or overlap-free)


### Epic 5: Refactor-first extractions
**Goal**: The seams the move needs exist before it is built, with no behaviour change.

#### Story 5.1: Extract `WirePostStart`
**As a** developer, **I want** the post-start wiring callable without the create pipeline, **so that** the import path reuses it.
**Acceptance Criteria**:
- Pipeline behaviour unchanged.
  - *Given* the existing `sessioncreate` pipeline tests, *When* run after the extraction, *Then* all pass and `WirePostStart(inst, rootDir)` is the only caller of `InjectHookConfig` from a start path (non-test callers today are exactly two: `sessioncreate/pipeline.go:322` and `server/services/approvals/hook_proof.go:214` `RefreshInstanceHookProof`; the grep AC lists both and asserts the second is the proof-refresh path, not a start path).
- Import path semantics decided.
  - *Given* the import activation, *When* it needs hook config, *Then* it goes through `WirePostStart` (fresh injection), not `RefreshInstanceHookProof`; the decision is recorded in the story notes.
**Files**: `server/services/sessioncreate/post_start.go`, `server/services/sessioncreate/pipeline.go`, `server/services/sessioncreate/post_start_test.go`
##### Task 5.1a: Extract Function with mutation check (M)
##### Task 5.1b: Add the second caller test with a fake instance (S)
##### Task 5.1c: Record the `InjectHookConfig` caller inventory and the import-path decision; correct `research/architecture.md` 2.1's "one caller" note via a pointer in the plan (XS)


#### Story 5.2: Extract `peerhttp` from `federation`
**As a** developer, **I want** the peer client, TLS config and SSRF guard shared, **so that** `sessionmove` never imports a sibling leaf.
**Acceptance Criteria**:
- Federation unchanged.
  - *Given* the existing `federation` test suite, *When* run after `git mv` plus codemod, *Then* all pass unmodified and `guardPeerDial` rejects `127.0.0.1` and `169.254.169.254` exactly as before; `PeerTLSTransport` (it lives in `federation/deep_link_resolver.go:108`, not the dial file) moves in the same change and `deep_link_resolver.go` is re-pointed.
- Guards re-keyed in the same PR.
  - *Given* `session_federation_dial.go` is in the `noarchivedrevival` file list (`tools/lint/noarchivedrevival/analyzer.go`, `.claude/rules/noarchivedrevival.md`) and checked by `tools/ci/guardpaths`, *When* the file moves, *Then* the entry is dropped (the file has no start call) with its test data updated, `go test ./tools/ci/guardpaths ./tools/lint/noarchivedrevival` passes, `federationAllowLoopbackDials` moves with its tests, and the federation `!server/web` boundaries row stays valid.
- Pin and redirect refusal added without changing gossip paths.
  - *Given* a pinned client for `tls_pin=3f9a...`, *When* the server presents another cert, *Then* the dial fails before any byte; and *When* a POST gets a `302`, *Then* `CheckRedirect` returns an error.
**Files**: `server/services/peerhttp/client.go`, `server/services/peerhttp/dial_guard.go`, `server/services/peerhttp/pin.go`, `server/services/federation/session_federation_dial.go` (moved), `server/services/federation/deep_link_resolver.go` (re-point, `PeerTLSTransport` moves), `tools/lint/noarchivedrevival/` (entry removal), `.claude/rules/noarchivedrevival.md`, `tools/ci/guardpaths` (rows if triggered), `server/services/peerhttp/peerhttp_test.go`
##### Task 5.2a: `git mv` plus codemod, no alias (M)
##### Task 5.2b: Add pin and `CheckRedirect` (S)
##### Task 5.2c: Re-point `federation` imports, `make gazelle` clean (XS)
##### Task 5.2d: Re-key the `noarchivedrevival` and `guardpaths` entries; run `go test ./tools/ci/guardpaths` in this story's gate (S)


#### Story 5.3: Extract `authfence`
**As a** developer, **I want** one `requireAuthenticatedCaller` for `remote` and `sessionmove`, **so that** the fence is not duplicated.
**Acceptance Criteria**:
- Same semantics.
  - *Given* `require_local_auth=false` and a request with neither token nor session, *When* the fence runs, *Then* it returns `Unauthenticated`; with a valid bearer token it passes (the accepted residual).
**Files**: `server/services/authfence/fence.go`, `server/services/authfence/fence_test.go`, `server/services/remote/auth_fence.go` (re-point)
##### Task 5.3a: Extract (S)
##### Task 5.3b: Re-point `remote` call sites and run its suite (S)

### Epic 11: Flags and composition root
**Goal**: Everything default-off and wired in new files.

#### Story 11.1: Config-only flags
**As an** owner, **I want** `session_move` and `peer_write_channel` readable only from `config.json`, **so that** no listener call can enable the write channel.
**Acceptance Criteria**:
- Flag and settings namespace coexist.
  - *Given* a `config.json` containing `"session_move": true` and `"move_settings": {"grant_ttl_seconds": 900}`, *When* config loads, *Then* both are read, neither shadows the other, and `session_move` reads as a bool (Test Q27; closes review C8).
- Not mutable.
  - *Given* both flags `false` in config, *When* `UpdateFeatureFlag(name="session_move", value=true)` is called, *Then* it returns `PermissionDenied` and `GetFeatureFlag` still reports `false`.
**Sequencing**: Phase A stories 2.3b, 2.4 and 2.1c consume the flags only through a consumer-side `FlagReader` port; this story supplies the real reader and Story 11.2 wires it.
**Files**: `server/services/flagsvc/feature_flag_specs.go` (append), `server/services/featureflags/feature_flag_names.go`, `config/config.go` (fields per SP-7), `server/services/flagsvc/feature_flag_specs_move_test.go`
##### Task 11.1a: Specs, names, config fields, test (S)

#### Story 11.2: Wiring
**As a** developer, **I want** one composition file, **so that** adapters are named in one place.
**Acceptance Criteria**:
- Flag off means no routes.
  - *Given* `peer_write_channel=false`, *When* `POST /internal/session-move/prepare` is sent by an approved peer, *Then* the server returns `404`.
- Flag-off is a 404, unapproved is a 403, and the order is documented.
  - *Given* `peer_write_channel=true` and an enrolled `pending` peer, *When* it posts to a move path, *Then* the response is `403`; *Given* the flag is false, *Then* `404` for every peer (no oracle); the ordering (flag, then signature, audience, nonce `Peek`, trust, nonce `Commit`) is written in `docs/reference/session-move-protocol.md` and asserted by a test that names it.
**Files**: `server/dependencies_sessionmove.go`, `server/server.go` (one registration), `main.go` (one call beside `startSessionFederation`), `server/middleware/auth.go` (exact paths), `server/dependencies_sessionmove_test.go`
##### Task 11.2a: Adapters, route registration, exempt exact paths, flag-off test (M)

### Epic 8: `sessionmove` service
**Goal**: The state machine, peer endpoints, commit point and recovery, as a new handler leaf.

#### Story 8.1: Package skeleton, ports, request pipeline
**As a** developer, **I want** ports and the verify-trust-flag pipeline in front of every handler, **so that** no handler runs unauthenticated.
**Acceptance Criteria**:
- Pipeline order: flag, signature v2 stage 1, audience, nonce `Peek`, trust, nonce `Commit`, then body through `BodyVerifier`.
  - *Given* an enrolled `pending` peer sending a validly signed `POST /internal/session-move/prepare`, *When* the handler pipeline runs, *Then* it returns `403`, increments `peer_approval_denied_total{reason="untrusted"}`, no nonce is committed and the body is never read (test asserts zero bytes consumed through the `BodyVerifier`).
- Handlers drain through `BodyVerifier`.
  - *Given* an approved peer whose body hash differs from the signed header, *When* the handler finishes reading, *Then* `body_mismatch` is returned and the handler's effect is rolled back (no row, no staged byte).
**Files**: `server/services/sessionmove/ports.go`, `server/services/sessionmove/pipeline.go`, `server/services/sessionmove/service.go`, `server/services/sessionmove/pipeline_test.go`
##### Task 8.1a: Ports `SessionPort, GitPort, TranscriptPort, PeerClient, PeerSnapshotSource, Store, Clock` (all consumer-side, defined in `sessionmove`) and `Service` (M)
##### Task 8.1b: Handler pipeline wrapper (S)


#### Story 8.2: Target `prepare`, `abort`, `status`
**As a** source host, **I want** the target to answer every precondition live, **so that** nothing destructive happens before a green preflight.
**Acceptance Criteria**:
- Blocking and warning items.
  - *Given* a target where `claude` is present but unauthenticated, *When* `prepare` runs, *Then* `PreflightReport` has `claude_authenticated=fail(blocking)` with `FixHint "run claude login on <peer>"` and no `SessionMove` row is created in dry-run mode.
  - *Given* a target already holding a non-archived session with title `fix-login`, *When* `prepare` runs, *Then* it returns `title_conflict` naming that session (default policy Q8).
- Expected epoch recorded from `prepare`.
  - *Given* a `prepare` carrying `epoch_next=3` for uuid `7f3c...` and the target's recorded ownership epoch 3 (stale), *When* it runs, *Then* `409 stale_epoch` and no row; with a recorded epoch 2 (or no row), *Then* the target stores `ExpectedEpoch=3` on its `SessionMove` row and returns it in the signed response.
- Branch already in use (ux E12).
  - *Given* a target already holding a non-archived session on branch `claudesquad/fix-login`, *When* `prepare` runs, *Then* blocking `branch_in_use` names that session (ux E12 reads "A session with this branch already exists on <peer>"); distinct from `title_conflict` and from the stale-tombstone case of Story 8.13. Test F117.
- Unsupported process backend refused (pre-mortem P-2).
  - *Given* a session whose process backend has no registered `PaneAlive` liveness test, *When* `prepare` or `DryRunMove` runs, *Then* blocking `backend_unsupported` with the fix hint "This session's terminal backend cannot be verified stopped; move is refused" and nothing destructive happens (Story 8.16, Test F98).
- Capability report and clock offset (pre-mortem P-7).
  - *Given* a target whose signed `CapabilityReport` shows a clock offset above 10 s (blocking above 25 s, the v2 skew window is 30 s) or a flag off, *When* `prepare` runs, *Then* a warn or blocking `clock_offset` or `target_flags_off` check with the fix ("check time sync on <peer>" / "run `peer enable-moves` or the bootstrap script on <peer>"), see Story 13.6 (Tests Q17, Q18).
- Project-config warning.
  - *Given* a target repo whose fetched branch contains `.claude/settings.json` or `.mcp.json`, *When* `prepare` runs, *Then* it returns warn `project_config_present` listing file names only (never contents) and the UI shows it as a review item; the check never blocks.
- Soft reservation with TTL.
  - *Given* a successful non-dry-run `prepare`, *When* 600 s pass with no chunk, *Then* the sweeper deletes the reservation and counts `session_move_orphan_total` only if staged data existed.
**Files**: `server/services/sessionmove/handler_prepare.go`, `server/services/sessionmove/handler_abort.go`, `server/services/sessionmove/handler_status.go`, `server/services/sessionmove/preflight_checks.go`, `server/services/sessionmove/handler_prepare_test.go`
##### Task 8.2a: `prepare` with the check list (trust level and direction of the source, flag on, claude present/authenticated/version, disk vs bundle size, repo present or clonable, branch fetchable, no pending approvals, no same-uuid non-archived (a tombstone for this uuid is handled by Story 8.13), no live tmux name clash, `branch_in_use`, `backend_unsupported`, capability report and clock offset, `CheckPathNotAlreadyManaged`, `epoch_next` recorded as `ExpectedEpoch`, project-config warning) (M)
##### Task 8.2b: `abort` and `status` (idempotent, signed responses) (S)

#### Story 8.3: Chunked upload and commit
**As a** source host, **I want** resumable chunked upload with whole-bundle verification, **so that** a broken link resumes by offset.
**Acceptance Criteria**:
- Offset-append idempotency.
  - *Given* a staged upload at size 8 MiB, *When* the source re-sends the chunk for `offset=4194304`, *Then* the receiver returns `200` with current size `8388608` and does not append; a chunk with `offset=9437184` returns `409` with current size.
- A bad chunk never reaches the staging file.
  - *Given* a chunk whose bytes hash differently from the signed per-chunk sha256, *When* the receiver streams it, *Then* it is written to a temp file, the hash check fails, the temp file is deleted, the staging file size is unchanged and the response is `400 chunk_hash_mismatch`; only a verified chunk is appended.
- Whole-bundle hash gates import.
  - *Given* all chunks received but declared `bundle_sha256` differs, *When* `commit` runs, *Then* `ErrBundleHashMismatch` and the staging file is deleted.
**Files**: `server/services/sessionmove/handler_chunk.go`, `server/services/sessionmove/handler_commit.go`, `server/services/sessionmove/staging.go`, `server/services/sessionmove/handler_chunk_test.go`
##### Task 8.3a: Staging dir 0700/files 0600, offset-append, per-chunk sha256 from signed query/header, size cap, `http.MaxBytesReader`, hash-while-streaming (M)
##### Task 8.3b: Staging TTL sweeper (startup + periodic), shred-by-delete only (S)

#### Story 8.4: Source quiesce
**As an** owner, **I want** the source to stop its pane without losing anything and to prove the pane is dead, **so that** a failed move resumes where it was and no pane survives into the fence.
**Acceptance Criteria**:
- Busy session refused.
  - *Given* a session in bucket `active` with one pending approval `ap-17`, *When* `StartMove` runs without `--interrupt`, *Then* it fails `session_busy` listing `ap-17`; with `--interrupt`, the approval is cancelled via `CancelSession` and the turn is interrupted before commit-dirty.
- Pane stopped and kill-confirmed; worktree and UUID retained.
  - *Given* an idle session with 3 dirty files, *When* `Quiesce` runs, *Then* a commit `[claudesquad] update (moving)` exists with tip `a1b2c3d`, `SessionPort.PaneAlive` is false for the session (backend-neutral, Story 8.16; never a literal `tmux has-session`) and no control-mode client remains (`QuiesceForMove` returns an error if the pane is still alive 3 s after the kill), the worktree directory still exists and the Claude UUID is unchanged; the returned `QuiesceResult` records `PaneDeadVerified=true` and the transcript sha256 used later by `PreFenceRecheck`.
- Commit-set secret re-scan runs immediately before the commit (Story 6.4).
  - *Given* a secret appearing in a non-ignored file between `prepare` and quiesce, *When* `Quiesce` reaches the commit step, *Then* it aborts with `secret_in_commit_set` before committing (Test F94).
- Pre-commit abort resumes automatically, and never revives an archived session.
  - *Given* a move in `QUIESCING` aborted by timeout, *When* the recoverer runs, *Then* the session restarts in its existing worktree with `--resume` and `archived_at` stays `nil`; and *Given* the user archived the session during `QUIESCING`, *When* the abort path runs, *Then* `ResumeAfterMoveAbort` checks `IsArchived()` first and does not start it (analyzer-covered, Story 8.7).
**Files**: `server/services/sessionmove/quiesce.go`, `server/services/sessionmove/adapter_session.go` (or in `server/dependencies_sessionmove.go`), `session/instance/instance_move.go`, `session/instance/instance_move_test.go`
##### Task 8.4a: Orchestrator quiesce step: idle gate (requires the `MoveHold` from Story 8.12 first), approvals cancel, best-effort summary, secret re-scan, commit, record transcript hash (M); the ref is published at the start of `TRANSFERRING` (Story 8.5), which is what UX step 3 "Pushed branch" shows (cross-artifact review N3)
##### Task 8.4b: `Instance.QuiesceForMove` (kill-confirm) and `ResumeAfterMoveAbort` (per SP-6; falls back to `Pause` semantics if infeasible), snapshot-read rule respected (M)


#### Story 8.5: Source drive loop
**As an** owner, **I want** the source to drive PREPARING through IMPORTED with persisted state before each side effect, **so that** a crash re-drives idempotently.
**Acceptance Criteria**:
- Write-then-act.
  - *Given* a failpoint after the `TRANSFERRING` row is written but before the first chunk, *When* the process restarts, *Then* the recoverer re-reads `TRANSFERRING` and resumes uploading from the target's reported offset.
- `TRANSFERRING` begins by publishing the ref, then chunks.
  - *Given* a move entering `TRANSFERRING` with the quiesce commit at `a1b2c3d`, *When* the drive loop runs, *Then* `PublishRef` (create-only, Story 6.2b) completes before the first chunk, and a rejected ref surfaces as the `cannot_create_move_ref` failure at UX step 3 with the pre-commit abort path (Test F41 extended).
**Files**: `server/services/sessionmove/drive.go`, `server/services/sessionmove/drive_test.go`, `server/services/sessionmove/deadlines.go`
##### Task 8.5a: Drive loop with `PublishRef` at the start of `TRANSFERRING`, per-step deadlines from config and the `timed_out` `SubState` flag (M)

#### Story 8.6: Target import
**As a** target host, **I want** import to build an inert, archived `import_pending` record, **so that no automation can start it before a grant.**
**Acceptance Criteria**:
- Record is allow-list built and inert.
  - *Given* a bundle whose projection says `program_kind=claude`, *When* import runs on the target, *Then* the new session has `program` equal to the target's configured claude command (not from the bundle), `path` under the target's state dir, `archived_at` set, `OwnershipState=import_pending`, `auto_yes=false`, `auto_approve=false`, and `session_move_total{outcome="imported"}` increments.
- Trust is never pre-seeded for an untrusted repo.
  - *Given* a bundle for repo identity `<owner>/<repo>` not previously trusted on the target and a fetched branch containing `.claude/settings.json` with a hook and an `.mcp.json`, *When* import completes and the session is later activated, *Then* no workspace-trust entry is written, the session driver surfaces the standard trust dialog (`awaiting_trust`) through the existing dialog handling, and the UI shows "Review this project's settings before continuing"; *Given* the repo identity is already trusted on the target (existing trust entry for its main checkout, `session/launch/trust.go`), *Then* the new worktree path is pre-seeded. Test: `TestImport_should_NotPreseedTrust_When_RepoUntrusted`.
- Transcript placed before any start.
  - *Given* worktree `/home/dev/.../fix-login` created, *When* import completes, *Then* the transcript exists at the computed project dir and `SelfCheck` reports `resume_ok=true|false` in the `IMPORTED` response.
**Files**: `server/services/sessionmove/import.go`, `server/services/sessionmove/import_record.go`, `server/services/sessionmove/import_test.go`
##### Task 8.6a: Repo/worktree: resolve repo by `github_owner/repo` identity (clone via `GitHubResolver` if absent), `FetchIntoWorktree`, `VerifyTip`, trust pre-seed only when the repo identity is already trusted (Q17) (M)
##### Task 8.6b: Build record from projection, unpack, place transcript, create archived `import_pending` row, `SelfCheck` (M)

#### Story 8.7: Commit point, grant and activation function
**As an** owner, **I want** one durable source write that fences before the target is told to start, **so that** two live copies cannot arise from a lost ack.
**Acceptance Criteria**:
- Ordered, atomic commit point (live archive CAS, then one durable tx).
  - *Given* a move in `IMPORTED` with ownership `epoch=2` that passed `PreFenceRecheck` (Story 8.14), *When* `Fence` runs, *Then* (1) `SessionPort.Fence` performs `Instance.SetArchivedAtIfNilAndStop`, then (2) `movestore.CommitFence` commits ownership `epoch=3 owner=host_01JEXAMPLETGT state=fenced_awaiting_activation`, tombstone, retention hold, `phase=FENCED` and `archived_at` (via the `instancestore` port, Story 4.2); the commit point is (2).
  - *Given* a kill after the tx commits but before the grant is sent, *When* the process restarts, *Then* ownership shows `epoch=3 ... fenced_awaiting_activation`, the source is archived (boot load) and held, release and kill-confirm run (Story 8.14), and the recoverer re-sends `/activate` with a re-signed grant.
  - *Given* a kill before the tx commits, *Then* ownership is still `epoch=2`, the in-memory CAS is compensated (`UnarchiveForMoveAbort`) or absent after a reboot, and the move aborts pre-commit.
- Activation only with a verified token, once, against the expected epoch.
  - *Given* a verified `*ActivationToken` for `epoch=3`, *When* `/activate` is called twice, *Then* the second returns the stored `STARTED{mode}` and no second process starts; a grant for `epoch=2` returns `409 stale_epoch`; a grant whose epoch differs from the target's recorded `ExpectedEpoch` returns `409 epoch_mismatch` (target recorded epoch stale case included); `activate(nil)` returns `ErrNoToken`.
- Lint ratchet over every start or unarchive site.
  - *Given* `activate.go`, `recover.go`, `rollback.go`, `import.go`, `adapter_session.go` and `session/instance/instance_move.go` in the analyzer file set, *When* the analyzer runs, *Then* each `Start(false)` or unarchive call carries either an `IsArchived()` check or `//nolint:noarchivedrevival <reason>` (the one activation start reads `//nolint:noarchivedrevival user-initiated move activation, grant verified`), and removing any one annotation or check makes the analyzer test fail (mutation test per file).
**Files**: `server/services/sessionmove/commit_fence.go`, `server/services/sessionmove/handler_activate.go`, `server/services/sessionmove/activate.go`, `tools/lint/noarchivedrevival/` (file set), `.claude/rules/noarchivedrevival.md` (file list)
##### Task 8.7a: `Fence` sequence (live CAS, `CommitFence` tx), grant signing and storage, send `/activate` with retry and re-sign on `ResumeMove` (M)
##### Task 8.7b: Target `/activate`: verify grant to a token, reject zero token, checks (`grant.epoch == ExpectedEpoch` and `> ownership.epoch`, no live pane via `SessionPort.PaneAlive` (Story 8.16), row `IMPORTED` then CAS to `ACTIVATING` (Story 8.15) or, for the idempotent re-drive of Story 8.15, an `ACTIVATING` no-pane row for the same `move_id` and epoch, not expired, no `AbortTombstone`), source-epoch re-check, single annotated start through `WirePostStart` (M)
##### Task 8.7c: Analyzer file-set entries (`activate.go`, `recover.go`, `rollback.go`, `import.go`, `adapter_session.go`, `instance_move.go`), rule doc lines, analyzer tests with mutation checks (S)


#### Story 8.8: Recovery, rollback and forced takeover
**As an** owner, **I want** every non-terminal move resolvable by one action, **so that** nothing stays stuck and nothing is guessed.
**Acceptance Criteria**:
- Boot recovery never starts an archived session.
  - *Given* a source with a persisted move in `FENCED` and an unacknowledged grant, *When* the process restarts, *Then* the recoverer re-sends `/activate` and does not start any local session; `noarchivedrevival` tests still pass with `recover.go` in the set.
- Rollback by attestation, signed only by the CAS winner.
  - *Given* a `FENCED` move and a target returning `NeverStartedAttestation{move_id:01JEXAMPLEMOVE}` (signed only from a target row read back in `ABORTED` after the Story 8.15 CAS), *When* `RollbackMove` runs, *Then* the source unarchives via the annotated path with `owner=source, epoch=4` and a late `/activate` with the epoch-3 grant on the target returns `403 aborted`.
- Forced takeover probes first, then ties break deterministically.
  - *Given* the target is unreachable and the operator confirms `--force-takeover`, *When* `RollbackMove` runs, *Then* it first sends a v2 `status` probe; if the target answers with any state at the next epoch (`IMPORTED`, `ACTIVATING`, `ACTIVE`) it refuses `target_reachable` and points to Finish move or the attestation path (test: `TestForcedTakeover_should_Refuse_When_TargetAnswersProbe`); only a failed probe (timeout, refused, dial error) writes `epoch=4 owner=source`.
  - *Given* later contact where the target shows the session active at epoch 3, *Then* the target `SelfFence`s only through the verified probe of Story 8.10 (stop, archive, tombstone) and `session_move_fence_conflict_total` increments; with equal epochs the lexicographically smaller host id wins.
- Three-host chains use `grant.epoch > recorded`, not equality.
  - *Given* hosts X, Y, Z with moves X to Y (epoch 1), Y to Z (epoch 2), Z to X (epoch 3) and X's tombstone saying owner Y epoch 1, *When* Z's grant for epoch 3 reaches X after `prepare` recorded `ExpectedEpoch=3`, *Then* X activates; a replay of the epoch-1 bundle is `409 stale_epoch`.
- Orphan sweeper never deletes under a fenced source, and leaves an attestation (pre-mortem finding 3).
  - *Given* a target `IMPORTED` row older than the sweeper timeout with no grant, *When* the sweeper runs, *Then* it first sends a v2 `status` probe to the source for that `move_id`; if the source answers `FENCED` (or ownership fenced to us at `ExpectedEpoch - 1`) it **deletes nothing** and raises the stuck-move notification instead; if the source answers a pre-commit phase, `ABORTED` or unknown it takes the Story 8.15 CAS `IMPORTED -> ABORTED` (so an attestation exists and a late `/activate` gets `403 aborted`), keeps the `AbortTombstone`, and only then deletes the artifacts (record, worktree, transcript, staging) and increments `session_move_orphan_total`; if the source is unreachable it waits for the hard TTL (default 24 h) before the CAS, so a sleeping laptop between `CommitFence` and `/activate` finds its import intact on wake.
  - *Given* the sweeper timeout setting, *When* config is read, *Then* it must exceed the grant TTL (15 min) plus the source's stuck-move notification deadline, or startup logs a config error and uses the default. Tests F106-F109.
**Files**: `server/services/sessionmove/recover.go`, `server/services/sessionmove/rollback.go`, `server/services/sessionmove/selffence.go`, `server/services/sessionmove/orphan_sweeper.go`, `server/services/sessionmove/recover_test.go`
##### Task 8.8a: Boot recoverer implementing the failure matrix (M)
##### Task 8.8b: `RollbackMove`, attestation, abort tombstone, forced takeover with probe, ping-pong cooldown and epoch rule (M)
##### Task 8.8c: `SelfFence` (callable only from the verified-claim path and the `MoveRelationship` check), orphan sweeper with source probe and CAS abort (M)


#### Story 8.9: Operator RPC handler
**As an** owner, **I want** the complete operator RPC set listed once here, **so that** UI and `ssq` drive the same service and no UX action lacks an RPC (cross-artifact review C3): `StartMove` (carries optional `retry_of` move id, the UX **Retry**, plus `interrupt` and `allow_secrets_in_commit`), `DryRunMove`, `GetMoveStatus` (carries `refresh_peer`, the UX **Check now**), `ListMoves`, `CancelMove`, `RollbackMove` (`force`), `ResumeMove`, `DeleteMovedSourceCopy` (Story 8.11). Peer actions live in `PeerService` (Story 10.3).
**Acceptance Criteria**:
- Fenced, rate limited, audited.
  - *Given* no token and no session, *When* `StartMove` is called, *Then* `Unauthenticated`; *Given* a bearer token and 4 `StartMove` calls inside 10 s, *Then* the 4th returns `ResourceExhausted`, and each accepted move row records `caller_kind=bearer`.
- Retry and Check now have a defined RPC shape.
  - *Given* a move that ended `ABORTED` after a link failure, *When* **Retry** is pressed, *Then* the UI calls `StartMove{retry_of:<old move_id>}` which creates a new `move_id` for the same session with the old options (the old row stays as audit); *Given* a `FENCED` move, *When* **Check now** is pressed, *Then* `GetMoveStatus{refresh_peer:true}` sends one signed `status` to the peer and returns the refreshed state (rate limited to once per 5 s per move). Tests Q23, Q24.
- The secret-scan override is explicit and audited (Story 6.4).
  - *Given* a `secret_in_commit_set` blocker and `StartMove` without `allow_secrets_in_commit`, *Then* `FailedPrecondition secret_in_commit_set`; with it, the move proceeds and the audit row records the override and `caller_kind`. Test F95.
- Every operator RPC is present and no other.
  - *Given* the `SessionMoveService` descriptor, *When* reflected, *Then* it lists exactly the eight RPCs above (Test Q25).
- Move to a never-approved peer impossible.
  - *Given* peer `host_01JEXAMPLEENEMY` `pending`, *When* `StartMove(target=host_01JEXAMPLEENEMY)` is called with a valid token, *Then* `FailedPrecondition peer_not_approved` and no row is created.
**Files**: `server/services/sessionmove/rpc_service.go`, `server/services/sessionmove/rpc_service_test.go`, `server/services/sessionmove/rate_limit.go`
##### Task 8.9a: Handler, fence via `authfence`, idempotent `StartMove` on `move_id`, per-session exclusion through `MoveHold` (Story 8.12) (M)
##### Task 8.9b: `retry_of`, `refresh_peer` (5 s rate limit), `allow_secrets_in_commit`, `DeleteMovedSourceCopy` registration, descriptor test (S)

#### Story 8.10: Detective control (hint, then verified probe)
**As a** reviewer, **I want** each host to notice a peer showing the same session at a higher epoch and to act only on authenticated proof, **so that** a missed fence is detected without letting any LAN host kill a running session.
**Acceptance Criteria**:
- The snapshot field is a hint only.
  - *Given* a mirrored snapshot `{uuid:7f3c..., owner_epoch:3}` from any peer (including an unapproved or MITM source) and the local session active at `epoch=2`, *When* the reconciler receives it, *Then* it raises a persistent notification "A copy of fix-login may be running on <peer>" and enqueues at most one `status` probe per (peer, uuid) per 60 s; the session is **not** stopped, archived or tombstoned; an older peer that omits `owner_epoch` is ignored.
- Act only on a verified, request-bound `OwnerClaim`.
  - *Given* the v2-signed `GET /internal/session-move/status?session=<uuid>` sent to the peer claiming the higher epoch, *When* the response carries a valid `X-Peer-Resp-Sig` from an `approved` peer bound to our request nonce and audience and an `OwnerClaim{owner_host_id==signer, epoch:3}` with `epoch > recorded` (or equal with the smaller host id), *and the signer has a `MoveRelationship` to the uuid* (it is a counterparty in a persisted `session_move` row for that uuid on this host, or the host named by `moved_to_host_id` or `moved_from`), *Then and only then* `SelfFence` runs (stop, archive, tombstone) and `session_move_fence_conflict_total` increments.
- Negative cases never act.
  - *Given* (a) an enrolled `pending` or `revoked` peer serving `owner_epoch=999`, (b) an `approved` peer whose response signature is missing or wrong, (c) a replayed older valid status response, (d) a claim whose `owner_host_id` differs from the signer, (e) a claim with `epoch <= recorded`, (f) an unreachable peer, (g) an `approved` peer with a perfectly valid signed claim at a higher epoch for a uuid it has no `MoveRelationship` to, *When* each is processed, *Then* no `SelfFence` runs and the local session is untouched. Test: `TestSelfFence_should_NotAct_When_SnapshotUnsignedOrPeerUnapproved` (cases a-g; case g is also its own Test F110) plus the 15.2 negatives. The choice (relationship required, not any approved peer) is recorded in ADR-001's residual list.
**Files**: `server/services/federation/session_federation.go` (additive hint field), `proto/session/v1/types.proto` (additive `owner_epoch`), `server/services/sessionmove/epoch_reconciler.go`, `server/services/sessionmove/ports.go` (`PeerSnapshotSource`), `server/dependencies_sessionmove.go` (adapter over `federation`), `server/services/sessionmove/epoch_reconciler_test.go`
##### Task 8.10a: Proto field and federation snapshot mapping (S)
##### Task 8.10b: Reconciler consuming the `PeerSnapshotSource` port, notification and probe rate limit (S)
##### Task 8.10c: Verified status probe, `OwnerClaim` validation and the only call into `SelfFence` (M)

#### Story 8.11: Delete the source copy and clean the move ref
*(Scope: RA-14 and plan Q19. `DeleteMovedSourceCopy` is the one RPC added beyond the earlier list; the ux S10 CLI `ssq sessions move-cleanup` is documented there.)*
**As an** owner, **I want** an explicit step that removes the retained worktree, transcript copy and sidecars on the source after a finished move, and the temporary git ref cleaned on every terminal path, **so that** a confidential transcript copy does not live forever and no ref leaks.
**Acceptance Criteria**:
- Explicit operator action, only after `FINALIZED`.
  - *Given* a `FINALIZED` move and the tombstoned source still holding worktree `<dir>/fix-login`, a transcript copy, sidecars and `.orig` backups, *When* the operator calls `DeleteMovedSourceCopy` (UI "Delete the copy on this computer", `ssq sessions move-cleanup <id>`), *Then* those artifacts are removed, the tombstone and ownership row remain held, and in any other phase the call returns `FailedPrecondition not_finalized`.
- Never automatic.
  - *Given* 400 days after `FINALIZED` with no operator action, *When* the retention sweeper runs, *Then* the artifacts still exist.
- `MoveRef` cleaned on every terminal state.
  - *Given* moves ending `ABORTED`, `ROLLED_BACK`, `FORCED_TAKEOVER` and `FINALIZED`, *When* each terminal state is reached or re-driven by the recoverer, *Then* `refs/ssq/moves/<move_id>` is deleted idempotently; a deletion failure is retried by the sweeper, counted, and never blocks the state change.
**Files**: `server/services/sessionmove/source_cleanup.go`, `server/services/sessionmove/source_cleanup_test.go`, `server/services/sessionmove/rpc_service.go` (one method), `internal/ssqcli/session_move_cleanup.go`
##### Task 8.11a: `DeleteMovedSourceCopy` (fenced by `authfence`, audited, rate limited) (S)
##### Task 8.11b: Ref cleanup wiring on all terminal paths (S)

#### Story 8.12: Per-session `MoveHold` and automation skip
**As an** owner, **I want** the session locked against everything that could restart it or change it between quiesce and the end of the move, **so that** the quiesced pane stays dead and the bundle stays true.
**Acceptance Criteria**:
- Hold published before the pane stops.
  - *Given* an idle session `7f3c...`, *When* `StartMove` creates the `SessionMove` row, *Then* `Instance.EnterMoveHold(move_id)` publishes `MoveHoldID` in the snapshot before `QuiesceForMove` is called, and a second `StartMove` returns `ErrMoveInProgress`.
- Every start-deciding automation skips a held session.
  - *Given* a held session whose pane is dead (quiesced, `archived_at` nil), *When* the health checker (`recoverMissingSession`), review-queue poller, session driver, boot start loop, hot restore and wake revive each evaluate it, *Then* none calls `Start` (fake `Starter` count 0) and each increments `session_move_hold_skip_total{caller}`. Test: `TestMoveHold_should_BlockHealthCheckerRevive_When_QuiescedPaneDead` ticks the health checker between quiesce and commit and asserts zero starts and an unchanged transcript sha256.
- User RPCs refuse during `PREPARING..FENCED`.
  - *Given* a held session, *When* attach, send-input, archive, delete, restart, pause, unarchive, rename or edit-tags is called, *Then* each returns `FailedPrecondition move_in_progress` (UI text "Move in progress") and the record and transcript are unchanged.
- Restored at boot from the persisted row (pre-mortem finding 4, re-review N1).
  - *Given* a source killed during `QUIESCING` (row non-terminal, `archived_at` nil, pane dead) and automations that would otherwise restart it, *When* the process boots, *Then* `applyMoveStateAtBoot` (named site in Story 4.2c, `server/dependencies_sessionmove_boot.go`) re-enters the `MoveHold` for every non-terminal pre-`FENCED` `session_move` row **before** any automation registers and before the boot start loop, a fake `Starter` records zero `Start` calls, and the recoverer then aborts or resumes the move with `PreFenceRecheck` unchanged. Tests F103, F104; mutation F105.
- Released only by a terminal outcome.
  - *Given* a move ending `ABORTED`, *When* `ResumeAfterMoveAbort` has restarted the pane, *Then* the hold is released after the restart, never before; after `FENCED` the archived/ownership state replaces the hold.
**Files**: `session/instance/move_hold.go`, `session/instance/move_hold_test.go`, `session/domain/instance_snapshot.go` (additive `MoveHoldID`), `session/autonomous/health.go`, `session/driver/session_driver.go`, `session/review_queue_poller.go`, `session/instance/hot_restore.go`, `server/wakes/revive.go`, `server/dependencies_instances.go`, `server/services/session_service_lifecycle.go` (guards)
##### Task 8.12a: `EnterMoveHold`/`ReleaseMoveHold`, snapshot field, `IsMoveHeld()` accessor (M)
##### Task 8.12b: Automation skips beside each `IsArchived()` check, with the analyzer extended where it already reads `IsArchived()` (S)
##### Task 8.12c: Mutating RPC refusals and UI text (S)
##### Task 8.12d: Restore `MoveHold` from non-terminal pre-`FENCED` rows at boot via `applyMoveStateAtBoot`, ordering before automation registration (S)

#### Story 8.13: Import over an existing tombstone (return move)
**As an** owner, **I want** moving a session back to a host that still holds its tombstone to work after real work happened elsewhere, **so that** ping-pong does not fail on a stale worktree, branch or transcript.
**Acceptance Criteria**:
- Return move revives the tombstone in place.
  - *Given* the target holds a tombstone for `7f3c...` (ownership `moved`, epoch 1, stale worktree, stale transcript `T0` of 10 lines, local branch tip `b1`) and the bundle has `epoch_next=3`, tip `b7` (three commits made on the other host, `b1` an ancestor of `b7`) and transcript `T1` whose first 10 lines equal `T0`, *When* import runs, *Then* ownership goes `moved -> import_pending` (`ExpectedEpoch=3`), the local branch fast-forwards to `b7`, the stale worktree is replaced (old directory kept as `<dir>.orig` until `FINALIZED`), `T0` becomes `<uuid>.jsonl.orig` and `T1` is placed, the existing row is updated in place (same uuid key; no duplicate row, no title-conflict error), and on activation `import_pending -> owned` at epoch 3 with the tombstone hold released at `FINALIZED`.
- Diverged state refuses before the fence.
  - *Given* the stale local tip `b1` is not an ancestor of `b7`, or `T0` is not a prefix of `T1`, *When* `prepare` or import checks run, *Then* blocking `stale_tip_diverged` or `ErrTranscriptDiverged`, nothing is replaced and the source is not fenced.
- Replays rejected.
  - *Given* a replay of the first bundle (`epoch_next=1`), *When* it arrives, *Then* `409 stale_epoch`.
**Files**: `server/services/sessionmove/import_tombstone.go`, `server/services/sessionmove/import_tombstone_test.go`, `session/movegit/fetch.go`, `session/movetranscript/place.go`
##### Task 8.13a: Tombstone detection, ancestor and prefix checks in `prepare` (M)
##### Task 8.13b: In-place replacement with `.orig` retention and ownership transitions (S)
**Built (PR `sdd/session-move-tombstone-revival`)**: `sessionmove.TombstonePort` (optional, `Service.Tomb`), `movegit.ReviveWorktree`/`RestoreWorktree`, `liveMoveRevival` with a durable per-session marker, `movetranscript` `.orig` swap. Deviation from the ACs above: the worktree is fast-forwarded in place (branch released by detaching, fetched without force, re-attached) and the old tip is recorded for an exact restore, instead of renaming the directory to `<dir>.orig`, because a renamed git worktree loses its link to the repository. The transcript uses the `.orig` pattern as written. A revival is only taken when this host's ownership row says a move to the sender fenced the copy; a user-archived copy, a copy fenced toward another host and a live copy stay `session_absent`. The old copy is dropped when the target reaches ACTIVE (the point after which the move cannot be aborted), not at the source's FINALIZED, which the target is never told about. `stale_tip_diverged` surfaces at import (before the fence), not at `prepare`, because the incoming tip is not known until the bundle arrives; the dirty-worktree check (`stale_worktree_clean`) is in `prepare`.

#### Story 8.14: `PreFenceRecheck`, kill-confirm and release before the grant
**As an** owner, **I want** the source verified unchanged and its pane verified dead inside the fence sequence, **so that** a revived pane or an edited transcript can never ride a fence out the door, and no grant leaves while a pane lives.
**Acceptance Criteria**:
- Re-check before the fence.
  - *Given* a move in `IMPORTED` whose manifest records `TipSHA a1b2c3d` and transcript sha256 `aa..`, *When* `PreFenceRecheck` runs and the transcript hash is now `bb..`, or the branch tip is `e4f5a6b`, or `SessionPort.PaneAlive` is true, *Then* it returns `ErrSourceChanged{what}`, the fence is not taken, the move aborts pre-commit (`ResumeAfterMoveAbort`) and the target import is aborted. Test: `TestPreFenceRecheck_should_Abort_When_TranscriptGrewAfterSnapshot`.
- Kill-confirmed before any grant.
  - *Given* `CommitFence` succeeded, *When* the source runs `releaseArchivedProcesses` synchronously and asserts `SessionPort.PaneAlive` is false (any registered backend, Story 8.16), *Then* only then is the grant signed and sent; with failpoint `fp_fence_before_release` killing the process there, the recoverer runs release and the assertion before re-sending `/activate`; if the pane is still alive after 3 attempts the `needs_attention` `SubState` flag is set on the `FENCED` row (not a new phase) and no grant is sent. Test: `TestFence_should_NotSendGrant_When_PaneStillAlive`.
- Backend-neutral (pre-mortem P-2).
  - *Given* a session on each registered backend (tmux, tymux, native) whose process is still running after `CommitFence`, *When* `ReleaseAndConfirm` runs, *Then* it reports alive on each and no grant is sent. Test F97 (parameterised) with mutation F99 (`PaneAlive` replaced by a constant `false` makes it fail).
- The 5-minute reaper is not load-bearing.
  - *Given* the archived-session reaper tick (`archivedReapInterval`) faked to fire last, *When* the fence completes, *Then* the log order shows pane-dead before grant-sent (fake clock, ordered event log).
**Files**: `server/services/sessionmove/prefence.go`, `server/services/sessionmove/release.go`, `server/services/sessionmove/prefence_test.go`, `server/services/sessionmove/adapter_session.go`
##### Task 8.14a: `PreFenceRecheck` and its failpoints (M)
##### Task 8.14b: `ReleaseAndConfirm` through `SessionPort`, grant gating and retry (S)

#### Story 8.15: Target `ACTIVATING` CAS (activate and abort are mutually exclusive)
**As a** target host, **I want** exactly one of activate and abort to win from `IMPORTED`, **so that** a `NeverStartedAttestation` can never be signed while the session is starting.
**Acceptance Criteria**:
- One CAS decides.
  - *Given* a target row `IMPORTED` for `01JEXAMPLEMOVE`, *When* `/activate` and `/abort` arrive concurrently across 100 barrier-randomised interleavings, *Then* exactly one CAS from `IMPORTED` wins: `ACTIVATING` (abort answers `409 already_activating` with the row state and signs nothing) or `ABORTED` (activate answers `403 aborted`); the attestation is signed only from a row read back in `ABORTED`. Test: `TestActivateAbortRace_should_NeverSignAttestationWhileStarting`; counter `session_move_activation_race_total{winner}`.
- Failpoint between the CAS and `Start`.
  - *Given* failpoint `fp_activate_after_cas_before_start` with a slow start, the source `/activate` timing out at 60 s and the operator clicking Roll back, *When* the source sends `abort`, *Then* the target answers `409 already_activating`, no attestation exists, `RollbackMove` refuses without a forced takeover, and when `Start` completes the row becomes `ACTIVE`.
- Boot recovery of `ACTIVATING`.
  - *Given* a target row left in `ACTIVATING` by a crash, *When* the process restarts, *Then* (a) if a live tmux pane for the session name and conversation uuid exists it is adopted (row `ACTIVE`, `activation_adopted` counted); (b) if no pane exists the row stays `ACTIVATING` with the `activating_no_pane` `SubState` flag, nothing starts from the stored grant, and `status` reports the flag; only a fresh signed `/activate` carrying an unexpired grant (re-signed by `ResumeMove`) starts it.
- Re-drive of a stuck `ACTIVATING` row (adversarial re-review N3).
  - *Given* a target crash at `fp_activate_after_cas_before_start` leaving `ACTIVATING` with no pane, *When* the operator runs `ResumeMove` on the source, *Then* the re-signed `/activate` for the same `move_id` and grant epoch is accepted by the `ACTIVATING`, no-pane row as an idempotent re-drive (still subject to the source-epoch re-check, expiry and `PaneAlive` false), and the row reaches `ACTIVE` with exactly one process. Test F112.
- Operator-only release when re-drive is impossible.
  - *Given* a row stuck `ACTIVATING` with no pane and a source that will not re-send, *When* the operator runs `stapler-squad move release-activating <move_id>` on the target (a local CLI, no RPC and no HTTP route, like `peer approve`), *Then* it performs the CAS `ACTIVATING -> IMPORTED` only if `PaneAlive` is false and the row's `ExpectedEpoch` still equals the grant epoch and the source-epoch probe (when reachable) is not above it; afterwards the normal paths apply (`ResumeMove` re-drive, or `abort` with attestation). With a live pane, or an epoch mismatch, it refuses and changes nothing. Tests F113, F114, F115.
- Source epoch re-confirmed before the start.
  - *Given* a grant for epoch 3 and the source reachable and reporting epoch 4 on a signed `status`, *When* `/activate` runs, *Then* `409 stale_epoch` and no `Start`.
**Files**: `server/services/sessionmove/activate.go`, `server/services/sessionmove/handler_abort.go`, `server/services/sessionmove/activate_race_test.go`, `session/movestore/transitions.go`, `cmd/commands/move_release_activating.go`, `cmd/commands/move_release_activating_test.go`
##### Task 8.15a: `IMPORTED -> ACTIVATING|ABORTED` CAS in `movestore` and both handlers (M)
##### Task 8.15b: Adoption, boot recovery, idempotent re-drive of an `ACTIVATING` no-pane row and the source-epoch re-check (S)
##### Task 8.15c: Operator-only `move release-activating` CLI (`ACTIVATING -> IMPORTED` guarded by `PaneAlive` false and epoch match), route-walk test that no RPC or route exposes it (S)


#### Story 8.16: Backend-neutral `SessionPort.PaneAlive` (pre-mortem P-2)
**As an** owner, **I want** every "is the process dead" check to ask the backend that started the pane, **so that** a tymux or native session cannot pass a tmux-only check while its process lives and survive into the fence.
**Acceptance Criteria**:
- Implemented over `session/procbackend` for every registered backend.
  - *Given* a session started on each of the tmux, tymux and native backends, *When* `PaneAlive(uuid)` runs before and after the process is stopped, *Then* it returns true then false for each, answered by the backend registry that started the pane. Test F96.
- No literal tmux liveness in the move leaf.
  - *Given* the files under `server/services/sessionmove`, *When* a grep test searches for `has-session` outside the tmux backend adapter, *Then* it finds none: Stories 8.4 (quiesce kill-confirm), 8.14 (release before the grant), 8.7b (no live pane at activate) and the target `ACTIVATING` adoption call `PaneAlive`. Tests F100, F101, F102.
- `prepare` refuses an unsupported backend.
  - *Given* a registered backend that implements no liveness test, *When* `prepare` or `DryRunMove` runs for a session on it, *Then* blocking `backend_unsupported` and no state changes. Test F98.
- Mutation check.
  - *Given* `PaneAlive` replaced by a constant `false`, *Then* F97 fails (Test F99).
**Files**: `server/services/sessionmove/ports.go` (`PaneAlive`), `server/dependencies_sessionmove.go` (adapter over `session/procbackend`), `server/services/sessionmove/pane_alive_test.go`
##### Task 8.16a: Port method and adapter over `session/procbackend` with a per-backend liveness test (M)
##### Task 8.16b: Replace the literal checks in Stories 8.4, 8.7b, 8.14, 8.15 call sites, grep test, `backend_unsupported` in `prepare`, per-backend parameterised fence test with mutation check (S)

### Epic 9: Re-registration on the target
**Goal**: Nothing sensitive is carried; the target mints its own.

#### Story 9.1: Activation wiring
**As an** owner, **I want** the moved session to have the target's own MCP URL, credential, hooks and listeners, **so that** approvals and notifications work from the first turn.
**Acceptance Criteria**:
- Target's own values, none from the bundle.
  - *Given* a bundle projection with no `mcp_server_url`, *When* `activate` runs, *Then* `SetMCPServerURLProvider` is called before launch, the MCP config file `<configDir>/mcp/7f3c2a10-....json` is created with the target's local token, `.claude/settings.local.json` contains the target's hook base URL, and `WirePostStart` ran exactly once.
**Files**: `server/services/sessionmove/activate_wiring.go`, `server/services/sessionmove/activate_wiring_test.go`, `session/launch/trust.go` (call only)
##### Task 9.1a: Adapter calls `SetMCPServerURLProvider`, `InjectHookConfig`, trust pre-seed only for an already-trusted repo identity (Q17, Story 8.6), `WirePostStart` (M)

#### Story 9.2: Privilege flags and backlog link
**As an** owner, **I want** auto-approve flags off after a move and the backlog item left in place with a deep link, **so that** a compromised bundle cannot enable them and links do not dangle.
**Acceptance Criteria**:
- Flags default off.
  - *Given* a source with `auto_approve=true`, *When* it moves, *Then* the target session has `auto_approve=false` and the move details show "auto-approve was turned off".
- Deep link, item stays.
  - *Given* a source session linked to backlog item `bk-204`, *When* it moves, *Then* the target session stores `moved_from{host_id:host_01JEXAMPLESRC, backlog_item_id:bk-204}` and the source item shows "session moved to <peer>" with a `DeepLinkResolver` link; no `item_session` row is created on the target.
**Files**: `server/services/sessionmove/import_flags.go`, `server/services/sessionmove/backlog_link.go`, `session/domain/move_record.go`, `server/services/sessionmove/backlog_link_test.go`
##### Task 9.2a: Flag reset, `moved_from` field, source-side note (M)

#### Story 9.3: PR tracking, wake triggers, source approvals
**As an** owner, **I want** PR polling to restart on the target and the archived source to stay inert, **so that** nothing double-fires.
**Acceptance Criteria**:
- Inert source.
  - *Given* a wake trigger scheduled on the archived source, *When* it fires, *Then* it no-ops (checked `IsArchived()` in `server/wakes/revive.go`); and the target rebuilds PR polling from `github_pr_url` and carries `session_pr_tombstone` rows so a detached PR is not re-attached.
**Files**: `server/services/sessionmove/pr_rebuild.go`, `server/services/sessionmove/pr_rebuild_test.go`, `session/domain/movespec/pr_tombstone_member.go`
##### Task 9.3a: Export/import of `session_pr` set and tombstone rows, polling restart (S)

#### Story 9.4: Program kind and unsupported sessions
**As an** owner, **I want** clear refusals, **so that** I am never surprised.
**Acceptance Criteria**:
- Refusal list.
  - *Given* a one-shot session, a workflow-owned session, a remote (SSH) session, *When* `DryRunMove` runs, *Then* each returns blocking `program_unsupported|oneshot|workflow_owned|remote_session` with a one-line fix hint; an Aider session returns `warn` "a summary restart will be used" (default Q12).
**Files**: `server/services/sessionmove/eligibility.go`, `server/services/sessionmove/eligibility_test.go`
##### Task 9.4a: Eligibility checks feeding `PreflightReport` (S)

### Epic 10: Proto, RPC and CLI
**Goal**: One unary API for UI and `ssq`.

#### Story 10.1: Protos
**As a** developer, **I want** `session_move.proto` and `peer.proto`, **so that** clients are generated.
**Acceptance Criteria**:
- Unary only, flat requests.
  - *Given* the new protos, *When* `make proto-gen` and `protobreaking` run, *Then* both pass and every RPC in `SessionMoveService` is unary (no streaming) so `ssq` builds a command for each, and the service lists exactly the eight operator RPCs of Story 8.9 (`StartMove`, `DryRunMove`, `GetMoveStatus`, `ListMoves`, `CancelMove`, `RollbackMove`, `ResumeMove`, `DeleteMovedSourceCopy`); `PeerService` lists `ListPeers`, `CheckPeer`, `RevokePeer`, `RemovePeer` (Story 10.3).
**Files**: `proto/session/v1/session_move.proto`, `proto/session/v1/peer.proto`, `server/services/sessionmove/rpc_convert.go`
##### Task 10.1a: Messages, services, conversions (M)

#### Story 10.2: Registry and `ssq` surface
**As an** owner, **I want** `ssq sessions move-host <id> --to <peer> --wait --dry-run`, **so that** I can drive a move headless.
**Acceptance Criteria**:
- Exit codes.
  - *Given* a move that ends `FINALIZED`, *When* `ssq sessions move-host 7f3c... --to host_01JEXAMPLETGT --wait` finishes, *Then* it exits `0`; failed with source intact exits `1`; `FENCED` unconfirmed exits `3` (this covers a `FENCED` row with or without the `needs_attention` `SubState`; the JSON on stdout carries `sub_state` so a script can tell them apart); progress phase list goes to stderr, JSON to stdout.
- Cleanup command exists.
  - *Given* a `FINALIZED` move, *When* `ssq sessions move-cleanup <id>` runs, *Then* it calls `DeleteMovedSourceCopy` (Story 8.11) and exits `0`; in any other phase it exits `1` with `not_finalized`. Test Q26.
**Files**: `docs/registry/features/session-move.json`, `internal/ssqcli/session_move_cleanup_alias.go`, `internal/ssqcli/aliases.go` (or the existing alias file), `internal/ssqcli/session_move_wait.go`, `internal/ssqcli/session_move_wait_test.go`
##### Task 10.2a: Registry rows with `tested:true` and `testIds`, `make registry-generate` (S)
##### Task 10.2b: Alias and `--wait` poller on unary `GetMoveStatus` (S)

#### Story 10.3: PeerService (own leaf `peerrpc`)
**As an** owner, **I want** `ListPeers`, `CheckPeer` (the UI **Test** button), `RevokePeer` and `RemovePeer` (the UI **Remove** button) over RPC, **so that** the UI can show peers, test reachability and revoke or remove them from the browser, while approval stays impossible there.
**Acceptance Criteria**:
- No approve RPC exists, and the set is exactly four.
  - *Given* the descriptor of `PeerService`, *When* the reflection test lists methods, *Then* it fails if any method named `Approve*`, `Pair*` or `Trust*` exists and requires the set to equal `{ListPeers, CheckPeer, RevokePeer, RemovePeer}` (Test Q20); `RevokePeer` sets `revoked`.
- Check and remove behave as ux S1 says.
  - *Given* a reachable peer, *When* `CheckPeer` runs, *Then* it returns `{reachable:true, latency_ms}` from one signed v2 `status` probe; *Given* an unreachable one it returns `reachable:false` with `last_seen` (Test Q21); *Given* `RemovePeer` on an `approved` peer it returns `FailedPrecondition` (only `pending` or `revoked` may be removed) and removing a pending or revoked row deletes the trust entry only (Test Q22). Both are fenced by `authfence` and audited; removing a pending peer is a nuisance for a token-holding agent, not a bypass (ADR-001 residual).
- Not part of the move leaf.
  - *Given* the package graph, *When* `go list -deps ./server/services/peerrpc` runs, *Then* it does not import `sessionmove`.
**Files**: `server/services/peerrpc/peer_service.go`, `server/services/peerrpc/peer_service_test.go`
##### Task 10.3a: Handler plus descriptor test (S)
##### Task 10.3b: `CheckPeer` and `RemovePeer` with their fences and tests (S)


#### Story 10.4: Terminal GET signs its query (read-side gap)
**As a** security reviewer, **I want** the existing terminal request to use v2 for peers that support it, **so that** `?session=` cannot be redirected.
**Acceptance Criteria**:
- Downgrade-tolerant.
  - *Given* a v2-capable peer, *When* the terminal request is sent, *Then* the signature covers `session=<id>`; an older peer still receives a v1 request and works.
- Read-only federation does not regress (pre-mortem finding 9).
  - *Given* a previous-release peer, *When* this story is complete, *Then* the v1-interop test of Story 15.6b (Y09 re-run) passes as a done criterion of this story.
**Files**: `server/services/federation/session_federation_terminal.go`, `session/hostclaim/federation.go` (no edit; new helper use), `server/services/federation/session_federation_terminal_v2_test.go`
##### Task 10.4a: Capability probe plus v2 sign for terminal (S)

### Epic 13: Workspace provisioning, enrolment and tunnel
**Goal**: A fresh workspace becomes a trusted peer with one command on each side.

#### Story 13.1: Tunnel dialer and `peer add --via`
**As an** owner, **I want** the peer channel to run through a command wrapper, **so that** a workspace without a directly reachable port works.
**Acceptance Criteria**:
- Tunnel address never gossiped and exempt from the loopback guard.
  - *Given* a saved remote `<workspace>` of kind `stdio` and `peer add --via <workspace>`, *When* the advertisement is sent over the tunnel, *Then* the registry stores `PeerAddress{Kind:tunnel,RemoteName:"<workspace>"}` locally, the gossiped address list omits it, and the SSRF guard is bypassed only for this kind.
- Registry back-compat.
  - *Given* a `host_registry.json` written by the new build with the local-only peer address annotation, *When* an older binary loads it, *Then* it ignores the unknown field and keeps working (test with a golden file from the old schema).
**Files**: `server/services/peerhttp/tunnel_dialer.go`, `server/services/remoteregistry/transport.go` (add optional `PeerConnDialer` capability; edit allowed only after Gate M), `cmd/commands/peer_add.go`, `server/services/peerhttp/tunnel_dialer_test.go`
##### Task 13.1a: `PeerConnDialer` port and tunnel dialer over `cmdtransport.StartProcessConn` (M)
##### Task 13.1b: `peer add --via` (S)

#### Story 13.2: Bridge variant selected by SP-4
**As an** owner, **I want** the selected tunnel mechanism implemented, **so that** TLS layers end-to-end over it.
**Acceptance Criteria**:
- `peer-bridge` default.
  - *Given* `<wrapper> ssh <workspace> -- stapler-squad peer-bridge` and TLS pin `3f9a...`, *When* a signed `GET /internal/session-federation/sessions` is sent, *Then* it returns `200` and killing the local side leaves no `peer-bridge` process on the workspace within 5 s.
**Files**: `cmd/commands/peer_bridge.go`, `cmd/commands/peer_bridge_test.go`, `server/services/peerhttp/bridge_conn.go`
##### Task 13.2a: `peer-bridge` subcommand (stdin/stdout copy to `127.0.0.1:<remote-port>`, exits on EOF) (S)
##### Task 13.2b: Direct-tcpip alternative adapter, built only if SP-4 shows it works and the owner prefers it (S)

#### Story 13.3: Bootstrap script
**As an** owner, **I want** one idempotent script, **so that** a fresh workspace is installed, started and offers a pairing code.
**Acceptance Criteria**:
- Verified binary, no secrets copied.
  - *Given* a fresh Linux workspace with `claude` installed, *When* `bootstrap-workspace-peer.sh --version v1.2.3` runs, *Then* it downloads the release binary, verifies its sha256 against the published checksum, installs to `~/.local/bin/stapler-squad`, **merges `"session_move": true` and `"peer_write_channel": true` into the workspace's `config.json` (config file only, atomic write, other keys preserved, never via an RPC) and restarts so the flags are read**, starts it with `--enable-federation --remote-port 8444`, runs `peer pair-offer`, prints the code and fingerprint, and does not read or copy `~/.claude/.credentials*` or git keys; a second run changes nothing (no rewrite and no restart when both flags are already `true`). Tests W14-W16.
- Pre-flight health checks it can do (pre-mortem finding 7).
  - *Given* a workspace whose clock is not synchronised (`timedatectl` reports `NTPSynchronized=no` or `chronyc tracking` offset above 5 s), *When* the script runs, *Then* it prints "clock is not synchronised; moves will fail with skew errors" and exits `2` after installing (Test W17); *Given* the installed `claude` CLI version and the length of the intended workspace worktree path, *Then* it prints both and warns when the path is longer than the CLI's known-safe class (Test W18); *Given* no supervisor, *Then* it installs a systemd user unit when available or prints the exact manual restart command, so a workspace restart does not silently lose the peer.
- Integrity versus provenance is stated honestly.
  - *Given* the release publishes only a checksum file from the same origin, *When* the script verifies the binary, *Then* it prints "checksum verified (download integrity only; provenance not verified)"; when the release also publishes a detached signature and the script carries the pinned public key, *Then* it verifies the signature and prints "signature verified".
- Reports missing prerequisites.
  - *Given* no authenticated `claude`, *When* it runs, *Then* it prints `claude is not signed in on this workspace; run claude login` and exits `2` after installing.
**Files**: `scripts/bootstrap-workspace-peer.sh`, `scripts/bootstrap-workspace-peer.bats` or `scripts/test/bootstrap_workspace_peer_test.sh`, `Makefile` (shellcheck target entry)
##### Task 13.3a: Script, shellcheck clean, dry-run flag, idempotency test with a fake `$HOME` (M)
##### Task 13.3b: Config merge of the two flags with restart, clock-sync check, CLI version and path-length report, supervision or printed manual command (S)

#### Story 13.4: Pairing over a tunnel end to end
**As an** owner, **I want** the whole onboarding verified, **so that** metric 5 is measured.
**Acceptance Criteria**:
- Flags are off by default, 404 until enabled, then two commands.
  - *Given* a fake workspace instance and an owner instance linked by a fake wrapper, both started with **default (off) flags**, *When* an approved-looking peer posts `/internal/session-move/prepare` or `/internal/peer-pair`, *Then* both return `404` (no oracle); *When* the workspace's bootstrap script has merged its two flags and restarted, and the owner has run the one-time `stapler-squad peer enable-moves` and restarted, *Then* the owner runs `peer pair --via <workspace>` and types the code `K9Q47WXM2ABCD5FGH6JKM3NPQ8` at the prompt (`--code-stdin` in the test; never argv), both sides list each other `approved` and `ssq` shows the peer reachable. The test counts exactly two onboarding commands (the bootstrap script, `peer pair`) plus the single documented one-time prerequisite `peer enable-moves`, and asserts no RPC or HTTP route sets either flag. Test W22.
**Files**: `server/services/sessionmove/e2e_pairing_test.go`, `docs/how-to/onboard-a-workspace-as-a-peer.md` (stub filled in 16.2)
##### Task 13.4a: Integration test with in-process instances and a fake `StartProcessConn` (S)
##### Task 13.4b: Flags-off-then-enabled 404 sequence, doc test that the how-to lists the one-time `enable-moves` step and the two commands (S)

#### Story 13.5: Owner-side enablement (`stapler-squad peer enable-moves`)
**As an** owner, **I want** a local command that turns on the two config-only flags in my instance's config file, **so that** onboarding does not depend on remembering to hand-edit `config.json` and no listener call can ever enable the write channel.
**Acceptance Criteria**:
- Local config edit, idempotent, other keys preserved.
  - *Given* a `config.json` with `session_move` and `peer_write_channel` absent or `false` and other keys present, *When* `stapler-squad peer enable-moves` runs, *Then* both become `true` (atomic write, mode preserved, other keys byte-preserved), it prints "Moves are on in the config file. Restart stapler-squad for this to take effect." and exits `0`; a second run reports "already enabled" and writes nothing. `--check` prints the current state of both flags and exits `0` when both are on, `1` otherwise. Tests W19, W21.
- Not remotely reachable.
  - *Given* the route table and every RPC descriptor, *When* a walk looks for any handler that can write either flag, *Then* none exists besides the local CLI (`UpdateFeatureFlag` still returns `PermissionDenied`, Story 11.1), and a token-holding agent probing the HTTP surfaces cannot enable moves (Test W20; the same stated residual as ADR-001: an agent with shell access can run the CLI, which is the config-file trust boundary).
**Files**: `cmd/commands/peer_enable_moves.go`, `cmd/commands/peer_enable_moves_test.go`
##### Task 13.5a: Command, atomic config merge, `--check` (S)
##### Task 13.5b: Route and descriptor walk test, how-to cross-link (XS)

#### Story 13.6: Signed capability report over `status` (pre-mortem P-7)
**As an** owner, **I want** the peer to report whether it can actually receive a move, **so that** a workspace that looks paired but has a flag off, a skewed clock or an older CLI is diagnosed before the first move.
**Acceptance Criteria**:
- Report carries the facts, signed.
  - *Given* a paired target, *When* the source calls the v2 `GET /internal/session-move/status` (no `move_id`), *Then* the response (verified by `X-Peer-Resp-Sig`) carries `CapabilityReport{flags:{session_move,peer_write_channel}, cli_version, resume_self_test, clock_offset_ms, backends, path_len_class}`; with `peer_write_channel` off the endpoint is `404` (the report is therefore also proof the flag is on). Test Q17.
- Feeds preflight and `peer status`.
  - *Given* a clock offset of 18 s, *When* `DryRunMove` runs, *Then* the `clock_offset` check is `warn`; at 27 s it is blocking (Test Q18); `stapler-squad peer status <host>` prints the same report for the operator.
**Files**: `server/services/sessionmove/handler_status.go` (extended), `server/services/sessionmove/capability_report.go`, `cmd/commands/peer_status.go`, `server/services/sessionmove/capability_report_test.go`
##### Task 13.6a: Report assembly (flags, CLI, self-test cache, backends, offset measured from the request timestamp) and `peer status` (S)

### Epic 14: Observability
#### Story 14.1: Metrics
**As an** operator, **I want** the bounded metric set, **so that** I can see moves and rejections.
**Acceptance Criteria**:
- Bounded labels.
  - *Given* 10 000 distinct bogus nonces, *When* rejections occur, *Then* the `reason` label set stays within the listed values (test enumerates label values, including the `pairing_transcript_mismatch`, `fingerprint_mismatch`, `direction` and `chunk_hash_mismatch` approval/verify reasons).
**Files**: `server/services/sessionmove/metrics.go`, `session/peertrust/metrics.go`, `session/hostclaim/metrics_v2.go`, `server/services/sessionmove/metrics_test.go`
##### Task 14.1a: Instruments in `sessionmove` (S)
##### Task 14.1b: Counters in `peertrust` and `hostclaim` via injected recorder interfaces (S)

#### Story 14.2: Logs and audit record hygiene
**As a** security reviewer, **I want** a test that logs contain no secrets, **so that** transcripts and signatures never leak.
**Acceptance Criteria**:
- Log scrub test.
  - *Given* a full move in a test with a capturing `slog` handler and a transcript containing `SECRET-TOKEN-xyz`, *When* the move finishes, *Then* no captured line contains `SECRET-TOKEN-xyz`, a signature header value, a nonce, or the grant bytes.
**Files**: `server/services/sessionmove/log_hygiene_test.go`, `server/services/sessionmove/audit.go`
##### Task 14.2a: Audit writer and log-scrub test (S)

#### Story 14.3: Stuck-move notification
**As an** owner, **I want** a persistent notification when a move exceeds its deadline, **so that** a stuck move is seen without paging.
**Acceptance Criteria**:
- Persistent, deep-linked.
  - *Given* a move in `ACTIVATING` for 120 s past its 60 s deadline, *When* the checker runs, *Then* one notification "Move of fix-login has not finished" with a link to the progress panel exists and does not auto-dismiss; a second run does not duplicate it.
**Files**: `server/services/sessionmove/stuck_notifier.go`, `server/services/sessionmove/stuck_notifier_test.go`
##### Task 14.3a: Checker using the notification service (S)

#### Story 14.4: Dashboard and reference
**As an** operator, **I want** a dashboard JSON, **so that** soak runs have visibility.
**Acceptance Criteria**:
- Valid dashboard.
  - *Given* the dashboard JSON, *When* the repo's dashboard lint (per the `observability-grafana-dashboards` skill) runs, *Then* it passes and every panel query names an existing metric from the list above.
**Files**: `docs/dashboards/ssq-session-move.json` (path per existing dashboards dir), `docs/reference/session-move-metrics.md`
##### Task 14.4a: Dashboard plus reference (S)

### Epic 12: Web UI
**Goal**: Plain-language operator surfaces; no "fence", "lease", "epoch" or "tombstone" in user text.

#### Story 12.1: Peers page and pending-peer dialog
**As an** owner, **I want** to see peers and their approval state and the command that approves one, **so that** I can onboard a workspace without the browser being able to approve and without the browser supplying the value that approves.
**Acceptance Criteria**:
- Peer states.
  - *Given* peers `ws-dev` (`approved`, seen 20 s ago), `ws-new` (`pending`), `ws-old` (`approved`, not seen for 40 min), `ws-x` (identity changed), `ws-gone` (revoked), *When* the page renders, *Then* rows read `Approved, reachable`, `Pending`, `Approved, unreachable`, `Identity changed`, `Revoked` with icon plus text, `ws-new` shows **Review**, and no button named "Approve" or "Replace identity" exists anywhere on the page or its dialogs.
- Pending dialog never supplies the confirming value.
  - *Given* `ws-new` with fingerprint `ab12 cd34 ...`, *When* **Review** opens, *Then* the dialog (role `dialog`, `aria-modal`, focus on Cancel, `data-testid="pending-peer-dialog"`) shows the grouped fingerprint labelled "Compare with the other host's console. Do not paste it from this page." with **no** Copy button for it, the sentence "Approving lets this host receive your sessions, including conversation transcripts and uncommitted code", and the command `stapler-squad peer approve host_01JEXAMPLETGT` (no `--fingerprint` argument) with **Copy command**, plus "You will be asked to type the fingerprint shown on the other host's console."; Escape closes it leaving the peer pending.
- Test and Remove actions are wired to RPCs.
  - *Given* `ws-dev`, *When* **Test** is pressed, *Then* `CheckPeer` runs and the row's polite status reads "Reachable, 12 ms" or "Did not respond. Last seen <time>"; *Given* `ws-new` (pending) or `ws-gone` (revoked), *When* **Remove** is confirmed, *Then* `RemovePeer` runs and the row disappears; `ws-dev` (approved) offers no **Remove**. Test UX37.
- Add a workspace states the enable prerequisite (cross-artifact review B2).
  - *Given* the expanded **Add a workspace** panel, *Then* it reads "Before the first move, run `stapler-squad peer enable-moves` once on this computer and restart (moves are off by default)." above the two commands (the bootstrap command, which also turns moves on in the workspace, and `stapler-squad peer pair <address>`), and states "This page cannot approve a peer or turn moves on." Test UX39.
- Identity-changed variant.
  - *Given* `ws-x`, *When* **Review** opens, *Then* old and new fingerprints are shown, only **Revoke** and **Cancel** are offered, and the re-approve command is shown as above.
**Files**: `web-app/src/app/settings/peers/page.tsx`, `web-app/src/components/settings/PendingPeerDialog.tsx`, `web-app/src/app/route-meta.ts`, `web-app/src/app/settings/peers/page.test.tsx`, `web-app/src/components/settings/PendingPeerDialog.test.tsx`
##### Task 12.1a: Page, list, states, Add-a-workspace instructions (pairing code entered at a prompt, not copied into a command), route-meta row, `+feature:` marker (M)
##### Task 12.1b: Pending dialog with `useDialogFocusTrap`, command copy only, `useAnnounce` (S)


#### Story 12.2: Move dialog with preflight
**As an** owner, **I want** a dry-run checklist before I can start, **so that** nothing fails after a destructive step.
**Acceptance Criteria**:
- Start disabled until blockers clear.
  - *Given* a session `fix-login` and preflight returning `claude_authenticated=fail` on `ws-dev`, *When* the dialog shows, *Then* **Start move** is disabled, `data-testid="preflight-item-claude_authenticated"` shows its fix text, an unapproved peer is listed disabled in `data-testid="move-host-picker"` with "Waiting for your approval. Approve it in Settings > Peers", and with no approved peer the dialog says "No approved hosts" with a link.
- Secret blocker needs an explicit per-move confirm (Story 6.4).
  - *Given* preflight returns blocking `secret_in_commit_set` naming `scratch-creds.txt`, *When* the dialog shows, *Then* `data-testid="preflight-item-secret_in_commit_set"` shows the file path only and "Starting would commit this file and publish it to <remote>", **Start move** stays disabled until the unchecked-by-default checkbox "Move anyway (I accept this file is published)" is checked, and the choice is sent as `allow_secrets_in_commit`. Test UX36.
- First move per repo says what is published (pre-mortem finding 10).
  - *Given* the first move from a repo, *Then* the dialog states "This publishes your branch tip to <remote> as a temporary reference. It is removed when the move finishes." (Q2 default).
- Ref-creation failure copy is true (ux E5).
  - *Given* `cannot_create_move_ref`, *Then* the blocker reads "<remote> does not let this computer create the temporary reference for the move. Allow it to create references under refs/ssq/moves/, then Re-run." and does not tell the owner to push the branch.
- Busy session.
  - *Given* a busy session with a pending approval, *Then* `data-testid="preflight-item-busy"` names it with **Interrupt and move** and there is no "wait until idle" option (a move needs an idle or interrupted session).
- Wording is true to the protocol.
  - *Given* the overflow menu, *When* it opens, *Then* the item reads "Move to another host..." with a host icon (not `MoveRight`), the dialog states "It stops here while it moves. You can cancel until step 6; cancelling resumes it here." and "Moves: conversation, branch, uncommitted changes. Does not move: the running turn, terminal scrollback, API keys", does **not** contain "Nothing changes here", and default focus is Cancel.
**Files**: `web-app/src/components/sessions/MoveToHostDialog.tsx`, `web-app/src/components/sessions/SessionActionsOverflow.tsx`, `web-app/src/components/sessions/MoveToHostDialog.test.tsx`, `web-app/src/lib/hooks/useMovePreflight.ts`
##### Task 12.2a: Dialog, picker (approved peers only), checklist (M)
##### Task 12.2b: Overflow entry and hook (S)


#### Story 12.3: Progress panel (7 steps)
**As an** owner, **I want** a seven-step phase list with accessible announcements and Cancel until the point of no return, **so that** I know what is happening and what is still reversible.
**Acceptance Criteria**:
- Phase list, not a percentage.
  - *Given* a move in `TRANSFERRING` at 18 of 42 MB, *When* polled, *Then* `data-testid="move-progress"` lists exactly 7 steps (`move-step-1` .. `move-step-7`: Checked, Saved work and paused here, Pushed branch, Sending conversation, Preparing `<peer>`, Switching over, Starting on `<peer>`), steps 1-3 `Done`, step 4 `Sending conversation (18 of 42 MB)` with `role="progressbar"`, steps 5-7 `Waiting`, and the polite region announces "Step 4 of 7: sending conversation" once per phase, never per tick.
- Steps 1-5 say the truth about this host.
  - *Given* any phase through step 5, *Then* the header reads "Paused here. Nothing is lost. Cancel resumes it." (never "Still running here") and Cancel resumes the session with "Resumed here" announced.
- Step 6 is the point of no return.
  - *Given* a move reaches `FENCED` (step 6), *When* rendered, *Then* Cancel is `aria-disabled` with "Switching over. This can no longer be cancelled." and a chip (`data-testid="move-chip"`) stays in the background-activity area and is never auto-dismissed; the text does not offer "move it back" (nothing has started on the peer yet).
- Retry exits are wired.
  - *Given* a pre-commit failure (ux E2, E5, E7), *When* **Retry** is pressed, *Then* the UI calls `StartMove{retry_of}` (Story 8.9) and the panel restarts at step 1 on the new `move_id`. Test UX38.
- Done copy is earned.
  - *Given* step 7 not yet confirmed by the peer, *Then* the page contains no "Safe to close this computer"; only after the target is confirmed active does it read "Running on <peer>. Safe to close this computer." with **Open on <peer>**.
**Files**: `web-app/src/components/sessions/MoveProgressPanel.tsx`, `web-app/src/lib/hooks/useMoveStatus.ts`, `web-app/src/components/sessions/MoveProgressPanel.test.tsx`
##### Task 12.3a: Panel, polling hook on `GetMoveStatus`, `useAnnounce`, chip, 7-step mapping from the persisted phase (M)


#### Story 12.4: Moved-to treatment and mirrored-card gating
**As an** owner, **I want** a moved session to read "Moved to <peer>" with an Open action, **so that** it is clearly not live here.
**Acceptance Criteria**:
- Moved badge and hidden revive actions.
  - *Given* an archived source with `moved_to_host=ws-dev`, *When* `SessionCard` and `SessionRow` render, *Then* both show an icon plus text "Moved to ws-dev", the primary action is "Open on ws-dev" (disabled with reason if the peer is stale), and Unarchive and Restart are not offered; **Move back here** is offered.
- Mirrored sessions gated.
  - *Given* a mirrored peer session (non-empty `hostId`), *When* `SessionActionsOverflow` renders, *Then* mutating actions (Archive, Restart, Delete, Pause) are hidden and a line explains "This session runs on <peer>".
**Test ids**: `moved-badge`, `mirrored-owner-note` ("This session runs on <peer>"); Archive, Restart, Delete and Pause on a held session show "Move in progress" (Story 8.12 refusals).
**Files**: `web-app/src/components/sessions/SessionCard.tsx`, `web-app/src/components/sessions/SessionRow.tsx`, `web-app/src/components/sessions/SessionActionsOverflow.tsx`, `web-app/src/components/sessions/MovedBadge.tsx`, `web-app/src/components/sessions/MovedBadge.test.tsx`
##### Task 12.4a: Badge, card and row, overflow gating (M)

#### Story 12.5: Banners and move details
**As an** owner, **I want** unmissable banners for fallback, unconfirmed and stuck moves, and an audit view with a cleanup action, **so that** a silent failure is impossible.
**Acceptance Criteria**:
- Fallback banner.
  - *Given* the target session with `TranscriptMode=summary_fallback` and reason `resume_not_found`, *When* the session detail renders, *Then* `getByRole('region', {name: 'Conversation note'})` reads "This session's conversation was not carried over. <peer> started from a summary of the previous conversation..." with **Show summary**, **Move back**, **Dismiss**, announced once via the polite region.
- Unconfirmed banner.
  - *Given* a `FENCED` move older than its deadline, *Then* `getByRole('region', {name: 'Move not confirmed'})` states "not running anywhere right now, and nothing is lost" and offers **Check now** (`GetMoveStatus{refresh_peer:true}`, Story 8.9), **Finish move** (`ResumeMove`), **Take it back here** (opens the Story 12.7 dialog); it is announced assertively once on first appearance. The `needs_attention` `SubState` (pane still alive after the fence) renders the same banner with the extra line "The session may still be running on this computer. Nothing was sent to <peer>." Test UX38.
- Move details with cleanup.
  - *Given* a `FINALIZED` move on the tombstoned source, *When* "Move details" renders, *Then* it lists peer, outcome, conversation (carried or summary and reason) and offers **Delete the copy on this computer** (Story 8.11) behind a plain confirm that names what is removed.
**Files**: `web-app/src/components/sessions/MoveBanners.tsx`, `web-app/src/components/sessions/MoveDetails.tsx`, `web-app/src/components/sessions/MoveBanners.test.tsx`
##### Task 12.5a: Fallback and unconfirmed banners, reuse `HandoffSummarySection` (S)
##### Task 12.5b: Move details audit view (S)
##### Task 12.5c: Delete-the-copy action and confirm (S)


#### Story 12.6: User-copy lint
**As a** maintainer, **I want** a test that bans design words in user copy, **so that** jargon never ships.
**Acceptance Criteria**:
- Banned words.
  - *Given* the move components' string literals, *When* the test greps, *Then* it fails on `fence`, `lease`, `epoch`, `tombstone`, `ownership`, `CAS`, `grant`, `attestation`, `quiesce` in any rendered string.
**Files**: `web-app/src/components/sessions/moveCopy.test.ts`
##### Task 12.6a: Copy lint test (XS)

#### Story 12.7: Take-it-back confirmation dialog
**As an** owner, **I want** a deliberate confirmation that states the dual-run risk before a forced takeover, **so that** I never create two live copies by impatience.
**Acceptance Criteria**:
- Risk dialog.
  - *Given* the unconfirmed banner and no proof the peer never started, *When* **Take it back here** is pressed, *Then* a dialog (role `dialog`, `aria-modal`, focus Cancel) states "ws-dev has not answered. If it did start the session, it will be running there and here at the same time until the two hosts reconnect. When they reconnect, one copy stops automatically. Work done in the other copy could be lost.", confirm calls `RollbackMove(force=true)`, and Cancel or Escape leaves the banner.
- Probe answers beat impatience.
  - *Given* the server-side probe of Story 8.8 finds the peer answering, *When* the user confirms, *Then* the dialog switches to "ws-dev answered. Use Finish move instead." and takes no action; *Given* the peer proved it never started (attestation), *Then* the warning is skipped and the button reads **Take it back**.
- Failure.
  - *Given* the call fails, *Then* `role="alert"` "Could not take it back. Nothing changed." with Retry and Cancel; success announces "Running here again".
**Files**: `web-app/src/components/sessions/TakeItBackDialog.tsx`, `web-app/src/components/sessions/TakeItBackDialog.test.tsx`
##### Task 12.7a: Dialog, probe-aware copy, focus and announcements (S)

#### Story 12.8: Flag-off state and in-flight card states
**As an** owner, **I want** readable behaviour when moves are off and clear card states while a move runs, **so that** nothing looks blank or ambiguous.
**Acceptance Criteria**:
- Flag off.
  - *Given* `session_move=false`, *When* any page renders, *Then* no "Move to another host..." item or move button renders, `/settings/peers` shows "Moves are turned off in this host's config" instead of a blank page, tombstones, "Moved to" badges, move details and the banner "A move to <peer> is paused because moves are turned off. The session is safe." still render, mirrored-card gating stays in force, and there is no in-UI control to turn the flag on.
- In-flight card states.
  - *Given* a source in steps 2-5, *Then* its card badge reads "Paused for move"; in steps 6-7 "Moving to ws-dev"; the destination shows "Moved from <source name>, <time>" linking to the source card.
**Files**: `web-app/src/lib/hooks/useSessionMoveEnabled.ts`, `web-app/src/components/sessions/MovedBadge.tsx`, `web-app/src/app/settings/peers/page.tsx`, `web-app/src/components/sessions/MoveFlagOffState.test.tsx`
##### Task 12.8a: Flag hook and flag-off surfaces (S)
##### Task 12.8b: Paused-for-move and Moving-to card states (S)


### Epic 15: Test harness and verification
**Goal**: Success metrics 2, 3 and 6 are proved by tests, not asserted.

#### Story 15.1: Failure-injection harness
**As a** reviewer, **I want** a kill at every state transition and after every persisted write, plus named tests for each review blocker, **so that** I1-I6 hold.
**Acceptance Criteria**:
- Matrix over every boundary.
  - *Given* two in-process instances `host_01JEXAMPLESRC` and `host_01JEXAMPLETGT` and a failpoint at each edge of the transition table and each persisted write (crash source, crash target, drop link), *When* every cell runs and both recoverers restart, *Then* in every cell exactly one of {active on source, fenced awaiting activation, active on target} holds, at most one live pane exists, and no session is lost.
- Partition at confirm.
  - *Given* the link drops after `Fence` and the target never receives `/activate`, *When* the operator runs `RollbackMove` without attestation, *Then* it refuses; with `--force-takeover` and a failed probe it succeeds at epoch 4 (the fence was written at epoch 3, so the takeover is fence epoch + 1, which is `e+2` for a session that was at epoch `e = 2` before the move, matching ADR-003 and Story 8.8), and on heal the target self-fences through the verified probe only.
- Blocker tests exist by name and fail when the guard is removed.
  - *Given* the harness, *When* the suite runs, *Then* these pass and each fails under its mutation: `TestActivateAbortRace_should_NeverSignAttestationWhileStarting` (B1), `TestSelfFence_should_NotAct_When_SnapshotUnsignedOrPeerUnapproved` (B2), `TestPairing_should_FailPairing_When_RelayTampersPinOrKey` and `TestApprove_should_RejectMismatchedFingerprint_When_KeyGroundToCollidingPrefix` (B3), `TestMoveHold_should_BlockHealthCheckerRevive_When_QuiescedPaneDead`, `TestFence_should_NotSendGrant_When_PaneStillAlive` and `TestPreFenceRecheck_should_Abort_When_TranscriptGrewAfterSnapshot` (B4), `TestCommitFence_should_NotAllowRevive_When_CrashedAfterTxBeforeInstanceArchive` (architecture blocker), and for the Phase 4 repair `TestPreflight_should_Block_When_UntrackedFileHoldsSecret` (P-1), `TestFence_should_NotSendGrant_When_PaneStillAliveOnEachBackend` (P-2), `TestBoot_should_ReenterMoveHold_When_PreFenceRowPersistedAndKilledDuringQuiescing` (N1), `TestSelfFence_should_NotAct_When_SignerHasNoMoveRelationshipToUUID` (N2) and `TestActivate_should_ReDrive_When_RowActivatingNoPaneAndFreshGrantSameMoveID` (N3).
**Files**: `server/services/sessionmove/internal/movetest/harness.go`, `server/services/sessionmove/internal/movetest/fakes.go`, `session/movestore/failpoint.go` (pure registry, Story 4.2), `server/services/sessionmove/failure_matrix_test.go`, `server/services/sessionmove/partition_test.go`, `server/services/sessionmove/blocker_regression_test.go`
##### Task 15.1a: Harness with fake clock, fake link, failpoint registry, fake automations (health checker, driver, reaper) so the matrix models them (M)
##### Task 15.1b: Kill-at-transition matrix and crash-after-every-write (M)
##### Task 15.1c: Partition, forced takeover, tie-break, ping-pong and three-host scenarios (M)
##### Task 15.1d: The named blocker regression tests with mutation checks (M)


#### Story 15.2: Security negative suite
**As a** security reviewer, **I want** every threat T-1..T-16 tested, **so that** metric 6 is measured.
**Acceptance Criteria**:
- Suite results.
  - *Given* an enrolled unapproved key, *When* it calls each of the 8 move endpoints, *Then* each returns `403` and nothing is written; *Given* a valid request replayed, a body flipped by one bit, a query `offset` changed, an audience for another host, a v1 signature, a bundle with title `"a\nb"`, *Then* each is rejected with the named reason.
- Authority negatives for the destructive paths.
  - *Given* an enrolled unapproved key and an unsigned snapshot claiming `owner_epoch=999`, *When* the epoch reconciler and `peer approve` paths are exercised, *Then* no `SelfFence` runs, and `peer approve` with a mismatched fingerprint (including a prefix-colliding key) leaves the peer `pending`.
**Files**: `server/services/sessionmove/security_negative_test.go`
##### Task 15.2a: Table-driven negative suite with mutation checks (M)

#### Story 15.3: In-process integration, ping-pong and three-host
**As a** developer, **I want** a full move over `httptest` TLS with the pin enforced, **so that** the happy path is proved before the e2e.
**Acceptance Criteria**:
- End to end.
  - *Given* two in-process instances with a transcript marker `ssq-marker-41` and a fake CLI, *When* the move runs, *Then* the target session has the same conversation UUID, the branch tip equals the source tip, the source is archived with `moved_to`, and the marker is present in the placed transcript.
- Ping-pong with real work (Story 8.13).
  - *Given* a completed move X to Y, then three commits and 5 new transcript lines on Y, *When* the owner moves it back, *Then* X revives its tombstone in place at epoch+1, fast-forwards its branch, replaces the stale worktree and transcript (`.orig` kept until `FINALIZED`), no duplicate row or title error occurs, and a replay of the first bundle is rejected as `stale_epoch`.
- Three hosts.
  - *Given* hosts X, Y, Z with approved pairs and moves X to Y, Y to Z, Z to X, *When* each completes, *Then* every activation uses `grant.epoch == ExpectedEpoch > recorded`, and exactly one live pane exists at every step.
**Files**: `server/services/sessionmove/integration_test.go`, `server/services/sessionmove/pingpong_test.go`, `server/services/sessionmove/three_host_test.go`
##### Task 15.3a: Happy-path integration (M)
##### Task 15.3b: Ping-pong with commits, cooldown (S)
##### Task 15.3c: Three-host chain (S)


#### Story 15.4: Playwright e2e
**As an** owner, **I want** the UI flows verified with two isolated servers, **so that** the surfaces work in a browser.
**Acceptance Criteria**:
- Happy path.
  - *Given* `E2E_WORKERS=2` and servers started by `global-setup.ts` with `session_move=true`, *When* the spec approves a peer via the test CLI hook, opens "Move to another host...", sees preflight green and starts, *Then* the progress panel reaches `Running on <peer>` and the source card shows "Moved to <peer>".
- Cancel and point of no return (UX-13, UX-14).
  - *Given* a move paused at step 3, *When* **Cancel move** is clicked, *Then* "Resumed here" shows and the card is active; *Given* a move at step 6, *Then* Cancel is `aria-disabled` with "Switching over. This can no longer be cancelled." and no "Safe to close this computer" text exists until step 7 is Done.
- Unconfirmed banner via the failure-injection hook (UX-27).
  - *Given* a move held at `FENCED` by the test hook, *Then* `getByRole('region', {name: 'Move not confirmed'})` shows three buttons and **Take it back here** opens the Story 12.7 dialog with focus on Cancel.
- Peers (UX-5, UX-18, UX-19, UX-21) and flag-off (UX-29).
  - *Given* a pending peer, *Then* the page has **Review** and no "Approve" button, the dialog has no fingerprint Copy button and its command has no `--fingerprint`; with `session_move=false` no move entry renders but badges and banners do.
- Accessibility (UX-34).
  - *Given* the Peers page, Move dialog and banners, *When* an axe scan runs, *Then* zero serious or critical violations; keyboard-only operation passes.
**Files**: `tests/e2e/session-move.spec.ts`, `tests/e2e/session-move-cancel.spec.ts`, `tests/e2e/session-move-unconfirmed.spec.ts`, `tests/e2e/session-move-peers.spec.ts`, `tests/e2e/session-move-a11y.spec.ts`, `tests/e2e/pages/MoveDialogPage.ts`, `tests/e2e/pages/PeersPage.ts`, `tests/e2e/helpers/two-server.ts`
##### Task 15.4a: Happy-path spec (header `// @feature session:move`; no `waitForTimeout`; ARIA/data-testid locators only) (M)
##### Task 15.4b: Cancel, point-of-no-return, unconfirmed, peers, flag-off and axe specs (M)


#### Story 15.5: Real workspace run and soak
**As an** owner, **I want** one real move and a soak, **so that** the flag can be considered for default-on.
**Acceptance Criteria**:
- Runbook executed.
  - *Given* a real workspace and the bootstrap script, *When* the owner runs the runbook (pair, dry-run, one real move of a scratch session, 20 ping-pong moves), *Then* the report lists per-move outcome, `TranscriptMode`, duration per phase, zero two-live-pane events, and for each move asserts the target's Claude conversation UUID equals the source's and that `claude --resume -p` on the target quotes the prior-context marker (metric 1, the SP-1 marker `ssq-marker-41`), not just that the transcript file exists.
**Files**: `project_plans/session-move-federation/implementation/real-run-runbook.md`
##### Task 15.5a: Runbook and report template (S) - wall-clock: owner device run and soak window

#### Story 15.6: Regression gate for read-only federation and existing session operations
**As an** owner, **I want** proof that nothing existing regressed, **so that** success metric 7 is measured, not assumed.
**Acceptance Criteria**:
- Existing suites unmodified.
  - *Given* the `server/services/federation`, pause, restart and archive test suites, *When* run on the final branch with no test file edited (a `git diff` guard lists any touched existing test), *Then* all pass.
- v1 interop.
  - *Given* a build of the previous release acting as a v1-only peer, *When* it gossips advertisements and fetches snapshots from the new build and vice versa, *Then* read-only federation works unchanged, the new build's snapshot (with the extra `owner_epoch` field and `tls_pin`) is accepted by the v1 peer, and a v1-signed request to any move path returns `426` (or `404` when the flag is off).
**Files**: `server/services/federation/v1_interop_test.go`, `tools/ci/regression-guard-session-move.sh` (lists touched existing tests)
##### Task 15.6a: Suite-gate and touched-test guard (S)
##### Task 15.6b: v1-peer interop test (S)


### Epic 16: Registration, docs and rules
#### Story 16.0: Phase A leaf registration (coordinated PR, append-only)
**As a** maintainer, **I want** the Phase A packages registered as soon as they exist, **so that** CI is green on their first push instead of after Gate M.
**Acceptance Criteria**:
- Phase A packages registered without touching the other branch's logic.
  - *Given* packages `session/domain/movespec`, `session/movebundle`, `session/movestore`, `session/peertrust`, `session/movegit`, `session/movetranscript`, *When* `make gazelle` creates each package's `BUILD.bazel` and the rows are appended to `.golangci.yml` (`isolate_*`), `tools/bzl/scoping/boundaries.txt`, the scoping budget file and the `go_sources` data lists (`go run ./tools/bzl/scandata -fix .`), *Then* `golangci-lint run --enable-only=depguard ./session/...`, `go run ./tools/bzl/scoping budget --base origin/main`, `make gazelle` (no diff) and `bazel build --nobuild //...` are clean.
- Rebase cost is stated and small.
  - *Given* `.golangci.yml` and the budget file are modified on `sdd/remote-command-transport`, *When* this PR or Gate M lands second, *Then* conflicts are confined to those shared list files, resolved by re-appending rows (rows are appended at the end of each list); the PR description names Q18's chosen mode (coordinated PR or stacked branch).
**Files**: `.golangci.yml`, `tools/bzl/scoping/boundaries.txt`, the scoping budget file named by `tools/bzl/scoping` (confirmed at edit time), `session/BUILD.bazel` (via scandata), per-package `BUILD.bazel`
##### Task 16.0a: Shared rows for the six Phase A packages, appended (S)
##### Task 16.0b: Per-package gazelle runs and the gates above (XS)

#### Story 16.1: Phase B leaf registration rows
**As a** maintainer, **I want** depguard, boundaries, budget, scandata and gazelle rows for each Phase B package, **so that** CI is green on the first push.
**Acceptance Criteria**:
- Gates clean.
  - *Given* new packages `server/services/peerhttp`, `server/services/authfence`, `server/services/sessionmove` (with `internal/movetest`), `server/services/peerrpc`, *When* `golangci-lint run --enable-only=depguard ./session/... ./server/...`, `go run ./tools/bzl/scoping budget --base origin/main`, `go run ./tools/bzl/scandata -fix .` then `make gazelle`, and `go test ./tools/ci/guardpaths` run, *Then* each prints no finding and `make gazelle` leaves no diff; `scoping budget --init` is read to decide Q14 (split of the target receiver).
- The other blocking `make ready` gates are named and run per story (pre-mortem finding 5).
  - *Given* the Phase B diff, *When* each Epic 8 and Epic 12 story is marked done, *Then* these gates have been run locally and are clean: `make ready-complexity-gate` (`dupl` on new Go code: the source and target halves, fakes and `movetest` are likely duplicates, fix by Extract Function, not suppression), `make ready-duplication-gate-web` (`jscpd` threshold 0.14%: Epic 12 adds many heavily mocked test files, so a measured rise is justified in the commit message the way the root `CLAUDE.md` describes), whole-package `golangci-lint run --enable-only=gocognit,gocyclo ./server/services/sessionmove/...` (the declaration-line blind spot of `--new-from-rev`), and revive `file-length-limit` (1000 lines, reported at the last line: a `sessionmove` leaf of this size must be split by file before it trips, Q14). Test L27.
**Files**: `.golangci.yml`, `tools/bzl/scoping/boundaries.txt`, the scoping budget file named by `tools/bzl/scoping` (confirmed at edit time), `server/services/BUILD.bazel` (via scandata), `tools/ci/guardpaths` rows if triggered
##### Task 16.1a: `peerhttp`, `authfence`, `peerrpc` rows and the `federation` and `remote` import changes (S)
##### Task 16.1b: `sessionmove` rows, budget, `internal/movetest` (S)
##### Task 16.1c: `scandata -fix`, `make gazelle`, `bazel build --nobuild //...` (XS)
##### Task 16.1d: Named duplication and complexity gates in each story's done list, local run recipe recorded in the story notes (XS)


#### Story 16.2: Docs (Diataxis)
**As an** owner, **I want** how-to, reference and explanation docs, **so that** the feature is operable.
**Acceptance Criteria**:
- Docs exist and are indexed.
  - *Given* `docs/`, *When* `make docs-coverage` runs, *Then* the `session-move` registry feature has `help` and `website` sidecars (or an `exempt` reason), and `CLAUDE.md`'s Reference Documents Index has rows for the five docs below.
**Files**: `docs/how-to/move-a-session-to-another-host.md`, `docs/how-to/onboard-a-workspace-as-a-peer.md`, `docs/reference/session-move-protocol.md`, `docs/explanation/session-move-safety-model.md`, `docs/how-to/recover-a-stuck-move.md`
##### Task 16.2a: Explanation and reference (guarantee R, state table, endpoints, flags, config, metrics) (M)
##### Task 16.2b: Two how-tos (onboard peer, move a session) (S)
##### Task 16.2c: Recovery how-to, registry docs sidecars, CLAUDE.md index rows (S)

#### Story 16.3: Rules and package-layout status
**As a** maintainer, **I want** the rules and layout docs updated, **so that** the next change inherits the ratchets.
**Acceptance Criteria**:
- Rule file lists the new file.
  - *Given* `.claude/rules/noarchivedrevival.md`, *When* read, *Then* it lists `server/services/sessionmove/{activate,recover,rollback,import,adapter_session}.go` and `session/instance/instance_move.go`, no longer lists `federation/session_federation_dial.go`, and the analyzer test covers each with a mutation check.
**Files**: `.claude/rules/noarchivedrevival.md`, `docs/explanation/package-layout.md` (status line), `CLAUDE.md` (package status paragraph), `project_plans/session-move-federation/research/architecture.md` (a one-line pointer that the plan's package layout, the `InjectHookConfig` caller count and the SelfFence rule supersede it)
##### Task 16.3a: Edits (XS)

---

## Effort estimate

Basis: bands and weights INFERRED; recalibrate after the first implementer run. Classes per `ESTIMATION.md`: XS 20k, S 55k, M 130k raw tokens (class midpoints). CU = `in + 1.25 cw + 0.1 cr + 5 out` with assumed output share 12% for implementation runs (input 30% fresh, 70% cache-read) giving about 0.93 CU per token; spikes assume 8% output (0.80 CU per token). Harness reports give only raw totals.

| Story | Tasks | Classes | Raw tokens (k) | Output share | CU (k) | Wall-clock blocker |
|---|---|---|---|---|---|---|
| 0.1 SP-1 resume | 2 | S,XS | 75 | 8% | 60 | Owner machine with authenticated claude CLI |
| 0.2 SP-2 go-git | 2 | M,XS | 150 | 8% | 120 | Scratch private repo (Tyler) |
| 0.3 SP-3 tls pin | 2 | S,XS | 75 | 8% | 60 | |
| 0.4 SP-4 tunnel | 2 | S,XS | 75 | 8% | 60 | Gate M, running workspace (Tyler) |
| 0.5 SP-5 retention | 2 | XS,XS | 40 | 8% | 32 | |
| 0.6 SP-6 automation | 2 | S,XS | 75 | 8% | 60 | |
| 0.7 SP-7 confirmations | 2 | S,XS | 75 | 8% | 60 | |
| 1.1 v2 payload | 4 | M,S,S,S | 295 | 12% | 274 | Security review |
| 1.2 response sig | 2 | S,S | 110 | 12% | 102 | |
| 1.3 policy | 1 | S | 55 | 12% | 51 | |
| 2.1 peertrust | 3 | M,XS,S | 205 | 12% | 191 | |
| 2.2 TLS pin field | 2 | S,XS | 75 | 12% | 70 | SP-3 |
| 2.3 pairing | 2 | M,S | 185 | 12% | 172 | |
| 2.4 peer CLI | 2 | M,S | 185 | 12% | 172 | |
| 2.5 peer add | 1 | S | 55 | 12% | 51 | |
| 3.1 movespec | 2 | M,S | 185 | 12% | 172 | |
| 3.2 projection | 2 | M,XS | 150 | 12% | 140 | |
| 3.3 movebundle | 3 | M,M,XS | 280 | 12% | 260 | Security review |
| 3.4 corpus | 1 | M | 130 | 12% | 121 | |
| 3.5 grant | 1 | S | 55 | 12% | 51 | |
| 4.1 schemas | 1 | S | 55 | 12% | 51 | |
| 4.2 movestore | 3 | M,S,S | 240 | 12% | 223 | Security review of CAS |
| 4.3 DTOs | 1 | S | 55 | 12% | 51 | |
| 4.4 ledger | 1 | S | 55 | 12% | 51 | |
| 4.5 retention hold | 2 | S,S | 110 | 12% | 102 | SP-5 |
| 6.1 git refs | 2 | M,S | 185 | 12% | 172 | SP-2 |
| 6.2 movegit | 3 | M,M,S | 315 | 12% | 293 | |
| 6.3 bundle fallback | 3 | M,M,XS | 280 | 12% | 260 | Q2 owner opt-in |
| 6.4 secret scan of commit set | 3 | S,S,XS | 130 | 12% | 121 | |
| 7.1 place | 2 | M,S | 185 | 12% | 172 | |
| 7.2 version/self-test | 2 | M,XS | 150 | 12% | 140 | Re-run per CLI upgrade |
| 7.3 cwd | 1 | M | 130 | 12% | 121 | SP-1 |
| 7.4 fallback | 1 | M | 130 | 12% | 121 | |
| 7.5 summary gate | 1 | S | 55 | 12% | 51 | |
| 5.1 WirePostStart | 3 | M,S,XS | 205 | 12% | 191 | Overlap check |
| 5.2 peerhttp | 4 | M,S,XS,S | 260 | 12% | 242 | Overlap check |
| 5.3 authfence | 2 | S,S | 110 | 12% | 102 | Gate M |
| 11.1 flags | 1 | S | 55 | 12% | 51 | Gate M |
| 11.2 wiring | 1 | M | 130 | 12% | 121 | Gate M |
| 8.1 skeleton | 2 | M,S | 185 | 12% | 172 | |
| 8.2 prepare | 2 | M,S | 185 | 12% | 172 | |
| 8.3 chunk/commit | 2 | M,S | 185 | 12% | 172 | |
| 8.4 quiesce | 2 | M,M | 260 | 12% | 242 | SP-6 |
| 8.5 drive loop | 1 | M | 130 | 12% | 121 | |
| 8.6 import | 2 | M,M | 260 | 12% | 242 | |
| 8.7 commit/activate | 3 | M,M,S | 315 | 12% | 293 | Security review |
| 8.8 recovery | 3 | M,M,M | 390 | 12% | 363 | Security review of FSM |
| 8.9 operator RPC | 2 | M,S | 185 | 12% | 172 | |
| 8.10 detective (probe) | 3 | S,S,M | 240 | 12% | 223 | Security review |
| 8.11 source cleanup | 2 | S,S | 110 | 12% | 102 |  |
| 8.12 move hold | 4 | M,S,S,S | 295 | 12% | 274 | SP-6 |
| 8.13 import over tombstone | 2 | M,S | 185 | 12% | 172 |  |
| 8.14 pre-fence recheck/release | 2 | M,S | 185 | 12% | 172 | Security review |
| 8.15 target ACTIVATING CAS | 3 | M,S,S | 240 | 12% | 223 | Security review of FSM |
| 8.16 PaneAlive backend-neutral | 2 | M,S | 185 | 12% | 172 | |
| 9.1 activation wiring | 1 | M | 130 | 12% | 121 | |
| 9.2 flags/backlog | 1 | M | 130 | 12% | 121 | Q4 |
| 9.3 PR/wake | 1 | S | 55 | 12% | 51 | |
| 9.4 eligibility | 1 | S | 55 | 12% | 51 | |
| 10.1 protos | 1 | M | 130 | 12% | 121 | |
| 10.2 registry/ssq | 2 | S,S | 110 | 12% | 102 | |
| 10.3 PeerService | 2 | S,S | 110 | 12% | 102 | |
| 10.4 terminal v2 | 1 | S | 55 | 12% | 51 | Gate M |
| 13.1 tunnel dialer | 2 | M,S | 185 | 12% | 172 | Gate M, SP-4 |
| 13.2 bridge | 2 | S,S | 110 | 12% | 102 | SP-4 |
| 13.3 bootstrap | 2 | M,S | 185 | 12% | 172 | |
| 13.4 pairing e2e | 2 | S,S | 110 | 12% | 102 | |
| 13.5 enable-moves CLI | 2 | S,XS | 75 | 12% | 70 | |
| 13.6 capability report | 1 | S | 55 | 12% | 51 | |
| 14.1 metrics | 2 | S,S | 110 | 12% | 102 | |
| 14.2 log hygiene | 1 | S | 55 | 12% | 51 | |
| 14.3 stuck notifier | 1 | S | 55 | 12% | 51 | |
| 14.4 dashboard | 1 | S | 55 | 12% | 51 | |
| 12.1 peers page | 2 | M,S | 185 | 12% | 172 | Q11 |
| 12.2 move dialog | 2 | M,S | 185 | 12% | 172 | |
| 12.3 progress | 1 | M | 130 | 12% | 121 | |
| 12.4 moved badge | 1 | M | 130 | 12% | 121 | |
| 12.5 banners | 3 | S,S,S | 165 | 12% | 153 |  |
| 12.6 copy lint | 1 | XS | 20 | 12% | 19 | |
| 12.7 take-it-back dialog | 1 | S | 55 | 12% | 51 |  |
| 12.8 flag-off/card states | 2 | S,S | 110 | 12% | 102 |  |
| 15.1 failure injection | 4 | M,M,M,M | 520 | 12% | 484 | CI queue |
| 15.2 security suite | 1 | M | 130 | 12% | 121 | |
| 15.3 integration | 3 | M,S,S | 240 | 12% | 223 |  |
| 15.4 e2e | 2 | M,M | 260 | 12% | 242 | CI queue |
| 15.5 real run/soak | 1 | S | 55 | 12% | 51 | Owner device run, soak window |
| 15.6 regression gate | 2 | S,S | 110 | 12% | 102 | CI queue |
| 16.0 Phase A registration | 2 | S,XS | 75 | 12% | 70 | Q18, coordination with the other branch |
| 16.1 Phase B registration rows | 4 | S,S,XS,XS | 150 | 12% | 140 | Gate M, CI queue |
| 16.2 docs | 3 | M,S,S | 240 | 15% | 223 | |
| 16.3 rules/layout | 1 | XS | 20 | 12% | 19 | |

**Sum** (recomputed by a script that parses the 91 story rows above after the Phase 4 gate repair): raw about 13,450k tokens; implementation CU about 12,432k. **Verification multiplier x1.5 to x2** (spec-compliance and code-quality review per story, `6-verify`, CI reruns, the security review rounds): about **18.6M to 24.9M CU**, central about 21.8M (x1.75). Size band: **XL (> 15M CU)**, matching `requirements.md`; recorded as a tracking figure, not a gate. Planning, validation and pre-mortem overhead for this project sits outside the table.

**Critical path in agent waves** (about 14 serial waves; stories in a wave fan out in parallel unless they share a file):
1. W0: spikes 0.1, 0.2, 0.3, 0.5, 0.6, 0.7 in parallel (0.4 waits for Gate M and a workspace).
2. W1: 1.1, 2.1, 3.1, 4.1, 6.1, 7.1 (disjoint packages); 5.1 and 5.2 join here if the overlap rule (Gate M section) shows no shared file; 16.0 follows the first Phase A leaf (Q18).
3. W2: 1.2, 2.2, 3.2, 3.3, 4.2, 6.2 (then 6.4), 7.2.
4. W3: 1.3, 2.3, 3.4, 3.5, 4.3, 4.4, 4.5, 7.3, 7.4, 7.5, 6.3 (only if Q2 = yes).
5. W4: 2.4, 2.5 (shared `cmd/commands` root registration serializes these two).
6. **Gate M** (wall-clock).
7. W5: 5.3 (and 5.1, 5.2 if not already done), 11.1, 10.1.
8. W6: 8.1, 11.2, 14.1.
9. W7: 8.12 and 8.16 first, then 8.2, 8.3, 8.4, 8.6 in parallel (disjoint files); 8.13 after 8.6.
10. W8: 8.5, 8.14, 8.15, 8.7.
11. W9: 8.8, 8.9, 9.1-9.4, 8.10, 8.11, 10.2-10.4, 13.1-13.3, 13.5, 13.6.
12. W10: 12.1-12.8 (can start at W7 once 10.1 lands), 14.2-14.4, 13.4 (after 13.5 and 13.6).
13. W11: 15.1, 15.2, 15.3, then 15.4 and 15.6.
14. W12: 16.1, 16.2, 16.3, then 15.5 (owner run).
Shared-file serialization rule: tasks that edit `.golangci.yml`, `boundaries.txt`, the scoping budget file, `session/BUILD.bazel` or `server/services/BUILD.bazel` run serially (only Stories 16.0 and 16.1 edit them; both append rows).

**Overrun checkpoint**: after each epic completes, compare actual CU to the table; if cumulative spend on completed stories is more than 25% above the table value (for example above 1.25 x 3,287k = 4,108k CU for Epic 8), pause and report the delta and its cause (wrong estimate vs a real surprise). Informational, not an invitation to cut.

**Wall-clock blockers (owners)**:
- Gate M: merge of `sdd/remote-command-transport` (the implementing agent and Tyler). Gates the stories named in the Gate M section's overlap rule and spike 0.4; everything else starts when its overlap check is empty.
- Owner decisions Q1-Q21 (Tyler; the plan's `## Unresolved Questions`, with the requirements OQ mapping in `requirements.md`); each has a default so none stops a start.
- Spike inputs: an authenticated `claude` CLI session for SP-1, a scratch private GitHub repo for SP-2 (Tyler).
- A running real workspace for SP-4 and for the final real move (Tyler's device/environment run), plus a soak window for repeated moves (Tyler).
- CI queue: each push restarts CI (make-only runs are slow per `leaf-packages.md`); batch fixes per epic.
- Independent security review of the v2 signer/verifier, the extractor and the FSM CAS before the flag is enabled outside tests (reviewer sign-off: Tyler).
- Re-run of the Claude CLI behaviour check (SP-1 fixture, lazy self-test) on each upgraded CLI version.

Do not read this section as a cut line: the full scope above is planned.

---

## Review resolution log

Source files: `implementation/adversarial-review.md` (B1-B4, C1-C13, minors M1-M8 in listed order) and `implementation/architecture-review.md` (blocker AB, concerns A1-A14 in listed order, nitpicks N1-N5 in listed order). "ADR-n" means `decisions/ADR-00n-*.md`; "UX" means `design/ux.md`.

**Blockers**
- B1 -> Stories 8.15 (target `ACTIVATING` CAS, activate/abort exclusion, boot adoption), 8.7 (activation checks), 8.8 (attestation only from the CAS winner), 15.1 (`TestActivateAbortRace_should_NeverSignAttestationWhileStarting`, failpoint `fp_activate_after_cas_before_start`); glossary `TargetPhase`; Pattern "Activate/abort exclusion"; ADR-003.
- B2 -> Story 8.10 (hint, verified `OwnerClaim` probe, negatives a-f), 8.8c (`SelfFence` only from the verified path), 15.2; glossary `SelfFence`, `OwnerClaim`; RA-11; ADR-003, ADR-002.
- B3 -> Stories 2.1 (no short code), 2.3 (130-bit code, transcript-bound MAC), 2.4 (typed 256-bit fingerprint, no `--fingerprint` flag, prefix-collision AC), 12.1 (UI supplies no value, no fingerprint Copy), 13.4, 15.1, 15.2; RA-6; ADR-001, ADR-007; UX S1/S2/S10/UX-19/UX-32.
- B4 -> Stories 8.4 (kill-confirmed quiesce), 8.12 (`MoveHold`, automation skip), 8.14 (`PreFenceRecheck`, release and confirm before grant), 0.6 (quiesced state in the SP-6 matrix), 15.1 (three named tests); glossary `MoveHold`, `PreFenceRecheck`; ADR-003.
- AB (architecture blocker) -> Stories 4.2 (ordered live CAS then one tx, `archived_at` via `instancestore` port, crash windows, `TestCommitFence_should_NotAllowRevive_When_CrashedAfterTxBeforeInstanceArchive`) and 8.7a; glossary `CommitPoint`; ADR-003 "Commit point".

**Adversarial concerns**
- C1 -> Story 2.3 (MAC binds both keys, pins, nonces; `TestPairing_should_FailPairing_When_RelayTampersPinOrKey`); ADR-001 item 4.
- C2 -> Stories 1.1 (`Peek`/`Commit`, per-host quota, test), 8.1 (order); ADR-002 items 2 and 4.
- C3 -> Stories 2.1 (direction matrix), 2.4 (`--direction`), 8.8 (three-host rule `grant.epoch > recorded`), 15.3c; glossary `PeerTrust`; Q16; ADR-001.
- C4 -> Stories 8.2 (`epoch_next` recorded as `ExpectedEpoch`), 8.7 (`epoch_mismatch`); glossary `ExpectedEpoch`; ADR-003, ADR-004.
- C5 -> (a) Story 8.8 (probe before force takeover) and 12.7; (b) Stories 8.15 (source-epoch re-check, no stored-grant start on boot) and Q9 (15 min TTL, re-signed by `ResumeMove`); (c) Story 8.15 (adopt a live pane); ADR-003.
- C6 -> Story 8.13 (return move over a tombstone), 6.2b (fast-forward of an ancestor tip), 7.1 (`Place(replace)`), 15.3b (commits on the second host).
- C7 -> Stories 8.7c and 16.3 (file set widened to `recover.go`, `rollback.go`, `import.go`, `adapter_session.go`, `instance_move.go`), 8.4 (abort-resume checks `IsArchived()`), 3.5 (zero token rejected); Tech Debt row.
- C8 -> Phase A header, Story 16.0, Gate M overlap rule, Q18, dependency diagram (5.1 and 5.2 overlap-gated), Effort waves.
- C9 -> Stories 8.6 and 9.1 (no pre-seed for an untrusted repo, `TestImport_should_NotPreseedTrust_When_RepoUntrusted`), 8.2 (`project_config_present` warning), Q17; ADR-006 item 2, ADR-001 residual.
- C10 -> Story 15.5 (same conversation UUID and prior-context marker per move) and Story 15.6 (regression gate and v1 interop for metric 7).
- C11 -> Story 8.11 (explicit delete of the source copy; `MoveRef` cleanup on every terminal path), 6.2c, 12.5c.
- C12 -> Story 8.12 (`MoveHold`, RPC refusals, UI text) and Task 8.9a.
- C13 -> RA-11, Story 6.3 (conditional on Q2), Stories 10.4, 8.10, 12.4 named in RA-11.

**Adversarial minors**
- M1 (PeerTLSTransport location) -> Story 5.2 (moves with `deep_link_resolver.go`).
- M2 (code entropy, argv) -> Story 2.3 and 2.4 (130-bit code, prompt/stdin), 13.4; ADR-001, ADR-007.
- M3 (stage chunk before append) -> Story 8.3 AC.
- M4 (self-test cost) -> Story 7.2 (lazy, cached per CLI version); ADR-006.
- M5 (checksum provenance) -> Story 13.3 AC; ADR-007.
- M6 (scrollback kind) -> glossary `MemberKind`; ADR-004.
- M7 (`RevokePeer` token-fenced) -> ADR-001 residual.
- M8 (Q13 citations) -> Story 0.7 item 8.

**Architecture concerns**
- A1 (ActivationToken placement) -> Story 3.5, glossary `ActivationToken`, Pattern "Activation fence" (honest scope), ADR-003.
- A2 (`peerhttp` re-key) -> Story 5.2 (Task 5.2d, `guardpaths` in the gate).
- A3 (`InjectHookConfig` callers) -> Story 5.1 AC and Task 5.1c.
- A4 (`noarchivedrevival` set) -> Story 8.7c, 16.3, Tech Debt row.
- A5 (two-stage verify) -> Stories 1.1 and 8.1, ADR-002.
- A6 (no hub column via `InstanceData`) -> Story 7.4 Files, Migration Plan.
- A7 (`PeerService` split) -> Story 10.3 (`peerrpc`), Q14, Tech Debt row.
- A8 (`movetest` placement) -> Story 15.1 Files (`internal/movetest`, failpoint registry in `movestore`), Story 16.1.
- A9 (flags sequencing) -> Stories 2.1c, 2.3b, 2.4b (`FlagReader` port), 11.1, 11.2, dependency diagram.
- A10 (Phase A done criterion) -> Phase A header, Story 16.0.
- A11 (ping-pong import over tombstone) -> Story 8.13, 8.2a.
- A12 (`PeerSnapshotSource` port) -> Stories 8.10 and 8.1a, glossary.
- A13 (retention hold port, hub budget) -> Story 4.5.
- A14 (Tech debt label for `Instance`) -> Tech Debt Disposition row for `session/instance`.
- Note: the architecture review's text says 13 concerns; its list contains 14 bullets, all 14 are mapped above.

**Architecture nitpicks**
- N1 (architecture doc layout sync) -> Story 16.3 Files pointer note.
- N2 (partial unique index) -> Story 4.1 (store check inside the tx).
- N3 (registry back-compat) -> Story 13.1 AC.
- N4 (ADR status wording) -> ADR-003 Status line records that the commit-point wording was amended by the review repair; all ADRs stay Proposed until their spikes.
- N5 (404 vs 403 ordering) -> Story 11.2 AC and `docs/reference/session-move-protocol.md`.

**UX plan deltas (11)**
- 1 (wording) -> Story 12.2. 2 and 3 (7 steps, point-of-no-return text) -> Story 12.3. 4 ("Paused here") -> Story 12.3. 5 (no approve/replace buttons) -> Story 12.1. 6 (no wait-until-idle) -> Story 12.2. 7 (take-it-back story) -> Story 12.7. 8 (flag-off and card states) -> Story 12.8. 9 (extra e2e specs) -> Story 15.4. 10 (test ids) -> Stories 12.1-12.5. 11 (open decisions) -> Q15 and Q1-Q4 references.

**Not fully resolvable without the owner**: Q14 (leaf split timing), Q15 (tombstone listing), Q16 (default both directions), Q17 (never pre-seed trust), Q18 (Phase A landing mode). Each has a recommended default and no story is blocked by waiting for an answer.

## Phase 4 gate repair (second pass), per-finding map

Source files: `implementation/cross-artifact-consistency.md` (B1-B2, C1-C10, N1-N4; its `## Resolution` section lists the edit locations), `implementation/pre-mortem.md` (findings 1-10, patches P-1 to P-8), `implementation/adversarial-review.md` `## Re-review 1` (N1-N3) and `implementation/architecture-review.md` `## Re-review 1` (four concerns).

**Cross-artifact consistency**
- B1 -> `requirements.md` rewritten with RA-1 to RA-14 applied and marked "(amended in Phase 3, see plan RA-n; owner may override)"; the RA table heading and plan Status line say so; requirements `## Open Questions` carries the OQ-to-Q table.
- B2 -> Stories 13.3 (script writes the two flags, restarts, idempotent), 13.5 (`peer enable-moves`), 13.4 (flags off, `404`, then enabled, test W22), 13.6; RA-6 and RA-10 text; ux S1 and S11; Risk Control flags bullet.
- C1 -> RA-12; requirements Scope 2. C2 -> RA-13; Story 6.2 (`cannot_create_move_ref`); ux E5. C3 -> Stories 8.9 (the eight-RPC list, `retry_of`, `refresh_peer`), 10.1, 10.3 (`CheckPeer`, `RemovePeer`), 10.2 (`move-cleanup`), 12.1, 12.3, 12.5. C4 -> glossary `SubState`, Stories 8.14, 8.15, 8.5, 10.2, ux S8 and S10. C5 -> RA-14, Q19, Q20, Q21. C6 -> requirements mapping table, Q6 and RA-9 text, ADR-001 and ADR-006 citations, `Q1-Q21`. C7 -> Story 15.1 (epoch 4). C8 -> glossary `MoveSettings`, Migration Plan, Story 11.1 and Test Q27, Story 0.7 item 2, ADR-005. C9 -> glossary `ActivationGrant`, ADR-002 item 4a, ADR-003. C10 -> ADR-001 item 3 display rule, glossary `Fingerprint`, Stories 2.4 and 2.5, Test P34-P36.
- N1 -> ux section 4 (resolved markers). N2 -> Story 8.2 `branch_in_use`, ux E12. N3 -> Story 8.4a/8.5a (publish at the start of `TRANSFERRING`). N4 -> ADR-002 item 2.

**Pre-mortem**
- P1 failure 1 (P-1 secret scan) -> Story 6.4, Stories 8.4 (re-scan), 8.9 (override), 12.2 (checkbox), glossary `SecretScanner`, Tests G19-G23, F94-F95, L26, UX36. P1 failure 2 (P-2 backend-neutral liveness) -> Story 8.16, Stories 8.2, 8.4, 8.7b, 8.14, glossary `PaneAlive`, Tests F96-F102.
- Failure 3 (P-3) -> Story 8.8 orphan sweeper. Failure 4 (P-4) -> Story 8.12 and Task 8.12d. Failure 5 (P-5) -> Story 16.1 AC and Task 16.1d. Failure 6 (P-6) -> Q18, Gate M overlap rule, Test L28. Failure 7 (P-7) -> Stories 13.3, 13.5, 13.6. Failure 8 (P-8) -> Story 7.2. Failure 9 -> Stories 2.2 and 10.4 (v1 interop as done criterion, Test Y09). Failure 10 -> Story 12.2 copy.

**Adversarial re-review 1**: N1 -> Story 8.12 and glossary `MoveHold`. N2 -> Story 8.10 case (g), glossary `MoveRelationship`, ADR-001 residual. N3 -> Story 8.15 (re-drive, `release-activating`).

**Architecture re-review 1**: `ArchiveSessionTx` direction -> Story 4.2 Files and Task 4.2c (exported `instancestore` function wired into `movestore.Ports` in `initStores()`). Boot-load site -> Story 4.2 (`applyMoveStateAtBoot` in `server/dependencies_sessionmove_boot.go`, called from `server/dependencies_instances.go` before automations). Single tx -> Story 4.2 first AC. `SessionPort.Fence` not persisting `archived_at` -> Story 4.2 AC and Test D22.
