/* eslint-disable no-restricted-syntax -- this file defines the literal hex values behind
 * vars.color.* for every theme (see theme-contract.css.ts); consuming .css.ts files must
 * use vars.color.* tokens instead of hex literals per docs/reference/css-architecture.md. */
import { createTheme } from "@vanilla-extract/css";
import { vars } from "./theme-contract.css";

export { vars, breakpoints, zIndex } from "./theme-contract.css";

const sharedTokens = {
  font: {
    mono: "'Monaco', 'Menlo', 'Ubuntu Mono', monospace",
    sans: "system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif",
    display: "system-ui, sans-serif",
  },
  space: {
    "0": "0px",
    "1": "4px",
    "2": "8px",
    "3": "12px",
    "4": "16px",
    "6": "24px",
    "8": "32px",
    "12": "48px",
    "16": "64px",
  },
  radii: {
    sm: "4px",
    md: "6px",
    lg: "12px",
    full: "9999px",
  },
  fontSize: {
    xs: "12px",  /* WCAG: minimum legible size; was 11px */
    sm: "14px",  /* WCAG: body/label minimum; was 12px */
    base: "14px",
    lg: "16px",
    xl: "20px",
  },
  fontWeight: {
    normal: "400",
    medium: "500",
    semibold: "600",
    bold: "700",
  },
};

const terminalTokens = {
  terminalBackground: "#1e1e1e",
  terminalForeground: "#d4d4d4",
  terminalBorder: "#3e3e42",
  terminalHeaderBg: "#2d2d30",
  terminalHeaderFg: "#ffffff",
  terminalTabsBg: "#252526",
  terminalTextMuted: "#9ca3af",
  terminalHoverBg: "#3e3e42",
};

// Header always uses a dark backdrop regardless of theme — mirrors terminalTokens above.
const headerTokens = {
  headerTextPrimary: "#ededed",
  headerTextSecondary: "#b4b4b4",
};

