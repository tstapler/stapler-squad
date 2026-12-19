import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

export const header = style({
  display: "flex",
  alignItems: "center",
  gap: "8px",
  minHeight: "56px",
  padding: "0 8px",
  boxSizing: "border-box",
  flexShrink: 0,
  borderBottom: `1px solid ${vars.color.borderSubtle}`,
  background: vars.color.cardBackground,
});

export const title = style({
  flex: 1,
  minWidth: 0,
  margin: 0,
  fontSize: vars.fontSize.lg,
  fontWeight: vars.fontWeight.bold,
  whiteSpace: "nowrap",
  overflow: "hidden",
  textOverflow: "ellipsis",
});

export const position = style({ fontSize: vars.fontSize.sm, color: vars.color.textSecondary, whiteSpace: "nowrap" });

const target = {
  minWidth: "44px",
  minHeight: "44px",
  font: "inherit",
  color: vars.color.textPrimary,
  background: "none",
  border: `1px solid ${vars.color.borderStrong}`,
  borderRadius: vars.radii.md,
  cursor: "pointer",
  selectors: {
    "&:focus-visible": { outline: `3px solid ${vars.color.primary}`, outlineOffset: "2px" },
    "&:disabled": { color: vars.color.textDisabled, cursor: "not-allowed" },
    "&[aria-expanded='true']": { background: vars.color.primary, color: vars.color.primaryText },
  },
} as const;

export const iconButton = style({ ...target, fontSize: vars.fontSize.xl });
export const textButton = style({ ...target, padding: "0 12px", fontSize: vars.fontSize.sm });
