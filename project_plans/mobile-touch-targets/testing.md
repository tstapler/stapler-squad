# Testing phone touch targets

## Why the old test passed

The owner's phone has a 444px-wide screen but lays pages out at 662 CSS px (dpr 1.632, i.e. Chrome page zoom
about 67%; every `[lifecycle] page-load` client-log line from it says so). A 44 CSS px button is 30dp there.
`touch-targets.spec.ts` measured CSS px in a 390px viewport whose screen matched it, so it could not see this.
It also checked a hand-picked list of controls.

## What is checked

`tests/e2e/helpers/touch-audit.ts`, run by `review-queue-touch-audit.spec.ts`:

| Rule | Failure |
|---|---|
| Both edges at least 44 device-independent px (`CSS px * screen.width / innerWidth`) | `small` |
| Whole element inside the visual viewport and every clipping ancestor. Scrolled out of view is excused only when the first box that cuts it is a vertical scroller wholly on screen; sideways scrolling counts as clipped | `clipped` |
| Its centre hits itself | `covered` |
| Targets wholly on screen do not overlap (spacing beyond that is not enforced) | `overlap` |

Each audited state also names controls that must be on screen and a minimum number of audited targets, so a state
that never opened fails instead of passing empty.

Profiles: the owner phone (662x1119 layout on a 444x961 screen, with floors of 20/14 terminal rows), 390x844,
360x740, 320x568, and landscape 844x390 plain and zoomed. States: keyboard closed and open (visual viewport
shrunk), Ctrl-key row shown, toolbar expanded, toolbar "More" open, and an approval item.

The same spec checks that swiping the soft keys sends nothing to the session, that "^…" reveals keys on screen,
that a toolbar hidden while typing keeps its live region and returns when disconnected, and that only the terminal tab drops
its padding.

## Known gap: landscape

Landscape is wider than the phone breakpoint, so it gets the desktop split layout, which does not fit 390-490px of
height: controls are clipped and overlapped, and the terminal is 3-4 rows. The landscape profiles hold only the
size rule, only inside the session pane, with the keyboard closed and open. Outside that pane the app sidebar
links are still small in the zoomed profile.

## Terminal first (keyboard open)

`terminal-first.spec.ts` runs the workspace view and the review-queue session view. It counts tmux pane rows with
the keyboard open, then with each of toolbar, More, output filter and the scrolling picker open (rows with nothing
painted over them), checks that nothing covers the text before anything is opened, that the cursor line is above the
keyboard, and that closing gives the lines back.

Floors: 18 lines (owner phone at 100%, 390x844), 22 (owner phone at 67%), 14 (360x740); 10 with anything open.

Terminal lines measured in headless Chromium (workspace / review queue):

| Profile | Keyboard | Toolbar | More | Filter | Scrolling picker |
|---|---|---|---|---|---|
| Owner phone 100% (444 wide, 530 visible) | 24 / 19 | 29 / 25 | 23 / 25 | 28 / 23 | 11 / 11 |
| Owner phone 67% | 29 / 24 | 38 / 32 | 38 / 32 | 36 / 31 | 10 / 10 |
| 390x844 | 22 / 18 | 22 / 23 | 21 / 16 | 26 / 22 | 11 / 11 |
| 360x740 | 18 / 14 | 20 / 16 | 14 / 16 | 22 / 18 | 11 / 11 |

The review queue is lower because it keeps the Prev/Skip/Next tray (about 4-5 lines).

With the keyboard open, anything marked `data-kb-hide` leaves (workspace bar, pane title, pane switcher, tabs,
session header, ask, floating bell, "Copy all"), unless one of its own fields holds the focus. The action tray stays, as one row. Close
the keyboard to get them back. New chrome around the terminal needs the attribute.

## New controls

Elements are discovered by tag and role inside the open dialog, so there is no selector list to maintain. In the
app, any button-like element under `[data-touch-root]` gets the minimum size from one rule in
`touchRoot.css.ts`. A new *state* (menu, sheet, tab) is only covered once the spec opens it. Soft keys that send
input must use `tapKey`, so a swipe cannot fire them.

Not covered: Details tabs, the header "..." menu, the queue list page, dialogs, and the session view outside the
review queue (except the existing `touch-targets.spec.ts`).

## In PR CI

`bazel-e2e.yml` picks specs from the diff plus a rotating fifth; `e2e-full.yml` runs everything on main. Run
locally with `cd tests/e2e && npx playwright test review-queue-touch-audit touch-targets`.

## Still needs the real phone

- Physical size under the owner's actual zoom setting and font scaling.
- Real Gboard: visual viewport height, offset and scroll while typing.
- Swipes on the soft keys with a real finger (the test uses CDP touch events).
- Android Chrome hit slop, gesture-bar insets, and whether the URL bar collapses.
- Whether the remaining terminal rows are enough to work in.
