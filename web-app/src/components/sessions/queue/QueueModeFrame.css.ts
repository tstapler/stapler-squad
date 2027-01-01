import { style } from "@vanilla-extract/css";
import { PHONE_MODAL_QUERY } from "./phoneModalQuery";
import { SHORT_LANDSCAPE } from "@/styles/shortTouch";

// `display: contents` adds no box, so wrapping the page cannot change any container height; only the
// custom properties below differ from legacy. --rq-vh and --rq-modal-pad-bottom are read (with legacy
// fallbacks) by app/review-queue/page.css.ts.
export const frame = style({
  display: "contents",
  vars: {
    // The shared Header is mounted at no width (design/measurements.md section 3).
    "--header-height": "0px",
    "--rq-vh": "var(--viewport-height, 100dvh)",
    "--rq-modal-pad-bottom": "var(--safe-area-bottom, 0px)",
    "--rq-page-height": "var(--viewport-height, 100dvh)",
  } as Record<string, string>,
  "@media": {
    // Phone modal (page.css.ts breakpoint): pinned to the visual viewport, top-aligned and offset by its scroll,
    // not centered in the layout viewport, which stays full height behind the soft keyboard (a dead band above the panel).
    [PHONE_MODAL_QUERY]: {
      vars: {
        "--rq-modal-top": "var(--viewport-offset-top, 0px)",
        "--rq-modal-bottom": "auto",
        "--rq-modal-height": "var(--viewport-height, 100dvh)",
        "--rq-modal-align": "flex-start",
        "--rq-modal-content-height": "100%",
      } as Record<string, string>,
    },
    // The cockpit is already shortened by the fixed BottomNav at this width (styles/layout.css.ts).
    [`(max-width: 899px), ${SHORT_LANDSCAPE}`]: {
      vars: {
        "--rq-page-height": "calc(var(--viewport-height, 100dvh) - var(--bottom-nav-height, 72px))",
      } as Record<string, string>,
    },
  },
});
