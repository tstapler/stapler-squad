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
