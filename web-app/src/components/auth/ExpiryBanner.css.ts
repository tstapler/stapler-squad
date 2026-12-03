import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

// The banner never slides in or fades, so reduced-motion needs no special case.

// warningText, not primary: primary on warningBg is 2.98:1 in the dark theme (< 3:1).
const focusRing = { outline: `2px solid ${vars.color.warningText}`, outlineOffset: "2px" };

export const banner = style({
  flexShrink: 0,
  boxSizing: "border-box",
  width: "100%",
  padding: "0.5rem 1rem",
  display: "flex",
  flexDirection: "column",
  gap: "0.5rem",
  background: vars.color.warningBg,
  color: vars.color.warningText,
  borderBottom: `1px solid ${vars.color.warningText}`,
  fontSize: "0.9rem",
});

export const headline = style({
  display: "flex",
  alignItems: "center",
  flexWrap: "wrap",
  gap: "0.5rem 0.75rem",
});

export const message = style({ margin: 0, flex: "1 1 14rem" });

export const messageImminent = style({ fontWeight: 700 });

export const actions = style({ display: "flex", flexWrap: "wrap", gap: "0.5rem" });

export const bannerButton = style({
  minHeight: "44px",
  padding: "0.4rem 0.9rem",
  background: "transparent",
  color: vars.color.warningText,
  border: `1px solid ${vars.color.warningText}`,
  borderRadius: "6px",
  font: "inherit",
  fontWeight: 600,
  cursor: "pointer",
  selectors: { "&:focus-visible": focusRing },
});

export const commandPanel = style({
  display: "flex",
  flexDirection: "column",
  gap: "0.5rem",
  padding: "0.75rem",
  background: vars.color.cardBackground,
  color: vars.color.textPrimary,
  borderRadius: "6px",
  maxWidth: "40rem",
});
