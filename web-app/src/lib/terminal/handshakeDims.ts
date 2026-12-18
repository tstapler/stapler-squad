/**
 * Smallest terminal size the client sends to the server. Mirrors the server's
 * nudge guard (`cols < 2 || rows < 1`, Task 3.1.2c): a hidden (`display:none`)
 * container fits to 0x0 or 1x1, and that must never reach tmux.
 */
export const MIN_HANDSHAKE_COLS = 2;
export const MIN_HANDSHAKE_ROWS = 1;

export function isUsableTerminalSize(cols: number | undefined, rows: number | undefined): boolean {
  return (
    cols !== undefined &&
    rows !== undefined &&
    cols >= MIN_HANDSHAKE_COLS &&
    rows >= MIN_HANDSHAKE_ROWS
  );
}

let lastHandshakeSize: { cols: number; rows: number } | null = null;

/** The size of the most recent real attach, so prewarm probes ask the server for the size the next attach will. */
export function rememberHandshakeSize(cols: number, rows: number): void {
  lastHandshakeSize = { cols, rows };
}

export function lastHandshakeSizeHint(): { cols: number; rows: number } | null {
  return lastHandshakeSize;
}

/** Test seam: forget the remembered size. */
export function forgetHandshakeSizeForTest(): void {
  lastHandshakeSize = null;
}
