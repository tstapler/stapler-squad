import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { nameInput } from "@/components/auth/authSurface.css";

const focusRing = { outline: `2px solid ${vars.color.primary}`, outlineOffset: "2px" };

export const container = style({
  minHeight: "var(--viewport-height, 100dvh)",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  background: vars.color.background,
  padding: "1rem",
});

export const card = style({
  background: vars.color.cardBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: "12px",
  padding: "2.5rem 2rem",
  width: "100%",
  maxWidth: "400px",
  textAlign: "center",
  display: "flex",
  flexDirection: "column",
  alignItems: "center",
  gap: "0.75rem",
});

export const logo = style({
  fontSize: "3rem",
  lineHeight: "1",
  marginBottom: "0.25rem",
});

export const title = style({
  fontSize: "1.5rem",
  fontWeight: 700,
  color: vars.color.textPrimary,
  margin: 0,
});

export const subtitle = style({
  fontSize: "1rem",
  color: vars.color.textSecondary,
  margin: 0,
});

export const hint = style({
  fontSize: "0.85rem",
  color: vars.color.textMuted,
  lineHeight: "1.5",
  margin: 0,
});

// No opacity: dimming textMuted drops it below the 4.5:1 AA contrast ratio.
export const setupHint = style([hint, { marginTop: "1rem" }]);

export const button = style({
  marginTop: "0.5rem",
  width: "100%",
  padding: "0.75rem 1.5rem",
  background: vars.color.primary,
  color: vars.color.primaryText,
  border: "none",
  borderRadius: "8px",
  fontSize: "1rem",
  fontWeight: 600,
  cursor: "pointer",
  transition: "opacity 0.15s",
  selectors: {
    "&:hover:not(:disabled)": {
      opacity: 0.85,
    },
    "&:disabled": {
      opacity: 0.5,
      cursor: "not-allowed",
    },
    "&:focus-visible": focusRing,
  },
});

export const caDivider = style({
  marginTop: "1.25rem",
  borderTop: `1px solid ${vars.color.borderColor}`,
  paddingTop: "1.25rem",
  width: "100%",
  display: "flex",
  flexDirection: "column",
  alignItems: "center",
  gap: "0.5rem",
});

export const secondaryButton = style({
  display: "inline-flex",
  alignItems: "center",
  gap: "0.4rem",
  padding: "0.5rem 1rem",
  background: "transparent",
  color: vars.color.textSecondary,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: "6px",
  fontSize: "0.85rem",
  fontWeight: 500,
  cursor: "pointer",
  textDecoration: "none",
  transition: "border-color 0.15s, color 0.15s",
  selectors: {
    "&:hover": {
      borderColor: vars.color.textMuted,
      color: vars.color.textPrimary,
    },
    "&:focus-visible": focusRing,
  },
});

export const error = style({
  color: vars.color.error,
  fontSize: "0.85rem",
  background: "rgba(248, 81, 73, 0.1)",
  border: "1px solid rgba(248, 81, 73, 0.3)",
  borderRadius: "6px",
  padding: "0.5rem 0.75rem",
  width: "100%",
  boxSizing: "border-box",
  textAlign: "left",
  margin: 0,
});

// Token-mode sign-in. Failure notices use errorText: `error` is 3.18:1 (light) and 4.13:1 (dark) on its tint.
export const cardWide = style([card, { maxWidth: "480px" }]);

export const heading = style([title, { selectors: { "&:focus": { outline: "none" } } }]);

export const steps = style({
  width: "100%",
  boxSizing: "border-box",
  margin: 0,
  paddingLeft: "1.5rem",
  textAlign: "left",
  display: "flex",
  flexDirection: "column",
  gap: "1.25rem",
  color: vars.color.textPrimary,
});

export const step = style({
  paddingLeft: "0.25rem",
  fontSize: "0.95rem",
  lineHeight: 1.5,
});

export const stepBody = style({
  marginTop: "0.5rem",
  display: "flex",
  flexDirection: "column",
  gap: "0.5rem",
});

export const pasteRow = style({
  display: "flex",
  flexWrap: "wrap",
  gap: "0.5rem",
  alignItems: "stretch",
});

export const pasteInput = style([nameInput, { flex: "1 1 12rem", width: "auto" }]);

export const noticeInfo = style({
  display: "flex",
  alignItems: "flex-start",
  gap: "0.5rem",
  width: "100%",
  boxSizing: "border-box",
  margin: 0,
  padding: "0.5rem 0.75rem",
  color: vars.color.textSecondary,
  border: `1px solid ${vars.color.textMuted}`,
  borderRadius: "6px",
  fontSize: "0.85rem",
  textAlign: "left",
});

export const noticeFailure = style([
  noticeInfo,
  {
    color: vars.color.errorText,
    background: "rgba(248, 81, 73, 0.1)",
    border: "1px solid rgba(248, 81, 73, 0.3)",
  },
]);
