# Validation Plan: scrollback-default-paging
**Date**: 2026-11-19

---

## Coverage matrix

| Requirement / AC | TC(s) |
|---|---|
| **AC-1** New Claude Code session uses PageUp/Down forwarding without user action | TC-8, TC-36 |
| **AC-2** User can set `scroll_mode: "local"` to restore tmux globally | TC-7, TC-9, TC-11, TC-40 |
| **AC-3** System-wide preference read on page load; seeds `scrollSettings`; survives localStorage clears | TC-13, TC-14, TC-15, TC-16, TC-18, TC-19, TC-20, TC-39 |
| **AC-4** Sessions not passing `AppScrollGate` are unaffected | TC-1, TC-3, TC-10, TC-38 |
| **AC-5** `make test` and `make quick-check` pass | TC-1–TC-12 (Go), TC-13–TC-35 (TS), TC-43 |
| **AC-6** Feature flag spec description updated to "Default: on" | TC-12 |
| **Story 1.1.1** `TooManyViewers` falls through to tmux; sets `too_many_viewers: true` proto field | TC-2, TC-37 |
| **Story 1.1.1** `NotAltScreen` falls through silently to tmux | TC-1, TC-38 |
| **Story 1.1.1** `UnsafeStatus` falls through silently to tmux | TC-3 |
| **Story 1.1.1** `UnsupportedPath` sentinel still reaches `ForwardScroll` | TC-10 |
| **Story 1.1.2** Flag flip: unset flag resolves to `true` via `GetFeatureFlagWithDefault` | TC-8 |
| **Story 1.1.2** Explicit `false` persisted → flag returns `false` (rollback path) | TC-9 |
| **Story 1.2.1** `SessionDefaults.ScrollMode` JSON round-trip with `omitempty` | TC-5, TC-6 |
| **Story 1.2.2** `GetSessionDefaults` / `UpdateGlobalDefaults` roundtrip for `scroll_mode` | TC-7, TC-11 |
| **Story 2.1.1** `setServerDefault` layering: absent localStorage → server wins | TC-13 |
| **Story 2.1.1** `setServerDefault` layering: explicit localStorage wins over server | TC-14 |
| **Story 2.1.1** `setServerDefault` layering: explicit `"auto"` in localStorage treated as explicit, wins over server | TC-15 |
| **Story 2.1.1** `setServerDefault("auto")` with absent localStorage → code default | TC-16 |
| **Story 2.1.1** `subscribe` fires after effective override changes | TC-17 |
| **Story 2.1.2** `useServerScrollDefault` hook seeds store from server on mount | TC-18, TC-19 |
| **Story 2.1.2** `useServerScrollDefault` hook respects explicit localStorage over server | TC-19, TC-20 |
| **Story 2.1.2** `useServerScrollDefault` hook: network failure safety + retry semantics | TC-21 |
| **Story 2.2.1** Wheel handler bypass fix: `scrollOverride === "local"` suppresses `triggerAltScreenScrollUp` | TC-33 |
| **Story 2.2.1** Gesture-drag bypass fix: same override check in `onAltScreenScrollUp` path | TC-34 |
| **Story 2.3.1** `ScrollModeSetting`: selecting an option fires RPC + updates store immediately | TC-22, TC-35 |
| **Story 2.3.1** `ScrollModeSetting`: save failure reverts UI + shows inline error | TC-23 |
| **Story 2.3.1** `ScrollModeSetting`: native `<input type="radio">` within `<label>` structure | TC-24 |
| **Story 2.3.1** `ScrollModeSetting`: `aria-describedby` wiring | TC-25 |
| **Story 2.3.1** `ScrollModeSetting`: live-region announcement | TC-26 |
| **Story 2.3.1** `ScrollModeSetting`: keyboard navigation (tab + arrow keys) | TC-41 |
| **Story 2.3.1** `ScrollModeSetting` visible in Settings > Appearance | TC-42 |
| **Story 2.4.1** `ScrollPagingUpgradeBanner` shown on first load after upgrade | TC-27 |
| **Story 2.4.1** `ScrollPagingUpgradeBanner` suppressed when explicit override set | TC-28 |
| **Story 2.4.1** `ScrollPagingUpgradeBanner` "Got it" dismiss persists to localStorage | TC-29 |
| **Story 2.4.1** `ScrollPagingUpgradeBanner` "Go to Settings" navigates + dismisses | TC-30 |
| **Story 2.5.1** `tooManyViewers: true` → inline `ScrollLoadingPill` indicator shown | TC-31 |
| **Story 2.5.1** Inline indicator auto-clears when next scroll response has `tooManyViewers: false` | TC-32 |
| **Flag rollback** Flag `false` → full tmux-native regardless of session type | TC-4, TC-9, TC-40, TC-43 |

