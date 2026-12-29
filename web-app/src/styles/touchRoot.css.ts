import { globalStyle } from "@vanilla-extract/css";

// Every control inside a [data-touch-root] is a thumb target on touch screens, new ones included: components do
// not opt in. --min-touch-target grows when the browser is zoomed out (ViewportProvider). Two attributes' worth of
// specificity, so a component's own smaller min size does not win.
globalStyle('[data-touch-root] :is(button, select, summary, [role="button"], [role="tab"], [role="menuitem"], [role="option"], [role="switch"])', {
  "@media": {
    "(pointer: coarse)": {
      minWidth: "var(--min-touch-target, 44px)",
      minHeight: "var(--min-touch-target, 44px)",
    },
  },
});
