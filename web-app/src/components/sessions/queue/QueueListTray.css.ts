import { style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";

/** Height reserved at the end of the list so the last row can scroll clear of the fixed tray (label + 44 px row + note + padding). */
export const TRAY_RESERVE = "140px";

export const spacer = style({ height: TRAY_RESERVE, flexShrink: 0 });

export const tray = style({
  position: "fixed",
  left: 0,
  right: 0,
  bottom: "var(--bottom-nav-height, 72px)",
  zIndex: zIndex.dropdown,
  display: "flex",
  flexDirection: "column",
  gap: "4px",
  padding: "8px 12px",
  boxSizing: "border-box",
  borderTop: `1px solid ${vars.color.borderSubtle}`,
  background: vars.color.cardBackground,
});

export const label = style({
  margin: 0,
  fontSize: vars.fontSize.sm,
  color: vars.color.textSecondary,
  whiteSpace: "nowrap",
  overflow: "hidden",
  textOverflow: "ellipsis",
});

export const controls = style({ display: "flex", alignItems: "flex-start", gap: "8px" });
export const actions = style({ flex: 1, minWidth: 0, display: "flex", alignItems: "flex-start", gap: "8px" });

export const ask = style({
  margin: 0,
  fontSize: vars.fontSize.sm,
  color: vars.color.textPrimary,
  whiteSpace: "nowrap",
  overflow: "hidden",
  textOverflow: "ellipsis",
});