---

## Test Cases

### TC-1: `scrollbackResultForRequest` flag ON + `ScrollGateNotAltScreen` → tmux-native
Type: unit  
Target: Story 1.1.1 / Task 1.1.1a  
Requirement: AC-4  
Given: `FeatureAppScrollForwardingClaude` is `true`; `AppScrollGate` returns `ScrollGateNotAltScreen` (session in normal-buffer mode — Claude not in alt-screen or at bash prompt)  
When: `scrollbackResultForRequest` is called  
Then: returns a `ScrollbackResult` using the tmux-native path; `AppScrollResult` is `nil`; `ForwardScroll` is never called  
Pass criterion: `result.AppScroll == nil` and `ForwardScroll` mock has 0 calls; no `AppScrollbackResponse` struct in the return value

---

### TC-2: `scrollbackResultForRequest` flag ON + `ScrollGateTooManyViewers` → tmux-native + proto signal
Type: unit  
Target: Story 1.1.1 / Task 1.1.1a + Task 1.1.1b  
Requirement: Story 1.1.1 AC ("too_many_viewers is set to true")  
Given: `FeatureAppScrollForwardingClaude` is `true`; `subscriberCount == 2`; `AppScrollGate` returns `ScrollGateTooManyViewers`  
When: `scrollbackResultForRequest` is called  
Then: returns a `ScrollbackResult` using the tmux-native path with `TooManyViewers: true`; `ForwardScroll` is never called; no BLOCKED `AppScrollbackResponse`  
Pass criterion: `result.AppScroll == nil` AND `result.TooManyViewers == true`; `ForwardScroll` mock has 0 calls

---

### TC-3: `scrollbackResultForRequest` flag ON + `ScrollGateUnsafeStatus` → tmux-native
Type: unit  
Target: Story 1.1.1 / Task 1.1.1a  
Requirement: AC-4; Story 1.1.1 AC (busy session falls through silently)  
Given: `FeatureAppScrollForwardingClaude` is `true`; session status is `Executing` or `NeedsApproval`; `AppScrollGate` returns `ScrollGateUnsafeStatus`  
When: `scrollbackResultForRequest` is called  
Then: returns tmux-native `ScrollbackResult`; `AppScrollResult` is `nil`; no BLOCKED toast payload  
Pass criterion: `result.AppScroll == nil`; `ForwardScroll` mock has 0 calls; `result.TooManyViewers == false`

---

### TC-4: `scrollbackResultForRequest` flag OFF → always tmux-native
Type: unit  
Target: Story 1.1.2; flag rollback path  
Requirement: flag rollback  
Given: `FeatureAppScrollForwardingClaude` is `false` (explicitly persisted); session is Claude Code + alt-screen + idle + 1 viewer (all gate checks would pass)  
When: `scrollbackResultForRequest` is called  
Then: the entire forward path is skipped; returns tmux-native `ScrollbackResult`  
Pass criterion: `result.AppScroll == nil`; `ForwardScroll` mock has 0 calls regardless of gate outcome

---

### TC-5: `SessionDefaults` JSON round-trip — non-empty `scroll_mode` serialized with omitempty
Type: unit  
Target: Story 1.2.1 / Task 1.2.1a  
Requirement: Story 1.2.1 AC ("config.json with scroll_mode: 'local' → LoadConfig…ScrollMode returns 'local'")  
Given: a `SessionDefaults` struct with `ScrollMode: "tui"` marshaled to JSON  
When: the JSON is unmarshaled back  
Then: `ScrollMode == "tui"` and the JSON bytes contain `"scroll_mode":"tui"`  
Pass criterion: `json.Marshal` output includes `"scroll_mode":"tui"`; round-trip `json.Unmarshal` restores `ScrollMode == "tui"`

---

### TC-6: `SessionDefaults` JSON round-trip — empty `scroll_mode` omits key
Type: unit  
Target: Story 1.2.1 / Task 1.2.1a; config compat  
Requirement: Story 1.2.1 AC; backward compat for existing `config.json` files  
Given: a `SessionDefaults` struct with `ScrollMode: ""`  
When: marshaled to JSON  
Then: the JSON does not contain the key `"scroll_mode"` at all (omitempty behavior)  
Pass criterion: `strings.Contains(string(bs), "scroll_mode") == false`; existing `config.json` files without `scroll_mode` deserialize with `ScrollMode == ""`

---

