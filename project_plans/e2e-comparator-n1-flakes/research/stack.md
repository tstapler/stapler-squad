# Stack

Verified 2026-12-12 from this worktree.

## Comparator and confirm scripts

- `scripts/e2e-baseline-compare.ts` and `scripts/e2e-confirm.ts` import only Node stdlib
  (`fs`, `path`, `child_process`). No npm dependency.
- CI runs them with Bun: `.github/workflows/build.yml:759` (`bun scripts/e2e-baseline-compare.ts`)
  and `:694`/`:722`/`:733` (`bun scripts/e2e-confirm.ts select|run|merge`).
- Bun pin: `.bun-version` = 1.4.3. Local `bun --version` = 1.4.4.

## Jest tests (tests/e2e/baseline/)

- `e2e-baseline-compare.test.ts` and `e2e-confirm.test.ts` run under web-app's Jest 30.2.0 with
  ts-jest 29.x, project `e2e-dev-mode` (`web-app/jest.config.js:144`, roots `../tests/e2e`).
- They spawn `web-app/node_modules/.bin/ts-node` (ts-node 10.9.2) to run the comparator as a child
  process. TypeScript is 5.9.3 (`web-app/node_modules/typescript`).
- Command (VERIFIED, run here: 2 suites, 56 tests passed, ~9 s):

  ```
  cd web-app && bunx jest --selectProjects e2e-dev-mode --no-coverage \
    --testPathPatterns='tests/e2e/baseline/e2e-(baseline-compare|confirm)'
  ```

  Needs `bun install` in `web-app/` first.
- Also in CI: `.github/workflows/lint.yml:332` runs `npx jest --ci --selectProjects ... e2e-dev-mode`.

## Playwright (tests/e2e/)

- `tests/e2e/package.json`: `@playwright/test` `^1.40.0` (resolved 1.56.1 in `tests/e2e/bun.lock:35`),
  `typescript` `^5.3.0`, `@types/node` `^20.10.0`, `allure-playwright` `^3.7.1`, `@axe-core/playwright`,
  `@lhci/cli`. Scripts: `playwright test`.
- Playwright is not used by the comparator tests; they consume `*.json` reports only.

## New dependencies

None. Every file needed for the N=1 fix (comparator logic, `bun-expected-diff.json`, the jest tests)
is already covered by the stack above.

## Gaps

- The jest run above used the local ts-node/jest; CI was not run. UNVERIFIED for the CI Bun runtime
  path (`bun scripts/e2e-baseline-compare.ts`) on this machine beyond the version check.
