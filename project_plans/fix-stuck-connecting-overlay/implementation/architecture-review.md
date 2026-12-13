# Architecture Review: fix-stuck-connecting-overlay
**Date**: 2026-11-30
**Verdict**: CLEAN

## Constitution Violations

No `docs/adr/ADR-000-architecture-constitution.md` found — skipping constitution check.

## Blockers

*(None)*

## Concerns

*(None)*

## Nitpicks

- **Plan.md references hooks but doesn't name them all in context**: Task 1.1.1a mentions `useSyncExternalStore` indirectly. The plan correctly identifies that all hooks are called before the guard. No structural issue, but the plan could reference the `useMemo` call at lines 26-31 by its `useMemo` name rather than leaving it implicit. No change required.

---

## Review Findings by Lens

**Lens 1 — Structural integrity**: No violations. The proposed change is a single-line early-return in a presentational component (`ConnectingPlaceholder`). It does not change the component's responsibility (displaying connection state for a window), does not introduce cross-layer coupling (no domain logic, no infra dependency added), and does not affect DDD aggregate boundaries (no domain model involved). Testability is unchanged — the component was already independently testable via Jest + RTL mocks.

**Lens 2 — Type-level design**: No violations. `active: boolean` is an appropriate primitive for a presentation prop (not a domain concept requiring a newtype). No new data model is introduced. No illegal states are possible — the guard is a pure boolean evaluation with no state machine implications.

**Lens 3 — Pattern selection**: No violations. `ConnectingPlaceholder` is a pure presentational component (no PoEAA pattern applies — it has no persistence or service layer involvement). The GoF pattern is "Null Object" in spirit — returning `null` for inactive windows is the standard React conditional rendering pattern, not a novel design. The fix is consistent with the Phase 2 build-vs-buy recommendation (build, 1-5 lines).

**Lens 4 — Tech debt trajectory**: CLEAN. `research/architecture.md` recommends "Extend as-is" and correctly justifies it — the touched component has no prior SOLID/DDD violations, and this change does not deepen any existing violation. The existing `useConnectingAnnouncements` guard is the identical pattern already in production, so this is convergent consistency, not technical debt accumulation.

## Summary

CLEAN — 0 blockers, 0 concerns. The plan proposes a minimal, pattern-consistent change to a single presentational component with no architectural implications.
