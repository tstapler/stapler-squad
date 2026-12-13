# Verification Report: remote-command-transport

**Date**: 2026-12-11
**Branch**: sdd/remote-command-transport (reviewed at 98c8ecad8, verified at f6b92ddac plus this file)
**Scope**: Path A (kind `stdio`). Stage 2 (`ssh -G` alias resolution, kind `sshconfig`) and Path B (kind `command` exec transport) are not built by design (plan.md Phase 4.2 and Phase 6).

## Verdict

**PASS with residual risks and owner decisions** after 3 review rounds (cap reached). Round 1 found 4 MUST FIX in security/correctness, 1 MUST FIX in TypeScript, 5 custom-lint failures and 3 strong Go SUGGESTs; all were fixed. Round 2 found no BLOCKER or MUST FIX. Round 3 found one MUST FIX (`ErrEvictedDuringBuild` unhandled); fixed, and the round-3 fixes were verified by their own failing-first tests and the full gate but not by a fourth fresh reviewer round (loop cap).

## Technology surface

| Technology | Files | Review approach |
|---|---|---|
| Go (transport: cmdtransport, sshtransport, sshremote, remotespec, proccontract, git, tmux, instance, autonomous) | session/** | independent general-purpose reviewer, Go idiom checklist, vet and custom analyzers |
| Go (server: remote, remoteregistry, sessioncreate, approvals, wiring, cmd) | server/**, cmd/** | independent reviewer, ConnectRPC/logging/metrics/leaf-package rules |
| TypeScript/React + a11y | web-app/src/components/settings, app/settings/remotes, tests/e2e | independent reviewer + axe in Playwright |
| Protobuf | proto/session/v1/remote.proto, types.proto | `buf lint`, `buf breaking` vs origin/main |
| Bazel/gazelle/lint config | BUILD.bazel, .golangci.yml, tools/bzl/scoping | depguard rows vs real imports, scoping budget/boundaries/scandata |

## Reviewer verdicts per layer per round

| Layer | Round 1 (98c8ecad8) | Round 2 (repair diff) | Round 3 (second repair diff) |
|---|---|---|---|
| L1 Go transport idioms | 5 MUST FIX (custom lint: norawgitcli, notimesleeptest x4, norawexec), 6 SUGGEST | covered by combined Go+arch reviewer: PASS with concerns | no new findings |
| L1 Go server idioms | 0 MUST FIX, 3 strong SUGGEST (lock held across Build; two KnownHostsStore instances; rollback kills a pre-existing remote tmux session), 11 more | PASS with concerns (ProberSet lock scope, placeholder wiring) | 1 MUST FIX (ErrEvictedDuringBuild), 3 SUGGEST, 2 NITPICK |
| L1 TypeScript/React | 1 MUST FIX (handleTest swallowed RPC error on command rows), 3 a11y SUGGEST | APPROVE with suggestions (missing polite announcements, assertive per-keystroke alerts, focus lost after Split) | 1 SUGGEST (live region never cleared) |
| L1 Protobuf | clean (`buf lint`, `buf breaking` clean) | n/a (comment-only edit) | n/a |
| L1 Bazel/lint config | clean (depguard rows match `go list`, budget/boundaries/scandata) | n/a | n/a |
| L2 Architecture | CONCERNS, no BLOCKER (registry built in 4 places vs ADR-006 "once"; RemoteService reaches into the SSH pool; Transport interface wide and producer-side; top-level server/services growth) | PASS with concerns (test-seam placeholder wiring in production code) | n/a |
| L2 Refactor candidates | 0 gate findings (`dupl -t 70`, gocognit/gocyclo/funlen clean); 11 optional refactors | n/a | n/a |
| L3 Security/correctness | NOT READY: 0 BLOCKER, 4 MUST FIX (kill switch only at lookup; stale prober wipes freshly trusted key; tmux Close on unreachable host reports success; no wrapper start/exit logs), 10 SUGGEST | APPROVE: no BLOCKER or MUST FIX, 4 SUGGEST | merged into the round 3 review above |
| L4 UX/behavioral | Playwright 2/2 earlier; axe run inside the spec | a11y gaps vs ux.md UX-05/UX-10 (announcements) | see e2e below |

## Fixes (44 commits after 98c8ecad8; Co-Authored-By trailer on each)

Security and correctness:
- 07a260196 feature-flag re-check inside the dial path (kill switch now blocks held transports; test failed first with `ErrKindDisabled` expected but nil).
- f40652f18 / 42196e238 health probers follow Create/Update/Delete and re-read the saved binding each tick (stale binding no longer deletes a freshly trusted key); lock scope fixed so Stop never waits on build I/O.
- 5e73d3caf `TmuxSession.Close` reports `ErrRemoteUnreachable` instead of nil.
- dc8142543 wrapper start/exit logs with exit code and duration, no argv/env/stdout/stderr (test asserts a secret is absent).
- b61397ba7 remote names starting with `-` or `.`/`..` rejected (they are substituted as a whole argv element).
- ccac75bfc / c239cb369 unauthenticated ListRemotes redacted to kind, name and `command_redacted` (ADR-002 item 8); wrapper stderr stays out of `ErrorMessage`.
- 8d97e3bfa `DeleteRemote` behind the auth fence for command-bearing remotes (beyond the ADR; see owner decisions).
- 93cb9773f remote tmux rollback only for a session this request created.
- d0ec84313 / 412d0d2d5 / 53b0872e1 registry builds outside the lock, draft configs cannot evict the live transport, evict during build is discarded and retried once (`ErrEvictedDuringBuild` maps to `CodeAborted`), generation map pruned.
- 30b5164f8 / 371088b7f registry and stores built once at the composition root (`remote.Wiring`), the private fallbacks deleted; f0b62e44b / 590c35cc8 replaced registries are closed, a shared one is not.
- f78f1c865 `SSHAdapter` start/Close `WaitGroup` ordering; b9bdc3d11, b188f2724, 0b90a7c8b health checks probe a remote once per cycle bounded by the server context, remote worktrees are not probed at load, unexpected probe errors read as unreachable; c2ef0ee99 cut-short remote diffs surface an error, bounded settings read, own commit deadline; 669621315 submodule detection through a new `Backend.ListSubmodules` (removes the `//nolint:norawgitcli`; baseline stays 0).
- 11e3aa3e8 server wires `autonomous.WithContext(serverCtx)` and `WarnCommandRemotesFor`.

Frontend: 4b0751449 (failed status on command rows), 3048bd6f4 + 801277cf7 + 726c19285 + 2c603a0b0 (ArgvEditor focus, stable ids, polite live region, unique Split names, status instead of assertive alerts, submit-reason hint), 54e713657 (proto comment), d3c17557f (e2e locator), dac6e05de (comment).

Tests and lint: 5e148e534, 7050ce6ea, d8dc0de42, 6f804cc47 (custom-lint findings, real waits replaced, synctest fake-clock only inside bubbles), f6b92ddac (wsconn fake returned a bare error that the new unreachable-host reporting correctly reads as a transport failure; the fake now returns an exit status like a real runner), 4172c7b4b (budget rows, `scoping-budget-raise:` line), bff07a9eb (BUILD dep).

## Leftover items

**(a) approvals `resolveWhenQueued` callers**: converted to synctest in 16cbaeabf (5 call sites, 4 files). Failing-under-load proof NOT obtained: 6 load configurations (idle `-count=300 -cpu 1`; 36, 72, 144 CPU burners; background `go test -race -p 8 ./session/... ./server/...`) with `-count=20..300 -cpu 1,4` produced 0 failures. The mechanism (real-clock polling resolver vs 5s handler timeout) is INFERRED from the sibling failure fixed in c6f89cec6. Mutation check: a resolver that never resolves makes every converted test fail at 0.00s on the fake clock. Also converted `hook_command_nosocat_test.go` (custom-lint `notimesleeptest`) and the remoteregistry 20ms negative wait.

**(b) sshtransport one-offs** (`TestSSHClientPool_GetOrDial_should_Redial_When_SwitchingBetweenTCPAndCustomDial`, `TestDial_should_PassFinalHopIdentityToHostKeyCallback_When_DialSet`): NOT reproduced. Attempts, all 0 failures: full package `-race -count=20 -cpu 1,4` idle (223s) and under 36 burners (248s); targeted two tests `-count=300 -cpu 1,4` idle (15s), under 72 burners (120s), under background `go test -race -p 8 ./session/...` (71s). A full-package run under 144 burners (load average about 130) made no progress and was discarded. No root cause; no code change.

## Full verification results (real output in /tmp/fv during the run)

| Check | Result |
|---|---|
| `go build ./...` | exit 0 |
| `go vet ./session/... ./server/... ./config/... ./cmd/... ./pkg/...` | exit 0 |
| `go test -race -count=1 ./session/... ./server/... ./config/... ./cmd/... ./pkg/...` | first run: 274 ok, 14 FAIL packages. Re-run of those 14 with `-timeout 25m -p 2`: 11 ok after the wsconn fix (session, ptydiscovery, streamhub, unfinished, server, escapedb, services, backlogsvc, contentsearch, fileops, wsconn). Final: **285 ok, 3 FAIL** |
| 3 remaining FAIL (`server/services/uploads` TestSessionImageUpload_ShouldSaveIntoTheSessionWorktree, `server/services/workspacedb` TestSwitchDatabase_*/TestMergeDatabase_SourceDBNotFound, `config/workspacepath` TestPreferredWorkspaceDir*) | fail identically on clean origin/main 131899137 (worktree built with `make sync`); macOS `/var` vs `/private/var` symlink assertions. Not caused by this branch. Branch diff does not touch these packages |
| First-run failures that passed on re-run | 7 packages hit Go's default 10m package timeout under `-race` while machine was loaded (session, ptydiscovery, unfinished, server, escapedb, services, backlogsvc, contentsearch); `streamhub` once reported a test-level data race (hub_test.go:289-290 vs resize_settle.go), `fileops` golden once, `server/services` GuidanceMirror once. All passed on re-run; streamhub/fileops/services are not in the branch diff. The streamhub race was not re-run on clean main under load: residual flake risk |
| golangci-lint depguard,unused,ineffassign,staticcheck whole-tree `./session/... ./server/...` | exit 0 |
| `make ready-complexity-gate` (gocyclo,gocognit,funlen,revive,dupl `--new-from-rev=origin/main`) | exit 0 |
| `make lint-custom` | exit 0 (norawgitcli baseline 0 holds) |
| `make gazelle` | exit 0, no tracked diff (non-fatal `embed/tmux`, `embed/tymuxd` "matched no files" warnings, pre-existing) |
| `go run ./tools/bzl/scoping budget --base origin/main` | first run over budget on 6 rows; rows raised in 4172c7b4b with a `scoping-budget-raise:` line; re-run exit 0 |
| `go test ./tools/ci/guardpaths` | ok |
| `make docs-coverage` | exit 0 (1 warning: duplicate id `launcher_presets:get`, pre-existing) |
| `make registry-diff` | exit 0, validation passed, no unstaged drift |
| `bunx tsc --noEmit` | exit 0 |
| `cd web-app && bunx jest --no-coverage` | 1074 suites passed, 12518 passed, 4 skipped, 0 failed |
| `bun run lint:duplicates` (jscpd) | exit 0 (0.08%-0.09% vs 0.14% threshold) |
| `buf lint` / `buf breaking` vs origin/main (round 1 reviewer) | clean |
| `git diff origin/main...HEAD \| grep '^+' \| grep -Ei '<internal-host-name-patterns>'` | empty |
| Playwright `remote-command.spec.ts --project=chromium` | 2 passed (5.9m); includes `axeAaViolations` on the add-remote form with the command kind and on the remote row, both empty (no violations) |

