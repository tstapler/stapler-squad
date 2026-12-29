# Plan: e2e-window-switcher-next-failures

## Disposition (revised)

PRs #1385 and #1415 resolved the rename-textbox rows. Two specs still failed on current `main`.

1. `WindowTabStrip.tsx`: make the tab's "x" a pointer-only `aria-hidden` span; add a visually hidden
   "Close <current workspace>" button outside the tablist so screen readers keep a close control; declare
   `aria-keyshortcuts="Delete"`. Tradeoff: screen readers close only the current workspace (switch first).
2. `window-keepalive.spec.ts`: dismiss the hover preview before clicking the pane header
   (`WindowTabStripPage.dismissHoverPreview`).
3. Update the Jest and `accessibility.spec.ts` assertions that expected close buttons inside the tabs.
4. Flip the four baseline rows for the fixed tests to `pass`; add the triage entry.
5. `window-switch-a11y.spec.ts`: wait for pane focus before focusing a tab (`keyboardOnlyFlow`); wait for the
   command bar to open before advancing the clock and to close before pressing `2` (`leaderKey`).

Test-only for step 5; no product code changes. Rollback: revert the commit.
