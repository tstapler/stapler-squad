import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme-contract.css";

export const dialog = style({
  flex: 1,
  minHeight: 0,
  overflowY: "auto",
  color: vars.color.textPrimary,
  padding: "1.5rem",
});

export const dialogTitle = style({
  margin: "0 0 1rem",
  fontSize: vars.fontSize.lg,
  fontWeight: vars.fontWeight.semibold,
});

export const dialogActions = style({
  display: "flex",
  justifyContent: "flex-end",
  gap: "0.75rem",
  marginTop: "1rem",
});

export const warningNotice = style({
  background: "rgba(234, 179, 8, 0.12)",
  color: vars.color.textPrimary,
  padding: "8px 12px",
  borderRadius: 6,
});
