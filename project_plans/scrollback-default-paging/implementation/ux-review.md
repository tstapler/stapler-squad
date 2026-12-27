# UX Design Review: scrollback-default-paging
**Date**: 2026-11-19
**Verdict**: BLOCKED

---

## Flows with No Exit Path or Missing Error States

- [ ] **Settings > Appearance — save failure** — `handleSelect` in `ScrollModeSetting` (Task 2.3.1a) wraps `updateGlobalDefaults` in a `try/finally` but has no `catch` block and no user-visible feedback on failure. If the RPC errors, `setSaving(false)` runs, `setCurrent` is never called, and the selection silently reverts with no explanation. The user cannot distinguish a successful no-op from a save that was silently dropped. Required: a visible error state (inline error text, or a `severity="error"` `SystemBanner`) when the write fails.

- [ ] **Settings > Appearance — keyboard navigation broken** — The plan renders `<button role="radio">` elements inside a `role="radiogroup"`. Unlike native `<input type="radio">`, buttons do not receive browser-native arrow-key cycling or roving-tabindex management. ux.md §6 explicitly requires "Arrow keys cycle within the group" and Tab entering only the selected option. Without explicit `onKeyDown` arrow-key handlers and `tabindex="0"` / `tabindex="-1"` roving management, keyboard-only users must Tab through all three buttons individually and get no arrow-key cycle, breaking the radio-group contract. This diverges from both `InputModeSetting.tsx` (which uses `<input type="radio">`) and the WCAG 2.1 Authoring Practices for radiogroup.

- [ ] **Multi-viewer degraded state — inline message absent** — ux.md §5 explicitly recommends: "For `MULTIPLE_VIEWERS`, show a brief inline message in `ScrollLoadingPill` style: 'Viewing from multiple browsers — using terminal history instead.'" The plan (Story 1.1.1) instead silences the failure entirely, treating it the same as `ScrollGateNoCapability`. The plan glossary entry calls this "must silently fall back to tmux-native, not produce a BLOCKED toast" — but ux.md recommends a `ScrollLoadingPill`-style inline indicator, which is not a toast and not a block. The degraded state is now invisible to the user, who sees scroll behavior change without explanation when a second tab is opened.

---

## Concerns

- [ ] **Settings > Appearance — immediate effect broken when localStorage has a prior override** — `handleSelect` calls `scrollSettings.setServerDefault(value)` after a successful save (Task 2.3.1a). `setServerDefault` is explicitly designed to lose to an existing localStorage value (Story 2.1.1 ACs: "When `localStorage` has `tui` explicitly set, `setServerDefault("local")` does not change `getOverride()`"). A user who previously set an override via the mobile `ScrollModeChip` and then uses Settings to change it will see the UI update (via `setCurrent`) but the actual scroll routing will not change until the next page load or localStorage clear. The correct call at the Settings save site is `scrollSettings.setOverride(value)` (or `clearOverride()` followed by `setServerDefault(value)`) so the in-session behavior changes immediately, consistent with the "changes apply immediately" contract inherited from `InputModeSetting.tsx`.

- [ ] **Settings > Appearance — `aria-describedby` pattern absent** — ux.md §6 requires "Per-option description paragraphs linked via `aria-describedby` on each radio." The plan embeds the description text inside each `<button>` as a `<span className={optionDescription}>` child. This is accessible (screen readers read it as button content) but diverges from the stated pattern and from `InputModeSetting.tsx`, where descriptions are distinct `<p>` elements linked via `aria-describedby`. The divergence is minor in practice but inconsistent with the codebase pattern and with ux.md's explicit requirement.

- [ ] **Settings > Appearance — live-region announcer missing** — ux.md §6 requires "a live-region announcer (`role="status" aria-live="polite"`) that fires `{label} selected` on change." The plan's `ScrollModeSetting` omits this. `aria-checked` state changes are communicated by some assistive technologies, but a dedicated live-region announcement is the reliable, cross-AT pattern and is required by the accessibility spec in ux.md.

- [ ] **Settings > Appearance — `<button role="radio">` diverges from `InputModeSetting.tsx` pattern** — ux.md §2 says "Follow the `InputModeSetting` card pattern exactly." ux.md's own description of `InputModeSetting.tsx` states it uses "One `<label>` per option containing a hidden `<input type="radio">` and visible text." The plan substitutes `<button role="radio">` throughout. Beyond the keyboard-nav consequence (above), this creates a visual and DOM inconsistency between scroll-mode and input-mode settings rendered on the same Settings > Appearance page. The plan should either use `<input type="radio">` with labels (matching the existing component) or document why the deviation is intentional.

---

## Nitpicks

- `shouldShow()` in `ScrollPagingUpgradeBanner` only reads `localStorage` for `SCROLL_OVERRIDE_KEY`. A user who set their preference directly in `config.json` (server-side) but has no matching `localStorage` value will still see the banner, even though they made a deliberate choice. Cross-referencing the server's `scrollMode` via `useServerScrollDefault` output (which is already fetched by `RootShell`) would be more accurate.

- The upgrade banner has no path to auto-dismiss after the user confirms their preference via Settings. A user who clicks "Go to Settings", selects a mode, and navigates back will still see the banner unless they explicitly clicked "Got it" before leaving. Consider dismissing the banner automatically when `scrollSettings` registers any `setServerDefault` or `setOverride` write that is not the initial seed.

- Story 2.4.1 `shouldShow()` uses `typeof localStorage === "undefined"` as the SSR guard (returns `false`). This is correct. Worth noting that `useState(() => shouldShow())` runs only on the client in a `"use client"` component, so the guard is a belt-and-suspenders defensive check — not a problem, just a minor belt.

- The `icon="ℹ"` prop on `SystemBanner` in Task 2.4.1a should be verified against the actual `SystemBanner` component API; `TmuxVersionMismatchBanner` presumably sets severity-derived icons rather than passing a raw character. If the prop is unrecognised it is silently ignored.

## Re-Review Pass 1 (2026-11-19)
**Verdict**: RESOLVED

Flow 1 (save error): RESOLVED
Flow 2 (keyboard nav): RESOLVED
Flow 3 (MULTIPLE_VIEWERS): RESOLVED
