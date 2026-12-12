# Requirements: session-move-federation

**Date**: 2026-12-10
**Type**: feature addition (new write path on a read-only federation; cross-cutting)
**Complexity**: 4 - high-stakes / cross-cutting (new signed write channel on an open-enrolment peer network, session ownership fence, credential/transcript transfer, crash-safety)

Owner goal (verbatim): "we can spin up new dev workspaces, and connect them to our stapler-squad federation and have it move sessions between them easily so that I can continue work and persist/continue sessions remotely".

The Phase 1 interview was waived by the owner. Requirements are derived from the goal and `research/current-state.md`. Every assumption is labelled A-n below and every owner decision is in Open Questions (none block planning).

**Phase 3 amendments applied (2026-12-10).** The plan (`implementation/plan.md`, "Requirements amendments") found that several sentences here cannot all hold (two-generals at the confirm step, quiesce stopping the pane before confirm). The coordinator authorised applying RA-1 to RA-14 directly because the owner interview was waived. Each amended line is marked `(amended in Phase 3, see plan RA-n; owner may override)`; the original wording is kept in the plan's amendments table so the owner can revert any one. The owner goal above is unchanged.

## Problem Statement

The owner works in short-lived dev workspaces (reached today only through a `work ssh`-style wrapper) and on a laptop that sleeps. A stapler-squad session (Claude conversation, git branch, uncommitted work) is bound to one host: its instance record, tmux pane, worktree and Claude transcript all live there. Federation shows other hosts' sessions read-only and cannot start, move or continue one. So when the owner spins up a fresh workspace, wants a long-running agent to keep working after the laptop closes, or wants to retire a workspace, the only options are to abandon the session or to rebuild the context by hand. The owner needs to enrol a new workspace as a federation peer and move a session to it (or back) in one action, and keep working in the same conversation.

## Baseline

- Federation is read-only: sessions are mirrored with host-qualified IDs, terminal is a snapshot stream, no handler creates, restarts or sends input (`research/current-state.md` section 1).
- The only cross-host session path is "remote session" (instance record stays on the origin host, tmux/git run on the workspace over SSH). It needs the origin host online; the workspace is not an independent peer.
- Pause commits dirty work, kills tmux, removes the worktree, keeps the branch, does not push. Restart of a paused session clears the Claude UUID (new path breaks `--resume`).
- Provisioning a workspace as a peer is manual: install/start stapler-squad there, reach its `--remote-port`, seed an address. There is no seed list; the seed mechanism is `peer pair` / `peer add` (answered by research, see RA-9).
- Enrolment is open to anyone who can reach the remote port (same-LAN threat model); signed requests cover method+path+timestamp only, not body or query.

## Users / Consumers

- The owner (single operator): UI (session list action, move dialog), CLI (`ssq`), and an MCP tool for agents-on-behalf-of-owner is OUT (A-6).
- Source and target stapler-squad instances (peer-to-peer over the federation channel).
- Existing consumers of session state that must stay correct across a move: backlog (`item_session` links), PR tracking, approvals/hook receivers, notification, autonomous driver, health checker, wake triggers.

## Success Metrics

