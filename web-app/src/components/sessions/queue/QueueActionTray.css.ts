import { globalStyle, style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { SHORT_LANDSCAPE } from "@/styles/shortTouch";

// A short touch screen gets the keyboard-open row layout even with the keyboard closed: the terminal needs the height.
const SHORT_TOUCH = "(pointer: coarse) and (max-height: 760px)";

export const tray = style({
  flexShrink: 0,
  padding: "8px 12px",
  paddingBottom: "calc(8px + var(--safe-area-bottom, 0px))",
  boxSizing: "border-box",
  borderTop: `1px solid ${vars.color.borderSubtle}`,
  background: vars.color.cardBackground,
  // Keyboard open: every pixel is a terminal line; the nav the padding cleared is under the keyboard.
  selectors: { ':root[data-vkb="1"] &': { paddingTop: "1px", paddingBottom: "1px" } },
  "@media": {
    // The fixed BottomNav paints over the modal at this width, so its height is reserved here (zero with the soft keyboard open: the nav sits under it).
    "(max-width: 899px)": { paddingBottom: "calc(8px + var(--nav-clearance, var(--bottom-nav-height, 72px)) + var(--safe-area-bottom, 0px))" },
  },
});

// On its side the terminal needs the 12px more than the tray needs its breathing room.
globalStyle(tray, { "@media": { [SHORT_LANDSCAPE]: { paddingTop: "2px", paddingBottom: "calc(2px + var(--nav-clearance, var(--bottom-nav-height, 72px)) + var(--safe-area-bottom, 0px))" } } });

/** The tray's content, without the nav reserve: its height is what the toast dock must clear. */
export const trayBody = style({
  display: "flex",
  flexDirection: "column",
  gap: "8px",
  "@media": { [SHORT_TOUCH]: { flexDirection: "row", alignItems: "center" } },
  selectors: {
    // Soft keyboard open: one row (prev, actions, next) and no "Next: ..." label, so Skip is never clipped.
    ':root[data-vkb="1"] &': { flexDirection: "row", alignItems: "center" },
  },
});

export const stepper = style({ display: "flex", alignItems: "center", gap: "8px", "@media": { [SHORT_TOUCH]: { flex: 1, minWidth: 0 } }, selectors: { ':root[data-vkb="1"] &': { flex: 1, minWidth: 0 } } });

export const step = style({
  minWidth: "44px",
  minHeight: "44px",
  font: "inherit",
  fontSize: vars.fontSize.xl,
  color: vars.color.textPrimary,
  background: "none",
  border: `1px solid ${vars.color.borderStrong}`,
  borderRadius: vars.radii.md,
  cursor: "pointer",
  selectors: { "&:focus-visible": { outline: `3px solid ${vars.color.primary}`, outlineOffset: "2px" } },
});

export const stepLabel = style({
  flex: 1,
  minWidth: 0,
  textAlign: "center",
  fontSize: vars.fontSize.sm,
  color: vars.color.textSecondary,
  whiteSpace: "nowrap",
  overflow: "hidden",
  textOverflow: "ellipsis",
  "@media": { [SHORT_TOUCH]: { display: "none" } },
  selectors: { ':root[data-vkb="1"] &': { display: "none" } },
});
