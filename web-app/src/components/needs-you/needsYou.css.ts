import { globalStyle, style, styleVariants } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

const phone = "screen and (max-width: 700px)";
const column = { display: "flex", flexDirection: "column" } as const;
const muted = { fontSize: vars.fontSize.sm, color: vars.color.textSecondary, overflowWrap: "anywhere" } as const;

export const cards = style({ ...column, gap: vars.space["3"], padding: vars.space["3"], minWidth: 0, color: vars.color.textPrimary });
export const heading = style({ margin: 0, fontSize: vars.fontSize.lg });
export const empty = style({ margin: 0, padding: vars.space["6"], textAlign: "center", color: vars.color.textSecondary });
export const card = style({
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.lg,
  background: vars.color.cardBackground,
});
export const cardBody = style({ ...column, gap: vars.space["3"], padding: vars.space["3"], minWidth: 0 });

export const entryButton = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  width: "100%",
  minHeight: "60px",
  padding: vars.space["3"],
  textAlign: "left",
  border: "none",
  background: "transparent",
  color: vars.color.textPrimary,
  cursor: "pointer",
  font: "inherit",
  selectors: { '&[aria-current="true"]': { background: vars.color.accentBg } },
});
export const entryText = style({ ...column, flex: 1, minWidth: 0, overflowWrap: "anywhere" });
export const tag = style({
  whiteSpace: "nowrap",
  fontSize: vars.fontSize.xs,
  fontWeight: 600,
  padding: `0 ${vars.space["2"]}`,
  borderRadius: vars.radii.sm,
  background: vars.color.accentBg,
  color: vars.color.accentText,
  // A selected choice already has this tint; stacking a second drops the label below 4.5:1.
  selectors: { '[aria-pressed="true"] &': { background: "transparent" } },
});

export const question = style({
  ...column,
  gap: vars.space["2"],
  minWidth: 0,
  paddingBottom: vars.space["3"],
  borderBottom: `1px solid ${vars.color.borderColor}`,
});
export const prompt = style({ margin: 0, fontWeight: 600, overflowWrap: "anywhere" });
export const why = style(muted);
export const evidence = style({ ...muted, margin: 0, paddingLeft: vars.space["2"], borderLeft: `3px solid ${vars.color.borderColor}` });
export const choice = style({
  ...column,
  alignItems: "flex-start",
  gap: vars.space["1"],
  minHeight: "44px",
  padding: vars.space["2"],
  textAlign: "left",
  font: "inherit",
  color: vars.color.textPrimary,
  background: vars.color.background,
  border: `1px solid ${vars.color.borderStrong}`,
  borderRadius: vars.radii.md,
  cursor: "pointer",
  overflowWrap: "anywhere",
  selectors: {
    '&[aria-pressed="true"]': {
      borderColor: vars.color.primary,
      background: vars.color.accentBg,
      boxShadow: `inset 0 0 0 2px ${vars.color.primary}`,
    },
  },
  // A tint is not a signal in forced-colors mode; the system highlight is.
  "@media": { "(forced-colors: active)": { selectors: { '&[aria-pressed="true"]': { background: "Highlight", color: "HighlightText" } } } },
});
export const choiceLabel = style({ display: "flex", flexWrap: "wrap", gap: vars.space["2"], fontWeight: 600 });
export const effect = style(muted);
export const textLabel = style(muted);
export const textarea = style({
  width: "100%",
  boxSizing: "border-box",
  minHeight: "44px",
  padding: vars.space["2"],
  fontSize: "16px", // stops iOS Safari zooming the page on focus
  fontFamily: "inherit",
  color: vars.color.inputText,
  background: vars.color.inputBackground,
  border: `1px solid ${vars.color.inputBorder}`,
  borderRadius: vars.radii.md,
  resize: "vertical",
});
export const hint = style({
  margin: 0,
  padding: vars.space["2"],
  fontSize: vars.fontSize.sm,
  borderRadius: vars.radii.sm,
  background: vars.color.warningBg,
  color: vars.color.warningText,
});

const footer = {
  ...column,
  gap: vars.space["2"],
  padding: vars.space["3"],
  background: vars.color.cardBackground,
  borderTop: `1px solid ${vars.color.borderStrong}`,
} as const;
// Sticky would sit behind an open soft keyboard (the layout viewport keeps its height), so it then scrolls with the page.
export const cardFooter = style({
  ...footer,
  position: "sticky",
  bottom: 0,
  borderRadius: `0 0 ${vars.radii.lg} ${vars.radii.lg}`,
  selectors: { ':root[data-vkb="1"] &': { position: "static" } },
});
export const paneFooter = style({ ...footer, flexShrink: 0 });
export const plan = style({ ...muted, margin: 0, selectors: { ':root[data-vkb="1"] &': { fontSize: vars.fontSize.xs } } });
export const footerRow = style({ display: "flex", flexWrap: "wrap", gap: vars.space["2"], justifyContent: "flex-end" });

