import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

export const wrap = style({ display: "flex", flexDirection: "column", gap: "4px" });
export const row = style({ display: "flex", flexWrap: "wrap", gap: "8px", alignItems: "center" });
export const note = style({ margin: 0, minHeight: "1.25em", fontSize: vars.fontSize.sm, color: vars.color.textSecondary });
export const retry = style({
  minWidth: "44px",
  minHeight: "44px",
  marginLeft: "8px",
  font: "inherit",
  color: vars.color.primary,
  background: "none",
  border: "none",
  textDecoration: "underline",
  cursor: "pointer",
});
