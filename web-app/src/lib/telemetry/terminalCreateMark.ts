/** Console-only Terminal construction time (never a beacon), read by scripts/review-queue-latency-check.ts for the prewarm ceiling. */
export function logTerminalCreate(renderer: "xterm" | "ghostty", buildMs: number, loadMs?: number): void {
  const load = loadMs === undefined ? "" : ` load_ms=${Math.round(loadMs)}`;
  console.debug(`[terminal_create] renderer=${renderer} build_ms=${Math.round(buildMs)}${load}`);
}
