# Session move code transports

A move carries the session's branch tip to the target. The default transport publishes
`refs/ssq/moves/<id>` to `origin` and the target fetches it (ADR-005). That needs git
credentials on both hosts, which a fresh dev workspace usually lacks. This note records the
transports that avoid `origin`, how one is chosen, and why.

## Candidates

| Transport | Data plane | Delta | Resume | Needs |
|---|---|---|---|---|
| `origin` (default) | git remote | git | git | credentials on both hosts |
| `peer-bundle` | a git pack inside the move bundle, over the signed peer upload | yes: objects reachable from the tip minus the target's advertised tips | yes: the existing chunked upload resumes at the staged offset | nothing beyond the peer channel |
| `rsync` | the same pack file, copied by `rsync --partial` | yes (same pack) | yes (rsync) | `rsync` on both hosts and an ssh path the operator already has |

Rejected: syncing the worktree with rsync. File-level delta ignores history, would ship ignored
and untracked files the move deliberately leaves behind, and cannot be checked against the tip
SHA until after the files are placed.

## Decision

`peer-bundle` is the primary non-origin transport. Git's own object negotiation is the closest
thing to rsync's delta: the target advertises its branch and remote-tracking tips in the prepare
response (capped at 256), the source packs only `reachable(tip) - reachable(haves)`, and falls
back to full history when no advertised tip exists on the source. A shallow target advertises
none, because its tips carry no ancestry to thin against. The pack rides in the move
bundle as a new closed member kind `git_pack`, so the bundle hash in the signed grant covers it
and the existing resumable, size-capped, per-chunk-hashed upload is its transport. There is no new
endpoint.

`rsync` is an option for operators who already have ssh to the target and want rsync's behaviour
on a large first transfer. It carries the same pack file, not the worktree. It is never required:
each side checks `rsync` is on `PATH`, the target also needs `STAPLER_SQUAD_MOVE_RSYNC_TARGET`,
and a missing prerequisite is a named preflight failure (`code_transport_unavailable`) that says
which side lacks what.

## Integrity and safety (every transport)

- The tip SHA from the signed manifest is the gate. The target applies the pack, then
  `FetchIntoWorktree` runs unchanged: tip must resolve to the manifest tip, a local branch must be
  absent, equal, or a strict ancestor (else `stale_tip_diverged`), and the new worktree must be
  clean.
- The pack is parsed by go-git (checksummed), capped in bytes, and connectivity from the tip down
  to the advertised tips is checked before any branch ref moves. A pack that does not produce the
  manifest tip never moves a ref.
- Before storing, a header scan bounds the object count and the declared inflated sizes, so a
  tiny pack cannot declare gigabytes. Every object reachable from the tip, blobs included, must be
  present afterwards. A pack stored for a landing that then fails is removed. A branch checked out
  in a worktree is refused rather than moved under its checkout. Known gap: delta expansion is
  bounded only by the byte and object caps, not by the size a delta rebuilds.
- No new unauthenticated endpoint. The pack travels only through the move upload (v2-signed,
  trusted peer, epoch-fenced) or through the operator's own ssh/rsync into a per-move directory the
  target computes.
- All paths are computed by the receiver. The rsync destination is
  `<target spec>/<staging>/<move id>/inbox/`, the move id is validated, and the file read from it
  is a single fixed name opened under an `os.Root`.
- Network calls use `safeexec.CommandContextPG` with a timeout (`STAPLER_SQUAD_MOVE_REMOTE_TIMEOUT`
  bounds origin and rsync alike).

## Selection and fallback

Per move: `StartSessionMoveRequest.code_transport` (`ssq session-move start-session-move
--code-transport ...`), else `STAPLER_SQUAD_MOVE_CODE_TRANSPORT`, else `origin`. Values:
`origin`, `peer-bundle`, `rsync`, `auto`. `auto` tries `origin`, and when its publish fails falls
back to `peer-bundle`. An explicit name never falls back silently: if the target does not offer it
the move is refused at prepare, before the pane stops. The chosen transport is recorded in the
move ledger and sent in the import request, so a restart resumes the same choice.

## Open-closed

A transport is a file plus one registration in `server/dependencies_sessionmove_wire.go`; the
engine looks transports up by name and never switches on a kind.
