// Review-queue select-to-ready baseline harness (Story 1.3; re-run by Story 5.5). Run by hand, never in CI,
// and it asserts nothing about latency: it records what the browser measured.
//
//   bun scripts/review-queue-latency-check.ts run     --label A1 [--flags terminal_ws_pool=on,ghostty_renderer=on]
//   RQ_DWELL_MS=2500 RQ_WALKS=3 bun scripts/review-queue-latency-check.ts walk --label W1 [--flags ...]   (first-select slice)
//   bun scripts/review-queue-latency-check.ts compare <summary-a.json> <summary-b.json>
//   bun scripts/review-queue-latency-check.ts cleanup
//
// Target is a MANUAL instance only (docs: CLAUDE.md "Manual/interactive testing"):
//   PORT=62871 STAPLER_SQUAD_INSTANCE=<name> STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-1 STAPLER_SQUAD_REVIEW_STALENESS_THRESHOLD=24h \
//     ~/.stapler-squad/manual-builds/manual-1/stapler-squad --tmux-keep-server
// The live instance (:8543, :8444) is refused. Seeding: N sessions whose program is a fake `claude` that prints a
// realistic-size ANSI transcript, then sleeps; each session is put in the review queue with an unmatched
// PermissionRequest hook (a bash pane never reaches the idle reason, so this is the reliable way to queue it).
// Each selection is read from the `[select_to_ready]` console line plus the cm.term_latency beacon events.
import { createRequire } from "module";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { spawnSync } from "child_process";

const repoRoot = path.resolve(import.meta.dir, "..");
// scripts/ has no node_modules; Playwright lives in web-app (installed by `make build`).
const { chromium } = createRequire(path.join(repoRoot, "web-app/package.json"))("@playwright/test");

const FLAG_NAMES = ["terminal_ws_pool", "ghostty_renderer", "mobile_input_layer", "review_queue_dense_layout", "review_queue_prefetch", "review_queue_snapshot_first"];
const SELECT_STAGES = ["select_ready_cold", "select_ready_snapshot", "select_ready_warm"] as const;
const SPLIT_STAGES = ["select_to_mount", "mount_to_connect", "connect_to_first_data", "first_data_to_paint"] as const;
const VIEWPORTS = {
  desktop: { width: 1440, height: 900, mobile: false },
  mobile: { width: 390, height: 844, mobile: true },
} as const;
type ViewportName = keyof typeof VIEWPORTS;
// warm_hit stays in the type for the beacon stage map, but the page emits it only after Story 3.4 prewarm; its cell is always 0 today.
type WarmClass = "cold" | "snapshot_then_live" | "warm_hit";
type Cell = WarmClass | "cold_hubwarm" | "walk_click" | "walk_step";

interface Opts {
  base: string;
  label: string;
  sessions: number;
  samples: number;
  hubwarmSamples: number;
  viewports: ViewportName[];
  flags: Record<string, boolean>;
  outDir: string;
  seedDir: string;
  socket: string;
  maxSelections: number;
  chrome: string;
  transcriptLines: number;
}

function parseArgs(argv: string[]): { cmd: string; rest: string[]; o: Opts } {
  const [cmd = "", ...rest] = argv;
  const kv: Record<string, string> = {};
  const pos: string[] = [];
  for (let i = 0; i < rest.length; i++) {
    if (rest[i].startsWith("--")) kv[rest[i].slice(2)] = rest[++i] ?? "";
    else pos.push(rest[i]);
  }
  const flags: Record<string, boolean> = {};
  for (const pair of (kv.flags ?? "").split(",").filter(Boolean)) {
    const [k, v] = pair.split("=");
    flags[k] = v === "on" || v === "true";
  }
  const label = kv.label ?? "run";
  const o: Opts = {
    base: kv.base ?? "http://localhost:62871",
    label,
    sessions: Number(kv.sessions ?? 12),
    samples: Number(kv.samples ?? 60),
    hubwarmSamples: Number(kv["hubwarm-samples"] ?? 30),
    viewports: (kv.viewports ?? "desktop,mobile").split(",") as ViewportName[],
    flags,
    outDir: kv["out-dir"] ?? path.join(repoRoot, "project_plans/review-queue-revamp/implementation/baseline", label),
    seedDir: kv["seed-dir"] ?? path.join(os.homedir(), ".stapler-squad/rq-seed"),
    socket: validateSocket(kv.socket ?? "ssq-manual-1"),
    maxSelections: Number(kv["max-selections"] ?? 900),
    chrome: kv.chrome ?? findChrome(),
    transcriptLines: Number(kv["transcript-lines"] ?? 1500),
  };
  return { cmd, rest: pos, o };
}

function findChrome(): string {
  if (process.env.CHROME_PATH) return process.env.CHROME_PATH;
  const roots = [path.join(os.homedir(), ".cache/ms-playwright"), path.join(os.homedir(), ".cache/puppeteer/chrome")];
  for (const root of roots) {
    if (!fs.existsSync(root)) continue;
    for (const d of fs.readdirSync(root).sort().reverse()) {
      for (const rel of ["chrome-linux/chrome", "chrome-linux64/chrome"]) {
        const p = path.join(root, d, rel);
        if (fs.existsSync(p)) return p;
      }
    }
  }
  return ""; // let Playwright use its own managed browser
}

const LOOPBACK_HOSTS = new Set(["localhost", "127.0.0.1", "[::1]"]);
const MANUAL_PORT_MIN = 62871;
const MANUAL_PORT_MAX = 62880;

