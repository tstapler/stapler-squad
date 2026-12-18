# UX design: review-queue-revamp

Status: flows, states, acceptance criteria and test hypotheses. No mockups here: rounds R1-R4 (plan Epic E2, Stories 2.2-2.5) produce them and will confirm or overturn the hypotheses below. Wireframes are ASCII structure sketches only, to fix the interaction model; pixel decisions belong to the rounds.

Inputs: `requirements.md`, `research/ux.md` (pixel numbers there are CSS-derived, not rendered), `research/features.md`, `implementation/plan.md` (flags `review_queue_dense_layout`, `review_queue_prefetch`, `review_queue_snapshot_first`; seams `QueueStrip`, `LaneChip`, `ReviewQueueRow`; `DefaultTab` open decision).

## 0. Design principles

| # | Principle | Why (source) |
|---|---|---|
| P1 | Decide from the row; open the terminal only to steer. | Operator decision = approve / answer / steer / skip (research/ux.md s3). |
| P2 | Triage never blocks on the terminal. The ask is usable while the terminal connects. | Latency is the core complaint; terminal failure must not strand the operator. |
| P3 | One strip, one list, one sequence. Owner-action, plan-review and queue items form one ordered sequence with a type tag, not separate off-page sections. | features.md s6 item 4: those items are outside j/k and auto-advance and navigate away. |
| P4 | Whole row is one >= 44 px target; secondary actions live in the focused/expanded state. | WCAG 2.5.5 (owner mobile target), research/ux.md s4. |
| P5 | Severity and reason are never colour-only; unknown severity reads "Severity not recorded", never Low. | ADR-001 behaviour in `SeverityBadge.tsx`; WCAG 1.4.1. |
| P6 | Gestures accelerate, never gate. Every swipe has a visible single-tap equivalent and an undo. | WCAG 2.5.1; accidental approve/deny risk. |
| P7 | Nothing reorders under the pointer or cursor. New arrivals wait behind a banner/chip until the operator accepts them. | Existing snapshot-freeze behaviour (`reviewingIdsSnapshot`); keep it. |
| P8 | Acting on stale data is the dangerous case: offline disables approve/deny, never silently queues them. | research/ux.md s5. |
| P9 | Every state has an exit. No modal, banner or error without a way out. | UX standard for this plan. |
| P10 | Legacy layout stays byte-identical with flags off. | plan: Risk Control. |

## 1. Surface inventory

Interactive (full treatment): S1 QueueStrip, S2 Lane chips (folded inline cards), S3 Filter/sort sheet, S4 Queue row, S5 List container (selection, keyboard, focus), S6 Detail view (ask panel + terminal), S7 Mobile step navigation and action tray, S8 Edge and degraded states, S9 Skip / bulk skip with undo, S10 Shortcut help.

Non-interactive (condensed): N1 select-to-ready client timing metric, N2 feature flags.

## 2. Interactive surfaces

### S1 QueueStrip (replaces title row, stats, banners, filter row)

```
mobile 390 wide (target <= ~56 px, chrome total <= 25% of 844)
+------------------------------------------------+
| Review  7 needs you  oldest 14m   [Filter 2][⋯]|
+------------------------------------------------+
desktop: same strip, plus auto-advance toggle and sort inline
```
Contents: count of needs-decision items, oldest age (replaces the always-on "Oldest item" banner), filter button with active-count, overflow menu (Auto-advance toggle, Refresh, Skip all, Help). Stale/new-items/offline signals attach to the strip as a single status slot (one at a time, priority: offline > stale > new items), not stacked banners.

Flow:
1. Operator glances at the strip: count and oldest age answer "is anything blocking?" (phone glance job, 10-60 s sessions).
2. Tap/click Filter opens S3. Tap `⋯` opens overflow menu.
3. Status slot "N new items" tap accepts the snapshot refresh; the list updates and focus stays on the current row.
4. Refresh in overflow: spinner in the strip, list stays interactive.

Errors / edges: see S8 (stale, offline, refresh failure). Overflow menu closes on Escape, outside tap, or selection; focus returns to the `⋯` button.

### S2 Lane chips (fold Pending Questions, Plan Reviews, Currently Working)

