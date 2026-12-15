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

## Returning a session to a host that kept its copy

Moving a session back to the host it left is refused with `session_absent` while
that host still holds the archived copy from the earlier move. The check names the
copy; delete it on that host, then move again. In-place revival of the tombstone
(ADR-003, plan Story 8.13: fast-forward the branch, keep the old worktree as
`.orig`, replace the transcript only when the old one is a prefix) is not built,
because the abort path would have to restore the replaced copy and nothing has
run that against a real host.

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
- Remaining observability gaps are listed in the project plan, Epic 14.

## Verify

`go test -race -count=1 ./session/sessionmove/ ./session/movestore/ ./session/peertunnel/`
runs the in-process two-instance move test (fake adapters behind the real routes,
including the negative cases) and the tunnel tests.
