# Research: e2e session-list baseline fixes

## Verified root causes (runtime, supersedes the static findings below)

Run of the 16 specs on a Bun build before any change: 22 failed, 111 passed (chromium).
H1 (seeded sessions absent) is refuted: every page snapshot lists the seeded rows, so the
seed binary and the server use the same `<testDir>/sessions.db`.

Rows = baseline rows (spec x project).

| Spec | Rows | Class | Cause | Outcome |
|---|---|---|---|---|
| browser-passthrough | 4 | H2-selector-card | card-only locator; rows show branch, not title | fixed |
| create-pull-request | 6 | other | rows show branch, not title; PR items are in the collapsed "Workflow" menu section | fixed |
| demo | 2 | H2-label | exact `aria-label` match; control is behind "Filters" | fixed |
| hidden-session-quiet | 2 | other | entry is under collapsed "Recent activity" | fixed |
| idle-session-chip | 2 | other | filtered by a path the row truncates | fixed |
| mobile-navigation (scroll) | 2 | other | narrow viewport starts on the detail pane | fixed |
| review-queue-priority-tiers | 2 | other | filtered by a path the row truncates | fixed |
| session-actions-steer-focus | 2 | other | rows show branch, not title; "Modes" section collapsed | fixed |
| session-artifacts | 2 | other | `getByRole("listitem").first()` hit the side nav | fixed |
| session-board-view | 2 | other | passed without changes | fixed |
| session-list-collapse-groups (AC 6) | 2 | H2-label | group-by select is behind "Filters" | fixed |
| session-list-collapse-groups (AC 3) | 2 | app bug | reload overwrites the saved collapsed set with `[]`, even with stable pane ids; a profile with no saved layout also gets new ids. Mechanism not isolated | fixme |
| session-list-density | 2 | other | programmatic focus after a click has no `:focus-visible` ring | fixed |
| session-pin | 4 | other | rows show branch, not title | fixed |
| session-program-change | 4 | other + app bug | rows show branch, not title; program switch did not bump `updatedAt`, so the list stayed stale | fixed (server) |
| shell-tabs (Ctrl+T) | 2 | app bug | Ctrl+T inside the terminal opens no dialog | fixme |
| shell-tabs (action menu) | 2 | H2-ambiguity + app bug | substring "Session actions" matched every row; embedded detail has no header menu | fixme |
| smoke | 4 | other | "Sessions" text matched twice; filters hidden on an empty queue | fixed |

"Rows show branch, not title": `SessionRow.tsx` `displayName` is `branch || title` when the
Branch column is hidden. Specs now use `sessionEntry()`, which matches the row's `aria-label`.

Also found, not a baseline row: tapping a session on a narrow viewport adds its tab but leaves
"Sessions" selected (`mobile_should_showDetailPane_When_sessionCardTapped`, was silently
skipping, now `test.fixme`).

Follow-up backlog items: collapsed groups `5acaddf3`, mobile tap `21a2d7ef`, Ctrl+T and
action menu `4006d95d`.

## Static findings (pre-run)

## Methodology

Static code analysis of:
- `tests/e2e/baseline/baseline-fail-triage.json` — triage categorization
- 16 failing spec files and their page-object helpers
- `web-app/src/components/sessions/SessionList.tsx` — aria-labels, `viewMode` prop
- `web-app/src/components/sessions/SessionCard.tsx` and `SessionRow.tsx` — `data-testid`s
- `web-app/src/components/pane/PaneSplitRenderer.tsx` — view-mode context
- `tests/e2e/helpers/test-server.ts` — seed/startup sequence
- `tests/demo/helpers.go` — seed DB path resolution
- `config/config.go` — `STAPLER_SQUAD_TEST_DIR` / `GetConfigDir()` path

---

## Finding 1 — `aria-label` drift on the Group-by selector (confirmed)

**File:** `web-app/src/components/sessions/SessionList.tsx:1141`

Actual label:
```tsx
aria-label="Group sessions by (keyboard: G)"
```

Broken locators in e2e tests (exact CSS attribute match, fails to match):
| File | Locator |
|------|---------|
| `tests/e2e/demo.spec.ts:270` | `page.locator('select[aria-label="Group sessions by"]').first()` |
| `tests/e2e/pages/SessionsPage.ts:15` | `page.locator('select[aria-label="Group sessions by"]').first()` |
| `tests/e2e/website-demos/clips.ts:28` | `page.locator('select[aria-label="Group sessions by"]').first()` |

`SessionBoard.tsx:949` has `aria-label="Group sessions by"` (no keyboard hint) —
only rendered in Board view. The list-mode selector is broken; the board-mode
selector would only work after switching to board view.

`session-list-collapse-groups.spec.ts:47,126` uses `page.getByLabel('Group sessions by')`.
Playwright's `getByLabel` with a string uses **substring, case-insensitive** matching by
default (exact=false), so it **does** match `"Group sessions by (keyboard: G)"`. This is
NOT broken.

---

## Finding 2 — `session-card` testid only rendered in Board view (confirmed)

**Files:** `web-app/src/components/sessions/SessionCard.tsx:630`,
`web-app/src/components/pane/PaneSplitRenderer.tsx:326-329`

`data-testid="session-card"` is on `SessionCard`, which is rendered only by `SessionBoard`
(board view). The default view mode is `"list"` (from
`web-app/src/lib/hooks/useSessionViewMode.ts`: `raw === "board" ? "board" : "list"`),
which renders `SessionList` → `SessionRow` → `data-testid="session-row"`.