```
[All 7] [Approve 3] [Question 2] [Plan 1] [Stuck 1] | Working 4 >
```
Chips are a single scrollable row (no wrap); each is >= 44 px tall. "Working" is a separate, de-emphasized trailing chip that opens a read-only list, since those items need nothing. Owner-action and plan-review items appear in the main list under their lane and act in place (answer / approve plan) where `getAvailableActions` allows; otherwise the action button reads "Open in backlog" and says it leaves the page (no surprise navigation).

Flow: tap chip filters the list and announces "Showing 3 approvals" (polite live region); tap active chip again returns to All. Selection and scroll position are preserved per lane where the item still exists.

Errors / edges: lane with zero items is hidden except while it is the active lane (shows "No approvals. All clear" with a "Show all" exit). Chip-row overflow scroll shows a fade/partial-chip cue, not a hidden scrollbar.

### S3 Filter / sort sheet

Mobile: bottom sheet above BottomNav; desktop: popover anchored to the strip. Contains search, reason, severity, program, category, tag, PR yes/no, diverged-only, sort, direction, grouping (existing filters; include/exclude variants retained, URL keys unchanged).

Flow: open -> change filters (list updates live behind the sheet, count shown on the Apply/Done button) -> Done or Escape closes; Clear all resets; focus returns to the Filter button.

Errors / edges: filters hiding all needs-decision items show the existing hidden-by-filter state with "Clear filter" (S8). Search with no matches shows "No items match" plus Clear. Keyboard open on mobile must not push the sheet's Done button offscreen (use `visualViewport`/`--viewport-height`).

### S4 Queue row

Fixed anatomy, fixed height with line clamp (hypothesis H2):
```
[glyph] Title / repo                       age
        reason: one-line ask (clamped, 1-2 lines)
        [severity text+icon]  [+N/-M]            (>=44px tall as one target)
```
Per reason (R2 draws >= 2 variants of each): approval (command or file, cwd, risk, rule-match cue), question (question text, option count), idle/input-required (last agent message or "waiting for you"), stuck (stuck reason, time stuck), task-complete (PR state, diverged cue), plan review (plan title). Idle, complete and question rows show the agent's last assistant message as `ask_snippet` (server: tail of the Claude transcript read once per queue entry, redacted and sanitized, end-preserving, at most 240 runes). When none exists the row shows a labelled status ("Idle. Waiting for your next instruction."), never the detector pattern text, and the detail panel heading reads "Status" instead of "Last message".

Demoted off the row (to detail/long-press): full path, program, branch, tags, duplicate priority badge. Age shows time-in-queue (`detectedAt`) in preference to "Last Activity".

Actions: only the focused/expanded row shows Approve / Deny / Answer / Skip. Approve and Deny are not adjacent-equal-size on mobile (separation or confirm-on-swipe, resolved in R3) to prevent mis-taps.

Flow: tap row selects it and opens detail (S6); tap Approve on expanded row acts in place; success removes the row and auto-advances (S5); failure shows an inline error on the row, which stays actionable.

Errors / edges: auto-resolved-by-rule rows show "Auto-resolved by rule X, no action needed" with a "why?" link and disabled actions for the ~5 s window, as today. Orphaned/expired approval shows "Expired" and offers Skip only. Action in flight shows a pending state on the row and blocks double submit.

### S5 List container: selection, keyboard, focus

Structure: `role="list"` with one roving tab stop (row buttons), not a Tab stop per row and not a listbox (rows contain actions). Desktop keys (active only when no input/terminal has focus; documented in S10): `j`/`k` or arrows move, `Enter` opens, `a`/`d` approve/deny on the focused approval row (final map set in R4), `s` skip, `]`/`[` retained, Shift+arrows step inside detail (existing).

Flow: move selection with j/k -> detail follows (preview) or opens on Enter (decided in R3) -> act -> item leaves -> focus moves to the next row, never `body`; polite live region announces "Approved, 6 remaining".

Errors / edges: focused item vanishes (resolved elsewhere): focus to next row, toast "Resolved elsewhere" with Undo/recent link. Next/prev never lands on a removed item (validated against live list). Rapid j/k: the `N of M` live region is debounced. Back button: step navigation uses history `replace` if R3 picks it, so Back leaves the page instead of walking the queue. Tens of items: virtualization or windowing decision recorded in R4; scroll position preserved on return from detail.

