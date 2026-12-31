# Research: fix-e2e-ci-baseline-failures

## Sources
- CI run 1: https://github.com/tstapler/stapler-squad/actions/runs/40356092326
- CI run 2: https://github.com/tstapler/stapler-squad/actions/runs/40356291907
- CI run 3: https://github.com/tstapler/stapler-squad/actions/runs/40356297800
- Branch: `fix/e2e-bun-baseline-triage` @ `ab30641a6`
- Files read: each failing spec, `global-setup.ts`, `playwright.config.ts`,
  `helpers/base-url.ts`, `helpers/test-server.ts`, `tools/parity-diff.ts`,
  `baseline/baseline-fail-triage.json`

## Shared infrastructure notes

- Each CI worker starts one isolated server per `TEST_PARALLEL_INDEX`
- `global-setup.ts` seeds 3 live idle bash sessions ("e2e-review-N") in every server instance — these are the "3 items already in queue" visible in the escalation-reasoning error
- `playwright.config.ts`: 30 s test timeout, 10 s action timeout, 15 s navigation timeout, 1 worker by default on CI
- `tests/e2e/package.json` does NOT have `"type": "module"` — Node.js defaults to CJS

---

## Spec 1: escalation-reasoning.spec.ts

**Error (run 1):** "session did not appear in the review queue after 20000ms (queue had 3 items)"

**What the test does:**
1. Creates a real bash session
2. Fires async permission-request hook POST (not awaited)
3. Waits for session to start (up to 15 s via `waitForSessionStarted`)
4. Calls `WriteToSession` with `echo 'Do you want to proceed?'` to trigger PTY-pattern scanning
5. Polls the review queue for 20 s until the session appears as a `sessionId`

**Root cause (INFERRED from code read):** Timing cascade on CI:
- `waitForSessionStarted` can consume up to 15 s on a loaded runner
- After it returns, the PTY echo may not have flushed by the time the ReviewQueuePoller's next tick fires
- One missed poller tick + slow tmux startup = the 20 s deadline elapses before the session is queued

**Fix options:**
1. Increase `timeoutMs` passed to `waitForSessionInQueue` from 20 000 ms to ~45 000 ms
2. Add a small `waitFor` after `simulateApprovalPrompt` to let the echo flush before the poller runs
3. Both (belt-and-suspenders)

**Risk:** low — a timeout increase is non-breaking

---

## Spec 2: jules-settings.spec.ts

**Error (run 1):** `expect(locator).toBeVisible() failed` and `waitForResponse timeout`

**What the test does:**
- Test 1: navigates `/settings?tab=general`, clicks `data-testid="settings-jules-link"`, fills form, saves, enables toggle, sets repo path, clicks "Test connection", asserts result text
- Test 2: navigates `/settings/jules`, fills secret key, saves, waits for `UpdateJulesConfig` and `GetJulesConfig` responses, asserts key is not in responses or DOM

**Root cause (VERIFIED by baseline absence):** Jules Settings feature is not yet implemented:
- `/settings/jules` route does not exist
- `settings-jules-link` element does not exist on the General settings tab
- RPCs `UpdateJulesConfig`, `GetJulesConfig`, `TestJulesConnection` are not wired up

**Recommended approach:** This is a larger feature. Two paths:
1. Add to `baseline-fail-triage.json` with a tracking issue ref → cleans CI immediately, defers implementation
2. Implement the full feature → passes tests, more work

The spec was written ahead of implementation (a spec-first / TDD approach). The spec itself appears correct.

**Risk if deferred:** Low — clearly spec-first. Need a tracking issue for the Jules integration.

---

## Spec 3: remote-workspaces.spec.ts

**Error (run 1):** `expect(locator).toBeVisible() failed` and click timeout

**What the test does:**
- `beforeAll`: creates bare git repo, starts `TestSSHD` on a random port
- Test 1: Settings → Remotes, fills form, waits for identity generation, trusts TOFU host key, asserts "Connected"
- Test 2: Omnibar, selects remote, creates session, asserts `data-testid="host-badge"` on session row

**Root cause (INFERRED):** Two independent failure modes:
1. `sshd` may not be installed on the CI runner image — `TestSSHD` startup fails → `beforeAll` throws → all tests skip/fail
2. Even if `sshd` starts, the UI features (Settings → Remotes panel, TOFU dialog, Omnibar remote selector, host-badge) are not implemented

**Investigation needed:** Determine whether `sshd` is available on the CI runner used by the GitHub Actions workflow. The workflow YAML would confirm this. If `sshd` is missing, that's a CI image dependency gap.

**Recommended approach:** Similar to Jules Settings — this is a large feature. Add to `baseline-fail-triage.json` with a tracking issue. If `sshd` is also an issue, that needs a separate CI configuration fix.

---

## Spec 4: tools/parity-diff-selftest.spec.ts

