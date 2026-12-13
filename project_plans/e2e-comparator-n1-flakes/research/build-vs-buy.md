> **Superseded.** This plans a comparator change that was dropped; the code does not contain it. See
> `project_plans/e2e-comparator-n1-flakes/requirements.md`.

# Build vs. buy: gating flaky e2e tests against a baseline

Scope: how the Bun e2e gate should treat a flaky spec when N=1 (one Bun run per CI build).
Requirements: `project_plans/e2e-comparator-n1-flakes/requirements.md`.

## Verdicts

| Option | Verdict | Evidence |
|---|---|---|
| Playwright built-in `retries` / `failOnFlakyTests` | **Reject as the gate.** Keep `retries: 1` as-is; do not rely on `failOnFlakyTests` for the baseline decision. | `tests/e2e/playwright.config.ts:117` sets `retries: 1` globally. `failOnFlakyTests` exists in the installed `@playwright/test` 1.56.1 (`tests/e2e/node_modules/playwright/types/test.d.ts:1212`), but it only turns a flaky result into a run failure. It has no notion of baseline class (`pass`/`flaky`/`fail`), expected-diff entries, or the e2e-next control run, so it cannot express "warn on flaky N=1, fail on reproducible". It would also make the requirements' flaky `warn` case impossible. Retries stay a retry, not a classifier. |
| SaaS flaky-test service (Trunk Flaky Tests, BuildPulse, others) | **Reject for this repo.** | One WebSearch (standard mode), vendor-authored claims only: Trunk offers quarantine and a free tier for up to 5 committers ([trunk.io/llms.txt](https://www.trunk.io/llms.txt), [trunk.io/compare/trunk-vs-buildpulse](https://trunk.io/compare/trunk-vs-buildpulse)); BuildPulse pricing differs across sources ([GitHub Marketplace](https://github.com/marketplace/buildpulse/plan/MDIyOk1hcmtldHBsYWNlTGlzdGluZ1BsYW40NzM5), [Kleore comparison](https://dev.to/byteframe/kleore-vs-alternatives-honest-comparison-4gpa)). None of the results covered Playwright integration or per-spec baseline classes. Adopting one would send test metadata to a third party and still leave the baseline-class and expected-diff rules to be written in-house. Not verified: whether any vendor models "fails 1/1 on N=1 is warn, reproduced is fail". |
| Extend the repo's own comparator plus confirmation rerun (`scripts/e2e-baseline-compare.ts`, `scripts/e2e-confirm.ts`) | **Adopt. Most of AC0 already exists.** | `evaluateBaselineFlakySpec` (`scripts/e2e-baseline-compare.ts:355-383`) already returns `severity: "warn"` with `rerunToGate: true` when `n < MIN_RUNS_FOR_FLAKY_ESCALATION` (= 2, line 165) and the spec is not confirmed in a rerun. `scripts/e2e-confirm.ts:68-78` then reruns those specs with `warnOnly: true`, so a reproduced failure escalates and a single failure does not. Remaining work is the FL1/FL1b/FL1c tests and confirming the N=1 path end to end; this is not verified by a run here. |

## Recommendation

Keep the comparator and confirmation rerun. Do not add a Playwright-level gate or a SaaS dependency.
The owner decision on one Playwright retry for baseline `pass` specs (requirements, Constraints) is separate
from this choice; `retries: 1` already applies globally in the config, so that decision is about scope, not adoption.

Not verified in this pass: that `e2e-baseline-compare.test.ts` FL1 currently asserts `fail` rather than `warn` (not opened),
and the 3-consecutive-green-runs criterion (AC7), which needs CI.