### TC-7: `GetSessionDefaults` / `UpdateGlobalDefaults` service round-trips `scroll_mode`
Type: unit  
Target: Story 1.2.2 / Task 1.2.2a  
Requirement: FR-3; Story 1.2.2 AC  
Given: `config.json` has `"session_defaults": {"scroll_mode": "local"}`  
When: `GetSessionDefaults` RPC is called  
Then: `response.defaults.scroll_mode == "local"`; AND when `UpdateGlobalDefaults({scroll_mode: "tui"})` is subsequently called, `config.SessionDefaults.ScrollMode` becomes `"tui"` and `GetSessionDefaults` reflects `"tui"`  
Pass criterion: `response.defaults.scroll_mode == "local"` after get; after update with `"tui"`, second get returns `"tui"`

---

### TC-8: `GetFeatureFlagWithDefault` returns `true` when flag absent (new default)
Type: unit  
Target: Story 1.1.2 / Task 1.1.2a  
Requirement: AC-1; Story 1.1.2 AC  
Given: `config.json` has no `feature_flags` entry for `terminal:app-scrollback-forwarding:claude`  
When: `GetFeatureFlagWithDefault(TerminalAppScrollForwardingClaudeFlagName, true)` is called  
Then: returns `true`  
Pass criterion: return value is `true`; `GetFeatureFlag` (old function, no default) on the same flag still returns `false` to confirm old behavior is not broken

---

### TC-9: `GetFeatureFlagWithDefault` returns `false` when explicit `false` persisted
Type: unit  
Target: Story 1.1.2; flag rollback path  
Requirement: AC-2 (user can opt out); Story 1.1.2 AC  
Given: `config.json` has `"feature_flags": {"terminal:app-scrollback-forwarding:claude": false}`  
When: `GetFeatureFlagWithDefault(TerminalAppScrollForwardingClaudeFlagName, true)` is called  
Then: returns `false` (explicit persisted value overrides the new default)  
Pass criterion: return value is `false`

---

### TC-10: `scrollbackResultForRequest` with `ScrollGateUnsupportedPath` (-1 sentinel) still reaches `ForwardScroll`
Type: unit  
Target: Story 1.1.1 / Task 1.1.1a  
Requirement: Story 1.1.1 AC ("existing behavior for `ScrollGateUnsupportedPath` is unchanged")  
Given: `FeatureAppScrollForwardingClaude` is `true`; `subscriberCount == -1` (PathLegacyPerConnection); `AppScrollGate` returns `ScrollGateUnsupportedPath`  
When: `scrollbackResultForRequest` is called  
Then: `ForwardScroll` is called; response is `AppScrollbackResponse` with `SCROLL_BLOCKED_REASON_UNSUPPORTED_PATH`  
Pass criterion: `ForwardScroll` mock has 1 call; `result.AppScroll != nil` with the UNSUPPORTED_PATH reason code

---

### TC-11: `UpdateGlobalDefaults` with `scroll_mode: ""` clears the field
Type: unit  
Target: Story 1.2.2 / Task 1.2.2a  
Requirement: Story 1.2.2 AC ("clears the field (restores 'auto' behavior)")  
Given: `config.json` has `"scroll_mode": "local"` under `session_defaults`  
When: `UpdateGlobalDefaults({scroll_mode: ""})` is called  
Then: `config.SessionDefaults.ScrollMode == ""`; subsequent `GetSessionDefaults` returns `scroll_mode == ""`  
Pass criterion: `config.SessionDefaults.ScrollMode == ""`; JSON file does not contain `"scroll_mode"` key after marshal with omitempty

---

### TC-12: Feature flag spec description says "Default: on"
Type: unit  
Target: Story 1.1.2 / Task 1.1.2a  
Requirement: AC-6  
Given: the `featureflags.Spec` for `TerminalAppScrollForwardingClaudeFlagName` in `feature_flag_specs.go`  
When: the spec is read  
Then: `Spec.Description` contains "Default: on" (not "Default: off"); `Spec.Default == true`  
Pass criterion: `spec.Default == true`; `strings.Contains(spec.Description, "Default: on") == true`; `strings.Contains(spec.Description, "Default: off") == false`

---

### TC-13: `setServerDefault`: absent localStorage + server default → store returns server value
Type: unit  
Target: Story 2.1.1 / Task 2.1.1a  
Requirement: AC-3; Story 2.1.1 AC  
Given: localStorage key `terminal-scroll-override` is absent (never set); `scrollSettings` store in initial state  
When: `scrollSettings.setServerDefault("tui")` is called  
Then: `scrollSettings.getOverride()` returns `"tui"`  
Pass criterion: `scrollSettings.getOverride() === "tui"` immediately after the call

---

