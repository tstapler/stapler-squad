# Validation Plan: fix-rpp-dropdown-ci-overflow

**Date**: 2026-11-04

## Happy Path

After the fix, a user opens the Omnibar on an iPhone-sized viewport (390×844), navigates
to New Project mode, and focuses the Parent Directory field. The dropdown opens upward
(above the input), with all suggestion rows visible within the modal's visible area —
`dropdown.bottom <= modal.bottom` holds. The same is true for the Existing Worktree Path
field in Existing Branch mode.

---

## Requirement → Test Mapping

| Requirement | Test File | Test Name | Type |
|-------------|-----------|-----------|------|
| AC1: T-E2E-RPP-007 passes on CI Bun | `tests/e2e/repo-path-picker-parity.spec.ts` | `T-E2E-RPP-007` (existing, unmodified) | E2E |
| AC2: T-E2E-RPP-008 passes on CI Bun | `tests/e2e/repo-path-picker-parity.spec.ts` | `T-E2E-RPP-008` (existing, unmodified) | E2E |
| AC3: Default downward behavior preserved | Manual: open `RepoPathInput` in desktop viewport; confirm dropdown opens below | Manual/visual |
| AC4: `data-placement="above"` on wrapper, CSS selectors | Inspect DOM in Playwright test after fix; `wrapper.getAttribute("data-placement")` = `"above"` | Manual/DevTools |
| AC5: Space calculation uses scroll parent | Code review: `getScrollParentBottom` traverses ancestors checking `overflow` style | Code review |
| AC6: Consumer unit tests pass | `bunx jest --no-coverage --testPathPatterns="RepoPathInput.test|BacklogItemForm.test|WorkflowForm.test|LocalFileBrowser.test|NewShellDialog.test"` | Unit |
| AC7: Existing e2e suites pass | `npx playwright test session-create-new-project.spec.ts session-create-existing-worktree.spec.ts` | E2E |

---

## CI Pass Gate

Push to a branch; wait for `e2e (Bun build)` CI job to show T-E2E-RPP-007 and T-E2E-RPP-008
green (run IDs for reference: 40184788547, 40186721634, 40188338762, 40279188984 were all red).
The `e2e (Next build)` job must remain green.
