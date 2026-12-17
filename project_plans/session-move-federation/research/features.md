# Features research: session move across federated instances

Date: 2026-12-10. Builds on `research/current-state.md` (cited as CS). Read-only survey; nothing executed.
Labels: VERIFIED = I opened the cited line(s) (code says it, not run). INFERRED = reasoned from them. UNKNOWN = not found. EXTERNAL = from memory of public tools, not fetched this run (treat as INFERRED).

## 1. Similar features

### 1.1 In this codebase

| Feature | What it does | Reuse for a move | Cite |
|---|---|---|---|
| Pause | Fails closed if dirty state unknown, commits dirty work, kills tmux, removes worktree, keeps branch, no push | Checkpoint step. Does not cover ignored/untracked-but-ignored files | `session/instance/instance.go:1491-1551`, `ErrDirtyStateUnknown` `session/instance/types.go:24-26` (VERIFIED) |
| Archive / Unarchive | `ArchiveWithStop` sets `ArchivedAt` + Stopped, saves, kills processes/shells, publishes `SessionArchivedEvent`. Unarchive is `SetArchivedAt(nil)` + save, no revive, no title check | Source fence is nearly free; unarchive is an existing undo primitive | `server/services/session_service_events.go:535-559`, `session_service_lifecycle.go:695-713`, `archived_session_reaper.go:30-42` (VERIFIED) |
| Hibernate | Local checkpoint dir + scrollback file, resume relaunches | Scrollback-copy precedent only | `session/instance/instance_hibernate.go:24,109` (CS section 3) |
| Fork from checkpoint | Copies first N JSONL lines of the Claude transcript to a new `<newUUID>.jsonl` in the *same* project dir, forks scrollback, builds a new unstarted Instance with `ResumeId` | Closest in-repo precedent for "write a transcript copy and seed `ResumeId`"; it drops malformed lines (`json.Valid`) and caps a line at 4 MiB, a corruption/size precedent | `session/claudeproc/history_fork.go:10-60`, `session/instance/instance_checkpoint.go:164-260` (VERIFIED) |
| Import adoption | `CheckPathNotAlreadyManaged` (exact, subdir and parent collisions) under `commitMu`; `ErrCorrelationDrifted` re-verifies state at commit time | Pattern for target-side "path/uuid already held" guard and for re-checking at commit | `session/importer/import_collision.go:26`, `import_commit.go:17-60` (VERIFIED) |
| Workspace DB merge | Merges another instance's `sessions.db`, skips rows whose title exists, reports "imported N, skipped M" | Precedent for title-collision policy on import (skip + report) and for user-visible counts | `server/services/workspacedb/database_service.go:241` (VERIFIED) |
| Remote sessions (SSH) | Session record stays on origin, tmux/git on workspace | The "run remotely, X must stay online" alternative, not a move | CS section 3.5 |
| Backlog attach/reassign | `AttachSessionToItem` validates item status (idea/ready/in_progress only), epic rule, takes the epic-child start lock | Backlog link rules the target would have to satisfy if links were recreated; shows links are validated, not free-form | `server/services/backlogsvc/backlog_service_sync.go:38-80` (VERIFIED) |
| Session retention sweeper | Deletes archived sessions after a retention window, with PR/item holds | A tombstone (archived source) will be deleted on a timer unless exempt or held | `server/services/sessionretention/session_retention_sweeper.go:29-50` (VERIFIED) |
| Trust pre-seed | Writes `projects[absDir].hasTrustDialogAccepted` into `~/.claude.json` before launching claude | Target worktree path needs the same pre-seed or the resumed session blocks on a trust dialog | `session/launch/trust.go:18-40` (VERIFIED) |
| Hook-receiver MCP URL | `resolveMCPServerURL` is evaluated at launch, and `mcp_server_url` is stored per row | A start on the target re-resolves it, so no credential copying is implied (INFERRED; Open Question 7 partly answered) | `session/launch/claude.go:29-31`, `session/instancestore/update.go:205` (VERIFIED for the call, INFERRED for the conclusion) |
| Approval persistence | Pending approvals persist to `pending_approvals.json`, and on load are marked orphaned | Orphaning is the existing behaviour for "approval whose process vanished"; a move can reuse it on the source | `server/services/approvalkit/approval_store.go:63-110,233-238` (VERIFIED) |
| Autonomous/health skip | Health checker skips archived sessions before any start | An archived source stays inert under automation | `session/autonomous/health.go:256-266` (VERIFIED) |

