# Validation: fix-e2e-ci-baseline-failures

## Adversarial review pass

### Challenge 1: Is "increase the timeout" for escalation-reasoning really the right fix?

**Claim:** Increasing `waitForSessionInQueue` from 20 000 ms to 45 000 ms will make
the test reliable on CI.

**Adversarial case:** If the root cause is not timeout tightness but a logic bug — e.g.
the ReviewQueuePoller uses session `sessionId` instead of session `title` as the queue
key, or the echo text is not what the pattern scanner expects — then increasing the
timeout delays the failure rather than fixing it. The spec states "queue had 3 items"
at the 20 s mark, meaning the seeded sessions are in the queue but the new session is
not. This rules out "queue is empty / poller not running" and points specifically to
the new session's criteria not being met.

**Verdict:** The timeout increase is necessary but should be paired with a code read
of `ReviewQueuePoller` to confirm the PTY pattern that triggers enqueue matches what
`simulateApprovalPrompt` writes. If the echo text has changed, a timeout increase
would never fix it. Mark this as INFERRED until the poller pattern is VERIFIED.

**Action added:** Before increasing the timeout, read `session/review_queue_poller.go`
(or equivalent) to confirm the trigger pattern matches `echo 'Do you want to proceed?'`.

---

### Challenge 2: Is bun guaranteed to be on the CI runner's PATH when parity-diff runs?

**Claim:** Changing `run('node', [...])` to `run('bun', [...])` will fix the ESM/TS
issue on CI.

**Adversarial case:** The parity-diff subprocess runs as a child process of the
Playwright worker. If `bun` is not on `PATH` for that subprocess, it will fail with
`ENOENT` — a different error mode, but still non-zero exit, still failing. The CI
workflow YAML must be checked to confirm `bun` is installed and on `PATH` for the
e2e job.

**Verdict:** High confidence — the project already uses Bun for all web-app work and
the e2e tests are run via `bun run test`. Bun is very likely on `PATH`. But this must
be VERIFIED by reading the CI workflow YAML before the PR is merged.

**Action added:** Read `.github/workflows/e2e.yml` (or equivalent) to confirm `bun`
is set up in the e2e job. If not, add `npx tsx` as the fallback runner.

---

### Challenge 3: Does deferred-to-triage-json correctly unblock CI?

**Claim:** Adding `jules-settings.spec.ts` and `remote-workspaces.spec.ts` to
`baseline-fail-triage.json` will cause the CI baseline comparison to skip those
failures and report green.

**Adversarial case:** The `e2e-baseline-compare.test.ts` file drives the CI gate.
If its logic is "fail if any spec in the current run fails and is NOT in the triage
baseline", then adding to `baseline-fail-triage.json` does correctly unblock CI.
But if the gate logic is different — e.g. it cross-references against `next-e2e-baseline.json`
rather than `baseline-fail-triage.json` — adding to the wrong file would have no effect.

**Action added:** Read `tests/e2e/baseline/e2e-baseline-compare.test.ts` to confirm
which file controls the CI gate and that adding entries there is the correct mechanism.

---

### Challenge 4: Does the CSS fix for up-next-tabs hide accessible content?

**Claim:** Applying `overflow: hidden` or `word-break: break-word` to the overflowing
element in the PRS tab will pass the DOM measurement test.

**Adversarial case:** If `overflow: hidden` is applied to a container that holds
interactive controls (buttons, links, inputs) rather than just text, those controls
become unreachable at 320 px — a WCAG 1.4.10 (Reflow) violation worse than the
overflow itself. The test measures `scrollWidth - clientWidth ≤ 0` but does not verify
that all controls remain visible and operable.

**Verdict:** This is a real risk. The CSS fix must be chosen carefully based on what
overflows. `word-break: break-word` on text nodes is safe. `overflow: hidden` on a
flex container is not. `min-width: 0` on a flex child is usually safe if the content
reflows. The fix must be verified not just by DOM measurement but by a quick visual
inspection at 320 px.

---

### Challenge 5: Is the unfinished-work fix sufficient for all 24 tests (2 fail + 22 skipped)?

**Claim:** Fixing the `git push origin main` in `beforeAll` will make the 2 failing
tests pass and allow the 22 skipped tests to run.

**Adversarial case:** The 22 skipped tests may be skipped for reasons unrelated to
the `beforeAll` failure. If they use `test.skip()` conditionally based on a feature
flag or platform check, fixing the git push does not un-skip them.

**Verdict:** INFERRED — most likely the 22 skips cascade from `beforeAll` failing,
since Playwright marks all tests in a file as skipped/failed when `beforeAll` throws.
But the skip reason should be confirmed by reading the spec more carefully.

**Action added:** Re-read `unfinished-work.spec.ts` to confirm the 22 skips are from
`beforeAll` cascade, not from explicit `test.skip()` calls.

---

## Validation of requirements completeness

The 8 ACs in `requirements.md` cover:
- AC 1–6: one per failing spec (testable: CI pass/fail)
- AC 7: end-to-end CI green gate
- AC 8: no regression in previously-passing specs

**Gap:** No AC for "the two deferred specs have tracking issue references in
`baseline-fail-triage.json`". The triage entries should require real issue URLs,
not placeholder text, to prevent the deferral from becoming permanent without
accountability. Consider adding a sub-criterion to AC 2 and AC 3.

---

## Final assessment

The plan is sound. Five of the six failures have targeted, low-risk fixes.
The remaining two (Jules Settings, Remote Workspaces) are correctly deferred.
The main open question before coding is whether the `bun` subprocess fix will work
on CI — that one VERIFY step gates Tasks 1–3 shipping safely.

**Confidence:** HIGH that Tasks 1–4 will fix their respective failures.
**Confidence:** MEDIUM that Tasks 5–6 correctly use `baseline-fail-triage.json`
(pending reading `e2e-baseline-compare.test.ts`).
