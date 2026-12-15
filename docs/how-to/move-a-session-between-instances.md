# Move a session between instances

Status: the engine, the production adapters (quiesce, import, code transfer), the
reconciler, the RPCs, the CLI and the settings panel are built and tested with
fakes and in-process instances. Two live runs (2026-12) moved a session from a
laptop to a real dev workspace and back, and both moves reached FINALIZED; see
"Verified live" and "Not verified live" for what that does and does not cover.

## Prerequisites

- Both instances are paired as federation peers. For a dev workspace use
  [enrol-a-dev-workspace.md](enrol-a-dev-workspace.md); for two ordinary hosts run
  `stapler-squad peer pair-offer` on one and `peer pair <host:port>` on the other.
- Run `stapler-squad peer enable-moves` on both hosts (it sets the config-only
  `session_move` and `peer_write_channel` flags, both default off) and restart.
  `peer enable-moves --disable` turns them off again.
- The target host already has a session working in the same repository and the
  session's agent program installed. A repository is "known" only through a live
  or paused session that works in it: there is no registry of clone paths, so
  clone the repository on the target, create a session there (paused is enough),
  and check again. The check's hint says so.
- Both hosts reach the same git remote. The source pushes a create-only
  `refs/ssq/moves/<id>` ref to `origin` and the target fetches it from
  `origin`; no code travels between the hosts directly, so `origin` must be a
  remote both can read and the source can write.
- The session is a worktree session on a GitHub repository. A directory session
  (no branch) is refused with `branch_present`, and a repository with no GitHub
  owner and name is refused with `repo_identity_unavailable`; neither reaches the
  target.
- The `ssq` binary is installed (`make install-ssq`). It is a separate binary from
  `stapler-squad`, which has no `session-move` subcommand.

## Start a move

```bash
ssq session-move check-session-move --session-uuid <uuid> --target-host-id <host-id>
ssq session-move start-session-move --session-uuid <uuid> --target-host-id <host-id>
ssq session-move list-session-moves
ssq session-move cancel-session-move --move-id <id>
```

The same four actions are in Settings, Features, "Session moves".

`check-session-move` also reports `transcript_not_linked` as a warning when a
Claude session has no conversation recorded yet (the history linker records it
roughly 30 seconds after the first turn). The move is still allowed, but the
target restarts from the handoff summary instead of resuming the conversation.
At quiesce the source waits up to ten seconds, before stopping the pane, for the
link; if it still has none, the move records `fallback_reason=transcript_not_linked`
(shown in the move status and logged as `session move degraded`), so the
fallback is never silent.

When a move stops, `ssq session-move list-session-moves` and the status in the UI
carry `last_error_step` and `last_error`, and both hosts log a warn line
`session move step failed` with the move id, side and step.

## What the engine does

`session/sessionmove` drives the source phases PREPARING, QUIESCING,
TRANSFERRING, IMPORT_REQUESTED, IMPORTED, FENCED, ACTIVATING, FINALIZED. The
target walks PREPARED, RECEIVING, RECEIVED, IMPORTED, ACTIVATING, ACTIVE.
Ownership changes in one durable transaction (`CommitFence`: ownership,
tombstone, hold, phase, archive), so at most one host owns the session after a
crash. Uploads are 4 MiB chunks with per-chunk sha256 and resume by offset.
Every peer request and response is signed (peer-request v2). A reconciler runs
every minute and never touches a session with a non-terminal move.

## Move ref cleanup

The source deletes `refs/ssq/moves/<id>` from `origin` when a move ends, whether
it finalized, aborted or rolled back. A failed delete is logged
(`session move step failed`, step `ref_cleaned`) and recorded as not done; the
reconciler retries it every minute for seven days after the move ended and
records `ref_cleaned` on success. To check by hand:
`git ls-remote origin 'refs/ssq/moves/*'`.

## Returning a session to a host that kept its copy

A session you move away stays on the source as an archived copy. Moving it back
to that host revives the copy in place, so nothing needs deleting by hand. The
copy is revived only when this host's record says an earlier move of the same
session to the sender fenced it. Otherwise the check `session_absent` still
refuses the move and names the copy: a copy you archived yourself, one fenced by
a move to a different host, or one that is running again is never revived. Delete
it on that host, then move again.

