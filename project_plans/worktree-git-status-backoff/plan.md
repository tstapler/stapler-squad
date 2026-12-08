# Plan
Research: read `session/git/worktree_git.go` (cache), `session/review_queue_determiner.go` (caller),
`server/adapters/instance_adapter.go` (proto conversion), `SessionDetailView.tsx` (UI). No new deps.

1. `dirtyCacheState.failures`; error TTL = 60s * 2^(failures-1), cap 30m. Reset on success/Invalidate.
2. `GitWorktree.GitStatusUnavailable()` and `ShouldLogStatusError(err)` (true once per distinct error until a success).
3. Determiner logs via `ShouldLogStatusError`; recovery logged once at Info.
4. Proto `GitWorktree.git_status_unavailable = 6`; adapter sets it; SessionDetailView shows a badge.
5. Tests: non-git temp dir -> checker runs once across N calls, TTL doubles, capped, unavailable flag, log-once, recovery.

Adversarial notes: backoff must not delay recovery after user fixes it -> InvalidateDirtyCache already
fires on Resume/Stop and resets failures; IsDirtyUncached (destructive paths) is untouched.
Validation: R1-R4 each map to a step above (R1 doc, R2 steps 1-3, R3 step 4, R4 step 5). Gate: PASS.
