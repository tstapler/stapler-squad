# Findings 4.6a: shortcut bindings on the review-queue route (grep audit)

Date: 2026-12-17. Base: branch `rq-dense` (from `stapler-squad-review-q-revamp` at `0aec078ef`). Method: `grep -rnE` over `web-app/src` (non-test files) for `key ===`, `useKeyboard(`, `useShortcut(`, `addEventListener("keydown"`, then the owning files opened. VERIFIED = line opened; the audit is a grep, so a binding built from a computed key string would be missed (INFERRED absent).

## Bindings that are live on `/review-queue`

| Key | Binder | Effect | Conflict with the revamp |
|---|---|---|---|
| `?` | `components/layout/CockpitShell.tsx:51` (`useShortcut("shortcuts:open")`, global) and `app/review-queue/page.tsx` (`useKeyboard({"?": ...})`, local help overlay) | Both fire on one keypress: the global shortcut overlay and the page's own help dialog | Existing double-open; Story 4.6f's `?` overlay must pick one owner |
| `[` | `CockpitShell.tsx:43` (`nav:toggle-drawer`, global) and `lib/hooks/useReviewQueueNavigation.ts` (window keydown: previous queue item, which also opens it via `onNavigate`) | Both fire on `[` | Existing; the queue's `[`/`]` pair collides with the drawer toggle. Resolve before documenting `[`/`]` in the R4 key map |
| `]` | `useReviewQueueNavigation.ts` only | Next queue item (opens it) | none |
| `Escape` | `app/review-queue/page.tsx` `useKeyboard` (closes help, else closes the detail) | | `useKeyboard` ignores events whose target is a `BUTTON`, `A` or `role="button"`, so Escape with a row focused does not reach it |
| `Enter` / `Shift+Enter` | Documented in the page's help overlay as "Approve / Deny pending request (when 1 approval visible)"; no handler found in `app/review-queue`, `ReviewQueuePanel.tsx`, `SessionDetail*.tsx`, `ApprovalDrawer.tsx` | Help text appears stale or the binding lives somewhere the grep did not reach (UNVERIFIED) | 4.6f must not advertise it until a binding is found or the help line is removed. Rows are buttons, so Enter on a focused row activates the row (`onOpen`) |
| `Ctrl/Cmd+A`, `Escape` | `components/sessions/SessionList.tsx:795-808` (select mode) | Mounted on the sessions page, not this route | none |

## Keys the revamp wants and their current state

| Key | State on the queue route | Note |
|---|---|---|
| `j` / `k` | Unbound on this route. Used by `app/history/page.tsx:280-289`, `components/sessions/DiffPane.tsx:80-81` (`context: "diff"`), the files viewer keymap, `commandBarState.ts:198-199` (inside the command bar only) | `useRovingRows` binds them on the row buttons only (handler on the row, so a terminal or input elsewhere never sees them) |
| `a` / `d` / `s` / `z` | `s` is `DiffPane.tsx:84` (`context: "diff"`); `z` only as `Ctrl+z` (`lib/pane/usePaneShortcuts.ts:228`, cockpit context); `a`/`d` unbound | Safe to bind on a focused row after the owner confirms the R4 key map; not done in this change |
| `ArrowUp/Down`, `Home/End` | Unbound on the route | Bound by `useRovingRows` on rows |

## Decisions for R4 / Story 4.6f (not made here)

1. Pick one owner for `?` (CockpitShell overlay vs the page help dialog).
2. Decide `[`/`]`: keep them for queue stepping (then stop CockpitShell's drawer toggle from firing on this route) or drop them from the key map.
3. Either bind Enter/Shift+Enter on a row's primary action or delete the stale help line.
