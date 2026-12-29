# Research findings

Written by the work session from commands it ran; no research subagents (the problem was
already diagnosed in `project_plans/fix-e2e-ci-baseline-failures/`). Stack and build-vs-buy:
no new dependencies.

## Per-spec results (`e2e-full-report` artifact, `report.json`)

| spec | main 214672a21 ([run](https://github.com/tstapler/stapler-squad/actions/runs/52159221986)) | branch 28134a664 ([run](https://github.com/tstapler/stapler-squad/actions/runs/52027634920)) |
|---|---|---|
| escalation-reasoning | 2 pass | 2 pass |
| jules-settings | 4 pass | 4 pass |
| remote-workspaces | 4 pass | 4 pass |
| parity-diff-selftest | 12 pass | 12 pass |
| unfinished-work | 23 pass, 1 flaky | 24 pass |
| up-next-tabs | 22 pass, 2 fail | 24 pass |

## Findings
- Still broken on main: `up-next-tabs` (auth-method tab row overflows at 320 px) and one flaky `unfinished-work` row.
- `jules-settings` and `remote-workspaces` features exist: `web-app/src/app/settings/{jules,remotes}`, `proto/session/v1/session.proto:429-440`, `host-badge` in `SessionRow.tsx`.
- Poller pattern: `session/detection/binaries/claude.go:104` `(?i)Do you want to proceed\?` matches the spec's `echo 'Do you want to proceed?'`.

## Pitfalls
- A green job can hide skips and baseline-tolerated failures; read per-test results.
- `overflow: hidden` would pass the width assertion while hiding a tab; wrap instead.
- A triage entry for a passing spec would excuse future regressions.

## Root causes of the original CI failures (commit ab30641a6)

Sources: job logs of [run 40356092326](https://github.com/tstapler/stapler-squad/actions/runs/40356092326), and a replay of that commit in `mcr.microsoft.com/playwright:v1.56.1-noble`.
The Bun build in the same run also failed `jules-settings`, `remote-workspaces` and `escalation-reasoning`, so these were not Next-specific.

| spec | cause | status on main |
|---|---|---|
| jules-settings, remote-workspaces | CI has no Secret Service, so keychain calls failed. Replay: 4 fail; 4 pass with only `keyring.MockInit()` added | fixed by #1459 (c6f8c1464) |
| parity-diff-selftest | Node 20.20.2 cannot run `.ts` (`ERR_UNKNOWN_FILE_EXTENSION`, job log) | passes (newer Node in image); branch uses bun |
| unfinished-work | `init.defaultBranch` is `master`, so `git push origin main` failed (log and replay) | fixed by #1364 (065b99dd0) |
| up-next-tabs | auth tab row overflowed by 23px at 320px (log and replay) | fixed on this branch |
| escalation-reasoning | queue entry depended only on terminal detection of the echo. With the echo removed, the old commit fails with the CI error and branch head 0f525007d passes | b4ecaee08 removed the dependency |

UNCONFIRMED: why terminal detection missed the echo on the hosted runner. The spec passed at the old commit
both alone and after the same-shard specs that precede it (4 CPUs, keyring stubbed).

Branch CI: [run 52479349360](https://github.com/tstapler/stapler-squad/actions/runs/52479349360) (head 0f525007d), all six specs have 0 unexpected.
