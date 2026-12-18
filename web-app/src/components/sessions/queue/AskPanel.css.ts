import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

export const panel = style({
  display: "flex",
  flexDirection: "column",
  gap: "8px",
  padding: "12px",
  boxSizing: "border-box",
  overflowY: "auto",
  maxHeight: "60%",
  flexShrink: 0,
  borderBottom: `1px solid ${vars.color.borderSubtle}`,
  background: vars.color.cardBackground,
});

export const panelFill = style([panel, { flex: 1, maxHeight: "none", minHeight: 0 }]);

export const meta = style({
  display: "flex",
  flexWrap: "wrap",
  alignItems: "center",
  gap: "8px",
  fontSize: vars.fontSize.sm,
  color: vars.color.textSecondary,
});

export const chip = style({
  padding: "0 6px",
  borderRadius: vars.radii.sm,
  fontWeight: vars.fontWeight.semibold,
  border: `1px solid ${vars.color.borderStrong}`,
});

export const heading = style({ margin: 0, fontSize: vars.fontSize.sm, fontWeight: vars.fontWeight.semibold, color: vars.color.textSecondary });
export const text = style({ margin: 0, fontSize: vars.fontSize.lg, lineHeight: 1.4, overflowWrap: "anywhere" });
export const command = style([text, {
  fontFamily: vars.font.mono,
  fontSize: vars.fontSize.base,
  padding: "8px",
  background: vars.color.hoverBackground,
  borderRadius: vars.radii.md,
  whiteSpace: "pre-wrap",
}]);

export const details = style({ display: "grid", gap: "2px", margin: 0, fontSize: vars.fontSize.sm });
export const detailRow = style({
  display: "grid",
  gridTemplateColumns: "96px minmax(0, 1fr)",
  gap: "8px",
});
export const detailLabel = style({ color: vars.color.textSecondary });
export const detailValue = style({ margin: 0, overflowWrap: "anywhere" });

export const terminalStrip = style({
  display: "flex",
  alignItems: "center",
  flexWrap: "wrap",
  gap: "8px",
  fontSize: vars.fontSize.sm,
  color: vars.color.textSecondary,
});