When the copy qualifies, the move reports `tombstone_revival` and adds one check:

- `stale_worktree_clean` fails, with a fix, when the copy's worktree has uncommitted
  changes or is on another branch. Commit or discard the changes, or check out the
  session branch, then check again.

At import the target fast-forwards the copy's worktree to the incoming tip in
place (untracked and ignored files stay), and replaces the transcript only when
the old one is a byte prefix of the incoming one. The old transcript is kept as
`<conversation>.jsonl.orig`, and the old tip is recorded in
`<config dir>/move-revive/<session uuid>.json` before anything changes. The move
refuses before the fence, and puts the copy back exactly as it was, when:

- the local branch has commits the incoming branch lacks (`local branch diverged`);
- the old transcript is not a prefix of the incoming one (`not a prefix`);
- the conversation id differs between the copy and the bundle; the copy cannot
  take a new id, so delete it and move again.
- a `<conversation>.jsonl.orig` from an earlier revival is still beside the
  transcript; remove it once you have checked which copy to keep.

A refused or failed revival never deletes the copy: the archived worktree, branch
and transcript stay as they were, and the record stays a tombstone. Rolling back
changes nothing, and keeps the marker, when the worktree has been edited or has
moved past the revived tip since; resolve that by hand. If the process stops in
the middle of a revival, the next start settles the marker by the move's phase:
it rolls the copy back unless the move already reached ACTIVE, in which case it
finishes the cleanup.

If the move aborts after the revival (cancelled, the fence fails, or the reconciler
sweeps a stuck import), the worktree and branch return to the old tip, the
transcript returns from `.orig`, and the record is a tombstone again with its
retention hold. The kept-aside transcript and the marker are deleted when the
session starts on this host (target phase ACTIVE), the point after which the move
can no longer be aborted. The retention hold stays on the copy until then.

Limits: the worktree is fast-forwarded in place rather than moved to `<dir>.orig`
as plan Story 8.13 first described, because renaming a git worktree breaks its
link to the repository and the old tip is enough to restore it exactly. The copy
keeps its title and settings from the first move. The revival path
has run only against local repositories in tests, not on a real host.

## Reaching a workspace that cannot reach this host

A move needs the source to call the target. Laptop to workspace works through the
`--via` tunnel. For workspace to laptop the workspace has no route to the laptop,
so give it one: keep a reverse forward open from the laptop for the duration of the
move (`work ssh <ws> -R <ws-port>:127.0.0.1:<laptop-peer-port>`, with the flag
placed the way your `work ssh` wrapper accepts it), then on the workspace
advertise the forwarded address with
`~/.local/bin/stapler-squad peer add 127.0.0.1:<ws-port>` (run it with the same
`STAPLER_SQUAD_INSTANCE` the enrolled instance uses). This recipe is not exercised
by any test in this repository.

## Verified live

Both directions ran on a real workspace in 2026-12: laptop to workspace and back,
each reaching FINALIZED. The live runs also found and fixed the bugs this page now
documents (the imported session's UUID, the move ref name, a silent summary
fallback, the leaked move ref).

## Not verified live

- The Claude pane running past the workspace-trust dialog on the destination: the
  moved session reached ACTIVE, but nobody confirmed the agent itself went on
  working there.
- The transcript carry when the conversation id is already linked is verified on
  the back move only.
- Cleanup of `refs/ssq/moves/<id>` after an aborted or rolled-back move against a
  real remote (the reconciler retry is tested against a fake remote).
- The Claude transcript directory is derived from the worktree path (every
  non-alphanumeric character becomes `-`); confirm it on a real host.
- Target worktrees land in `<config dir>/worktrees/move-<id prefix>`.
- Tombstone revival on a real host: the in-place worktree fast-forward, the `.orig`
  transcript swap, the abort restore and the retention hold ran only in tests with
  local repositories and a fake process side.
- Remaining observability gaps are listed in the project plan, Epic 14.

## Verify

`go test -race -count=1 ./session/sessionmove/ ./session/movestore/ ./session/peertunnel/`
runs the in-process two-instance move test (fake adapters behind the real routes,
including the negative cases) and the tunnel tests.
