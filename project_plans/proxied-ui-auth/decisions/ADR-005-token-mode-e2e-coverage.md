# ADR-005: Add one token-mode e2e spec with an opt-in test server variant

**Status**: Accepted (Task 1.4.2a confirmed that `--test-mode` honors `require_local_auth`: `/api/ping` returns 401, anonymous `/auth/status` reports `login_methods:["local_code"]`; the fallback was not needed; specs landed in #1936)
**Date**: 2026-11-25
**Feature**: proxied-ui-auth

## Context

`tests/e2e/global-setup.ts` starts `--test-mode` servers with auth off, so no existing spec renders the login page, the indicator or sign-out. Jest with a mocked `useAuth` and Go `httptest` do not catch the original defect (the real served login page showing a dead-end passkey button against a real `/auth/status`). A token-mode server needs `require_local_auth` in its `config.json`, which is read from the test dir. Reading `main.go` on `origin/main`: `--test-mode` only sets `STAPLER_SQUAD_TEST_DIR` and `keyring.MockInit()` (lines ~170-186), `config.LoadConfig()` follows, and `setupLocalAuth` runs at line 516 with no test-mode branch (INFERRED that `require_local_auth` is honored; confirmed by an anonymous `GET /api/ping` returning 401).

Two harness facts the spec must handle:
- `TestServer.start` seeds sessions through `SessionClient` against the base URL (`test-server.ts` ~line 362). Under `require_local_auth` those RPCs return 401.
- `baseUrl()` returns the pool server for the worker slot, not an opt-in server; the CLAUDE.md guard forbids reading `TEST_SERVER_URL`/`BASE_URL` directly.

## Decision

Add an opt-in `requireLocalAuth` option to the single-server path in `tests/e2e/helpers/test-server.ts`. When set it forces `seedSessions: 0` (or seeds with the local token as a Bearer header, whichever the first implementation step shows is simpler) and seeds `config.json` before start. The spec starts its own server in a `test.beforeAll` and drives it through that `TestServer` instance's `getBaseUrl()` (page `goto` with absolute URLs, `use: { baseURL }` override on a `test.describe`), not through `baseUrl()`; the helper documents that this is the one sanctioned exception to the pool URL rule because the pool server is not in token mode, and the jest guard is updated to allow `local-sign-in.ts`/`auth-token-mode.spec.ts` reading only their own server object. The spec covers: login page shows the command and no passkey button, mint-and-exchange signs in, header chip shows method and time remaining, sign out returns to login and a reload stays signed out. Conventions per CLAUDE.md (`// @feature`, no `waitForTimeout`, ARIA/`data-testid` locators).

Fallback (if the first-step check shows `--test-mode` bypasses auth, or the harness exception is rejected): Go `httptest` through the real middleware chain plus Jest. In that case the property this ADR exists for (the real served login page against the real status endpoint) is covered only by Jest, and the PR description records that explicitly. Real-proxy behavior stays a manual owner check.

## Alternatives rejected

- Pool-wide token mode: breaks every other spec.
- No e2e: leaves the original dead-end uncovered end to end.

## Consequences

Two specs share the opt-in server helper (`auth-token-mode.spec.ts` for the journey, `auth-token-mode-a11y.spec.ts` for viewport, axe, CLS and computed-style criteria), each with one server start, within the existing job (no new job; see `docs/reference/ci-job-budget.md`).

If the fallback is taken, the Playwright-only criteria lose their automated coverage: UX-08, UX-55 and UX-56 (journey) and UX-10, UX-24 and UX-51 (layout-only) become Manual items with that stated reason, the PR lists them, and the owner checklist (plan Task 1.4.3c, check 8) walks them.
