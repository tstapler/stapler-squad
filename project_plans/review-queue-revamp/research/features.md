# Research: FEATURES (review-queue-revamp)

Paths relative to `web-app/src/` unless noted. Confidence: VERIFIED = line opened this session; INFERRED = not opened. Line numbers are from the worktree at 88ac0fd53.

## 1. Current behavior: page (`app/review-queue/page.tsx`, 493 lines)

Page chrome, top to bottom (`page.tsx:308-389`):
1. Optional `Pending Questions` section: owner-action guidance requests (`request_owner_action`), polled every 10 s, filtered to `scope === "backlog-item" && itemId` (:84-88, :311-331). A row shows the question text plus "Waiting for your decision". Click goes to `/backlog?item=<id>`, so it leaves the page.
2. Optional `Plan Reviews` section: backlog items with status `ready`/`queued` where `getAvailableActions(item).actions.has("approve_plan")` (:28, :77-81, :333-353). A row shows the title plus "Plan awaiting approval". Click goes to `/backlog?item=<id>`.
3. Optional `Currently Working` section: sessions ACTIVE or CREATING that are not in the queue (:107-119, :355-377). A row shows the title plus "In progress/Queued — nothing to do yet". Click opens the detail modal.
4. `<ReviewQueuePanel>` (:379-388), which has its own header (see section 2).
5. Floating `?` help button (:459-466).

Three stacked inline sections plus the panel header sit above the first queue row, and none of them is collapsible. This is the vertical-space cost the requirements describe. The global `Header.tsx` is also above all of it (`--header-height`, `page.css.ts:7`, :44, :58). Not measured; Phase 2 should measure it at 390x844.

Detail view is a modal overlay, not a split pane (`page.tsx:392-420`, `page.css.ts:33-90`):
- `position: fixed` overlay. Desktop `modalContent` is `calc(100dvh - header - 4rem)`. At <=mobile it goes edge-to-edge, `calc(var(--viewport-height,100dvh) - header)` (`page.css.ts:55-90`).
- It renders `<SessionDetail key={selectedSession.id} initialTab="terminal">` (:402-417). The `key` remounts the whole detail on every item change, so the terminal, its WS and its tabs are torn down and rebuilt per item. This is a prime suspect for the latency requirement (INFERRED until profiled).
- `selectedTab` state (:50) is set to `"terminal"` on every open (:153, :166), and `initialTab="terminal"` is hard-coded. Next/prev (:182, :194) do not reset the tab, but the remount does.
- Selection lives in the URL, `?session=<id>`. Click, next, prev and auto-advance each call `router.push` (:171, :183, :195, :253, :262), so every step adds a history entry. Close pushes `/review-queue`. Back-button behavior is therefore noisy.
- Deep link (:145-155): `?session=` opens the modal from `sessions` or, as fallback, from a `sessionFromReviewItem` stub (:32-43). The stub has only id, title, path, workingDir, branch, status, program and tags.

Keyboard on the page (`page.tsx:132-141`, help overlay :442-453):
- `?` toggles help. `Escape` closes help, then the modal.
- Help text advertises `Enter` = approve and `Shift+Enter` = deny ("when 1 approval visible"), `]`/`[` = next/prev queue item, `Shift+→/←` = next/prev in the modal.
- GAP: I did not find where `Enter`/`Shift+Enter` approve is implemented in the files read. The page only handles `?` and `Escape`. The help text may be stale or the handler lives elsewhere (UNVERIFIED).
- `]`/`[` are implemented in `lib/hooks/useReviewQueueNavigation.ts` (circular, skipped while typing in input/textarea). Called from the panel (`ReviewQueuePanel.tsx:800`), it only moves the panel's highlighted `currentIndex`, not the modal selection (`ReviewQueuePanel.tsx:1082, 1091-1102`). Modal stepping is a separate path: `useReviewNavKeys` (Shift+arrows, called at `SessionDetailView.tsx:688-696`).
- There are no `j`/`k` keys, so any j/k advance in the requirements is new.
- The terminal swallows most keys when focused, which is why modal stepping uses Shift+arrows.

