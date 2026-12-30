import { globalStyle } from "@vanilla-extract/css";
import { SHORT_LANDSCAPE } from "./shortTouch";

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

// Typing into a terminal: the chrome around it (data-kb-hide) leaves until the keyboard closes, unless one of its
// own fields is what the keyboard is open for.
const typingInTerminal = ':root[data-vkb="1"]:has([data-terminal-visible]):not(:has([data-kb-hide] :is(input, textarea):focus))';
// Phones only, either way up: a tablet has room for both. SessionDetail subtracts the app header from the visible
// height; on a phone there is none to subtract.
const PHONE = `(pointer: coarse) and (max-width: 768px), ${SHORT_LANDSCAPE}`;
globalStyle(typingInTerminal, { "@media": { [PHONE]: { vars: { "--header-height": "0px !important" } } } });
globalStyle(`${typingInTerminal} [data-kb-hide]`, { "@media": { [PHONE]: { display: "none !important" } } });
