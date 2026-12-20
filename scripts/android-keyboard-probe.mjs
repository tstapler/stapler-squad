#!/usr/bin/env node
// Opt-in: drives Chrome for Android on an emulator or device (Playwright's experimental `_android`) with a REAL soft
// keyboard, opens the review-queue detail, and prints the viewport numbers plus the dialog's gap above the keyboard.
// Not run in CI. Setup and caveats: docs/how-to/test-mobile-keyboard-layout.md
//   node scripts/android-keyboard-probe.mjs --url http://localhost:62871 --session <live session id> [--safe-area-px 52] [--out DIR]
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const { _android: android } = createRequire(join(root, "tests/e2e/package.json"))("playwright-core");

const args = Object.fromEntries(process.argv.slice(2).reduce((acc, a, i, all) => (a.startsWith("--") ? [...acc, [a.slice(2), all[i + 1]]] : acc), []));
const url = args.url ?? "http://localhost:62871";
const sid = args.session;
if (!sid) throw new Error("--session <id> of a live session on that server is required (the terminal needs a real stream)");
const out = args.out ?? join(root, "test-results", "android-keyboard");
mkdirSync(out, { recursive: true });

const [device] = await android.devices();
if (!device) throw new Error("no adb device: start the emulator and run `adb reverse tcp:<port> tcp:<port>`");
await device.shell("am force-stop com.android.chrome");
const context = await device.launchBrowser({ viewport: null });
try {
const page = await context.newPage();

const FLAGS = ["review_queue_dense_layout", "review_queue_prefetch"];
await page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
if (args["safe-area-px"]) {
  // Chrome 113 has no Emulation.setSafeAreaInsetsOverride; a :root rule stands in for env(). ViewportProvider's inline 0px overrides it.
  await page.addInitScript((px) => {
    document.addEventListener("DOMContentLoaded", () => {
      const st = document.createElement("style");
      st.textContent = `:root{--safe-area-bottom:${px}px}`;
      document.head.appendChild(st);
    });
  }, args["safe-area-px"]);
}
const item = { sessionId: sid, sessionName: "keyboard-probe", reason: "ATTENTION_REASON_STALE", priority: "PRIORITY_MEDIUM", detectedAt: new Date(Date.now() - 7 * 60000).toISOString(), context: "No activity for 14m0s", program: "bash", branch: "main", path: "/tmp", tags: [], category: "", metadata: {} };
await page.route("**/GetReviewQueue", (r) => r.fulfill({ json: { reviewQueue: { totalItems: 1, items: [item], byPriority: {}, byReason: {}, averageAgeSeconds: "0", oldestItemId: sid, oldestAgeSeconds: "0" } } }));
await page.route("**/WatchReviewQueue", (r) => r.abort());
await page.route("**/GetFeatureFlags", async (r) => {
  const res = await r.fetch();
  const body = await res.json();
  const flags = (body.flags ?? []).filter((f) => !FLAGS.includes(f.name)).concat(FLAGS.map((name) => ({ name, enabled: true, scopes: [] })));
  await r.fulfill({ response: res, json: { ...body, flags } });
});

const measure = () => page.evaluate(() => {
  const vv = window.visualViewport;
  const dialog = document.querySelector('[role="dialog"]')?.getBoundingClientRect();
  const cs = getComputedStyle(document.documentElement);
  return {
    innerHeight: innerHeight, vvHeight: vv.height, vvOffsetTop: vv.offsetTop, clientHeight: document.documentElement.clientHeight,
    keyboardVar: cs.getPropertyValue("--keyboard-height"), safeAreaBottom: cs.getPropertyValue("--safe-area-bottom"),
    dialogBottom: dialog?.bottom, innerWidth: innerWidth, outerHeight: outerHeight, screen: `${screen.width}x${screen.height}`, vvScale: vv.scale, vvPageTop: vv.pageTop, vvTopVar: cs.getPropertyValue("--vv-top"), vvHeightVar: cs.getPropertyValue("--vv-height"), deadBandCssPx: dialog ? Math.round(vv.offsetTop + vv.height - dialog.bottom) : null, dpr: devicePixelRatio,
  };
});

await page.goto(`${url}/review-queue`);
await page.getByTestId(`review-item-${sid}`).first().click();
// A mouse click focuses the terminal, which raises the keyboard; wait for the visual viewport to shrink.
await page.waitForFunction(() => document.documentElement.dataset.vkb === "1", null, { timeout: 15000 });
await page.waitForTimeout(1000);
console.log(JSON.stringify(await measure(), null, 2));
await device.screenshot({ path: join(out, "keyboard-open.png") });
console.error(`screenshot: ${join(out, "keyboard-open.png")}`);
} finally {
  await context.close();
  await device.close();
}
