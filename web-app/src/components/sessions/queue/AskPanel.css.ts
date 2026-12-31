import { globalStyle, style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { SHORT_LANDSCAPE } from "@/styles/shortTouch";

// A short touch screen (320x568, landscape) has no room for a tall ask above thumb-sized terminal controls.
const SHORT_TOUCH = "(pointer: coarse) and (max-height: 640px)";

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
  "@media": { [SHORT_TOUCH]: { gap: "2px", padding: "4px 12px" } },
  // Soft keyboard open: the terminal needs the height, so the ask shrinks to its meta line and one line of text.
  selectors: { ':root[data-vkb="1"] &': { gap: "2px", padding: "4px 12px" } },
});

// On its side the ask is one line: meta, text and "More" next to each other, until "More" is pressed.
globalStyle(panel, { "@media": { [SHORT_LANDSCAPE]: { flexDirection: "row", alignItems: "center", gap: "8px" } } });
globalStyle(`${panel}[data-expanded="true"]`, { "@media": { [SHORT_LANDSCAPE]: { flexDirection: "column", alignItems: "stretch" } } });

export const panelFill = style([panel, {
  flex: 1, maxHeight: "none", minHeight: 0,
  "@media": { [SHORT_LANDSCAPE]: { flexDirection: "column", alignItems: "stretch" } },
}]);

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

export const heading = style({
  margin: 0, fontSize: vars.fontSize.sm, fontWeight: vars.fontWeight.semibold, color: vars.color.textSecondary,
  "@media": { [SHORT_TOUCH]: { display: "none" } },
  selectors: { ':root[data-vkb="1"] &': { display: "none" } },
});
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

// Phone: the ask is clamped to three lines and the directory/branch rows fold away until "More" is pressed, so the
// terminal gets the height. At 900 px and up the pane has room and nothing is clamped, unless the screen is short.
const NARROW = `(max-width: 899px), ${SHORT_LANDSCAPE}`;
export const textClamped = style({
  "@media": {
    [NARROW]: { display: "-webkit-box", WebkitBoxOrient: "vertical", WebkitLineClamp: 3, overflow: "hidden" },
    // A short phone (320x568) keeps two lines so the terminal is not squeezed to a sliver.
    "(max-width: 899px) and (max-height: 640px)": { WebkitLineClamp: 2 },
    [SHORT_TOUCH]: { WebkitLineClamp: 1 },
  },
  selectors: { ':root[data-vkb="1"] &': { WebkitLineClamp: 1, fontSize: vars.fontSize.base } },
});
export const detailsFolded = style({ "@media": { [NARROW]: { display: "none" } } });
export const moreButton = style({
  alignSelf: "flex-start",
  minHeight: "44px",
  padding: "0 4px",
  font: "inherit",
  fontSize: vars.fontSize.sm,
  // accentText, not primary: primary is 4.32:1 (light) and 3.28:1 (clean) on cardBackground.
  color: vars.color.accentText,
  background: "none",
  border: "none",
  cursor: "pointer",
  selectors: { ':root[data-vkb="1"] &': { display: "none" } },
  "@media": { "(min-width: 900px)": { display: "none" }, [SHORT_LANDSCAPE]: { display: "block" } },
});
