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
- By default both hosts reach the same git remote. The source pushes a create-only
  `refs/ssq/moves/<id>` ref to `origin` and the target fetches it from `origin`, so
  `origin` must be a remote both can read and the source can write. When a host has
  no git credentials (a fresh dev workspace), choose a peer transport instead; see
  "Move without a shared remote" below.
- The session is a worktree session on a GitHub repository. A directory session
  (no branch) is refused with `branch_present`, and a repository with no GitHub
  owner and name is refused with `repo_identity_unavailable`; neither reaches the
  target.
- The `ssq` binary is installed (`make install-ssq`). It is a separate binary from
  `stapler-squad`, which has no `session-move` subcommand.

## Move without a shared remote

The code can travel host to host over the already-authenticated peer channel, so neither
host needs git credentials. Pick the transport per move or set a default:

| Transport | How the code travels | Needs |
|---|---|---|
| `origin` (default) | create-only `refs/ssq/moves/<id>` on the shared remote | credentials on both hosts |
| `peer-bundle` | a git pack inside the move bundle, over the signed, resumable peer upload | nothing extra |
| `rsync` | the same pack, copied by `rsync --partial` into a per-move inbox on the target | `rsync` on both hosts, ssh from source to target, `STAPLER_SQUAD_MOVE_RSYNC_TARGET` on the target |
| `auto` | `origin`, and `peer-bundle` when the origin publish fails | as the two it tries |

```bash
ssq session-move check-session-move --session-uuid <uuid> --target-host-id <host-id> --code-transport peer-bundle
ssq session-move start-session-move --session-uuid <uuid> --target-host-id <host-id> --code-transport peer-bundle
```