/** Allowlist, not denylist: only a loopback host on the manual dev port block (CLAUDE.md) is a legal target. */
export function refuseLive(base: string): void {
  const u = new URL(base);
  const port = Number(u.port);
  if (!LOOPBACK_HOSTS.has(u.hostname) || !(port >= MANUAL_PORT_MIN && port <= MANUAL_PORT_MAX)) {
    throw new Error(`refusing ${base}: this harness only targets a loopback manual instance (ports ${MANUAL_PORT_MIN}-${MANUAL_PORT_MAX})`);
  }
}

/** The private tmux socket must be a manual one, so --socket can never name the live service's server. */
export function validateSocket(name: string): string {
  if (!/^[A-Za-z0-9._][A-Za-z0-9._-]{0,63}$/.test(name) || !name.startsWith("ssq-manual-")) {
    throw new Error(`invalid --socket ${JSON.stringify(name)}: expected ssq-manual-<n> ([A-Za-z0-9._-], at most 64 chars)`);
  }
  return name;
}

/** Single-quote a string for a bash script. */
export function shQuote(v: string): string {
  return `'${v.replace(/'/g, `'\\''`)}'`;
}

// ---------- stats ----------
export function percentile(sorted: number[], p: number): number {
  if (sorted.length === 0) return NaN;
  const rank = Math.ceil((p / 100) * sorted.length);
  return sorted[Math.min(sorted.length - 1, Math.max(0, rank - 1))];
}
export function stats(values: number[]) {
  const s = [...values].sort((a, b) => a - b);
  const mean = s.reduce((a, b) => a + b, 0) / (s.length || 1);
  return { n: s.length, p50: percentile(s, 50), p95: percentile(s, 95), min: s[0] ?? NaN, max: s[s.length - 1] ?? NaN, mean };
}

// ---------- RPC ----------
async function rpc<T = any>(base: string, method: string, body: object = {}): Promise<T> {
  const r = await fetch(`${base}/api/session.v1.SessionService/${method}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error(`${method}: HTTP ${r.status} ${await r.text()}`);
  return r.json() as Promise<T>;
}
async function getFlags(base: string): Promise<Record<string, boolean>> {
  const res = await rpc<{ flags: { name: string; enabled?: boolean }[] }>(base, "GetFeatureFlags");
  const out: Record<string, boolean> = {};
  for (const f of res.flags) if (FLAG_NAMES.includes(f.name)) out[f.name] = f.enabled ?? false;
  return out;
}
async function applyFlags(base: string, want: Record<string, boolean>): Promise<Record<string, boolean>> {
  for (const [name, enabled] of Object.entries(want)) {
    await rpc(base, "UpdateFeatureFlag", { name, enabled });
    const got = (await getFlags(base))[name];
    if (got !== enabled) throw new Error(`flag ${name} did not read back as ${enabled} (got ${got})`);
  }
  return getFlags(base);
}

// ---------- seeding ----------
function mulberry32(seed: number) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** A deterministic, Claude-Code-shaped transcript: prompts, bullets, tool boxes, diffs, test output, ANSI colour. */
export function buildTranscript(lines: number, seed: number): string {
  const rnd = mulberry32(seed);
  const pick = <T,>(a: T[]) => a[Math.floor(rnd() * a.length)];
  const words = "session queue terminal stream snapshot render pool hub resize paint socket handler selection prefetch layout viewport scrollback buffer frame decode token cache metric gate flag route".split(" ");
  const sentence = (n: number) => Array.from({ length: n }, () => pick(words)).join(" ");
  const E = "\x1b[";
  const out: string[] = [];
  let turn = 0;
  while (out.length < lines) {
    turn++;
    out.push(`${E}1m> ${E}0m${E}1m${sentence(8 + Math.floor(rnd() * 8))}${E}0m`, "");
    out.push(`${E}38;5;141m●${E}0m ${sentence(18 + Math.floor(rnd() * 12))}.`);
    out.push(`  ${sentence(16 + Math.floor(rnd() * 12))}, then ${sentence(10)}.`, "");
    const tools = 2 + Math.floor(rnd() * 3);
    for (let t = 0; t < tools; t++) {
      const file = `server/services/${pick(words)}/${pick(words)}_${pick(words)}.go`;
      const kind = pick(["Read", "Update", "Bash", "Grep"]);
      out.push(`${E}38;5;141m●${E}0m ${E}1m${kind}${E}0m(${kind === "Bash" ? `go test ./${path.dirname(file)} -run Test${pick(words)}` : file})`);
      if (kind === "Update") {
        out.push(`  ⎿  Updated ${file} with ${3 + Math.floor(rnd() * 20)} additions and ${1 + Math.floor(rnd() * 9)} removals`);
        const start = 40 + Math.floor(rnd() * 400);
        for (let d = 0; d < 6 + Math.floor(rnd() * 10); d++) {
          const n = String(start + d).padStart(5);
          if (rnd() < 0.4) out.push(`${E}48;5;52m${E}38;5;210m${n} -    ${sentence(7)}(${pick(words)})${E}0m`);
          else if (rnd() < 0.6) out.push(`${E}48;5;22m${E}38;5;120m${n} +    ${sentence(8)}(${pick(words)}, ${pick(words)})${E}0m`);
          else out.push(`${E}2m${n}      ${sentence(6)}${E}0m`);
        }
      } else if (kind === "Bash") {
        out.push(`  ⎿  ok      ${file.split("/").slice(0, 3).join("/")}  ${(rnd() * 3).toFixed(3)}s`);
        for (let d = 0; d < 3 + Math.floor(rnd() * 6); d++) out.push(`     ${E}32m--- PASS${E}0m: Test${pick(words)}_${pick(words)} (${(rnd() * 0.4).toFixed(2)}s)`);
      } else {
        out.push(`  ⎿  Read ${40 + Math.floor(rnd() * 900)} lines`);
        for (let d = 0; d < 2 + Math.floor(rnd() * 4); d++) out.push(`     ${file}:${100 + Math.floor(rnd() * 600)}: ${sentence(9)}`);
      }
      out.push("");
    }
    out.push(`${E}38;5;141m●${E}0m ${sentence(22 + Math.floor(rnd() * 14))}.`, `  ${E}2m(turn ${turn}, ${(rnd() * 40).toFixed(1)}k tokens)${E}0m`, "");
  }
  return out.slice(0, lines).join("\n") + "\n";
}

