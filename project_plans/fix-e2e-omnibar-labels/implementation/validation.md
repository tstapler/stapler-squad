# Validation Plan: fix-e2e-omnibar-labels

**Feature**: Update E2E test locators and extract OmnibarPage helper after PR #1166 redesign
**Date**: 2026-11-04
**Coverage**: AC1–AC7 (7/7)

---

## Happy Path End-to-End Scenario

A developer opens the stapler-squad app at the home route (`/`), presses `Ctrl+Shift+K`, and sees
the omnibar creation panel with five session-type radio buttons. Three are visible immediately
("New branch (isolated)", "Existing folder", "Temporary (no git)"); two ("Existing branch", "New
Project") are behind a "More" toggle. The developer clicks a radio, optionally adjusts
sub-options, and presses the "Create" button (`data-testid="omnibar-create-session-button"`). The
app navigates to the new session URL.

After this change, every spec file that tests this flow does so through `OmnibarPage.openFromUrl`
and `OmnibarPage.selectSessionType`, using the current radio copy, and the 90 baseline rows that
previously timed out are removed from `next-e2e-baseline.json`.

---

## Notes on Verification Approach

This is a test-maintenance chore: no production Go or TypeScript source is modified (AC7). The
"tests" for each AC are therefore meta-checks — static analysis, grep/diff assertions, and
Playwright spec runs — not new Go unit tests. Each verification step names the exact command to
run and the expected outcome.

All commands are run from `tests/e2e/` unless noted.

---

## AC1 — All 10 spec files use current radio-button copy

**What must be true**: No spec file among the 10 targets contains any of the four stale radio
labels: "New Worktree" (as a session-type radio name, not the sub-group label), "Directory" (as
a session-type radio name), "Use Worktree".

The label "New Worktree" still appears in `session-create-new-project.spec.ts` as the name of the
"Open as" sub-group radio — that is not stale and must not be removed.

### Check 1a — stale_label_new_worktree_absent_in_session_type_context

```bash
# Grep for the stale label in radio-name context (getByRole('radio'...) or getByLabel).
# Match only lines where it appears as a session-type radio name string.
# In session-create-new-project.spec.ts the sub-group uses 'New Worktree' — verify that file
# still has it in the sub-group only, not as the primary type selector.
grep -n "'New Worktree'" \
  alias.spec.ts \
  launcher-presets.spec.ts \
  omnibar-backlog-intent-confirm.spec.ts \
  one-off-session.spec.ts \
  session-create-directory.spec.ts \
  session-create-existing-worktree.spec.ts \
  session-create-new-worktree.spec.ts \
  session-creation-async.spec.ts \
  touch-targets.spec.ts
```

**Expected**: no output (exit 0 from grep means no match). The label `'New Worktree'` must not
appear in those 9 files at all.

```bash
# In the new-project spec, 'New Worktree' is legitimate in the "Open as" sub-group.
# Verify it appears only on lines referencing that sub-selector, not as the primary type.
grep -n "'New Worktree'" session-create-new-project.spec.ts
```

**Expected**: every matching line contains `nth(0)` (after the nth fix) and relates to the "Open
as" sub-group selector — no match for a primary `selectSessionType` call with that string.

### Check 1b — stale_label_directory_absent_in_session_type_context

```bash
grep -n "name: 'Directory'" \
  alias.spec.ts \
  launcher-presets.spec.ts \
  omnibar-backlog-intent-confirm.spec.ts \
  one-off-session.spec.ts \
  session-create-directory.spec.ts \
  session-create-existing-worktree.spec.ts \
  session-create-new-worktree.spec.ts \
  session-creation-async.spec.ts \
  touch-targets.spec.ts
```

**Expected**: no output. (In `session-create-new-project.spec.ts`, "Directory" appears in the
"Open as" sub-group and is not renamed — but that file is not in this grep.)

### Check 1c — stale_label_use_worktree_absent

```bash
grep -rn "Use Worktree" \
  alias.spec.ts \
  launcher-presets.spec.ts \
  omnibar-backlog-intent-confirm.spec.ts \
  one-off-session.spec.ts \
  session-create-directory.spec.ts \
  session-create-existing-worktree.spec.ts \
  session-create-new-worktree.spec.ts \
  session-create-new-project.spec.ts \
  session-creation-async.spec.ts \
  touch-targets.spec.ts
```

**Expected**: no output.

### Check 1d — current_labels_present_in_expected_files

```bash
grep -l "New branch (isolated)" \
  session-create-new-worktree.spec.ts \
  session-create-new-project.spec.ts   # indirectly via OmnibarPage.SESSION_TYPE_LABELS
grep -l "Existing folder"   session-create-directory.spec.ts
grep -l "Existing branch"   session-create-existing-worktree.spec.ts
grep -l "Temporary (no git)" one-off-session.spec.ts launcher-presets.spec.ts
grep -l "New Project"       session-create-new-project.spec.ts
```

**Expected**: each grep returns the named file (exit 0). The labels may appear as string
arguments to `selectSessionType`, in `SESSION_TYPE_LABELS` reference, or directly in
`getByRole('radio', { name: ... })` calls.

---

## AC2 — Tests targeting advanced types expand "More" first

**What must be true**: Any test that selects `existing_worktree` or `new_project` reaches the
radio through `OmnibarPage.selectSessionType`, which auto-expands "More" before clicking. No spec
file directly calls `getByRole('radio', { name: 'Existing branch' })` or `getByRole('radio', {
name: 'New Project' })` without first expanding "More".

### Check 2a — advanced_type_selection_routed_through_selectSessionType

```bash
# Direct radio clicks for advanced types must not appear outside OmnibarPage.ts itself.
grep -n "getByRole.*radio.*Existing branch\|getByRole.*radio.*New Project" \
  session-create-existing-worktree.spec.ts \
  session-create-new-project.spec.ts \
  alias.spec.ts \
  omnibar-backlog-intent-confirm.spec.ts
```

**Expected**: no output. All calls to these radios must route through `selectSessionType`.

### Check 2b — selectSessionType_expands_more_for_advanced_types (static review of OmnibarPage.ts)

```bash
# Verify ADVANCED_TYPES set contains both keys.
grep -n "ADVANCED_TYPES" pages/OmnibarPage.ts
```

**Expected**: at least two lines — the `Set<SessionType>` definition containing
`'existing_worktree'` and `'new_project'`, and the `if (ADVANCED_TYPES.has(type))` guard inside
`selectSessionType`.

### Check 2c — more_button_role_selector_present_in_omnibarpage

```bash
grep -n "More" pages/OmnibarPage.ts
```

**Expected**: a line containing `getByRole('button', { name: /More/i })` and `moreButton.click()`.

---

## AC3 — OmnibarPage.ts exists and all 10 spec files import it

**What must be true**: `tests/e2e/pages/OmnibarPage.ts` exists, TypeScript compiles cleanly, and
all 10 affected spec files import from it.

### Check 3a — omnibarpage_file_exists

```bash
test -f pages/OmnibarPage.ts && echo "EXISTS" || echo "MISSING"
```

**Expected**: `EXISTS`.

### Check 3b — omnibarpage_compiles_cleanly

```bash
# Run TypeScript compiler in noEmit mode from the e2e root.
npx tsc --noEmit 2>&1 | head -40
```

**Expected**: exit 0, no output (or only unrelated pre-existing warnings). Any error mentioning
`OmnibarPage.ts` or the importing spec files is a blocker.

### Check 3c — all_10_spec_files_import_omnibarpage

```bash
for f in \
  alias.spec.ts \
  launcher-presets.spec.ts \
  omnibar-backlog-intent-confirm.spec.ts \
  one-off-session.spec.ts \
  session-create-directory.spec.ts \
  session-create-existing-worktree.spec.ts \
  session-create-new-project.spec.ts \
  session-create-new-worktree.spec.ts \
  session-creation-async.spec.ts \
  touch-targets.spec.ts; do
  if grep -q "OmnibarPage" "$f"; then
    echo "OK: $f"
  else
    echo "MISSING: $f"
  fi
done
```

**Expected**: 10 lines starting with `OK`. Any `MISSING` line is a blocker.

**Note**: `touch-targets.spec.ts` uses only the readiness anchor fix (not `OmnibarPage.openFromUrl`
or `selectSessionType`) — confirm whether it needs the import. If the spec adopts the union
selector inline rather than via the class, it does not need the import; adjust the check
accordingly after implementation.

### Check 3d — omnibarpage_exports_required_symbols

```bash
grep -n "export" pages/OmnibarPage.ts
```

**Expected**: lines exporting `SESSION_TYPE_LABELS`, `SessionType` (type), `ADVANCED_TYPES`, and
`OmnibarPage` (class). Missing any of these breaks importing specs.

---

## AC4 — `page.getByText("New Session").click()` removed from alias.spec.ts and omnibar-backlog-intent-confirm.spec.ts

### Check 4a — new_session_button_click_absent_in_alias_spec

```bash
grep -n "getByText.*New Session\|getByText.*\"New Session\"\|\.getByText('New Session')" \
  alias.spec.ts
```

**Expected**: no output.

### Check 4b — new_session_button_click_absent_in_backlog_intent_spec

```bash
grep -n "getByText.*New Session\|getByText.*\"New Session\"\|\.getByText('New Session')" \
  omnibar-backlog-intent-confirm.spec.ts
```

**Expected**: no output.

### Check 4c — ctrl_shift_k_used_via_omnibarpage_in_both_files

```bash
grep -n "openFromUrl\|Control+Shift+K" alias.spec.ts omnibar-backlog-intent-confirm.spec.ts
```

**Expected**: at least one matching line in each file. `openFromUrl` calls `keyboard.press('Control+Shift+K')` internally; direct references to the key string are also acceptable if a file calls it without the helper.

---

## AC5 — Mobile readiness anchor fixed (no longer uses `input[aria-label="Search sessions"]` alone)

**What must be true**: Any `waitForSelector` or `waitForURL` that previously relied on
`input[aria-label="Search sessions"]` as its sole selector has been updated to the union selector
`'input[aria-label="Search sessions"], [aria-label="Create new session"]'`. This applies to
`touch-targets.spec.ts` (block 2) and `session-creation-async.spec.ts`.

### Check 5a — sole_search_input_selector_absent_as_readiness_anchor

```bash
# Catch any remaining solo search-input wait (the bad old form).
grep -n "waitForSelector.*'input\[aria-label=\"Search sessions\"\]'" \
  touch-targets.spec.ts \
  session-creation-async.spec.ts
```

**Expected**: no output. A match means the fix was not applied.

### Check 5b — union_selector_present_in_touch_targets_block2

```bash
grep -n "Create new session" touch-targets.spec.ts
```

**Expected**: at least one line containing `[aria-label="Create new session"]` as part of a union
selector (after the `, ` from `input[aria-label="Search sessions"], `).

### Check 5c — union_selector_present_in_session_creation_async

```bash
grep -n "Create new session" session-creation-async.spec.ts
```

**Expected**: at least one matching line inside the `openInCreationMode` function.

### Check 5d — omnibarpage_union_selector_matches_plan (static review)

```bash
grep -n "Create new session" pages/OmnibarPage.ts
```

**Expected**: one line containing the full union selector:
`'input[aria-label="Search sessions"], [aria-label="Create new session"]'`
used in `waitForSelector` inside `openFromUrl`.

---

## AC6 — Running the 10 affected spec files produces 0 failures

This is the definitive gate. All preceding checks are static; this confirms runtime correctness.

### Check 6a — all_10_specs_pass_with_zero_failures

```bash
# Run from tests/e2e/ with the isolated test server (global-setup.ts starts it automatically).
# Run each file individually first to confirm counts; then run them together.
bun run test -- \
  alias.spec.ts \
  launcher-presets.spec.ts \
  omnibar-backlog-intent-confirm.spec.ts \
  one-off-session.spec.ts \
  session-create-directory.spec.ts \
  session-create-existing-worktree.spec.ts \
  session-create-new-project.spec.ts \
  session-create-new-worktree.spec.ts \
  session-creation-async.spec.ts \
  touch-targets.spec.ts 2>&1 | tail -20
```

**Expected**: the Playwright summary line reads `X passed` with the number matching the original
90 previously-failing tests (now passing), and `0 failed`.

### Check 6b — expected_passing_counts_per_file

| File | Previously failing | Expected to pass after fix |
|---|---|---|
| `alias.spec.ts` | 4 | 4 |
| `launcher-presets.spec.ts` | 2 | 2 |
| `omnibar-backlog-intent-confirm.spec.ts` | 2 | 2 |
| `one-off-session.spec.ts` | 8 | 8 |
| `session-create-directory.spec.ts` | 14 | 14 |
| `session-create-existing-worktree.spec.ts` | 14 | 14 |
| `session-create-new-project.spec.ts` | 22 | 22 |
| `session-create-new-worktree.spec.ts` | 4 | 4 |
| `session-creation-async.spec.ts` | 2 | 2 |
| `touch-targets.spec.ts` | 18 | 18 |
| **Total** | **90** | **90** |

### Check 6c — nth_fix_does_not_break_new_project_open_as (error path guard)

The `nth(1)` → `nth(0)` change in `session-create-new-project.spec.ts` test `T-E2E-NP-005` is
correct only if exactly one "New Worktree" radio exists in the radiogroup after the rename. Verify
by inspecting the OmnibarCreationPanel component:

```bash
grep -n "New Worktree" \
  ../../web-app/src/components/sessions/OmnibarCreationPanel.tsx \
  ../../web-app/src/components/sessions/OmnibarCreationPanel.tsx
```

**Expected**: "New Worktree" appears only in the "Open as" sub-group section — not in the
primary session-type radio list (which now reads "New branch (isolated)"). This confirms `nth(0)`
is the only valid index and `nth(1)` would timeout.

### Check 6d — baseline_row_count_decreases_by_exactly_90

```bash
# Before edit: capture count.
BEFORE=$(jq 'length' baseline/next-e2e-baseline.json)
echo "Before: $BEFORE"
```

After the surgical baseline edit (Phase 2):

```bash
AFTER=$(jq 'length' baseline/next-e2e-baseline.json)
DIFF=$((BEFORE - AFTER))
echo "After: $AFTER, Removed: $DIFF"
```

**Expected**: `Removed: 90`. Any other value means either the edit removed too few (some stale
rows remain) or too many (non-failing rows were deleted, masking real regressions).

### Check 6e — baseline_json_valid_after_edit

```bash
jq . baseline/next-e2e-baseline.json > /dev/null && echo "VALID" || echo "INVALID"
```

**Expected**: `VALID`.

---

## AC7 — No new `data-testid` added to production components

**What must be true**: No file under `web-app/src/` has a new `data-testid` attribute introduced
by this change. This is verified by diffing against `origin/main`.

### Check 7a — no_new_data_testid_in_production_sources

```bash
# Run from repo root.
git diff origin/main -- 'web-app/src/' | grep '^\+' | grep 'data-testid'
```

**Expected**: no output. Any `+` line containing `data-testid` is a violation of AC7.

### Check 7b — production_files_not_modified_at_all

```bash
git diff --name-only origin/main -- 'web-app/src/' 'server/' 'session/' 'config/'
```

**Expected**: no output. This is a test-only change; the diff must contain only files under
`tests/e2e/` and `project_plans/`.

---

## Error-Path Checks

The following checks guard against the most likely implementation mistakes.

### EP1 — openFromUrl_does_not_call_addInitScript_after_goto

`addInitScript` must be called before `page.goto` — calling it after has no effect because the
init script runs at page load time.

```bash
# Verify order in OmnibarPage.ts: addInitScript appears before goto.
awk '/addInitScript/{a=NR} /goto/{b=NR} END{if(a && b && a<b) print "OK: addInitScript before goto"; else print "ERROR: wrong order"}' pages/OmnibarPage.ts
```

**Expected**: `OK: addInitScript before goto`.

### EP2 — no_duplicate_openInCreationMode_in_specs_that_use_omnibarpage

After the refactor, specs that import `OmnibarPage` must not retain a local
`openInCreationMode` function (dead code, potential confusion).

```bash
grep -n "function openInCreationMode\|const openInCreationMode\|async function openInCreationMode" \
  alias.spec.ts \
  omnibar-backlog-intent-confirm.spec.ts \
  one-off-session.spec.ts \
  session-create-directory.spec.ts \
  session-create-existing-worktree.spec.ts \
  session-create-new-project.spec.ts \
  session-create-new-worktree.spec.ts
```

**Expected**: no output. (Remaining in `session-creation-async.spec.ts` is acceptable only if
that file does not import `OmnibarPage` — it uses only the readiness anchor fix.)

### EP3 — launcher_presets_uses_correct_submit_testid

```bash
grep -n "omnibar-footer-submit" launcher-presets.spec.ts
```

**Expected**: no output (stale testid removed).

```bash
grep -n "omnibar-create-session-button" launcher-presets.spec.ts
```

**Expected**: at least one matching line.

### EP4 — no_bare_bottom_nav_selector_as_readiness_anchor

The plan explicitly warns against using `[aria-label="Bottom navigation"]` alone as a readiness
anchor (it has `display:none` at desktop viewports ≥900 px and would timeout in desktop tests).

```bash
grep -rn '"Bottom navigation"\|'\''Bottom navigation'\''' \
  alias.spec.ts \
  omnibar-backlog-intent-confirm.spec.ts \
  one-off-session.spec.ts \
  session-create-directory.spec.ts \
  session-create-existing-worktree.spec.ts \
  session-create-new-project.spec.ts \
  session-create-new-worktree.spec.ts \
  session-creation-async.spec.ts \
  pages/OmnibarPage.ts
```

**Expected**: no output. The union selector uses `[aria-label="Create new session"]` (the BottomNav
button element, not the nav container), which is not affected by the `display:none` applied to the
parent nav at desktop widths.

---

## Verification Sequence (Recommended Order)

Run checks in this order to get fast feedback on the most likely failure modes:

1. **AC3a** — `OmnibarPage.ts` exists
2. **AC3b** — TypeScript compiles (catches import errors and type mismatches in one pass)
3. **AC3c** — all 10 files import `OmnibarPage`
4. **AC1a–1d** — stale labels gone, current labels present
5. **AC2a** — no direct advanced-type radio clicks in specs
6. **AC4a–4b** — `getByText("New Session")` gone from alias and backlog-intent specs
7. **AC5a–5d** — mobile anchor fixed
8. **EP1–EP4** — error-path guards
9. **AC7a–7b** — no production changes
10. **AC6a** — full Playwright run (most expensive; run last)
11. **AC6d–6e** — baseline JSON count and validity

---

## Summary

| Check ID | AC | Type | Description |
|---|---|---|---|
| 1a | AC1 | grep/static | Stale "New Worktree" label absent in 9 spec files |
| 1b | AC1 | grep/static | Stale "Directory" radio name absent in 9 spec files |
| 1c | AC1 | grep/static | Stale "Use Worktree" label absent in all 10 spec files |
| 1d | AC1 | grep/static | Current labels present in expected spec files |
| 2a | AC2 | grep/static | Advanced types not targeted directly (routed via `selectSessionType`) |
| 2b | AC2 | grep/static | `ADVANCED_TYPES` set contains both keys |
| 2c | AC2 | grep/static | "More" button expand present in `OmnibarPage.selectSessionType` |
| 3a | AC3 | shell | `pages/OmnibarPage.ts` file exists |
| 3b | AC3 | tsc | TypeScript compiles cleanly with no new errors |
| 3c | AC3 | shell | All 10 spec files import `OmnibarPage` |
| 3d | AC3 | grep/static | All required exports present in `OmnibarPage.ts` |
| 4a | AC4 | grep/static | `getByText("New Session").click()` absent in `alias.spec.ts` |
| 4b | AC4 | grep/static | `getByText("New Session").click()` absent in backlog-intent spec |
| 4c | AC4 | grep/static | Ctrl+Shift+K (via `openFromUrl`) used in both files |
| 5a | AC5 | grep/static | Solo search-input selector absent as readiness anchor |
| 5b | AC5 | grep/static | Union selector with `Create new session` in `touch-targets.spec.ts` |
| 5c | AC5 | grep/static | Union selector with `Create new session` in `session-creation-async.spec.ts` |
| 5d | AC5 | grep/static | Union selector present in `OmnibarPage.openFromUrl` |
| 6a | AC6 | Playwright | 10 spec files run with 0 failures |
| 6b | AC6 | Playwright | Per-file pass counts match expected totals (table) |
| 6c | AC6 | grep/static | `nth(0)` fix is correct (only one "New Worktree" in primary group) |
| 6d | AC6 | jq | Baseline JSON row count decreases by exactly 90 |
| 6e | AC6 | jq | Baseline JSON is valid after edit |
| 7a | AC7 | git diff | No new `data-testid` in `web-app/src/` |
| 7b | AC7 | git diff | No production source files modified |
| EP1 | — | awk/static | `addInitScript` called before `page.goto` in `OmnibarPage.ts` |
| EP2 | — | grep/static | No dead `openInCreationMode` in files that use `OmnibarPage` |
| EP3 | — | grep/static | Stale `omnibar-footer-submit` testid gone from `launcher-presets.spec.ts` |
| EP4 | — | grep/static | No bare `"Bottom navigation"` aria-label used as readiness anchor |

**Total checks**: 28
**By type**:
- grep / static inspection: 20
- TypeScript compilation: 1
- Playwright E2E run: 2 (AC6a + AC6b)
- jq JSON validation: 2 (AC6d + AC6e)
- shell existence: 1 (AC3a)
- git diff: 2 (AC7a + AC7b)

**Requirements coverage**: 7/7 ACs covered (AC1 × 4 checks, AC2 × 3, AC3 × 4, AC4 × 3, AC5 × 4, AC6 × 5, AC7 × 2 + 4 error-path guards).
