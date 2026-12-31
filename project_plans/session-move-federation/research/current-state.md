# Session move across federated instances: current state

Date: 2026-12-10. Branch `sdd/remote-command-transport`. Read-only survey; no code run.
Labels: VERIFIED = I opened the cited source line(s). INFERRED = reasoned from them, not executed. UNKNOWN = not found.
Nothing here was executed; "VERIFIED" means the code says it, not that it works at runtime.

## 1. Federation today

**Discovery and peering (VERIFIED).**
- Each instance mints one immutable Ed25519 `HostIdentity` (`host_<ULID>`) on first run: `session/hostclaim/host_identity.go:20-30`.
- Instances gossip signed advertisements (`AdvertisedAddress[]`) to known peers every 5 min via `POST /internal/host-advertisement`, with one bounded re-gossip hop: `session/hostclaim/host_advertiser.go:12-40`, `host_registry.go:37-43`. Registry entries are TOFU-pinned and TTL-pruned at 3x the interval (`host_registry.go:45-48,145`).
- The endpoint lives on the `--remote-port` HTTPS server and is exempt from the passkey wall (`federation.go:12-16`). Enrolment is "open to anyone who can reach the port" (same-LAN threat model, ADR-002): `session/hostclaim/federation.go:78-80`.
- A new peer must be seeded with at least one address. UNKNOWN: how the seed list is configured (not traced).

**Auth between instances (VERIFIED).** Each request carries three headers (host id, RFC3339 timestamp, Ed25519 signature) over `method+path+timestamp`; the receiver checks enrolment and a replay-skew window: `federation.go:62-100`. The signature covers neither the body nor the query. The terminal call signs only the path, so `?session=` is unsigned (`session_federation_terminal.go:110-115`). TLS is self-signed with `InsecureSkipVerify`; identity is app-layer (`host_advertiser.go` comment). Peer dials refuse internal IPs (`session_federation_dial.go:20-43`).

**What federation does (all read-only; VERIFIED).**
- `FederatedSessions` polls each live peer's `GET /internal/session-federation/sessions` every 10 s (3 s timeout) and mirrors a `ListSessionsResponse`. An unreachable peer keeps a stale snapshot: `server/services/federation/session_federation.go:21-26,94-141`.
- Mirrored sessions get host-qualified IDs `host_<id>/<sessionID>` so they cannot alias local ones: `session_federation.go:~188`, `hostclaim/federation.go:22-50`.
- Terminal: `/internal/session-federation/terminal` streams pane snapshots, "read-only: the peer receives snapshots and can send nothing back": `hostclaim/federation.go:19-21`, `session_federation_terminal.go:32-35,84`.
- `FederatedWatchAggregator` turns snapshot diffs into `WatchSessions` events (`federated_watch_aggregator.go`).
- `GetSession` on a non-local ID returns the mirrored proto or NotFound; it never touches a local instance: `server/services/session_service_crud.go:238-246`. `session_service_crud.go:98` says the terminal stream "never starts or revives a session".
- `DeepLinkResolver` resolves a backlog deep link to a live host's address (`deep_link_resolver.go:1-40`).
- Claim dedup: signed `ClaimRecord` "host X claimed external URL Y" gossiped between hosts, with a `Disputed` flag when two hosts claim the same URL: `hostclaim/claim_index.go:49-65,283-306`. This is the only existing cross-host ownership primitive.
- `noarchivedrevival.md` lists `server/services/federation/*` as read-only and "never starts a session" (rule file, in scope list).

**Writable cross-host operations today: none for sessions** (INFERRED from the above; I found no federation handler that creates, restarts or sends input). Federation carries metadata and a terminal view only. No transcript, worktree or instance record crosses hosts.

## 2. What a session consists of (what a move must carry)

