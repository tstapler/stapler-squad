# Plan: Fix 48 e2e baseline failures — session-list-fixtures-or-ui-drift

## Approach

Two confirmed selector drifts account for a large portion of the 48 rows.
A targeted investigation run is needed to confirm runtime causes before all
fixes can land. The plan is split into three phases:

**Phase A — Confirmed selector fixes (can be authored without running tests)**
**Phase B — Investigation run (run 16 failing specs with Playwright traces)**
**Phase C — Finish fixes and baseline update (depends on B)**

---

## Phase A — Confirmed selector fixes

### A1. Fix `select[aria-label="Group sessions by"]` exact-match locators

**Root cause:** `SessionList.tsx` uses `aria-label="Group sessions by (keyboard: G)"`.
CSS attribute selector `[aria-label="Group sessions by"]` is an exact match and fails.

**Files to change:**
1. `tests/e2e/pages/SessionsPage.ts:15`
   - Change: `page.locator('select[aria-label="Group sessions by"]')`
   - To: `page.locator('select[aria-label="Group sessions by (keyboard: G)"]')`
   - Note: `SessionBoard.tsx` has `aria-label="Group sessions by"` (no hint) and is in
     board view only. Use a partial-match selector for forward compatibility:
     `page.locator('select').filter({ has: page.locator('[aria-label*="Group sessions by"]') })`
     OR simply `page.getByLabel('Group sessions by')` (Playwright getByLabel does
     substring match by default).

2. `tests/e2e/demo.spec.ts:270`
   - Change: `page.locator('select[aria-label="Group sessions by"]').first()`
   - To: `page.getByLabel('Group sessions by').first()`

3. `tests/e2e/website-demos/clips.ts:28`
   - Same fix as demo.spec.ts

### A2. Fix `session-card`-only locators in list-view specs

**Root cause:** `data-testid="session-card"` is rendered only in Board view.
Default view is "list" → `data-testid="session-row"`. Specs must handle both.

**Files to change:**
1. `tests/e2e/browser-passthrough.spec.ts:38,53,67` (all `session-card` locators)
   - Change: `page.locator('[data-testid="session-card"]').filter(...)`
   - To: `page.locator('[data-testid="session-card"], [data-testid="session-row"]').filter(...)`

2. `tests/e2e/mobile-navigation.spec.ts:26`
   - Change: `page.locator('[data-testid="session-card"]').first()`
   - To: `page.locator('[data-testid="session-card"], [data-testid="session-row"]').first()`

---

## Phase B — Investigation run

Run the 16 failing specs locally with:
```bash
cd tests/e2e
npx playwright test \
  browser-passthrough.spec.ts \
  demo.spec.ts \
  idle-session-chip.spec.ts \
  mobile-navigation.spec.ts \
  review-queue-priority-tiers.spec.ts \
  session-actions-steer-focus.spec.ts \
  session-artifacts.spec.ts \
  session-board-view.spec.ts \
  session-list-collapse-groups.spec.ts \
  session-list-density.spec.ts \
  session-pin.spec.ts \
  session-program-change.spec.ts \
  shell-tabs.spec.ts \
  smoke.spec.ts \
  hidden-session-quiet.spec.ts \
  create-pull-request.spec.ts \
  --reporter=html --trace=on
```

**What to look for in traces:**
- For seeded-session failures: does the page show any sessions at all? If not, check
  the seed binary exit code in the test-server startup log
  (`<testDir>/logs/staplersquad.log`).
- For `idle-session-chip.spec.ts`: confirm that `slotTmp("e2e-idle-chip")` resolves to
  the path the spec injects, and that `session-row`/`session-card` has text content
  containing that path.
- For `smoke.spec.ts`: which of the 3 tests fail in both projects? Check if
  `review-queue` testid is found and if the navigation labels are present.
- For `create-pull-request.spec.ts`: does the session appear in the list at all?
  If not, is it in the ListSessions response? (Check Network tab in trace.)

### B1. If seeded sessions are absent

