import { globalStyle, style } from "@vanilla-extract/css";
import { recipe } from "@vanilla-extract/recipes";
import { vars } from "@/styles/theme.css";

// Row E (R2 provisional pick): age column, title, severity text, one reason-led ask. Fixed height with
// line-clamp so async fields never reflow the list.
export const listItem = style({
  // The current row's extras (Create Rule, PR controls) sit beside the row, so selecting it never makes it taller.
  display: "grid",
  gridTemplateColumns: "minmax(0, 1fr) fit-content(40%)",
  borderBottom: `1px solid ${vars.color.borderSubtle}`,
  listStyle: "none",
});

export const row = recipe({
  base: {
    display: "grid",
    gridTemplateColumns: "92px minmax(0, 1fr)",
    gridTemplateRows: "auto auto",
    gridTemplateAreas: '"age title" "sev ask"',
    rowGap: "2px",
    alignItems: "start",
    width: "100%",
    // minHeight, not height: text scaled up by the user must grow the row rather than clip.
    minHeight: "76px",
    padding: "6px 12px 6px 4px",
    boxSizing: "border-box",
    overflow: "hidden",
    textAlign: "left",
    font: "inherit",
    color: vars.color.textPrimary,
    background: vars.color.cardBackground,
    border: "none",
    cursor: "pointer",
    selectors: {
      "&:hover": { background: vars.color.hoverBackground },
      "&:focus-visible": { outline: `3px solid ${vars.color.primary}`, outlineOffset: "-3px" },
    },
    "@media": {
      "(prefers-reduced-motion: no-preference)": { transition: "background 0.15s" },
    },
  },
  variants: {
    current: {
      true: {
        background: vars.color.accentBg,
        boxShadow: `inset 6px 0 0 ${vars.color.primary}`,
        "@media": { "(forced-colors: active)": { borderLeft: "6px solid Highlight" } },
      },
      false: {},
    },
    dimmed: {
      true: { opacity: 0.6 },
      false: {},
    },
  },
  defaultVariants: { current: false, dimmed: false },
});

export const age = style({
  gridArea: "age",
  paddingLeft: "8px",
  fontSize: vars.fontSize.lg,
  fontWeight: vars.fontWeight.bold,
  lineHeight: 1.4,
  fontVariantNumeric: "tabular-nums",
});

export const title = style({
  gridArea: "title",
  fontSize: vars.fontSize.lg,
  fontWeight: vars.fontWeight.bold,
  lineHeight: 1.4,
  whiteSpace: "nowrap",
  overflow: "hidden",
  textOverflow: "ellipsis",
});

export const severity = style({
  gridArea: "sev",
  paddingLeft: "8px",
  fontSize: vars.fontSize.xs,
  lineHeight: 1.25,
  color: vars.color.textSecondary,
});

export const ask = style({
  gridArea: "ask",
  display: "-webkit-box",
  WebkitBoxOrient: "vertical",
  WebkitLineClamp: 2,
  overflow: "hidden",
  overflowWrap: "anywhere",
  fontSize: vars.fontSize.sm,
  lineHeight: 1.3,
  maxHeight: "2.6em",
});

export const kindChip = style({
  display: "inline-block",
  marginRight: "6px",
  padding: "0 6px",
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.xs,
  fontWeight: vars.fontWeight.semibold,
  border: `1px solid ${vars.color.borderStrong}`,
  color: vars.color.textSecondary,
});

export const diffChip = style({
  marginLeft: "6px",
  fontSize: vars.fontSize.xs,
  color: vars.color.textSecondary,
});

// Column: buttons first, then notes under them (the notes would otherwise become flex siblings between 900 and 960 px).
export const actions = style({
  display: "flex",
  flexDirection: "column",
  alignItems: "flex-end",
  justifyContent: "center",
  minWidth: 0,
  gap: "4px",
  padding: "0 8px",
  background: vars.color.cardBackground,
});

// The phone list tray (QueueListTray) takes Approve, Deny and Skip (phone) and the detail pane does (desktop); Create Rule, Create PR and the PR link stay in the row.
globalStyle(`${actions} [data-decision]`, { "@media": { "(max-width: 899px), (min-width: 961px)": { display: "none" } } });