| Component | Where | Portable? |
|---|---|---|
| Instance record: title, uuid, path, working_dir, branch, status, program, prompt, initial_prompt, category, session_type, backend, tmux_prefix/title, hidden/pinned/archived_at, workflow_id, github_*, existing_worktree, cloned_repo_path, pause/exit reason, autonomous/auto_yes flags | ent `Session` (`session/ent/schema/session.go:20-198`); wire shape `session/domain/instance_data.go` | Host-specific fields: `path`, `existing_worktree`, `tmux_*`, `tymux_session_id`, `mcp_server_url`, `cloned_repo_path`. The rest is portable (INFERRED). |
| Worktree row | `Worktree{repo_path, worktree_path, session_name, branch_name, base_commit_sha}` (`schema/worktree.go:16-28`) | Paths are host-local; branch and base sha are portable. |
| Git branch and uncommitted work | `GitWorktree`; `PushBranch` = `git push -u origin <branch>` (`session/git/worktree_git.go:151-157,596-603`) | Portable only if pushed. Pause does not push (see section 3). |
| tmux session and scrollback | local tmux; scrollback at `<configDir>/<title>/scrollback.jsonl` (`instance_hibernate.go:84-92`) | Not portable live. Scrollback is a file and could be copied. |
| Claude conversation | `claude_session.claude_session_id` / `ConversationUUID` (used for `--resume`: `instance_data.go:254`); transcript at `~/.claude/projects/<ClaudeProjectDirName(path)>/<uuid>.jsonl` (`session/claudeproc/history_detector.go:138-153,236-245`) | Not carried today. The dir name is the cwd with every non-alphanumeric char turned into `-`, so the target path must encode identically or `--resume` misses. |
| Hook/approval state | `approvalrule` ent table; pending approvals are in memory (`approvalkit`, per the package list in the project CLAUDE.md) | Rules portable. Pending approvals not (INFERRED). Remote sessions relay approvals over `session/sshremote/approval_relay.go`. |
| PR links | `github_pr_*` on Session, plus `session_pr`, `pull_request_state`, `session_pr_tombstone` tables | URLs portable; polling state is per-host. |
| Backlog item links | `item_session` table; backlog item rows | Items live in the owning host's DB. Claims are the cross-host dedup mechanism (section 1). |
| Tags, category, rule-tag provenance | `Session.tags`, `rule_tag_provenance`, `suppressed_rule_tags` | Portable. |
| Handoff summary | `HandoffSummary` row keyed by `session_id`, deliberately no edge, survives session deletion (`schema/handoff_summary.go:10-24`) | Portable text. |
| Config | `config.json` per instance; program/command per session | Not session-bound. |

## 3. Reusable mechanisms

1. **Pause = best existing "checkpoint" (VERIFIED, `session/instance/instance.go:1429-1540`).** It commits dirty work (`"[claudesquad] update ... (paused)"`), kills tmux, removes the worktree, keeps the branch. It fails closed if the dirty state is unknown. It does not push. Restart of a paused session recreates the worktree and clears the Claude UUID because the new worktree path breaks `--resume` history lookup (`instance.go:1803-1820`). Both facts matter for a move.
2. **Hibernate (`instance_hibernate.go:1-140`):** writes a `hibernation.Checkpoint{SessionID, Title, WorkingDirectory, Program, reason, scrollback file}` then kills tmux; resume re-launches. Local-only checkpoint dir. VERIFIED.
3. **Cold restore with `--resume` (`instance.go:970-985`):** if the UUID is known and the transcript exists locally, a dead session relaunches with `--resume`. If `--resume` hits a stale UUID the instance clears it and starts fresh (`instance_claude.go:20-50`). So a missing transcript on the target degrades to a fresh conversation, silently. VERIFIED.
4. **Export/import:** `session/jsonmigrate` is a one-shot JSON-to-Ent import over `Repository.Create(ctx, domain.InstanceData)` (`migrate.go:1-30`); it is not a live move tool. `session/importer/import_commit.go` adopts an external running process as a managed instance, with a path-collision check (`commitMu`, lines 17-25). Reusable idea: `domain.InstanceData` is already a serializable full-instance DTO. VERIFIED.
5. **Remote sessions** (`project_plans/ssh-remote-workspaces`): the session's tmux and git run on another host through `ExecutionTarget`/`RemoteTarget.remote_name` (`session/proccontract/execution_target.go:1-30`; `instance.go:~905` remaps a remote to ExistingWorktree). The app stays the control plane. Approvals relay over SSH (`session/sshremote/approval_relay.go`). This is "run remotely", not "move": the instance record stays on the origin host.
6. **Handoff summary / restart (`project_plans/context-compression/decisions/ADR-001`):** Claude is driven as a CLI in tmux, so there is no messages array to edit; the accepted design is restart-into-fresh-session seeded with an AI handoff summary. Directly reusable as the fallback when a transcript cannot be moved. VERIFIED.
7. **Graceful tymuxd handoff** (`docs/explanation/graceful-tymuxd-handoff.md`, listed in CLAUDE.md index): hands a daemon to a new binary on the same host without killing panes. Not read; INFERRED single-host only.
8. **Is `immortal-migration` / `triage-autonomous-migration` about this? No (VERIFIED).** `immortal-migration/requirements.md:1-30` is replacing the hard tmux dependency with a `ProcessManager` interface and a native crash-restarting backend. `triage-autonomous-migration/requirements.md:1-30` is moving backlog triage sessions from `oneShot` to `AutonomousDriver` plus a hidden-session filter. Neither moves sessions between hosts. `immortal-migration`'s `ProcessManager` seam (`instance.pm()`) is relevant only as the abstraction a target-side restart goes through.