E2E caveat: `bun run test` runs both `chromium` and `chromium-dom` projects; run together they raced on `make stapler-squad` (`No rule to make target otelc.runtime.go`, a transient generated file) and hit the 240s `beforeAll` boot timeout on a cold build. Building first with `make stapler-squad` and running one project passes. Pre-existing harness behavior, not changed here.

## Residual risks

1. Kill switch blocks only new dials: a live wrapper process or SSH connection and its cached transport survive a flag flip to off until the transport closes. No eviction on flag change.
2. `TmuxSession.KillSession`, hibernate and the archived reaper now error forever for a permanently gone host; only `DeleteSession` escapes. No "abandon host" path.
3. A deleted-then-recreated remote with the same name but another host: restored sessions are bound by name only and will run liveness, kill and `worktree remove --force` on the new host (no identity digest persisted with `remote_name`).
4. New persisted `remote_name` column (additive, idempotent) contradicts plan.md "no ent schema change". Sessions created before this branch reload as local; an older binary loads remote sessions as local and its health checker may recover them locally; the column cannot be cleared. No rollback test.
5. argv[0] is not resolved to an absolute path at save (ADR-002 item 4): PATH is re-resolved on each exec; the host-key binding hashes the literal argv[0].
6. `hasExitStatus` treats any exit status (for example 127, tmux missing) as "session absent".
7. Config is loaded from disk on every flag check and dial resolve (`FlagsFromConfig`, `LookupFromConfig`).
8. Approvals on a real workspace remain unproven (socat absent; `nc -U` fallback), orphan rate unmeasured, owner-run checklist (`owner-run-checklist.md`, `direct-remote-smoke.md`) not run by the implementer.
9. Instance-load no longer auto-pauses a remote worktree that is already gone; the health check only reports it.
10. Round-3 fixes were not re-reviewed by a fourth fresh reviewer (loop cap of 3). The 4 unreproduced flakes above (streamhub race, two sshtransport one-offs, approvals under load) remain unexplained.
11. The `Transport` interface in `remoteregistry` is wide and producer-side, `sessioncreate` imports the registry concretely, and top-level `server/services` grew slightly; the test-seam placeholder wiring remains in production files (it now warns once and closes on replacement).
12. ADR-006 text still says `remote.NewRegistry` and "built in dependencies.go"; the code uses `remoteregistry` (leaf) plus `remote.Wiring`. ADRs were not edited in this phase.