Auto-advance (`page.tsx:54-61, 222-299`):
- Preference stored in `localStorage["review-queue-auto-advance"]`, default on, toggled by a checkbox in the panel header.
- `handleAutoAdvance(resolvedId, force)` waits 300 ms (`setTimeout`), removes the resolved id from the list, then picks the next item circularly. If the current one is gone it takes the same index position. An empty queue closes the modal.
- An explicit dismiss (`handleDismissFromQueue`, :277-282) always advances. Approval resolution and external removal respect the preference.
- The "deleted externally" effect (:292-299) uses `allQueueItems` (the unfiltered store) as the existence oracle. This is the review-queue-jump-fix result: an item filtered out by an ACTIVE/PROCESSING transition must not advance the selection. It deliberately has an eslint-disable on its deps and keys on `reviewQueueItems`.

Detail header (`SessionDetailView.tsx:810-920`): title, status badge (`getStatusLabel` :357), backlog-origin badge, fullscreen toggle (terminal/diff/vcs tabs only), back-in-history `↩`, prev `←` (with neighbor name label), `N of M` (`aria-live`, :862-866), next `→`, dismiss `⏭` ("Clear from queue and advance", :883-891), `⎇ Switch` workspace, `⋯` actions, `✕` close.
- Tab strip (`:639-648`): Terminal, Diff, VCS, Files, Logs, Info, Browser (disabled if no Chrome), Artifacts, Summary (disabled until the session ends), plus `shell:<id>` tabs.
- Under the detail header there is a second row of tabs, so there are two header bands before the terminal. On mobile the nav labels (`navSessionLabel`) and the ActionBar scroll.

## 2. Current behavior: `ReviewQueuePanel.tsx` (1961 lines)

Panel header (`ReviewQueuePanel.tsx:1399-1478`):
- Title `Review Queue` plus count badge (`review-queue-badge`), the `Auto-advance` checkbox with a transient "Saved" label, and the refresh `↻/⟳` button.
- `queue-statistics` row (when totalItems>0): summary count (by reason, :1030-1042) plus "N waiting · M working · K stuck" (:1437-1443).
- Staleness banner when a poll fails after a good load: "Last updated Xm ago · Retry" (:1452-1459, :1384). A first-load failure takes over the whole panel with the error and Retry (:1373-1380).
- "Oldest item: <duration>" callout when over 5 min (:1462-1466).
- New-items banner: "N new items added, click to refresh" (:1469-1477). The list is frozen to a snapshot (`reviewingIdsSnapshot`, :442-459, :657-663) so rows don't reshuffle under the cursor. New arrivals wait for a refresh and removed ones are pruned.
- Filter toggle row: `Filter (n) ▲▼`, `✕ Clear`, `⏭ Skip all (N)` (:1480-1513). The filter body is collapsed by default (:1515+): search, priority, reason, severity, program, category, tag, PR yes/no, diverged-only, sort (severity | priority | age | diffSize | name, default severity), direction, and grouping (8 strategies; `REVIEW_GROUPING_STRATEGIES` :161). Each filter has include and exclude variants. URL keys are in `FILTER_URL_KEYS` (:139).

Tiering (`:689-719`): "Needs a decision" = priority != LOW, always expanded. "Informational" = priority LOW, collapsed by default via `CollapsibleSection`. Tiers are split by Priority only, not by reason.

