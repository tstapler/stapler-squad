/**
 * Which link is under a viewport point, for touch taps. Ghostty implements it (ghosttyLinkSurface.ts) on top of the
 * same detector GhosttyWebLinksAddon registers, so a tap and a click agree. xterm taps still go through
 * @xterm/addon-web-links itself.
 *
 *  - `linkAt` takes viewport client coordinates and resolves the http(s) URL covering that cell, or undefined.
 *  - It never throws and never resolves a non-http(s) URL; failures resolve undefined.
 */
export interface TerminalLinkSurface {
  linkAt(clientX: number, clientY: number): Promise<string | undefined>;
}
