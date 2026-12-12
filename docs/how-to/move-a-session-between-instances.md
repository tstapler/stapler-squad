# Move a session between instances

Status: the engine, the production adapters (quiesce, import, code transfer), the
reconciler, the RPCs, the CLI and the settings panel are built and tested with
fakes and in-process instances. None of it has run against two real hosts yet; see
"Not verified live".

## Prerequisites

- Both instances are paired as federation peers. For a dev workspace use
  [enrol-a-dev-workspace.md](enrol-a-dev-workspace.md); for two ordinary hosts run
  `stapler-squad peer pair-offer` on one and `peer pair <host:port>` on the other.
- Run `stapler-squad peer enable-moves` on both hosts (it sets the config-only
  `session_move` and `peer_write_channel` flags, both default off) and restart.
  `peer enable-moves --disable` turns them off again.
- The target host already has a session working in the same repository (a repo is
  "known" only that way today) and the session's agent program installed.

## Start a move

```bash
ssq session-move check-session-move --session-uuid <uuid> --target-host-id <host-id>
ssq session-move start-session-move --session-uuid <uuid> --target-host-id <host-id>
ssq session-move list-session-moves
ssq session-move cancel-session-move --move-id <id>
```

The same four actions are in Settings, Features, "Session moves".

## What the engine does

`session/sessionmove` drives the source phases PREPARING, QUIESCING,
TRANSFERRING, IMPORT_REQUESTED, IMPORTED, FENCED, ACTIVATING, FINALIZED. The
target walks PREPARED, RECEIVING, RECEIVED, IMPORTED, ACTIVATING, ACTIVE.
Ownership changes in one durable transaction (`CommitFence`: ownership,
tombstone, hold, phase, archive), so at most one host owns the session after a
crash. Uploads are 4 MiB chunks with per-chunk sha256 and resume by offset.
Every peer request and response is signed (peer-request v2). A reconciler runs
every minute and never touches a session with a non-terminal move.

## Not verified live

- Process-touching steps (interrupt, stop, restart, liveness, git push/fetch,
  Claude transcript placement) run only against fakes and hermetic tests.
- The Claude transcript directory is derived from the worktree path (every
  non-alphanumeric character becomes `-`); confirm it on a real host.
- Target worktrees land in `<config dir>/worktrees/move-<id prefix>`.
- Remaining observability gaps are listed in the project plan, Epic 14.

## Verify

`go test -race -count=1 ./session/sessionmove/ ./session/movestore/ ./session/peertunnel/`
runs the in-process two-instance move test (fake adapters behind the real routes,
including the negative cases) and the tunnel tests.