## 4. Gaps for "move session A from X to Y and continue it"

1. **No writable federation channel.** Peers have a signed GET-only protocol. There is no signed POST, and the signature excludes the body, so a state-bearing push needs a new signing payload (include a body hash). The `noarchivedrevival` rule and the "federation never starts a session" invariant mean a target-side start needs an explicit, annotated user-intent path (`//nolint:noarchivedrevival` escape hatch, or a new in-scope file with its own guard).
2. **Transcript transport.** Nothing copies `~/.claude/projects/<enc>/<uuid>.jsonl`. `claudehistory` only reads (`transcripts.go:31-86`). On the target, `--resume` finds it only if (a) the file is placed under `ClaudeProjectDirName(<target worktree path>)` and (b) the transcript's recorded cwd does not conflict. UNKNOWN: whether Claude validates the cwd stored inside the JSONL against the current cwd, or only uses the directory name. This must be tested on the real CLI before choosing an architecture. The repo's own `resolveRestartWorktreePath` comment says a changed path yields "no conversation found", which suggests the directory name matters (INFERRED).
3. **Worktree path differs per host.** Worktrees live under the instance's state dir; the target path will differ, which changes the Claude project dir. A move therefore either re-keys the transcript copy to the new path (cheap: rename the directory) or forces the fresh-conversation fallback.
4. **Branch availability.** Pause commits but does not push. A move needs commit, push to a remote both hosts can reach, then fetch and worktree-add on the target. Uncommitted or unpushable work (no `origin` write access from the target) has no path. UNKNOWN: whether `base_commit_sha` plus the branch are enough to rebuild identically on a target with its own clone (a target clone of the repo must exist or be created; `cloned_repo_path` suggests a GitHub-URL clone path exists, not traced).
5. **Identity.** The session `uuid` is a plain string in one instance's DB. Federation IDs are `host/sessionID` (a view-level qualifier, `hostclaim/federation.go:22-50`). There is no portable session ID or "home host" concept, so both X and Y could hold the same uuid after an import. The Claude conversation UUID is global to the CLI and is what `--resume` keys on.
6. **Dual-run conflict.** Nothing prevents two hosts running one session. Claim records are per external URL, not per session, and "Disputed" is only an observation (`claim_index.go:52-55`). A move needs an ownership handoff: fence on X (pause or archive with a "moved to host_Y" tombstone, then refuse revival) before activating on Y. Archive plus `ArchivedAt` already blocks automated revival (`noarchivedrevival.md`), so archiving X is a ready-made fence. Pending approvals and hook receivers on X would need to be re-pointed (`mcp_server_url` is host-specific).
7. **Backlog/PR links.** Backlog item rows stay in X's DB; the moved session's `item_session` link would dangle on Y. Needs either a cross-host item reference (deep link) or a copy.
8. **Provisioning a new dev workspace.** Covered by `remote-command-transport` only partially. It makes a command-wrapper workspace (e.g. a `work ssh <ws> --` style tunnel) usable as an SSH remote of kind `stdio` (SSH over the wrapper's stdio, pinned host key) or `command` (exec per command): `requirements.md:5-25`, ADR-001..006, and the `RemoteKind` field in `config/remote*.go:11-13`. It does not create workspaces, install or start a stapler-squad on them, enrol them as federation peers, or copy credentials/Claude auth. Baseline text says the owner today dispatches to a workspace through that workspace's own instance via the trusted proxy (`requirements.md:11`), i.e. the federation-peer path is the unfinished half. UNKNOWN: how `work ssh` handles stdin and exit codes (the plan says to measure; Epic 0 spike results are in `project_plans/remote-command-transport/spike`, not read in detail).
9. **Remote vs peer duality.** A workspace can be (a) a remote target of X (X's DB holds the session, tmux runs there) or (b) its own instance enrolled as a peer (own DB). A "move" implies (b); (a) makes the session location a property of the instance record. The two models are not unified: nothing converts a remote-hosted session into a peer-owned one.

## 5. Candidate architectures

**A. Checkpoint, push, copy transcript, restart on target (recommended first).**
- Flow: on X, pause (commits dirty), `PushBranch`, export `InstanceData` + transcript JSONL + handoff summary into a bundle; on Y, import record, fetch branch, create worktree, place the transcript under `ClaudeProjectDirName(newPath)`, start with `--resume`. On success X archives with a tombstone naming Y. If `--resume` fails, fall back to the handoff-summary restart (ADR-001).
- Pros: reuses pause, `PushBranch`, `InstanceData`, cold-restore and stale-resume recovery; no live process migration; tolerates a flaky link; the owner can drive it with explicit user intent, which fits the revival rule. Failure leaves X intact until Y confirms.
- Cons: loses the running tmux scrollback and in-flight turn (the agent must be idle or interrupted); needs push access from both hosts; depends on the unknown Claude cwd/dir behavior; needs a new signed-POST federation endpoint (or an operator-copied bundle as a v0).

**B. Live re-homing as a remote session.**
- Flow: keep the instance record on X, but re-point `ExecutionTarget` to a `RemoteTarget` on the new workspace; recreate worktree and tmux there over SSH.
- Pros: reuses ssh-remote-workspaces and remote-command-transport; no identity split; one control plane.
- Cons: X must stay online (it is not "persist and continue remotely" if X sleeps, e.g. a laptop); approvals and terminal traffic cross the tunnel; transcript still has to land on the remote under the remote path (same copy problem as A); not a true move, and the workspace is then not an independent peer.

**C. Federation-brokered export/import with ownership lease.**
- Flow: A plus a signed, body-covering POST protocol, a per-session lease (home host + epoch) gossiped like claims, and a pull model where Y requests the bundle from X over the existing peer channel; X is fenced when Y acks.
- Pros: cleanest long term; resolves identity and dual-run explicitly; works peer to peer without the operator copying files.
- Cons: largest build (protocol, lease semantics, partition handling when X is offline mid-move); extends a security surface that today is deliberately read-only and open-enrolment (any LAN host can enrol), so it must first add operator approval of peers.

**Recommendation: A, structured so C is its transport later.** Build the bundle (record + branch ref + transcript + summary) and the target-side import as a pure function first, driven by an operator-triggered action. Transport it first by the existing SSH remote or manual copy, then over a hardened federation POST. The one blocker to settle before any design is the unknown in gap 2 (Claude's `--resume` behavior when the transcript is copied to a differently named project dir). That is a 10-minute manual experiment on the real CLI and decides between "move the conversation" and "summary handoff only".

## Unknowns to resolve next

1. Claude `--resume` with a transcript copied under a renamed project dir (gap 2).
2. How federation peers get their first seed address (section 1).
3. Whether the target can fetch the branch (remote access, deploy keys) and how repos are cloned there (gap 4).
4. Where pending approvals and `mcp_server_url` are re-registered on a restart (gap 6).
5. `work ssh` stdin/exit-code behavior (Epic 0 spike results).
