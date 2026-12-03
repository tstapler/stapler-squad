import { createVar, fallbackVar, style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";

// Default surface is the dark header (header text tokens); see drawerFooter for the themed variant.
// No transitions: reduced-motion safe.

const focusRing = { outline: `2px solid ${vars.color.primary}`, outlineOffset: "2px" };
const HIDE_BELOW = "(max-width: 768px)";

// Surface colors default to the dark header tokens; the drawer footer overrides the vars with theme tokens.
const fgVar = createVar();
const fgMutedVar = createVar();
const surfaceVar = createVar();
const fg = fallbackVar(fgVar, vars.color.headerTextPrimary);
const fgMuted = fallbackVar(fgMutedVar, vars.color.headerTextSecondary);
const surface = fallbackVar(surfaceVar, "rgba(20, 20, 20, 0.98)");
const hoverVar = createVar();
const hover = fallbackVar(hoverVar, "rgba(255, 255, 255, 0.1)");

/** Themed surface vars; the drawer footer and the body-portaled panel (outside the footer) both carry them. */
export const drawerVars = style({
  vars: {
    [fgVar]: vars.color.textPrimary,
    [fgMutedVar]: vars.color.textMuted,
    [surfaceVar]: vars.color.cardBackground,
    [hoverVar]: vars.color.hoverBackground,
  },
});

/** Drawer footer row holding the chip, on a themed card surface rather than the dark header. */
export const drawerFooter = style([drawerVars, {
  padding: "0.25rem 0.5rem",
  display: "flex",
  justifyContent: "flex-start",
}]);

export const wrapper = style({
  position: "relative",
  display: "flex",
  alignItems: "center",
});

/** Holds the chip's width while status loads, so the header does not shift. */
export const placeholder = style({
  display: "inline-block",
  width: "4.5rem",
  height: "2rem",
  "@media": { [HIDE_BELOW]: { display: "none" } },
});

export const chip = style({
  display: "inline-flex",
  alignItems: "center",
  gap: "0.35rem",
  height: "2rem",
  minWidth: "2rem",
  padding: "0 0.65rem",
  background: "transparent",
  color: fg,
  border: `1px solid ${fgMuted}`,
  borderRadius: "1rem",
  fontSize: "0.8rem",
  fontWeight: 600,
  cursor: "pointer",
  selectors: {
    "&:hover": { borderColor: fg },
    "&:focus-visible": focusRing,
  },
});

export const chipWarning = style({
  background: vars.color.warningBg,
  color: vars.color.warningText,
  borderColor: vars.color.warningText,
  selectors: { "&:hover": { borderColor: vars.color.warningText } },
});

export const staleDot = style({
  width: "0.4rem",
  height: "0.4rem",
  borderRadius: "50%",
  background: "currentColor",
});

export const panel = style({
  position: "absolute",
  top: "calc(100% + 0.5rem)",
  right: 0,
  zIndex: zIndex.dropdown,
  minWidth: "15rem",
  maxWidth: "min(22rem, 90vw)",
  boxSizing: "border-box",
  padding: "0.75rem",
  display: "flex",
  flexDirection: "column",
  gap: "0.4rem",
  background: surface,
  color: fg,
  border: `1px solid ${fgMuted}`,
  borderRadius: "8px",
  boxShadow: "0 4px 12px rgba(0, 0, 0, 0.4)",
  fontSize: "0.85rem",
  selectors: { "&[hidden]": { display: "none" } },
});

/** Body-portaled panel: fixed, clamped to the viewport; AuthIndicator sets top/left inline. */
export const panelFixed = style({
  position: "fixed",
  right: "auto",
  maxHeight: "calc(100dvh - 1rem)",
  overflowY: "auto",
});

export const panelTitle = style({ margin: 0, fontWeight: 700 });

export const panelLine = style({ margin: 0, color: fgMuted });

export const menuList = style({
  listStyle: "none",
  margin: 0,
  padding: 0,
  display: "flex",
  flexDirection: "column",
  gap: "0.25rem",
  borderTop: `1px solid ${fgMuted}`,
  paddingTop: "0.5rem",
});

export const menuItem = style({
  display: "flex",
  alignItems: "center",
  width: "100%",
  boxSizing: "border-box",
  minHeight: "2rem",
  padding: "0.25rem 0.5rem",
  background: "transparent",
  color: fg,
  border: "none",
  borderRadius: "4px",
  font: "inherit",
  textAlign: "left",
  textDecoration: "none",
  cursor: "pointer",
  selectors: {
    "&:hover:not([aria-disabled=true])": { background: hover },
    "&[aria-disabled=true]": { cursor: "default" },
    "&:focus-visible": focusRing,
  },
});

export const failureText = style({
  margin: 0,
  padding: "0.4rem 0.5rem",
  background: vars.color.errorBg,
  color: vars.color.errorText,
  borderRadius: "4px",
});

/** Icon-only chip for the collapsed drawer; the accessible name still carries the full text. */
export const compactText = style({ display: "none" });