1. **Move works end to end.** From the UI or `ssq`, moving an idle session from host X to an enrolled peer Y results in the session running on Y in the same Claude conversation (same conversation UUID, prior context present: verified by a resumed `claude -p`-style check or the first turn referencing earlier context) and in the same branch with all committed and uncommitted work. Baseline: not possible.
2. **Never two live copies.** In every tested failure and retry interleaving there is at most one host with the session active (no running tmux pane for it on both), with one stated exception: an operator-chosen forced takeover while the target is unreachable can produce two live panes if the target did in fact start; on heal the lower epoch self-fences, and the UI states the risk before the operator confirms. Baseline: nothing prevents it once an import exists. *(amended in Phase 3, see plan RA-2; owner may override)*
3. **Crash-safe (recoverability guarantee R).** At every instant a session is in exactly one of three states: (a) active on the source, or paused by an unfinished move with its record, branch, worktree and transcript intact and resumable by one automatic or operator action (pre-commit); (b) fenced and awaiting activation: neither host runs it, the source is archived, tombstoned and held, the target holds an inert import, resolved by one operator action (`ResumeMove` or `RollbackMove`); (c) active on the target with the source archived and tombstoned. Never lost; never two live panes except a forced takeover (metric 2). A move interrupted mid-way is resumable or rollback-able by one operator action. *(amended in Phase 3, see plan RA-1; owner may override. The original "still running on X (move not yet confirmed) or running on Y" cannot hold literally: the pane is quiesced and the source is archived before the target confirms, see ADR-003.)*
4. **Graceful degradation.** If the transcript cannot be carried or `--resume` misses, the move completes with the handoff-summary restart and says so visibly (not a silent fresh conversation). Baseline: silent fresh conversation on stale UUID.
5. **Workspace onboarding.** Enrolling a new dev workspace as a peer is a documented, scripted procedure that ends with the workspace listed as a trusted peer and reachable; measured as steps run by the owner: one command on the workspace (the bootstrap script, which installs, enables the two config-only flags in the workspace config, starts, runs `pair-offer` and prints a single-use code and the full fingerprint) plus one command on the owner's machine (`peer pair`, code entered at a prompt, never argv). A one-time prerequisite outside those two commands: `stapler-squad peer enable-moves` on the owner's own instance (a local config edit plus restart), because `session_move` and `peer_write_channel` are config-only and default off. The browser cannot approve a peer. Baseline: undocumented, manual. *(amended in Phase 3, see plan RA-6; owner may override)*
6. **Security.** A peer that is not explicitly trusted by the owner cannot send a move bundle, cannot cause a session start, and cannot read a transcript. A replayed or body-tampered move request is rejected. Measured by tests (see validation).
7. **No regression** of read-only federation, existing pause/restart/archive, and `noarchivedrevival` guards.

## Size

XL (> 15M CU) - INFERRED: new signed write protocol, bundle format, move state machine with fence/rollback, workspace enrolment/provisioning, UI+RPC+CLI, fallback restart, backlog/approval re-registration, extensive failure-injection tests, security review. Full scope is the default; not a gate. Bands INFERRED; recalibrate after the first implementer run. The plan's Effort section carries the current figure.

**Wall-clock blockers** (owner unless stated):
- Owner decisions listed in Open Questions (trust model for peer approval; branch transport; which fields move); each has a default in the plan and none stops a start.
- Dependency branch: `remote-command-transport` (Path A accepted, kinds stdio/command/sshconfig) is being implemented by another agent on branch `sdd/remote-command-transport`; provisioning stories that reuse it wait for its merge (Gate M).
- Real workspace runs: owner runs one real move to a real dev workspace (device/environment run) and a soak of repeated moves; CI soak for failure-injection tests.
- Claude CLI behaviour check on each upgraded CLI version (transcript format is not a public contract).

## Constraints

- Public repo: no company hostnames or workspace names in code, docs or fixtures; placeholders only.
- The move must be driven by explicit user intent. Federation stays read-only for all non-move traffic; `noarchivedrevival` stays in force (the target-side start is a new annotated user-intent path with its own guard; a source archived by a move is never revived by automation).
- Signed channel must cover the body (hash) and the query, with replay protection stronger than a timestamp skew window for state-changing calls.
- Reuse the remote-command-transport ADR-002 caller fence ("token or session, stated limits") for operator-initiated actions; peer-to-peer calls use the peer trust gate defined by this project's ADR.
- No irreversible step before the commit point. Before it the source pane is stopped (quiesce) but its record, branch, worktree and transcript are retained; at the commit point the source is archived and held from retention, never deleted by the move. *(amended in Phase 3, see plan RA-3; owner may override. Replaces "Source must remain intact until target confirms; no destructive step before confirm": quiesce stops the pane and the commit point is the source's own durable write, not the target's ack, see ADR-003.)*
- Must work with Claude Code conversations first; other programs (Aider, pi, others) fall back to restart-with-summary or are refused (A-4).
- Use `session/` and `server/services/` leaf-package rules (`.claude/rules/leaf-packages.md`): new code goes in new leaf packages, depguard/Bazel rows included.

