# Requirements: a11y-wcag-214-queue-shortcuts

## Background

The review queue's `]`, `[` and `?` shortcuts are registered as window-level keydown listeners.
Under WCAG 2.1.4 (Character Key Shortcuts, Level A), a single-character or punctuation shortcut
must meet at least one of three conditions: (1) the user can turn it off, (2) the user can remap
it to include a modifier, or (3) it fires only when the UI component that owns the shortcut has
focus. Currently none of these conditions is met.

Sources:
- `project_plans/review-queue-revamp/design/mockups/r4-final/spec.md` section 3 item 9 (line 49)
  and section 7 owner item 8 (line 105) — both explicitly flag this as an OPEN owner decision.
- `project_plans/review-queue-revamp/implementation/findings-4.6a-shortcut-audit.md` — confirms
  `]`/`[`/`?` are window-level.
- `web-app/src/components/sessions/queue/useQueueDenseKeys.ts` — the dense-mode handler that
  registers the three keys on `window` in capture phase.
- `web-app/src/lib/hooks/useReviewQueueNavigation.ts` — the legacy-mode handler that registers
  `]`/`[` on `window`.
- `web-app/src/components/layout/CockpitShell.tsx` — registers `[` and `?` as global shortcuts
  (cockpit overlay and drawer toggle); `useQueueDenseKeys` claims the events on this route so
  the cockpit handlers do not double-fire, but the cockpit registrations still apply site-wide.

`j`/`k` are row-scoped (registered on the row button elements, not the window) and are already
compliant. `Ctrl/Cmd+Z` already requires a modifier and is compliant. This item is strictly about
`]`, `[`, and `?`.

## Scope

Add a user-visible control that satisfies WCAG 2.1.4 for all three single-character shortcuts in
both the dense and legacy review-queue modes, without breaking existing shortcut behaviour for
users who do not opt out.

The spec identified three candidate approaches (owner decision required before implementation):

1. **Off switch (recommended)** — add a toggle in Settings > Keyboard shortcuts: "Enable
   single-character shortcuts" (default on). When off, `]`, `[` and `?` on the queue page do
   not fire. The toggle applies globally (not just to the queue), consistent with the existing
   leader-key setting.
2. **Modifier requirement** — remap `]`/`[`/`?` to require a modifier (e.g., `Alt+]` / `Alt+[`
   / `Alt+?`). This breaks existing muscle memory and changes the documented key map; likely a
   larger change with a migration path.
3. **Focus-scoped** — fire only when the queue panel or a queue row has focus. Requires reliable
   focus detection on a panel that contains a terminal frame, which is harder to get right and
   may not hold up under AT modes.

Approach 1 is the lowest-risk path that meets the criterion and preserves the default experience.
An owner decision is a prerequisite before coding starts; this plan is written against approach 1
with notes where approaches 2/3 diverge.

## Out of Scope

- `a`/`d`/`s`/`t` bare-letter bindings (not yet bound; will need WCAG 2.1.4 treatment before
  they are added)
- Escape behavior on focused button (spec item 9 second sentence — a separate issue)
- Other WCAG criteria not related to character key shortcuts
- Settings persistence backend changes beyond localStorage (the existing leader-key setting uses
  localStorage; the same pattern applies here)

## Acceptance Criteria

1. A "Enable single-character shortcuts" toggle exists in Settings > Keyboard shortcuts, with
   default value `true` (on). The setting persists in `localStorage` across page reloads.
2. When the toggle is `false`, pressing `]`, `[`, or `?` on the review queue does not trigger
   any queue action, does not toggle the nav drawer, and does not open any shortcut overlay.
3. When the toggle is `true`, `]`/`[`/`?` behave exactly as before this change (no regression).
4. The toggle's current state (on/off) is announced to assistive technology when it changes
   (use a live region or rely on the native `role="switch"` checked state).
5. The `QueueShortcutHelp` overlay (`queueKeyMap.ts`, `QueueShortcutHelp.tsx`) includes a note
   that single-character shortcuts can be disabled in Settings when the toggle is `true`.
6. The cockpit-level `[` and `?` registrations in `CockpitShell.tsx` are also suppressed when
   the toggle is `false` (they fire site-wide, not just on the queue route).
7. `useReviewQueueNavigation.ts` (legacy path) reads the same toggle so the legacy queue mode
   is also covered.
8. A unit test for the toggle hook verifies: (a) with toggle on, the key fires; (b) with toggle
   off, the key does not fire.
9. `make quick-check` passes (build + test + lint).
10. The Axe Core CI sweep (`tests/e2e/a11y-route-sweep.spec.ts`) does not add a new violation
    for the `/review-queue` route.