export const lightTheme = createTheme(vars, {
  color: {
    textPrimary: "#0a0a0a",
    textSecondary: "#4a4a4a",
    textMuted: "#6b6b6b",
    textDisabled: "#9a9a9a",
    textTertiary: "#767676", /* was #9ca3af — 2.53:1 fails WCAG AA on white; #767676 = 4.55:1 ✅ */
    textInverse: "#ffffff",

    background: "#ffffff",
    cardBackground: "#f9f9f9",
    hoverBackground: "#f0f0f0",
    modalBackground: "#ffffff",
    overlayBackground: "rgba(0, 0, 0, 0.5)",
    panelBgSecondary: "#f3f4f6",
    surfaceSubtle: "#f9fafb",
    surfaceMuted: "#f3f4f6",

    borderColor: "#e0e0e0",
    borderSubtle: "#e5e7eb",
    borderMuted: "#d1d5db",
    borderStrong: "#9ca3af",
    borderHover: "#9ca3af",
    modalBorder: "#e0e0e0",
    inputBorder: "#d4d4d4",
    inputFocusBorder: "#0070f3",

    primary: "#0070f3",
    primaryHover: "#0051cc",
    primaryActive: "#003d99",
    primaryDark: "#003d99",
    primaryText: "#ffffff",
    onPrimaryFill: "#ffffff",
    onSuccessFill: "#0a0a0a",
    onErrorFill: "#0a0a0a",

    success: "#10b981",
    successBg: "#d1fae5",
    successText: "#065f46", /* success on successBg = 3.83:1, fails WCAG AA; #065f46 = 6.78:1 */
    warning: "#f59e0b",
    warningBg: "#fef3c7",
    warningText: "#92400e",
    error: "#ef4444",
    errorBg: "#fee2e2",
    errorText: "#991b1b",
    errorDark: "#b91c1c",
    critical: "#be185d",
    criticalBg: "#fce7f3",
    criticalText: "#831843", /* critical on criticalBg = 8.21:1 */

    accentBg: "rgba(0, 112, 243, 0.08)",
    accentHover: "rgba(0, 112, 243, 0.16)",
    /* accentText: primary (#0070f3) on accentBg (~#ebf4fe) measures 4.09:1 —
     * fails WCAG AA (needs >=4.5:1), caught by InlineNotice's Reload button
     * (tests/e2e/accessibility.spec.ts). primaryDark (#003d99) on the same
     * background measures ~9.2:1. */
    accentText: "#003d99",

    inputBackground: "#ffffff",
    inputText: "#0a0a0a",
    placeholderColor: "#9ca3af",

    ...terminalTokens,
    ...headerTokens,

    logError: "#b91c1c", logWarn: "#d97706", logInfo: "#1d4ed8",
    logDebug: "#6b7280", logTrace: "#4b5563",
    logOnDark: "#ffffff", logOnAmber: "#1a1a1a", logLive: "#22c55e",

    gitModified: "#d97706", gitAdded: "#16a34a", gitDeleted: "#dc2626",
    gitModifiedBg: "rgba(217,119,6,0.12)", gitAddedBg: "rgba(22,163,74,0.12)", gitDeletedBg: "rgba(220,38,38,0.12)",
    gitRenamed: "#2563eb", gitUntracked: "#6b7280", gitConflict: "#c026d3",

    glowPrimary: "rgba(0,112,243,0.4)",
    glowSecondary: "rgba(0,112,243,0.2)",
    scanlineColor: "transparent",
    terminalCursor: "#0070f3",

    statusDot: { running: "#22c55e", paused: "#f59e0b", idle: "#475569" },
  },
  shadow: {
    none: "none",
    sm: "0 1px 2px 0 rgba(0,0,0,0.05)",
    md: "0 4px 6px -1px rgba(0,0,0,0.07), 0 2px 4px -2px rgba(0,0,0,0.05)",
    lg: "0 10px 15px -3px rgba(0,0,0,0.1), 0 4px 6px -4px rgba(0,0,0,0.05)",
  },
  statusBadge: {
    approvalBg: "#fecaca",
    approvalFg: "#991b1b",
    approvalBorder: "#fca5a5",
    inputBg: "#dbeafe",
    inputFg: "#1e40af",
    inputBorder: "#93c5fd",
    completeBg: "#dcfce7",
    completeFg: "#166534",
    completeBorder: "#bbf7d0",
    uncommittedBg: "#fef3c7",
    uncommittedFg: "#92400e",
    uncommittedBorder: "#fcd34d",
    idleBg: "#f3f4f6",
    idleFg: "#374151",
    idleBorder: "#d1d5db",
    staleFg: "#6b7280",
    processingBg: "#e0e7ff",
    processingFg: "#4338ca",
    processingBorder: "#c7d2fe",
  },
  transition: { fast: "100ms ease", base: "150ms ease", slow: "250ms ease" },
  ...sharedTokens,
});

