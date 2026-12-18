import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

export const tray = style({
  display: "flex",
  flexDirection: "column",
  gap: "8px",
  flexShrink: 0,
  padding: "8px 12px",
  paddingBottom: "calc(8px + var(--safe-area-bottom, 0px))",
  boxSizing: "border-box",
  borderTop: `1px solid ${vars.color.borderSubtle}`,
  background: vars.color.cardBackground,
  "@media": {
    // The fixed BottomNav paints over the modal at this width, so its height is reserved here.
    "(max-width: 899px)": { paddingBottom: "calc(8px + var(--bottom-nav-height, 72px) + var(--safe-area-bottom, 0px))" },
  },
});

export const stepper = style({ display: "flex", alignItems: "center", gap: "8px" });

export const step = style({
  minWidth: "44px",
  minHeight: "44px",
  font: "inherit",
  fontSize: vars.fontSize.xl,
  color: vars.color.textPrimary,
  background: "none",
  border: `1px solid ${vars.color.borderStrong}`,
  borderRadius: vars.radii.md,
  cursor: "pointer",
  selectors: { "&:focus-visible": { outline: `3px solid ${vars.color.primary}`, outlineOffset: "2px" } },
});

export const stepLabel = style({
  flex: 1,
  minWidth: 0,
  textAlign: "center",
  fontSize: vars.fontSize.sm,
  color: vars.color.textSecondary,
  whiteSpace: "nowrap",
  overflow: "hidden",
  textOverflow: "ellipsis",
});
