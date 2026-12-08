// +feature: insights-dashboard
import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme-contract.css";

export const tableCard = style({
  background: vars.color.cardBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.lg,
  padding: `${vars.space[4]} ${vars.space[4]}`,
  overflowX: "auto",
});

export const tableHeader = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  marginBottom: vars.space[3],
  gap: vars.space[2],
  flexWrap: "wrap",
});

export const tableTitle = style({
  fontSize: vars.fontSize.sm,
  fontWeight: vars.fontWeight.semibold,
  color: vars.color.textPrimary,
});

export const sortOrderHint = style({
  fontWeight: vars.fontWeight.normal,
  color: vars.color.textMuted,
});

export const orphanToggle = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space[1],
  fontSize: vars.fontSize.xs,
  color: vars.color.textSecondary,
  cursor: "pointer",
  userSelect: "none",
  padding: `${vars.space[1]} ${vars.space[2]}`,
  borderRadius: vars.radii.sm,
  border: `1px solid ${vars.color.borderSubtle}`,
  background: "transparent",
  ":hover": {
    background: vars.color.hoverBackground,
  },
});

export const table = style({
  width: "100%",
  borderCollapse: "collapse",
  fontSize: vars.fontSize.sm,
  minWidth: "600px",
});

export const th = style({
  textAlign: "left",
  padding: `${vars.space[1]} ${vars.space[2]}`,
  color: vars.color.textMuted,
  fontSize: vars.fontSize.xs,
  fontWeight: vars.fontWeight.medium,
  borderBottom: `1px solid ${vars.color.borderSubtle}`,
});

export const thRight = style([
  th,
  { textAlign: "right" },
]);

export const sortableTh = style({
  cursor: "pointer",
  display: "inline-block",
  selectors: {
    "&:focus-visible": {
      outline: `2px solid ${vars.color.primary}`,
      outlineOffset: "2px",
    },
  },
});

export const td = style({
  padding: `${vars.space[2]} ${vars.space[2]}`,
  color: vars.color.textPrimary,
  borderBottom: `1px solid ${vars.color.borderSubtle}`,
  // Narrow enough that all 11 columns fit a 1280px window; the full text is in each cell's title.
  maxWidth: "140px",
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
});

export const tdRight = style([
  td,
  { textAlign: "right", color: vars.color.textSecondary },
]);

export const tdMono = style([
  td,
  { fontFamily: vars.font.mono, fontSize: vars.fontSize.xs, color: vars.color.textMuted, maxWidth: "150px" },
]);

export const orphanBadge = style({
  display: "inline-block",
  padding: `1px ${vars.space[1]}`,
  background: vars.color.warningBg,
  color: vars.color.warningText,
  borderRadius: vars.radii.sm,
  fontSize: "10px",
  fontWeight: vars.fontWeight.medium,
  marginLeft: vars.space[1],
  verticalAlign: "middle",
});

// Distinct from orphanBadge's warning colors — "unpriced" (cost not
// computable) and "orphan" (session not matched to a backlog item) are
// different states and shouldn't be visually indistinguishable.
export const unpricedBadge = style([
  orphanBadge,
  { background: vars.color.accentBg, color: vars.color.accentText },
]);

export const empty = style({
  color: vars.color.textMuted,
  fontSize: vars.fontSize.sm,
  padding: `${vars.space[4]} 0`,
  textAlign: "center",
});

export const filterBar = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space[2],
  flexWrap: "wrap",
});

export const searchInput = style({
  padding: `${vars.space[1]} ${vars.space[2]}`,
  borderRadius: vars.radii.sm,
  border: `1px solid ${vars.color.inputBorder}`,
  background: vars.color.inputBackground,
  color: vars.color.inputText,
  fontSize: vars.fontSize.sm,
  width: "180px",
  ":focus": {
    outline: "none",
    borderColor: vars.color.inputFocusBorder,
  },
});

export const modelSelect = style({
  padding: `${vars.space[1]} ${vars.space[2]}`,
  borderRadius: vars.radii.sm,
  border: `1px solid ${vars.color.inputBorder}`,
  background: vars.color.inputBackground,
  color: vars.color.inputText,
  fontSize: vars.fontSize.sm,
  cursor: "pointer",
  ":focus": {
    outline: "none",
    borderColor: vars.color.inputFocusBorder,
  },
});

export const clearButton = style({
  padding: `${vars.space[1]} ${vars.space[2]}`,
  borderRadius: vars.radii.sm,
  border: `1px solid ${vars.color.borderSubtle}`,
  background: "transparent",
  color: vars.color.textSecondary,
  fontSize: vars.fontSize.xs,
  cursor: "pointer",
  ":hover": {
    background: vars.color.hoverBackground,
    color: vars.color.textPrimary,
  },
});

export const virtualContainer = style({
  height: "min(600px, 70vh)",
  overflowY: "auto",
});

export const clickableRow = style({
  cursor: "pointer",
  ":hover": {
    background: vars.color.hoverBackground,
  },
  ":focus": {
    outline: `2px solid ${vars.color.inputFocusBorder}`,
    outlineOffset: "-2px",
  },
});

// "Filtered to: <role> ×" chip (Task 5.2.2e) — shown when StageCostChart's
// bar/legend cross-filter is active, so a user who clicked a bar and looked
// away doesn't forget the table is filtered.
export const roleFilterChip = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space[1],
  padding: `${vars.space[1]} ${vars.space[2]}`,
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.xs,
  fontWeight: vars.fontWeight.medium,
  background: vars.color.accentBg,
  color: vars.color.accentText,
  border: `1px solid ${vars.color.borderSubtle}`,
});

export const roleFilterChipClear = style({
  background: "transparent",
  border: "none",
  cursor: "pointer",
  color: "inherit",
  fontSize: vars.fontSize.sm,
  lineHeight: 1,
  padding: 0,
  marginLeft: vars.space[1],
});

export const backlogBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space[1],
  padding: `1px ${vars.space[2]}`,
  borderRadius: vars.radii.sm,
  fontSize: "10px",
  fontWeight: vars.fontWeight.medium,
  textDecoration: "none",
  marginLeft: vars.space[1],
  verticalAlign: "middle",
  border: `1px solid ${vars.color.borderSubtle}`,
  background: vars.color.accentBg,
  color: vars.color.textSecondary,
  ":hover": {
    color: vars.color.textPrimary,
    background: vars.color.hoverBackground,
  },
});
