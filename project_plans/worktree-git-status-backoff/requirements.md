# Worktree git-status backoff

Item: bdfcb026-b18c-4f66-b154-e0e820c41e90

## Problem
`staplersquad.log` held 47,766 `failed to check git status ... repository does not exist` warnings
(2026-12-08), roughly one per 2s per session, for `native-worker-autoscaling-sdd` and
`project-cluster-observer-squad`.

## Root cause (verified)
1. Open fails: each worktree's `.git` file is `gitdir: /tmp/<main-repo>/.git/worktrees/<name>`
   (`/tmp/ngp-agent-substrate`, `/tmp/compute-helm-charts`). Those main checkouts were in `/tmp`
   and no longer exist, so go-git reports `repository does not exist` although the worktree dir exists.
2. Log flood: `GitWorktree.IsDirtyWithHint` caches the error for a fixed 60s but returns the cached
   error on every call; `ReviewQueuePoller` (2s tick) logs it unconditionally in
   `session/review_queue_determiner.go` `applyWorktreeCheck`.

## Requirements (acceptance criteria)
- R1: root cause documented in the PR (above).
- R2: repeated failures back off exponentially (capped); log once per state change, not per poll.
- R3: UI shows a "git status unavailable" indicator for the session.
- R4: unit test covers a worktree dir that is not a git repo.
