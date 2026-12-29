import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { badgeBase } from "@/styles/collapsibleSection.css";

export {
  section,
  sectionHeader,
  chevron,
  chevronExpanded,
  sectionTitle,
} from "@/styles/collapsibleSection.css";

export const badge = style([badgeBase, { marginLeft: vars.space["2"] }]);

export const empty = style({
  padding: `${vars.space["4"]} ${vars.space["4"]}`,
  color: vars.color.textMuted,
  fontSize: vars.fontSize.sm,
});

export const authError = style({
  padding: `${vars.space["3"]} ${vars.space["4"]}`,
  color: vars.color.warningText,
  background: vars.color.warningBg,
  border: `1px solid ${vars.color.warning}`,
  borderRadius: vars.radii.md,
  fontSize: vars.fontSize.sm,
  marginLeft: vars.space["4"],
});

export const authBanner = style({
  display: "flex",
  flexDirection: "column",
  gap: vars.space["3"],
  padding: `${vars.space["3"]} ${vars.space["4"]}`,
  background: vars.color.warningBg,
  border: `1px solid ${vars.color.warning}`,
  borderRadius: vars.radii.md,
  marginLeft: vars.space["4"],
});

export const authBannerText = style({
  fontSize: vars.fontSize.sm,
  color: vars.color.warningText,
});

export const authBannerSuccess = style({
  display: "flex",
  alignItems: "center",
  padding: `${vars.space["3"]} ${vars.space["4"]}`,
  background: vars.color.successBg,
  border: `1px solid ${vars.color.success}`,
  borderRadius: vars.radii.md,
  marginLeft: vars.space["4"],
  fontSize: vars.fontSize.sm,
  color: vars.color.success,
  fontWeight: 600,
});

export const connectButton = style({
  padding: `${vars.space["2"]} ${vars.space["3"]}`,
  background: vars.color.primary,
  color: vars.color.textInverse,
  border: "none",
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.sm,
  fontWeight: 600,
  cursor: "pointer",
  alignSelf: "flex-start",
  ":hover": {
    background: vars.color.primaryHover,
  },
});

export const cancelButton = style({
  padding: `${vars.space["1"]} ${vars.space["3"]}`,
  background: "transparent",
  color: vars.color.textMuted,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.xs,
  cursor: "pointer",
  ":hover": {
    borderColor: vars.color.borderHover,
    color: vars.color.textSecondary,
  },
});

export const deviceFlowCard = style({
  display: "flex",
  flexDirection: "column",
  gap: vars.space["3"],
  padding: `${vars.space["4"]} ${vars.space["4"]}`,
  background: vars.color.cardBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.md,
  marginLeft: vars.space["4"],
});

export const deviceFlowInstructions = style({
  fontSize: vars.fontSize.sm,
  color: vars.color.textSecondary,
  margin: 0,
});

export const deviceFlowRow = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["4"],
  flexWrap: "wrap",
});

export const verificationLink = style({
  fontSize: vars.fontSize.sm,
  color: vars.color.primary,
  textDecoration: "none",
  ":hover": {
    textDecoration: "underline",
  },
});

export const userCode = style({
  fontFamily: vars.font.mono,
  fontSize: vars.fontSize.base,
  fontWeight: 700,
  letterSpacing: "0.2em",
  color: vars.color.textPrimary,
  background: vars.color.surfaceSubtle,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.sm,
  padding: `${vars.space["1"]} ${vars.space["3"]}`,
});

export const pollingIndicator = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  fontStyle: "italic",
});

// --- Account management ---

export const accountsRow = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  flexWrap: "wrap",
  padding: `${vars.space["1"]} ${vars.space["4"]}`,
});

export const accountChip = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `2px ${vars.space["2"]}`,
  background: vars.color.accentBg,
  border: `1px solid ${vars.color.inputFocusBorder}`,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.xs,
  color: vars.color.inputFocusBorder,
  fontFamily: vars.font.mono,
  whiteSpace: "nowrap",
});

export const accountChipEnv = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `2px ${vars.space["2"]}`,
  background: vars.color.surfaceSubtle,
  border: `1px solid ${vars.color.borderMuted}`,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  fontFamily: vars.font.mono,
  whiteSpace: "nowrap",
});

