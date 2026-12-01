import { style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";

// The header is always a dark surface, so the chip and its panel use the header text tokens and
// borders (headerTextSecondary), not cardBackground/textMuted. No transitions: reduced-motion safe.

const focusRing = { outline: `2px solid ${vars.color.primary}`, outlineOffset: "2px" };
const HIDE_BELOW = "(max-width: 768px)";

/** Live-shell mount point: a dark surface (the chip uses header tokens) pinned top-right, hidden at 768px and below. */
export const shellSlot = style({
  position: "fixed",
  top: "0.5rem",
  right: "0.75rem",
  zIndex: zIndex.dropdown,
  padding: "0.25rem",
  background: "rgba(20, 20, 20, 0.98)",
  borderRadius: "1.25rem",
  selectors: { "&:empty": { display: "none" } },
  "@media": { [HIDE_BELOW]: { display: "none" } },
});

export const wrapper = style({
  position: "relative",
  display: "flex",
  alignItems: "center",
  "@media": { [HIDE_BELOW]: { display: "none" } },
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
  color: vars.color.headerTextPrimary,
  border: `1px solid ${vars.color.headerTextSecondary}`,
  borderRadius: "1rem",
  fontSize: "0.8rem",
  fontWeight: 600,
  cursor: "pointer",
  selectors: {
    "&:hover": { borderColor: vars.color.headerTextPrimary },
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
  background: "rgba(20, 20, 20, 0.98)",
  color: vars.color.headerTextPrimary,
  border: `1px solid ${vars.color.headerTextSecondary}`,
  borderRadius: "8px",
  boxShadow: "0 4px 12px rgba(0, 0, 0, 0.4)",
  fontSize: "0.85rem",
  selectors: { "&[hidden]": { display: "none" } },
});

export const panelTitle = style({ margin: 0, fontWeight: 700 });

export const panelLine = style({ margin: 0, color: vars.color.headerTextSecondary });

export const menuList = style({
  listStyle: "none",
  margin: 0,
  padding: 0,
  display: "flex",
  flexDirection: "column",
  gap: "0.25rem",
  borderTop: `1px solid ${vars.color.headerTextSecondary}`,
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
  color: vars.color.headerTextPrimary,
  border: "none",
  borderRadius: "4px",
  font: "inherit",
  textAlign: "left",
  textDecoration: "none",
  cursor: "pointer",
  selectors: {
    "&:hover:not([aria-disabled=true])": { background: "rgba(255, 255, 255, 0.1)" },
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