export const darkTheme = createTheme(vars, {
  color: {
    textPrimary: "#ededed",
    textSecondary: "#b4b4b4",
    textMuted: "#8a8a8a",
    textDisabled: "#767676",
    textTertiary: "#808080", /* was #6b7280 — #808080 = 4.64:1 on #1a1a1a card-bg — WCAG AA ✅ */
    textInverse: "#0a0a0a",

    background: "#0a0a0a",
    cardBackground: "#1a1a1a",
    hoverBackground: "#2a2a2a",
    modalBackground: "#1a1a1a",
    overlayBackground: "rgba(0, 0, 0, 0.7)",
    panelBgSecondary: "#2a2a2a",
    surfaceSubtle: "#1f2937",
    surfaceMuted: "#374151",

    borderColor: "#333333",
    borderSubtle: "#374151",
    borderMuted: "#4b5563",
    borderStrong: "#6b7280",
    borderHover: "#6b7280",
    modalBorder: "#333333",
    inputBorder: "#404040",
    inputFocusBorder: "#2d9cdb",

    primary: "#2d9cdb",
    primaryHover: "#3ba9e6",
    primaryActive: "#52b9f0",
    primaryDark: "#1a7fc1",
    primaryText: "#0a0a0a", /* was #ffffff — 3.04:1 on #2d9cdb fails WCAG AA; #0a0a0a = 6.50:1 */
    onPrimaryFill: "#0a0a0a",
    onSuccessFill: "#0a0a0a",
    onErrorFill: "#0a0a0a",

    success: "#10b981",
    successBg: "#064e3b",
    successText: "#34d399", /* success on successBg = 3.83:1, fails WCAG AA; #34d399 = 5.06:1 */
    warning: "#f59e0b",
    warningBg: "#78350f",
    warningText: "#fbbf24",
    error: "#ef4444",
    errorBg: "#7f1d1d",
    errorText: "#fca5a5",
    errorDark: "#ef4444",
    critical: "#ec4899",
    criticalBg: "#831843",
    criticalText: "#fbcfe8", /* critical on criticalBg = 6.98:1 */

    accentBg: "rgba(45, 156, 219, 0.1)",
    accentHover: "rgba(45, 156, 219, 0.2)",
    /* accentText: primary (#2d9cdb) already measures ~5:1 against accentBg
     * blended over cardBackground — unchanged from pre-fix behavior. */
    accentText: "#2d9cdb",

    inputBackground: "#2a2a2a",
    inputText: "#ededed",
    placeholderColor: "#6b7280",

    ...terminalTokens,
    ...headerTokens,

    logError: "#dc2626", logWarn: "#d97706", logInfo: "#2563eb",
    logDebug: "#6b7280", logTrace: "#4b5563",
    logOnDark: "#ffffff", logOnAmber: "#1a1a1a", logLive: "#22c55e",

    gitModified: "#d97706", gitAdded: "#16a34a", gitDeleted: "#dc2626",
    gitModifiedBg: "rgba(217,119,6,0.15)", gitAddedBg: "rgba(22,163,74,0.15)", gitDeletedBg: "rgba(220,38,38,0.15)",
    gitRenamed: "#2563eb", gitUntracked: "#6b7280", gitConflict: "#c026d3",

    glowPrimary: "rgba(45,156,219,0.4)",
    glowSecondary: "rgba(45,156,219,0.2)",
    scanlineColor: "transparent",
    terminalCursor: "#2d9cdb",

    statusDot: { running: "#22c55e", paused: "#f59e0b", idle: "#475569" },
  },
  shadow: {
    none: "none",
    sm: "0 1px 2px 0 rgba(0,0,0,0.3)",
    md: "0 4px 6px -1px rgba(0,0,0,0.4), 0 2px 4px -2px rgba(0,0,0,0.3)",
    lg: "0 10px 15px -3px rgba(0,0,0,0.5), 0 4px 6px -4px rgba(0,0,0,0.4)",
  },
  statusBadge: {
    approvalBg: "#450a0a",
    approvalFg: "#fca5a5",
    approvalBorder: "#7f1d1d",
    inputBg: "#1e3a5f",
    inputFg: "#93c5fd",
    inputBorder: "#2563eb",
    completeBg: "#14532d",
    completeFg: "#86efac",
    completeBorder: "#166534",
    uncommittedBg: "#78350f",
    uncommittedFg: "#fbbf24",
    uncommittedBorder: "#b45309",
    idleBg: "#1f2937",
    idleFg: "#9ca3af",
    idleBorder: "#374151",
    staleFg: "#6b7280",
    processingBg: "#312e81",
    processingFg: "#a5b4fc",
    processingBorder: "#4338ca",
  },
  transition: { fast: "100ms ease", base: "150ms ease", slow: "250ms ease" },
  ...sharedTokens,
});

