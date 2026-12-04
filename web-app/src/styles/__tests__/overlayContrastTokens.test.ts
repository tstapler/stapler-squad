/**
 * MC-1 guard (notification toast deck + tray): the solid-fill text tokens meet WCAG AA against
 * their fill in every theme, and terminal chrome pinned inside the pane stays below the
 * tray and toast layers. The rendered-pixel check lives in
 * tests/e2e/notification-contrast-over-xterm.spec.ts; this keeps the token pairs and the
 * z-index ladder from regressing without a browser.
 */
import * as fs from "fs";
import * as path from "path";

const STYLES = path.resolve(__dirname, "..");
const THEMES_SRC = fs.readFileSync(path.join(STYLES, "theme.css.ts"), "utf-8");
const CONTRACT_SRC = fs.readFileSync(path.join(STYLES, "theme-contract.css.ts"), "utf-8");

const THEME_NAMES = ["lightTheme", "darkTheme", "matrixTheme", "cyberpunk77Theme", "grimdarkTheme", "cleanTheme"];
const AA_TEXT = 4.5;

function themeBlock(name: string): string {
  const start = THEMES_SRC.indexOf(`export const ${name} = createTheme(`);
  if (start < 0) throw new Error(`theme ${name} not found`);
  const next = THEMES_SRC.indexOf("export const ", start + 10);
  return THEMES_SRC.slice(start, next < 0 ? undefined : next);
}

function token(block: string, key: string): string {
  const match = block.match(new RegExp(`\\b${key}: "(#[0-9a-fA-F]{6})"`));
  if (!match) throw new Error(`token ${key} not found`);
  return match[1];
}

function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255);
  const lin = (v: number) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

describe("solid-fill text tokens meet WCAG AA on their fill", () => {
  const pairs: Array<[string, string]> = [
    ["onPrimaryFill", "primary"],
    ["onSuccessFill", "success"],
    ["onErrorFill", "error"],
  ];
  for (const theme of THEME_NAMES) {
    for (const [text, fill] of pairs) {
      it(`${theme}: ${text} on ${fill}`, () => {
        const block = themeBlock(theme);
        expect(contrast(token(block, text), token(block, fill))).toBeGreaterThanOrEqual(AA_TEXT);
      });
    }
  }
});

describe("the bottom-nav attention badge uses the text token checked against its red fill", () => {
  it("notificationBadgeAttention pairs onErrorFill with error", () => {
    const src = fs.readFileSync(path.resolve(STYLES, "..", "components/layout/BottomNav.css.ts"), "utf-8");
    const body = src.slice(src.indexOf("export const notificationBadgeAttention"), src.indexOf("export const moreBackdrop"));
    expect(body).toContain("background: vars.color.error");
    expect(body).toContain("color: vars.color.onErrorFill");
  });
});

/** Composite an rgba() token over an opaque hex background. */
function compositeRgba(rgba: string, bgHex: string): string {
  const m = rgba.match(/rgba\(\s*(\d+),\s*(\d+),\s*(\d+),\s*([\d.]+)\)/);
  if (!m) throw new Error(`not an rgba: ${rgba}`);
  const alpha = Number(m[4]);
  const out = [1, 2, 3].map((i, ch) => {
    const bg = parseInt(bgHex.slice(1 + ch * 2, 3 + ch * 2), 16);
    return Math.round(Number(m[i]) * alpha + bg * (1 - alpha));
  });
  return `#${out.map((v) => v.toString(16).padStart(2, "0")).join("")}`;
}

function rgbaToken(block: string, key: string): string {
  const match = block.match(new RegExp(`\\b${key}: "(rgba\\([^"]+\\))"`));
  if (!match) throw new Error(`token ${key} not found`);
  return match[1];
}

// WCAG 1.4.11: primary borders on accentBg surfaces need 3:1 (axe's color-contrast doesn't check this).
describe("primary border on accentBg meets WCAG 1.4.11 non-text contrast", () => {
  const NON_TEXT = 3.0;
  for (const theme of THEME_NAMES) {
    it(`${theme}: primary vs accentBg over cardBackground`, () => {
      const block = themeBlock(theme);
      const surface = compositeRgba(rgbaToken(block, "accentBg"), token(block, "cardBackground"));
      expect(contrast(token(block, "primary"), surface)).toBeGreaterThanOrEqual(NON_TEXT);
    });
  }
});