## Open owner decisions

1. Fence `DeleteRemote` for command-bearing remotes (done in 8d97e3bfa, beyond ADR-002 which lists create/update/test/trust): keep, or revert?
2. Ship Stage 2 (`ssh -G`, kind `sshconfig`) or accept its deferral (requirements metric "resolves through ~/.ssh/config by name" is unmet).
3. Flag-off semantics: also evict and drain live command transports (hard kill switch) or accept new-dials-only.
4. Add an abandon-host / forced-kill path for permanently unreachable hosts, or a reaper retry cap.
5. Persist a remote identity digest next to `remote_name` and refuse destructive remote operations on a mismatch.
6. Update ADR-002 (item 4 resolve-at-save, item 8 redaction as built), ADR-006 (registry placement and `Wiring`), and plan.md Migration Plan (the `remote_name` column).
7. Run the owner checklist on the real workspace before enabling `command_remotes` anywhere beyond local.
8. Per-keystroke validation currently shows inline (role=status); `ux.md` says validate on blur and submit. Choose.

## Recommended PR split (stacked, dependency order)

The branch is 100 commits ahead of origin/main plus 44 verification commits (one commit carries `session-move-federation` planning docs; ship that separately or drop it). Stack by plan phase, each PR green on its own (`make gazelle` clean, budget rows raised in the PR that grows them, `scoping-budget-raise:` line):

