import { globalStyle, style } from "@vanilla-extract/css";
import { PHONE_MODAL_QUERY } from "./phoneModalQuery";
import { mobileKey, mobileKeyRow, mobileKeyboard } from "@/components/sessions/TerminalOutput.css";

export const passthrough = style({ display: "contents" });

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
    "(max-width: 899px)": {
      vars: {
        "--rq-page-height": "calc(var(--viewport-height, 100dvh) - var(--bottom-nav-height, 72px))",
      } as Record<string, string>,
    },
  },
});

// Phone terminal soft keys: the three stacked rows become one horizontally scrollable row, so the terminal keeps
// the height. Every key stays reachable; only the layout changes, and only in the dense layout.
const PHONE = PHONE_MODAL_QUERY;
globalStyle(`${frame} ${mobileKeyboard}`, {
  "@media": {
    [PHONE]: {
      flexDirection: "row", overflowX: "auto", gap: "0.3rem", padding: "0.25rem 1.75rem 0.25rem 0.5rem", paddingBottom: "max(var(--safe-area-bottom, 0px), 0.25rem)",
      // A fade on the right edge says the row scrolls; the end padding keeps the last key clear of it.
      maskImage: "linear-gradient(to right, black calc(100% - 1.5rem), transparent)",
      WebkitMaskImage: "linear-gradient(to right, black calc(100% - 1.5rem), transparent)",
    },
  },
});
globalStyle(`${frame} ${mobileKeyRow}`, { "@media": { [PHONE]: { display: "contents" } } });
globalStyle(`${frame} ${mobileKey}`, { "@media": { [PHONE]: { flex: "0 0 auto", minWidth: "48px", padding: "0.45rem 0.6rem" } } });
