> **Superseded.** This reviews a comparator design that was dropped; the code does not contain it. See
> `project_plans/e2e-comparator-n1-flakes/requirements.md`.

# Adversarial Review: e2e-comparator-n1-flakes

**Date**: 2026-12-12
**Verdict**: CONCERNS

## Blockers

None. The strict-by-default design gates as `origin/main` does: the gate step passes no `provisional`, `select` picks
the same tests, and `merge` returns to main's code.

## Concerns

- [ ] `provisional` / `rerunToGate` has no observable effect. If `cmdSelect` drops `provisional: true`, the finding is
  `fail` with a `project`, `selectCandidates` picks the same test, and `selection.json` is identical (`Candidate.warnOnly`
  is removed). No test can catch that, and FC1 builds the provisional finding itself. The flag exists only so that unit
  tests can show criteria 0 and 6, while criterion 0's "the gate does not block on it" stays unmet (the gate blocks on an
  unconfirmed failure). Recommendation: get the owner's answer before Task 1.1.1a, not at close, and default to returning
  `scripts/` and both comparator test files to `origin/main`, reporting that a single failure already clears when the
  rerun passes. If the flag is kept, report criteria 0 and 6 as "met only in a mode with no CI effect".
- [ ] Task 2.1.1a's dispatch note is wrong about concurrency. `build.yml:60-62` sets `cancel-in-progress` for every ref
  except `main`, so a new dispatch on this branch cancels the running one, not just a pending one. Run 49071377601 was
  still `in_progress` at review time, so dispatching now would cancel it. Recommendation: wait for each run to complete
  (`gh run watch <id>`) before the next dispatch, and use 49071377601's report as evidence once it finishes.

## Minors

- `hardFailBanner_...` is class `flaky` in `chromium` and `pass` in `chromium-dom`; the plan's criterion 2 does not say so.
- Some comments to fix in Task 1.1.1a mention the rerun, not the annotation (the gate-rule doc block,
  `MIN_RUNS_FOR_FLAKY_ESCALATION`, the "Consistency note", `countedRootGroups`); "comments that describe the confirmation
  annotation" may miss them.
- The diff against `origin/main` also carries the earlier attempt's `project_plans/e2e-ci-flake-fixes/` (four files) and
  this folder's stale `validation.md`; no task says whether they ship.

## Checked

- Baseline: 66 `flaky` rows; `backlog.spec.ts` 40 `pass` / 2 `skipped`; `backlog-copy-link.spec.ts` 8 / 4; 5K is `fail`
  in both projects; `bun-expected-diff.json` has no entries.
- Run 49071367636: head `b77759539`, `cancelled`, five shards green. Its report shows the statuses the plan quotes, and
  `tests`, `web-app/src`, `server`, `session`, `scripts` do not differ from HEAD.
- The comparator, select and merge steps are skipped on `pull_request` and run on `workflow_dispatch`. `lint.yml:332`
  runs the `e2e-dev-mode` Jest project.

Not run: Jest, Playwright, the mutation checks (they follow from the code as read), and the `main` run counts from
`research/pitfalls.md`.