## Non-functional Requirements

- **Performance SLO**: move of an idle session with a typical transcript (up to ~50 MB INFERRED) over a LAN or tunnel completes in a bounded, observable time; per-phase timeouts, progress reported to the UI. No numeric p99 target (not specified by owner); bundle size cap and resume of an interrupted transfer are required.
- **Scalability**: one operator, a handful of peers (<10), one move at a time per session, a few concurrent moves overall.
- **Security classification**: confidential. Transcripts contain source code, secrets pasted into prompts, and tool output. Bundle in transit must be confidential and integrity-protected; at rest on the target it inherits the transcript file mode (0600). A move must not publish a secret to a git remote (secret scan of the commit set, plan Story 6.4), and the retained source copy can be deleted by an explicit operator action (plan Story 8.11, RA-14).
- **Data residency**: no special requirements; moves go only to peers the owner explicitly trusts.

## Scope

### In Scope
1. **Peer provisioning and enrolment**: a documented, scripted way to bring a fresh dev workspace up as a federation peer (install/start stapler-squad, enable the config-only flags, enrol, seed address) and an explicit operator approval step before a peer may receive a move; trust model stated in an ADR. Operator surfaces for the peer list (list, reachability check, revoke, remove) but never approval from the browser. *(amended in Phase 3, see plan RA-6; owner may override)*
2. **Move bundle**: pure export/import of session record + branch ref + transcript + handoff summary, with integrity (hash, version), size cap and secret-handling rules. Terminal scrollback is **not** carried and has no bundle member kind. *(amended in Phase 3, see plan RA-12; owner may override. Replaces "scrollback optional": ADR-004 item 1.)*
3. **Move protocol**: signed, body-covering, replay-protected peer POST channel; a move state machine (prepare, transfer, import, start, confirm, fence, finalize) with idempotent steps and persisted state on both sides.
4. **Ownership fence**: the fence is written on the source at the commit point **before** any activation message; the source is then archived with a "moved to host Y" tombstone, and the target import stays archived with `import_pending` until a verified `ActivationGrant` arrives; target-side and source-side refusal of dual activation; rollback path. *(amended in Phase 3, see plan RA-4; owner may override. Replaces "source archived with a tombstone is the fence".)*
5. **Branch transport**: scan the exact commit set for secrets (block on a hit unless the operator overrides per move), commit dirty work, publish the branch tip to a **dedicated create-only ref `refs/ssq/moves/<move_id>` on the shared remote** (never the session branch name, never forced), fetch and recreate the worktree on the target; behaviour when the ref cannot be created. *(amended in Phase 3, see plan RA-13; owner may override. Replaces "push branch to a remote ... origin is the branch transport", ADR-005.)*
6. **Transcript carry**: place transcript under `ClaudeProjectDirName(targetWorktreePath)`; verify with `--resume`; fallback to handoff-summary restart (context-compression ADR-001).
7. **Target-side re-registration**: approvals, `mcp_server_url`, hook receivers, tmux/process backend, PR tracking, backlog link handling.
8. **Operator surfaces**: RPC (`StartMove`, `DryRunMove`, `GetMoveStatus` with a peer-refresh flag, `ListMoves`, `CancelMove`, `RollbackMove`, `ResumeMove`, `DeleteMovedSourceCopy`; a retry is a new `StartMove` on the same session; peer list, check, revoke, remove), UI action and dialog with progress and clear failure/fallback messaging, `ssq` CLI.
9. Observability (metrics, logs, a move audit record, a dashboard), feature flag, rollback, an explicit operator cleanup of the retained source copy after a finished move, tests including failure injection. *(cleanup and dashboard recorded under RA-14; owner may override)*

