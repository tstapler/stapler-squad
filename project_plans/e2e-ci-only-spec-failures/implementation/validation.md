# Validation (complexity 1: one check per criterion)

Evidence is `report.json` from an `e2e-full.yml` run on the merged head.

| AC | Check |
|---|---|
| 1 | `escalation-reasoning` 0 unexpected, 0 skipped; `timeoutMs = 45000` in the spec |
| 2, 3 | `jules-settings`, `remote-workspaces` 0 unexpected, 0 skipped; no triage entry (recorded as failed) |
| 4 | `parity-diff-selftest` 0 unexpected |
| 5 | `unfinished-work` 0 unexpected, 0 skipped |
| 6 | `up-next-tabs` 0 unexpected (fails on main 214672a21, so the check can fail) |
| 7 | Rows 1-6 in one run |
| 8 | Per-test diff against main 8932f87c7: nothing newly failing or skipped that is not shown flaky |
| 9 | Recorded as failed: there is no deferral to reference |

Readiness gate: criteria 9 has no test by design (recorded as failed); no schema change,
no new packages, no ADRs.
