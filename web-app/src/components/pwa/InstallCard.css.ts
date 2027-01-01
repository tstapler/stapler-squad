import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

export const card = style({
  display: "flex",
  flexDirection: "column",
  gap: vars.space["2"],
  margin: vars.space["2"],
  padding: vars.space["3"],
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.md,
  background: vars.color.cardBackground,
  color: vars.color.textPrimary,
  textAlign: "left",
});

export const title = style({ fontSize: vars.fontSize.base, fontWeight: 600, margin: 0 });

export const text = style({ fontSize: vars.fontSize.base, color: vars.color.textSecondary, margin: 0 });

export const steps = style({
  fontSize: vars.fontSize.base,
  color: vars.color.textSecondary,
  margin: 0,
  paddingLeft: vars.space["6"],
  listStyle: "decimal",
});

export const actions = style({ display: "flex", flexWrap: "wrap", gap: vars.space["2"] });

const button = style({
  minHeight: "44px",
  minWidth: "44px",
  padding: `0 ${vars.space["4"]}`,
  borderRadius: vars.radii.md,
  border: `1px solid ${vars.color.borderColor}`,
  font: "inherit",
  cursor: "pointer",
  ":focus-visible": { outline: `2px solid ${vars.color.primary}`, outlineOffset: "2px" },
});

export const primary = style([button, { background: vars.color.primary, borderColor: vars.color.primary, color: vars.color.onPrimaryFill }]);

export const secondary = style([button, { background: "transparent", color: vars.color.textPrimary }]);
