# Validation: e2e session-list baseline fixes

## Pre-implementation checklist

- [ ] `research.md` findings reviewed — confirmed selector drifts and open seed question
- [ ] All 16 failing spec files identified and listed in plan
- [ ] Phase A selector fixes authored (can be done without running tests)
- [ ] `e2e-test-conventions` skill reviewed (no `waitForTimeout`, ARIA/testid locators only)

---

## Validation steps

### V1 — Run failing specs after Phase A selector fixes

```bash
cd tests/e2e && bun run test -- \
  browser-passthrough.spec.ts \
  demo.spec.ts \
  mobile-navigation.spec.ts \
  session-list-collapse-groups.spec.ts
```

**Expected:** 0 failures for `browser-passthrough` (session card vs row) and `demo` (groupBy).
If failures remain, trace them to confirm remaining root cause.

### V2 — Run the full 16-spec set after Phase B investigation

```bash
cd tests/e2e && bun run test -- \
  browser-passthrough.spec.ts create-pull-request.spec.ts demo.spec.ts \
  hidden-session-quiet.spec.ts idle-session-chip.spec.ts mobile-navigation.spec.ts \
  review-queue-priority-tiers.spec.ts session-actions-steer-focus.spec.ts \
  session-artifacts.spec.ts session-board-view.spec.ts \
  session-list-collapse-groups.spec.ts session-list-density.spec.ts \
  session-pin.spec.ts session-program-change.spec.ts shell-tabs.spec.ts \
  smoke.spec.ts
```

**Expected:** 0 failures on all 16 spec files in both chromium and chromium-dom projects.

### V3 — Confirm no regressions in the broader test suite

```bash
cd tests/e2e && bun run test
```

**Expected:** No new failures introduced. Any pre-existing failures (from other triage
categories) must still be in baseline — not newly broken by the selector changes.

### V4 — Manual seed DB spot check

```bash
go build -o /tmp/ssq-manual-seed ./tests/demo/seed
mkdir -p /tmp/ssq-seed-verify
/tmp/ssq-manual-seed /tmp/ssq-seed-verify 6
sqlite3 /tmp/ssq-seed-verify/sessions.db \
  "SELECT title, status FROM sessions ORDER BY title;"
```

**Expected output:** 6 rows with titles matching the demo spec's pre-seeded list
(`payment-stripe-integration`, `fix-api-timeout`, `auth-refactor`, `dashboard-redesign`,
`k8s-autoscaling`, `payment-email-notifications`).

### V5 — Confirm `baseline-fail-triage.json` update

After all 16 specs pass locally (or are confirmed fixed):
- `session-list-fixtures-or-ui-drift` category's `rows` count decreases by the number
  of specs confirmed fixed
- Remaining (unfixed) rows are documented with their new root cause
- Fixed rows are moved to `fixed-by-this-pr-verified-locally`

---

## Acceptance criteria gate

| AC | Test | Done? |
|----|------|-------|
| AC-0 | 16 spec files produce 0 session-card/row-not-found failures | V2 |
| AC-1 | Root cause of each row documented | research.md + plan.md |
| AC-2 | browser-passthrough: session-row locator works in list view | V1 |
| AC-3 | demo.spec.ts groupBy locator matches actual aria-label | V1 |
| AC-4 | session-list-collapse-groups groupBy resolves without strict-mode error | V2 |
| AC-5 | Session actions ambiguity scoped within row locator | V2 |
| AC-6 | Seed path confirmed correct or mismatch documented | V4 |
| AC-7 | baseline-fail-triage.json updated | V5 |
| AC-8 | No waitForTimeout, locators use data-testid or ARIA roles | Code review |
