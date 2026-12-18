import { style } from "@vanilla-extract/css";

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
    // The cockpit is already shortened by the fixed BottomNav at this width (styles/layout.css.ts).
    "(max-width: 900px)": {
      vars: {
        "--rq-page-height": "calc(var(--viewport-height, 100dvh) - var(--bottom-nav-height, 72px))",
      } as Record<string, string>,
    },
  },
});
