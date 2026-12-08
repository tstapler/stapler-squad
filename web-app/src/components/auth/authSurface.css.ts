import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

// Shared by the login page, expiry banner and overlay. Borders on text-bearing controls use
// textMuted (>= 3:1 on cardBackground in both themes); borderColor and borderStrong fail 1.4.11.
// Disabled and busy states keep full text contrast: no opacity dimming of text.

const focusRing = { outline: `2px solid ${vars.color.primary}`, outlineOffset: "2px" };

export const actionButton = style({
  width: "100%",
  minHeight: "44px",
  padding: "0.65rem 1.25rem",
  background: vars.color.primary,
  color: vars.color.primaryText,
  border: "none",
  borderRadius: "8px",
  fontSize: "1rem",
  fontWeight: 600,
  cursor: "pointer",
  selectors: {
    "&:hover:not([aria-disabled=true])": { background: vars.color.primaryHover },
    "&[aria-disabled=true]": { cursor: "default" },
    "&:focus-visible": focusRing,
  },
});

export const quietButton = style({
  minHeight: "44px",
  padding: "0.5rem 1rem",
  background: "transparent",
  color: vars.color.textPrimary,
  border: `1px solid ${vars.color.textMuted}`,
  borderRadius: "6px",
  fontSize: "0.9rem",
  fontWeight: 500,
  cursor: "pointer",
  textDecoration: "none",
  display: "inline-flex",
  alignItems: "center",
  justifyContent: "center",
  selectors: {
    "&:hover:not([aria-disabled=true])": { borderColor: vars.color.textPrimary },
    "&[aria-disabled=true]": { cursor: "default" },
    "&:focus-visible": focusRing,
  },
});

export const commandBlock = style({
  width: "100%",
  boxSizing: "border-box",
  margin: 0,
  padding: "0.6rem 0.75rem",
  background: vars.color.background,
  color: vars.color.textPrimary,
  border: `1px solid ${vars.color.textMuted}`,
  borderRadius: "6px",
  fontFamily: "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
  fontSize: "0.8rem",
  lineHeight: 1.5,
  textAlign: "left",
  whiteSpace: "pre-wrap",
  overflowWrap: "anywhere",
  selectors: { "&:focus-visible": focusRing },
});

export const placeholderMark = style({
  background: vars.color.warningBg,
  color: vars.color.warningText,
  padding: "0 0.2rem",
  borderRadius: "3px",
  fontWeight: 700,
});

export const nameRow = style({
  width: "100%",
  display: "flex",
  flexDirection: "column",
  gap: "0.25rem",
  textAlign: "left",
});

export const nameLabel = style({ fontSize: "0.85rem", color: vars.color.textSecondary });

export const nameInput = style({
  width: "100%",
  boxSizing: "border-box",
  minHeight: "44px",
  padding: "0.5rem 0.75rem",
  background: vars.color.inputBackground,
  color: vars.color.inputText,
  border: `1px solid ${vars.color.textMuted}`,
  borderRadius: "6px",
  fontSize: "1rem",
  selectors: { "&:focus-visible": focusRing },
});

export const hintText = style({
  margin: 0,
  fontSize: "0.85rem",
  lineHeight: 1.5,
  color: vars.color.textMuted,
  textAlign: "left",
});

export const statusText = style([hintText, { minHeight: "1.25rem" }]);

export const stack = style({
  width: "100%",
  display: "flex",
  flexDirection: "column",
  gap: "0.5rem",
});
