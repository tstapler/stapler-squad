import { style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";

// Own file: the non-lazy fallback bar imports these two classes without pulling in the dialog's styles.

// warningText, not primary: primary on warningBg is 2.98:1 in the dark theme (< 3:1).
const focusRing = { outline: `2px solid ${vars.color.warningText}`, outlineOffset: "2px" };

export const bar = style({
  position: "fixed",
  top: 0,
  left: 0,
  right: 0,
  zIndex: zIndex.dialog,
  boxSizing: "border-box",
  padding: "0.5rem 1rem",
  display: "flex",
  alignItems: "center",
  flexWrap: "wrap",
  gap: "0.75rem",
  background: vars.color.warningBg,
  color: vars.color.warningText,
  borderBottom: `1px solid ${vars.color.warningText}`,
  "@media": { "(min-width: 900px)": { top: "var(--header-height, 0px)" } },
});

export const barButton = style({
  minHeight: "44px",
  padding: "0.4rem 0.9rem",
  background: "transparent",
  color: vars.color.warningText,
  border: `1px solid ${vars.color.warningText}`,
  borderRadius: "6px",
  font: "inherit",
  fontWeight: 600,
  cursor: "pointer",
  selectors: { "&:focus-visible": focusRing },
});
