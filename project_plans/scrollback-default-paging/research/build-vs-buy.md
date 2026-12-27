# Build vs. Buy: Scrollback Default Paging

This feature is a pure build — no OSS library or SaaS closes any meaningful gap here.
The choices are all about which internal seam to use.

---

## 1. Config persistence: where does `scrollMode` live?

Three options:

### A. Add to `SessionDefaults` (`config/types.go` lines 518–538)

`SessionDefaults` is the existing home for user-controllable new-session behaviour
(program, auto_yes, tags, cli_flags, profiles, directory_rules). It is serialised
under `"session_defaults"` in `config.json` and already round-trips through the
`GetSessionDefaults` / `SetSessionDefaults` proto RPCs.

Pros:
- Zero new structs, zero new JSON keys at the top level of `Config`.
- Already wired to both the Go service layer and the client Settings UI
  (`GlobalDefaultsForm.tsx`, `ProfilesManager.tsx`).
- Follows the established precedent: every recent user-visible default lives here
  (see `Aliases`, `Programs`, `DirectoryRules` additions).

Cons:
- Semantically it is a session-creation default (`SessionDefaults.Program` etc.);
  `scrollMode` is a terminal-rendering preference, not a per-session spawn parameter.
  Mixing concerns adds noise to a struct that is already 9 fields.

### B. New top-level `TerminalDefaults` struct

Add `TerminalDefaults TerminalDefaults \`json:"terminal_defaults,omitempty"\`` to
`Config` (around line 306), with its own Go type in `config/types.go`.

Pros:
- Clean separation: "how to create sessions" vs. "how to render terminal output".
- Makes a natural home for future terminal prefs (scrollback line count, font size
  hint, etc.) without widening `SessionDefaults` further.

Cons:
- Needs a new proto message in `SessionDefaultsConfig` (or its own RPC), new
  serialisation path, and a new Settings UI section.
- More churn for a one-field addition right now.

### C. Feature-flag system (`GetFeatureFlagWithDefault`)

`FeatureAppScrollForwardingClaude` is already a feature flag in
`config/config.go:2046`. Flipping its default to `true` via
`GetFeatureFlagWithDefault(FeatureAppScrollForwardingClaude, true)` is literally
the first half of the feature (the 1-line change). The _second_ half — a
user-settable per-device default — cannot live in feature flags: they are boolean
kill switches, not tri-state routing preferences ("auto" / "local" / "tui").

**Verdict**: Option A is the right starting point for the `scrollMode` preference —
the naming mismatch is real but the touchpoint cost is low; refactoring to Option B
is a one-PR structural move whenever the struct gets crowded enough to justify it.
Option C handles only the flag flip, not the preference value.

---

## 2. Client seeding: how does `scrollMode` get to the browser?

Three options:

### A. Extend `SessionDefaultsConfig` proto with a `scroll_mode` field

`SessionDefaultsConfig` (proto line 3001) already carries all resolved server
defaults. Its response message, `GetSessionDefaultsResponse`, is the type returned
by `GetSessionDefaults`. The client already calls this RPC at Settings load time
(`GlobalDefaultsForm.tsx:60`, `useStaleSessionConfig.ts:41`, etc.).

Pros:
- No new RPC, no new stub registration in `server/server.go`.
- `GetSessionDefaults` is already listed as idempotent in `idempotentMethods.ts`
  (line 31, 59, 86) — adding a field costs nothing in caching overhead.
- The pattern is proven: `stale_session_threshold_minutes` and
  `stale_session_notify_enabled` were added the same way (see `useStaleSessionConfig.ts`).

Cons:
- `SessionDefaultsConfig` is growing (15 fields already); each addition is
  plausibly review-worthy.

### B. Dedicated `GetTerminalPreferences` RPC

Pros:
- Clean domain separation.

Cons:
- Adds a stub, a new service method, a new proto message, a new handler, a new
  registry entry, a new test file, and a new feature-registry JSON row — all for
  one value. The overhead is disproportionate.

### C. Embed in `SessionInfo` messages

Pros:
- Available in every streaming session-data response.

Cons:
- `SessionInfo` is per-session data; terminal routing preference is per-device.
  The semantics are wrong. Session streaming would have to carry a redundant global
  preference on every row, forever.

**Verdict**: Option A. Extend `SessionDefaultsConfig` with one field.

---

## 3. `localStorage` vs. server-config layering

The existing precedence hierarchy is fully contained in
`web-app/src/lib/terminal/scrollOverride.ts`. Key observations:

- `createScrollSettings()` reads from `localStorage` (via the injected
  `StorageLike`) on every `getOverride()` / `getGestureScroll()` call.
- The in-memory `memoryOverride`/`memoryGesture` sentinels win over `localStorage`
  after the first user change, to survive a failed write in private mode.
- **There is no existing server-seed hook.** The `DEFAULT_SCROLL_OVERRIDE` constant
  (`"auto"`) is the fallback for a missing or unrecognised `localStorage` key; it
  is a hardcoded client-side literal (`scrollOverride.ts:13`), not a value that
  arrives from the server.

The standard pattern for other server-seeded preferences (e.g. `useStaleSessionConfig`)
is: fetch `GetSessionDefaults` once on mount, hold result in component state, use it
as the initial value. For the scroll preference the right model is:

1. `createScrollSettings` gains an optional `defaultOverride?: ScrollOverride`
   constructor parameter (or the caller passes a seeded initial value).
2. The module-level `scrollSettings` singleton is created lazily (or re-initialised
   once after the `GetSessionDefaults` response arrives) so the server default seeds
   the in-memory and storage fallback chain before any read.
3. If `localStorage` already has an explicit value for the key, it wins (user
   previously changed it manually — that choice is intentional). The server config
   acts only as the _default_ for a missing or `"auto"` key.

This is a build-it-ourselves pattern; there is no library that handles this
specific store-seeding problem.

---

## 4. Complexity / external library assessment

There is no OSS library or SaaS product that closes any part of this gap:

- The scroll-routing logic (`scrollRouting.ts`, `scrollOverride.ts`) is bespoke
  to the terminal multiplexing architecture.
- The server ↔ client preference sync is a single RPC field extension plus a
  client-side seeding hook — well within what ConnectRPC already handles.
- The feature-flag flip is literally one character change (false → true as the
  `defaultValue` argument).

**Complexity class**: Low. The whole feature is:

| Step | Effort | Files |
|---|---|---|
| Flip `FeatureAppScrollForwardingClaude` default | 1 line | `config/config.go` |
| Add `scroll_mode` to `SessionDefaults` Go struct | 1 field | `config/types.go` |
| Add `scroll_mode` field to `SessionDefaultsConfig` proto | 1 field | `proto/session/v1/session.proto` → `make proto-gen` |
| Add Get/Set handlers in session-defaults service layer | ~20 lines | `server/services/session_defaults_service.go` |
| Seed `scrollSettings` from server response in the client | ~15 lines | `web-app/src/lib/terminal/scrollOverride.ts` + a mount effect |
| Add scroll-mode selector to Settings UI | ~40 lines | new or existing Settings component |

No new RPC, no new library dependency, no new external service.