### Out of Scope
- Live process migration (CRIU, moving a running tmux pane, preserving scrollback live or an in-flight agent turn). The agent must be idle or is interrupted first (A-3).
- Automatic or load-based moves, move-on-laptop-sleep triggers (explicit operator action only; may be a later follow-up).
- Provisioning cloud infrastructure or creating the dev workspace itself (`work`/Coder/etc.); we only enrol a workspace that already exists and can run a binary.
- Moving sessions between different owners/people; multi-tenant trust.
- Syncing Claude credentials, API keys or other secrets to the target (target must already be authenticated; we detect and report, A-5).
- Replicating the backlog database or all history across hosts; moving a backlog item itself.
- Changing read-only federation semantics for any other operation (create/send-input from a peer stays out), with three small additive exceptions accepted in Phase 3: the terminal GET signs its query with v2 for v2-capable peers (v1 peers unchanged), the federation snapshot gains an `owner_epoch` hint that never triggers a destructive action by itself, and mirrored cards hide Archive/Restart/Delete/Pause. The git-bundle fallback is built only after plan Q2 is answered yes. *(amended in Phase 3, see plan RA-11; owner may override)*
- Non-Claude program transcripts beyond the fallback (A-4).
- Internet-facing/public federation; trust model is same-network or private tunnel plus explicit peer approval.

## Rabbit Holes

- Transcript portability: Claude's JSONL format and `--resume` project-dir keying are not a public contract. Coordinator VERIFIED copying into a differently named project directory works for one CLI version; need a version-pinned check and a startup self-test, and handling of transcripts that embed absolute paths.
- Pushing unpushed branches: no origin write access from the target, protected branches, huge repos, submodules, LFS, uncommitted ignored files (`.env`, build outputs) that the worktree needs, and secrets in untracked non-ignored files that quiesce would commit.
- Exactly-once with a partitioned network: a two-generals problem at the confirm step. Needs a lease/epoch with a deterministic tie-break, not "hope".
- Worktree/path differences: absolute paths baked into transcripts, hooks, tool outputs; the repo checkout path on the target (clone location, existing clone, cloned_repo_path).
- Pending approvals, in-flight tool calls, AskUserQuestion state at move time.
- Backlog items live only in the source DB; `item_session` links dangle on the target.
- Source host offline: moving *from* an unreachable host is impossible by design, but "pull" semantics may be wanted (A-7).
- Signing scheme upgrade: adding body-hash signing must not break the deployed read-only federation (versioned signing payload).
- Process backends: the repo has tmux, tymux and native backends; pane-liveness must be backend-neutral or two live panes can survive a fence.

## Alternatives Considered

(From `research/current-state.md` section 5.)
- **A. Checkpoint, push, copy transcript, restart on target; source archived as fence.** Recommended; reuses pause, `PushBranch`, `InstanceData`, `--resume` recovery. Built as a pure bundle first.
- **B. Live re-homing as a remote session** over SSH remotes. Needs X online; target is not an independent peer. Rejected as the primary path; remains the existing "run remotely" feature.
- **C. Federation-brokered export/import with lease.** Cleanest end state; largest build. Adopted as the transport/fence layer of A (not a separate architecture).
- **D. Summary-only handoff** (never move the transcript). Kept as the fallback path.

## Feasibility Risks

1. Claude CLI behaviour change breaks transcript carry (mitigation: self-test, fallback).
2. Target cannot fetch the branch (credentials), making a move impossible without a published ref; must fail early in prepare, before anything destructive.
3. Open enrolment plus a new write channel widens the attack surface; peer approval gate is a prerequisite, not a follow-up.
4. Dependency on `remote-command-transport` merging for workspace reachability (federation port may not be directly reachable through `work ssh`-style tunnels; transport for the peer channel through a command wrapper is an open design question).
5. `session`/`server/services` hub complexity; the work must land as new leaves.