### S6 Detail view (ask panel + terminal)

Candidates D1 ask/summary-first with "Open terminal"; D2 terminal-first with snapshot-first paint; D3 split (desktop) ask panel + terminal. Common requirements regardless of pick:
```
+------------------------------------------+
| < prev   Title    3 of 7   next >    [x] |  <- single header band, not two
| reason · severity · age · repo/branch    |
| ASK PANEL: command / question+options /  |
|   last message / PR state                |
|   [ Approve ] [ Deny ] [ Skip ]          |
| [ Open terminal ]  (D1)   | terminal (D2/D3)|
+------------------------------------------+
```
Flow:
1. Select item: ask panel paints immediately from row data (no network wait).
2. Terminal state is shown inline: idle (D1: "Open terminal"), Connecting (skeleton or last snapshot), Ready.
3. Operator acts from the panel, or opens the terminal to steer; closing returns focus to the originating row (deep link with no opener: focus the list heading).
4. Close (`x`, Escape, backdrop on desktop) returns to the list at the same scroll position.

Errors / edges: terminal failed/timeout shows "Terminal unavailable" with Retry and the ask panel still actionable (P2); prefetch evicted or cap reached silently falls back to cold path with skeleton; session ended while open shows "Session ended" with Skip/Close; deep link before sessions load uses the stub session and shows the ask panel in a loading state, then upgrades in place; focus trap with Escape always works, including when the terminal has focus (Escape closes only after the first Escape is not consumed by the terminal; behavior documented in R4).

### S7 Mobile step navigation and action tray

```
+------------------------------------------+
| (detail content)                         |
|------------------------------------------|
| [<]  [ Approve ]  [ Deny ]  [ Skip ]  [>]|  <- bottom third, above BottomNav
+------------------------------------------+
```
Primary action sits in the bottom third above BottomNav (thumb reach, hypothesis H4). Prev/next are >= 44 px buttons; optional horizontal swipe between items is an accelerator only (P6) and shows a brief "Skipped, Undo" snackbar when it acts.

Flow: tap action -> row/detail shows pending -> success advances to next item with a snackbar (Undo for 5-8 s) -> failure keeps the item and shows inline error with Retry.

Errors / edges: virtual keyboard open (answering a question) keeps the Send button visible via `visualViewport`; safe-area inset respected; landscape phone collapses the tray to a single row; 320 px reflow without horizontal scroll.

### S8 Edge and degraded states (each needs a desktop and mobile frame in R3)

| State | What the user sees | Exit path |
|---|---|---|
| Loading | Skeleton rows at real row height (no layout shift) | Resolves to list or error |
| Empty, all clear | "All clear. 4 agents working. Checked 12 s ago" | "Show working" chip; no dead end |
| Empty, never had items | "No sessions need attention" | Link to sessions list |
| Hidden by filter | "3 items hidden by filters" | "Clear filters" |
| Stale | Strip slot: "Showing data from 2m ago" | Retry; approve/deny stay enabled only if staleness < threshold set in R3, otherwise disabled with reason |
| Offline | Strip slot: "Offline" ; approve/deny disabled with tooltip/label "Needs connection" | Auto-retry plus Retry button |
| First-load failure | Panel error with message and Retry | Retry; link to sessions list |
| New items | Strip slot: "3 new, tap to show" | Tap accepts; ignore is fine |
| Item vanished (selected) | Toast "Resolved elsewhere" and auto-advance | Undo / recent list; Dismiss |
| Action on vanished item | Inline "Already handled" (no error styling) | Row removed, advance |
| Action failure/timeout | Inline error on row, row remains actionable | Retry; Skip |
| Terminal connecting / failed | Ask panel usable; "Connecting..." then Retry | Retry; continue from ask panel |
| Prefetch cap/eviction | No visible change except cold skeleton | none needed |

### S9 Skip, Skip all, undo

Skip removes the item from the queue; it now has Undo for 5-8 s (snackbar on mobile, toast on desktop; keyboard `z` or `Ctrl+Z` while the toast is up). Skip all (N) requires a confirm sheet that states the count and that informational items only are affected by default; Undo restores all of them.

