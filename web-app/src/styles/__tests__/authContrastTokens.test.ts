/**
 * UX-74 guard: the token pairs the auth surfaces use meet WCAG AA in both themes. jsdom has no layout,
 * so this reads the theme literals (the same method as overlayContrastTokens.test.ts).
 */
import * as fs from "fs";
import * as path from "path";

const STYLES = path.resolve(__dirname, "..");
const THEMES_SRC = fs.readFileSync(path.join(STYLES, "theme.css.ts"), "utf-8");
const LOGIN_CSS = fs.readFileSync(path.resolve(STYLES, "../app/login/login.css.ts"), "utf-8");

const THEME_NAMES = ["lightTheme", "darkTheme"];
const AA_TEXT = 4.5;
const NON_TEXT = 3;

function themeBlock(name: string): string {
  const start = THEMES_SRC.indexOf(`export const ${name} = createTheme(`);
  if (start < 0) throw new Error(`theme ${name} not found`);
  const next = THEMES_SRC.indexOf("export const ", start + 10);
  return THEMES_SRC.slice(start, next < 0 ? undefined : next);
}

function tokenValue(block: string, key: string): string {
  const match = block.match(new RegExp(`\\b${key}: "((?:#[0-9a-fA-F]{6})|(?:rgba\\([^"]+\\)))"`));
  if (!match) throw new Error(`token ${key} not found`);
  return match[1];
}

function channels(hex: string): [number, number, number] {
  return [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)) as [number, number, number];
}

function toHex(rgb: number[]): string {
  return `#${rgb.map((v) => Math.round(v).toString(16).padStart(2, "0")).join("")}`;
}

/** Composites an rgba() value over an opaque hex surface; a hex value passes through. */
function over(color: string, surfaceHex: string): string {
  if (color.startsWith("#")) return color;
  const m = color.match(/rgba\(\s*(\d+),\s*(\d+),\s*(\d+),\s*([\d.]+)\)/);
  if (!m) throw new Error(`not a color: ${color}`);
  const alpha = Number(m[4]);
  const surface = channels(surfaceHex);
  return toHex([1, 2, 3].map((i, ch) => Number(m[i]) * alpha + surface[ch] * (1 - alpha)));
}

function luminance(hex: string): number {
  const lin = (v: number) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  const [r, g, b] = channels(hex).map(lin);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

/** The red tint login.css.ts puts behind failure notices, read from its source so the two cannot drift. */
function failureTint(): string {
  const match = LOGIN_CSS.match(/export const noticeFailure[\s\S]*?background: "(rgba\([^"]+\))"/);
  if (!match) throw new Error("noticeFailure tint not found");
  return match[1];
}

describe("auth surface token contrast", () => {
  it.each(THEME_NAMES)("ux74_should_MeetAaTextAndNonTextRatios_When_%sTokensComposited", (theme) => {
    const block = themeBlock(theme);
    const card = tokenValue(block, "cardBackground");
    const errorSurface = over(failureTint(), card);
    const warningSurface = over(tokenValue(block, "warningBg"), card);

    const ratios = {
      errorTextOnTint: contrast(tokenValue(block, "errorText"), errorSurface),
      textMutedOnCard: contrast(tokenValue(block, "textMuted"), card),
      warningTextOnWarningBg: contrast(tokenValue(block, "warningText"), warningSurface),
      inputTextOnInputBg: contrast(tokenValue(block, "inputText"), over(tokenValue(block, "inputBackground"), card)),
    };
    for (const [pair, ratio] of Object.entries(ratios)) {
      expect({ pair, ok: ratio >= AA_TEXT, ratio: ratio.toFixed(2) }).toEqual({ pair, ok: true, ratio: ratio.toFixed(2) });
    }

    // Borders on the command block, paste field, name input and chips use textMuted (WCAG 1.4.11, 3:1).
    const borderOnCard = contrast(tokenValue(block, "textMuted"), card);
    expect(borderOnCard).toBeGreaterThanOrEqual(NON_TEXT);
  });
});

describe("focus rings on warning surfaces", () => {
  const COMPONENTS = path.resolve(STYLES, "../components/auth");

  it.each(THEME_NAMES)("ux65_should_KeepRingAtLeast3to1OnWarningBg_When_%sTokensComposited", (theme) => {
    const block = themeBlock(theme);
    const surface = over(tokenValue(block, "warningBg"), tokenValue(block, "cardBackground"));

    expect(contrast(tokenValue(block, "warningText"), surface)).toBeGreaterThanOrEqual(NON_TEXT);
    // primary on warningBg is 2.98:1 in the dark theme, which is why the ring does not use it.
  });

  it.each(["ExpiryBanner.css.ts", "SessionExpiredOverlay.css.ts"])("ux65_should_DrawTheRingWithWarningText_When_%sRead", (file) => {
    const source = fs.readFileSync(path.join(COMPONENTS, file), "utf-8");

    expect(source).toMatch(/const focusRing = \{ outline: `2px solid \$\{vars\.color\.warningText\}`/);
  });
});
