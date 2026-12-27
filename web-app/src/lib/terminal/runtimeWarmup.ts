let started = false;

/**
 * Fetches the code the first terminal selection would otherwise wait for (the detail view and the terminal
 * component chunks). Once per page, when the browser is idle; the same specifiers the lazy components import, so
 * the bundler serves both from one chunk.
 */
export function warmReviewQueueRuntime(): void {
  if (started || typeof window === "undefined") return;
  started = true;
  const run = () => {
    void import("@/components/sessions/SessionDetailView");
    void import("@/components/sessions/TerminalOutput");
  };
  if (typeof window.requestIdleCallback === "function") window.requestIdleCallback(run, { timeout: 2000 });
  else setTimeout(run, 0);
}

/** Test seam: allow the next call to run again. */
export function resetRuntimeWarmupForTest(): void {
  started = false;
}