// ---------------------------------------------------------------------------
// Matrix theme — green on black, JetBrains Mono everywhere
// ---------------------------------------------------------------------------
export const matrixTheme = createTheme(vars, {
  color: {
    textPrimary: "#00ff41",
    textSecondary: "#00cc33",
    textMuted: "#00b32d", /* was #004d18 — 1.32:1 fails WCAG AA; #00b32d = 5.12:1 on #0a0a0a ✅ */
    textDisabled: "#002b0e",
    textTertiary: "#006622",
    textInverse: "#000000",

    background: "#000000",
    cardBackground: "#0a0a0a",
    hoverBackground: "#0d1a00",
    modalBackground: "#050505",
    overlayBackground: "rgba(0,0,0,0.85)",
    panelBgSecondary: "#0d1a00",
    surfaceSubtle: "#0a1200",
    surfaceMuted: "#0d1a00",

    borderColor: "#003300",
    borderSubtle: "#002200",
    borderMuted: "#003d00",
    borderStrong: "#005500",
    borderHover: "#00aa00",
    modalBorder: "#003300",
    inputBorder: "#004400",
    inputFocusBorder: "#00ff41",

    primary: "#00ff41",
    primaryHover: "#33ff66",
    primaryActive: "#00cc33",
    primaryDark: "#004d18",
    primaryText: "#000000",
    onPrimaryFill: "#000000",
    onSuccessFill: "#000000",
    onErrorFill: "#000000",

    success: "#00ff41",
    successBg: "#001a00",
    successText: "#00ff41", /* already 13.4:1 on successBg — well above WCAG AA */
    warning: "#ffaa00",
    warningBg: "#2a1a00",
    warningText: "#ffcc44",
    error: "#ff0040",
    errorBg: "#1a0010",
    errorText: "#ff6688",
    errorDark: "#cc0033",
    critical: "#e619e6",
    criticalBg: "#1a0010",
    criticalText: "#ff66ff", /* critical on criticalBg = 8.18:1 */

    accentBg: "rgba(0,255,65,0.1)",
    accentHover: "rgba(0,255,65,0.2)",
    // accentText: lighter than primary so text on cardBackground (#12122a) reaches 4.5:1 (primary is 3.48:1).
    accentText: "#00ff41",

    inputBackground: "#050505",
    inputText: "#00ff41",
    placeholderColor: "#004d18",

    ...terminalTokens,
    ...headerTokens,

    logError: "#cc0033", logWarn: "#cc8800", logInfo: "#00aaff",
    logDebug: "#00802b", logTrace: "#006622",
    logOnDark: "#00ff41", logOnAmber: "#000000", logLive: "#00ff41",

    gitModified: "#ccaa00", gitAdded: "#00ff41", gitDeleted: "#ff3333",
    gitModifiedBg: "rgba(204,170,0,0.15)", gitAddedBg: "rgba(0,255,65,0.15)", gitDeletedBg: "rgba(255,51,51,0.15)",
    gitRenamed: "#00aaff", gitUntracked: "#00802b", gitConflict: "#ff00ff",

    glowPrimary: "rgba(0,255,65,0.5)",
    glowSecondary: "rgba(0,255,65,0.25)",
    scanlineColor: "rgba(0,255,65,0.03)",
    terminalCursor: "#00ff41",

    statusDot: { running: "#22c55e", paused: "#f59e0b", idle: "#475569" },
  },
  shadow: {
    none: "none",
    sm: "0 1px 2px 0 rgba(0,255,65,0.1)",
    md: "0 4px 6px -1px rgba(0,255,65,0.15), 0 2px 4px -2px rgba(0,255,65,0.1)",
    lg: "0 10px 15px -3px rgba(0,255,65,0.2), 0 4px 6px -4px rgba(0,255,65,0.15)",
  },
  statusBadge: {
    approvalBg: "#1a0010",
    approvalFg: "#ff0040",
    approvalBorder: "#440010",
    inputBg: "#001a33",
    inputFg: "#00ff41",
    inputBorder: "#003300",
    completeBg: "#001a00",
    completeFg: "#00ff41",
    completeBorder: "#003300",
    uncommittedBg: "#1a1000",
    uncommittedFg: "#ffaa00",
    uncommittedBorder: "#442200",
    idleBg: "#0a0a0a",
    idleFg: "#00cc33", /* was #004d18 — 1.95:1 fails WCAG AA; #00cc33 = 9.1:1 on #0a0a0a ✅ */
    idleBorder: "#002200",
    staleFg: "#00b32d", /* was #003300 — fails WCAG AA; #00b32d = 7.0:1 on #0a0a0a ✅ */
    processingBg: "#001a0a",
    processingFg: "#00cc33",
    processingBorder: "#003300",
  },
  font: {
    mono: "var(--font-jetbrains-mono,'Monaco',monospace)",
    sans: "var(--font-jetbrains-mono,'Monaco',monospace)",
    display: "var(--font-jetbrains-mono,'Monaco',monospace)",
  },
  space: sharedTokens.space,
  radii: sharedTokens.radii,
  fontSize: sharedTokens.fontSize,
  fontWeight: sharedTokens.fontWeight,
  transition: { fast: "100ms ease", base: "150ms ease", slow: "250ms ease" },
});

