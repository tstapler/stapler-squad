# Requirements: fix-e2e-ci-baseline-failures

## Item
Backlog item `0ae234ca-435d-45bc-b98d-811cb7cdf276`

## Title
e2e: 6 spec files fail on the CI Next build but are in no baseline-fail triage category

## Context
Found during re-recording of the Next baseline from three CI Next-build runs of
`fix/e2e-bun-baseline-triage` head `ab30641a6`. Six spec files were `pass` in the
old local-machine baseline but are `fail` in the CI-recorded baseline, and none
appear in `tests/e2e/baseline/baseline-fail-triage.json`. That means the existing
baseline-triage PRs (#1180–#1188) do not cover them, so each failure will block the
Next-build CI gate indefinitely unless resolved.

## Failing Specs and Root Causes

| Spec | Failing rows | Root cause category |
|---|---|---|
| `escalation-reasoning.spec.ts` | 2 | Timing — 20 s queue-poll deadline too tight on CI |
| `jules-settings.spec.ts` | 4 | Missing feature — Jules Settings UI + RPCs not implemented |
| `remote-workspaces.spec.ts` | 4 | Missing feature — Remote Workspaces UI + SSH backend not implemented |
| `tools/parity-diff-selftest.spec.ts` | 2 | Config — `node` subprocess cannot execute ESM+TS without loaders |
| `unfinished-work.spec.ts` | 2 fail + 22 skipped | CI git config — `init.defaultBranch=master` breaks `git push origin main` |
| `up-next-tabs.spec.ts` | 2 | CSS layout bug — horizontal overflow at 320 px with WCAG text-spacing |

## Acceptance Criteria

1. `escalation-reasoning.spec.ts` passes on CI: the queue-poll timeout is increased
   (or the fixture timing is tightened) so the test does not flake on a loaded CI runner.
2. `jules-settings.spec.ts` passes on CI: either the Jules Settings feature is fully
   implemented (UI page at `/settings/jules`, settings link on General tab, and RPCs
   `UpdateJulesConfig` / `GetJulesConfig` / `TestJulesConnection`), or the spec is
   temporarily added to `baseline-fail-triage.json` with a tracking issue and a
   clearly documented implementation gap.
3. `remote-workspaces.spec.ts` passes on CI: either the remote workspaces feature is
   implemented (Settings → Remotes panel, TOFU host-key dialog, SSH identity RPCs,
   Omnibar remote selector, session-row host badge), or the spec is temporarily added
   to `baseline-fail-triage.json` with a tracking issue.
4. `tools/parity-diff-selftest.spec.ts` passes on CI: the `node` subprocess used to
   invoke `parity-diff.ts` runs the file with ESM+TypeScript stripping enabled
   (e.g. via `bun run`, `tsx`, or `node --experimental-strip-types --input-type=module`).
5. `unfinished-work.spec.ts` passes on CI: the `beforeAll` fixture pushes with
   `git push origin HEAD:main` (or sets `init.defaultBranch=main` before the clone)
   so the push succeeds regardless of the CI runner's global git configuration.
6. `up-next-tabs.spec.ts` passes on CI: the Up Next panel PRS tab renders without
   horizontal overflow at 320 px viewport width with WCAG 1.4.12 text-spacing overrides
   applied.
7. After all fixes are merged, the CI Next-build run reports zero unexpected failures
   in these six spec files.
8. No spec that previously passed on CI is newly broken by these changes.

## Out of Scope
- Fixing other pre-existing failures in `baseline-fail-triage.json`
- Implementing Jules Settings or Remote Workspaces features beyond what is strictly
  needed for the CI baseline to be clean (if full implementation is a larger project,
  triage-category entries in `baseline-fail-triage.json` with issue references are acceptable)
