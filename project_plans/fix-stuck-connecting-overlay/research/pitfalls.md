# Pitfalls Research: fix-stuck-connecting-overlay

## Known Pitfalls

### 1. ResizeObserver Behavior Differs Across Browsers for Hidden Elements
`hidden` attribute behavior with `ResizeObserver` is not standardized. Chrome: observer goes silent. Firefox: may fire with zero dimensions. Safari: varies by version. Any fix that assumes "ResizeObserver won't fire for hidden elements" is cross-browser correct should be verified, because the behavior is implementation-dependent. If Option B (defer connection) is chosen, this uncertainty must be tested.

### 2. `active` Prop Transitions Must Be Tested (Window Switching)
When a user switches from Window A to Window B, `active` flips on Window B and off on Window A. If `ConnectingPlaceholder` only reads `active` at render time (which it does via React props), this transition is handled automatically. But if any internal ref or debounce delay is introduced, the overlay might be suppressed momentarily after activation — causing a "flash of no overlay then overlay" effect.

**Mitigation**: Keep the guard a pure function of the `active` prop; no debounce or delay.

### 3. Split-Pane Windows: Some Sessions Connected, Some Not
A window with two session-detail panes: one connected (warm), one cold (not yet connected). If the overlay is suppressed for `active=false`, then shown for `active=true`, it will cover both panes — including the already-connected one, unless `ConnectingPlaceholder` properly hides individual items and only covers the specific sub-pane that's loading.

Checking `ConnectingPlaceholder` behavior: it renders one `placeholderItem` per pending session, laid out as flex children. Each `placeholderItem` has `flex: 1` — so if only one of two sessions is pending, the overlay covers HALF the window. This is acceptable — the connected session remains visible in the other half. No issue here, but it's worth noting.

### 4. The Fix Must Not Break the Brief "Connecting..." Flash for Active Windows
Acceptance Criteria #5 says the brief connecting flash for the ACTIVE window must be preserved. The fix must not suppress the overlay when `active=true`. This is straightforward (guard only fires when `!active`) but must be verified in tests.

### 5. `useConnectingAnnouncements` Already Has an `active` Guard — Don't Duplicate Logic
`useConnectingAnnouncements` correctly returns early if `!active`. If the visual overlay is also gated on `active`, the two behaviors are consistent. However, if the gating logic is duplicated in multiple places, they can drift. The recommended approach is to gate at the `ConnectingPlaceholder` level (single responsibility), not inside `page.tsx`'s `connectingSessionsFor`.

### 6. Stale `warmRef` After Server Restart
After a server restart, all existing pool entries are still marked warm (`warmRef.current = true` from the previous session). When the terminal reconnects, `isLoadingInitialContent` starts false (warm), so the reconnect attempt skips the overlay entirely. This is CORRECT behavior — reconnects don't show the placeholder. But if someone confuses this with the stuck-overlay bug, they might introduce an unnecessary reset of `warmRef`. Don't reset `warmRef` on reconnect.

### 7. `clearTerminalConnectionStatus` on Unmount
When a `TerminalOutput` unmounts (cleanup effect line 902), it calls `clearTerminalConnectionStatus(effectiveSessionId)`. This removes the entry from the Map and notifies listeners. If the window is quickly re-mounted (e.g. rapid navigation), the status briefly defaults back to "connecting". This is a pre-existing timing edge case, not introduced by this fix.

### 8. Mobile Remote Access: Touch-Switching Windows
On mobile (`:8444`), users switch windows via touch/swipe. When `active` changes rapidly (e.g. swipe-dismiss then reopen), the overlay must appear/disappear cleanly without flicker. React's render batching should handle this but should be manually tested on mobile.

## Risk Assessment

| Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|
| Overlay suppressed on newly-active window | Low | High | Pure prop-based guard, no delay |
| Split-pane partial overlay looks wrong | Low | Medium | Existing flex layout handles it |
| Cross-browser ResizeObserver differences | Medium | Low (Option A doesn't rely on this) | Use Option A, avoid Option B |
| Test gap: missing test for `active=false` suppression | Medium | Medium | Add unit test for ConnectingPlaceholder with active=false |