### TC-14: `setServerDefault`: explicit `"local"` in localStorage wins over server default
Type: unit  
Target: Story 2.1.1 / Task 2.1.1a  
Requirement: AC-3; Story 2.1.1 AC  
Given: localStorage key `terminal-scroll-override` is set to `"local"` (explicit user choice)  
When: `scrollSettings.setServerDefault("tui")` is called  
Then: `scrollSettings.getOverride()` returns `"local"` (localStorage wins)  
Pass criterion: `scrollSettings.getOverride() === "local"` — not `"tui"`

---

### TC-15: `setServerDefault`: explicit `"auto"` in localStorage treated as explicit, wins over server default
Type: unit  
Target: Story 2.1.1 / Task 2.1.1a; adversarial concern (R-ADV-1)  
Requirement: Story 2.1.1 AC ("a user's explicit 'Auto-detect' choice is treated the same as any other explicit localStorage value")  
Given: localStorage key `terminal-scroll-override` is set to `"auto"` (user explicitly clicked "Auto-detect" in the toolbar)  
When: `scrollSettings.setServerDefault("local")` is called  
Then: `scrollSettings.getOverride()` returns `"auto"` — NOT `"local"`; the user's deliberate explicit choice is preserved  
Pass criterion: `scrollSettings.getOverride() === "auto"`; confirms that `"auto"` stored in localStorage is distinct from "not set"

---

### TC-16: `setServerDefault("auto")` with absent localStorage → code default (`DEFAULT_SCROLL_OVERRIDE`)
Type: unit  
Target: Story 2.1.1 / Task 2.1.1a  
Requirement: Story 2.1.1 AC ("`setServerDefault('auto')` or `setServerDefault('')` is a no-op")  
Given: localStorage key absent; `serverDefault` is `null`  
When: `scrollSettings.setServerDefault("auto")` is called  
Then: `scrollSettings.getOverride()` returns `DEFAULT_SCROLL_OVERRIDE` (not a changed value from the call)  
Pass criterion: `scrollSettings.getOverride() === DEFAULT_SCROLL_OVERRIDE`; calling `setServerDefault("auto")` has the same effect as not calling it at all

---

### TC-17: `subscribe` fires after `setServerDefault` changes effective override
Type: unit  
Target: Story 2.1.1 / Task 2.1.1a  
Requirement: Story 2.1.1 AC ("subscribe listeners fire after setServerDefault changes the effective override")  
Given: a subscriber registered via `scrollSettings.subscribe(listener)`; localStorage absent  
When: `scrollSettings.setServerDefault("local")` is called  
Then: the listener callback is invoked at least once  
Pass criterion: listener mock call count ≥ 1 after `setServerDefault("local")`; listener is not called when `setServerDefault("auto")` is called (no change to effective override)

---

### TC-18: `useServerScrollDefault` hook: absent localStorage + server `"tui"` → `scrollSettings.getOverride()` returns `"tui"`
Type: unit  
Target: Story 2.1.2 / Task 2.1.2a  
Requirement: FR-3; Story 2.1.2 AC  
Given: localStorage key `terminal-scroll-override` is absent; `GetSessionDefaults` RPC mocked to return `{defaults: {scrollMode: "tui"}}`  
When: `useServerScrollDefault()` hook mounts  
Then: `scrollSettings.getOverride()` returns `"tui"` after the effect resolves  
Pass criterion: `scrollSettings.getOverride() === "tui"` after `await` on the mocked RPC promise; `setServerDefault` mock called once with `"tui"`

---

### TC-19: `useServerScrollDefault` hook: explicit localStorage `"local"` + server `"tui"` → localStorage wins
Type: unit  
Target: Story 2.1.2 / Task 2.1.2a  
Requirement: FR-3; Story 2.1.2 AC  
Given: localStorage key `terminal-scroll-override` is `"local"`; `GetSessionDefaults` mocked to return `{scrollMode: "tui"}`  
When: `useServerScrollDefault()` hook mounts and resolves  
Then: `scrollSettings.getOverride()` returns `"local"` (localStorage wins over server)  
Pass criterion: `scrollSettings.getOverride() === "local"`; `setServerDefault` was called with `"tui"` but `getOverride` still returns `"local"` due to layering

---

### TC-20: `useServerScrollDefault` hook: explicit localStorage `"auto"` + server `"local"` → localStorage wins
Type: unit  
Target: Story 2.1.2 / Task 2.1.2a; adversarial concern (R-ADV-1)  
Requirement: Story 2.1.1 + 2.1.2 AC (explicit "auto" is explicit)  
Given: localStorage key `terminal-scroll-override` is `"auto"`; `GetSessionDefaults` mocked to return `{scrollMode: "local"}`  
When: `useServerScrollDefault()` hook mounts and resolves  
Then: `scrollSettings.getOverride()` returns `"auto"` — NOT `"local"` — because a stored `"auto"` is an explicit user choice  
Pass criterion: `scrollSettings.getOverride() === "auto"`

