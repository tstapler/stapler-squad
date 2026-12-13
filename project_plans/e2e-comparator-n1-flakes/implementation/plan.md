# Plan: e2e comparator N=1 flakes

Complexity 1. Written by the coordinator, not a planning subagent. The comparator, comparator-test,
command-bar and resync-banner edits were already in the worktree when this was written.

## Tasks

| # | Criteria | Change |
|---|---|---|
| 1 | 0, 6 | `evaluateBaselineFlakySpec`: one unconfirmed failed run returns `warn` marked `rerunToGate`; `e2e-confirm.ts` selects it and annotates a reproduced failure, which returns `fail`. Tests FL1, FL1b, FL1c, FC1, FC2. |
| 2 | 1 | `gotoHome()`: reopen the bar until it lists >= 2 items. The open bar does not re-render on a late registration (`CommandBar.tsx` memoizes the tree; the registry has no subscribe). |
| 3 | 2 | hardFail test: wait for the pane's `Connected` status before closing the socket, and raise the alert timeout to 15s. |
| 4 | 3, 4 | No code. Those specs pass on main; cite run 49035881386's report. |
| 5 | 5, 7 | No code. Report `not_met` with evidence (stale premise; post-merge only). |

## Gate behaviour (criterion 0)

One failed run of a `flaky` test warns; it gates only if the one-worker rerun fails too. With more
than 40 candidates nothing is rerun and every candidate keeps gating. A rerun that never reaches the
test leaves it a warning.

## Follow-up, not in this change

A failed serial test that passes its rerun still leaves its skipped siblings failing the gate,
because only the root is rerun (`selectCandidates`). Same on main, for `pass` and `flaky` roots.

A pane that hard-fails before its first message shows no Retry banner (`TerminalOutput.tsx`,
`hasEverConnectedRef`). Reproduced by a temporary probe spec that closed the socket before
`Connected`: no banner, 3/3. That this is what happened in CI is inferred.

Migration / observability / rollback: N/A. Revert the commit.
