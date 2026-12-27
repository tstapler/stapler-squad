# Measurements and audits feeding design (Story 2.1)

Date: 2026-12-16. Base `aeb647e51`. Paths relative to repo root; web paths under `web-app/src/`. VERIFIED = line opened or command run this session; DERIVED = computed from CSS/code, not rendered.

## 1. Real-browser chrome budget at 390x844: UNVERIFIED-from-code

Not measured in a browser. Reason: this fresh worktree has no `web-app/node_modules`, no `gen/`, no `session/ent/*` and no `server/web/dist` (checked with `ls`), so a manual instance needs a proto/ent/web/Go build. That build would write generated and ignored files into the worktree outside `project_plans/review-queue-revamp/` (this task's write scope), the host was at load average 15 when started, and the plan allows deriving from code in that case. The budget below is DERIVED. Task 2.1a stays open for a real-browser pass (390x844 with 0, 1 and 3 inline cards) when a manual instance exists (ports 62871/62872, `STAPLER_SQUAD_INSTANCE=claude-manual-test`, `STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-1`; `ss -ltnp | grep -E '62871|62872'` printed nothing at start).

Derived vertical budget at 390x844 (no safe-area), reusing the element table in `research/ux.md` section 1 (pixel values INFERRED there, re-checked against the cited files only by line):

| Zone | px | Source |
|---|---|---|
| Global Header | 0 rendered | see section 3: not mounted at any width |
| Cockpit height | 844 - 72 = 772 | `styles/layout.css.ts:25-27` (`calc(100dvh - var(--bottom-nav-height, 72px))` at <= 900 px) |
| BottomNav (fixed) | ~72-80 | `components/layout/BottomNav.css.ts:5-15`, `globals.css:88` (overwritten at runtime by a ResizeObserver, `BottomNav.tsx:71`) |
| Top chrome, best case (no cards, no banners, filters closed) | ~190 (22%) | research/ux.md s1 rows 1,5,6,8,9,10 |
| Top chrome with 1 inline card + "Oldest item" callout | ~300 (35%) | same |
| Top chrome with 3 inline cards | ~500+ (first row below the fold) | same |
| Target (ADR-041, UX-1) | <= 211 (25%) | `design/ux.md` UX-1 |

Row cost (DERIVED, not rendered): `padding:16px` card with header, context, details, footer and an action strip, so likely 160-250 px per row, about 2 rows visible in the best case.

## 2. Ask-snippet audit (Go detector, read-only)

Sources: `session/review_queue_reason_table.go:15-22` (reason to default context), `session/review_queue_determiner.go:128-145,222-320` (where `Context` is set), `session/detection/pattern_set.go:127-162` and `session/detection/binaries/claude.go` (what `StatusContext` is), `session/review_queue_poller.go:1052-1085` (approval metadata), proto `proto/session/v1/types.proto:955-975` (`ReviewItem.context`, `metadata`).

Key fact (VERIFIED): the context string the detector passes up is the matched pattern's `Description` (for example "Claude Code file permission prompt", `claude.go:99`; "Selection prompt with numbered options", `claude.go:435`; "Generic error indicators (not test failures)", `claude.go:181`) or the default in `statusRules`. It is a label naming which regex fired, not text the agent wrote. It never carries the agent's last message or the question text. The only rich ask data is hook metadata on approvals.

| Reason (`queue.AttentionReason`) | Field carrying the ask today | Sample text (verbatim from source) | Real ask available? |
|---|---|---|---|
| `approval_pending` (hook-backed) | `metadata.tool_input_command` / `tool_input_file`, `cwd`, `escalation_reason`, `risk_level` (`review_queue_poller.go:1070-1079`) | `git push origin HEAD`-style command; `context` is pattern label | YES (command or file, cwd, risk) |
| `approval_pending` (scraped, no hook) | `context` | "Claude Code file permission prompt" / "Generic proceed confirmation" / default "Waiting for approval to proceed" | NO |
| `input_required` (includes AskUserQuestion) | `context` | "Selection prompt with numbered options" / default "Waiting for explicit user input" | NO: question text and options are not in `ReviewItem` |
| `waiting_for_user` | `context` (reason is in `isPromptReason`, `review_queue_reason_table.go:39`; no determiner path sets it in the files read, so it is likely legacy) | none observed | NO |
| `error_state` | `context` | "Generic error indicators (not test failures)" / "Network and connection errors" / default "Error state detected" | NO: matched error line is not included |
| `tests_failing` | `context` | "Tests are failing" (the Claude pattern list is empty, `claude.go:197`) | NO (rarely produced) |
| `task_complete` | `context` | "Claude cost summary line — turn complete" / default "Task completed successfully" | NO: no summary of what was done |
| `idle` | `context` | "Session idle - ready for next task" (`review_queue_determiner.go:144`) | NO |
| `stale` | `context` | `fmt.Sprintf("No activity for %s - session may be stuck or waiting", ...)` (`:313-314`), for example "No activity for 14m0s - session may be stuck or waiting" | Partial: duration only |
| `uncommitted_changes` | `context` | "Uncommitted changes ready to commit" (`:122`) | NO |
| `idle_timeout` | none (deprecated, `queue.go:21`) | n/a | n/a |

**Story 4.2 verdict: TRIGGERED.** Every non-approval reason (input_required, error_state, task_complete, idle, stale, uncommitted_changes) has only a pattern label, so a one-line ask on the row needs a new `ask_snippet` source (last agent message, or AskUserQuestion question plus options). Hook-backed approvals are already covered by metadata. Note for 4.2: questions already exist as a separate pipeline (`server/services/questionkit`, `server/services/approvals/approval_question.go`), which may be a cheaper source than screen scraping; that is for Story 4.2 to decide, not decided here. Row mockups mark such lines "needs AskSnippet (Story 4.2)".

## 3. `--header-height` subtraction analysis (from code; real-browser pass pending)

Verdict: **CONFIRMED, and larger than the plan states.** Two parts:

1. **The global `Header` is not mounted at any width.** `RootShell.tsx:13,30` renders `CockpitShell` (left `DrawerNav` plus fixed `BottomNav`); a search for non-test imports of `components/layout/Header` finds none (the only importers are tests; `settings/features/page.tsx:301` has an unrelated local `Header`). `Header.css.ts:28` hides it below 900 px, but above 900 px nothing renders it either. VERIFIED by `grep -rnE "\{ ?Header ?\}|import Header|<Header" web-app/src` excluding tests (no hits). This contradicts the assumption in ADR-041 decision 2 ("desktop keeps the shared Header", "the Header renders in the layout outside the page wrapper") and requirements scope note. It needs an ADR-041 amendment before Story 4.4: confirm in a real browser that no header renders on desktop, then compaction of `--header-height` is not mobile-only.
2. **`--header-height` is still subtracted everywhere.** Value: `4rem` (64 px) by default (`app/globals.css:74`), `3.5rem` (56 px) at max-width 1024 px (`globals.css:177-181`). Only `JumpToSessionPanel.css.ts:126` zeroes it. Consumers on this route (`app/review-queue/page.css.ts`): `.page` height `calc(var(--viewport-height) - var(--header-height))` (`:7`); `.modal` `paddingTop: var(--header-height)` (`:44`, `:50`); `.modalContent` height (`:58-59`, mobile `:70-71`).

Effects at 390x844 (DERIVED):
- `.page` height = 844 - 56 = 788, inside a cockpit already shrunk to 772 (`layout.css.ts:25-27`), so `.page` is 16 px taller than its container and `mainContent` has `overflow: hidden` (`layout.css.ts:40`): the bottom ~16 px of the page (plus any safe-area growth of the BottomNav) is clipped. The 56 px is not dead space on mobile; it happens to roughly offset the BottomNav that the cockpit has already subtracted, in the wrong direction.
- Mobile modal: `padding-top: 56px` (`page.css.ts:50`) and height `vh - 56`, so the detail view starts 56 px down with a backdrop band above it and nothing under that band to justify it.
- Desktop (> 1024 px): `.page` = 100dvh - 64 px inside a cockpit of full 100dvh, so 64 px of unused space at the bottom of the page, and a 64 px band above the modal (`page.css.ts:44`), with no header present.
- 900-1024 px band: the 3.5rem override applies and the Header is still not mounted (point 1), so the same waste as above at 56 px.

Implication for Story 4.4: the correct page height inside the cockpit is `100%` of `mainContent` (or `--viewport-height` minus `--bottom-nav-height` below 900 px), not a header-based calc. Setting `--header-height: 0px` on a route-scoped wrapper (as `JumpToSessionPanel.css.ts:126` already does) removes the subtraction for `.page`/`.modal` on all widths. Whether that holds on desktop depends on the real-browser confirmation noted above; keep the change flag-gated so rollback stays a flag flip.

## 4. Count consistency (title/count vs tiers vs `ReviewQueueNavBadge`): DISAGREE BY DESIGN (from code)

Real-browser/seeded-queue pass not run (needs the manual instance). From code:
- Panel title count: `totalItems` from `useReviewQueue` (`ReviewQueuePanel.tsx:424,1404`; computed `lib/hooks/useReviewQueue.ts:81,252` as server total plus preserved items). Includes every item the store holds, including working (ACTIVE/PROCESSING) items.
- Summary line: `summaryCount` is built from `byReason` (`ReviewQueuePanel.tsx:1024-1042`), the same unfiltered pool.
- Visible tiers: `needsDecisionItems` + `informationalItems` partition `items` (`:692-699`), where `items` = `allFilteredItems` narrowed to the frozen `reviewingIdsSnapshot` (`:656-660`). `allFilteredItems` drops sessions whose working state is ACTIVE/PROCESSING unless the reason is INPUT_REQUIRED or APPROVAL_PENDING (`:523-530`), then applies user filters. So visible tiers <= `totalItems`.
- `ReviewQueueNavBadge`: `items.length` from `useReviewQueueContext()` (`components/sessions/ReviewQueueNavBadge.tsx:27`), i.e. the store's items, not the filtered or snapshot-frozen list.
- Header counts: `workingCount`, `stuckCount` (`:489-505`) and the `waiting` figure (`:1439`) are derived from the unfiltered pool.

Example (5 needs-decision + 3 informational, 2 of the 3 informational are ACTIVE working sessions): title and NavBadge read 8, the visible tiers read 5 + 1 = 6, "Needs a decision" count 5. New arrivals after the snapshot make title/badge exceed the tiers until "N new items" is accepted. Design consequence: the strip must state which number it shows and use one source (recommended: needs-decision count), with the badge matching it; "Working" stays a separate de-emphasized chip (design/ux.md S2). UNVERIFIED in a rendered page.

## 5. Wired chrome measurements (PR 4, 2026-12-17)

Measured in real Chromium (Playwright, isolated test server, fabricated 2-item queue: one hook-backed approval, one stuck row; the server also seeds working sessions, so one "Working 5" lane chip is shown). "Chrome" is the y of the first queue row's top edge (`boundingBox().y`), asserted by `tests/e2e/review-queue-dense.spec.ts`. Screenshots: the earlier `wired-*.png` set was removed as stale after the review fixes; use `design/screenshots/verify/` on branch `rqr-ux-verify-shots`.

| Viewport | Flag off | Flag on | Budget |
|---|---|---|---|
| Phone, 390 px wide (iPhone 13 descriptor, viewport 390x664) | 447 px | 162 px | <= 211 px (25% of 844); guard tightened from 0.5x to 0.25x |
| Desktop 1440x900 | 447 px | 162 px | <= 225 px (25% of 900) |

What the 162 px is made of (flag on, phone): 16 px page padding, the 52 px strip, the 60 px lane-chip row (shown only because a lane has entries; without one the first row sits about 60 px higher), the "Needs a decision" group heading, and the 12 px gap. The earlier 382 px figure (plan session) was the unwired chrome with the legacy header block wrapping at 390 px; the 447 px legacy figure here is the legacy header block plus one inline card ("Currently Working", 5 sessions) on this server; the server's global memory banner overlays the page and does not shift it. Both flag-off numbers are untouched-markup baselines, not targets.

Review-fix pass (same day): the selected row no longer carries decision buttons on a phone or beside the pane, so the row is compact and chrome above the first row is unchanged by it (e2e chrome guards still pass at 0.25 x 844). The reviewer's real-device figures were 235 px flag off and 102 px flag on without the lane row (162 px with it); both sit under the 211 px budget.

UX-fix pass (PR 9, 2026-12-18): re-measured by `review-queue-dense.spec.ts` against the fabricated queue: flag on 162 px at 390 and 1440 (unchanged, lane row included), flag off 447 px on this server (the reviewer's 235 px / 102 px figures use a different queue; the guards assert the 0.25 budget, not those values). New guards: the selected approval row is no taller than an unselected one and row 2 does not move when row 1 is selected (Create Rule now sits beside the row as a compact "Rule" button instead of a block under it), and with toasts present `elementFromPoint` at the tray's Approve centre is the button and the toast deck ends above the tray (the dock adds `--queue-tray-height`, published by the tray).

Other facts recorded by the same runs:
- The tray sits above the BottomNav and its Approve is in the first viewport at 390x664 (`toBeInViewport`); the last list row scrolls clear of it (bounding-box assertion).
- The strip's box is <= 52 px tall at 390 px.
- Desktop at 1440: the list column is `clamp(440px, 38%, 600px)` and the detail pane fills the rest; the legacy modal is not rendered (`getByRole("dialog")` count 0) and no tray renders.
- The iPhone 13 Playwright descriptor's viewport height is 664 px, not 844. The 25% budget is stated against 844 in the plan, so the guard uses `0.25 * 844`; the measured px value does not depend on viewport height.
- A real server can paint its toast deck over the tray (seen in a failed run's screenshot: a "Stuck session" notification covering the bottom controls). Not changed here; it is the toast dock's placement, worth a device check (checklist item).

Bundle (web-app, `bun run build`, minified): total JS 6,080,140 B (main) to 6,088,202 B (this branch), +8,062 B (gate: <= 48 KB); initial JS 1,426,777 B both, +0 B (gate: <= 1 KB); `build/compare-stats-cli.ts` reported "growth gate passed". `size-limit` itself cannot run on this machine's Bun isolated install: it imports `@size-limit/file` from its own cache path, where the isolated linker did not link it (ERR_MODULE_NOT_FOUND). The same total (6,088,202 B) is far under its 8,000,000 B cap.
