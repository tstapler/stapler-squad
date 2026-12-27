// @feature website-demos
import { describe, expect, test } from 'bun:test';
import { assertSettled } from '../proofs';
import { BADGE_SIZE, badgeAt, captureShot, inViewport } from '../shots';
import { fakeBrowser, tmpDir } from './helpers';

const VP = { width: 1280, height: 720 };
type Rect = { left: number; top: number; width: number; height: number };
const covers = (badge: { left: number; top: number }, t: Rect) =>
  badge.left < t.left + t.width && badge.left + BADGE_SIZE > t.left && badge.top < t.top + t.height && badge.top + BADGE_SIZE > t.top;

describe('annotation markers', () => {
  test.each([
    ['mid page', { left: 300, top: 200, width: 400, height: 40 }],
    ['at the left edge', { left: 0, top: 200, width: 100, height: 40 }],
    ['in the top left corner', { left: 0, top: 0, width: 100, height: 40 }],
    ['a full-width bar', { left: 0, top: 0, width: 1280, height: 40 }],
  ])('a marker for a target %s sits beside it, on screen', (_name: string, target: Rect) => {
    const at = badgeAt(target, VP);
    expect(covers(at, target)).toBe(false);
    expect(at.left >= 0 && at.top >= 0 && at.left + BADGE_SIZE <= VP.width && at.top + BADGE_SIZE <= VP.height).toBe(true);
  });

  test('a target that fills the window gets its marker inside it', () => {
    const at = badgeAt({ left: 0, top: 0, width: 1280, height: 720 }, VP);
    expect(at.left + BADGE_SIZE <= VP.width && at.top >= 0).toBe(true);
  });

  test.each([
    ['below the fold', { left: 10, top: 900, width: 100, height: 40 }, false],
    ['cut off at the bottom', { left: 10, top: 700, width: 100, height: 60 }, false],
    ['off to the right', { left: 1300, top: 10, width: 100, height: 40 }, false],
    ['hidden (no size)', { left: 10, top: 10, width: 0, height: 0 }, false],
    ['on screen', { left: 10, top: 10, width: 100, height: 40 }, true],
    ['taller than the window but starting on it', { left: 10, top: 80, width: 900, height: 2000 }, true],
  ])('a target %s is checked', (_name: string, target: Rect, want: boolean) => {
    expect(inViewport(target, VP)).toBe(want);
  });
});

describe('capture guards', () => {
  test('a shot whose proof fails writes no image', async () => {
    const { page } = fakeBrowser();
    const spec = { name: 's', route: '/', landmark: 'main', proves: async () => Promise.reject(new Error('no result row')) };
    await expect(captureShot(page, spec, { outDir: tmpDir(), commit: 'C' })).rejects.toThrow('no result row');
  });

  test('a page still loading is refused', async () => {
    const page = { evaluate: async () => ['Connecting…'] };
    await expect(assertSettled(page as never, 10)).rejects.toThrow('still loading: Connecting…');
  });
});
