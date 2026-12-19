/**
 * Ratchet: a full-screen `position: fixed` overlay must spread `viewportOverlay` instead of `inset: 0` (or four
 * zero sides), so it tracks the visible area when the Android soft keyboard shrinks only the visual viewport.
 */
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { VV_HEIGHT, VV_TOP, viewportOverlay, visibleVh } from "../viewportOverlay";

const SRC = path.resolve(__dirname, "../..");

// Full-screen fixed blocks that deliberately stay on the layout viewport (entries are "relative/file.css.ts:exportName").
const ALLOWLIST = new Set<string>([
  "components/layout/BottomNav.css.ts:moreBackdrop", // dismiss scrim for the bottom-nav More sheet; no input, sits above the nav
]);

function cssTsFiles(dir: string): string[] {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) return entry.name === "node_modules" ? [] : cssTsFiles(full);
    return entry.name.endsWith(".css.ts") ? [full] : [];
  });
}

const BLOCK = /^export const (\w+) = style\(\{([\s\S]*?)\}\);/gm;
const FULL_SCREEN = /\binset:\s*["']?0(?:px)?["']?\s*[,}]|\btop: 0,\s*left: 0,\s*right: 0,\s*bottom: 0,/;
// Inline styles in components (`style={{ position: "fixed", inset: 0 }}`).
const INLINE_FULL_SCREEN = /position:\s*"fixed",[^}]*\binset:\s*0\b|\binset:\s*0,[^}]*position:\s*"fixed"|position:\s*"fixed",[^}]*\btop: 0,[^}]*\bleft: 0,[^}]*\bright: 0,[^}]*\bbottom: 0\b/;

// Inline-style fixtures that mirror a layout on purpose rather than ship a modal.
const INLINE_ALLOWLIST = new Set<string>(["app/test/layout-overlap/page.tsx"]);

function tsxFiles(dir: string): string[] {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) return entry.name === "node_modules" || entry.name === "__tests__" ? [] : tsxFiles(full);
    return /\.tsx$/.test(entry.name) && !/\.(test|stories)\.tsx$/.test(entry.name) ? [full] : [];
  });
}

function offenders(files: string[]): string[] {
  const found: string[] = [];
  for (const file of files) {
    const rel = path.relative(SRC, file);
    for (const [, name, body] of fs.readFileSync(file, "utf8").matchAll(BLOCK)) {
      if (body.includes('position: "fixed"') && FULL_SCREEN.test(body) && !ALLOWLIST.has(`${rel}:${name}`)) found.push(`${rel}:${name}`);
    }
  }
  return found;
}

describe("viewportOverlay", () => {
  it("pins the frame to the visible area with full-screen fallbacks", () => {
    expect(viewportOverlay).toEqual({ position: "fixed", top: VV_TOP, left: 0, right: 0, height: VV_HEIGHT });
    expect(VV_TOP).toBe("var(--vv-top, 0px)");
    expect(VV_HEIGHT).toBe("var(--vv-height, 100dvh)");
  });

  it("scales a percentage against the visible height", () => {
    expect(visibleVh(80)).toBe("calc(var(--vv-height, 100dvh) * 0.8)");
  });

  it("has no full-screen fixed overlay on the bare layout viewport", () => {
    expect(offenders(cssTsFiles(SRC))).toEqual([]);
  });

  it("has no inline full-screen fixed overlay in components", () => {
    const found = tsxFiles(SRC).map((file) => ({ file, rel: path.relative(SRC, file) })).filter(({ file, rel }) => !INLINE_ALLOWLIST.has(rel) && INLINE_FULL_SCREEN.test(fs.readFileSync(file, "utf8"))).map(({ rel }) => rel);
    expect(found).toEqual([]);
  });

  it.each([
    ["inset: 0", 'export const overlay = style({\n  position: "fixed",\n  inset: 0,\n});\n'],
    ["a one-line block", 'export const overlay = style({ position: "fixed", inset: 0, zIndex: 1 });\n'],
    ["four zero sides", 'export const overlay = style({\n  position: "fixed",\n  top: 0,\n  left: 0,\n  right: 0,\n  bottom: 0,\n});\n'],
  ])("detects a bare overlay written as %s (the ratchet itself works)", (_label, source) => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "vvo-"));
    try {
      const file = path.join(dir, "x.css.ts");
      fs.writeFileSync(file, source);
      expect(offenders([file]).length).toBe(1);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("detects an inline fixed inset overlay", () => {
    expect(INLINE_FULL_SCREEN.test('style={{ position: "fixed", inset: 0, zIndex: 9999 }}')).toBe(true);
  });
});

describe("bottom safe-area inset", () => {
  // Docked and floating surfaces read --safe-area-bottom (zeroed while the soft keyboard is open), never env() directly.
  const RAW_ALLOWED = new Set<string>([
    "components/layout/BottomNav.css.ts", // the nav sits under the keyboard; its own inset is correct
    "components/sessions/files/StatusBar.css.ts", // transient toast; touching it trips an unrelated hardcoded-z-index lint warning
  ]);
  it("no stylesheet reads env(safe-area-inset-bottom) outside the allow-list", () => {
    const offenders = cssTsFiles(SRC)
      .map((f) => path.relative(SRC, f))
      .filter((f) => !RAW_ALLOWED.has(f) && /env\(safe-area-inset-bottom/.test(fs.readFileSync(path.join(SRC, f), "utf8")));
    expect(offenders).toEqual([]);
  });
});
