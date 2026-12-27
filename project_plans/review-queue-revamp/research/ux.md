# UX research: review-queue-revamp

Confidence labels: VERIFIED = opened source / read CSS; INFERRED = reasoned from CSS, not rendered; GENERAL = industry knowledge not re-verified this session. Paths are relative to `web-app/src/`.

## 1. Current page: what sits above the first queue row at ~390x844

Layout facts (VERIFIED):
- `components/layout/Header.css.ts:26-28`: the top Header is `display:none` below 900px ("BottomNav takes over"). So on a 390px phone there is NO top header; the "header" cost the requirements attribute to chrome is mostly the page's own panel header plus the bottom nav.
- `app/review-queue/page.css.ts:4-10`: `.page` height = `var(--viewport-height,100dvh) - var(--header-height)`. `--header-height` is 3.5rem (56px) under 1024px (`app/globals.css:176-180`). On phones this subtracts a header that is not rendered, so the page is ~56px shorter than the space available (INFERRED; confirm whether `--header-height` is zeroed elsewhere on mobile).
- BottomNav: fixed, `minHeight:64px` items plus `max(safe-area, 8px)` padding (`BottomNav.css.ts:5-36`); `--bottom-nav-height: 72px` (`globals.css:88`). Takes ~72-80px at the bottom, so usable height is about 844 - 72 = ~770px before safe-area.

Elements above the first row, top to bottom (px are rough, INFERRED from CSS, not rendered):

| # | Element | Source | Approx px |
|---|---|---|---|
| 1 | `.main` padding (1rem at <=768px) | `page.css.ts:25-29` | 16 |
| 2 | Optional "Pending Questions" card: padding 12x2, title ~24, list margin 8, rows ~32 each (list max 9rem=144) + 16 gap | `page.css.ts:196-251`, `page.tsx:311-331` | 0 or ~70-210 |
| 3 | Optional "Plan Reviews" card (same shape) | `page.tsx:333-353` | 0 or ~70-210 |
| 4 | Optional "Currently Working" card (same shape) | `page.tsx:355-377` | 0 or ~70-210 |
| 5 | Panel title row: `h2` 24px + count 20px, Auto-advance checkbox label, refresh button (font 20px, padding 8x12), `marginBottom` 12 | `ReviewQueuePanel.tsx:1400-1430`, `.css.ts:23-50` | ~44 + 12 |
| 6 | Stats row ("N items", "waiting/working/stuck") | `tsx:1432-1445` | ~22 |
| 7 | Conditional banners: staleness, "Oldest item: ..." (>5 min, very likely always shown for a real backlog), "N new items" | `tsx:1452-1477` | 0-3 x ~30 |
| 8 | `.header` `marginBottom: 20px` | `.css.ts:19-21` | 20 |
| 9 | Filter toggle row: filter button (6x12 padding) + optional Clear + "Skip all (N)" Button md; `marginBottom` 12; flex-wrap so may take 2 lines on 390px | `tsx:1480-1513`, `.css.ts:515-530` | ~40-80 |
| 10 | Flex `gap:1rem` between each main child | `page.css.ts:22` | 16 x 2-3 |
| 11 | Expanded filters (only when open): search, priority/reason/severity/program/category/tag/PR chips, `paddingBottom:20` | `tsx:1515-1700` | 0 or 200-400+ |

Estimate: minimum (no inline cards, no banners, filters closed) is ~190px of top chrome, i.e. ~22% of 844 before the first row, plus 72-80px bottom nav (~9%), so ~31% of the viewport is non-content even in the best case. With one inline card and the "Oldest item" callout it is ~300px (~35%) top, ~44% total. With all three cards open ~500px+, i.e. the first row is below the fold. The requirement's "chrome <= ~25%" target therefore needs the title/stats/filters/callout merged into a single ~48-56px sticky strip and the inline cards collapsed into one summary chip row.

Row cost (INFERRED): a queue row is `padding:16px` (`.css.ts:177-181`) containing header (title 16px), body context, optional `sessionDetails` (border + pt 12), footer (age, diff stats) and separate Approve/Deny/Ack action buttons (`tsx:1225-1280`), so one card is likely 160-250px. At 390x844 only ~2 rows are visible even in the best case. Measure in a real browser at the mock phase (not done here).