export const button = style({
  minHeight: "44px",
  minWidth: "44px",
  padding: `0 ${vars.space["3"]}`,
  font: "inherit",
  color: vars.color.textPrimary,
  background: vars.color.background,
  border: `1px solid ${vars.color.borderStrong}`,
  borderRadius: vars.radii.md,
  cursor: "pointer",
  selectors: { "&:disabled": { opacity: 0.5, cursor: "default" } },
});
export const primary = style([
  button,
  {
    fontWeight: 600,
    background: vars.color.primary,
    borderColor: vars.color.primary,
    color: vars.color.onPrimaryFill,
    selectors: { '&[aria-disabled="true"]': { opacity: 0.55, cursor: "not-allowed" } },
  },
]);

export const results = style({ ...column, gap: vars.space["2"], margin: 0, padding: 0, listStyle: "none" });
export const result = style({ display: "flex", gap: vars.space["2"], alignItems: "flex-start" });
export const resultText = style({ ...column, minWidth: 0, overflowWrap: "anywhere" });
const toneBase = style([tag, { minWidth: "72px", textAlign: "center" }]);
export const tone = styleVariants({
  ok: [toneBase, { background: vars.color.successBg, color: vars.color.successText }],
  warn: [toneBase, { background: vars.color.warningBg, color: vars.color.warningText }],
  error: [toneBase, { background: vars.color.errorBg, color: vars.color.errorText }],
});
// Out of flow while empty, so it adds no flex gap; display:none would drop the live region.
export const live = style({ selectors: { "&:empty": { position: "absolute" } } });
export const mirrored = style({ ...column, gap: vars.space["3"], margin: 0, padding: 0, listStyle: "none" });

export const context = style({ ...column, gap: vars.space["2"], minWidth: 0, fontSize: vars.fontSize.sm });
export const links = style({ display: "flex", flexWrap: "wrap", gap: vars.space["3"] });
export const link = style({
  color: vars.color.accentText,
  overflowWrap: "anywhere",
  "@media": { "(pointer: coarse)": { display: "inline-flex", alignItems: "center", minHeight: "44px", minWidth: "44px" } },
});
export const markdown = style({ overflowWrap: "anywhere", overflowX: "auto" });
export const details = style({ border: `1px solid ${vars.color.borderColor}`, borderRadius: vars.radii.md });
export const summary = style({ minHeight: "44px", padding: vars.space["3"], boxSizing: "border-box", cursor: "pointer" });
export const diff = style({ margin: 0, fontFamily: vars.font.mono, fontSize: vars.fontSize.xs, overflow: "auto", maxHeight: "320px" });
export const diffLine = style({ display: "block", minWidth: "max-content", minHeight: "1.4em", padding: `0 ${vars.space["2"]}` });
export const diffAdd = style([diffLine, { background: vars.color.successBg, color: vars.color.successText }]);
export const diffDel = style([diffLine, { background: vars.color.errorBg, color: vars.color.errorText }]);

export const split = style({
  display: "flex",
  height: "100%",
  minHeight: 0,
  minWidth: 0,
  color: vars.color.textPrimary,
  background: vars.color.background,
});
export const list = style({
  width: "340px",
  flexShrink: 0,
  overflowY: "auto",
  borderRight: `1px solid ${vars.color.borderColor}`,
  "@media": { [phone]: { width: "100%", border: "none" } },
});
export const pane = style({ ...column, flex: 1, minWidth: 0, minHeight: 0 });
globalStyle(`${split}[data-detail="false"] ${pane}`, { "@media": { [phone]: { display: "none" } } });
globalStyle(`${split}[data-detail="true"] ${list}`, { "@media": { [phone]: { display: "none" } } });
globalStyle(`${list} > h2`, { padding: vars.space["3"] });
export const paneHeader = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  padding: vars.space["2"],
  borderBottom: `1px solid ${vars.color.borderColor}`,
  flexShrink: 0,
});
export const paneTitle = style({
  flex: 1,
  minWidth: 0,
  margin: 0,
  fontSize: vars.fontSize.base,
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
});
export const back = style([button, { display: "none", "@media": { [phone]: { display: "inline-block" } } }]);
// Questions left, context right; on a phone the context comes first.
export const paneScroll = style({
  flex: 1,
  minHeight: 0,
  overflowY: "auto",
  display: "grid",
  gridTemplateColumns: "minmax(0, 1fr) minmax(0, 0.8fr)",
  gridTemplateAreas: '"questions context"',
  alignItems: "start",
  gap: vars.space["4"],
  padding: vars.space["3"],
  "@media": { [phone]: { ...column, alignItems: "stretch" } },
});
export const paneQuestions = style({ ...column, gap: vars.space["3"], minWidth: 0, gridArea: "questions" });
export const aside = style({ minWidth: 0, gridArea: "context", "@media": { [phone]: { flexShrink: 0 } } });

// The dense layout's full-screen lane: the split view fills what the close row leaves.
export const overlay = style({ ...column, overflow: "hidden", padding: 0 });
export const overlayBar = style({ display: "flex", justifyContent: "flex-end", padding: vars.space["2"], flexShrink: 0 });
export const overlayBody = style({ flex: 1, minHeight: 0, overflowY: "auto" });

// The legacy layout: the cards scroll on their own so the queue below keeps its room.
export const inPage = style({ flexShrink: 0, maxHeight: "calc(var(--viewport-height, 100dvh) * 0.55)", overflowY: "auto" });
