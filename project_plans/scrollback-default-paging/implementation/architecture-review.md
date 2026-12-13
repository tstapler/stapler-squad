# Architecture Review: scrollback-default-paging
**Date**: 2026-11-19
**Verdict**: CONCERNS (0 blockers, 5 concerns, 3 nitpicks)

The plan is architecturally sound and the approach selections are well-reasoned. The Chain of
Responsibility layering for config precedence is correct, the interface extension for
`setServerDefault` is safe (all existing consumers use `createScrollSettings` — verified in
the codebase), and `services.FeatureFlagDefault` exists and is already used for other flags in
the same `wsconn` package. No structural blockers.

Five concerns require pre-implementation resolution; none blocks ship but each is a correctness
or maintainability gap.

---

## Blockers
*(none)*

---

## Concerns

- [ ] **Story 1.1.1a** — Existing invariant comment in `scrollbackResultForRequest` contradicts the
  proposed fix and must be updated.

  `connectrpc_websocket.go` lines 3312–3327 document an explicit invariant: "every gate failure
  *except* `ScrollGateNoCapability` must reach `Instance.ForwardScroll`." The rationale given is
  that `ScrollGateUnsupportedPath` (the `-1` sentinel) needs to reach `ForwardScroll` to produce a
  typed `BLOCKED` proto response instead of a silent tmux-native fallback. The plan correctly
  deviates from this invariant for `TooManyViewers` — but it only says to add a new comment
  explaining the new guard, without updating the existing invariant description. A future developer
  reading the existing comment will see it conflict with the guard and may treat the `TooManyViewers`
  exclusion as a bug and "fix" it, restoring the multi-tab toast regression.

  **Remediation**: Task 1.1.1a must include updating the existing comment block at lines 3312–3327
  to enumerate the two classes of "hard-stop" failures (NoCapability: non-Claude program;
  TooManyViewers: multi-viewer silent fallback) and explain why each one silently falls through
  while UnsupportedPath must still reach `ForwardScroll`.

- [ ] **Story 2.1.2a** — `let fetched = false` module-level guard is set eagerly, before the
  network call resolves; a failed first-load fetch permanently suppresses the server default for
  the entire app session.

  In the proposed `useServerScrollDefault.ts`:
  ```ts
  if (fetched) return;
  fetched = true;           // set before the network call
  client.getSessionDefaults({}).then(...).catch((err) => { /* log */ });
  ```
  If `getSessionDefaults` fails (e.g., transient error at startup), `fetched` is already `true`
  and no retry is attempted. For a user on a server configured with `scroll_mode: "local"`, they
  get the new PageUp-forwarding default instead of the operator-intended tmux-native behavior — and
  this persists until they reload the page.

  **Remediation**: Either (a) set `fetched = true` only on success (the fetch resolves to a
  response without network error), or (b) add a retry on failure with a short backoff cap (e.g.,
  one retry after 2 s). Option (a) is the minimal fix; option (b) is better UX. The `.catch` path
  should not set `fetched`, so the next component mount retries the fetch.

- [ ] **Story 2.4.1 (ScrollPagingUpgradeBanner)** — `shouldShow()` only checks `localStorage`;
  it does not consult the server-configured `scroll_mode`. An operator who pre-configures
  `scroll_mode: "local"` *before* upgrading will cause all users to see the banner saying
  "Claude Code sessions now use page-key forwarding by default" — which is factually wrong for
  those users (the server config overrides the flag default, so their behavior has not changed).

  Current check:
  ```ts
  const override = localStorage.getItem(SCROLL_OVERRIDE_KEY);
  if (override === "local" || override === "tui") return false;
  ```
  Missing: `if (serverDefault === "local") return false`.

  **Remediation**: `ScrollPagingUpgradeBanner` should read `scrollSettings.getOverride()` after
  `useServerScrollDefault` has run (or accept the effective override as a prop), and return `false`
  when the effective override is `"local"` — regardless of whether that came from localStorage or
  the server config. Because the hook and banner both mount in `RootShell`, ordering matters: the
  banner should use `scrollSettings.subscribe()` or be rendered after the hook's effect fires, not
  during the synchronous first render.

- [ ] **Stories 3.1 / 3.2 — `useServerScrollDefault` hook has no test coverage planned.** Story
  3.2.1 plans tests for `scrollOverride.ts` changes and `ScrollModeSetting`, but no test story
  covers `useServerScrollDefault.ts`. The two critical behaviors that need tests are: (a) on
  successful fetch the hook calls `setServerDefault` with the response value; (b) on failure
  `fetched` is not stuck to `true` (after the remediation above) and no uncaught exception
  propagates.

  **Remediation**: Add a task to Story 3.2.1 (or a new Story 3.2.2) for
  `useServerScrollDefault.test.ts` covering at minimum: success path (verify `setServerDefault`
  called), failure path (verify `fetched` allows retry), and no-op path (`scroll_mode: "auto"`
  leaves store at code default).

- [ ] **Stories 2.1.2a / 2.3.1a — Plan–research inconsistency on flag default value may confuse
  the implementor.**

  `research/architecture.md` §4 specifies:
  ```go
  config.LoadConfig().GetFeatureFlagWithDefault(featureflags.TerminalAppScrollForwardingClaudeFlagName, true)
  ```
  `plan.md` Task 1.1.2a specifies:
  ```go
  config.LoadConfig().GetFeatureFlagWithDefault(featureflags.TerminalAppScrollForwardingClaudeFlagName,
      services.FeatureFlagDefault(featureflags.TerminalAppScrollForwardingClaudeFlagName))
  ```
  The plan's form is superior (matches the established pattern in `feature_flag_service.go` and the
  existing `wsconn` call for `TerminalResyncExecGateFastLaneFlagName`) — but an implementor who
  reads the arch research first and follows its literal snippet will produce a subtly
  non-canonical call. If the `Spec.Default` field is later changed back to `false` (e.g., a
  rollback), the hardcoded `true` form would not respect it, while `FeatureFlagDefault` would.

  **Remediation**: Add a note to `research/architecture.md` §4 that the plan's `FeatureFlagDefault`
  form supersedes the hardcoded `true` snippet, citing `feature_flag_service.go:135` as the
  canonical pattern. This is a documentation fix, not a code change.

---

## Nitpicks

- **Stories 2.1.2a and 2.3.1a both create `createClient(SessionService, getConnectTransport())`
  inline.** This is existing tech debt (5+ current call sites). The two new sites make a
  `useGetSessionDefaults` custom-hook abstraction slightly more valuable, but the plan's scope
  doesn't warrant the refactor now. Worth a TODO comment in `useServerScrollDefault.ts` and
  `ScrollModeSetting.tsx` pointing to the dedup gap.

- **`scrollbackResultForRequest` gate exclusion chain grows with each new "silent fallback" gate
  case.** Currently `!= NoCapability`; after the fix `!= NoCapability && != TooManyViewers`. A
  predicate like `isSilentFallback(gateFailure ScrollGateFailure) bool` would name the concept
  and avoid a third `&&` extension. Low priority since only two cases exist today, but worth a
  follow-up issue if a third silent-fallback case ever appears.

- **`scroll_mode` empty string and `"auto"` are semantically identical but structurally distinct.**
  The proto field's absence/empty-string is documented as `"auto"`, the UI sends `""` when "auto"
  is selected, and the TypeScript normalizes both. This is handled consistently throughout the
  plan, but the dual-representation is a latent footgun for a future server-side feature that
  wants to distinguish "operator explicitly selected auto" from "operator never touched it." A
  brief design note in `session.proto`'s field comment would prevent future ambiguity.
