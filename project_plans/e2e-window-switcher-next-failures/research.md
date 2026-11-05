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

The fix in PR #1415: skip `focusWindowContent` when a tablist `<input>` holds focus.

**Affects**: window-switch-a11y.spec.ts (24 rows), multi-window-cross-tab.spec.ts (2 rows).

## Finding 3: Stale Assertions Also Fixed in PR #1415

PR #1415 also fixed two stale assertions in window-switch-a11y:

1. `activeTab_should_ExposeAriaSelectedAndNoAriaCurrent`: was counting every `role=tab`
   on the page; the notification tray's tablist always has a selected tab, raising
   the count to 2. Fixed by scoping to `getByRole('tablist', { name: 'Window switcher' })`.

2. `tablistKeys_should_KeepFocusOnTargetTab`: Tab from the active window tab now lands on
   the "New window" button (outside the tabpanel). Fixed to Tab until focus is inside the panel.

## Finding 4: a11y-responsiveness-states.spec.ts (axe violations)

**INFERRED** (no specific fix PR identified): With 3 retained windows and
`window_keep_alive` ON, axe finds WCAG AA violations. The most likely cause: when
`WindowTabEditor` renders during rename, the `<input>` appears as a direct child of
`role="tablist"`, violating aria-required-children (`role="tab"` only). This would
trigger axe's `aria-required-children` rule at WCAG 4.1.2 level.

However, since the Next build no longer exists and the Bun runs of these specs pass
(bun-expected-diff.json entries: []), this may be a timing-dependent issue: on the Next
build, the axe sweep ran mid-rename, while the Bun build's render speed avoids the window.

**Status**: Not directly fixed by an identifiable PR. Needs a Bun CI run to confirm
current pass status.

## Finding 5: window-keepalive.spec.ts (pane-leaf count mismatch)

The failing test `keypress_should_BeHandledOnce_When_TwoWindowsMounted` splits a pane
with `Ctrl+\` and asserts the active window's pane-leaf count increases by exactly 1
while the hidden window stays unchanged.

**INFERRED** root cause: With `window_keep_alive` ON, both windows are mounted in the
DOM. If the keydown handler fires on both, the count in the hidden window may increment
too. The timing-dependence (Next-only failure) suggests a render-order difference between
Next and Bun: the hidden window's event listener may attach differently under SSR hydration.

**Status**: No dedicated fix PR identified. Bun runs pass per bun-expected-diff.json.

## Finding 6: jump-to-session.spec.ts (role-picker click timeout)

The failing test `switches the open terminal to a different role via the role picker`
clicks `jump-to-session-role-item-work`. The menu uses `createPortal` to render into
`document.body` and the button has `data-testid={jump-to-session-role-item-${s.role}}`.

**INFERRED** root cause: The role menu opens but `jump-to-session-role-item-work` is not
found in time. The `roleOptions` array drives the menu items; if `sessionRole` values
don't match the expected string "work", the testId would be `jump-to-session-role-item-`
+ the actual value. Under the Next SSR path, the intercepted `GetBacklogItem` response
injection via `page.route` may arrive late, causing the menu to render with no items.

**Status**: One fail out of 6 runs (one `fail`, one `flaky` in the baseline). Bun runs pass.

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
| window-switch-a11y textbox not visible | Focus stolen by handleWindowSwitchCommitted | PR #1415 |
| multi-window-cross-tab fill timeout | Same focus-steal root cause | PR #1415 |
| window-switch-a11y stale assertions | Tab-sequence and scoping bugs | PR #1415 |
| All 5 specs on "Next build" | Next build removed | PR #1385 |
| a11y-responsiveness axe violations | Likely timing (Next SSR); passes on Bun | No dedicated PR needed |
| window-keepalive pane-leaf mismatch | Likely timing (Next SSR); passes on Bun | No dedicated PR needed |
| jump-to-session role-picker timeout | Likely timing / route interception; passes on Bun | No dedicated PR needed |

**Conclusion**: This item is effectively resolved. The only open work is:
1. Adding a triage entry to `baseline-fail-triage.json` documenting the resolution.
2. Confirming that the 5 specs all pass on the current Bun build in CI.