interface Seeded { id: string; title: string }

function writeSeedFiles(o: Opts): string {
  fs.mkdirSync(path.join(o.seedDir, "bin"), { recursive: true });
  const transcript = path.join(o.seedDir, "transcript.txt");
  fs.writeFileSync(transcript, buildTranscript(o.transcriptLines, 41));
  const prog = path.join(o.seedDir, "bin", "claude");
  fs.writeFileSync(prog, `#!/bin/bash\ncat ${shQuote(transcript)}\necho\necho "  ? for shortcuts"\nexec sleep 1000000\n`, { mode: 0o755 });
  if (!fs.existsSync(path.join(o.seedDir, ".git"))) spawnSync("git", ["init", "-q", o.seedDir]);
  return prog;
}

async function seedSessions(o: Opts): Promise<Seeded[]> {
  const prog = writeSeedFiles(o);
  // Always recreate: the idle sweeper hibernates a session left out of the queue for 20 min, and fresh panes keep runs comparable.
  await cleanupSessions(o);
  const existing: { id: string; title: string }[] = [];
  const seeded: Seeded[] = [];
  for (let i = 1; i <= o.sessions; i++) {
    const title = `rq-seed-${String(i).padStart(2, "0")}`;
    const have = existing.find((s) => s.title === title);
    if (have) { seeded.push({ id: have.id, title }); continue; }
    const res = await rpc<{ session: { id: string } }>(o.base, "CreateSession", { title, path: o.seedDir, program: prog });
    seeded.push({ id: res.session.id, title });
    writeManifest(o, seeded);
  }
  return seeded;
}

// Records the sessions this harness created, so cleanup deletes and kills exactly those and nothing else.
const manifestPath = (o: Opts) => path.join(o.seedDir, "created-sessions.json");
function writeManifest(o: Opts, seeded: Seeded[]): void {
  fs.writeFileSync(manifestPath(o), JSON.stringify({ base: o.base, socket: o.socket, sessions: seeded }));
}
function readManifest(o: Opts): Seeded[] {
  try {
    const m = JSON.parse(fs.readFileSync(manifestPath(o), "utf8"));
    return m.base === o.base && m.socket === o.socket ? (m.sessions as Seeded[]).filter((s) => s.title.startsWith("rq-seed-")) : [];
  } catch {
    return [];
  }
}

async function cleanupSessions(o: Opts): Promise<void> {
  const created = readManifest(o);
  const existing = (await rpc<{ sessions?: { id: string; title: string }[] }>(o.base, "ListSessions")).sessions ?? [];
  const ids = new Set(created.map((c) => c.id));
  for (const s of existing.filter((x) => ids.has(x.id) && x.title.startsWith("rq-seed-"))) await rpc(o.base, "DeleteSession", { id: s.id, force: true });
  // A leftover pane with the same name makes the recreate fail its owner check; kill only panes of sessions this harness created.
  const ours = new Set(created.map((c) => `staplersquad_${c.title}`));
  const ls = spawnSync("tmux", ["-L", o.socket, "list-sessions", "-F", "#{session_name}"], { encoding: "utf8" });
  for (const name of (ls.stdout ?? "").split("\n").filter((n) => ours.has(n))) {
    spawnSync("tmux", ["-L", o.socket, "kill-session", "-t", name]);
  }
  await sleep(2000);
}

