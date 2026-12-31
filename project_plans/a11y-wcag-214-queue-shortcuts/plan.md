# Plan: a11y-wcag-214-queue-shortcuts

Owner decision required before implementation: confirm approach 1 (off switch) or choose 2/3.
This plan is written for approach 1.

## Architecture

### New module: `web-app/src/lib/shortcuts/singleCharConfig.ts`

Modelled on `leaderConfig.ts`. Provides:

```ts
export const SINGLE_CHAR_CONFIG_EVENT = "ssq:shortcuts:single-char-changed";
export function getSingleCharEnabled(): boolean   // reads localStorage, default true
export function setSingleCharEnabled(v: boolean): void  // writes + fires event
```

Stored under `localStorage` key `ssq:shortcuts:single-char-enabled`. Default `true` so the
existing experience is unchanged for all current users.

### New React hook: `useSingleCharEnabled(): boolean`

A thin wrapper:
```ts
export function useSingleCharEnabled(): boolean {
  const [enabled, setEnabled] = useState(getSingleCharEnabled);
  useEffect(() => {
    const sync = () => setEnabled(getSingleCharEnabled());
    window.addEventListener(SINGLE_CHAR_CONFIG_EVENT, sync);
    return () => window.removeEventListener(SINGLE_CHAR_CONFIG_EVENT, sync);
  }, []);
  return enabled;
}
```

### Consumer changes

**`useQueueDenseKeys.ts`** — add `singleCharEnabled: boolean` to `Options`; gate the handler:
```ts
if (!singleCharEnabled) return; // before the key checks
```

**`useReviewQueueNavigation.ts`** — the hook already has `enableKeyboardShortcuts?: boolean`;
read `getSingleCharEnabled()` at the hook's call site and AND it into that prop, or add an
internal `useState` subscription (the hook is used in legacy mode only, so the simpler
pass-through is fine).

**`CockpitShell.tsx`** — pass `useSingleCharEnabled()` to both `useShortcut` calls:
```ts
const singleCharEnabled = useSingleCharEnabled();
useShortcut("nav:toggle-drawer", { ... }, singleCharEnabled);
useShortcut("shortcuts:open",    { ... }, singleCharEnabled);
useShortcut("shortcuts:open-meta", { ... }); // has modifier — always enabled
```

**`QueueShortcutHelp.tsx`** — when `useSingleCharEnabled()` is `true`, append:
> "Single-character shortcuts can be turned off in Settings > Keyboard shortcuts."

### Settings UI: `KeyboardShortcutsTab.tsx`

Add a `SingleCharShortcutSetting` section above or below `LeaderKeySetting`:

```tsx
function SingleCharShortcutSetting() {
  const [enabled, setEnabled] = useState(getSingleCharEnabled);
  useEffect(() => { /* subscribe to SINGLE_CHAR_CONFIG_EVENT */ }, []);
  return (
    <section>
      <h3>Single-character shortcuts</h3>
      <label>
        <input
          type="checkbox"
          role="switch"
          checked={enabled}
          onChange={(e) => setSingleCharEnabled(e.target.checked)}
          data-shortcuts="keep"
        />
        Enable shortcuts triggered by a single key (], [, ?)
      </label>
      <p>
        WCAG 2.1.4 requires that single-character shortcuts can be turned off.
        Disabling this does not affect modifier-based shortcuts (e.g. Ctrl+Z).
      </p>
    </section>
  );
}
```

`data-shortcuts="keep"` on the checkbox reuses the existing `keepsShortcuts` guard in
`shortcutRegistry.ts` so the checkbox itself can still be toggled with Space without the
Space shortcut guard getting in the way.

## Task Breakdown

### T1 — `singleCharConfig.ts` module (0.5 d, frontend)

Create `web-app/src/lib/shortcuts/singleCharConfig.ts` with `getSingleCharEnabled`,
`setSingleCharEnabled`, and `SINGLE_CHAR_CONFIG_EVENT`. Add `useSingleCharEnabled` hook.
Unit test: get/set round-trips, event fires, default is `true`.

### T2 — Gate `useQueueDenseKeys.ts` (0.5 d, frontend)

Add `singleCharEnabled` to `Options`. Thread it in from the dense-queue page component.
Update `useQueueDenseKeys.test.tsx` with on/off test cases (ACs 2, 3, 8).

### T3 — Gate `useReviewQueueNavigation.ts` (0.25 d, frontend)