1. **Docs and decisions**: `project_plans/remote-command-transport/**` (requirements, research, ADR-001..006, plan, validation, reviews, this report). Docs only.
2. **Kernel and policy** (plan Phase 0-1): `session/cmdtransport`, `session/domain/remotespec` (argv, capabilities, binding), config validation, ConfigOnly feature flags in `flagsvc`, auth fence and provenance, custom-lint/test helpers (`testutil/wait`, `safeexec` fixes).
3. **Seams, no behavior change** (Phase 2): `proccontract`/`pane` seams, `sshremote` ports, `server/services/remoteregistry` with the ssh factory only, depguard/boundaries/budget rows. Depends on 2 for `remotespec`.
4. **Persisted `remote_name` + lifecycle through the runner**: ent schema field, `instancestore`, `proccontract/remote_lazy.go`, `session/git/remote_*`, tmux unreachable-host reporting, `autonomous` health, instance load. Own PR because it changes persistence and rollback behavior (residual risk 4) and touches the hottest packages. Depends on 3.
5. **Stdio transport and server wiring** (Phase 3-4 Path A): `session/sshtransport`, stdio factory and probe, `remote.Wiring`, `ProberSet`, trust CLI/RPC, proto changes, `RemoteService` kinds, `sessioncreate`. Depends on 2, 3, 4.
6. **Settings UI** (Phase 5): web-app components, page, e2e spec, a11y tests, docs-site page. Depends on 5 (proto).
7. **Rollout and observability** (Phase 7): metrics, logs, owner checklist, remaining test conversions (synctest) can ride with the PR whose code they exercise.

Each PR after the first two should merge behind the `command_remotes` flag (default off), so the order can be merged without user-visible change until PR 5 and 6.
