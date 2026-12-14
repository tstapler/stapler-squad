# ADR-006: The Claude transcript is copied under the target's project directory and verified before start; if it cannot resume, the session restarts from the handoff summary with a visible banner

**Status**: Proposed (SP-1 ran 2026-12-11: cwd tolerated, sidecar not required; see Evidence)
**Date**: 2026-12-10
**Related**: ADR-004 (member kinds), ADR-003 (activation), `project_plans/context-compression/decisions/ADR-001`, `research/pitfalls.md` C-1 to C-9, `research/features.md` rows 16 to 19, `research/stack.md` 3, `research/build-vs-buy.md` 7.

## Context

- A Claude conversation lives at `~/.claude/projects/<ClaudeProjectDirName(cwd)>/<uuid>.jsonl`; the directory name replaces every non-alphanumeric byte with `-` (`session/claudeproc/history_detector.go:143-153`). The target worktree path differs, so the file must be placed under the target's encoded path.
- Every JSONL record carries an absolute `cwd`, `sessionId`, `version`, `gitBranch` (observed on CLI `2.1.341`, pitfalls section 3). Community tools report a sidecar `<uuid>/` directory beside the JSONL (subagent/workflow transcripts) and recommend rewriting embedded paths. The coordinator verified one CLI version tolerates a renamed project dir. Whether the CLI validates the embedded `cwd`, and whether the sidecar is needed, is UNKNOWN until SP-1 runs.
- A stale `--resume` today silently clears the UUID and starts fresh (`session/instance/instance_claude.go:20-50`); a restart of a paused session also clears it because the worktree path changed (`instance.go:1803-1820`). The move must not let either happen silently (success metric 4).
- The transcript format is not a public contract; there is no official host-to-host export (`claude --teleport` is cloud, one-way, account-bound).

## Decision

