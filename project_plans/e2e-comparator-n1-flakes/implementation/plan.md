# Implementation Plan: e2e-comparator-n1-flakes

**Date**: 2026-12-12. **Status**: Ready for validation. **ADRs**: None.

Decision: option A in `../requirements.md`. The comparator change on this branch fails open, and the
strict variant changes nothing in CI, so the branch ships no comparator change.

## Tasks

1. **Drop the comparator change.** Restore `scripts/e2e-baseline-compare.ts`, `scripts/e2e-confirm.ts`,
   `tests/e2e/baseline/e2e-baseline-compare.test.ts` and `e2e-confirm.test.ts` to `origin/main`.
2. **Pin why criterion 0 is covered.** Add to `e2e-confirm.test.ts`: a baseline-`flaky` hard failure is
   selected; after the rerun the gate exits 0 if it passed, 1 if it failed again, 1 if it was not reached.
   These characterize `main`; a mutation check shows they can fail.
3. **Keep the spec edits** already on the branch: `leader-command-bar.spec.ts`,
   `terminal-resync-banner.spec.ts`, and the `data-testid` in `TerminalOutput.tsx`.
4. **Collect CI evidence.** Read `report.json` from `workflow_dispatch` runs of `build.yml` on this
   branch, for the criteria 1, 2 and 4 tests in both Chromium projects. PR runs skip the comparator.
5. **Ship** a draft PR with `Fixes https://github.com/tstapler/stapler-squad/issues/1187`, saying that
   criteria 0, 3, 5, 6 are not met as written and 7 is unverified.

## Not in this change

- An open command bar does not re-render on a late command registration (product bug the spec works around).
- A terminal that hard-fails before its first message shows no Retry button.
- `backlog-group-by-repository` (`chromium-dom`) flakes under load; the rerun absorbs it.
- A serial `flaky` root that passes the rerun leaves skipped `pass` siblings failing (also on `main`).

Migration, observability, risk control: N/A (complexity 1; revert the commit).
