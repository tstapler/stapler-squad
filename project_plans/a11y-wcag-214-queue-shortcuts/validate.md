# Validation: a11y-wcag-214-queue-shortcuts

## Checklist

### Requirements completeness

- [x] All three WCAG 2.1.4 paths documented and one (turn-off) selected as the approach.
- [x] Both dense and legacy queue modes are covered (ACs 2/3 cover dense; AC 7 covers legacy).
- [x] Site-wide cockpit shortcuts (`[`, `?`) gated, not just the queue-local handlers (AC 6).
- [x] The `Ctrl/Cmd+?` modifier binding is explicitly preserved (not gated) in the plan.
- [x] Settings persistence uses localStorage — same as `leaderConfig.ts`, no backend needed.
- [x] Owner decision noted as a prerequisite in the plan header.

### Plan coherence

- [x] New `singleCharConfig.ts` module mirrors the proven `leaderConfig.ts` pattern exactly.
- [x] No new backend RPCs, proto changes, or DB schema changes needed.
- [x] The toggle's `data-shortcuts="keep"` aligns with the existing guard in `shortcutRegistry.ts`.
- [x] Synchronous `getSingleCharEnabled()` call inside the event handler avoids stale-closure risk
  identified in the risk register.
- [x] Task count is 7, well within the 12-task budget.

### Test coverage gaps

- [ ] No existing test for `useReviewQueueNavigation.ts` (noted in research.md). T3 adds one.
- [ ] The Axe CI sweep (`a11y-route-sweep.spec.ts`) currently has no KNOWN entry for `/review-queue`
  for WCAG 2.1.4; the new checkbox control must itself be accessible (needs a label). The plan
  uses a `<label>` wrapping the `<input>` which satisfies the `label` axe rule.
- [ ] `QueueShortcutHelp` snapshot test is not mentioned in existing test files; T6 creates or
  updates it.

### Open questions / owner decisions

1. **Approach confirmation (blocker):** Owner must confirm approach 1 (off switch) before T1
   starts. Approaches 2 (modifier remap) or 3 (focus-scoped) would require a different plan.

2. **Drawer toggle modifier alias:** When single-char shortcuts are off, `[` no longer toggles
   the drawer. Should a `Ctrl+[` alias be added as a follow-up, or in this PR?
   Recommendation: separate follow-up to keep this PR scoped.

3. **Scope of "single-character shortcuts":** The toggle name "single-character shortcuts" could
   imply all single-character shortcuts app-wide (e.g., `j`/`k` are also single characters).
   But `j`/`k` are focus-scoped and already WCAG-compliant; they should not be gated.
   Recommendation: name the setting "Enable navigation shortcuts (], [, ?)" or document clearly
   which keys are affected. The implementation gates only the window-level bindings.

4. **Future `a`/`d`/`s`/`t` bindings:** The spec explicitly defers these until the owner
   confirms the key map (spec section 4). When they are added, they will also need WCAG 2.1.4
   treatment — the same toggle or a modifier requirement. This is out of scope for this item
   but should be noted in the ticket.

### AC cross-reference

| AC | Covered by |
|---|---|
| 1 — toggle in Settings, persists | T1 (`singleCharConfig.ts`), T5 (settings UI) |
| 2 — off disables `]`/`[`/`?` | T2 (`useQueueDenseKeys`), T3 (legacy), T4 (cockpit) |
| 3 — on keeps existing behaviour | T2, T3, T4 regression tests |
| 4 — AT announcement | T5 (native `role="switch"` checked state) |
| 5 — help overlay note | T6 (`QueueShortcutHelp`) |
| 6 — cockpit `[`/`?` gated | T4 (`CockpitShell`) |
| 7 — legacy mode covered | T3 (`useReviewQueueNavigation`) |
| 8 — unit test on/off | T1 (config), T2 (dense), T3 (legacy) |
| 9 — `make quick-check` | T7 |
| 10 — Axe non-regression | T7 |

### Estimated cost (output tokens)

T1–T7 are small, contained frontend tasks. Rough output-token estimate: ~8k (new module ~200
lines, settings component ~80 lines, 3 hook changes ~50 lines each, test additions ~200 lines).
No backend agents needed. Single-wave implementation.