/** Keeps every seeded session in the review queue: an unmatched hook approval blocks for 4 min, so re-post before that. */
class ApprovalKeeper {
  private posted = new Map<string, number>();
  private aborts: AbortController[] = [];
  private n = 0;
  private timer?: ReturnType<typeof setInterval>;
  constructor(private base: string, private sessions: Seeded[]) {}
  private post(s: Seeded) {
    const ac = new AbortController();
    this.aborts.push(ac);
    this.posted.set(s.id, Date.now());
    void fetch(`${this.base}/api/hooks/permission-request`, {
      method: "POST", signal: ac.signal,
      headers: { "Content-Type": "application/json", "X-CS-Session-ID": s.id },
      body: JSON.stringify({ session_id: `rq-${s.id}-${this.n++}`, cwd: "/tmp", permission_mode: "default", hook_event_name: "PermissionRequest", tool_name: "Bash", tool_input: { command: `frobnicate --queue ${this.n}` } }),
    }).catch(() => {});
  }
  async start(): Promise<void> {
    await this.waitActive();
    for (const s of this.sessions) this.post(s);
    this.timer = setInterval(() => { for (const s of this.sessions) if (Date.now() - (this.posted.get(s.id) ?? 0) > 150_000) this.post(s); }, 10_000);
    const deadline = Date.now() + 90_000;
    while (Date.now() < deadline) {
      const q = await rpc<{ reviewQueue?: { items?: { sessionId: string }[] } }>(this.base, "GetReviewQueue");
      const ids = new Set((q.reviewQueue?.items ?? []).map((i) => i.sessionId));
      const missing = this.sessions.filter((s) => !ids.has(s.id) && !ids.has(s.title));
      if (missing.length === 0) return;
      for (const s of missing) if (Date.now() - (this.posted.get(s.id) ?? 0) > 8000) this.post(s); // a hook that raced session start is lost: repost
      await sleep(1000);
    }
    throw new Error("seeded sessions did not all reach the review queue within 90 s");
  }
  private async waitActive(): Promise<void> {
    const deadline = Date.now() + 90_000;
    while (Date.now() < deadline) {
      const res = await rpc<{ sessions?: { id: string; status: string }[] }>(this.base, "ListSessions");
      const active = new Set((res.sessions ?? []).filter((x) => x.status === "SESSION_STATUS_ACTIVE").map((x) => x.id));
      if (this.sessions.every((s) => active.has(s.id))) return;
      await sleep(1000);
    }
    throw new Error("seeded sessions did not all become ACTIVE within 90 s");
  }
  stop(): void { clearInterval(this.timer); for (const a of this.aborts) a.abort(); }
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

// ---------- measurement ----------
interface Sample {
  viewport: ViewportName; cell: Cell; origin: string; class: WarmClass; sessionId: string; seq: number;
  totalConsoleMs: number; totalBeaconMs?: number; stages?: Record<string, number>;
  visitIndex: number; msSinceLastLeave: number | null; poolHitExpected: boolean; renderer?: string; terminalCreate?: { buildMs: number; loadMs?: number };
}
interface BeaconEvt { stage: string; ms: number; t: number }

async function readActuator(base: string): Promise<unknown> {
  return (await fetch(`${base}/actuator/terminal-latency`)).json();
}

function tmuxScrollbackLines(socket: string, title: string): number | null {
  const r = spawnSync("tmux", ["-L", socket, "capture-pane", "-p", "-S", "-", "-t", `staplersquad_${title}`], { encoding: "utf8", maxBuffer: 64 << 20 });
  return r.status === 0 ? r.stdout.split("\n").length : null;
}

async function measureChrome(page: any, vp: ViewportName): Promise<unknown> {
  return page.evaluate((vpName: string) => {
    const vh = window.innerHeight;
    const hasHeader = !!document.querySelector("header, [role=banner]");
    const headers = Array.from(document.querySelectorAll("header, [role=banner]")).map((e) => ({ tag: e.tagName, rect: (e as HTMLElement).getBoundingClientRect().toJSON() }));
    const rows = Array.from(document.querySelectorAll<HTMLElement>('[data-testid^="review-item-"]')).filter((e) => e.getAttribute("role") === "button");
    const rects = rows.map((r) => r.getBoundingClientRect());
    const fixedBottom = Array.from(document.querySelectorAll<HTMLElement>("body *")).filter((e) => {
      const cs = getComputedStyle(e);
      const r = e.getBoundingClientRect();
      return cs.position === "fixed" && r.bottom >= vh - 1 && r.height > 20 && r.height <= 140 && r.width >= window.innerWidth * 0.9;
    }).map((e) => ({ tag: e.tagName, testid: e.getAttribute("data-testid"), height: e.getBoundingClientRect().height }));
    const bottomChrome = fixedBottom.reduce((m, e) => Math.max(m, e.height), 0);
    const firstTop = rects[0]?.top ?? null;
    const aboveFirstRow = Array.from(document.querySelectorAll<HTMLElement>('[data-testid="working-sessions-section"], [data-testid="review-queue-search"], [data-testid="queue-statistics"], [data-testid="review-queue-badge"]')).map((e) => ({ testid: e.getAttribute("data-testid"), top: Math.round(e.getBoundingClientRect().top), height: Math.round(e.getBoundingClientRect().height) }));
    return {
      viewport: vpName, innerWidth: window.innerWidth, innerHeight: vh, globalHeaderPresent: hasHeader, headers,
      aboveFirstRow, firstRowTopPx: firstTop, firstRowTopPct: firstTop === null ? null : Math.round((firstTop / vh) * 1000) / 10,
      bottomChromePx: bottomChrome, bottomFixed: fixedBottom,
      rowsAboveFold: rects.filter((r) => r.bottom <= vh - bottomChrome).length,
      rowsPartlyVisible: rects.filter((r) => r.top < vh - bottomChrome).length,
      rowHeights: rects.slice(0, 5).map((r) => Math.round(r.height)),
      pageHeightCss: getComputedStyle(document.querySelector('[data-testid="review-queue"]')?.parentElement ?? document.body).height,
    };
  }, vp);
}

/** A fresh browser context sized for `vp`, with onboarding dismissed and the approval toasts hidden. */
async function newQueueContext(browser: any, vp: ViewportName): Promise<any> {
  const cfg = VIEWPORTS[vp];
  const ctx = await browser.newContext({ viewport: { width: cfg.width, height: cfg.height }, isMobile: cfg.mobile, hasTouch: cfg.mobile, deviceScaleFactor: cfg.mobile ? 2 : 1 });
  await ctx.addInitScript(() => { localStorage.setItem("stapler-squad:onboarded", "true"); localStorage.setItem("stapler-squad:backlog-onboarded", "true");
    // The seeded approvals raise toasts that cover the modal's close button; hide the stack so clicks stay deterministic.
    document.addEventListener("DOMContentLoaded", () => {
      const st = document.createElement("style");
      st.textContent = '[data-testid="toast-stack"], [data-testid="toast-move-all-to-tray"], [data-testid="toast-overflow-chip"] { display: none !important; }';
      document.head.appendChild(st);
    });
  });
  return ctx;
}

/** Collects the `[select_to_ready]` / `[terminal_create]` console lines, cm.term_latency beacons and WS paths of a page. */
function watchPage(page: any) {
  const consoleLines: { t: number; text: string }[] = [];
  const createMarks: { t: number; renderer: string; buildMs: number; loadMs?: number }[] = [];
  const beacons: BeaconEvt[] = [];
  const wsUrls = new Set<string>();
  page.on("console", (m: any) => {
    const text = m.text();
    if (text.startsWith("[select_to_ready]")) consoleLines.push({ t: Date.now(), text });
    const c = /^\[terminal_create\] renderer=(\w+) build_ms=(\d+)(?: load_ms=(\d+))?/.exec(text);
    if (c) createMarks.push({ t: Date.now(), renderer: c[1], buildMs: Number(c[2]), loadMs: c[3] ? Number(c[3]) : undefined });
  });
  page.on("websocket", (ws: any) => wsUrls.add(new URL(ws.url()).pathname));
  page.on("request", (req: any) => {
    if (!req.url().endsWith("/api/analytics") || req.method() !== "POST") return;
    try {
      const body = JSON.parse(req.postData() ?? "{}");
      for (const e of body.events ?? []) if (e.name === "cm.term_latency" && e.labels?.stage) beacons.push({ stage: e.labels.stage, ms: e.duration_ms, t: Date.now() });
    } catch { /* partial body: ignore */ }
  });
  return { consoleLines, createMarks, beacons, wsUrls };
}

/** Join beacon groups to console samples by order: a select_ready_* event starts a group; a cold one carries 4 splits. */
function joinBeacons(beacons: BeaconEvt[], mine: Sample[]): number {
  const sel = beacons.filter((b) => (SELECT_STAGES as readonly string[]).includes(b.stage) || (SPLIT_STAGES as readonly string[]).includes(b.stage));
  const groups: { total: BeaconEvt; stages: Record<string, number> }[] = [];
  for (let k = 0; k < sel.length; k++) {
    if (!(SELECT_STAGES as readonly string[]).includes(sel[k].stage)) continue;
    const g = { total: sel[k], stages: {} as Record<string, number> };
    for (let j = k + 1; j < sel.length && (SPLIT_STAGES as readonly string[]).includes(sel[j].stage); j++) g.stages[sel[j].stage] = sel[j].ms;
    groups.push(g);
  }
  mine.forEach((s, idx) => {
    const g = groups[idx];
    if (g && g.total.stage === `select_ready_${s.class === "snapshot_then_live" ? "snapshot" : s.class === "warm_hit" ? "warm" : "cold"}` && Math.abs(g.total.ms - s.totalConsoleMs) <= 6) {
      s.totalBeaconMs = g.total.ms;
      s.stages = g.stages;
    }
  });
  return groups.length;
}

async function runViewport(o: Opts, vp: ViewportName, seededSessions: Seeded[], browser: any, rawOut: Sample[], notes: any): Promise<void> {
  const cfg = VIEWPORTS[vp];
  // The queue keys rows and the ?session= param by session title (ReviewItem.sessionId), not by the UUID.
  const seeded = seededSessions.map((s) => ({ id: s.title, title: s.title }));
  const ctx = await newQueueContext(browser, vp);
  const page = await ctx.newPage();
  // A second page makes headless Chrome throttle the first page's requestAnimationFrame (two frames then cost ~2 s), so the
  // helper that holds a second hub subscriber (hub-warm cell) is created only for phase 2 and closed again.
  let helper: any = null;
  const { consoleLines, createMarks, beacons, wsUrls } = watchPage(page);

  const url = `${o.base}/review-queue`;
  // Flags such as ghostty_renderer are read from localStorage at first mount, so prime them with one load and measure after a reload.
  await page.goto(url);
  await sleep(2500);
  await page.reload();
  console.log(`${vp}: primed, waiting for ${o.sessions} rows`);
  await page.waitForSelector('[data-testid="review-queue-loaded"]', { timeout: 30_000, state: "attached" });
  await page.waitForFunction((n: number) => document.querySelectorAll('[data-testid^="review-item-"][role="button"]').length >= n, o.sessions, { timeout: 60_000 });
  await sleep(1500);
  notes.chrome[vp] = await measureChrome(page, vp);
  await page.screenshot({ path: path.join(o.outDir, `queue-${cfg.width}x${cfg.height}.png`) });

  const rowFor = (id: string) => page.locator(`[data-testid="review-item-${id}"][role="button"]`).first();
  const lastLeave = new Map<string, number>();
  const visits = new Map<string, number>();
  const counts: Record<Cell, number> = { cold: 0, snapshot_then_live: 0, warm_hit: 0, cold_hubwarm: 0 };
  const quota = (c: Cell) => (c === "cold_hubwarm" ? o.hubwarmSamples : o.samples);
  let seq = 0;
  const loadStart = os.loadavg()[0];

  const awaitLine = async (before: number, timeoutMs = 12_000) => {
    const end = Date.now() + timeoutMs;
    while (Date.now() < end) {
      if (consoleLines.length > before) return consoleLines[before];
      await sleep(40);
    }
    return null;
  };
  const record = (line: { t: number; text: string }, id: string, cell: Cell, expectPool: boolean) => {
    const m = /origin=(\w+) class=(\w+) total=(\d+)ms/.exec(line.text);
    if (!m) return;
    const klass = m[2] as WarmClass;
    const created = [...createMarks].reverse().find((c) => c.t <= line.t + 50 && c.t >= line.t - 15_000);
    const cellOut: Cell = cell === "cold_hubwarm" && klass === "cold" ? "cold_hubwarm" : klass;
    const visit = (visits.get(id) ?? 0) + 1;
    visits.set(id, visit);
    rawOut.push({
      viewport: vp, cell: cellOut, origin: m[1], class: klass, sessionId: id, seq: seq++, totalConsoleMs: Number(m[3]),
      visitIndex: visit, msSinceLastLeave: lastLeave.has(id) ? line.t - lastLeave.get(id)! : null, poolHitExpected: expectPool,
      renderer: created?.renderer, terminalCreate: created ? { buildMs: created.buildMs, loadMs: created.loadMs } : undefined,
    });
    counts[cellOut]++;
    if (seq % 10 === 0) console.log(`${vp} seq=${seq} counts=${JSON.stringify(counts)} last=${m[2]}/${m[3]}ms`);
  };
  const closeModal = async (id: string) => {
    // Escape would land in the focused terminal (and type ^[ into the pane), so use the detail header's close button.
    await page.locator('[role="dialog"] button[aria-label="Close"]').first().click({ timeout: 5000 });
    lastLeave.set(id, Date.now());
    await page.waitForSelector('[role="dialog"]', { state: "detached", timeout: 5000 }).catch(() => {});
    await sleep(250);
  };
  // Approvals expire and are re-posted, which makes the queue freeze its list behind a "N new items added" banner.
  const refreshQueueIfStale = async () => {
    const banner = page.getByText(/new items? added/i).first();
    if (await banner.isVisible().catch(() => false)) {
      await banner.click({ timeout: 3000 }).catch(() => {});
      await sleep(800);
    }
  };
  const select = async (id: string, how: "click" | "step", cell: Cell) => {
    await page.bringToFront();
    const before = consoleLines.length;
    if (how === "click") {
      await refreshQueueIfStale();
      await rowFor(id).click({ timeout: 8000 });
    }
    else await page.locator('[role="dialog"] button[aria-label^="Next session"]').first().click({ timeout: 5000 });
    const line = await awaitLine(before);
    console.log(`  ${how} ${id.slice(0, 8)} -> ${line ? line.text : "NO LINE"}`);
    const sid = how === "step" ? (new URL(page.url()).searchParams.get("session") ?? id) : id;
    if (line) record(line, sid, cell, false);
    await sleep(350); // let first-data and resize settle so the next selection starts from rest
    return sid;
  };

  console.log(`${vp}: phase 1`);
  // Phase 1: round-robin cold selections; every 4th steps with Shift+ArrowRight, else re-select at once for snapshot_then_live.
  let i = 0;
  let selections = 0;
  let consecutiveErrors = 0;
  while (!(counts.cold >= quota("cold") && counts.snapshot_then_live >= quota("snapshot_then_live")) && selections < o.maxSelections) {
    const s = seeded[i++ % seeded.length];
    try {
      await select(s.id, "click", "cold");
      consecutiveErrors = 0;
      selections++;
      let open = s.id;
      if (i % 4 === 0) {
        open = await select(s.id, "step", "cold");
        selections++;
      } else if (counts.snapshot_then_live < quota("snapshot_then_live")) {
        await closeModal(s.id);
        await select(s.id, "click", "snapshot_then_live");
        selections++;
      }
      await closeModal(open);
    } catch (e) {
      notes.errors.push(`${vp} phase1 ${s.title}: ${String(e).slice(0, 200)}`);
      if (++consecutiveErrors > 6) { notes.errors.push(`${vp}: 6 consecutive errors, phase 1 stopped early`); break; }
      console.log(`  ERROR ${notes.errors[notes.errors.length - 1]}`);
      await page.screenshot({ path: path.join(o.outDir, `error-${vp}-${notes.errors.length}.png`), timeout: 5000 }).catch(() => {});
      await page.locator('[role="dialog"] button[aria-label="Close"]').first().click({ timeout: 2000 }).catch(() => {});
      await sleep(500);
    }
  }

  console.log(`${vp}: phase 2`);
  if (o.hubwarmSamples > 0) helper = await ctx.newPage();
  // Phase 2: cold client, warm hub (a second page already holds a subscriber, so the hub is not in its 5 s teardown grace).
  let h = 0;
  while (counts.cold_hubwarm < quota("cold_hubwarm") && selections < o.maxSelections * 2) {
    const s = seeded[(h++ * 5 + 3) % seeded.length];
    try {
      await helper.goto(`${o.base}/review-queue?session=${s.id}`);
      await helper.waitForSelector('[role="dialog"]', { timeout: 15_000 });
      await sleep(2500);
      // Evict the main page's pool entry for s by visiting nine other sessions first is too slow; the pool entry only exists
      // after a visit, so s must not have been visited in the last 8 selections (phase-1 order guarantees it for this stride).
      await select(s.id, "click", "cold_hubwarm");
      selections++;
      await closeModal(s.id);
      await helper.goto("about:blank");
      await sleep(6000); // hub teardown grace is 5 s (streamhub.DefaultHubTeardownGrace): let it expire so the next one starts equally
    } catch (e) {
      notes.errors.push(`${vp} phase2 ${s.title}: ${String(e).slice(0, 200)}`);
      await page.locator('[role="dialog"] button[aria-label="Close"]').first().click({ timeout: 2000 }).catch(() => {});
    }
  }

  await helper?.close();
  await page.bringToFront();
  await sleep(22_000); // the analytics batch flushes every 20 s
  await page.evaluate(() => window.dispatchEvent(new Event("pagehide"))).catch(() => {});
  await sleep(1500);

  const mine = rawOut.filter((s) => s.viewport === vp).sort((a, b) => a.seq - b.seq);
  notes.beaconJoin[vp] = { consoleSamples: mine.length, beaconGroups: joinBeacons(beacons, mine) };
  notes.wsPaths[vp] = [...wsUrls];
  notes.load[vp] = { start: loadStart, end: os.loadavg()[0] };
  notes.counts[vp] = counts;
  await ctx.close();
}

function summarize(samples: Sample[]) {
  const out: Record<string, Record<string, Record<string, ReturnType<typeof stats>>>> = {};
  const keys = new Set(samples.map((s) => `${s.viewport}|${s.cell}`));
  for (const key of keys) {
    const [vp, cellName] = key.split("|");
    const group = samples.filter((s) => s.viewport === vp && s.cell === cellName);
    const stages: Record<string, number[]> = { total_console: group.map((s) => s.totalConsoleMs) };
    for (const s of group) {
      const total = `select_ready_${s.class === "snapshot_then_live" ? "snapshot" : s.class === "warm_hit" ? "warm" : "cold"}`;
      if (s.totalBeaconMs !== undefined) (stages[total] ??= []).push(s.totalBeaconMs);
      for (const [k, v] of Object.entries(s.stages ?? {})) (stages[k] ??= []).push(v);
      if (s.terminalCreate) (stages["terminal_create_build"] ??= []).push(s.terminalCreate.buildMs);
      if (s.terminalCreate?.loadMs !== undefined) (stages["terminal_create_load"] ??= []).push(s.terminalCreate.loadMs);
    }
    ((out[vp] ??= {})[cellName]) = Object.fromEntries(Object.entries(stages).map(([k, v]) => [k, stats(v)]));
  }
  return out;
}

/** Panes of never-viewed sessions sit at the size they were created with; put the seeds back there so a walk's first attach has to resize. */
function resetPaneSizes(o: Opts, seeded: Seeded[]): void {
  for (const s of seeded) spawnSync("tmux", ["-L", o.socket, "resize-window", "-t", `staplersquad_${s.title}`, "-x", "80", "-y", "24"]);
}

/**
 * Operator walk: open the first queue row, then dwell and step to the next item `steps` times, once per page load.
 * Every item is a first select for that page load and (after resetPaneSizes) a first attach for its pane, which is
 * the case the review queue hits for work nobody has looked at yet. A prefetch flag, when on, has the dwell to warm.
 */
async function walk(o: Opts, dwellMs: number, walks: number): Promise<void> {
  refuseLive(o.base);
  fs.mkdirSync(o.outDir, { recursive: true });
  const flagsApplied = Object.keys(o.flags).length ? await applyFlags(o.base, o.flags) : await getFlags(o.base);
  const seeded = await seedSessions(o);
  await sleep(4000);
  const keeper = new ApprovalKeeper(o.base, seeded);
  await keeper.start();
  const browser = await chromium.launch({ headless: true, ...(o.chrome ? { executablePath: o.chrome } : {}), args: ["--no-sandbox"] });
  const samples: Sample[] = [];
  const notes: any = { errors: [], beaconJoin: {}, dwellMs, walks };
  try {
    for (const vp of o.viewports) {
      const ctx = await newQueueContext(browser, vp);
      const page = await ctx.newPage();
      const { consoleLines, beacons } = watchPage(page);
      const url = `${o.base}/review-queue`;
      await page.goto(url);
      await sleep(2500);
      let seq = 0;
      for (let w = 0; w < walks; w++) {
        try {
          // Wait out hub teardown (5 s grace) so no walk starts on a warm hub, then shrink every pane.
          await sleep(7000);
          resetPaneSizes(o, seeded);
          await page.reload();
          await page.waitForSelector('[data-testid="review-queue-loaded"]', { timeout: 30_000, state: "attached" });
          await page.waitForFunction((n: number) => document.querySelectorAll('[data-testid^="review-item-"][role="button"]').length >= n, o.sessions, { timeout: 60_000 });
          await sleep(2500);
          await page.bringToFront();
          for (let k = 0; k < o.sessions; k++) {
            const before = consoleLines.length;
            if (k === 0) await page.locator('[data-testid^="review-item-"][role="button"]').first().click({ timeout: 8000 });
            else await page.locator('[role="dialog"] button[aria-label^="Next session"]').first().click({ timeout: 5000 });
            const end = Date.now() + 12_000;
            while (consoleLines.length <= before && Date.now() < end) await sleep(40);
            const line = consoleLines[before];
            const m = line && /origin=(\w+) class=(\w+) total=(\d+)ms/.exec(line.text);
            const sid = new URL(page.url()).searchParams.get("session") ?? `idx${k}`;
            console.log(`  walk ${w} ${vp} #${k} ${sid} -> ${line ? line.text : "NO LINE"}`);
            if (m) samples.push({ viewport: vp, cell: k === 0 ? "walk_click" : "walk_step", origin: m[1], class: m[2] as WarmClass, sessionId: sid, seq: seq++, totalConsoleMs: Number(m[3]), visitIndex: w, msSinceLastLeave: null, poolHitExpected: false });
            await sleep(dwellMs);
          }
          await page.locator('[role="dialog"] button[aria-label="Close"]').first().click({ timeout: 5000 }).catch(() => {});
        } catch (e) {
          notes.errors.push(`${vp} walk ${w}: ${String(e).slice(0, 200)}`);
          console.log(`  ERROR ${notes.errors[notes.errors.length - 1]}`);
        }
      }
      await sleep(22_000); // the analytics batch flushes every 20 s
      await page.evaluate(() => window.dispatchEvent(new Event("pagehide"))).catch(() => {});
      await sleep(1500);
      notes.beaconJoin[vp] = { consoleSamples: seq, beaconGroups: joinBeacons(beacons, samples.filter((x) => x.viewport === vp).sort((a, b) => a.seq - b.seq)) };
      await ctx.close();
    }
  } finally {
    await browser.close();
    keeper.stop();
  }
  const actuatorAfter = await readActuator(o.base);
  fs.writeFileSync(path.join(o.outDir, "walk-raw.json"), JSON.stringify({ meta: { label: o.label, flagsApplied, dwellMs, walks, notes }, samples, actuatorAfter }));
  fs.writeFileSync(path.join(o.outDir, "walk-summary.json"), JSON.stringify({ meta: { label: o.label, flagsApplied, dwellMs, walks, notes }, summary: summarize(samples) }, null, 1));
  for (const [vp, cells] of Object.entries(summarize(samples))) for (const [cell, st] of Object.entries(cells)) {
    const stg = Object.entries(st).filter(([k]) => !k.startsWith("total") && !k.startsWith("select_ready")).map(([k, v]) => `${k}=${v.p50}`).join(" ");
    console.log(vp, cell, "n=" + st.total_console.n, "p50=" + st.total_console.p50, "p95=" + st.total_console.p95, stg);
  }
}

async function run(o: Opts): Promise<void> {
  refuseLive(o.base);
  const flagsBefore = await getFlags(o.base);
  try {
    await runWithFlags(o, flagsBefore);
  } finally {
    const restore = Object.fromEntries(Object.keys(o.flags).filter((k) => k in flagsBefore).map((k) => [k, flagsBefore[k]]));
    if (Object.keys(restore).length) {
      await applyFlags(o.base, restore);
      console.log(`restored flags: ${JSON.stringify(restore)}`);
    }
  }
}

async function runWithFlags(o: Opts, flagsBefore: Record<string, boolean>): Promise<void> {
  fs.mkdirSync(o.outDir, { recursive: true });
  const flagsApplied = Object.keys(o.flags).length ? await applyFlags(o.base, o.flags) : flagsBefore;
  const seeded = await seedSessions(o);
  await sleep(4000);
  const scrollback = Object.fromEntries(seeded.slice(0, 3).map((s) => [s.title, tmuxScrollbackLines(o.socket, s.title)]));
  const keeper = new ApprovalKeeper(o.base, seeded);
  await keeper.start();

  const actuatorBefore = await readActuator(o.base);
  const browser = await chromium.launch({ headless: true, ...(o.chrome ? { executablePath: o.chrome } : {}), args: ["--no-sandbox"] });
  const samples: Sample[] = [];
  const notes: any = { chrome: {}, errors: [], beaconJoin: {}, wsPaths: {}, load: {}, counts: {} };
  const startedAt = new Date().toISOString();
  try {
    for (const vp of o.viewports) {
      try {
        await runViewport(o, vp, seeded, browser, samples, notes);
      } catch (e) {
        notes.errors.push(`${vp} ABORTED: ${String(e).slice(0, 300)}`);
        console.log(`  ${notes.errors[notes.errors.length - 1]}`);
      }
      fs.writeFileSync(path.join(o.outDir, `raw-partial-${vp}.json`), JSON.stringify({ samples: samples.filter((x) => x.viewport === vp), notes }));
    }
  } finally {
    await browser.close();
    keeper.stop();
  }
  const actuatorAfter = await readActuator(o.base);

  const meta = {
    label: o.label, startedAt, finishedAt: new Date().toISOString(), base: o.base, sessions: o.sessions, targetSamplesPerCell: o.samples, hubwarmSamples: o.hubwarmSamples,
    flagsBefore, flagsApplied, transcriptLines: o.transcriptLines, tmuxScrollbackLinesSample: scrollback, chrome: o.chrome ? `${path.basename(path.dirname(path.dirname(o.chrome)))} (${path.basename(o.chrome)})` : "playwright-managed",
    host: { cpus: os.cpus().length, loadavgEnd: os.loadavg() }, notes,
  };
  // Committed artifacts must not carry the operator's absolute home path.
  const scrub = (json: string) => json.split(os.homedir()).join("~");
  fs.writeFileSync(path.join(o.outDir, "raw.json"), scrub(JSON.stringify({ meta, samples, actuatorBefore, actuatorAfter })));
  fs.writeFileSync(path.join(o.outDir, "summary.json"), scrub(JSON.stringify({ meta, summary: summarize(samples) }, null, 1)));
  console.log(`wrote ${o.outDir}`);
  for (const [vp, cells] of Object.entries(summarize(samples))) for (const [cell, st] of Object.entries(cells)) console.log(vp, cell, "n=" + st.total_console.n, "p50=" + st.total_console.p50, "p95=" + st.total_console.p95);
}

/** CV of p50 across two runs (n=2): sample stdev / mean = (|a-b|/sqrt2) / ((a+b)/2). */
function compare(aPath: string, bPath: string): void {
  const a = JSON.parse(fs.readFileSync(aPath, "utf8")).summary;
  const b = JSON.parse(fs.readFileSync(bPath, "utf8")).summary;
  const rows: string[] = ["viewport | cell | stage | p50 A | p50 B | CV%"];
  for (const vp of Object.keys(a)) for (const cell of Object.keys(a[vp])) for (const stage of Object.keys(a[vp][cell])) {
    const x = a[vp][cell][stage]?.p50, y = b[vp]?.[cell]?.[stage]?.p50;
    if (x === undefined || y === undefined || !(x + y > 0)) continue;
    const cv = (Math.abs(x - y) / Math.SQRT2) / ((x + y) / 2) * 100;
    rows.push(`${vp} | ${cell} | ${stage} | ${x} | ${y} | ${cv.toFixed(1)}`);
  }
  console.log(rows.join("\n"));
}

if (import.meta.main) {
  const { cmd, rest, o } = parseArgs(process.argv.slice(2));
  if (cmd === "run") await run(o);
  else if (cmd === "walk") await walk(o, Number(process.env.RQ_DWELL_MS ?? 2500), Number(process.env.RQ_WALKS ?? 3));
  else if (cmd === "compare") compare(rest[0], rest[1]);
  else if (cmd === "cleanup") { refuseLive(o.base); await cleanupSessions(o); console.log("seeded sessions deleted"); }
  else console.log("usage: run --label L [--flags a=on,b=off] | compare A.json B.json | cleanup  (see header comment)");
}