Errors / edges: undo after the item changed state (resolved elsewhere) says "Can't undo: already resolved" and dismisses; failure of the bulk call reports how many succeeded and offers Retry for the rest.

### S10 Shortcut help

Desktop `?` opens a help overlay listing the final R4 key map (the current help text lists Enter approve and `]`/`[`; verify against code in the plan's spike before publishing). Mobile has no keyboard, so help is not required there; the overflow menu hides the entry. Escape closes help first, then detail. Focus returns to the trigger.

## 3. Non-interactive surfaces (condensed)

N1 Select-to-ready beacon: encoded as the stage enum, not labels. One beacon per selection with `stage` = `select_ready_warm` (`warm_hit`), `select_ready_snapshot` (`snapshot_then_live`) or `select_ready_cold`, plus the four split stages `select_to_mount`, `mount_to_connect`, `connect_to_first_data`, `first_data_to_paint` for cold selections (plan Story 1.1s). `origin`, `renderer`, `ws_pool`, `viewport` and `layout` (dense/legacy) are NOT beacon fields: they appear in the browser console debug line and the committed harness output only. Criteria: emitted once per selection; click-anchored (not mount-anchored); warm class carried by the stage name; no payload contains a session id or session content; a lazy-tab selection emits nothing until the terminal is opened.

N2 Flags (three, rationale in plan Pattern Decisions; prefetch is inert unless snapshot-first is on): `review_queue_dense_layout`, `review_queue_prefetch`, `review_queue_snapshot_first`, all default off, live-settable. Criteria: off path matches legacy exactly; each flip applies on next page load; Settings text names what each flag changes.

## 4. Hypotheses for rounds R1-R4

Each round should state which it tests and record confirm/refute in `decision.md`. Stop rule: R4 review covers previously raised items only.

| ID | Hypothesis | Round | How tested in a mockup | Refuted if |
|---|---|---|---|---|
| H1 | A single 48-56 px strip plus lane chips brings top chrome to <= 25% of 844 and leaves the first row plus its action above the fold. | R1 | Render V1/V2 at 390x844 with the 20-item sample; measure. | Chrome > 211 px or first action below the fold. |
| H2 | A fixed-height two-line row (glyph, title, clamped ask, age, severity) shows >= 5 rows on 390x844, each >= 44 px as one target, and lets the operator pick the right action without opening detail. | R2 | Row variants for all six reason types; 5-second "what does this need?" read-through by the owner. | Fewer than 5 rows, or owner cannot name the ask for >= 2 reason types. |
| H3 | Ask/summary-first detail (D1) is preferred over terminal-first when the ask is shown fully and Open terminal is one tap away. | R3 | D1/D2/D3 on an approval, a question and an idle item. | Owner picks D2 or D3 because the ask text is insufficient (then AskSnippet data work is higher priority). |
| H4 | Approve/Deny in the bottom third above BottomNav, with prev/next beside them, supports one-handed triage without mis-taps. | R3 | Mobile mock at 390x844; thumb-reach overlay; Approve/Deny separation variants. | Owner reports reach or mis-tap risk; use sheet/confirm variant. |
| H5 | Swipe as accelerator (with button equivalents and undo) is welcome and not accident-prone. | R3 | Swipe mock behaviour with snackbar. | Owner finds it accident-prone; drop swipe. |
| H6 | Folding the three inline cards into lanes in one sequence removes the off-page navigation without losing any item type. | R1/R2 | All three item types in the sample queue appear under lanes and act or deep-link explicitly. | An item type cannot be acted on in place and the label is confusing. |
| H7 | Desktop master-detail (V3) beats the modal for stepping because the list stays visible. | R1 | V3 vs V1 desktop, j/k loop. | Owner prefers modal or the split costs too much width at 900-1100 px. |
| H8 | One status slot in the strip (offline > stale > new) is enough; stacked banners are unnecessary. | R3 | Edge-state frames. | Two simultaneous conditions cause confusion. |
| H9 | Time-in-queue (`detectedAt`) is a better age signal than Last Activity. | R2 | Row variants show it; owner confirms. | Owner needs both. |

## 5. UX acceptance criteria

Numbered, each testable by a human on a manual instance (not `:8543`) at 390x844 and a desktop width of 1280 unless noted.

Efficiency and layout
- UX-1. With flag on and 20 sample items, top chrome (strip + lane chips + any status slot) measures <= 25% of 844 px (<= 211 px) on mobile, and the first row and its primary action are visible without scrolling.
- UX-2. At least 5 rows are visible on 390x844 without scrolling; each row is >= 44 px tall and is a single tap target.
- UX-3. Starting from the list, an operator can approve a pending approval in <= 2 taps on mobile (select row, Approve) and <= 1 keystroke after focusing the row on desktop.
- UX-4. Answering a question with options takes <= 3 taps (select row, choose option, Send) with the ask visible without opening the terminal.
- UX-5. Stepping to the next item (j / next button / auto-advance) shows the ask panel immediately (no empty frame) and the terminal reaches ready with warm p50 < 300 ms, p95 < 1 s, per the requirements, measured via the N1 metric.
- UX-6. Owner-action and plan-review items appear in the same ordered sequence as queue items and are included in j/k and auto-advance; if they cannot be acted on in place, the button is labelled "Open in backlog".
- UX-7. Top-of-list state tells the operator "anything blocking?" in under 3 seconds: count and oldest age are visible in the strip without opening anything.

Row content
- UX-8. Every row shows reason, a one-line ask (or the placeholder "needs AskSnippet" in mockups, and a context fallback in code), time in queue and severity as text plus icon.
- UX-9. An item with empty `risk_level` shows "Severity not recorded" (never Low). On dense rows (phone) the visible form may be the short token "? No severity"; the accessible name and the detail view carry the full text "Severity not recorded" (R3 round 3: the omit-when-absent variant was rejected because it made the second line vary).
- UX-10. Full path, program, branch and tags are not on the row but are reachable in the detail view in one tap.

Controls and gestures
- UX-11. Every swipe action has a visible tap equivalent that does the same thing, and swipe is never the only path (WCAG 2.5.1).
- UX-12. Approve and Deny cannot be triggered by a single accidental tap on adjacent controls: they are separated by spacing or confirmed, per the R3 decision. A double tap or held key must not act on the next item before it is read: key repeat is ignored for approve, deny and skip, and write actions are ignored for 0.4 s after any advance (R1 round 5).
- UX-13. Skip and Skip all have Undo for at least 5 seconds; Skip all shows a confirm with the item count first. Approve, Deny and Answer are written to the agent at once and are not undoable: their toast says "sent" and has no Undo (R1 round 4 decision, so the toast never promises a reversal the system cannot do; a Critical approval needs Cancel/Confirm first).
- UX-14. Filters live in one sheet/popover reached from one button; the active-filter count is visible on the button; Clear all is one tap.

Error states and exits ("no dead ends")
- UX-15. Offline: the strip says "Offline", approve/deny (and every other queue write, including Skip) are disabled with the reason "Needs connection" shown next to the buttons, and Retry is offered; the list remains browsable and Prev/Next work (R1 round 4: Skip is a queue write, so offline never silently queues it).
- UX-16. Stale data: the strip shows age of the data ("Showing data from Nm ago") and a Retry action.
- UX-17. Item resolved elsewhere while selected: toast "Resolved elsewhere", auto-advance to the next item, focus on the next row, and an Undo or recent-list exit.
- UX-18. Action on an already-handled item shows "Already handled" and removes the row; no raw error text.
- UX-19. Action failure shows an inline message on the row with Retry, and the row remains actionable.
- UX-20. Terminal connecting or failed: the ask panel and actions stay usable; the terminal region shows "Connecting..." then, on failure, "Terminal unavailable" with Retry.
- UX-21. Empty queue shows "All clear" with working-agent count and last-checked time and an exit to the Working list; never a blank panel. An emptied lane while other lanes still need the operator says so ("No plan items. 12 need you in other lanes.") and offers Show all (R1 round 5).
- UX-22. First-load failure shows an error with Retry and a link to the session list.
- UX-23. Every banner, toast, sheet and modal has a close or exit action reachable by keyboard and touch.

Navigation, focus and history
- UX-24. After an item leaves the queue, focus moves to the next row (never `body`), and a polite live region announces the change.
- UX-25. Closing the detail returns focus to the originating row and preserves list scroll position.
- UX-26. If R3 chooses `replace` for step navigation, a single Back from any queue item leaves the review queue page rather than walking previous items.
- UX-27. New items never reorder the list under the cursor; they appear only after the operator accepts the "N new" slot.
- UX-28. Keyboard shortcuts are inactive while an input or the terminal has focus, and the shortcut help lists the final map.

Accessibility
- UX-29. The whole flow is keyboard-operable on desktop: strip controls, chips, sheet, list (roving tab stop, one Tab stop for the list), detail actions, and dismissal.
- UX-30. The list exposes `role="list"` with accessible names on rows ("Approval needed, high severity, 14 minutes, <title>"); icon-only buttons have labels; no nested interactive controls inside a role=button.
- UX-31. Text contrast >= 4.5:1 and non-text (glyphs, chip borders, focus ring) >= 3:1 in both themes; severity and reason are conveyed by text/icon as well as colour.
- UX-32. Content reflows at 320 CSS px with no horizontal scroll (the chip row scrolls by design and signals it) and at 200% text size.
- UX-33. With `prefers-reduced-motion`, fade-in, swipe animation and skeleton shimmer are replaced by instant or opacity-only transitions.
- UX-34. The `N of M` and count regions announce at most once per settled selection (debounced during rapid j/k).
- UX-35. axe on the final static mockup (R4) reports zero WCAG AA violations.

Mobile and rollout
- UX-36. With the on-screen keyboard open (answering a question), the Send button and ask text stay visible (`visualViewport`), and the layout respects safe-area insets.
- UX-37. A manual check on a real phone at the end (device run) confirms UX-1, UX-2, UX-11 and UX-36.
- UX-38. With all three flags off, the page matches current behaviour and the existing review-queue tests pass unchanged; turning a flag off requires no rebuild.
- UX-39. Compacting for queue mode does not change the global Header on other routes (no regression at >= 900 px).

Total: 39 UX acceptance criteria.

## 6. Exit-path and error-state audit

| Flow | Exit path | Error states covered |
|---|---|---|
| S1 Strip / menu | Escape, outside tap, selection; focus returns | stale, offline, refresh failure |
| S2 Lane chips | tap active chip returns to All; Show all in empty lane | empty lane |
| S3 Filter sheet | Done, Escape, Clear all | hidden-by-filter, no matches |
| S4 Row action | advance, Retry, Skip | action failure, expired, already handled, auto-resolved |
| S5 List / keyboard | Escape, Back (replace), focus to next row | vanished item, rapid stepping |
| S6 Detail | close, Escape, Retry terminal | terminal failed, session ended, deep-link stub |
| S7 Mobile tray | Undo, next/prev | failure with Retry, keyboard open |
| S8 Edge states | each row of the table has one | all listed |
| S9 Skip / Skip all | Undo, confirm cancel | undo-after-change, partial bulk failure |
| S10 Help | Escape, focus returns | n/a |

Every flow has an exit path and error/edge handling. Gaps remaining are decisions, not omissions: the stale-data threshold at which approve is disabled, `DefaultTab`, Approve/Deny separation, virtualization, and the final key map, all assigned to R3/R4 in the plan.


## Count rules

One rule, implemented once in `web-app/src/components/sessions/queue/queueCounting.ts` (`needsDecision`, `needsDecisionCount`, `orderNeedsFirst`, `attentionSummary`): an item needs you when its priority is not Low; Low items are informational.

- Strip "N need you", the nav badge (header, bottom nav, drawer), the badge's aria-label and title, and the screen-reader live region all show that same N. Informational items appear only as "M info" / "M informational".
- Stepping (Prev/Next, `[` and `]`, "Item N of M") walks needs-decision items first, then informational ones, each group in list order. Auto-advance after a decision picks the next needs-decision item and falls back to an informational one only when nothing else needs you. "Item N of M" counts the whole stepping sequence, so M can exceed N when informational items exist.
- The Working lane lists active sessions that are not in the queue at all (a queue item names its session by title, so both id and title are matched).
- With nothing to decide the informational section opens by default and the empty state is one line, so the list never leaves a blank void under a collapsed header.
- "Moved N notifications to the tray" is the notification toast deck's Move-all action, not a queue action; Undo restores exactly that batch of toasts and no queue item changes.
