# Research: e2e-window-switcher-next-failures

## Baseline Context

- **Baseline commit**: `961107063` (Oct 29 2026)
- **Current HEAD**: `c2ee13e98` (Nov 4 2026, PR #1432)
- **Next baseline**: `tests/e2e/baseline/next-e2e-baseline.json` — 2693 specs, 357 fail, 78 flaky
- **Bun diff**: `tests/e2e/baseline/bun-expected-diff.json` — entries: [] (all 5 specs pass on Bun)

VERIFIED from `bun-expected-diff.json`: these failures are **Next-only** at baseline capture time.

## Finding 1: Next.js Build Removed (PR #1385)

**VERIFIED** via `git log`:

```
c10cb7ebb refactor(web-app): remove Next.js and the WEB_BUILD dual-build seam (#1385)
```

PR #1385 landed on Nov 1 2026 — AFTER the baseline was captured (Oct 29 2026) but BEFORE
current HEAD. The PR removed `next.config.ts`, all `layout.tsx` files, `next-env.d.ts`,
the WEB_BUILD switch from the Makefile, and the `e2e-next` CI job entirely.

**Consequence**: The "CI Next build" this item describes no longer exists. There is no CI
job that could reproduce these failures on current HEAD.

## Finding 2: Root Cause of Textbox-Visibility Failures (PR #1415)

**VERIFIED** via `git log` and the PR #1415 commit message:

```
0e10b865c test(e2e): fix stale window-switch-a11y assertions (#1415)
```

The commit message contains a detailed root-cause description:

> Double-clicking an inactive window tab switches to it first;
> `handleWindowSwitchCommitted` then focused the pane content, blurring the rename
> input, whose `onBlur` commits and unmounts it. Measured with a focus probe: FOCUSOUT
> on the input came from `focusWindowContent` via `handleWindowSwitchCommitted`.
> Playwright saw 'element was detached from the DOM' on fill/press, failing
> window-switch-a11y and multi-window-cross-tab in CI intermittently (timing of the
> switch commit) and locally every time. Skip the pane focus when a tablist input
> holds focus.

**Mechanism**: `WindowTabStripPage.renameTab()` double-clicks an *inactive* tab.
`onDoubleClick` on `WindowTabButton` calls `onBeginEdit` (sets `editingId`), but the
click also triggers `onSwitch`. `handleWindowSwitchCommitted` (in the page component)
calls `focusWindowContent`, which moves focus to the pane — blurring the just-opened
input, whose `onBlur` calls `commitRename`, which sets `editingId = null`, unmounting
the editor. Playwright's subsequent `getByRole('textbox')` sees no visible textbox.

The fix, merged as PR #1413 (`60a59ec20`; #1415 repeats the description): skip `focusWindowContent` when a tablist `<input>` holds focus.

**Affects**: window-switch-a11y.spec.ts (24 rows), multi-window-cross-tab.spec.ts (2 rows).

## Finding 3: Stale Assertions Also Fixed in PR #1415

PR #1415 also fixed two stale assertions in window-switch-a11y:

1. `activeTab_should_ExposeAriaSelectedAndNoAriaCurrent`: was counting every `role=tab`
   on the page; the notification tray's tablist always has a selected tab, raising
   the count to 2. Fixed by scoping to `getByRole('tablist', { name: 'Window switcher' })`.

2. `tablistKeys_should_KeepFocusOnTargetTab`: Tab from the active window tab now lands on
   the "New window" button (outside the tabpanel). Fixed to Tab until focus is inside the panel.

## Findings 4-6 (from the original job logs)

VERIFIED from `gh run view <run> --log` for 40815236216, 40818033842 and 40818036314: the a11y, keepalive and
jump-to-session tests failed on the **Bun** shards of the same runs as on the Next shards, so none was Next-specific.

- **a11y-responsiveness-states**: axe `nested-interactive` (the close `<button>` inside each `role="tab"`), on both
  builds. Fixed in this PR.
- **window-keepalive**: pane count stayed 2 after Ctrl+backslash. The click landed on a session row in the pane body,
  whose keyboard context ignores the shortcut. Fixed by `ada87345b`. A second, later failure of the same test (hover
  preview over the pane header, runs 52017501055 and 52143599653) is fixed in this PR.
- **jump-to-session**: `locator.click` timeout, "element is outside of the viewport" for the role menu item. INFERRED
  fixed by `b9d3fe68e` (keeps the role menu on screen); the test passes on current main.

## Finding 7: CI reports and two further races (verified against downloaded `e2e-full-report` JSON)

| Run | Commit | Five specs on chromium / chromium-dom |
|---|---|---|
| 52017501055 (main) | `a1ba86978` | a11y axeSweep and keepalive fail; two window-switch-a11y tests flaky |
| 52143599653 (main) | merge of #2266 | a11y axeSweep and keepalive fail |
| 52024850124 (this branch) | `2738c91ff` | all pass; `leaderKey_should_Disarm` flaky on chromium-dom |

Both ReducedMotion tests are `expected` on both projects in all three runs.

- **keyboardOnlyFlow** (line 129, `Received: null`, as in run 52017501055): the seeding click moves focus into the
  pane only after the URL commit, which can land after the test focuses a tab. Forced with a repeated switch, 8x CPU
  throttle and a 1 s delay after `.focus()`: 30/30 fail without the wait, 30/30 pass with it.
- **leaderKey_should_Disarm**: `fastForward(4000)` can return before the command bar's idle close renders (bar still
  in the DOM in 2 of 30 runs at 8x throttle), so `2` can reach an open bar. The final failure was not reproduced
  locally; the cause of the CI flake is inferred from that window.

## Component Architecture Note

`WindowTabStrip.tsx` renders `WindowTabEditor` (an `<input>`) inside `role="tablist"`.
This violates ARIA aria-required-children (tablist → tab). Chromium's accessibility
tree may suppress non-tab children inside a tablist from role-based queries. However,
Playwright's `getByRole('textbox')` queries the DOM directly when the element has the
native `<input>` role — ARIA suppression alone does not explain the "not visible" failure.
The real mechanism is the focus-stealing described in Finding 2.

A longer-term fix would move the editor outside the tablist DOM (e.g., overlay it via
absolute positioning or a portal), but that is beyond the scope of this item.

## Already-Resolved Status

| Failure | Root cause | Fixed by |
|---|---|---|
| window-switch-a11y textbox not visible | Focus stolen by handleWindowSwitchCommitted | PR #1413 |
| multi-window-cross-tab fill timeout | Same focus-steal root cause | PR #1413 |
| window-switch-a11y stale assertions | Tab-sequence and scoping bugs | PR #1415 |
| All 5 specs on "Next build" | Next build removed | PR #1385 |
| a11y-responsiveness axe violations | Real nested-interactive violation | This item |
| window-keepalive pane count (as filed) | Click landed in the pane body | `ada87345b` |
| window-keepalive click timeout (later) | Hover preview covers pane header | This item |
| jump-to-session role-picker timeout | Role menu outside the viewport | `b9d3fe68e` (inferred) |

**Remaining work**: fix the two live failures, then add the triage entry and update the four baseline rows.