---

### TC-21: `useServerScrollDefault` hook: network failure — `fetched` guard not set eagerly; retries allowed
Type: unit  
Target: Story 2.1.2 / Task 2.1.2a; architecture concern (adversarial-review minor note)  
Requirement: Story 2.1.2 AC ("On RPC failure, the hook logs the error and leaves `scrollSettings.serverDefault` as `null`")  
Given: `GetSessionDefaults` RPC mocked to reject on first call; hook mounts  
When: the effect runs and the RPC rejects  
Then: the `fetched` guard is NOT permanently set to `true` before the async call resolves, OR the module exposes a `resetFetchedForTest` escape hatch; on remount (simulating page-level retry), the RPC is called again; `scrollSettings.serverDefault` remains `null`  
Pass criterion: `scrollSettings.getOverride() === DEFAULT_SCROLL_OVERRIDE` after the failed fetch; a second hook mount triggers a second RPC call (call count increments from 1 to 2 on retry); `setServerDefault` mock has 0 calls

---

### TC-22: `ScrollModeSetting`: selecting `"tui"` calls `scrollSettings.setOverride("tui")` AND fires server update
Type: unit  
Target: Story 2.3.1 / Task 2.3.1a + 2.3.1c  
Requirement: FR-3; Story 2.3.1 AC  
Given: `ScrollModeSetting` renders with current mode `"auto"` (server returns `{scrollMode: ""}`); `updateGlobalDefaults` mocked to resolve  
When: the user selects the "App history (page keys)" (`"tui"`) radio option  
Then: `updateGlobalDefaults` mock is called once with `{scrollMode: "tui"}`; `scrollSettings.setOverride` mock is called with `"tui"` (immediate in-session effect)  
Pass criterion: `updateGlobalDefaults` called 1× with `{scrollMode: "tui"}`; `scrollSettings.setOverride` called 1× with `"tui"` (not `setServerDefault`)

---

### TC-23: `ScrollModeSetting`: server update failure → `catch` reverts `current` + shows `<p role="alert">`
Type: unit  
Target: Story 2.3.1 / Task 2.3.1c  
Requirement: Story 2.3.1 AC; UX review flow 1  
Given: `ScrollModeSetting` renders with current mode `"auto"`; `updateGlobalDefaults` mocked to reject  
When: the user selects `"local"`  
Then: (1) `current` reverts to `"auto"` after the rejected promise; (2) a `<p role="alert">` element appears with text "Failed to save scroll mode. Please try again."; (3) `saving` / `aria-busy` is `false` after the rejection  
Pass criterion: `screen.getByRole("alert")` is present with the error message; radio option for `"auto"` is `aria-checked=true`; `container.getAttribute("aria-busy") !== "true"`

---

### TC-24: `ScrollModeSetting`: renders `<input type="radio">` within `<label>` for each option
Type: unit  
Target: Story 2.3.1 / Task 2.3.1a  
Requirement: Story 2.3.1 AC; UX review resolution (native radio vs button role)  
Given: `ScrollModeSetting` renders normally  
When: the DOM is inspected  
Then: each of the three options has a `<input type="radio">` element that is a child (direct or indirect) of a `<label>` element; no `<button role="radio">` elements are present  
Pass criterion: `screen.getAllByRole("radio")` returns exactly 3 elements; each has `type === "radio"`; each has an ancestor `<label>` element (confirmed by `closest("label") !== null`)

---

### TC-25: `ScrollModeSetting`: `aria-describedby` set on each radio input pointing to description element
Type: unit  
Target: Story 2.3.1 / Task 2.3.1a  
Requirement: Story 2.3.1 AC; UX review concern (R-UX-3)  
Given: `ScrollModeSetting` renders normally  
When: each `<input type="radio">` is inspected  
Then: each input has `aria-describedby` set to an ID; that ID resolves to a paragraph element in the DOM with non-empty text  
Pass criterion: for each of 3 radios, `input.getAttribute("aria-describedby")` is non-null and `document.getElementById(id)?.textContent` is non-empty

---

### TC-26: `ScrollModeSetting`: `role="status" aria-live="polite"` region announces "{label} selected" on change
Type: unit  
Target: Story 2.3.1 / Task 2.3.1a  
Requirement: Story 2.3.1 AC; UX review concern (R-UX-4)  
Given: `ScrollModeSetting` renders; `updateGlobalDefaults` mocked to resolve  
When: the user selects `"local"` (label "Terminal history (tmux)")  
Then: a DOM element with `role="status"` and `aria-live="polite"` exists; its text content becomes `"Terminal history (tmux) selected"` after the change  
Pass criterion: `screen.getByRole("status")` is present; its `textContent` matches the pattern `"{label} selected"` after selecting