Read `useSingleCharEnabled()` at the hook's usage site and pass it as `enableKeyboardShortcuts`.
Add a test case (AC 7, 8).

### T4 — Gate `CockpitShell.tsx` (0.25 d, frontend)

Pass `singleCharEnabled` to the two `[`/`?` `useShortcut` calls (AC 6).
Verify `useShortcut.test.tsx` covers the `enabled=false` path (already tests this, check only).

### T5 — Settings UI toggle (0.5 d, frontend)

Add `SingleCharShortcutSetting` to `KeyboardShortcutsTab.tsx`. Persist via `setSingleCharEnabled`.
Unit test: render, toggle on/off, verify label and checked state (ACs 1, 4).

### T6 — `QueueShortcutHelp` note (0.25 d, frontend)

Conditionally append the Settings link paragraph when single-char shortcuts are enabled (AC 5).
Update `QueueShortcutHelp` snapshot / unit test.

### T7 — Integration test (`make quick-check`) (0.25 d, test)

Run `make quick-check` and fix any lint or type errors introduced. Verify no Axe regression
on `/review-queue` with the new checkbox present (AC 9, 10).

## Risk Register

| Risk | Mitigation |
|---|---|
| `useQueueDenseKeys` is in capture phase; timing of `singleCharEnabled` state could race | Read from module-level `getSingleCharEnabled()` synchronously inside the handler instead of via React state to avoid stale closure |
| Legacy `useReviewQueueNavigation` is used outside the review-queue route (unclear) | Grep confirms it is only imported in `app/review-queue`; safe to gate |
| CockpitShell `[` / `?` are used globally; disabling them affects every page | This is intentional per WCAG — the toggle applies site-wide. Document in settings copy. |
| Owner may choose approach 2 (modifier remap) instead | The `singleCharConfig` module is still useful as a gate even with remapped keys; the remap path adds `modifiers` to the shortcut definitions and updates `queueKeyMap.ts` |

## Adversarial Review

**Adversary challenge 1:** The toggle only helps users who know to look for it. AT users relying
on speech input (Dragon NaturallySpeaking, etc.) are the primary audience for WCAG 2.1.4; they
are unlikely to discover a buried settings panel.

*Response:* WCAG 2.1.4 requires only that the mechanism exists and is discoverable. The Settings
page is a standard location. The `QueueShortcutHelp` overlay links to it. This is consistent with
how major apps (VS Code, GitHub) handle this criterion. Future work: add a persistent banner or
tooltip on first visit to the queue if the toggle is unset.

**Adversary challenge 2:** Disabling single-char shortcuts globally (not just on the queue) breaks
the cockpit `[` drawer toggle and `?` overlay on every other route.

*Response:* This is correct behaviour under WCAG 2.1.4 — the criterion is sitewide. The `?`
overlay still opens via `Ctrl/Cmd+?` (the `shortcuts:open-meta` binding is not gated). The drawer
toggle has no modifier equivalent today; a follow-up could add `Ctrl+[` as an always-on alias
before the toggle is shipped.

**Adversary challenge 3:** The `data-shortcuts="keep"` trick on the toggle checkbox only prevents
the registry dispatcher from eating Space. What about the toggle's own Space bar handling?

*Response:* `data-shortcuts="keep"` is exactly the mechanism `shortcutRegistry.ts` uses for
checkboxes (line 345-347). The registry's `dispatch` skips Space/Enter on these elements so the
native checkbox toggle fires as expected.

## Implementation notes (2026-12-24)

Approach 1 (off switch) was taken: the backlog acceptance criteria specify it. Where the build differs from the plan above:

- Window handlers read `getSingleCharEnabled()` at keypress time, so no option is threaded through `useQueueDenseKeys` or `useReviewQueueNavigation`.
- `CockpitShell` drops the `key` instead of unregistering, so both actions stay in the command bar and shortcut lists.
- Two handlers the plan missed are also gated: the legacy `?` in `app/review-queue/page.tsx` and `?` in `LogViewer` (reachable from a queue item's Logs tab).
- Both help overlays hide the rows for switched-off keys.
- The switch has no `data-shortcuts="keep"`; the registry already ignores keys on inputs.
- Follow-up, not in scope: `n` (omnibar) and the log viewer's `/ g G = j k` are still single-character shortcuts.
- Pre-existing: the registry matches `?` only with `shiftKey` false, so the cockpit `?` likely never fires from a US keyboard.
