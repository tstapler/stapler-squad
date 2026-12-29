import type { Page } from '@playwright/test';

/** Smallest target edge in device-independent px: what a thumb meets, whatever zoom the browser applies. */
export const MIN_TARGET_DP = 44;

/**
 * Audits every visible interactive element in the topmost dialog (else the page), discovered by role/tag so a
 * new control is covered without being listed. A target fails when it is smaller than MIN_TARGET_DP physically,
 * cut off (vertical scrollers excepted), covered by something else, or overlapping another target.
 */
export async function auditTouchTargets(page: Page): Promise<{ audited: number; violations: string[] }> {
  return page.evaluate((minDp) => {
    const portrait = window.innerHeight >= window.innerWidth;
    const screenWidth = portrait ? Math.min(screen.width, screen.height) : Math.max(screen.width, screen.height);
    const dpPerCssPx = Math.min(1, screenWidth / window.innerWidth);
    const visibleHeight = window.visualViewport?.height ?? window.innerHeight;
    const dialogs = document.querySelectorAll('[role="dialog"]');
    const root: Element = dialogs[dialogs.length - 1] ?? document.body;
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
      return r.width > 1 && r.height > 1 && cs.visibility !== 'hidden' && cs.pointerEvents !== 'none' && !el.closest('[inert]');
    });

    const violations: string[] = [];
    const rects = targets.map((el) => el.getBoundingClientRect());
    targets.forEach((el, i) => {
      const r = rects[i];
      const w = r.width * dpPerCssPx;
      const h = r.height * dpPerCssPx;
      if (w < minDp - 0.5 || h < minDp - 0.5) violations.push(`small ${name(el)} ${w.toFixed(0)}x${h.toFixed(0)}dp`);

      let left = 0, top = 0, right = window.innerWidth, bottom = visibleHeight;
      let inVerticalScroller = false;
      for (let p = el.parentElement; p && p !== document.documentElement; p = p.parentElement) {
        const cs = getComputedStyle(p);
        if (cs.overflowX === 'visible' && cs.overflowY === 'visible') {
          if (cs.position === 'fixed') break;
          continue;
        }
        if ((cs.overflowY === 'auto' || cs.overflowY === 'scroll') && p.scrollHeight > p.clientHeight + 1) inVerticalScroller = true;
        const b = p.getBoundingClientRect();
        left = Math.max(left, b.left); right = Math.min(right, b.right);
        top = Math.max(top, b.top); bottom = Math.min(bottom, b.bottom);
        // A position:fixed box escapes the overflow clipping of everything above it.
        if (cs.position === 'fixed') break;
      }
      const cutX = r.left < left - 1 || r.right > right + 1;
      const cutY = r.top < top - 1 || r.bottom > bottom + 1;
      if (cutX || (cutY && !inVerticalScroller)) {
        violations.push(`clipped ${name(el)} at ${Math.round(r.left)},${Math.round(r.top)} ${Math.round(r.width)}x${Math.round(r.height)}`);
        return;
      }
      if (cutY) return;
      const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      if (hit && !el.contains(hit) && !hit.contains(el)) violations.push(`covered ${name(el)} by ${name(hit)}`);
      for (let j = i + 1; j < targets.length; j++) {
        const o = rects[j];
        if (el.contains(targets[j]) || targets[j].contains(el)) continue;
        const x = Math.min(r.right, o.right) - Math.max(r.left, o.left);
        const y = Math.min(r.bottom, o.bottom) - Math.max(r.top, o.top);
        if (x > 1 && y > 1) violations.push(`overlap ${name(el)} and ${name(targets[j])}`);
      }
    });
    return { audited: targets.length, violations };
  }, MIN_TARGET_DP);
}