The default for moves that name none is `STAPLER_SQUAD_MOVE_CODE_TRANSPORT` on the source
(`origin` when unset). The pack holds only the objects the target lacks: the target lists its
branch and remote-tracking tips in the prepare reply and the source packs the tip minus those,
falling back to the full history when none is known to the source. The source runs a real
git upload-pack exchange for this (want the tip, have the target's tips, done), served in memory by the
go-git fork's `plumbing/transport/stream`; no git executable and no network is involved. If the
exchange fails for any reason other than the size cap or a cancelled move, the source builds the same
pack directly and logs `negotiation failed, building the pack directly` (at info level when upload-pack simply sent no pack, at warning level otherwise). A build with `-tags ssqstock`
(stock go-git, see [roll back the go-git fork](roll-back-go-git-fork.md)) always builds directly.
The exchange is one round over the target's prepare-time tips, not an interactive multi-round
negotiation: the signed upload carries one finished pack, with no live channel back to the target. A pack over 200 MiB is refused
with a hint to use `origin`. The source spools the negotiated pack in a private temporary directory, removed when the build returns, to verify its version and trailer before anything reaches the output, so a move near that cap briefly needs about twice the pack size in free disk.

Both hosts must run a version with transports: an older target rejects the new request fields,
so use `origin` (or leave the transport unset, which sends none of them) until both are upgraded.
A revival (a return move onto the archived copy) lands in the repository that owns the archived
copy's worktree, and a fresh import uses the usable clone most of the target's sessions share. A
shallow clone is never chosen when another clone exists and advertises no tips, so the source sends
the full history (still bounded by the 200 MiB cap) instead of a pack thinned against history the
clone does not have; landing such a pack used to fail with `object not found`.
The haves are recomputed when the pack lands; if the target's branches changed between prepare
and landing so that the pack no longer connects, the landing fails closed with a
`not connected` error and the move can be retried.

`STAPLER_SQUAD_MOVE_RSYNC_TARGET` gives the source an ssh login to the target. Scope that key
to the inbox with an `rrsync` forced command (`command="rrsync <staging>"`) rather than a full
shell. The landed pack is capped at 200 MiB on disk, and before anything is stored the object
count and the declared inflated sizes are bounded (2M objects, 256 MiB per object, 2 GiB total).
Delta expansion is not bounded by those declared sizes. A branch that is checked out in another
worktree is never moved by a pack landing; the move fails with `target branch is checked out`.

Every transport ends in the same check: the target's branch must resolve to the tip in the signed
manifest, an existing local branch must be absent, equal or an ancestor (else `stale_tip_diverged`),
and the new worktree must be clean. A pack that does not contain that tip moves no ref.

An explicit transport never falls back silently. If the target cannot use it the check fails with
`code_transport_unavailable` before the pane stops, and the hint names the missing piece, for
example `rsync is not installed on the target` or the unset `STAPLER_SQUAD_MOVE_RSYNC_TARGET`.
`auto` records a `code_transport_fallback` warning when it falls back. `STAPLER_SQUAD_MOVE_REMOTE_TIMEOUT`
bounds the origin publish and the rsync copy. For rsync, `STAPLER_SQUAD_MOVE_RSYNC_RSH` on the
source sets the remote shell (rsync's `-e`). Design and rejected options:
[session-move-code-transports.md](../explanation/session-move-code-transports.md).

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

When a move stops, `ssq session-move get-session-move --move-id <id>` and the status in
the UI carry `last_error_step` and `last_error` (`list-session-moves` lists only moves that
have not ended), and both hosts log a warn line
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

## A dead tunnel and the target's lease

A move whose tunnel dies leaves the source ABORTED, and the abort notice to the target travels the
same tunnel. The target therefore keeps a lease on every record it holds for a move, so a lost
notice cannot block the session:

- The record gets a deadline when `Prepare` creates it: 30 minutes, to cover the source's quiesce
  and bundle build, in which the target hears nothing. After that the lease is 15 minutes
  (`Service.TargetLease`, set in code; there is no setting or environment variable for it).
  Each accepted upload chunk, a replayed `Prepare` and a running import renew it.
- The reconciler (every minute) aborts a PREPARED, RECEIVING or RECEIVED record whose lease
  lapsed, and cleans its staged bundle, fetched code and revival state. Records from before this
  change have no deadline; they get their first lease on the next pass.
- IMPORTED and later records are never expired: the source imports before it fences, so a fenced
  source may be waiting to activate that copy. Roll back from the source, or run
  `cancel-session-move --move-id <id>` on the target.
- The source retries the abort notice from its reconciler (newest first, at most 20 per pass,
  with backoff, and it gives up after 8 attempts or a signed 403; the attempt count is in memory, so a restart resets it). Only a signed positive answer ends the
  retries: success, "unknown move", or "already aborted"; an unsigned proxy answer never does.
- A new `Prepare` after an abort sends the earlier aborted moves as signed `supersedes` claims, but
  only when the plain `Prepare` was refused as blocked, so an older target that does not know the
  field still accepts normal moves. The target honors a claim only from the host that owns the
  blocking record, with that record's exact move id and epoch, before activation.

So `wrong_phase: another move of this session is in progress` now clears itself: the retry
supersedes the stale record at once, or the lease expires within 15-30 minutes. When a record
blocks a move, the error names it: `move <id> is PREPARED on this host (lease expires <time>)`.
Upgrade older targets before relying on the supersede path; until then a blocked move waits for
the lease, or for `cancel-session-move`.

Reconciler findings (logged as `session move reconcile finding`):

| Kind | Meaning |
|---|---|
| `target_move_expired` | The target aborted a record whose lease lapsed. Nothing to do. |
| `abort_notice_delivered` | A retried abort notice reached the target. |
| `abort_notice_abandoned` | The reconciler gave up on a notice (403, or 8 failed attempts). The target's lease clears its record. |
| `target_import_stalled` | An IMPORTED target record is past its lease; reported once per process. Run `cancel-session-move` on the target if the source is gone. |
| `move_overdue` | A source move is past its deadline. |

The health checker logs `health check skipped: session is being moved` at most once per 10
minutes per session while a move holds it.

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
so give it one, keeping a reverse forward open on the laptop for the whole move:

```bash
# laptop: -R goes after the workspace name, and a command keeps the session open
work ssh <ws> -R <ws-port>:127.0.0.1:<laptop-peer-port> -- sleep 3600
# laptop: mint a code and pipe it in, so it never appears in a command line
stapler-squad peer pair-offer | head -1 | sed 's/^Pairing code: //' | \
  work ssh <ws> -- 'STAPLER_SQUAD_INSTANCE=<name> ~/.local/bin/stapler-squad peer pair \
    127.0.0.1:<laptop-peer-port> --code-stdin \
    --via "~/.local/bin/stapler-squad peer-bridge 127.0.0.1:<ws-port>"'
```

Do not use `peer add` for this: it records no TLS pin and the move fails with
`peer has no verified TLS pin`. `peer pair --via` records the route in the
workspace's `peer_routes.json`, so the move dials through the forward whatever
address the laptop advertises (its hostname, which the workspace cannot resolve).
The host registry refresh also rides the route; without that a tunnelled peer's
entry expired 15 minutes after pairing and moves failed with
`peer ... is not in the host registry`.

A running server adopts a peer that `peer pair` or `workspace enroll` wrote from another
process: a registry miss re-reads the registry file, at most once per second. The trust
file is read on every check. The flags written by `peer enable-moves` are read at start,
so that command still needs a restart.

## Verified live

Three live runs (2026-12) moved a session between a laptop and a real dev workspace,
in both directions, each reaching FINALIZED. The last run, against an isolated
workspace instance enrolled with `workspace enroll --instance`, also confirmed:

- The forward move carries an already-linked conversation: the same conversation id
  and `.jsonl` arrive on the target, the pane resumes it and answers a question about
  the earlier turn, and no trust dialog appeared on the workspace.
- A move that fails before the commit point ends ABORTED with `last_error_step` and
  `last_error` set, the session resumes on the source, and `refs/ssq/moves/<id>` is
  gone from `origin` (the delete ran inline; the reconciler's retry of a failed delete
  is still covered by the fake-remote test only).
- Returning a session to the host that holds its archived copy is refused; the check
  fails `session_absent` with the hint quoted under "Returning a session".
- Moves started with ssq's default 15 s timeout keep running; before, the client's
  timeout cancelled the move mid-transfer and left it stuck (see `session/sessionmove`).

## Not verified live

- The Claude transcript directory is derived from the worktree path (every
  non-alphanumeric character becomes `-`); the run above placed it correctly on both hosts.
- Target worktrees land in `<config dir>/worktrees/move-<id prefix>`.
- Tombstone revival on a real host: the in-place worktree fast-forward, the `.orig`
  transcript swap, the abort restore and the retention hold ran only in tests with
  local repositories and a fake process side.
- Remaining observability gaps are listed in the project plan, Epic 14.

## Verify

`go test -race -count=1 ./session/sessionmove/ ./session/movestore/ ./session/peertunnel/`
runs the in-process two-instance move test (fake adapters behind the real routes,
including the negative cases) and the tunnel tests.