export const hostBadge = style({
  fontSize: "0.85em",
  opacity: 0.7,
});

export const hostInput = style({
  padding: `2px ${vars.space["2"]}`,
  border: `1px solid ${vars.color.borderMuted}`,
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.xs,
  fontFamily: vars.font.mono,
  background: vars.color.surfaceSubtle,
  color: vars.color.textSecondary,
});

export const disconnectAccountButton = style({
  display: "inline-flex",
  alignItems: "center",
  justifyContent: "center",
  background: "transparent",
  border: "none",
  color: "inherit",
  cursor: "pointer",
  padding: 0,
  lineHeight: 1,
  fontSize: vars.fontSize.xs,
  opacity: 0.6,
  ":hover": {
    opacity: 1,
  },
});

export const addAccountButton = style({
  padding: `2px ${vars.space["2"]}`,
  background: "transparent",
  border: `1px dashed ${vars.color.borderMuted}`,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  cursor: "pointer",
  whiteSpace: "nowrap",
  ":hover": {
    borderColor: vars.color.primary,
    color: vars.color.primary,
  },
});

export const cliImportSection = style({
  display: "flex",
  flexDirection: "column",
  gap: vars.space["1"],
  padding: `${vars.space["2"]} 0`,
});

export const cliImportLabel = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
});

export const cliImportHostList = style({
  display: "flex",
  flexWrap: "wrap",
  gap: vars.space["2"],
});

export const cliImportHostButton = style({
  padding: `2px ${vars.space["2"]}`,
  background: vars.color.accentBg,
  border: `1px solid ${vars.color.inputFocusBorder}`,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.xs,
  color: vars.color.inputFocusBorder,
  cursor: "pointer",
  whiteSpace: "nowrap",
  selectors: {
    "&:disabled": {
      opacity: 0.6,
      cursor: "default",
    },
  },
});

export const cliImportDivider = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  opacity: 0.7,
});

// --- Stats bar ---

export const statsBar = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["4"],
  padding: `${vars.space["1"]} ${vars.space["4"]}`,
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
});

export const statItem = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["1"],
});

export const statCount = style({
  fontWeight: 700,
  color: vars.color.textSecondary,
});

export const statCountWarning = style({
  fontWeight: 700,
  color: vars.color.warningText,
});

export const statCountError = style({
  fontWeight: 700,
  color: vars.color.errorText,
});

// --- Repo groups ---

// --- Filter / sort toolbar ---

export const filterBar = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  flexWrap: "wrap",
  padding: `${vars.space["1"]} ${vars.space["4"]}`,
  borderBottom: `1px solid ${vars.color.borderSubtle}`,
  marginBottom: vars.space["1"],
});

export const filterChipGroup = style({
  display: "flex",
  alignItems: "center",
  flexWrap: "wrap",
  gap: vars.space["1"],
});

const filterChipBase = style({
  minHeight: "44px",
  padding: `2px ${vars.space["2"]}`,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.xs,
  fontWeight: 500,
  cursor: "pointer",
  border: `1px solid ${vars.color.borderMuted}`,
  background: "transparent",
  color: vars.color.textMuted,
  whiteSpace: "nowrap",
  lineHeight: 1.6,
  ":hover": {
    borderColor: vars.color.borderHover,
    color: vars.color.textSecondary,
  },
});

export const filterChip = style([filterChipBase, {}]);

export const filterChipActive = style([
  filterChipBase,
  {
    background: vars.color.accentBg,
    borderColor: vars.color.inputFocusBorder,
    color: vars.color.inputFocusBorder,
    fontWeight: 600,
  },
]);

export const sortGroup = style({
  display: "flex",
  alignItems: "center",
  flexWrap: "wrap",
  gap: vars.space["1"],
  marginLeft: "auto",
});

export const sortLabel = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  whiteSpace: "nowrap",
});

export const sortSelect = style({
  minHeight: "44px",
  padding: `2px ${vars.space["2"]}`,
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.xs,
  border: `1px solid ${vars.color.borderMuted}`,
  background: vars.color.cardBackground,
  color: vars.color.textSecondary,
  cursor: "pointer",
  outline: "none",
  ":hover": {
    borderColor: vars.color.borderHover,
  },
  ":focus-visible": {
    boxShadow: `0 0 0 2px ${vars.color.inputFocusBorder}`,
  },
});

