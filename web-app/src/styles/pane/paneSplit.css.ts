import { style } from "@vanilla-extract/css";
import { recipe } from "@vanilla-extract/recipes";
import { vars, breakpoints } from "@/styles/theme.css";
import { SHORT_LANDSCAPE } from "@/styles/shortTouch";

// PaneSplitRenderer hides ResizeHandle below breakpoints.inner (900px, its isNarrow
// check) — the horizontal-split override below must trigger at the same width or a
// split created at a non-0.5 ratio (paneReducer.ts/paneUtils.ts default new splits to
// 0.35/0.28) renders lopsided on mobile with no drag handle left to fix it.
const narrowMediaQuery = `(max-width: ${parseInt(breakpoints.inner, 10) - 1}px), ${SHORT_LANDSCAPE}`;

/**
 * Split container: CSS grid with a ratio-driven first column/row and a 6px handle column/row.
 * --split-ratio is set as an inline style at runtime (CSS custom property bridge).
 */
export const splitContainer = recipe({
  base: {
    display: "grid",
    width: "100%",
    height: "100%",
    overflow: "hidden",
  },
  variants: {
    direction: {
      vertical: {
        // left | handle | right
        gridTemplateColumns: "calc(var(--split-ratio, 0.5) * 100%) 6px 1fr",
        gridTemplateRows: "100%",
        "@media": {
          [`(max-width: ${breakpoints.md})`]: {
            // On mobile, vertical (side-by-side) splits stack vertically
            gridTemplateColumns: "1fr",
            gridTemplateRows: "var(--split-ratio-fr, 1fr) 6px 1fr",
          },
        },
      },
      horizontal: {
        // top | handle | bottom
        gridTemplateColumns: "100%",
        gridTemplateRows: "calc(var(--split-ratio, 0.5) * 100%) 6px 1fr",
        "@media": {
          [narrowMediaQuery]: {
            // ResizeHandle is hidden below this width, so force 50/50 instead of
            // trusting whatever ratio the split happened to be created with.
            gridTemplateRows: "1fr 6px 1fr",
          },
        },
      },
    },
  },
});

export const leafContainer = recipe({
  base: {
    display: "flex",
    flexDirection: "column",
    overflow: "hidden",
    minWidth: 0,
    minHeight: 0,
    height: "100%",
    position: "relative",
    background: vars.color.background,
    outline: "2px solid transparent",
    outlineOffset: "-2px",
    transition: "outline-color 120ms ease",
    selectors: {
      "&[data-drop-active='true']": { outline: `2px dashed ${vars.color.primary}`, background: vars.color.hoverBackground },
    },
  },
  variants: {
    focused: {
      true: {
        outline: `2px solid ${vars.color.primary}`,
      },
      false: {
        outline: "2px solid transparent",
      },
    },
  },
  defaultVariants: { focused: false },
});

export const leafZoomed = style({
  position: "absolute",
  inset: 0,
  // eslint-disable-next-line no-restricted-syntax -- local stacking inside the pane, not a global layer
  zIndex: 10,
  background: vars.color.background,
});

export const emptyPaneSlot = style({
  display: "flex",
  flex: 1,
  flexDirection: "column",
  alignItems: "center",
  justifyContent: "center",
  gap: vars.space["2"],
  color: vars.color.textMuted,
  fontStyle: "italic",
  fontSize: vars.fontSize.sm,
  fontFamily: vars.font.sans,
  padding: vars.space["4"],
  textAlign: "center",
  background: vars.color.cardBackground,
});

export const paneBody = style({
  flex: 1,
  overflow: "hidden",
  minHeight: 0,
  display: "flex",
  flexDirection: "column",
});

export const sessionListScroll = style({
  flex: 1,
  overflowY: "auto",
  minHeight: 0,
  paddingRight: "var(--tray-clearance, 0px)",
  paddingLeft: "var(--tray-clearance-left, 0px)",
});

export const resetLayoutBar = style({
  display: "flex",
  justifyContent: "flex-end",
  gap: vars.space["1"],
  padding: `2px ${vars.space["1"]}`,
  flexShrink: 0,
  background: "transparent",
});

export const resetLayoutButton = style({
  fontSize: vars.fontSize.xs,
  padding: `2px ${vars.space["1"]}`,
  background: "transparent",
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.sm,
  cursor: "pointer",
  color: vars.color.textMuted,
});

export const viewModeToggleBar = style({
  display: "flex",
  justifyContent: "flex-end",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} ${vars.space["1"]} 0`,
  flexShrink: 0,
});

export const viewModeToggleButton = recipe({
  base: {
    fontSize: vars.fontSize.xs,
    padding: `2px ${vars.space["2"]}`,
    background: "transparent",
    border: `1px solid ${vars.color.borderColor}`,
    borderRadius: vars.radii.sm,
    cursor: "pointer",
    color: vars.color.textMuted,
    minHeight: "28px",
  },
  variants: {
    active: {
      // primary/primaryText (not accentBg/accentText) -- every theme verifies this specific
      // pairing for WCAG AA contrast (see the "#fff on #6366f1 = 4.46:1 fails" comments next
      // to each theme's `primary` value in theme.css.ts); accentText is documented there as
      // "unchanged from pre-fix behavior... not in scope" for the exact contrast class this
      // button hit in CI (axe: 3.84:1 against composited accentBg, needs 4.5:1).
      true: {
        background: vars.color.primary,
        color: vars.color.primaryText,
        borderColor: vars.color.primary,
      },
      false: {},
    },
  },
});

export const rendererRoot = style({
  display: "flex",
  flexDirection: "column",
  flex: 1,
  overflow: "hidden",
  minHeight: 0,
});

export const rendererContent = style({
  flex: 1,
  overflow: "hidden",
  minHeight: 0,
  position: "relative",
});
