Verdict: BLOCKED

Static review on 2026-12-12; no tests, builds or Playwright runs.

## Blocker

**B1. The stated root cause for criterion 0 is false.**
`requirements.md:18-19` says the flaky `fail` finding lacks `project`, so it is never rerun. It has `project: b.project`
at HEAD and on origin/main (`git show HEAD:scripts/e2e-baseline-compare.ts`, line 359). `selectCandidates`
(`scripts/e2e-confirm.ts:65`) therefore already selects it, and main already reruns it with one worker (#1382).
- One failed run does not gate by itself today: the test must fail again in the isolated rerun.
- The rejected alternative in `plan.md:18-20` ("keep fail, add project") is the current behaviour. `pitfalls.md:15` repeats it.
- After the diff, flaky failures are `warn`, so they are never selected. CI passes one report, so the flaky `fail`
  branch is unreachable there. A deterministic regression in any of the 66 flaky entries goes green.

Fix: correct both docs and get the owner to decide on the true premise. Either drop the comparator change and report
criterion 0 as already covered or stale, or keep flaky failures selectable and downgrade only the unconfirmed ones
(needs a signal from `e2e-confirm` to the comparator).

## Concerns

- C1. The new FL1c locks in that skipped `pass` serial siblings of a flaky root are dropped as `cascade` although the
  root no longer gates (`countedRootGroups` still counts `flaky`). This contradicts the comment above `classifyRun`'s skip rule.
- C2. The comment above `evaluateSpecsMissingFromBaseline` still says flaky specs "already gate on the final status". Now false in CI.
- C3. The plan records no verification: no comparator jest run, no 3/3 run for criterion 1, no hardFail run, and no
  report excerpt for tasks 4 and 5. The "28 Build runs" claim was not checked by this review.
- C4. hardFail test: each timeout is under the 30 s per-test limit, but navigation/list waits (15 s + 15 s) plus
  `Connected` (15 s), banner (15 s) and reconnect (8 s) can exceed it, so a slow run reports a test timeout.
  The banner raise to 15 s only meets the criterion text; per `pitfalls.md` it is not the fix.

## Checked, no issue found

- `gotoHome` loop: only `w` and `n` register sequences, so `> 1` means both. `getTree` is memoized on open/path/version
  and the registry has no subscribe, as the plan says.
- Leader/Escape interplay: `count()` does not wait, but a late render self-corrects on the next iteration (the leader
  toggles the bar closed, Escape on a closed bar passes through). 10 s `toPass` fits the 30 s budget.
- `getByText('Connected', { exact: true })`: one local terminal pane is mounted in this test, and the other source
  (`RemoteConnectionIndicator`) renders only for remote sessions. It would turn strict-mode ambiguous if a second pane mounted.
- Waiting for `Connected` addresses the cause `pitfalls.md` infers (banner needs `hasEverConnectedRef`). Not reproduced.

## Resolution (coordinator)

Blocker accepted: the finding does carry `project`. Fixed by keeping the `warn` while selecting it for
the rerun (plan task 1), and by correcting requirements.md and plan.md. `research/pitfalls.md` predates
the fix. Re-verified by tests FC1/FC2, not by a second review round.