No `MovedTo`/home-host/tombstone field exists on Session (grep over `session/domain`, `session/instance`, retention: only PR tombstones in `domain/pr_*`, `session_pr_tombstone` schema) (VERIFIED by grep; the PR tombstone is about detached PRs, unrelated). A "moved to host Y" tombstone is new schema.

Hard constraints found in the schema: `title` is `Unique().NotEmpty()` (`session/ent/schema/session.go:20-22`), `uuid` has only a non-unique index (`:237-250`), `ErrTitleConflict`/`ErrDuplicateTitle` exist (`session/storage.go:522`, `session/instance/types.go:20`) (VERIFIED). So a target holding the same title is a hard DB failure, and a duplicate uuid is NOT prevented by the database; the move protocol must enforce uuid uniqueness itself.

### 1.2 Industry (EXTERNAL, from memory, not fetched)

| System | Relevant lesson |
|---|---|
| Claude Code `--resume` / web "teleport" | Resuming on another machine works from a conversation id plus a matching checkout; teleport requires a clean tree, the same repo and fetches/checks out the session branch. Lesson: precondition checks (clean tree, repo match, branch fetchable) belong in a dry-run before anything moves. Version-specific, verify before citing in an ADR. |
| tmux-resurrect / continuum | Restores layout and a configured set of programs, never process state. Lesson: restore = relaunch with saved args; the in-flight turn is lost. Matches A-3. |
| mosh | Roaming by session-state sync, not process migration; the server process stays put. Lesson: ours is the opposite (the server moves), so the fence is the hard part, not the transport. |
| Coder / Codespaces / dev-container handoff | Workspace state lives in the workspace; git is the transfer medium; stop/start preserves disk. Lesson: unpushed work is the dominant loss risk; the platforms warn before delete when there are unpushed commits. Our dry-run should warn the same way. |
| VS Code Remote / Tunnels | One UI, host-side state, reconnect-on-resume. Lesson: "connect, don't copy" is B in CS; rejected as primary because X must stay up. |
| git worktree handoff | `git bundle` / push+fetch of a branch; worktrees are local metadata, not transferable. Lesson: transfer the branch ref and commits, recreate the worktree; never copy `.git/worktrees`. |
| Docker/CRIU live migration | Checkpoint process memory; needs identical kernel/fs. Out of scope (requirements.md). Lesson only: two-phase commit (checkpoint, restore, then release source) with the source kept until target confirms. |
| Syncthing-style peer approval | Device ID is a cert fingerprint, a new device is "unrecognized" until the owner accepts it on one side and the other side confirms. Lesson: matches Open Question 1 (fingerprint confirmation); also shows approving a device is a separate step from sharing a folder (here: approving a peer vs approving a move). |

## 2. Edge cases and required behaviour

Columns: required behaviour (my proposal, for the plan), and where the existing code already handles it (or GAP).

