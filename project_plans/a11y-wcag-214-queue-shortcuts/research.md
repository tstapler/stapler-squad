# Research: a11y-wcag-214-queue-shortcuts

## 1. WCAG 2.1.4 Criterion (verified)

WCAG 2.1.4 "Character Key Shortcuts" (Level A):
> If a keyboard shortcut is implemented in content using only letter (including upper- and
> lower-case letters), punctuation, number, or symbol characters, then at least one of the
> following is true:
> - **Turn off.** A mechanism is available to turn the shortcut off.
> - **Remap.** A mechanism is available to remap the shortcut to include one or more non-printable
>   keyboard keys (e.g., Ctrl, Alt).
> - **Active only on focus.** The keyboard shortcut for a user interface component is only
>   active when that component has focus.

`]`, `[`, and `?` are all punctuation/symbol characters. All three paths are compliant; only
one must be true. The existing `j`/`k` roving-tabindex bindings fire only on the focused row
element (path 3, already compliant). `Ctrl/Cmd+Z` requires a modifier (path 2, already
compliant).

## 2. Existing shortcut infrastructure (verified by reading source)

| File | Role |
|---|---|
| `web-app/src/lib/shortcuts/shortcutRegistry.ts` | Singleton `registry`; `document.addEventListener("keydown")`; dispatches by context via `data-context` attribute |
| `web-app/src/lib/shortcuts/useShortcut.ts` | React hook wrapping `registry.register(id, shortcut)` |
| `web-app/src/lib/shortcuts/leaderConfig.ts` | localStorage-backed leader-key setting (`getLeaderConfig`/`setLeaderConfig`); fires `LEADER_CONFIG_EVENT` custom event |
| `web-app/src/app/settings/KeyboardShortcutsTab.tsx` | Settings UI; renders `LeaderKeySetting` component and all registered shortcuts by context |
| `web-app/src/components/sessions/queue/useQueueDenseKeys.ts` | Dense-mode `window.addEventListener` (capture phase) for `]`/`[`/`?`; calls `claimKeyEvent` to prevent double-fire with cockpit handlers |
| `web-app/src/lib/hooks/useReviewQueueNavigation.ts` | Legacy-mode `window.addEventListener` for `]`/`[` |
| `web-app/src/components/layout/CockpitShell.tsx` | `useShortcut("nav:toggle-drawer", { key: "[" })` and `useShortcut("shortcuts:open", { key: "?" })` — global, site-wide |

The leader-key setting (`leaderConfig.ts`) is the best prior art for this feature:
- Stored as JSON in `localStorage` under a fixed key
- A custom DOM event (`LEADER_CONFIG_EVENT`) notifies subscribers on change
- The setting's React state is initialized with `useState(getLeaderConfig)` to avoid hydration mismatch

The same pattern should be used for the single-character shortcut toggle:
- `localStorage` key (e.g., `ssq:shortcuts:single-char-enabled`), default `true`
- Synchronous getter `getSingleCharEnabled(): boolean`
- Setter `setSingleCharEnabled(v: boolean)` that writes to localStorage and fires a custom event
- Consumers subscribe to the event (or poll via `useState(getSingleCharEnabled)`)

## 3. Affected call sites (verified by reading source)

Three call sites must check the toggle:

1. **`useQueueDenseKeys.ts`** (dense mode): `window.addEventListener` on `keydown` capture;
   already has an `enabled` prop and an `isTypingTarget` guard. Add a check at the top of
   `onKey` or as a gate on `onStep`/`toggle` calls.

2. **`useReviewQueueNavigation.ts`** (legacy mode): `window.addEventListener` on `keydown`
   bubble; handled via `enableKeyboardShortcuts` prop (already exists). The mount-level guard
   (`if (!enableKeyboardShortcuts) return`) is the right place to integrate — the toggle can be
   read as an additional condition.

3. **`CockpitShell.tsx`** (global `[` and `?`): Uses `useShortcut` to register with the
   singleton `registry`. Two options:
   - Pass `enabled = singleCharEnabled` to `useShortcut` (the hook already supports `enabled`).
   - Skip registration when off.
   The first is cleaner. `useShortcut(id, shortcut, singleCharEnabled)` deregisters cleanly on
   change.

## 4. Settings UI integration (verified by reading source)

`KeyboardShortcutsTab.tsx` already has a `LeaderKeySetting` section component. A new
`SingleCharShortcutSetting` section component alongside it would follow the same pattern:
- A labeled toggle/checkbox
- Description text explaining WCAG 2.1.4 and linking to the help docs
- No backend change needed (localStorage only)

The settings page renders in `web-app/src/app/settings/page.tsx`; `KeyboardShortcutsTab` is
already rendered there. No new route is needed.

## 5. `QueueShortcutHelp` overlay (verified by reading source)

`QueueShortcutHelp.tsx` renders `DENSE_KEY_MAP` entries and a `helpNote` paragraph. A second
paragraph (or addition to the existing one) pointing to Settings when the shortcuts are enabled
satisfies AC 5. It should be conditional: only shown when single-char shortcuts are on (the
user does not need a "you can disable this in settings" note if they already turned them off).

## 6. Testing gaps identified

- `useQueueDenseKeys.test.tsx` exists but its test coverage for the disabled case needs
  verification.
- `useReviewQueueNavigation.ts` has no visible dedicated test file; the hook is exercised via
  integration tests only.
- AC 10 (Axe sweep non-regression) requires verifying that the toggle's rendered control
  is itself accessible (label, checked state, role).

## 7. Approach comparison

| Approach | Effort | UX impact | Compliance |
|---|---|---|---|
| Off switch (approach 1) | ~3 days | Default unchanged; AT users opt out | Meets WCAG 2.1.4 turn-off path |
| Modifier remap (approach 2) | ~5 days + doc update + migration | Breaking for existing keyboard users | Meets WCAG 2.1.4 remap path |
| Focus-scoped (approach 3) | ~4 days (reliable focus detection is hard) | Unexpected loss of shortcut if focus drifts | Meets WCAG 2.1.4 active-on-focus path |

Approach 1 is recommended (matches owner description in item 8: "remap, modifier, or add a
setting to turn them off").
