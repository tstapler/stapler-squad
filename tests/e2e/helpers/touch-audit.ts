import type { Page } from '@playwright/test';

/** Smallest target edge in device-independent px: what a thumb meets, whatever zoom the browser applies. */
export const MIN_TARGET_DP = 44;

/**
 * Audits every visible interactive element in the topmost dialog (else the page), discovered by role/tag so a
 * new control is covered without being listed. A target fails when it is smaller than MIN_TARGET_DP physically,
 * cut off (vertical scrollers excepted), covered by something else, or overlapping another target.
 */
export async function auditTouchTargets(page: Page, within?: string): Promise<{ audited: number; violations: string[] }> {
  return page.evaluate(({ minDp, within }) => {
    const portrait = window.innerHeight >= window.innerWidth;
    const screenWidth = portrait ? Math.min(screen.width, screen.height) : Math.max(screen.width, screen.height);
    const dpPerCssPx = Math.min(1, screenWidth / window.innerWidth);
    const visibleHeight = window.visualViewport?.height ?? window.innerHeight;
    // A mounted but hidden dialog must not become the root: it would audit nothing and pass.
    const dialogs = Array.from(document.querySelectorAll('[role="dialog"]')).filter((d) => d.getClientRects().length > 0 && getComputedStyle(d).visibility !== 'hidden');
    const root: Element = (within ? document.querySelector(within) : null) ?? (dialogs[dialogs.length - 1] ?? document.body);
    const selector = 'button, a[href], input:not([type="hidden"]), select, textarea, summary, [tabindex]:not([tabindex="-1"]), ' +
      ['button', 'tab', 'menuitem', 'checkbox', 'switch', 'option', 'link'].map((r) => `[role="${r}"]`).join(', ');

    const name = (el: Element) => {
      const label = el.getAttribute('data-testid') ?? el.getAttribute('aria-label') ?? el.textContent?.trim().slice(0, 30);
      return `${el.tagName.toLowerCase()}[${label}]`;
    };
    const targets = Array.from(root.querySelectorAll<HTMLElement>(selector)).filter((el) => {
      // The terminal surface (xterm's hidden textarea and accessibility tree) is not a tap target.
      if (el.closest('.xterm')) return false;
      if (el.getAttribute('role') === 'dialog') return false;
      const r = el.getBoundingClientRect();
      const cs = getComputedStyle(el);
      // display:none has no client rects; a 1x1 box is the screen-reader-only pattern. A collapsed button is neither.
      if (el.getClientRects().length === 0 || (r.width <= 1 && r.height <= 1)) return false;
      return cs.visibility !== 'hidden' && cs.pointerEvents !== 'none' && !el.closest('[inert]');
    });

    const violations: string[] = [];
    const shown: number[] = [];
    const rects = targets.map((el) => el.getBoundingClientRect());
    targets.forEach((el, i) => {
      const r = rects[i];
      const w = r.width * dpPerCssPx;
      const h = r.height * dpPerCssPx;
      if (w < minDp - 0.5 || h < minDp - 0.5) violations.push(`small ${name(el)} ${w.toFixed(0)}x${h.toFixed(0)}dp`);

      // Boxes that clip this element, nearest first. A position:fixed box escapes everything above it.
      const clippers: { box: DOMRect; scrollsY: boolean }[] = [];
      for (let p: Element | null = el; p && p !== document.documentElement; p = p.parentElement) {
        const cs = getComputedStyle(p);
        if (p !== el && (cs.overflowX !== 'visible' || cs.overflowY !== 'visible')) {
          const scrollsY = (cs.overflowY === 'auto' || cs.overflowY === 'scroll') && p.scrollHeight > p.clientHeight + 1;
          clippers.push({ box: p.getBoundingClientRect(), scrollsY });
        }
        if (cs.position === 'fixed') break;
      }
      const viewport = new DOMRect(0, 0, window.innerWidth, visibleHeight);
      const cutsX = (b: DOMRect, o: DOMRect) => o.left < b.left - 1 || o.right > b.right + 1;
      const cutsY = (b: DOMRect, o: DOMRect) => o.top < b.top - 1 || o.bottom > b.bottom + 1;
      const boxes = [...clippers.map((c) => c.box), viewport];
      const nearestY = boxes.findIndex((b) => cutsY(b, r));
      // Scrolled out of view is excused only if what cuts it first is a scroller that is itself wholly on screen.
      const scroller = nearestY >= 0 ? clippers[nearestY] : undefined;
      const scrolledAway = !!scroller?.scrollsY && scroller.box.height > 0 && !boxes.slice(nearestY + 1).some((b) => cutsY(b, scroller.box));
      if (boxes.some((b) => cutsX(b, r)) || (nearestY >= 0 && !scrolledAway)) {
        violations.push(`clipped ${name(el)} at ${Math.round(r.left)},${Math.round(r.top)} ${Math.round(r.width)}x${Math.round(r.height)}`);
        return;
      }
      if (scrolledAway) return;
      const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      if (hit && !el.contains(hit) && !hit.contains(el)) violations.push(`covered ${name(el)} by ${name(hit)}`);
      shown.push(i);
    });
    // Only boxes wholly on screen: a control scrolled out of its list keeps a rect that lies over other things.
    for (const [n, i] of shown.entries()) {
      for (const j of shown.slice(n + 1)) {
        const [r, o] = [rects[i], rects[j]];
        if (targets[i].contains(targets[j]) || targets[j].contains(targets[i])) continue;
        const x = Math.min(r.right, o.right) - Math.max(r.left, o.left);
        const y = Math.min(r.bottom, o.bottom) - Math.max(r.top, o.top);
        if (x > 1 && y > 1) violations.push(`overlap ${name(targets[i])} and ${name(targets[j])}`);
      }
    }
    return { audited: targets.length, violations };
  }, { minDp: MIN_TARGET_DP, within });
}