Broken locators that query only `session-card`:
| File | Locator |
|------|---------|
| `tests/e2e/browser-passthrough.spec.ts:38,53` | `page.locator('[data-testid="session-card"]').filter(...)` |
| `tests/e2e/mobile-navigation.spec.ts:26` | `page.locator('[data-testid="session-card"]').first()` |

Correctly written locators (combined, present in many other specs):
```ts
page.locator('[data-testid="session-card"], [data-testid="session-row"]')
```
Used in `SessionsPage.getSessionCard()`, `shell-tabs.spec.ts`, and many others.

---

## Finding 3 — "Session actions" group ambiguity (confirmed)

**File:** `web-app/src/components/sessions/SessionRow.tsx:617`

```tsx
<span className={actionsStyle} role="group" aria-label="Session actions">
```

Each rendered row produces one `"Session actions"` group. With 6 seeded demo sessions
(plus live sessions), `page.getByRole('group', { name: 'Session actions' })` returns 15+
elements. Playwright's strict-mode assertion (`.toBeVisible()`, `.click()`) throws when
the locator resolves to multiple elements.

Affected specs (approximate — exact usage sites require running to confirm):
- `session-actions-steer-focus.spec.ts`
- `session-artifacts.spec.ts`
- `create-pull-request.spec.ts` via `card.getByRole("button", { name: /more session actions|more actions/i })`

The `getByRole("button")` call scoped within a `card` locator is correctly scoped.
The issue is upstream: the `card` locator itself may resolve to multiple elements when
the session title regex matches multiple rows.

---

## Finding 4 — Seed → server DB path is consistent (no path mismatch found)

Seed binary writes: `filepath.Join(dir, "sessions.db")` where `dir` = `--test-dir`.
Server reads from `STAPLER_SQUAD_TEST_DIR` → `config.GetConfigDir()` → `sessions.db`
in the same directory.

The startup sequence in `test-server.ts:startOnce()`:
1. `cleanupTestDir()` — deletes `testDir`
2. `seedDemoData()` — `seed-demo <testDir> 6` → writes `<testDir>/sessions.db`
3. `seedHiddenSession()` — appends hidden session
4. Server process starts with `--test-dir <testDir>`

The seed tool writes the same path the server reads.  No path mismatch. **H1 is not
confirmed** by static analysis — if seeded sessions are missing in a live run, the cause
would be a runtime issue (seed binary compilation failure, DB schema mismatch, or server
re-initialising the DB) that must be diagnosed by running.

---

## Finding 5 — `smoke.spec.ts` failures likely unrelated to seeded sessions

`smoke.spec.ts` has 3 tests. Its 4 baseline fails (2 tests × 2 projects) do NOT look
for session cards/rows filtered by text.  Most likely candidates:
- "review queue page loads successfully" → looks for `[data-testid="review-queue"]`
- "navigation header is present" → looks for `'Sessions'`, `'Review Queue'`, `'New Session'`

A label change (e.g. "Sessions" → "Session List") or a testid rename on the review queue
component would explain this. This needs a targeted investigation run.

---

## Finding 6 — `create-pull-request.spec.ts` uses `SessionsPage.getSessionCard()` (correctly)

The spec creates a session via API, then uses `sessionsPage.getSessionCard(title)` which
uses the combined `session-card, session-row` selector. The locator itself is correct.
If the spec fails it is likely because:
1. The session card is not visible within 10 s (possible if `WatchSessions` is blocked and
   the UI's poll hasn't fired yet); or
2. The session has a status that the UI doesn't render (e.g. `Stopped`).

---

## Summary of root causes by spec

| Spec | Rows | Root cause | Fix path |
|------|------|------------|---------|
| `browser-passthrough.spec.ts` | 4 | `session-card` only in board view | Use combined selector |
| `demo.spec.ts` | 2 | `select[aria-label="Group sessions by"]` exact match fails | Update aria-label to exact match or use `getByLabel` |
| `idle-session-chip.spec.ts` | 2 | H1 or timing (session inject + wait) | Run to confirm |
| `mobile-navigation.spec.ts` | 2 | `session-card` only in board view | Use combined selector |
| `session-list-collapse-groups.spec.ts` | 4 | Timing: creates sessions via API then immediately checks | `waitForSessionsActive` guard or reload |
| `session-list-density.spec.ts` | 2 | H1 or timing | Run to confirm |
| `smoke.spec.ts` | 4 | Unrelated — testid/label change on review queue or nav | Targeted investigation |
| Others (8 specs, 32 rows) | 32 | H1 (seeded sessions) or view-mode card/row mismatch | Run to confirm |

---

## Open Questions

1. **What exactly causes `idle-session-chip.spec.ts` to fail?** The injected session is in
   the ListSessions response; the row is filtered by `/tmp/e2e-idle-chip` (a path, not a
   title). If the app renders the path in a hidden element (e.g. aria-label only), the
   `.filter({ hasText: ... })` might not find it. Requires running the spec with Playwright
   traces.

2. **Does `smoke.spec.ts` fail because `review-queue` testid was renamed?** Static search
   shows `[data-testid="review-queue"]` locator; a quick grep of the source for that testid
   would confirm.

3. **Do any specs depend on the demo sessions being in Running status?** The demo sessions
   are seeded as Paused/Ready/NeedsApproval; a spec that filters for Active sessions would
   miss them.
