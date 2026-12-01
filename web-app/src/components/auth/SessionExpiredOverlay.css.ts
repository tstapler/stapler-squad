import { style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";

// Nothing here animates, so prefers-reduced-motion needs no special case.

// warningText, not primary: primary on warningBg is 2.98:1 in the dark theme (< 3:1).
const focusRing = { outline: `2px solid ${vars.color.warningText}`, outlineOffset: "2px" };

export const backdrop = style({
  position: "fixed",
  inset: 0,
  zIndex: zIndex.dialog,
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  padding: "1rem",
  boxSizing: "border-box",
  background: vars.color.overlayBackground,
});

export const dialog = style({
  width: "100%",
  maxWidth: "34rem",
  maxHeight: "calc(100dvh - 2rem)",
  overflowY: "auto",
  boxSizing: "border-box",
  padding: "1.25rem",
  display: "flex",
  flexDirection: "column",
  gap: "0.75rem",
  background: vars.color.cardBackground,
  color: vars.color.textPrimary,
  border: `1px solid ${vars.color.textMuted}`,
  borderRadius: "12px",
});

export const heading = style({
  margin: 0,
  fontSize: "1.25rem",
  selectors: { "&:focus": { outline: "none" } },
});

export const body = style({ margin: 0, color: vars.color.textSecondary, lineHeight: 1.5 });

export const steps = style({
  margin: 0,
  paddingLeft: "1.5rem",
  display: "flex",
  flexDirection: "column",
  gap: "0.75rem",
});

export const stepBody = style({ marginTop: "0.5rem", display: "flex", flexDirection: "column", gap: "0.5rem" });

export const buttonRow = style({ display: "flex", flexWrap: "wrap", gap: "0.5rem" });

export const hint = style({ margin: 0, fontSize: "0.85rem", color: vars.color.textMuted });

export const status = style([hint, { minHeight: "1.25rem" }]);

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
