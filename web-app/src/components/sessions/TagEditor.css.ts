import { style, keyframes } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { viewportOverlay, visibleVh } from "@/styles/viewportOverlay";

const fadeIn = keyframes({
  from: { opacity: 0 },
  to: { opacity: 1 },
});

const slideUp = keyframes({
  from: { transform: "translateY(20px)", opacity: 0 },
  to: { transform: "translateY(0)", opacity: 1 },
});

export const overlay = style({
  ...viewportOverlay,
  background: vars.color.overlayBackground,
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  // eslint-disable-next-line no-restricted-syntax -- pre-existing slot, not yet in theme-contract zIndex
  zIndex: 1000,
  animation: `${fadeIn} 0.2s ease`,
});

export const modal = style({
  background: vars.color.modalBackground,
  borderRadius: "12px",
  padding: 0,
  maxWidth: "600px",
  width: "90%",
  maxHeight: visibleVh(80),
  display: "flex",
  flexDirection: "column",
  boxShadow: "0 20px 60px rgba(0, 0, 0, 0.3)",
  animation: `${slideUp} 0.3s ease`,
});

export const header = style({
  padding: "24px 24px 16px 24px",
  borderBottom: `1px solid ${vars.color.modalBorder}`,
});

export const title = style({
  margin: "0 0 8px 0",
  fontSize: "24px",
  fontWeight: 600,
  color: vars.color.textPrimary,
});

export const subtitle = style({
  margin: 0,
  fontSize: "14px",
  color: vars.color.textSecondary,
});

export const body = style({
  padding: "24px",
  overflowY: "auto",
  flex: 1,
});

export const inputSection = style({
  marginBottom: "24px",
});

export const inputRow = style({
  display: "flex",
  gap: "8px",
});

export const input = style({
  flex: 1,
  padding: "10px 14px",
  border: `1px solid ${vars.color.inputBorder}`,
  borderRadius: "6px",
  background: vars.color.inputBackground,
  color: vars.color.textPrimary,
  fontSize: "14px",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  selectors: {
    "&:focus": {
      outline: "none",
      borderColor: vars.color.primary,
      boxShadow: "0 0 0 3px rgba(0, 112, 243, 0.1)",
    },
    "&::placeholder": {
      color: vars.color.textTertiary,
    },
  },
});

export const addButton = style({
  padding: "10px 24px",
  background: vars.color.primary,
  color: "white",
  border: "none",
  borderRadius: "6px",
  fontSize: "14px",
  fontWeight: 600,
  cursor: "pointer",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  selectors: {
    "&:hover": {
      background: vars.color.primaryHover,
      transform: "translateY(-1px)",
    },
    "&:active": {
      transform: "translateY(0)",
    },
  },
});

export const error = style({
  margin: "8px 0 0 0",
  color: vars.color.error,
  fontSize: "13px",
  fontWeight: 500,
});

export const tagsSection = style({
  marginTop: "24px",
});

export const sectionTitle = style({
  margin: "0 0 12px 0",
  fontSize: "14px",
  fontWeight: 600,
  color: vars.color.textSecondary,
  textTransform: "uppercase",
  letterSpacing: "0.5px",
});

export const emptyMessage = style({
  margin: 0,
  padding: "32px",
  textAlign: "center",
  color: vars.color.textTertiary,
  fontSize: "14px",
});

export const tagsList = style({
  display: "flex",
  flexWrap: "wrap",
  gap: "8px",
});

export const tagItem = style({
  display: "flex",
  alignItems: "center",
  gap: "8px",
  padding: "8px 12px",
  background: vars.color.surfaceMuted,
  border: `1px solid ${vars.color.borderMuted}`,
  borderRadius: "6px",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  selectors: {
    "&:hover": {
      background: vars.color.hoverBackground,
      borderColor: vars.color.borderStrong,
    },
  },
});

export const tagText = style({
  fontSize: "14px",
  color: vars.color.textPrimary,
  fontWeight: 500,
});

/** Unclassified row (ux.md Surface 2): dashed border, muted — no remove button rendered. */
export const tagItemUnclassified = style({
  border: `1px dashed ${vars.color.borderMuted}`,
  background: "transparent",
});

export const unclassifiedCaption = style({
  fontSize: "12px",
  color: vars.color.textTertiary,
  fontStyle: "italic",
});

/** Expanded row shown while a rule-provenance tag's removal is pending confirmation (Surface 3). */
export const tagItemConfirming = style({
  flexDirection: "column",
  alignItems: "flex-start",
  gap: "8px",
  width: "100%",
});

export const confirmCaption = style({
  fontSize: "13px",
  color: vars.color.textSecondary,
});

export const keepButton = style({
  padding: "4px 12px",
  background: vars.color.surfaceSubtle,
  color: vars.color.textPrimary,
  border: `1px solid ${vars.color.borderMuted}`,
  borderRadius: "6px",
  fontSize: "13px",
  fontWeight: 600,
  cursor: "pointer",
});

export const removeAnywayButton = style({
  padding: "4px 12px",
  background: vars.color.errorBg,
  color: vars.color.errorText,
  border: `1px solid ${vars.color.error}`,
  borderRadius: "6px",
  fontSize: "13px",
  fontWeight: 600,
  cursor: "pointer",
});

export const removeButton = style({
  padding: 0,
  width: "20px",
  height: "20px",
  background: vars.color.errorBg,
  color: vars.color.errorText,
  border: "none",
  borderRadius: "50%",
  fontSize: "20px",
  lineHeight: 1,
  cursor: "pointer",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  selectors: {
    "&:hover": {
      background: vars.color.error,
      transform: "scale(1.1)",
    },
    "&:active": {
      transform: "scale(0.95)",
    },
  },
});

export const footer = style({
  padding: "16px 24px",
  borderTop: `1px solid ${vars.color.modalBorder}`,
  display: "flex",
  justifyContent: "flex-end",
  gap: "12px",
});

export const cancelButton = style({
  padding: "10px 24px",
  background: vars.color.surfaceSubtle,
  color: vars.color.textPrimary,
  border: `1px solid ${vars.color.borderMuted}`,
  borderRadius: "6px",
  fontSize: "14px",
  fontWeight: 600,
  cursor: "pointer",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  selectors: {
    "&:hover": {
      background: vars.color.hoverBackground,
      borderColor: vars.color.borderStrong,
    },
  },
});

export const saveButton = style({
  padding: "10px 24px",
  background: vars.color.primary,
  color: "white",
  border: "none",
  borderRadius: "6px",
  fontSize: "14px",
  fontWeight: 600,
  cursor: "pointer",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  selectors: {
    "&:hover": {
      background: vars.color.primaryHover,
      transform: "translateY(-1px)",
    },
    "&:active": {
      transform: "translateY(0)",
    },
  },
});