Other a11y/UX observations from the code (VERIFIED):
- Rows are `div role="button" tabIndex=0` each (`tsx:1099-1101`), so every row is a Tab stop; no listbox/roving tabindex. Contains nested buttons inside a `role=button` (nested-interactive axe violation risk).
- Skeleton and staleness/live-region handling already exist (`page.css.ts:91-135`, `tsx:1396`, `1452`); reduced-motion is respected for the skeleton only.
- Help "?" FAB is hidden on mobile (`page.css.ts:161-165`), so the shortcut list is unreachable on touch (fine, keyboard-only).
- Detail opens as a full-screen modal with `initialTab="terminal"` (`page.tsx:402-417`), which is what makes each item cost a terminal load.

## 2. Comparable triage patterns

Sources: [Superhuman Split Inbox help](https://help.superhuman.com/article/441-splits), [Superhuman triage blog](https://blog.superhuman.com/email-triage/), [Superhuman engineering-team guide](https://blog.superhuman.com/how-engineering-teams-can-organize-their-inbox/). Vendor marketing; claims about speed are not independent evidence. A second search found no detailed Linear-inbox write-up beyond a [2021 changelog](https://linear.app/changelog/2021-12-02-workspace-templates), so Linear/GitHub/Slack/card-stack points below are GENERAL knowledge, not re-verified.

- Superhuman/Gmail splits: partition one stream into named lanes by "who/what" (VIP, team, notifications) and make each lane an addressable tab (Tab/Shift+Tab switch). Why it works: the decision rule (today / later / done) is applied per lane, and one-key actions (E done, H remind) keep hands on the keyboard. Density comes from a one-line row: sender, subject, snippet, age. Map: lanes = approval / question / stuck / plan review, instead of the current flat list plus three side cards.
- Linear inbox / GitHub notifications (GENERAL): row = actor + object + verb + age; unread dot; "done" removes; snooze brings it back. Preview pane shows the thing without leaving the list. Lesson: the row names the required action ("review requested", "changes requested"), not just the object.
- Slack unreads (GENERAL): count badge + "jump to oldest/next unread" and a single "mark all read" bulk; supports the existing auto-advance and Skip-all.
- Mobile card stack / swipe (Tinder-style, Mail swipe actions) (GENERAL): good for single-axis binary decisions; risky for approve/deny of agent permissions because swipe gestures are accident-prone and not discoverable. Recommend swipe as an accelerator only (never the sole path), with undo, and explicit buttons always present (WCAG 2.5.1 pointer gestures needs a single-pointer alternative).
- Master-detail on desktop; on phone, list to full-screen detail with prev/next at top (already `showNavigation`, `onNext/onPrevious`).
- Density without clutter: fixed row anatomy (state glyph + title + one-line reason/ask + age), progressive disclosure (tap to expand ask, terminal behind a tab), consistent color only for severity, filters collapsed into a single chip row/sheet, bulk actions hidden until selection.

## 3. Mental model of an operator babysitting agents

Decision = approve / answer / steer / skip. Minimum facts, in priority order (derived from the existing item fields in `ReviewQueuePanel.tsx` item render, INFERRED as the predictors; validate with owner):
1. Why it is here: reason/state (permission request, question, idle-waiting, stuck, error) and severity.
2. The ask in text: the exact command/tool for approvals (what it would run, working dir), the question text and options for AskUserQuestion, the last agent message for idle.
3. Age/how long blocked, and whether the agent is still working (so waiting is safe).
4. Which session/repo/branch/program (identity) and its goal/task, so context is recoverable (backlog item title, PR link).
5. Risk cues: rule match ("Create rule"), diff size, diverged branch.
6. Result of action: what happens next (agent resumes) and undo.
Terminal is the fallback for "steer" and unclear cases, so default detail tab should be an ask/summary panel with a one-tap "Open terminal"; this directly addresses the load-latency problem (requirements open question 4).
Mental model: a pull queue of blocked workers, where the operator's goal is to keep N agents unblocked, so oldest-blocked and cheapest-to-clear items first; "all clear, nothing to do" is the success state.

## 4. Accessibility

Sources: [WCAG 2.2 SC 2.5.8 Understanding](https://www.w3.org/WAI/WCAG22/Understanding/target-size-minimum.html) (AA minimum 24x24 CSS px or spacing exception; 44x44 is AAA 2.5.5, which is the owner's mobile target anyway). ARIA APG listbox claims below are GENERAL (search returned nothing; verify against the APG listbox pattern before implementing).
- Queue as a single tab stop: either `role="listbox"` with `role="option"` rows (single-select, roving tabindex or `aria-activedescendant`), or a `<ul>`/list of `<li>` containing one primary link/button. A listbox cannot contain nested interactive controls (inline Approve/Deny), so prefer `role="list"` + roving tabindex on row buttons (or grid) when rows hold actions. Existing j/k, `]`/`[` keys should map to arrow keys / j,k with `aria-keyshortcuts`.
- Keep focus management on removal: when the focused item vanishes (approved/expired), move focus to the next row, never to `body`; announce via the existing polite live region (`tsx:1396`).
- Touch targets: 44x44 for row actions on mobile; existing controls are smaller (filter chips 6x12 padding at 13px font is ~30px tall, `.css.ts:98-104`; refresh ~40px). Dense rows must keep the whole row as one >=44px target and put secondary actions in a sheet or in expanded state.
- Reduced motion: wrap row fade-in (`queueFadeIn`), swipe animation and prefetch skeleton shimmer in `prefers-reduced-motion`; currently only the skeleton does.
- Contrast and non-color: severity must not be color-only (text/icon); WCAG 1.4.11 3:1 for state glyphs.
- Reflow/zoom: 320 CSS px reflow (1.4.10), no horizontal scroll; text resize 200%.
- Live updates: use `aria-live=polite` for count changes; avoid reordering rows under the pointer (jump problem; the "N new items, click to refresh" banner is the right pattern, keep it).
- Modal detail: existing `role=dialog aria-modal`; ensure focus returns to the originating row on close.

## 5. Error and edge states

Current coverage (VERIFIED where cited): loading skeleton (`page.tsx:471-484`), staleness with Retry (`tsx:1452`), new-items banner, "calm empty", hidden-by-filter state, refresh error takeover only when never loaded. Gaps to design explicitly in mockups:
- Empty: positive "All clear" with count of working agents and last-checked time; not a blank panel.
- Loading: skeleton rows with the real row height (current skeleton card is 120px, not matching row height, causing layout shift).
- Stale/offline: persistent slim banner "Offline, showing data from 2m ago"; disable approve/deny when offline (or queue with explicit pending state), since acting on stale approvals is dangerous.
- Item vanished: selected item resolved elsewhere (another device, timeout, auto-approve): show non-blocking toast "Resolved elsewhere", auto-advance (existing `handleAutoAdvance`), and keep an Undo/recent list; action in-flight on a vanished item should return a clear "already handled" message.
- Action failure/timeouts: inline error on the row, row remains actionable.
- Terminal not ready/failed: show the ask panel with "Connecting..." state and retry, so triage never blocks on terminal.
- Prefetch cap reached/evicted: silent fallback to cold path with skeleton.

## 6. Jobs-to-be-done

- Functional: "When agents stall waiting on me, let me clear as many as possible fast with enough context to decide safely, so my agents keep working." Sub-jobs: approve/deny a permission, answer a question, steer a stuck agent, skip/defer, bulk-skip informational.
- Emotional: confidence that nothing is silently blocked or auto-approved wrongly (trust); relief of "inbox zero" for agents; low anxiety when away from desk (phone glance: "anything blocking?").
- Social: owner is also the sole reviewer, so social is mainly accountability to self/team: decisions are visible in PR/backlog comments, delegating (answer on behalf, link PR), and not being the bottleneck for teammates' shared repos. Phone use (commute, away) implies short sessions of 10-60 seconds, one-handed (thumb reach: primary actions in bottom third, above BottomNav).

## Implications for mockup rounds

1. Replace title row + stats + banners + filter row with one sticky ~48-56px strip (count, oldest age, filter chip, overflow menu); fold the three inline cards into chips/lanes.
2. Fix mobile height calc (`--header-height` subtracted though Header hidden <900px) so the list gets the extra ~56px (verify first).
3. Row: state glyph + title + one-line ask + age; actions only for the focused/expanded row; whole row >=44px.
4. Default detail tab = ask/summary; terminal on demand or warm-prefetched.
5. Verify measurements by rendering at 390x844 on a manual instance (:62871) before the first review round; the pixel table above is CSS-derived only.