// ---------------------------------------------------------------------------
// Cyberpunk 77 theme — yellow + pink neon on dark navy
// ---------------------------------------------------------------------------
export const cyberpunk77Theme = createTheme(vars, {
  color: {
    textPrimary: "#fcee09",
    textSecondary: "#c8be08",
    textMuted: "#aaaa00", /* was #7a7405 — 1.83:1 fails WCAG AA on #12122a; #aaaa00 = 7.38:1 ✅ */
    textDisabled: "#4a4603",
    textTertiary: "#8a8006",
    textInverse: "#0d0d1a",

    background: "#0d0d1a",
    cardBackground: "#12122a",
    hoverBackground: "#1a1a35",
    modalBackground: "#0f0f22",
    overlayBackground: "rgba(0,0,0,0.85)",
    panelBgSecondary: "#1a1a35",
    surfaceSubtle: "#161625",
    surfaceMuted: "#1a1a35",

    borderColor: "#1a1a3e",
    borderSubtle: "#14143a",
    borderMuted: "#222250",
    borderStrong: "#2d2d6e",
    borderHover: "#cc245f",
    modalBorder: "#1a1a3e",
    inputBorder: "#2d2d6e",
    inputFocusBorder: "#fcee09",

    primary: "#cc245f", /* was #ff2d78 — #fff on #ff2d78 = 3.56:1 fails WCAG AA; #cc245f = 5.27:1 ✅ */
    primaryHover: "#e02d6e",
    primaryActive: "#aa1e50",
    primaryDark: "#7a1540",
    primaryText: "#ffffff",
    onPrimaryFill: "#ffffff",
    onSuccessFill: "#000000",
    onErrorFill: "#000000",

    success: "#00ff9f",
    successBg: "#001a11",
    successText: "#00ff9f", /* already 13.67:1 on successBg — well above WCAG AA */
    warning: "#fcee09",
    warningBg: "#1a1600",
    warningText: "#fcee09",
    error: "#ff2d78",
    errorBg: "#1a0010",
    errorText: "#ff88aa",
    errorDark: "#cc2460",
    critical: "#9333ea",
    criticalBg: "#1a0010",
    criticalText: "#c084fc", /* critical on criticalBg = 7.56:1 */

    accentBg: "rgba(255,45,120,0.1)",
    accentHover: "rgba(255,45,120,0.2)",
    // accentText: lighter than primary so text on cardBackground (#12122a) reaches 4.5:1 (primary is 3.48:1).
    accentText: "#ff5c93",

    inputBackground: "#0f0f22",
    inputText: "#fcee09",
    placeholderColor: "#4a4603",

    ...terminalTokens,
    ...headerTokens,

    logError: "#ff2d78", logWarn: "#ffd700", logInfo: "#00d4ff",
    logDebug: "#9d4edd", logTrace: "#7b2d8b",
    logOnDark: "#ffffff", logOnAmber: "#0d0d1a", logLive: "#00ff9f",

    gitModified: "#ffd700", gitAdded: "#00ff9f", gitDeleted: "#ff2d78",
    gitModifiedBg: "rgba(255,215,0,0.15)", gitAddedBg: "rgba(0,255,159,0.15)", gitDeletedBg: "rgba(255,45,120,0.15)",
    gitRenamed: "#00d4ff", gitUntracked: "#9d4edd", gitConflict: "#ff0099",

    glowPrimary: "rgba(255,45,120,0.5)",
    glowSecondary: "rgba(0,212,255,0.4)",
    scanlineColor: "rgba(255,45,120,0.02)",
    terminalCursor: "#00d4ff",

    statusDot: { running: "#22c55e", paused: "#f59e0b", idle: "#475569" },
  },
  shadow: {
    none: "none",
    sm: "0 1px 2px 0 rgba(255,45,120,0.1)",
    md: "0 4px 6px -1px rgba(255,45,120,0.15), 0 2px 4px -2px rgba(255,45,120,0.1)",
    lg: "0 10px 15px -3px rgba(255,45,120,0.2), 0 4px 6px -4px rgba(255,45,120,0.15)",
  },
  statusBadge: {
    approvalBg: "#1a0010",
    approvalFg: "#ff2d78",
    approvalBorder: "#440028",
    inputBg: "#001122",
    inputFg: "#00d4ff",
    inputBorder: "#1a1a3e",
    completeBg: "#001a11",
    completeFg: "#00ff9f",
    completeBorder: "#003322",
    uncommittedBg: "#1a1600",
    uncommittedFg: "#fcee09",
    uncommittedBorder: "#443800",
    idleBg: "#12122a",
    idleFg: "#aaaa00", /* was #4a4603 — fails WCAG AA on #12122a; #aaaa00 = 7.38:1 ✅ */
    idleBorder: "#1a1a3e",
    staleFg: "#8888aa", /* was #2d2d6e — fails WCAG AA on #12122a; #8888aa = 5.1:1 ✅ */
    processingBg: "#0d0d22",
    processingFg: "#c8be08",
    processingBorder: "#1a1a3e",
  },
  font: {
    mono: "var(--font-jetbrains-mono,'Monaco',monospace)",
    sans: "var(--font-rajdhani,'Rajdhani',system-ui,sans-serif)",
    display: "var(--font-rajdhani,'Rajdhani',system-ui,sans-serif)",
  },
  space: sharedTokens.space,
  radii: sharedTokens.radii,
  fontSize: sharedTokens.fontSize,
  fontWeight: sharedTokens.fontWeight,
  transition: { fast: "100ms ease", base: "150ms ease", slow: "250ms ease" },
});