export const searchInput = style({
  minHeight: "44px",
  maxWidth: "100%",
  padding: `2px ${vars.space["3"]}`,
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.xs,
  border: `1px solid ${vars.color.borderMuted}`,
  background: vars.color.inputBackground,
  color: vars.color.textPrimary,
  outline: "none",
  width: "140px",
  "::placeholder": {
    color: vars.color.textMuted,
  },
  ":focus": {
    borderColor: vars.color.inputFocusBorder,
    width: "200px",
    transition: "width 0.2s",
  },
});

// --- Add account panel (tab switcher) ---

export const addAccountPanel = style({
  display: "flex",
  flexDirection: "column",
  gap: vars.space["2"],
  marginLeft: vars.space["4"],
});

export const authTabs = style({
  display: "flex",
  // Wraps so both tabs stay reachable at 320px with WCAG 1.4.12 text spacing.
  flexWrap: "wrap",
  alignItems: "center",
  gap: vars.space["1"],
});

const authTabBase = style({
  padding: `${vars.space["1"]} ${vars.space["3"]}`,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.xs,
  fontWeight: 500,
  cursor: "pointer",
  border: `1px solid ${vars.color.borderMuted}`,
  background: "transparent",
  color: vars.color.textMuted,
  whiteSpace: "nowrap",
  ":hover": {
    borderColor: vars.color.borderHover,
    color: vars.color.textSecondary,
  },
});

export const authTab = style([authTabBase, {}]);

export const authTabActive = style([
  authTabBase,
  {
    background: vars.color.accentBg,
    borderColor: vars.color.inputFocusBorder,
    color: vars.color.inputFocusBorder,
    fontWeight: 600,
  },
]);

// --- Session action buttons ---


export const attentionNote = style({
  margin: `0 ${vars.space["3"]} ${vars.space["2"]}`,
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
});

// --- PRs panel header, banners, empty states ---

export const panelHeader = style({
  display: "flex",
  alignItems: "center",
  flexWrap: "wrap",
  gap: vars.space["3"],
  padding: `${vars.space["2"]} ${vars.space["4"]}`,
});

export const panelHeading = style({
  margin: 0,
  fontSize: vars.fontSize.sm,
  fontWeight: 600,
  color: vars.color.textPrimary,
  ":focus-visible": { outline: `2px solid ${vars.color.inputFocusBorder}`, outlineOffset: "2px" },
});

export const freshness = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  marginLeft: "auto",
  minWidth: 0,
  overflowWrap: "anywhere",
});

export const panelButton = style({
  minHeight: "44px",
  padding: `${vars.space["1"]} ${vars.space["3"]}`,
  background: "transparent",
  color: vars.color.textSecondary,
  border: `1px solid ${vars.color.borderMuted}`,
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.xs,
  fontWeight: 600,
  cursor: "pointer",
  selectors: {
    '&[aria-disabled="true"]': { cursor: "progress", opacity: 0.7 },
  },
  ":focus-visible": { outline: `2px solid ${vars.color.inputFocusBorder}`, outlineOffset: "2px" },
});

export const banner = style({
  display: "flex",
  alignItems: "center",
  flexWrap: "wrap",
  gap: vars.space["2"],
  margin: `${vars.space["1"]} ${vars.space["4"]}`,
  padding: `${vars.space["2"]} ${vars.space["3"]}`,
  borderRadius: vars.radii.md,
  fontSize: vars.fontSize.sm,
  color: vars.color.warningText,
  background: vars.color.warningBg,
  border: `1px solid ${vars.color.warning}`,
  overflowWrap: "anywhere",
});

export const bannerError = style({
  color: vars.color.errorText,
  background: vars.color.errorBg,
  border: `1px solid ${vars.color.error}`,
});

export const emptyState = style({
  display: "flex",
  alignItems: "center",
  flexWrap: "wrap",
  gap: vars.space["3"],
  padding: `${vars.space["4"]} ${vars.space["4"]}`,
  color: vars.color.textSecondary,
  fontSize: vars.fontSize.sm,
});