| # | Edge case | Required behaviour | Existing handling (cite) |
|---|---|---|---|
| 1 | Agent mid-turn | Refuse by default in prepare ("session is busy"); offer "interrupt then move". Decide idleness from the status bucket, not scrollback. Never migrate a turn | Buckets `safe_idle/idle/needs_input/active` exist (`session/domain/autonomous_stop.go:124-129`, VERIFIED). No move-idleness gate: GAP |
| 2 | Pending approvals | Block move while an approval is pending, or auto-deny with a visible reason; never carry them. On source, leave as orphaned | Orphan-on-load logic (`approvalkit/approval_store.go:99-110,233-238`). Resolution at archive time: GAP |
| 3 | Pending AskUserQuestion | Block, or surface "answer first"; question store is in memory/hook-mirrored on source | `questionkit/pending_question_store.go` exists; behaviour on archive not traced: UNKNOWN |
| 4 | Dirty tracked files | Commit before transfer (pause semantics), fail closed if dirty state unknown | `pauseLocked` `instance.go:1512-1534`, `ErrDirtyStateUnknown` (VERIFIED) |
| 5 | Untracked (not ignored) files | Included by commit-all; verify the commit helper adds untracked | `CommitChanges` behaviour not traced: UNKNOWN |
| 6 | Ignored files (`.env`, build output) | Per Open Question 5: default carry nothing, list them in dry-run ("N ignored files will not move"), optional allow-list | Pause drops the worktree and loses ignored files silently (`instance.go:1546-1551`, INFERRED from removal after commit): GAP |
| 7 | Branch unpushable (no write access, no origin) | Fail in prepare, before any destructive step, with the reason; offer git-bundle fallback only if owner chooses it | `PushBranch` 60 s timeout, error wrapped (`worktree_git.go:596-603`); no preflight "can push" check: GAP |
| 8 | Protected branch | Session branches are `claudesquad/...`-style, not default; if the branch IS the default/protected branch, refuse or push to a new move-ref | No protected-branch detection in `session/git` (grep: none): GAP |
| 9 | Branch already exists on target | Same sha: reuse; different sha: refuse (never force-reset a local branch), name both shas | Not handled: GAP. Fork precedent for naming conflicts: none |
| 10 | Target holds same title | Hard DB error today; policy: refuse in prepare with the conflicting session named, or rename with a suffix and record it (owner choice) | `Unique()` title; `ErrTitleConflict`; workspace merge skips (`database_service.go:241`) |
| 11 | Target holds same uuid | Same uuid + `moved_from` this move id: idempotent retry (resume import). Same uuid, different move: refuse, treat as epoch conflict. DB does not enforce | uuid index non-unique (`session.go:237-250`): GAP, protocol must enforce |
| 12 | Target holds same path / worktree collision | Refuse in prepare; subdir and parent collisions too | `CheckPathNotAlreadyManaged` (`importer/import_collision.go:26`, tests `import_collision_test.go:87-153`) |
| 13 | Target has no clone of the repo | Prepare reports it; either clone (needs credentials, Open Q) or refuse. Do not guess the path | `cloned_repo_path` exists (CS gap 4); clone-on-demand path not traced: UNKNOWN |
| 14 | Claude not authenticated on target | Detect in prepare (a cheap `claude` probe), report; never copy credentials (A-5) | No auth probe found (grep for login/credentials: only `~/.claude.json` trust code): GAP |
| 15 | Workspace trust dialog on target path | Pre-seed trust for the new worktree path before start | `session/launch/trust.go:18-40` (VERIFIED) |
| 16 | Transcript missing | Complete with handoff-summary restart, banner says "conversation not carried" | Stale `--resume` clears UUID and starts fresh silently (`instance_claude.go:20-50`, CS); the "visible" part is GAP (metric 4) |
| 17 | Transcript huge | Size cap in prepare, streamed chunked transfer with hash, resume of partial transfer; over cap falls to summary | Fork reader allows 4 MiB lines (`history_fork.go:41-42`); no transfer cap: GAP |
| 18 | Transcript corrupt / partial lines | Validate per line (as fork does), count dropped lines, show in audit record; whole-file hash for transit integrity | `json.Valid` skip in `history_fork.go:55-60` (VERIFIED) |
| 19 | Transcript embeds source absolute paths | Copy under `ClaudeProjectDirName(targetPath)` (non-alnum -> `-`); remaining embedded cwd tolerance UNKNOWN | `history_detector.go:143-154` (VERIFIED); embedded-cwd behaviour is Open Q 8 |
| 20 | Partial transfer | Receiver stages into a temp dir, verifies hash, then renames atomically; state persisted so retry resumes by offset | Atomic tmp+rename pattern in fork writer (`history_fork.go:34-40` comment) (VERIFIED) |
| 21 | Partition at confirm (two generals) | Source stays the owner until it observes a signed `confirm` from target; target does not start until it holds the epoch grant; ambiguous state resolved by a deterministic rule (higher epoch wins, equal epoch: lower host id) and surfaced to the owner, never auto-both-active | Only `Disputed` flag on claims (`hostclaim/claim_index.go:52-55,283-306`); no lease: GAP (central design item) |
| 22 | Double-click / retry | `move_id` idempotency key; second request returns the in-flight move; steps idempotent; per-session in-flight lock | `commitMu` precedent for serialising check-then-create (`import_commit.go:17-25`); no move lock: GAP |
| 23 | Source offline | Source-initiated move impossible by design (A-7); UI shows "source unreachable, host_stale" and no Move action. Pull is a follow-up | `HostStale` flag exists on mirrored sessions (`federation/session_federation.go:44,145-149,221`; proto `host_stale`) (VERIFIED) |
| 24 | Target offline / goes offline mid-move | Prepare fails fast; mid-move, source keeps ownership until confirm, move marked `stuck` with owner notification | Per-peer 3 s timeout for polling (`session_federation.go:21-26`); no move timeout: GAP |
| 25 | Ping-pong (X to Y to X) | Target of move 2 is the source of move 1: its archived tombstone has the same uuid. Allowed: import must revive the tombstoned row via explicit user-intent unarchive with a bumped epoch, not create a duplicate (title unique would fail). Epoch monotonic prevents a stale first bundle replay | Unarchive exists (`session_service_lifecycle.go:695`) but no epoch: GAP |
| 26 | Loop / A-B-A rapid | Per-session cool-down and "move chain" shown in audit; replayed bundle with lower epoch rejected | GAP |
| 27 | Hidden session | Move allowed but hidden flag preserved; no notification noise | `Hidden` on InstanceData (`domain/instance_data.go:201-202`) |
| 28 | One-shot session | Refuse (terminal, exits on completion); revival risk documented | `OneShot` (`instance_data.go:198-199`), `docs/explanation/oneshot-session-respawn-loop.md` |
| 29 | Autonomous-driver session | Stop the driver on source first (archive does), do not auto-start on target; target requires explicit enable | `healthCheckSkipReason` skips archived (`health.go:256-266`); target-side driver enrol: GAP |
| 30 | Workflow-owned session | Refuse in v1 or carry `workflow_id` only as an opaque string; workflow engine run state lives on source | `WorkflowID` (`instance_data.go:226-228`); engine location is host-local: INFERRED |
| 31 | Session with a PR | Carry `github_pr_*` URLs; PR polling state is rebuilt on target; source keeps nothing live | CS section 2 (`session_pr`, `pull_request_state`); rebuild-on-import behaviour not traced: UNKNOWN |
| 32 | Multiple PRs / PR tombstones | Carry the `session_pr` set and the `session_pr_tombstone` rows (owner=session_uuid) so a detached PR is not re-attached on target discovery | Tombstone schema keyed by `session_uuid` (`ent/schema/session_pr_tombstone.go:20-45`) (VERIFIED); export of these rows: GAP |
| 33 | Linked backlog item | Item stays on source; moved session carries `item_id` as a deep link; item shows "session moved to Y". Alternative copy-with-claim is Open Q 4 | `item_session` edge (`backlog_item.go:257`); links validated by status (`backlog_service_sync.go:38-80`); `DeepLinkResolver` exists (CS section 1) |
| 34 | Retention deletes the tombstone | Tombstoned sources must be exempt from or hold the retention sweep long enough (or a configured moved-tombstone TTL) | Sweeper deletes by archive age, with PR/item holds (`session_retention_sweeper.go:29-50`): GAP, must add a hold |
| 35 | Tags / category / rule-tag provenance | Carry as data; re-run of tagging rules on target must not duplicate | CS section 2 |
| 36 | Wake triggers / scheduled | Carry or drop with explicit report; triggers firing on archived source must no-op | `WakeTriggerType` set (`domain/wake_trigger.go:13-23`); archive interplay: UNKNOWN |
| 37 | Replay of a valid signed bundle | Signature covers body hash + query + move_id + epoch + nonce; target rejects seen nonce | Today signature is method+path+timestamp only (CS section 1, `federation.go:62-100`): GAP |
| 38 | Unapproved peer sends a bundle | 403, counter increments, nothing written | Enrolment is open (`federation.go:78-80`): GAP (peer approval gate is a prerequisite) |
| 39 | Source crash after confirm, before archive | On restart, a persisted move record with state `confirmed` forces archive+tombstone before any session start | Boot start loop is guarded by `IsArchived` (`server/dependencies_instances.go`, in `noarchivedrevival` scope); the move-record gate: GAP |
| 40 | Target crash after import, before start | Persisted state `imported`; restart resumes or rolls back by owner action; target start only via user-intent path | New annotated start path required (CS gap 1) |
| 41 | Non-Claude program (Aider, pi) | Refuse with a message, or summary-restart (A-4) | `Program` field; no capability flag: GAP |