Per-row information inventory (`renderQueueItem`, :1069-1334). Row = clickable `role=button` card plus an actions strip:
| Element | Source | Cond. |
|---|---|---|
| Session name (h3) | `sessionName` | always |
| Compact priority/reason badge | `ReviewQueueBadge compact` (emoji + abbr URG/HIGH/MED/LOW) | always |
| Full priority/reason badge (repeated in body) | `ReviewQueueBadge` | always. Duplicates the compact one |
| Auto-resolved banner "Auto-resolved by rule X, no action needed" + why? link | `autoResolvedRules` | rule reconciled (~5 s window; row dimmed, actions disabled) |
| Context paragraph | `item.context` | no pending approval |
| `Pattern: <name>` | `patternName` | if set |
| SeverityBadge (CRIT/HIGH/MED/LOW/N/A) | `metadata.risk_level` | pending approval |
| Escalation reason text with category emoji, or "Reason not recorded..." | `metadata.escalation_reason[_category]` | pending approval |
| Command/file preview `<pre>` | `tool_input_command` or `tool_input_file` | approval |
| Directory | `metadata.cwd` | approval |
| Expired badge | `metadata.orphaned` | approval |
| Program | `program` | always |
| Branch | `branch` | if set |
| Path (full, title tooltip) | `path` | always. Long and low-value |
| Tags chips | `tags` | if any |
| Last Activity "Xm ago" | `lastActivity` | always. Labelled "Last Activity", not "waiting since" (`detectedAt` exists, proto field 5, but is unused in the row) |
| Diff +N/-M | `diffStats` | if nonzero |
Actions strip (:1213-1331): `Approve`, `Deny` and `Create Rule` (only with `pending_approval_id`, rule only for eligible categories). `Skip` (acknowledge) for non-approval items. For `TASK_COMPLETE` items: `Diverged from main` badge, then `Create PR` (disabled with no commits ahead) or `View PR #N`. The 8 px flex gap is an inline style (:1213), not vanilla-extract.

Fields on `ReviewItem` not shown per row: `detectedAt`, `workingState`, `subStatus`, `category`, `status`, `githubPrUrl` (used indirectly), `workingDir` (proto `types.proto:956-1050`). `workingState` is used only for header counts, not per row. Stuck state and sub-status are invisible at row level.

Row weight: a non-approval row is title, 2 badges, context, pattern, 3-4 key/value lines, footer and actions. That is tall on a phone. The 20-item case probably scrolls many screens (not measured).

Empty/degraded states in the panel (:1756-1851):
- Loading ("Loading review queue...").
- Needs-decision items exist but are hidden by a filter, with "Clear filter".
- "No items match the current filter" with a count.
- `hadItems` -> "All done! 0 items remaining. Queue cleared."
- Never had items -> "No sessions need attention!".
- Tier empty but informational present -> "All caught up".
The page adds `completion` behavior: the modal closes when the queue empties (`page.tsx:237-242`).

Other notes:
- SeverityBadge (`components/sessions/SeverityBadge.tsx:1-64`) is `role="img"`, with abbr in compact mode. It treats unknown/empty as "Severity not recorded" and never falls back to Low (ADR-001). Any dense row design must keep that.
- `ReviewQueueBadge` is a separate priority/reason badge (`ReviewQueueBadge.tsx`). Two badge systems on one row (priority/reason and severity) confuse the hierarchy.
- Telemetry already exists: `review_queue_item_opened`, `review_queue_pr_link_opened`, `review_queue_filters_toggled`, `review_queue_refresh_retried` (panel).
- A11y: `aria-live` announcement region (:1396), focus management (`focusedSessionIdRef`), `useFocusTrap` on the modal (`page.tsx:129`), and focus-return to the opener (`sessionTriggerRef`, null for deep links).
- Tests that must keep passing: `app/review-queue/__tests__/{ReviewQueue.focus, ReviewQueue.ownerAction, ReviewQueueContent.auto-advance}.test.tsx`, `components/sessions/__tests__/{ReviewQueuePanel, SeverityBadge, SessionDetail.*}.test.tsx`, `lib/hooks/__tests__/useReviewQueue*.test.ts`, `lib/store/__tests__/reviewQueueSlice.test.ts`. E2E specs live under `tests/e2e/` (not enumerated here). `data-testid`s such as `review-item-<id>`, `current-item`, `approve-<id>`, `acknowledge-<id>` form the contract.