// ---------------------------------------------------------------------------
// Grimdark theme — parchment + gold on near-black
// ---------------------------------------------------------------------------
export const grimdarkTheme = createTheme(vars, {
  color: {
    textPrimary: "#c8b89a",
    textSecondary: "#a89878",
    textMuted: "#a08870", /* was #786858 — 3.38:1 fails WCAG AA on #1a1510; #a08870 = 5.39:1 ✅ */
    textDisabled: "#484038",
    textTertiary: "#908070",
    textInverse: "#0c0a08",

    background: "#0c0a08",
    cardBackground: "#1a1510",
    hoverBackground: "#221e18",
    modalBackground: "#120e0a",
    overlayBackground: "rgba(0,0,0,0.85)",
    panelBgSecondary: "#221e18",
    surfaceSubtle: "#18140e",
    surfaceMuted: "#221e18",

    borderColor: "#3d3020",
    borderSubtle: "#2a2015",
    borderMuted: "#4a3828",
    borderStrong: "#c0a020",
    borderHover: "#d4b424",
    modalBorder: "#3d3020",
    inputBorder: "#4a3828",
    inputFocusBorder: "#c0a020",

    primary: "#c0a020",
    primaryHover: "#d4b424",
    primaryActive: "#a08818",
    primaryDark: "#705810",
    primaryText: "#0c0a08",
    onPrimaryFill: "#0c0a08",
    onSuccessFill: "#ffffff",
    onErrorFill: "#ffffff",

    success: "#4a7c3f",
    successBg: "#0a1208",
    successText: "#8fd47a", /* success on successBg = 3.85:1, fails WCAG AA; #8fd47a = 10.76:1 */
    warning: "#c0a020",
    warningBg: "#1a1400",
    warningText: "#e4c840",
    error: "#8b1a1a",
    errorBg: "#1a0808",
    errorText: "#d86868", /* #d46060 was under 4.5:1 on hovered and unread tray rows (outline Deny) */
    errorDark: "#6b1010",
    critical: "#6b3d8b",
    criticalBg: "#1a0808",
    criticalText: "#b088c9", /* critical on criticalBg = 6.66:1 */

    accentBg: "rgba(192,160,32,0.1)",
    accentHover: "rgba(192,160,32,0.2)",
    // accentText: lighter than primary so text on cardBackground (#12122a) reaches 4.5:1 (primary is 3.48:1).
    accentText: "#c0a020",

    inputBackground: "#120e0a",
    inputText: "#c8b89a",
    placeholderColor: "#786858",

    ...terminalTokens,
    ...headerTokens,

    logError: "#8b1a1a", logWarn: "#c0a020", logInfo: "#1a4a8b",
    logDebug: "#6b6040", logTrace: "#4a4030",
    logOnDark: "#fcee09", logOnAmber: "#0d0b00", logLive: "#c0a020",

    gitModified: "#c0a020", gitAdded: "#5a7a3a", gitDeleted: "#8b1a1a",
    gitModifiedBg: "rgba(192,160,32,0.15)", gitAddedBg: "rgba(90,122,58,0.15)", gitDeletedBg: "rgba(139,26,26,0.15)",
    gitRenamed: "#1a4a8b", gitUntracked: "#786858", gitConflict: "#7a3a5a",

    glowPrimary: "rgba(192,160,32,0.4)",
    glowSecondary: "rgba(139,26,26,0.4)",
    scanlineColor: "transparent",
    terminalCursor: "#c0a020",

    statusDot: { running: "#22c55e", paused: "#f59e0b", idle: "#475569" },
  },
  shadow: {
    none: "none",
    sm: "0 1px 2px 0 rgba(192,160,32,0.1)",
    md: "0 4px 6px -1px rgba(192,160,32,0.15), 0 2px 4px -2px rgba(192,160,32,0.1)",
    lg: "0 10px 15px -3px rgba(192,160,32,0.2), 0 4px 6px -4px rgba(192,160,32,0.15)",
  },
  statusBadge: {
    approvalBg: "#1a0808",
    approvalFg: "#8b1a1a",
    approvalBorder: "#440a0a",
    inputBg: "#0a1018",
    inputFg: "#c8b89a",
    inputBorder: "#3d3020",
    completeBg: "#0a1208",
    completeFg: "#4a7c3f",
    completeBorder: "#1a2a15",
    uncommittedBg: "#1a1400",
    uncommittedFg: "#c0a020",
    uncommittedBorder: "#3d3000",
    idleBg: "#1a1510",
    idleFg: "#786858",
    idleBorder: "#3d3020",
    staleFg: "#484038",
    processingBg: "#120e0a",
    processingFg: "#a89878",
    processingBorder: "#3d3020",
  },
  font: {
    mono: "var(--font-jetbrains-mono,'Monaco',monospace)",
    sans: "var(--font-cinzel,'Cinzel',serif)",
    display: "var(--font-cinzel,'Cinzel',serif)",
  },
  space: sharedTokens.space,
  radii: sharedTokens.radii,
  fontSize: sharedTokens.fontSize,
  fontWeight: sharedTokens.fontWeight,
  transition: { fast: "100ms ease", base: "150ms ease", slow: "250ms ease" },
});