---

### TC-27: `ScrollPagingUpgradeBanner`: shown when `localStorage` key absent AND no explicit scroll override
Type: unit  
Target: Story 2.4.1 / Task 2.4.1a  
Requirement: FR-4; Story 2.4.1 AC  
Given: localStorage key `scroll-paging-upgrade-dismissed` is absent; localStorage key `terminal-scroll-override` is absent (or `"auto"`)  
When: `ScrollPagingUpgradeBanner` renders  
Then: the banner is visible (component does not return `null`); contains the upgrade message  
Pass criterion: `screen.getByTestId("scroll-paging-upgrade-banner")` is present; `screen.getByText(/Scroll behavior updated/)` is present

---

### TC-28: `ScrollPagingUpgradeBanner`: not shown when user has explicit `scrollOverride` in localStorage
Type: unit  
Target: Story 2.4.1 / Task 2.4.1a  
Requirement: FR-4; Story 2.4.1 AC ("does not appear if the user already has an explicit scrollOverride set")  
Given: localStorage key `terminal-scroll-override` is `"local"` (or `"tui"`) — user consciously chose a mode  
When: `ScrollPagingUpgradeBanner` renders  
Then: the banner is not visible (component returns `null`)  
Pass criterion: `screen.queryByTestId("scroll-paging-upgrade-banner")` is `null`

---

### TC-29: `ScrollPagingUpgradeBanner`: "Got it" dismiss sets `localStorage` key
Type: unit  
Target: Story 2.4.1 / Task 2.4.1a  
Requirement: FR-4; Story 2.4.1 AC  
Given: banner is visible (TC-27 precondition)  
When: the user clicks the "Got it" button (testId `scroll-paging-upgrade-dismiss`)  
Then: (1) banner is no longer visible; (2) `localStorage.getItem("scroll-paging-upgrade-dismissed")` returns `"1"`  
Pass criterion: `screen.queryByTestId("scroll-paging-upgrade-banner")` is `null` after click; localStorage spy records `setItem("scroll-paging-upgrade-dismissed", "1")`

---

### TC-30: `ScrollPagingUpgradeBanner`: "Go to Settings" navigates to `/settings` and also dismisses
Type: unit  
Target: Story 2.4.1 / Task 2.4.1a  
Requirement: FR-4; Story 2.4.1 AC  
Given: banner is visible; `useRouter` from `@/lib/nav` mocked  
When: the user clicks the "Go to Settings" button (testId `scroll-paging-upgrade-settings`)  
Then: (1) router `push("/settings")` is called; (2) banner is hidden; (3) localStorage `scroll-paging-upgrade-dismissed` is set  
Pass criterion: `mockRouter.push` called with `"/settings"`; banner gone from DOM; localStorage spy records dismiss write

---

### TC-31: MULTIPLE_VIEWERS inline indicator: shown when `ScrollbackResponse.tooManyViewers` is `true`
Type: unit  
Target: Story 2.5.1 / Task 2.5.1a  
Requirement: Story 2.5.1 AC; UX review flow 3 resolution  
Given: the scroll result handler in `TerminalOutput.tsx` processes a `ScrollbackResponse` with `tooManyViewers: true`  
When: the response is applied to component state  
Then: an inline `ScrollLoadingPill`-style element is rendered with text "Viewing from multiple browsers — using terminal history instead."  
Pass criterion: `screen.getByText(/Viewing from multiple browsers/)` is present; the element is NOT a toast overlay (is within the scroll area DOM subtree)

---

### TC-32: MULTIPLE_VIEWERS inline indicator: auto-clears on next response with `tooManyViewers: false`
Type: unit  
Target: Story 2.5.1 / Task 2.5.1a  
Requirement: Story 2.5.1 AC  
Given: indicator is visible (TC-31 state); a new `ScrollbackResponse` arrives with `tooManyViewers: false` (or `tooManyViewers` absent)  
When: the new response is processed  
Then: the indicator is no longer in the DOM without user interaction  
Pass criterion: `screen.queryByText(/Viewing from multiple browsers/)` is `null` after the second response; no dismiss button click required

---

