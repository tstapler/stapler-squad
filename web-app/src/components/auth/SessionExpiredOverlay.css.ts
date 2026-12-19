import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

// Nothing here animates, so prefers-reduced-motion needs no special case.

export const dialog = style({
  flex: 1,
  minHeight: 0,
  overflowY: "auto",
  boxSizing: "border-box",
  padding: "1.25rem",
  display: "flex",
  flexDirection: "column",
  gap: "0.75rem",
  color: vars.color.textPrimary,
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