## 3. Latency-relevant facts found while reading (feeds the terminal research, not conclusions)
- Remount per item via `key={selectedSession.id}` (`page.tsx:403`) plus `initialTab="terminal"`. Both force a cold terminal each step.
- `SessionDetail` already prefetches VCS data on select (`SessionDetail.tsx:120-127`, `prefetchVcsStatus`). Precedent for a "warm on select" pattern, but it is VCS only, with a poll-mode cap.
- No terminal prefetch or warm pool was found in the page or detail files (grep for prefetch/warm in `SessionDetailView.tsx` found none). Terminal internals are in `lib/terminal/*` (ghostty adapter, render gate). The WS pool is `docs/reference/terminal-ws-pool.md` and latency telemetry is `docs/reference/terminal-latency-telemetry.md`.
- Item data in the row (context, escalation reason, command preview) already carries the "what is it asking" for approval items. For non-approval items (idle, input-required, task-complete, stale) there is no "last agent message" summary, which is why the user must open the terminal. A last-message or ask snippet needs a server/data check (backend is out of scope for logic changes, but exposing an existing field may be allowed; flag to the plan).

## 4. Similar features in the codebase
- `SessionCard.tsx` / `SessionRow.tsx` (components/sessions): the session list has card and compact row variants. `ReviewQueuePanel` already reuses `groupSessions()` via `reviewItemToSession` bridging (:271-285). A shared "compact row" primitive is a candidate (INFERRED: contents of SessionRow not opened).
- `SessionPeekModal` (project_plans/session-peek-mobile): a temporary full-coverage overlay with Escape/backdrop close, rendering full `SessionDetail` with a "Peek" badge. It is the same overlay pattern the queue uses. Mobile picker is a bottom sheet. Requirements at `project_plans/session-peek-mobile/requirements.md`.
- `mobile-gutter-ux` (requirements.md): touch-target sizing and making gutters actionable (tap badge to filter). Relevant principle: a row's left edge (badge/gutter) can be a tap-to-filter or swipe target. Scoped to log viewer and files, not the queue.
- `mobile-ux-improvements` (requirements.md): dvh/visualViewport/safe-area patterns and toolbar overflow. The queue modal already uses `--viewport-height` and `100dvh`. Reuse those tokens for any compact header.
- Backlog: `BoardCard.tsx`, `getAvailableActions`, `/backlog?item=` deep links. Plan Review and owner-action rows navigate away to the backlog page instead of resolving in place. This breaks the triage loop and is the biggest "unstated need" gap.
- Approval surfaces: global `ApprovalDrawer` in Header (`SessionDetailView.tsx:1047` comment), and `ApprovalCard.tsx`. The queue row duplicates approve/deny there, so there are three approve surfaces (row, drawer, modal Enter key).
- Prior review-queue plans in `project_plans/`: `review-queue-severity` (severity badge, design/ux.md surfaces 1-9, tiers), `review-queue-jump-fix` (auto-advance race), `review-queue-event-driven`, `review-queue-input-required-fix`, `review-queue-state-detection`, `review-queue-onboarding-modal`, `review-queue-e2e-onboarding`, `fix-review-queue-empty`, `fix-mobile-bell-dead-spot`. Only severity and jump-fix were read, and only their requirements; the others are unread (UNVERIFIED).

