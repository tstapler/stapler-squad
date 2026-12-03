import { style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";

const mono = "'Monaco', 'Menlo', 'Ubuntu Mono', 'Consolas', 'source-code-pro', monospace";
const tint = (color: string, pct: number) => `color-mix(in srgb, ${color} ${pct}%, transparent)`;

export const root = style({
  display: "flex",
  flexDirection: "column",
  flex: 1,
  minHeight: 0,
  background: vars.color.terminalBackground,
  color: vars.color.terminalForeground,
  fontFamily: mono,
});

export const body = style({ display: "flex", flex: 1, minHeight: 0 });

export const content = style({ flex: 1, minWidth: 0, overflow: "auto" });

// ---- Sidebar ----

export const sidebar = style({
  position: "relative",
  display: "flex",
  flexDirection: "column",
  flexShrink: 0,
  minHeight: 0,
  background: vars.color.terminalHeaderBg,
  borderRight: `1px solid ${vars.color.terminalBorder}`,
});

export const sidebarHead = style({
  display: "flex",
  flexDirection: "column",
  gap: "0.4rem",
  padding: "0.5rem",
  borderBottom: `1px solid ${vars.color.terminalBorder}`,
});

export const filterInput = style({
  width: "100%",
  padding: "0.3rem 0.5rem",
  background: vars.color.terminalBackground,
  color: vars.color.terminalForeground,
  border: `1px solid ${vars.color.terminalBorder}`,
  borderRadius: "4px",
  fontSize: "0.8rem",
  fontFamily: "inherit",
  selectors: { "&:focus-visible": { outline: `2px solid ${vars.color.primary}`, outlineOffset: "-1px" } },
});

export const progress = style({ fontSize: "0.75rem", color: vars.color.terminalTextMuted });

export const progressBar = style({
  height: "3px",
  borderRadius: "2px",
  background: vars.color.terminalHoverBg,
  overflow: "hidden",
});

export const progressFill = style({ height: "100%", background: vars.color.success });

export const treeScroll = style({ flex: 1, overflowY: "auto", minHeight: 0, padding: "0.25rem 0" });

export const treeRow = style({
  display: "flex",
  alignItems: "center",
  gap: "0.4rem",
  width: "100%",
  padding: "0.25rem 0.5rem",
  background: "transparent",
  border: "none",
  borderLeft: "3px solid transparent",
  color: vars.color.terminalForeground,
  fontSize: "0.8rem",
  fontFamily: "inherit",
  textAlign: "left",
  cursor: "pointer",
  selectors: {
    "&:hover": { background: vars.color.terminalHoverBg },
    "&:focus-visible": { outline: `2px solid ${vars.color.primary}`, outlineOffset: "-2px" },
  },
});

export const treeRowActive = style({ background: vars.color.terminalHoverBg, borderLeftColor: vars.color.primary });

export const treeName = style({ flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" });

export const treeDir = style({ color: vars.color.terminalTextMuted });

export const treeStats = style({ display: "flex", gap: "0.3rem", fontSize: "0.7rem", flexShrink: 0 });

export const treeViewed = style({ opacity: 0.55 });

export const noMatches = style({ padding: "0.75rem", fontSize: "0.8rem", color: vars.color.terminalTextMuted });

export const resizer = style({
  position: "absolute",
  top: 0,
  right: "-3px",
  bottom: 0,
  width: "6px",
  cursor: "col-resize",
  touchAction: "none",
  zIndex: zIndex.raised,
  selectors: {
    "&:hover, &:focus-visible": { background: vars.color.primary, outline: "none" },
  },
});

// ---- Status markers ----

export const statusBadge = style({
  display: "inline-flex",
  alignItems: "center",
  justifyContent: "center",
  width: "1.1rem",
  height: "1.1rem",
  flexShrink: 0,
  borderRadius: "3px",
  fontSize: "0.65rem",
  fontWeight: 700,
  background: vars.color.terminalHoverBg,
});

export const statusAdded = style({ color: vars.color.gitAdded });
export const statusModified = style({ color: vars.color.gitModified });
export const statusDeleted = style({ color: vars.color.gitDeleted });
export const statusRenamed = style({ color: vars.color.gitRenamed });

export const add = style({ color: vars.color.successText, fontWeight: 500 });
export const del = style({ color: vars.color.errorText, fontWeight: 500 });

// ---- Toolbar ----

export const toolbar = style({
  display: "flex",
  flexWrap: "wrap",
  alignItems: "center",
  justifyContent: "space-between",
  gap: "0.5rem",
  padding: "0.5rem 0.75rem",
  background: vars.color.terminalHeaderBg,
  borderBottom: `1px solid ${vars.color.terminalBorder}`,
  flexShrink: 0,
});

export const toolbarGroup = style({ display: "flex", alignItems: "center", gap: "0.5rem", flexWrap: "wrap" });

export const stats = style({ display: "flex", alignItems: "center", gap: "0.75rem", fontSize: "0.85rem" });

export const button = style({
  padding: "0.3rem 0.6rem",
  background: "transparent",
  border: `1px solid ${vars.color.terminalBorder}`,
  borderRadius: "4px",
  color: vars.color.terminalForeground,
  fontSize: "0.8rem",
  fontFamily: "inherit",
  cursor: "pointer",
  selectors: {
    "&:hover:not(:disabled)": { background: vars.color.terminalHoverBg },
    "&:disabled": { opacity: 0.5, cursor: "default" },
    "&:focus-visible": { outline: `2px solid ${vars.color.primary}`, outlineOffset: "1px" },
  },
});

export const buttonActive = style({ background: vars.color.terminalHoverBg, borderColor: vars.color.primary });

export const segmented = style({
  display: "flex",
  gap: "0.2rem",
  padding: "0.2rem",
  background: vars.color.terminalHoverBg,
  borderRadius: "4px",
});

export const counter = style({ fontSize: "0.8rem", color: vars.color.terminalTextMuted, minWidth: "3rem", textAlign: "center" });

export const menuAnchor = style({ position: "relative" });

export const menu = style({
  position: "absolute",
  right: 0,
  top: "calc(100% + 4px)",
  zIndex: zIndex.dropdown,
  minWidth: "14rem",
  padding: "0.25rem",
  background: vars.color.terminalHeaderBg,
  border: `1px solid ${vars.color.terminalBorder}`,
  borderRadius: "6px",
  boxShadow: `0 6px 18px ${tint(vars.color.terminalBackground, 60)}`,
});

export const menuItem = style({
  display: "flex",
  alignItems: "center",
  gap: "0.5rem",
  width: "100%",
  padding: "0.4rem 0.5rem",
  background: "transparent",
  border: "none",
  borderRadius: "4px",
  color: vars.color.terminalForeground,
  fontSize: "0.8rem",
  fontFamily: "inherit",
  textAlign: "left",
  cursor: "pointer",
  selectors: {
    "&:hover, &:focus-visible": { background: vars.color.terminalHoverBg, outline: "none" },
  },
});

export const menuCheck = style({ width: "1rem", color: vars.color.primary });

// ---- File sections ----

export const fileSection = style({ scrollMarginTop: "0", borderBottom: `1px solid ${vars.color.terminalBorder}` });

export const fileHeader = style({
  position: "sticky",
  top: 0,
  zIndex: zIndex.tableHeader,
  display: "flex",
  alignItems: "center",
  gap: "0.5rem",
  padding: "0.4rem 0.75rem",
  background: vars.color.terminalHeaderBg,
  borderBottom: `1px solid ${vars.color.terminalBorder}`,
  fontSize: "0.85rem",
});

export const fileTitle = style({ flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" });

export const renamedFrom = style({ color: vars.color.terminalTextMuted });

export const viewedLabel = style({
  display: "inline-flex",
  alignItems: "center",
  gap: "0.3rem",
  fontSize: "0.75rem",
  color: vars.color.terminalTextMuted,
  cursor: "pointer",
});

export const placeholder = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  gap: "0.75rem",
  padding: "1.25rem",
  color: vars.color.terminalTextMuted,
  fontSize: "0.85rem",
});

// ---- Diff grid ----

export const unifiedGrid = style({
  display: "grid",
  gridTemplateColumns: "3.5rem 3.5rem 1.25rem minmax(0, 1fr)",
  fontSize: "13px",
  lineHeight: 1.6,
  selectors: {
    '[data-wrap="false"] &': { gridTemplateColumns: "3.5rem 3.5rem 1.25rem max-content", minWidth: "100%", width: "max-content" },
  },
});

export const splitGrid = style({
  display: "grid",
  gridTemplateColumns: "minmax(0, 1fr) 3.25rem 3.25rem minmax(0, 1fr)",
  fontSize: "13px",
  lineHeight: 1.6,
  selectors: {
    '[data-wrap="false"] &': { gridTemplateColumns: "max-content 3.25rem 3.25rem max-content", minWidth: "100%", width: "max-content" },
  },
});

export const row = style({ display: "contents" });

export const num = style({
  padding: "0 0.5rem",
  textAlign: "right",
  color: vars.color.terminalTextMuted,
  userSelect: "none",
  background: vars.color.terminalBackground,
});

export const marker = style({ textAlign: "center", color: vars.color.terminalTextMuted, userSelect: "none" });

export const code = style({
  padding: "0 0.75rem 0 0.25rem",
  whiteSpace: "pre",
  selectors: {
    '[data-wrap="true"] &': { whiteSpace: "pre-wrap", overflowWrap: "anywhere" },
  },
});

export const splitCode = style({ paddingLeft: "0.75rem" });

export const addCell = style({ background: vars.color.successBg });
export const delCell = style({ background: vars.color.errorBg });
export const emptyCell = style({ background: vars.color.terminalHeaderBg });
export const gutterBorder = style({ borderLeft: `1px solid ${vars.color.terminalBorder}` });

export const changedAdd = style({ background: tint(vars.color.success, 35), borderRadius: "2px" });
export const changedDel = style({ background: tint(vars.color.error, 35), borderRadius: "2px" });

export const fullRow = style({ gridColumn: "1 / -1" });

export const hunkHeader = style({
  gridColumn: "1 / -1",
  scrollMarginTop: "2.5rem", // clears the sticky file header
  padding: "0.2rem 0.75rem",
  background: vars.color.terminalHoverBg,
  color: vars.color.terminalTextMuted,
  fontSize: "0.75rem",
  borderLeft: "3px solid transparent",
  selectors: { '&[data-active="true"]': { borderLeftColor: vars.color.primary, color: vars.color.terminalForeground } },
});

export const gapRow = style({
  gridColumn: "1 / -1",
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  gap: "0.25rem",
  background: vars.color.terminalHeaderBg,
  borderTop: `1px solid ${vars.color.terminalBorder}`,
  borderBottom: `1px solid ${vars.color.terminalBorder}`,
});

export const gapButton = style({
  padding: "0.15rem 0.75rem",
  whiteSpace: "nowrap",
  background: "transparent",
  border: "none",
  color: vars.color.terminalTextMuted,
  fontSize: "0.75rem",
  fontFamily: "inherit",
  cursor: "pointer",
  selectors: {
    "&:hover": { background: vars.color.terminalHoverBg, color: vars.color.terminalForeground },
    "&:focus-visible": { outline: `2px solid ${vars.color.primary}`, outlineOffset: "-2px" },
  },
});
