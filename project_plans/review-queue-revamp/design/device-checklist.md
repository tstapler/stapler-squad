# Device checklist (Story 5.3, Task 5.3a)

Status: written, NOT executed. Execution is owner-run on a real phone (Playwright and CDP cannot emulate URL-bar collapse, the soft keyboard or safe-area insets). Record pass/fail, device, OS and browser build, and a screenshot path per row.

## Setup

1. Build to `~/.stapler-squad/manual-builds/manual-1/stapler-squad` and start the manual instance on `62871`/`62872` with `STAPLER_SQUAD_INSTANCE=rq-dense` and `STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-1` (see `CLAUDE.md`, "Manual/interactive testing"). Never use `:8543`.
2. Seed at least 8 queue items (approvals and non-approvals) so the list scrolls.
3. Turn `review_queue_dense_layout` on from Settings -> Features on the manual instance; reload every client tab (flags apply on next page load).
4. Open `https://<tailscale-or-lan-host>:62871/review-queue` on the phone. Test iOS Safari and Android Chrome.

## Early smoke gate (Task 4.4e / 5.3s): must pass before Stories 4.5-4.7 merge

| # | Check | Pass when | Result |
|---|---|---|---|
| S1 | URL-bar collapse | Scrolling the list collapses and restores the browser URL bar without the page jumping, and the last row is not clipped under the bottom nav | |
| S2 | Keyboard on the terminal | Opening a session and tapping the terminal raises the soft keyboard; the terminal input line stays visible above it (modal height follows `--viewport-height`) | |
| S3 | Primary action reachable | With the list at rest, the first row and its primary action are in the first viewport and reachable with one thumb | |

## Full checklist (Task 5.3b)

| # | Check | Pass when | Result |
|---|---|---|---|
| 1 | Top chrome budget | At 390 px wide, chrome above the first row is at most 25% of the viewport height | |
| 2 | URL-bar collapse | As S1, in portrait and landscape | |
| 3 | Keyboard open/close | Open and close the keyboard three times in the modal; no layout jump, no stuck gap | |
| 4 | Rotation | Rotate with the list and with a session open; layout recovers, terminal refits once | |
| 5 | Tap-to-keyboard after scroll | Scroll the detail, tap the terminal; keyboard opens, no scroll jump | |
| 6 | Safe-area overlap | On a notched iPhone the modal's bottom padding clears the home indicator; the list's last row is not under it | |
| 7 | No keyboard on advance | Approve an item with auto-advance on; the next item opens without raising the keyboard (Story 4.7b is built: a focus guard blurs a terminal that was not tapped); also confirm tapping the terminal still raises it | |
| 8 | Thumb reach | The primary action sits in the bottom third: the tray is padded by the bottom-nav height (the nav paints over the modal) and the snackbar sits above it; check the tray is not covered by the nav and Approve is tappable | |
| 9 | Row targets | Every tappable control in a row is at least 44x44 px with at least 8 px between neighbours | |
| 10 | Tablet landscape with keyboard | 1024x600 landscape, keyboard open, modal open: terminal input not covered | |

## Known unverified assumption to watch

On phones the dense page height is `--viewport-height` minus `--bottom-nav-height` (72 px default). With the soft keyboard open `--viewport-height` already shrinks, so the page is 72 px shorter than the visible area while the keyboard is up; the BottomNav is normally hidden behind the keyboard. If S2/3 shows a gap above the keyboard, change `QueueModeFrame.css.ts` to `min()` the two heights.

## Queue detail checks (Stories 4.5 to 4.9, owner-run)

| # | Check | Pass when | Result |
|---|---|---|---|
| D1 | Ask-first open | Opening an approval shows the ask and its actions at once; no terminal output until Open terminal is tapped | |
| D2 | Open terminal | Tapping Open terminal connects the terminal; the keyboard does not rise until the terminal is tapped | |
| D3 | Tray reach and nav overlap | Prev, Next and Approve are above the bottom nav, not under it, in portrait and landscape; keyboard open keeps the ask visible | |
| D4 | Back | Open item A, step to B and C, press Back once: the detail closes and the list shows | |
| D5 | Skip and Undo | Skip a row, tap Undo within 6 s: the row returns; let it lapse: it stays gone | |
| D6 | Offline | Turn on airplane mode: Approve and Deny disable with "Needs connection"; Skip, Prev and Next still work | |

## Keyboard dead band checks (owner-run, real Gboard)

| # | Check | Pass when | Result |
|---|---|---|---|
| K1 | No dead band above the keyboard | Open a queue item, tap the terminal: the modal's bottom edge touches the top of the keyboard (including Gboard's toolbar strip); no dark gap. Repeat for the pane picker sheet and the workflow editor. On a fail, run `adb shell dumpsys window` or the probe in `docs/how-to/test-mobile-keyboard-layout.md` and record `--safe-area-bottom`, `visualViewport.height` and the dialog's bottom | |
| K2 | Soft keys scroll visibly | The Esc / `/` / Home row fades at the right edge; dragging it left reveals Alt and the arrows | |
