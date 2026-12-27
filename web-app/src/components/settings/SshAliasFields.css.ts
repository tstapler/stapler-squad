import { style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";

export const comboWrap = style({ position: "relative" });

export const listbox = style({
  position: "absolute",
  zIndex: zIndex.dropdown,
  left: 0,
  right: 0,
  margin: 0,
  padding: vars.space["1"],
  listStyle: "none",
  maxHeight: "220px",
  overflowY: "auto",
  background: vars.color.inputBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.md,
});

export const option = style({
  padding: `${vars.space["2"]} ${vars.space["3"]}`,
  minHeight: "44px",
  display: "flex",
  alignItems: "center",
  fontSize: vars.fontSize.sm,
  color: vars.color.textPrimary,
  cursor: "pointer",
});

export const optionActive = style({ background: vars.color.hoverBackground });

export const resolved = style({
  margin: 0,
  display: "grid",
  gridTemplateColumns: "max-content 1fr",
  columnGap: vars.space["3"],
  rowGap: vars.space["1"],
  fontSize: vars.fontSize.sm,
  color: vars.color.textPrimary,
});

export const resolvedTerm = style({ color: vars.color.textMuted });

export const warning = style({
  margin: 0,
  fontSize: vars.fontSize.xs,
  color: vars.color.warningText,
});
