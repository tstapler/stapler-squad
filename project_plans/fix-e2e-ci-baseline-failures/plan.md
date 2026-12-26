# Plan: fix-e2e-ci-baseline-failures

## Goal
Make all 6 newly-failing e2e spec files pass on the CI Next build without
breaking any previously-passing spec.

## Approach

Three of the six failures are single-file, one-to-three-line fixes (XS).
One is a CSS layout bug requiring DOM inspection (S).
Two are ahead-of-implementation specs for unreleased features (L); these are
handled by adding them to `baseline-fail-triage.json` with issue references,
not by implementing the full features here.

The fixes can be developed and reviewed independently and batched into one PR
(or two PRs: quick fixes first to unblock CI, feature deferrals second).

---

## Tasks

### Task 1 — Fix `unfinished-work.spec.ts` git push (XS, test)
**File:** `tests/e2e/unfinished-work.spec.ts`
**Change:** In `beforeAll`, after `git commit -m "init"`, add
`execSync('git branch -M main', { cwd: testSeedDir })` before `git push origin main`.

Alternatively, change the push to `git push origin HEAD:main`.
**Rationale:** CI runners default to `init.defaultBranch=master`; the clone creates
branch `master`, so the push to `main` fails. This is a one-line fix already
identified in the spec's own comment.
**Estimate:** 30 m

### Task 2 — Fix `parity-diff-selftest.spec.ts` node→bun subprocess (XS, test)
**File:** `tests/e2e/tools/parity-diff-selftest.spec.ts`
**Change:** Find the `run('node', [...])` call that invokes `parity-diff.ts` and
change it to `run('bun', ['run', ...])` (or `run('bun', [...])` depending on how
`run()` is typed). Bun natively handles TS+ESM; this is consistent with the
project's "always use Bun" convention.
**Rationale:** `parity-diff.ts` uses ESM `import` and `import.meta.dirname`. Plain
`node --no-warnings` does not support ESM TS without additional flags. Bun does.
**Estimate:** 30 m

### Task 3 — Increase `escalation-reasoning.spec.ts` queue-poll timeout (XS, test)
**File:** `tests/e2e/escalation-reasoning.spec.ts`
**Change:** Increase the `timeoutMs` passed to `waitForSessionInQueue` from 20 000 ms
to 45 000 ms (or whatever the per-spec test timeout permits). Optionally, add a
small `waitFor` (e.g. `page.waitForTimeout(500)`) after `simulateApprovalPrompt`
to let the PTY echo flush before the poller's next scan.
**Rationale:** On a loaded CI runner, `waitForSessionStarted` can take up to 15 s,
leaving only 5 s for the poller to pick up the echo — one missed tick is enough
to exceed the deadline.
**Estimate:** 30 m

### Task 4 — Fix `up-next-tabs.spec.ts` horizontal overflow at 320 px (S, frontend)
**Files:** `tests/e2e/up-next-tabs.spec.ts` (read), then the React component(s)
rendered by `/unfinished?tab=prs` at 320 px.
**Steps:**
1. Run the specific test locally with headed Playwright at 320 px (or add a
   temporary screenshot assertion) to identify which element overflows.
2. Inspect the element's CSS — look for fixed widths, `white-space: nowrap`,
   flex rows that don't wrap, or missing `min-width: 0`.
3. Apply the minimal CSS fix: `overflow: hidden`, `word-break: break-word`,
   `min-width: 0`, or `flex-shrink: 1` as appropriate.
4. Re-run the spec to confirm the DOM measurement is ≤ 0.
**Estimate:** 2 h

### Task 5 — Add `jules-settings.spec.ts` to baseline-fail-triage.json (XS, test)
**File:** `tests/e2e/baseline/baseline-fail-triage.json`
**Change:** Add an entry for `jules-settings.spec.ts` with:
- `reason`: "Jules Settings feature not yet implemented"
- `tracking`: link to the issue/item that will implement the Jules integration
- `skipAllTests`: false (record per-test failures, not a blanket skip)
**Prerequisite:** Create a new backlog item or GitHub issue for the Jules Settings
implementation so the reference is real. Record its URL in the triage entry.
**Note:** The spec itself does not need to change — it was written correctly as
a spec-first test. It will pass automatically once the feature is implemented.
**Estimate:** 30 m

### Task 6 — Add `remote-workspaces.spec.ts` to baseline-fail-triage.json (XS, test)
**File:** `tests/e2e/baseline/baseline-fail-triage.json`
**Change:** Add an entry for `remote-workspaces.spec.ts` analogous to Task 5.
**Additional investigation:** Read the CI workflow YAML to confirm whether `sshd`
is available on the runner image. If not, the CI environment also needs a note
in the triage entry. This is a secondary fix; the primary is the missing UI feature.
**Estimate:** 30 m

### Task 7 — Update next-e2e-baseline.json and confirm CI green (infra)
After merging Tasks 1–6, re-run the CI Next-build job and re-record the baseline
so the new entries are reflected correctly. Verify zero unexpected failures in all
six previously-failing specs.
**Estimate:** 1 h

---

## Sequencing

```
Task 1 (unfinished-work git push)  ─┐
Task 2 (parity-diff node→bun)       ├─► PR-A "Fix CI-environment e2e failures"
Task 3 (escalation-reasoning timeout)┘

Task 4 (up-next-tabs CSS)          ─┐
Task 5 (jules-settings triage)      ├─► PR-B "Triage ahead-of-implementation specs"
Task 6 (remote-workspaces triage)  ─┘

Task 7 (baseline re-record)        → after PR-A and PR-B land
```

Both PRs can be opened simultaneously; Task 7 follows after both merge.

---

## Risk register

| Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|
| `bun` not on CI PATH when parity-diff subprocess runs | Low | Medium | Check CI workflow YAML; fall back to `npx tsx` if needed |
| 45 s timeout makes escalation-reasoning flaky in the other direction (overall test timeout) | Low | Low | Playwright test timeout is 30 s by default; bump test timeout for this spec if needed |
| up-next-tabs overflow fix hides content (overflow:hidden on wrong element) | Medium | Medium | Use DOM measurement to verify content is accessible, not just visually hidden |
| Jules/remote-workspaces triage entries require issue refs that don't exist yet | Low | Low | Create the issues first; they can be stubs |
| CI baseline re-record runs against a different commit and picks up new noise | Low | Medium | Pin to a known-good SHA before re-recording |

## Reconciliation at implementation time (main a1ba869)

Checked against [E2E full run 52017501055](https://github.com/tstapler/stapler-squad/actions/runs/52017501055):

- Tasks 5 and 6 dropped: `jules-settings` and `remote-workspaces` pass, so both features exist and there is nothing to defer.
- Tasks 1-3 applied as hardening; those specs already pass there.
- Task 4: the overflow was the auth-method tab row in the add-account panel (23px); it now wraps.
- Added: the one flaky `unfinished-work` row. Dismiss consumed the shared fixture, and Reattach skipped itself when another item sorted first.
- Task 7: no re-record; only the two repaired `up-next-tabs` rows move to `pass`.