**Error (run 1):** "CLI run of tools/parity-diff.ts exited non-zero"

**What the test does:**
- Starts 3 in-process HTTP servers
- Invokes `node --no-warnings /path/to/parity-diff.ts --a <url> --b <url> --quick --out /tmp/r.json`
- Expects exit 0 when servers are identical, exit 1 when different

**Root cause (VERIFIED by reading parity-diff.ts and package.json):**
- `parity-diff.ts` uses ESM `import` declarations and `import.meta.dirname`
- `tests/e2e/package.json` has no `"type": "module"` → Node.js treats files as CJS by default
- `node --no-warnings` does NOT enable experimental ESM/TS support — `--no-warnings` only suppresses warning messages
- Node.js throws `SyntaxError: Cannot use import statement in a module` and exits non-zero

**Why it passes locally:** Developer likely uses `bun` or has `NODE_OPTIONS=--experimental-strip-types` configured. CI uses a plain `node` without those flags.

**Fix options (ordered by simplicity):**
1. Change `run('node', [...])` in the test to `run('bun', [...])` or `run('bun', ['run', ...])` — Bun natively handles TS+ESM and is already the project's JS runtime
2. Change to `run('node', ['--experimental-strip-types', '--input-type=module', ...])`
3. Change to `run('npx', ['tsx', ...])`

Option 1 (bun) is cleanest and most consistent with the project's "always use Bun" convention (`docs/how-to/use-bun-in-web-app.md`).

**Risk:** low — purely a subprocess invocation change

---

## Spec 5: unfinished-work.spec.ts

**Error (run 1):** `git push origin main` → "src refspec main does not match any"

**What the test does:**
- `beforeAll`:
  1. `git init --bare --initial-branch=main testRepoDir` (bare repo, branch=main)
  2. `git clone testRepoDir testSeedDir`
  3. `git add . && git commit -m "init"` (creates branch `master` from local git config)
  4. `git push origin main` ← FAILS because local branch is `master`, not `main`

**Root cause (VERIFIED by reading spec code, confirmed by spec comment at line 101):**
The spec author correctly identifies that `--initial-branch=main` pins the bare repo, but the clone inherits the local `init.defaultBranch`. On CI runners using Git < 2.28 (or unconfigured), `init.defaultBranch` defaults to `master`. The first commit creates branch `master`, so `git push origin main` has no source ref.

**Fix (minimal, no config change needed):**
Add `git branch -M main` or `git push origin HEAD:main` after the commit, before the push. The spec already has the comment identifying the issue — a one-line fix.

**Risk:** very low — purely a test fixture change

---

## Spec 6: up-next-tabs.spec.ts

**Error (run 1):** "horizontal overflow at 320px"

**What the test does:**
- Uses `viewport: { width: 320, height: 800 }` (explicitly set, not CI-dependent)
- Navigates to `/unfinished?tab=prs`
- Applies WCAG 1.4.12 text-spacing overrides: `line-height: 1.5`, `letter-spacing: 0.12em`, `word-spacing: 0.16em`
- Measures `scrollWidth - clientWidth` for `documentElement` and `[data-testid="up-next-panel-prs"]`
- Asserts both ≤ 0

**Root cause (INFERRED):** CSS layout regression. The PRS tab at 320 px viewport with text-spacing overrides has content wider than the viewport. Likely causes:
- Fixed-width element (button, badge, icon, label) with no `min-width: 0` override
- Flexbox row not wrapping at narrow widths
- `white-space: nowrap` on a string that becomes too wide with `letter-spacing: 0.12em`
- The "not connected" GitHub panel having a minimum intrinsic width > 320 px

The test is deterministic (DOM measurement) and reproducible locally too — the developer may not have run this specific test after adding the PRS tab UI.

**Fix:** Inspect the PRS tab panel HTML at 320 px, find the overflowing element, add `overflow: hidden`, `word-break: break-word`, or `min-width: 0` as appropriate. May also need `flex-shrink: 1` on certain flex children.

**Risk:** low CSS change, but needs careful inspection to avoid hiding content

---

## Classification Summary

| Spec | Root cause | Effort | Recommended action |
|---|---|---|---|
| escalation-reasoning | Timing — 20 s timeout too tight | XS | Increase timeout to 45 s |
| jules-settings | Missing feature — Jules integration | L | Add to baseline-fail-triage.json + create tracking issue |
| remote-workspaces | Missing feature + CI sshd dependency | L | Add to baseline-fail-triage.json + create tracking issue |
| parity-diff-selftest | Config — node vs bun subprocess | XS | Change `run('node',...)` to `run('bun',...)` |
| unfinished-work | CI git defaultBranch=master | XS | `git push origin HEAD:main` or `git branch -M main` |
| up-next-tabs | CSS layout bug at 320px | S | Find and fix overflowing element |
