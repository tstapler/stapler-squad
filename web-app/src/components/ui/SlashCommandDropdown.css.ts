import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

export const dropdown = style({
  listStyle: "none",
  margin: 0,
  padding: "4px 0",
  maxHeight: 260,
  overflowY: "auto",
  overflowX: "hidden",
  borderBottom: `1px solid ${vars.color.borderColor}`,
  background: vars.color.cardBackground,
});

export const item = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  padding: `${vars.space["2"]} ${vars.space["4"]}`,
  cursor: "pointer",
  userSelect: "none",
  selectors: {
    "&:hover": {
      background: vars.color.accentBg,
    },
  },
});

export const itemSelected = style({
  background: vars.color.accentBg,
});

export const icon = style({
  fontSize: vars.fontSize.sm,
  flexShrink: 0,
  width: "1.25rem",
  textAlign: "center",
  color: vars.color.textMuted,
});

export const name = style({
  fontFamily: vars.font.mono,
  fontSize: vars.fontSize.sm,
  color: vars.color.textPrimary,
  minWidth: "min(9rem, 40%)",
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
});

export const title = style({
  fontSize: vars.fontSize.sm,
  color: vars.color.textSecondary,
  flex: 1,
  minWidth: 0,
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
});

export const description = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  flexShrink: 4,
  minWidth: 0,
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
  maxWidth: "28ch",
});

export const sourceBadge = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  background: vars.color.surfaceMuted,
  borderRadius: vars.radii.sm,
  padding: `1px ${vars.space["1"]}`,
  flexShrink: 0,
  fontFamily: vars.font.mono,
});

export const empty = style({
  padding: `${vars.space["3"]} ${vars.space["4"]}`,
  fontSize: vars.fontSize.sm,
  color: vars.color.textMuted,
  borderBottom: `1px solid ${vars.color.borderColor}`,
});
