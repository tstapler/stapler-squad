# Requirements: e2e CI-only spec failures

Backlog item `0ae234ca-435d-45bc-b98d-811cb7cdf276`, [issue #1201](https://github.com/tstapler/stapler-squad/issues/1201).
Supersedes `project_plans/fix-e2e-ci-baseline-failures/`, whose code is already on this branch.

## Problem
Six specs failed on the CI Next build while being `pass` in the old local baseline, and no
triage category covered them.

## Acceptance criteria (numbered as in the backlog item)
1. `escalation-reasoning.spec.ts` passes; queue wait >= 45 s; the poller pattern matches the echo text.
2. `jules-settings.spec.ts` no longer blocks CI: added to `baseline-fail-triage.json` as unimplemented.
3. `remote-workspaces.spec.ts` no longer blocks CI: same, noting any sshd gap.
4. `tools/parity-diff-selftest.spec.ts` passes: run under bun (or an equivalent TS runner).
5. `unfinished-work.spec.ts` passes: push `HEAD:main`; the 22 skipped tests run.
6. `up-next-tabs.spec.ts` passes: no horizontal overflow at 320 px, no hidden controls.
7. CI reports zero unexpected failures across the six specs.
8. No previously passing spec breaks.
9. Both deferred specs carry a real tracking URL.

## Changed premises
- The Next build is gone; CI runs the Bun build (`tests/e2e/README.md`). Criterion 7 is read against it.
- Criteria 2, 3 and 9 assume two missing features. Both exist and their specs pass on main
  (see research). The owner declined a waiver: criteria 2, 3 and 9 are recorded as failed
  (not met as written), and no false triage entry is added.

## Out of scope
Other failing specs, re-recording the whole baseline.
