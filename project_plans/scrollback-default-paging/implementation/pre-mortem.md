# Pre-Mortem: scrollback-default-paging
**Date**: 2026-11-19

---

## P1 Risks

| Scenario | Likelihood | Mitigation in plan | Recommended prevention |
|---|---|---|---|
| **Flag flip ships without the guard clause fix** (Scenario 1) — Story 1.1.2 merges before 1.1.1; every normal-buffer session (`NotAltScreen`), every busy Claude session (`UnsafeStatus`), and every multi-tab session (`TooManyViewers`) shows a BLOCKED toast on scroll-up | High | Plan states "Story 1.1.1 MUST be merged (or included in the same PR/commit) before Story 1.1.2" with an explicit ordering constraint block | Ship 1.1.1 and 1.1.2 in the **same PR/commit** — the plan recommends this but does not enforce it. A two-PR workflow with no branch protection rule is the failure path. Add a task to the merge checklist confirming guard and flag flip are in the same diff. |

---

## P2 Risks

| Scenario | Likelihood | Mitigation in plan | Recommended prevention |
|---|---|---|---|
| **`ScrollGateUnsafeStatus` toast regression on upgrade** (Scenario 7) — The guard clause in Task 1.1.1a is partially implemented: `TooManyViewers` and `NotAltScreen` are silenced but `UnsafeStatus` is not. Busy Claude sessions show BLOCKED toasts. | Medium | Story 1.1.1 covers all three failures in a single task with an explicit multi-condition guard expression. Task 3.1.1a adds a table-driven test for all three cases. | The test coverage in Task 3.1.1a is the right control. Ensure `TestScrollbackResultForRequest_SilentFallbackCases` is not skipped or stubbed and that the busy-session case is explicitly verified before 1.1.2 merges. |
| **localStorage `"auto"` bypass** (Scenario 5) — `setServerDefault` is implemented as "absent or `'auto'` → use server" instead of the spec'd "absent only → use server." A user who explicitly clicked Auto-detect has their choice silently overridden if the server config is `"local"`. | Medium | The layering code in Task 2.1.1a explicitly handles the `stored === "auto"` case as a distinct branch before the `serverDefault` fallback. AC in Story 2.1.1 covers this. Task 3.2.1a includes an explicit test for this case. | The planned unit test `scrollOverride.test.ts` case (c) — "explicit `'auto'` in localStorage + server default `'local'` → `'auto'` wins" — is the control. Do not let Story 2.1.1 be marked done until this test passes. |
| **Proto field number collision** (Scenario 6) — Field 16 is reserved for `scroll_mode` in `SessionDefaultsConfig`. A concurrent PR adds a different field at 16; one silently wins at the wire level. | Low | Proto files are version-controlled; `make proto-gen` runs `protoc` which rejects duplicate field numbers. A git merge conflict makes the collision visible during review. | Proto field number collisions produce a `protoc` compile error — `make proto-gen` will fail in CI. The existing CI gate on `make build` catches this. No additional control needed beyond normal PR review. |
| **Performance: `GetSessionDefaults` called on every terminal open** (Scenario 8) — `useServerScrollDefault` fires a ConnectRPC call, and the existing `useStaleSessionConfig` already makes 46+ duplicate `GetSessionDefaults` calls on first render (noted in plan as pre-existing debt). | Low | `useServerScrollDefault` uses a module-level `let fetched = false` guard that limits calls to exactly one per page-process lifetime, regardless of how many terminal components mount. | The `fetched` guard is correct. The pre-existing 46+ call issue from `useStaleSessionConfig` is pre-existing debt explicitly noted as out of scope. No new regression is introduced. This risk can be downgraded to P3 on confirmation that the guard is module-level (not component-level). |

---

## P3 Risks

| Scenario | Likelihood | Mitigation in plan | Recommended prevention |
|---|---|---|---|
| **`fetched` permanently true after network failure** (Scenario 2) — `fetched = true` is set before the `Promise` resolves in `useServerScrollDefault`. On a 503, `serverDefault` is never populated; the hook never retries because `fetched` is already `true`. | Low | On failure, the hook falls through to the `"auto"` code default — a sensible fallback that is correct for the majority of installs. The error is logged via `console.error`. | Move `fetched = true` into the `.then()` callback (after success), or reset `fetched = false` inside the `.catch()` to allow a retry on the next component mount cycle. This is a one-line fix with no other risk. |
| **Scroll mode setting not visible to desktop users** (Scenario 3) — `ScrollModeSetting` is added to the existing `/settings` page, not a new URL. `route-meta.test.ts` checks page-level `title` and `guard` metadata by URL. | Low | The plan explicitly says "(verify settings page row exists; no change needed if already present)" — the `/settings` route is already registered. The `route-meta.test.ts` CI gate would catch a missing row. | No action needed. The component is added inside an existing page, not a new URL. `make test` catches any `route-meta.ts` drift. |
| **`scroll_mode` in `SessionDefaults` survives a config downgrade** (Scenario 4) — A user sets `scroll_mode: "tui"` via UI. On downgrade to a version without this field, the field is silently ignored on load; the user reverts to `"auto"` without warning. | Low | `omitempty` prevents any serialization noise or parse errors — the downgrade is clean, just lossy. This is expected behavior for `omitempty` config fields throughout the codebase. | Document the downgrade behavior in `docs/reference/state-isolation.md` or the feature's migration notes: "Downgrading to a version before scrollback-default-paging reverts `scroll_mode` to `'auto'`; re-apply the preference after re-upgrading." |

---

## Summary

**P1: 1 | P2: 4 | P3: 3**

**Top risk**: Story 1.1.2 (flag flip) merging before Story 1.1.1 (guard clauses) — caused by a documented ordering constraint that is advisory but not enforced by CI or PR structure. All users who scroll in a normal-buffer session, a busy Claude session, or a multi-tab session would receive BLOCKED toasts immediately on upgrade.

**Plan's own mitigation**: The plan correctly identifies this risk, documents the ordering constraint prominently, and recommends shipping both stories in the same PR. The mitigation is sound if followed. The gap is that it relies on the implementer reading and honoring the constraint rather than a structural enforcement (same-PR requirement or a CI check that fails if the flag default is `true` without the guard expressions present).

**Highest-confidence residual control**: Task 3.1.1a's `TestScrollbackResultForRequest_SilentFallbackCases` table-driven test, which covers all three silent-fallback gate failures with the flag on. If this test is committed before the flag flip, any regression in the guard would cause a test failure before the flip merges.