## Observability Requirements

- Metrics: `session_move_total{outcome,phase}`, `session_move_duration_seconds{phase}`, `session_move_bundle_bytes`, `session_move_fallback_total{reason}`, `session_move_fence_conflict_total`, peer-approval and signature-rejection counters (`reason` label bounded). *(extended in Phase 3, see plan RA-8: `peer_approval_denied_total{reason}`, `peer_signature_rejected_total{reason}`, `session_move_orphan_total`, `session_move_step_duration_seconds{step}`; owner may override)*
- Logs: one structured line per state-machine transition with `move_id`, `session_uuid` (not title), peer host id, phase, error class. Never log transcript content, tokens or signatures.
- Persistent audit record per move on both hosts (visible in UI), including the final outcome and fallback reason.
- Alert condition: a move stuck in a non-terminal phase beyond its timeout (surfaced as a notification to the owner, not a page).

## Risk Control

- Feature flag `session_move` (config-file only, default off), plus `peer_write_channel` guarding the signed POST endpoints; neither flippable through the unauthenticated listener (mirrors ADR-002 item 7). Both are read from config at startup and appear in no mutable RPC. Because they default off, enabling them is part of onboarding: the workspace bootstrap script writes them into the workspace's `config.json`, and the owner runs `stapler-squad peer enable-moves` once on the owner's instance (a local command that edits `config.json` and tells the owner to restart). While off, every move endpoint answers `404` (no oracle). *(amended in Phase 3, see plan RA-10 and RA-6; owner may override)*
- Staged rollout: enable on the owner's source and one peer first; dry-run mode (`prepare` only: checks reachability, ref creation, transcript presence, target auth, secret scan; no state change on either side).
- Rollback: before the commit point, abort resumes the source automatically and aborts the target import on a best-effort basis. After the commit point, `RollbackMove` needs a `NeverStartedAttestation` signed by the target (rollback at the next epoch) or an explicit forced takeover (epoch e+2) that first probes the target and refuses if it answers; turning the flag off leaves existing tombstoned sessions readable. *(amended in Phase 3, see plan RA-5; owner may override. Replaces "restores the source (unarchive via an explicit user-intent path) and deletes the target import".)*
- Standard revert via PR; no schema change is irreversible (additive tables/columns only).

## Assumptions (derived, owner may override)

- A-1: Move means "stop on X, continue on Y"; the session ends up active on Y and archived (tombstoned, not deleted) on X.
- A-2: Both hosts are the owner's, each run by the owner's identity; peers are mutually approved by the owner.
- A-3: A move starts from an idle (or user-interrupted) session; running turns are not migrated. A move stops the running pane (quiesce); the conversation and branch continue on the target. *(amended in Phase 3, see plan RA-7; owner may override)*
- A-4: Claude Code is the primary program; others use the handoff-summary restart or are refused with a clear message.
- A-5: The target already has Claude authenticated and `git` credentials for the repo; we detect and report, we do not copy secrets.
- A-6: Operator-initiated only (UI/CLI); no agent-callable move tool in v1.
- A-7: Move is a source-initiated push in v1; target-initiated pull ("bring that session here") is a follow-up unless research shows it falls out for free.
- A-8: The branch transport is a dedicated create-only ref on the shared remote (`origin`), never the session branch; a direct host-to-host git bundle is a fallback only if the owner wants it (plan Q2). *(amended in Phase 3, see plan RA-13; owner may override)*
- A-9: The federation port of a workspace is reachable by the source either directly or through a tunnel the owner sets up (`peer-bridge` through the command wrapper, gated by spike SP-4).

## Open Questions