## 5. Industry patterns (from general knowledge, not fetched this session; INFERRED)
- Email triage / Superhuman: split inbox with one-line rows (sender, subject, snippet, age), j/k to move, a single key to act (e = done, h = snooze), auto-advance after the action, "inbox zero" empty state, undo toast. Key lesson: rows are one or two lines, the preview pane is secondary, and every action is one keystroke with undo.
- GitHub notifications / PR queue: grouped by repo, each row has a reason label ("review requested", "mention", "ci failed"), a title, a state icon, a relative time and an unread dot. Bulk mark-done. Filters are saved views, not a dropdown. Reason-as-first-class label is the closest analog to `AttentionReason`.
- Linear inbox: j/k, `Enter` opens, `e` archives, `s` snoozes, with snooze and "mark unread" for deferral. Linear/Superhuman both have an explicit snooze or later affordance. The queue has only Skip (= acknowledge, removes from queue), and no "later".
- Mobile triage (Mail, Gmail, Linear mobile): swipe-left/right on rows for primary actions (archive/snooze), tap opens a full-screen detail with prev/next arrows at the top and swipe between items. Corresponds to the requirements' "swipe-through card stack".
- Takeaway for rows: reason + ask summary + age on the first two lines; metadata (path, program, branch, tags) belongs behind the detail or a long-press, not on every row.

## 6. Edge cases and unstated needs
Existing, handled: empty queue (3 variants), item vanishes while selected (auto-advance, 300 ms), filter-hidden items, background poll failure (stale banner), first-load failure, auto-resolved-by-rule fade, orphaned/expired approvals, no commits ahead (Create PR disabled), unrecorded severity, deep link before sessions load (stub session), focus return.

Not handled or unclear (to resolve in plan or design):
1. Item disappears mid-view of a non-selected neighbor. Next/prev use `reviewQueueItems`, so `prev` could land on an item that just got removed. No transition indicator.
2. Many items (tens): there is no virtualization (rows render all, `renderQueueItem` per item). The snapshot freeze means the "N new" banner needs a manual refresh, which is bad for a keyboard loop.
3. Stale items: `STALE` reason exists (:890, :1032) and age callout exists, but rows show "Last Activity" rather than time-in-queue.
4. Owner-action and plan-review items sit in separate top sections, are not in the `j/k`/auto-advance sequence, count in no header total, and navigate off-page. A single ordered queue with a type tag is the likely target.
5. Plan-review/owner-action `Enter`-style quick actions (approve plan inline) do not exist; `getAvailableActions` gives `approve_plan`, so an in-place approve may be feasible. Needs a design decision.
6. Back-button behavior: every step pushes history (see section 1), so Back walks the queue rather than leaving the page. Consider `replace` for next/prev.
7. Terminal focus trap vs. queue shortcuts: `]`/`[` and Enter-approve conflict with a focused terminal; Shift+arrows exists for this reason. A new j/k scheme needs the same guard and must be OFF while the terminal has focus.
8. Mobile has no keyboard, so next/prev and dismiss are small icon buttons in a scrolling ActionBar (`SessionDetailView.tsx:836-891`). Touch-target size was not measured. Swipe between items is absent.
9. Undo for Skip/acknowledge: none (Superhuman/Linear provide it). The `Skip all (N)` bulk action has no undo either.
10. A mismatch: the queue title/count (`totalItems`) vs. the sum of visible tiers vs. the nav badge (`ReviewQueueNavBadge.tsx`). Not verified that they agree.
11. Reduced-motion and aria-live: `N of M` has `aria-live="polite"`, which will announce on every step during rapid j/k. Consider debouncing.
12. Auto-advance default-on plus a 300 ms delay: the next terminal starts loading only after the delay. A prefetch of the likely-next item can start before the action.

## 7. Open questions carried forward
- Where do `Enter`/`Shift+Enter` approve and the `]`/`[` modal behavior actually bind (help text vs. code)? Run a grep for `useReviewNavKeys` definition and `pending_approval_id` key handlers before designing the shortcut map.
- Does `ReviewItem` have a cheap, already-available "last agent message" or ask snippet for non-approval reasons? Check `context` contents per `AttentionReason` in the Go detector (read-only).
- What is the real vertical budget on 390x844 (global header + page sections + panel header)? Measure in Phase 2.
