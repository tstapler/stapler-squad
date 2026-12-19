import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme-contract.css";
import { visibleVh } from "@/styles/viewportOverlay";

/** Fills the frame's panel so the viewer keeps its tall, near-full-screen footprint. */
export const shell = style({
  display: "flex",
  flexDirection: "column",
  height: visibleVh(80),
  minHeight: 0,
});

export const modalHeader = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space[2],
  padding: `${vars.space[2]} ${vars.space[3]}`,
  borderBottom: `1px solid ${vars.color.borderSubtle}`,
  flexShrink: 0,
});

export const modalTitle = style({
  fontSize: vars.fontSize.sm,
  fontWeight: vars.fontWeight.semibold,
  color: vars.color.textPrimary,
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
  flex: 1,
  margin: 0,
});

export const modalLabel = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  background: vars.color.surfaceSubtle,
  border: `1px solid ${vars.color.borderSubtle}`,
  borderRadius: vars.radii.sm,
  padding: `1px ${vars.space[2]}`,
  flexShrink: 0,
});

export const openTerminalLink = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.primary,
  textDecoration: "none",
  flexShrink: 0,
  ":hover": { textDecoration: "underline" },
});

export const closeButton = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  width: "28px",
  height: "28px",
  borderRadius: vars.radii.sm,
  border: `1px solid ${vars.color.borderSubtle}`,
  background: "transparent",
  color: vars.color.textMuted,
  cursor: "pointer",
  fontSize: vars.fontSize.base,
  flexShrink: 0,
  ":hover": {
    background: vars.color.hoverBackground,
    color: vars.color.textPrimary,
  },
});

export const modalBody = style({
  flex: 1,
  minHeight: 0,
  overflow: "hidden",
  display: "flex",
  flexDirection: "column",
});