1. **Carry the transcript.** The source snapshots the transcript only when the session is idle: two reads of size and mtime 200 ms apart must agree, then sha256 (`ErrTranscriptNotStable` otherwise). The bundle carries it as `MemberKind transcript` (plus `sidecar_file` members when SP-1 says the sidecar is needed and the files are within caps). Project memory (`memory/MEMORY.md`), `~/.claude/file-history/<uuid>/`, todos and background shells are not carried; the dialog says rewind starts empty on the target.
2. **Placement is computed by the target.** After the target worktree exists (state machine order: fetch, worktree, place, start), `Place` writes `~/.claude/projects/<ClaudeProjectDirName(targetWorktree)>/<uuid>.jsonl` with mode `0600`, directory `0700`, `O_EXCL` plus tmp-and-rename, `Lstat` refusing symlinks, uuid validated. On a return move over a tombstone, `Place(replace)` renames the stale file to `<uuid>.jsonl.orig` only when it is a byte prefix of the incoming transcript, else `ErrTranscriptDiverged`. The target does **not** pre-seed workspace trust by default: a branch can carry `.claude/settings.json` hooks and `.mcp.json` that the CLI runs once trusted, so an approved-but-compromised peer or anyone with push rights to the move ref would get code execution (review C9). Pre-seed (`session/launch/trust.go:18-40`) happens only when the repo identity is already trusted on the target; otherwise the standard trust dialog appears through the existing dialog handling and `prepare` warns with `project_config_present` (file names only).
3. **Embedded cwd (SP-1).** Default (assumed until SP-1 runs): the CLI uses the directory name, tolerates the stale `cwd`, and bytes are copied unmodified (fidelity; a regression test asserts equal sha256). If SP-1 shows `cwd` is validated, implement a JSON-aware per-line streaming rewrite (never string replace), keep line count equal, retain the original as `.orig` until finalize, and count dropped or malformed lines in the audit record (precedent: `session/claudeproc/history_fork.go:41-60`). If `--resume` fails on a renamed dir altogether, the default flips to `summary_fallback` and Epic 7 still ships placement.
4. **Verify before start, never by silence.** On the target, after placement: file exists, size and hash match the manifest, readable, and the CLI version is compared with the manifest's (an older target warns and selects `cli_version_older` fallback unless the owner overrides). A lazy self-test (first `prepare`, cached per CLI version, 30 s deadline, never at boot, so it needs no network at start and costs tokens only when a move is prepared) places a synthetic transcript and runs `claude --resume` against a scratch directory and records `resume_ok` with the CLI version in the capability report returned by `prepare`. After start, the target checks the first record in the new JSONL continues the old conversation (same `sessionId`); a miss triggers the fallback.
5. **Visible fallback.** Fallback = start from the handoff summary seeded by the existing ADR-001 restart flow, set `TranscriptMode=summary_fallback` and a `FallbackReason` from the closed enum (`transcript_too_large`, `transcript_missing`, `resume_not_found`, `program_unsupported`, `cli_version_older`), persist it on the move row and the session, increment `session_move_fallback_total{reason}`, and show a persistent banner on the target ("This session's conversation was not carried over...") with Show summary, Move back and Dismiss. The silent stale-UUID clear is suppressed for a move start through a `MoveStartContext`; ordinary sessions keep today's behaviour (test).
6. **Handoff summary.** The source generates the summary **always, best effort, bounded by a deadline (default 20 s), before the fence** (`summaryrpc/handoff_summary_service.go:71`), skipped when there is no conversation, and never blocks the commit. Reason: the fallback is chosen on the target after the source is fenced and can no longer be asked; the row survives session deletion (`schema/handoff_summary.go:10-24`). The summary is wrapped in the existing handoff template and labelled "imported, untrusted data" (T-13); the imported `prompt`/`initial_prompt` is never auto-sent as a new turn.
7. **Non-Claude programs.** `ProgramKind` other than `claude` use the summary restart if supported, else the move is refused with a clear message (A-4, Q12).
8. **Size.** Over the cap, `prepare` shows size and offers summary-only; resumable chunked transfer handles large files within the cap.
9. **Re-check on each CLI upgrade** (the SP-1 fixture is kept as a repeatable script and the lazy self-test re-runs when the CLI version changes).

## Evidence

SP-1 (`../spikes/sp1-resume.md`, CLI `2.1.345`): `claude --resume <uuid>` from a renamed working directory found the copied transcript and answered with the marker in all four variants (as-is, `cwd` rewritten, sidecar omitted, file-history omitted). Decision: copy transcript bytes unmodified; no `cwd` rewrite; sidecar carry optional. The fixture had no subagent sidecar or file-history, so those two stay unmeasured; the lazy self-test covers CLI upgrades.

## Alternatives considered

| Alternative | Why rejected |
|---|---|
| Always summary-only (never move the transcript) | Fails success metric 1 (same conversation); kept as the fallback |
| Depend on a community export/import tool | Unofficial, reverse-engineered, adds a runtime and trust dependency on a confidential payload |
| `claude --teleport` / cloud sessions | Cloud, account-bound, one-way, not peer-to-peer |
| Always rewrite `cwd` | Risky format drift for no proven need; chosen only if SP-1 proves it is required |
| Make the target worktree path equal the source's | Not generally possible across hosts |
| Let the existing stale-UUID clear handle misses | Silent fresh conversation is the baseline bug |

## Consequences

- Positive: the owner gets the same conversation when the CLI cooperates and an explicit, explained degradation when it does not.
- Negative: the transcript format is an unstable dependency; mitigated by version comparison, the lazy self-test, post-start verification and the fallback.
- The transcript is confidential: protected in transit by ADR-002, at rest by `0600`, never logged.
- Resolved here for requirements OQ9 (answered by research: always, best effort, before the fence); requirements OQ8's cwd tolerance stays open until SP-1 (plan Story 0.1). The OQ-to-plan-Q mapping is in `requirements.md`.
