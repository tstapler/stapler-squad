import { style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";
import { viewportOverlay, visibleMaxHeight } from "@/styles/viewportOverlay";

// Nothing here animates, so prefers-reduced-motion needs no special case.

export const backdrop = style({
  ...viewportOverlay,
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
  maxHeight: visibleMaxHeight("2rem"),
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
