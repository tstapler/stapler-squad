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
| Whole element visible: inside the visual viewport and every clipping ancestor (vertical scrollers excepted; sideways scrolling counts as clipped) | `clipped` |
| Its centre hits itself | `covered` |
| Targets do not overlap (spacing beyond that is not enforced) | `overlap` |

Profiles: the owner phone (662x1119 layout on a 444x961 screen), 390x844 and 360x740. States: keyboard closed
and open (visual viewport shrunk), Ctrl-key row shown, toolbar expanded, toolbar "More" open.

## New controls

Elements are discovered by tag and role inside the open dialog, so there is no selector list to maintain. In the
app, any button-like element under `[data-touch-root]` gets the minimum size from one rule in
`touchRoot.css.ts`. A new *state* (menu, sheet, tab) is only covered once a line in the spec's `states`
opens it.

Not covered: Details tabs, the header "..." menu, the queue list page, dialogs, and the session view outside the
review queue (except the existing `touch-targets.spec.ts`).

## In PR CI

`bazel-e2e.yml` picks specs from the diff plus a rotating fifth; `e2e-full.yml` runs everything on main. Run
locally with `cd tests/e2e && npx playwright test review-queue-touch-audit touch-targets`.

## Still needs the real phone

- Physical size under the owner's actual zoom setting and font scaling.
- Real Gboard: visual viewport height, offset and scroll while typing.
- Android Chrome hit slop, gesture-bar insets, and whether the URL bar collapses.
- Whether the remaining terminal rows are enough to work in.
