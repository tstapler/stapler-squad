import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { visibleVh } from "@/styles/viewportOverlay";

/** Fills the frame's panel so the diff keeps its tall footprint. */
export const modal = style({
  display: "flex",
  flexDirection: "column",
  height: visibleVh(80),
  minHeight: 0,
});

export const header = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  padding: `${vars.space["3"]} ${vars.space["4"]}`,
  borderBottom: `1px solid ${vars.color.modalBorder}`,
  flexShrink: 0,
});

export const title = style({
  fontSize: vars.fontSize.base,
  fontWeight: 600,
  color: vars.color.textPrimary,
  margin: 0,
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
});

export const subtitle = style({
  fontSize: vars.fontSize.sm,
  color: vars.color.textMuted,
  margin: 0,
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
});

export const closeButton = style({
  background: "transparent",
  border: "none",
  color: vars.color.textMuted,
  fontSize: "1.25rem",
  cursor: "pointer",
  padding: vars.space["1"],
  lineHeight: 1,
  borderRadius: vars.radii.sm,
  flexShrink: 0,
  ":hover": {
    color: vars.color.textPrimary,
    background: vars.color.hoverBackground,
  },
});

export const body = style({
  flex: 1,
  minHeight: 0,
  overflow: "hidden",
  display: "flex",
  flexDirection: "column",
});
