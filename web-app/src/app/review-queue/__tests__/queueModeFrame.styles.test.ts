import { readFileSync, readdirSync, statSync } from "fs";
import { join } from "path";

// vanilla-extract is mocked in jest, so the viewport contract is pinned against the style sources.
const read = (rel: string) => readFileSync(join(__dirname, rel), "utf8");
const pageCss = read("../page.css.ts");
const frameCss = read("../../../components/sessions/queue/QueueModeFrame.css.ts");

describe("queue-mode viewport contract (ADR-041)", () => {
  it("zeroes --header-height on the frame wrapper only", () => {
    expect(frameCss).toMatch(/"--header-height": "0px"/);
    expect(frameCss).toMatch(/display: "contents"/);
  });

  it("modal heights read --rq-vh, which the frame binds to --viewport-height, never raw 100dvh alone", () => {
    expect(frameCss).toMatch(/"--rq-vh": "var\(--viewport-height, 100dvh\)"/);
    const modalHeights = pageCss.match(/(?:maxHeight|height): "calc\([^"]*100dvh[^"]*"/g) ?? [];
    expect(modalHeights.length).toBeGreaterThan(0);
    for (const line of modalHeights) expect(line).toMatch(/var\(--(rq-vh|viewport-height), 100dvh\)/);
    expect(pageCss.match(/calc\(100dvh/g)).toBeNull();
  });

  it("keeps the legacy page height as the fallback so flag-off computes what main computes", () => {
    expect(pageCss).toContain("var(--rq-page-height, calc(var(--viewport-height, 100dvh) - var(--header-height)))");
    expect(pageCss).toContain('paddingTop: "var(--header-height)"');
  });

  it("pads the phone modal by the safe-area bottom through the frame, with a zero legacy fallback", () => {
    expect(pageCss).toContain('paddingBottom: "var(--rq-modal-pad-bottom, 0px)"');
    expect(frameCss).toContain("var(--safe-area-bottom, 0px)");
  });

  it("subtracts the fixed BottomNav from the page height at phone widths", () => {
    expect(frameCss).toMatch(/max-width: 899px[\s\S]*--bottom-nav-height, 72px/);
  });

  it("is mounted by the review-queue page alone, so other routes keep main's --header-height", () => {
    const srcRoot = join(__dirname, "../../..");
    const importers: string[] = [];
    const walk = (dir: string) => {
      for (const name of readdirSync(dir)) {
        const p = join(dir, name);
        if (statSync(p).isDirectory()) { if (name !== "__tests__" && name !== "gen") walk(p); continue; }
        if (/\.(tsx?|ts)$/.test(name) && !name.includes(".test.") && readFileSync(p, "utf8").includes("QueueModeFrame")) importers.push(p.slice(srcRoot.length));
      }
    };
    walk(srcRoot);
    expect(importers.sort()).toEqual([
      "/app/review-queue/page.tsx",
      "/components/sessions/queue/QueueModeFrame.tsx",
    ]);
  });
});

describe("landscape phone modal", () => {
  it("pins the modal to the visual viewport for a short coarse-pointer screen too, in both the frame and the page", () => {
    const query = read("../../../components/sessions/queue/phoneModalQuery.ts");
    expect(query).toContain("(max-height: 500px) and (pointer: coarse)");
    expect(frameCss).toContain("[PHONE_MODAL_QUERY]");
    expect(pageCss.match(/\[PHONE_MODAL_QUERY\]/g)).toHaveLength(2);
  });
});