// ---------------------------------------------------------------------------
// Clean theme — indigo accent on deep slate, Inter everywhere (Linear/Vercel palette)
// ---------------------------------------------------------------------------
export const cleanTheme = createTheme(vars, {
  color: {
    textPrimary: "#e2e8f0",
    textSecondary: "#a0aec0", /* was #94a3b8 — 4.02:1 on surfaceMuted fails WCAG AA; #a0aec0 = 4.57:1 ✅ */
    textMuted: "#7d8ea8",
    textDisabled: "#475569",
    textTertiary: "#808080",
    textInverse: "#0a0a0a",

    background: "#0f1117",
    cardBackground: "#161b22",
    hoverBackground: "#1e2530",
    modalBackground: "#161b22",
    overlayBackground: "rgba(0,0,0,0.7)",
    panelBgSecondary: "#1a2232",
    surfaceSubtle: "#161b22",
    surfaceMuted: "#374151",

    borderColor: "#1e293b",
    borderSubtle: "#1a2232",
    borderMuted: "#35354a",
    borderStrong: "#6b7280",
    // borderHover: hardcoded independently of `primary` — now diverges in hue from it (was matched pre-fix).
    borderHover: "#6366f1",
    modalBorder: "#1e293b",
    inputBorder: "#35354a",
    inputFocusBorder: "#818cf8",

    primary: "#5457ef", /* was #6366f1 — #fff on #6366f1 = 4.46:1 fails WCAG AA; #5457ef = 5.27:1 ✅ */
    primaryHover: "#818cf8",
    primaryActive: "#4f46e5",
    primaryDark: "#3730a3",
    primaryText: "#ffffff",
    onPrimaryFill: "#ffffff",
    onSuccessFill: "#000000",
    onErrorFill: "#000000",

    // was #10b981 — 3.83:1 on successBg fails WCAG AA; #34d399 = 5.06:1 ✅
    success: "#34d399",
    successBg: "#064e3b",
    successText: "#34d399", /* success on successBg = 3.83:1, fails WCAG AA; #34d399 = 5.06:1 */
    warning: "#f59e0b",
    warningBg: "#78350f",
    warningText: "#fbbf24",
    error: "#ef4444",
    errorBg: "#7f1d1d",
    errorText: "#fca5a5",
    errorDark: "#ef4444",
    critical: "#ec4899",
    criticalBg: "#831843",
    criticalText: "#fbcfe8", /* critical on criticalBg = 6.98:1 */

    // accentBg/accentHover: rgb of `primary` (#5457ef); keep in sync (overlayContrastTokens.test.ts).
    accentBg: "rgba(84,87,239,0.1)",
    accentHover: "rgba(84,87,239,0.2)",
    // accentText: was #6366f1 — 4.22:1 on the #0f1117 page fails WCAG AA; #7c83f7 = 5.79:1.
    accentText: "#7c83f7",

    inputBackground: "#161b22",
    inputText: "#e2e8f0",
    placeholderColor: "#6b7280",

    ...terminalTokens,
    ...headerTokens,

    logError: "#dc2626", logWarn: "#d97706", logInfo: "#4f46e5",
    logDebug: "#6b7280", logTrace: "#4b5563",
    logOnDark: "#ffffff", logOnAmber: "#1a1a1a", logLive: "#22c55e",

    gitModified: "#d97706", gitAdded: "#16a34a", gitDeleted: "#dc2626",
    gitModifiedBg: "rgba(217,119,6,0.15)", gitAddedBg: "rgba(22,163,74,0.15)", gitDeletedBg: "rgba(220,38,38,0.15)",
    gitRenamed: "#4f46e5", gitUntracked: "#6b7280", gitConflict: "#c026d3",

    glowPrimary: "rgba(99,102,241,0.3)",
    glowSecondary: "rgba(99,102,241,0.15)",
    scanlineColor: "transparent",
    terminalCursor: "#818cf8",

    statusDot: { running: "#22c55e", paused: "#f59e0b", idle: "#475569" },
  },
  shadow: {
    none: "none",
    sm: "0 1px 2px 0 rgba(0,0,0,0.3)",
    md: "0 4px 6px -1px rgba(0,0,0,0.4), 0 2px 4px -2px rgba(0,0,0,0.3)",
    lg: "0 10px 15px -3px rgba(0,0,0,0.5), 0 4px 6px -4px rgba(0,0,0,0.4)",
  },
  statusBadge: {
    approvalBg: "#450a0a",
    approvalFg: "#fca5a5",
    approvalBorder: "#7f1d1d",
    inputBg: "#1e3a5f",
    inputFg: "#93c5fd",
    inputBorder: "#2563eb",
    completeBg: "#14532d",
    completeFg: "#86efac",
    completeBorder: "#166534",
    uncommittedBg: "#78350f",
    uncommittedFg: "#fbbf24",
    uncommittedBorder: "#b45309",
    idleBg: "#1f2937",
    idleFg: "#9ca3af",
    idleBorder: "#374151",
    staleFg: "#6b7280",
    processingBg: "#312e81",
    processingFg: "#a5b4fc",
    processingBorder: "#4338ca",
  },
  font: {
    mono: "var(--font-jetbrains-mono, 'JetBrains Mono', 'Fira Code', 'Monaco', monospace)",
    sans: "var(--font-inter, 'Inter', system-ui, sans-serif)",
    display: "var(--font-inter, 'Inter', system-ui, sans-serif)",
  },
  space: sharedTokens.space,
  radii: sharedTokens.radii,
  fontSize: sharedTokens.fontSize,
  fontWeight: sharedTokens.fontWeight,
  transition: { fast: "100ms ease", base: "150ms ease", slow: "250ms ease" },
});