describe("stuck-item chips meet WCAG AA in every theme", () => {
  const src = fs.readFileSync(path.resolve(STYLES, "..", "components/backlog-stuck/stuckReason.css.ts"), "utf-8");
  const variants = [...src.matchAll(/export const (chip\w+) = style\(\[[\s\S]*?background: vars\.color\.(\w+),\s*color: vars\.color\.(\w+)/g)];

  it("finds the chip variants", () => {
    expect(variants.map((v) => v[1])).toEqual(expect.arrayContaining(["chipPrReady", "chipEscalated", "chipUnknown"]));
  });

  for (const theme of THEME_NAMES) {
    for (const [, name, background, text] of variants) {
      it(`${theme}: ${name}`, () => {
        const block = themeBlock(theme);
        const hex = new RegExp(`\\b${background}: "#`).test(block);
        const fill = hex ? token(block, background) : compositeRgba(rgbaToken(block, background), token(block, "cardBackground"));
        expect(contrast(token(block, text), fill)).toBeGreaterThanOrEqual(AA_TEXT);
      });
    }
  }
});

describe("tray Approve and Deny outline text meets WCAG AA on every row surface", () => {
  const src = fs.readFileSync(path.resolve(STYLES, "..", "components/ui/NotificationPanel.css.ts"), "utf-8");
  const textToken = (name: string) => {
    const match = src.match(new RegExp(`export const ${name} = style\\(\\{[\\s\\S]*?\\n  color: vars\\.color\\.(\\w+),`));
    if (!match) throw new Error(`${name} color not found`);
    return match[1];
  };
  const unreadTint = src.match(/export const unread = style\(\{\s*backgroundColor: "(rgba\([^"]+\))"/)?.[1] ?? "";

  for (const theme of THEME_NAMES) {
    for (const name of ["approveButton", "denyButton"]) {
      it(`${theme}: ${name}`, () => {
        const block = themeBlock(theme);
        const base = ["background", "cardBackground", "modalBackground"].map((k) => token(block, k));
        // Hover replaces the unread tint (higher specificity), so the tint only sits on the resting surfaces.
        const surfaces = [...base, token(block, "hoverBackground"), ...base.map((bg) => compositeRgba(unreadTint, bg))];
        const text = token(block, textToken(name));
        expect(Math.min(...surfaces.map((bg) => contrast(text, bg)))).toBeGreaterThanOrEqual(AA_TEXT);
      });
    }
  }
});

describe("active backlog view tab text meets WCAG AA on the page background", () => {
  const src = fs.readFileSync(path.resolve(STYLES, "..", "components/backlog/BacklogViewTabs.css.ts"), "utf-8");
  const text = src.match(/export const tabActive = style\(\{\s*color: vars\.color\.(\w+),/)?.[1] ?? "";
  for (const theme of THEME_NAMES) {
    it(`${theme}: tabActive`, () => {
      const block = themeBlock(theme);
      expect(contrast(token(block, text), token(block, "background"))).toBeGreaterThanOrEqual(AA_TEXT);
    });
  }
});

describe("terminal pane chrome stays under the tray and toast layers", () => {
  const level = (name: string) => {
    const match = CONTRACT_SRC.match(new RegExp(`\\b${name}: (\\d+)`));
    if (!match) throw new Error(`zIndex.${name} not found`);
    return Number(match[1]);
  };

  it("terminalPaneChrome is below slideOver and toast", () => {
    expect(level("terminalPaneChrome")).toBeLessThan(level("slideOver"));
    expect(level("terminalPaneChrome")).toBeLessThan(level("toast"));
  });

  const absoluteChrome: Array<[string, string]> = [
    ["components/sessions/XtermTerminal.css.ts", "scrollTrack"],
    ["components/sessions/XtermTerminal.css.ts", "scrollbackCopyButton"],
    ["components/sessions/JumpToLatestButton.css.ts", "button"],
    ["components/sessions/ScrollingPanel.css.ts", "panel"],
  ];
  for (const [file, exportName] of absoluteChrome) {
    it(`${exportName} in ${path.basename(file)} uses terminalPaneChrome`, () => {
      const src = fs.readFileSync(path.resolve(STYLES, "..", file), "utf-8");
      const start = src.indexOf(`export const ${exportName} = style(`);
      expect(start).toBeGreaterThanOrEqual(0);
      const end = src.indexOf("\nexport const ", start + 10);
      const body = src.slice(start, end < 0 ? undefined : end);
      expect(body).toContain("zIndex.terminalPaneChrome");
      expect(body).not.toContain("zIndex.floatingTerminalUI");
    });
  }
});
