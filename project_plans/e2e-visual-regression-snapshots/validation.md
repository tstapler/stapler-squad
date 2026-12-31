# Validation: e2e Visual Regression Snapshots

**Date:** 2026-11-04

---

## Plan Validation

### AC Coverage Check

| Acceptance Criterion | Covered By | Gap? |
|---|---|---|
| `chromium` visual-regression tests pass without `--update-snapshots` | Tasks 3, 5 | None |
| `chromium-dom` visual-regression tests pass without `--update-snapshots` | Tasks 4, 5 | None |
| 4 baseline entries updated from `"class": "fail"` to `"class": "pass"` | Task 6 | None |
| `bun-expected-diff.json` has no visual-regression entries | Implicit (entries never added) | Verify |
| `make ci` / `e2e-bun` exits 0, no comparator `fail` findings | Task 9 | None |
| `docs/how-to/update-visual-snapshots.md` exists | Task 7 | None |

**Gap noted:** The plan doesn't explicitly verify `bun-expected-diff.json` is clean. Add a check
to Task 9: `grep -c "visual-regression" tests/e2e/baseline/bun-expected-diff.json` must return 0.

### Dependency Check

- **Task 2 (binary build) → Tasks 3, 4, 5**: All snapshot runs need `TEST_SERVER_BINARY`.
- **Tasks 3+4 → Task 5**: Can't verify without first regenerating.
- **Task 5 → Task 6**: Baseline update should only happen after snapshots are confirmed clean.
- **Tasks 3–6 → Task 9**: PR can only be opened with all artifacts ready.
- **Task 8** is independent of Tasks 1–7 and can be drafted in parallel.

Dependencies are correctly ordered in the plan.

### Environment Reproducibility

The plan correctly specifies the Noble Docker image for all regeneration runs. Key concern: the
`global-setup.ts` must run to create theme fixture JSON files. When running inside Docker with
`--update-snapshots`, global-setup still fires (it runs before any test), so theme fixtures are
created in the mounted workspace. After the Docker run exits, those generated `.json` files remain
on disk (they're in the workspace volume mount). Confirm they aren't accidentally committed.

The `.gitignore` or `tests/e2e/fixtures/` should exclude the generated `*-theme.*.json` files.

**Action:** Check that `tests/e2e/fixtures/*-theme.*.json` is gitignored or not tracked. If not,
add to `.gitignore`.

### Baseline JSON Edit Risk

Editing `next-e2e-baseline.json` (which is 122k+ lines) manually is error-prone. Use `jq` or a
targeted script:

```bash
# Verify before edit:
jq '[.[] | select(.spec == "visual-regression.spec.ts" and (.project == "chromium" or .project == "chromium-dom"))]' \
  tests/e2e/baseline/next-e2e-baseline.json

# Edit with jq:
jq '(.[] | select(.spec == "visual-regression.spec.ts" and (.project == "chromium" or .project == "chromium-dom")) | .class) |= "pass"' \
  tests/e2e/baseline/next-e2e-baseline.json > tmp.json && mv tmp.json tests/e2e/baseline/next-e2e-baseline.json
```

The `runs` arrays can remain as-is — the comparator reads `class` to determine gating, not the
historical run data.

### Flakiness Risk

`waitForTimeout(500)` is a time-based settle. On slow CI runners it may be insufficient. The
existing visual-* theme projects use the same timeout and have committed passing snapshots, so
this risk is low. However, `chromium-dom`'s DOM renderer path may render text slightly differently
on each run (font metrics). Monitor for flakiness in the first 3 CI runs after the PR merges.

### Doc Completeness

The `docs/how-to/update-visual-snapshots.md` must include:
- Version extraction command (from `bun.lock`)
- Full Docker run command with all env vars
- Which `--project` flags to use
- How to handle the binary (build outside, mount in)
- Reference to `run-ci-shard.sh` for the definitive project list
- Gitignore check for theme fixture JSON files
- How to update `next-e2e-baseline.json` after snapshots change

### Conclusion

The plan is sound and covers all acceptance criteria. Two additions:
1. Add an explicit `bun-expected-diff.json` check to Task 9.
2. Add a gitignore check for theme fixture JSON files to Task 3 or as a pre-flight step.

No fundamental redesign needed.