### TC-33: Wheel handler: `scrollOverride === "local"` + alt-screen → `triggerAltScreenScrollUp` NOT called
Type: unit  
Target: Story 2.2.1 / Task 2.2.1a  
Requirement: Story 2.2.1 AC; adversarial concern (R-ADV-5 / pitfall #5)  
Given: `scrollOverride === "local"`; `altScreenActiveRef.current === true`; wheel event mock configured with `deltaY = -100` (scroll up)  
When: a `WheelEvent` fires on the terminal container  
Then: `triggerAltScreenScrollUp` is NOT called; the scroll falls through to the tmux capture-pane path  
Pass criterion: `triggerAltScreenScrollUp` mock has 0 calls; no `ScrollbackRequest` RPC with the app-forward flag is sent

---

### TC-34: Gesture-drag handler: `scrollOverride === "local"` + alt-screen → `triggerAltScreenScrollUp` NOT called
Type: unit  
Target: Story 2.2.1 / Task 2.2.1a  
Requirement: Story 2.2.1 AC; adversarial concern (gesture-drag bypass unaddressed in first draft)  
Given: `scrollOverride === "local"`; `altScreenActiveRef.current === true`; `onAltScreenScrollUp` callback triggered via touch gesture-drag simulation  
When: `onAltScreenScrollUp` fires  
Then: `triggerAltScreenScrollUp` is NOT called  
Pass criterion: `triggerAltScreenScrollUp` mock has 0 calls after gesture-drag event

---

### TC-35: `ScrollModeSetting`: initial state reflects server-persisted value on mount
Type: unit  
Target: Story 2.3.1 / Task 2.3.1a  
Requirement: Story 2.3.1 AC ("active option reflects the server-persisted value")  
Given: `GetSessionDefaults` mocked to return `{defaults: {scrollMode: "local"}}`  
When: `ScrollModeSetting` renders and the effect resolves  
Then: the "Terminal history (tmux)" radio option has `aria-checked=true`; "Auto-detect" and "App history" are not checked  
Pass criterion: `screen.getByTestId("scroll-mode-option-local")` has `aria-checked="true"` after `waitFor`; other two options have `aria-checked="false"`

---

### TC-36: Integration: Claude session, 1 viewer, idle, alt-screen → scroll-up → `\x1b[5~` sent, `AppScrollbackResponse` returned
Type: integration  
Target: AC-1; Stories 1.1.1 + 1.1.2  
Requirement: AC-1  
Given: a Claude Code session in alt-screen mode; exactly 1 WebSocket viewer connected; session status is idle; `FeatureAppScrollForwardingClaude` defaults to `true` (no override)  
When: a scroll-up toolbar button event fires (`ScrollbackRequest`)  
Then: `ForwardScroll` is invoked, sending `\x1b[5~` to the tmux pane; the response is an `AppScrollbackResponse` (not `ScrollbackResponse`); no BLOCKED reason in the response  
Pass criterion: tmux pane receives `\x1b[5~` (verified via pane content / input log); `AppScrollbackResponse.blocked_reason == SCROLL_BLOCKED_REASON_UNSPECIFIED` (or absent)

---

### TC-37: Integration: Claude alt-screen, 2 viewers → scroll-up → tmux fallback + `tooManyViewers: true`
Type: integration  
Target: AC-5 (plan); Stories 1.1.1 + 2.5.1  
Requirement: Story 1.1.1 AC + Story 2.5.1 AC  
Given: a Claude Code session in alt-screen; 2 WebSocket viewers connected; session status is idle  
When: a scroll-up fires  
Then: `ForwardScroll` is NOT called; the response is a `ScrollbackResponse` (tmux content, not app-forwarded); `response.too_many_viewers == true`  
Pass criterion: response type is `ScrollbackResponse`; `response.too_many_viewers == true`; pane does NOT receive `\x1b[5~`; `ForwardScroll` call count is 0

---

### TC-38: Integration: Claude session NOT in alt-screen (bash prompt) → scroll-up → tmux-native silently
Type: integration  
Target: AC-4; Story 1.1.1  
Requirement: AC-4  
Given: a Claude Code session at a bash prompt (normal-buffer mode; `AppScrollGate` returns `ScrollGateNotAltScreen`); `FeatureAppScrollForwardingClaude` is `true`  
When: a scroll-up fires  
Then: `ForwardScroll` is NOT called; response is tmux-native `ScrollbackResponse`; no BLOCKED message; `too_many_viewers == false`  
Pass criterion: `response.too_many_viewers == false`; pane does NOT receive `\x1b[5~`; response has tmux content lines

---

### TC-39: Integration: `config.json` `scroll_mode: "local"` → client `scrollSettings.getOverride()` = `"local"` after page load
Type: integration  
Target: AC-3; Stories 1.2.2 + 2.1.2 + 2.1.3  
Requirement: AC-3  
Given: `config.json` has `"session_defaults": {"scroll_mode": "local"}`; localStorage `terminal-scroll-override` is absent  
When: the app loads and `RootShell` renders (triggering `useServerScrollDefault`)  
Then: `GetSessionDefaults` RPC returns `{scrollMode: "local"}`; `scrollSettings.setServerDefault("local")` is called; `scrollSettings.getOverride()` returns `"local"` before the first scroll interaction  
Pass criterion: (E2E) first scroll interaction uses tmux capture-pane despite `FeatureAppScrollForwardingClaude` being `true`, because the client routing decision resolved to `"xterm-local"` from the server default

---

### TC-40: Integration: flag explicitly `false` → tmux-native even for Claude alt-screen sessions
Type: integration  
Target: flag rollback; Stories 1.1.2 + rollback path  
Requirement: AC-2 (operator rollback)  
Given: `config.json` has `"feature_flags": {"terminal:app-scrollback-forwarding:claude": false}`; Claude session in alt-screen, 1 viewer, idle  
When: a scroll-up fires  
Then: `scrollbackResultForRequest` reads the flag as `false`; `ForwardScroll` is NOT called; tmux-native `ScrollbackResponse` returned  
Pass criterion: response type is `ScrollbackResponse`; pane does NOT receive `\x1b[5~`; `ForwardScroll` call count is 0

---

### TC-41: `ScrollModeSetting` keyboard navigation: Tab enters group, Arrow keys cycle options, Space selects
Type: UX acceptance  
Target: Story 2.3.1 / Task 2.3.1a  
Requirement: Story 2.3.1 AC; UX review flow 2 resolution  
Given: `ScrollModeSetting` rendered in the Settings > Appearance page; the radio group is focused via Tab  
When: (a) Tab is pressed → focus reaches the first/checked radio; (b) ArrowDown is pressed → focus moves to next option; (c) Space or Enter on a focused option → `handleSelect` fires  
Then: native `<input type="radio">` arrow-key cycling works without custom `onKeyDown` handlers; Tab lands on only the currently-checked radio (roving tabindex managed by the browser for native radio groups)  
Pass criterion: Playwright (or JSDOM keyboard events): after Tab, `document.activeElement` is an `<input type="radio">`; ArrowDown moves focus to next sibling radio; Space on focused radio triggers `onChange`; `updateGlobalDefaults` mock called

---

### TC-42: Settings > Appearance page renders `ScrollModeSetting` component
Type: UX acceptance  
Target: Story 2.3.1 / Task 2.3.1b  
Requirement: FR-3 discoverability; Story 2.3.1 AC  
Given: the Settings > Appearance page (`/settings`) is loaded in a browser/test environment  
When: the page renders  
Then: a "Scroll Mode" section is visible; all three radio options ("Auto-detect", "App history (page keys)", "Terminal history (tmux)") are present; the section appears after the Terminal Settings section  
Pass criterion: `screen.getByText("Scroll Mode")` is present; `screen.getAllByRole("radio").length === 3`; DOM order places the scroll-mode section after the terminal-settings section

---

### TC-43: Flag OFF end-to-end: existing scroll behavior unchanged
Type: UX acceptance  
Target: flag rollback; `make quick-check` gate  
Requirement: AC-5 (make test passes); flag rollback  
Given: `FeatureAppScrollForwardingClaude` is explicitly `false`; a Claude Code session in alt-screen; settings show no scroll-mode selection visible (or "Auto-detect" with no effect)  
When: the user triggers a scroll-up  
Then: tmux capture-pane content is returned; `AppScrollbackResponse` is never received; full `make quick-check` exits with code 0  
Pass criterion: `make quick-check` exit code is `0`; scroll response type is `ScrollbackResponse` (not `AppScrollbackResponse`)

---

## Summary

**Unit (backend Go)**: 12 (TC-1 – TC-12)  
**Unit (frontend TypeScript)**: 23 (TC-13 – TC-35)  
**Integration**: 5 (TC-36 – TC-40)  
**UX acceptance**: 3 (TC-41 – TC-43)  
**Total**: 43

**Requirements covered**: 15/15 plan stories + 6/6 `requirements.md` acceptance criteria = all requirements covered

**Top risk left uncovered**: The module-level `let fetched = false` guard in `useServerScrollDefault` (TC-21) cannot be tested without Jest module reset or an exported `resetFetchedForTest` escape hatch — the plan implementation sets `fetched = true` before the async RPC resolves, permanently suppressing retries within a session on first-load network failure. TC-21 flags this as a testability and reliability gap: if the RPC fails once at startup and `fetched` is already `true`, the user gets the code default (`"auto"`) for the entire browser session with no retry path, silently ignoring the operator-configured `scroll_mode`. Mitigation: add `export function resetFetchedForTest() { fetched = false; }` guarded by `process.env.NODE_ENV === "test"`, or move the dedup guard to after a successful resolve.