Confirm whether the `seed-demo` binary compilation succeeds and writes the correct DB:
```bash
cd tests/e2e
TEST_SERVER_BINARY=./stapler-squad node -e "
  const { prepareSharedAssets } = require('./helpers/test-server.ts');
  prepareSharedAssets().then(a => console.log(JSON.stringify(a)));
"
```
Or manually: build the binary and seed binary, run seed, then inspect the DB:
```bash
go build -o /tmp/ssq-test-binary ./
go build -o /tmp/seed-demo ./tests/demo/seed
mkdir -p /tmp/ssq-test-dir
/tmp/seed-demo /tmp/ssq-test-dir 6
sqlite3 /tmp/ssq-test-dir/sessions.db "SELECT title, status FROM sessions;"
```
Expected: 6 rows with titles like `payment-stripe-integration`, `fix-api-timeout`, etc.

---

## Phase C — Finish fixes (after Phase B results)

### C1. Fix any runtime seed issue

If Phase B confirms seed is broken: fix seed DB path, schema mismatch, or seed binary
compilation error.

### C2. Fix "Session actions" ambiguity

Scope `getByRole('group', { name: 'Session actions' })` within a specific session-row
locator. The pattern is:
```ts
const row = page.locator('[data-testid="session-row"]').filter({ hasText: title });
const actions = row.getByRole('group', { name: 'Session actions' });
```
Apply this scoping in the failing specs (determine exact locations from Phase B traces).

### C3. Fix `smoke.spec.ts` failures

Based on Phase B findings: if the `review-queue` testid is present but hidden, adjust
the timeout or wait condition. If navigation labels changed, update the locators.

### C4. Fix remaining timing-sensitive specs

For specs where sessions are created via API and immediately checked (possibly before
the UI poll cycle completes), add a reload after session creation:
```ts
await client.createSession({...});
await page.reload({ waitUntil: 'domcontentloaded' });
```
Or use `SessionClient.waitForSessionsActive()` before navigating.

### C5. Update `baseline-fail-triage.json`

Move the 48 `session-list-fixtures-or-ui-drift` rows from that category to
`fixed-by-this-pr-verified-locally` (or remove them from the fail triage entirely if
all pass on the baseline re-record).

---

## Adversarial review

### Challenge 1: "Phase A fixes might over-broaden selectors"

Using `page.getByLabel('Group sessions by')` with substring matching might pick up
multiple elements if both SessionList and SessionBoard are in the DOM simultaneously
(e.g. during a view mode transition). **Response:** Both are never simultaneously in the
DOM; the view mode toggle renders one or the other exclusively. Even if both were
present, Playwright's `.first()` call would pick the first visible one, and the
SessionBoard's groupBy select is in a hidden tree when list mode is active.

### Challenge 2: "Combined selector approach breaks when board view is explicitly tested"

Specs for the board view (e.g. `session-board-view.spec.ts`) explicitly click the board
toggle before looking for `session-card`. The combined selector would match `session-row`
in list view before the click, then find `session-card` after. **Response:** The combined
selector has no downside here — it matches whatever is rendered. If a spec needs to
assert specifically that board layout is active, it should use the `aria-pressed` attribute
on the view-mode toggle button, not rely on `session-card` being uniquely rendered.

### Challenge 3: "Phase B is a prerequisite gate; Phase A might not fully fix things"

True. Phase A fixes 2 confirmed issues. The 16 specs contain at least 3 more failure
modes (seed, timing, ambiguity). **Response:** Phase A ships as a preliminary PR; Phase B
findings drive a follow-on PR. The baseline-fail-triage.json update waits for the
Phase C PR.

### Challenge 4: "getByLabel substring match might be too permissive"

If another control on the page has a label containing "Group sessions by", the locator
could match unexpectedly. **Response:** No other label in the codebase contains this
string (confirmed by grep). The only labels are `"Group sessions by (keyboard: G)"` in
SessionList and `"Group sessions by"` in SessionBoard. The substring match is safe.

---

## Files changed summary

| File | Change |
|------|--------|
| `tests/e2e/pages/SessionsPage.ts` | groupBySelect → `getByLabel('Group sessions by')` |
| `tests/e2e/demo.spec.ts` | groupBy locator → `getByLabel('Group sessions by')` |
| `tests/e2e/website-demos/clips.ts` | groupBy locator → `getByLabel('Group sessions by')` |
| `tests/e2e/browser-passthrough.spec.ts` | session-card → combined selector |
| `tests/e2e/mobile-navigation.spec.ts` | session-card → combined selector |
| `tests/e2e/baseline/baseline-fail-triage.json` | Move fixed rows |
| Possibly: `tests/e2e/smoke.spec.ts` | Adjust locators after investigation |
| Possibly: other specs | Timing fixes, action-ambiguity scoping |