Requirements OQ numbers and plan `Q` numbers (plan `## Unresolved Questions`) are two schemes. Everywhere else in the project, cite "requirements OQ n" or "plan Qn" explicitly. Mapping:

| Requirements OQ | Subject | Plan Q / resolution |
|---|---|---|
| OQ1 | Peer trust model (fingerprint approval vs shared secret; scope of closing open enrolment) | plan Q1 (gate scope, default move capability only) and Q16 (trust directions); decided in ADR-001 |
| OQ2 | Branch transport: push to `origin` vs host-to-host bundle | plan Q2 (default dedicated ref on origin; bundle fallback opt-in, default off); ADR-005 |
| OQ3 | Target-initiated pull / offline source | plan Q3 (default no, A-7) |
| OQ4 | Backlog links: leave item and deep-link vs copy | plan Q4 (default leave and deep-link) |
| OQ5 | Uncommitted ignored files (`.env`) | plan Q5 (default carry nothing, list names) |
| OQ6 | Seed address; peer channel through a `work ssh`-style tunnel | seed half **answered by research** (no seed list exists; `peer pair` / `peer add`, RA-9); tunnel half **open** as plan Q6, gated by spike SP-4; ADR-007 |
| OQ7 | Pending approvals, `mcp_server_url`, MCP credential on the target | **answered by research** (`research/architecture.md` sections 1-2; the target mints its own MCP credential and hooks via `WirePostStart`, RA-9); no plan Q |
| OQ8 | `ClaudeProjectDirName` / embedded-cwd tolerance across CLI versions | **open until spike SP-1** (plan Story 0.1; no plan Q; partly VERIFIED for one CLI version); ADR-006 |
| OQ9 | `HandoffSummary` as the fallback: always or only on resume failure | **answered by research** (generated on the source always, best effort, before the fence, RA-9); ADR-006 |

Plan-originated questions with no requirements counterpart: Q7 (TLS pin vs sealed box), Q8 (title collision), Q9 (defaults), Q10 (quiesce method), Q11 (Peers page placement), Q12 (non-Claude program), Q13 (external citations), Q14 (leaf split), Q15 (tombstone placement), Q17 (workspace trust), Q18 (Phase A landing), Q19 (source-copy cleanup command), Q20 (dashboard), Q21 (direct-tcpip adapter).

1. (OQ1, Owner) Peer trust model: explicit per-peer approval with fingerprint confirmation (recommended) vs approving by shared secret at enrol time? Is open enrolment to be closed for move-capable peers only, or globally?
2. (OQ2, Owner) Branch transport: is publishing the session branch tip to `origin` as a temporary ref acceptable for private/unfinished work, or is a host-to-host git bundle required for sessions whose branch must never reach origin?
3. (OQ3, Owner) Must a move also work target-initiated ("pull to here") and from an offline source, or is source-initiated enough for v1?
4. (OQ4, Owner) Backlog links: leave the item on the source and store a deep link, or copy the item (with claim handoff) to the target?
5. (OQ5, Owner) Uncommitted ignored files (e.g. `.env`): carry nothing, carry an explicit allow-list, or refuse the move?
6. (OQ6, Research, **seed answered, tunnel open as plan Q6**) How does a fresh workspace get a seed address, and can the peer channel run through a `work ssh`-style tunnel (remote-command-transport kinds) instead of a direct port?
7. (OQ7, Research, **answered by research X = `research/architecture.md` sections 1-2**) Where are pending approvals and `mcp_server_url` re-registered on a restart; does Y need to mint a new MCP credential?
8. (OQ8, Research, **open until SP-1**) Does `ClaudeProjectDirName` and the JSONL-embedded cwd tolerate the target path, across the CLI versions in use? (Partly VERIFIED for one version.)
9. (OQ9, Research, **answered by research X = `research/architecture.md` section 2.3**) Reuse of `HandoffSummary` as the fallback: is a summary generated on X before move always, or only on resume failure?
