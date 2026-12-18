# R3 self-review (builder's adversarial pass; no independent ux-expert pass yet)

Status: Task 2.4b (ux-expert review of R3) is still open. This file is the builder's own check, run against Chrome 150 via Playwright with axe-core (WCAG 2.0/2.1/2.2 A and AA tags).

## Checks run (all green at the time of commit)

| Check | Scope | Result |
|---|---|---|
| axe + 44 px targets + horizontal overflow + clipped buttons (`gen/check.mjs`) | 138 configs: 3 variants x phone widths 160, 195, 260, 320, 360, 390, 430 and desktop widths 700, 960, 1024, 1440, both themes; list screens; item types (Critical approval, question, plan, stuck, idle); terminal failed and ended; offline; answer sheet; Prev/Next placements; `states-a`, `states-b`, `mobile-reach`, `index` at 1300, 390 and 320 | 0 failing |
| Keyboard, focus, state (`gen/kb.mjs`) | 41 assertions | 41 pass, 0 fail |
| Measurements (`gen/measure.mjs`) | 3 variants x 3 viewports x 4 items | in `decision.md` |

What the keyboard script covers: j/k and `aria-current`; `t` opens the terminal and focuses it; j inactive while the terminal has focus; F6 leaves the terminal; narrow modal sets `aria-modal`, makes the list inert, keeps Tab inside, and Esc returns focus to the originating row; armed Critical (Approve focuses Confirm, Esc disarms and returns focus to Approve); Skip moves focus to the next title and offers Undo, Undo restores; Approve offers no Undo; a second write within 400 ms is ignored; the answer sheet (Send disabled until an option, sheet inert background, Tab trap, Send above the keyboard, Esc returns focus to "Other answer"); offline disables every write and keeps Next; ended session disables Approve but not Skip; terminal failure keeps Approve enabled; history push versus replace; synthetic swipe steps one item; Prev/Next buttons exist as the alternative; Approve is in the bottom third above the nav for all three placements.

The probe is not vacuous: its first run (before fixes) reported a 22 px wide Approve and a page-level horizontal scroll at 160 px, and axe reported `label-content-name-mismatch` on the row buttons and unfocusable scrollable regions; all were fixed (row name now comes from visible text plus visually hidden annotations; scrollable regions are focusable groups).

## Visual review

Looked at: `d1/d2/d3` desktop at 1440 and 1024 (D3 question item), D1 at 700 (modal) and in dark, all three phone variants, the answer sheet, the armed Critical frame, the plan frame, resolved-elsewhere and ghost frames, the terminal-state matrix, and 160 px phone. Defects found and fixed during the pass: phone frames collapsing to 87 px in the gallery, actions clipped in D3 at 540 px high (ask panel no longer scrolls on its own), pane frames too short, initial focus ring on the title at load.

## Claims that need a second look

1. The per-item terminal arithmetic (6 x 417 ms) is from the baseline's first-select p50s, not a measured triage run.
2. "Ask paints with no network wait" is true of the mockup by construction (synchronous render); in the real app it depends on row data being enough (hook metadata for approvals; not for questions or non-approvals).
3. The 60 s stale threshold and 4 min write cutoff are proposals; 4 min comes from the baseline findings' citation of the approval timeout, which I did not re-open.
4. Terminal rendering is fake monospace text. It says nothing about real ghostty-web focus, key capture or selection behaviour.
5. Swipe was exercised with synthetic `PointerEvent`s, not a touch device. Two-finger or edge swipes (browser back gesture) were not considered.
6. The history demo uses the real History API on a hash-less URL; the real page may route through `@/lib/nav`, whose replace semantics were not checked.

## Gaps (decisions, not omissions)

- The phone list tray from R1 V2 (acting from the list without opening detail) is not redrawn; R3 shows detail only.
- Landscape phone, left-handed mirror, 200% text size and `prefers-reduced-motion` were not exercised beyond the CSS (animation is wrapped in `prefers-reduced-motion: no-preference`).
- `forced-colors` rules are present but not rendered.
- Only one frame per page is keyboard-driven globally (`primary`); the gallery frames respond to clicks but not to the global j/k keys.
- Dwell-mount of the terminal (recommended as a candidate for D3) is not drawn.