## 3. Unstated owner needs

| Need | Why it matters | Proposed feature | Existing hook |
|---|---|---|---|
| See move status from either host | Owner may watch from the target UI; source may be a closing laptop | A `move` record replicated to both hosts, shown as a progress row; `GetMoveStatus` RPC callable on either side; `ssq move status` | Mirror via `FederatedSessions` poll (10 s) could carry a `move_state` field (`session_federation.go:21-26`) |
| Undo / rollback | A wrong target or a failed resume must be one action | `Rollback` before finalize = unarchive source (explicit user intent) + delete target import; after finalize = a normal reverse move (ping-pong must be safe, row 25) | `UnarchiveSession` (`session_service_lifecycle.go:695`) |
| Clear "moved to host Y" tombstone with deep link | Archived source otherwise looks like a plain archived session and is deleted by retention | `moved_to_host`, `moved_to_session`, `moved_at`, `move_id` on the archived row; list shows a badge and a link to Y's UI; retention hold (row 34) | `DeepLinkResolver` to resolve a host's address (CS section 1); `HostStale` for the offline-target case |
| Completion notification | Moves can take minutes over a tunnel | Notify on completed, fell-back-to-summary, failed, and stuck; includes the fallback reason | Notification service and delivery gate (`docs/reference/notification-delivery-gate.md`); stuck-move alert is in requirements Observability |
| Naming of workspaces | Federation shows `host_<ULID>`; the owner thinks "my dev workspace" | Display name per peer set at approval time (and on the peer), shown in the move dialog and tombstone; no real hostnames in public fixtures | `displayNameFor(peer)` already exists (`session_federation.go:145-147`) (VERIFIED) |
| Pre-flight "will this work" | Avoid discovering "no push access" after pausing | Dry-run `prepare` listing blockers (rows 1-3, 6-9, 13-14) and warnings (ignored files, transcript size, program) | Requirements Risk Control dry-run |
| Fallback visibility | Silent fresh conversation is the baseline bug | Result banner: "conversation carried" vs "summary restart: reason"; audit record keeps it | Metric 4 in requirements |
| Which workspace is the default target | One new dev workspace per task | Remember last target; "move here" from the target's UI is the A-7 pull follow-up | None |
| Cleanup of the old workspace | Retiring a workspace means no sessions left | List of sessions still owned by a host; a "move all" is a later follow-up, not v1 | None |

## 4. Gaps summary for the plan

1. New schema: move record (both hosts), tombstone fields, epoch/lease; no existing equivalent (VERIFIED by grep).
2. Retention sweeper must hold tombstoned sources (row 34).
3. uuid uniqueness is not DB-enforced; the protocol must enforce it (row 11).
4. Missing preflights: can-push, protected branch, target auth, repo clone present, idle/approval/question state (rows 1-3, 7-9, 13-14).
5. Ignored-file policy has no code path today (row 6).
6. Trust pre-seed and `mcp_server_url` re-resolution already exist and are reusable on the target start (rows in 1.1).
7. Transcript integrity: reuse the fork writer's per-line validation and atomic temp+rename, add hash and size cap.
8. EXTERNAL claims in 1.2 are unverified; fetch before citing in an ADR.
