# Move a session between instances

Status: engine and signed peer endpoints are built and tested; the production
adapters that quiesce and import a live session are not wired yet, so the move
routes are not registered in a running server. See "What is not wired".

## Prerequisites

- Both instances are paired as federation peers (`stapler-squad peer pair-offer`,
  `peer pair`, `peer approve`; `peer list` shows the state).
- The `session_move` feature flag is on in the config file on both hosts. It is
  config-only and defaults off.
- The `peer_write_channel` flag is on if the move needs the peer write channel.

## What the engine does

`session/sessionmove` drives the source phases PREPARING, QUIESCING,
TRANSFERRING, IMPORT_REQUESTED, IMPORTED, FENCED, ACTIVATING, FINALIZED. The
target walks PREPARED, RECEIVING, RECEIVED, IMPORTED, ACTIVATING, ACTIVE.
Ownership changes in one durable transaction (`CommitFence`: ownership,
tombstone, hold, phase, archive), so at most one host owns the session after a
crash. Uploads are 4 MiB chunks with per-chunk sha256 and resume by offset.
Every peer request and response is signed (peer-request v2).

## What is not wired

- Real `SessionPort` and `CodePort` adapters (quiesce, resume after abort,
  bundle export and import) and per-session MoveHold boot re-entry.
- Registered move routes, protos and RPCs (Epic 10), UI and CLI to start a move
  (Epic 12), observability (Epic 14).
- A `workspace enroll` command that installs stapler-squad on a dev workspace
  over `work ssh <ws> -- cmd` and runs pairing. Enrol by hand: install and start
  the binary on the workspace, then run the peer CLI pairing steps above.

## Verify

`go test -race -count=1 ./session/sessionmove/ ./session/movestore/` runs the
two in-process instance move tests, including the negative cases.
