# Plan: e2e CI-only spec failures

Complexity 1: the code is on the branch (`git diff origin/main...HEAD`), written by an earlier session.

## Tasks
1. Keep the five code changes: queue wait 45 s with a 90 s test timeout; parity CLI under `bun`;
   `git push origin HEAD:main`; the two `unfinished-work` de-flakes; `flexWrap` on `authTabs`.
   The baseline JSON moves the two repaired `up-next-tabs` rows from `fail` to `pass`.
2. No triage entries for `jules-settings` or `remote-workspaces` (they pass). Owner decides
   whether to waive criteria 2, 3 and 9.
3. Push, then dispatch `e2e-full.yml` on the merged head.
4. Gate: zero unexpected and zero skipped in the six specs (criteria 1, 4-7), and no test that
   passes on main `8932f87c7` fails on the head unless a rerun or clean-main run shows it flaky (8).

## Risks
- `unfinished-work` Dismiss is now answered in the browser, so no e2e covers the real
  `DismissWorktree` side effect.
- The full run tolerates baseline failures, so the job colour alone proves nothing.

## Rollback
Revert the PR; test fixtures and one CSS line, no data or schema change.
