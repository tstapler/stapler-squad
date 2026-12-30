'use client';
import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { mobileDebug } from '@/lib/terminal/mobileDebug';
import { describeDevice } from '@/lib/telemetry/clientLogShipper';
import { bottomExtra, createLvhProbe, isIosLike } from '@/lib/viewport/keyboardExtra';
import { zoomedTouchTargetPx } from '@/lib/viewport/touchTarget';
import { SHORT_LANDSCAPE } from '@/styles/shortTouch';

interface ViewportContextValue {
  isMobile: boolean;    // < 600px
  isFoldable: boolean;  // 600px–899px, or any width from 600px on a phone on its side
  isInnerScreen: boolean; // >= 900px and not a phone on its side
  isLandscape: boolean; // wider than tall, and narrower than 900px or a phone on its side
  hasFinePointer: boolean; // real mouse/trackpad attached (matchMedia: hover:hover and pointer:fine)
  isVirtualKeyboardOpen: boolean; // on-screen/virtual keyboard currently showing (visualViewport shrink)
}

const ViewportContext = createContext<ViewportContextValue>({
  isMobile: true,
  isFoldable: false,
  isInnerScreen: false,
  isLandscape: false,
  hasFinePointer: false,
  isVirtualKeyboardOpen: false,
});

export function useViewport() {
  return useContext(ViewportContext);
}

export function ViewportProvider({ children }: { children?: ReactNode }) {
  const [viewport, setViewport] = useState<ViewportContextValue>({
    isMobile: true,
    isFoldable: false,
    isInnerScreen: false,
    isLandscape: false,
    hasFinePointer: false,
    isVirtualKeyboardOpen: false,
  });

  useEffect(() => {
    // Set CSS variables from visualViewport (keyboard height, viewport height)
    const vv = window.visualViewport;
    if (!vv) return;

    const logViewport = (event: 'resize' | 'scroll') => () => {
      if (!mobileDebug.enabled()) return; // skip building the payload while the flag is off
      mobileDebug.log('viewport', { event, height: vv.height, offsetTop: vv.offsetTop });
    };
    const onResize = logViewport('resize');
    const onScroll = logViewport('scroll');

    // Loaded on demand (the bundle-growth gate is 1 KB); a transition before it arrives ships without the report.
    let report = () => '';
    void import('@/lib/viewport/keyboardReport').then(m => { report = () => { try { return m.describeKeyboardReport(); } catch { return ''; } }; });

    let frame = 0;
    let lastKeyboardOpen = false;
    let settleTimer: ReturnType<typeof setTimeout> | undefined;
    const lvhProbe = createLvhProbe();
    const ios = isIosLike();
    const root = document.documentElement;
    // Publishes the frame variables and returns the keyboard height and the extra below the visual viewport.
    const apply = () => {
      // Must listen to both resize AND scroll events on iOS Safari —
      // scroll fires during keyboard transitions alongside resize.
      // Pinch zoom also shrinks the visual viewport; that is not a keyboard, so it reads as closed.
      const zoomed = (vv.scale ?? 1) > 1.01;
      const kb = zoomed ? 0 : Math.max(0, window.innerHeight - vv.height - vv.offsetTop);
      // Chrome with bottom browser controls can report a visual viewport shorter than the area the keyboard leaves free.
      const extra = kb > 100 && !zoomed && !ios
        ? bottomExtra({ keyboardHeight: kb, keyboardOpen: true, zoomed, ios, innerHeight: window.innerHeight, lvh: lvhProbe.read() })
        : 0;
      root.style.setProperty('--keyboard-height', `${kb - extra}px`);
      root.style.setProperty('--vv-bottom-extra', `${extra}px`);
      root.style.setProperty('--viewport-height', `${vv.height + extra}px`);
      // A fixed full-screen layer is laid out in the layout viewport, so it needs the visual viewport's offset
      // to start where the user can see it (Android resizes only the visual viewport for the soft keyboard).
      root.style.setProperty('--viewport-offset-top', `${vv.offsetTop}px`);
      // Overlay frame (styles/viewportOverlay.ts): the visible area, but the whole layout viewport while pinch-zoomed,
      // where the visual viewport is a magnified window a fixed layer must not shrink to.
      root.style.setProperty('--vv-top', `${zoomed ? 0 : vv.offsetTop}px`);
      root.style.setProperty('--vv-height', `${zoomed ? window.innerHeight : vv.height + extra}px`);
      // The bottom nav sits under an open soft keyboard, so its reserved height is dead space for anything docked above it.
      if (kb > 100) {
        root.style.setProperty('--nav-clearance', '0px');
        // The keyboard covers the home-indicator area, so the bottom inset is dead padding under any docked panel.
        root.style.setProperty('--safe-area-bottom', '0px');
        root.dataset.vkb = '1';
      } else {
        root.style.removeProperty('--nav-clearance');
        root.style.removeProperty('--safe-area-bottom');
        delete root.dataset.vkb;
      }
      const target = zoomedTouchTargetPx(window);
      if (target) root.style.setProperty('--min-touch-target', `${target}px`);
      else root.style.removeProperty('--min-touch-target');
      // Small threshold avoids false positives from browser chrome/rounding jitter.
      setViewport(prev => (prev.isVirtualKeyboardOpen === kb > 100 ? prev : { ...prev, isVirtualKeyboardOpen: kb > 100 }));
      return { kb, extra, zoomed };
    };
    const update = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        const { kb, zoomed } = apply();
        // One shipped line per keyboard transition: the keyboard's height and any horizontal overflow it causes.
        // Hysteresis (open >100, closed <60) and the zoom exclusion keep a flapping edge from spending the client-log budget.
        const logOpen = zoomed ? lastKeyboardOpen : kb > 100 || (lastKeyboardOpen && kb >= 60);
        if (logOpen !== lastKeyboardOpen) {
          lastKeyboardOpen = logOpen;
          console.warn(`[viewport] keyboard=${lastKeyboardOpen ? 'open' : 'closed'} kb=${Math.round(kb)} ${describeDevice()} ${report()}`);
          // The IME animates after the first resize; re-measure (lvh included) once it has settled and ship that reading,
          // the one worth comparing to the screenshot.
          clearTimeout(settleTimer);
          if (lastKeyboardOpen) {
            settleTimer = setTimeout(() => {
              const settled = apply();
              console.warn(`[viewport] settled kb=${Math.round(settled.kb)} ${report()}`);
            }, 800);
          }
        }
      });
    };

    vv.addEventListener('resize', onResize);
    vv.addEventListener('scroll', onScroll);
    vv.addEventListener('resize', update);
    vv.addEventListener('scroll', update);
    // lvh can move without a visual-viewport event (orientation, browser controls settling with the keyboard open).
    window.addEventListener('resize', update);
    update();
    return () => {
      vv.removeEventListener('resize', onResize);
      vv.removeEventListener('scroll', onScroll);
      vv.removeEventListener('resize', update);
      vv.removeEventListener('scroll', update);
      window.removeEventListener('resize', update);
      cancelAnimationFrame(frame);
      clearTimeout(settleTimer);
      lvhProbe.dispose();
      document.documentElement.style.removeProperty('--vv-bottom-extra');
      document.documentElement.style.removeProperty('--nav-clearance');
      document.documentElement.style.removeProperty('--min-touch-target');
      document.documentElement.style.removeProperty('--safe-area-bottom');
      document.documentElement.style.removeProperty('--viewport-offset-top');
      document.documentElement.style.removeProperty('--vv-top');
      document.documentElement.style.removeProperty('--vv-height');
      delete document.documentElement.dataset.vkb;
    };
  }, []);

  useEffect(() => {
    // Loaded on demand so the diagnostic costs the initial bundle nothing (the bundle-growth gate is 1 KB).
    const kbdebug = new URLSearchParams(window.location.search).get('kbdebug');
    if (kbdebug !== '1' && kbdebug !== 'lab') return;
    let uninstall: (() => void) | undefined;
    let cancelled = false;
    void import('@/lib/viewport/keyboardDebug').then(async m => {
      if (cancelled) return;
      const off = m.installKeyboardDebug(window, kbdebug === '1');
      let lab: (() => void) | undefined;
      try {
        lab = kbdebug === 'lab' ? (await import('@/lib/viewport/keyboardLab')).installKeyboardLab() : undefined;
      } catch (err) {
        off();
        throw err;
      }
      uninstall = () => { off(); lab?.(); };
      if (cancelled) uninstall();
    });
    return () => {
      cancelled = true;
      uninstall?.();
    };
  }, []);

  useEffect(() => {
    // Detects a real mouse/trackpad attached to an otherwise-touch device
    // (Bluetooth/USB mouse on Android Chrome or iPadOS Safari) — updates live.
    // Must use any-hover/any-pointer, not hover/pointer: the non-"any" features
    // reflect the primary input mechanism, which stays touch/coarse on most
    // mobile browsers even once a mouse is attached.
    const mq = window.matchMedia('(any-hover: hover) and (any-pointer: fine)');
    const update = () => {
      setViewport(prev => (prev.hasFinePointer === mq.matches ? prev : { ...prev, hasFinePointer: mq.matches }));
    };
    mq.addEventListener('change', update);
    update();
    return () => mq.removeEventListener('change', update);
  }, []);

  useEffect(() => {
    // Track breakpoint state for responsive rendering
    const update = () => {
      const w = window.innerWidth;
      // A phone on its side can be 900px wide; its height, not its width, decides that it is not a desktop.
      const short = window.matchMedia(SHORT_LANDSCAPE).matches;
      const next = {
        isMobile: w < 600,
        isFoldable: w >= 600 && (w < 900 || short),
        isInnerScreen: w >= 900 && !short,
        isLandscape: (w < 900 || short) && w > window.innerHeight,
      };
      // Focus/visibility fire often; keep the same object when nothing changed so consumers don't re-render.
      setViewport(prev => (
        prev.isMobile === next.isMobile && prev.isFoldable === next.isFoldable &&
        prev.isInnerScreen === next.isInnerScreen && prev.isLandscape === next.isLandscape
          ? prev
          : { ...prev, ...next }
      ));
    };
    update();
    // `resize` alone can be missed when the window moves between monitors (devicePixelRatio
    // change, or a background tab that never got the event), leaving JS breakpoints stale
    // while CSS media queries have already flipped. Re-measure on the media-query flips too.
    const widthQueries = [window.matchMedia('(max-width: 599px)'), window.matchMedia('(max-width: 899px)'), window.matchMedia(SHORT_LANDSCAPE)];
    // A resolution query only fires once for the DPR it was built with, so re-subscribe with the new one.
    let dprQuery = window.matchMedia(`(resolution: ${window.devicePixelRatio}dppx)`);
    const onDprChange = () => {
      update();
      dprQuery.removeEventListener?.('change', onDprChange);
      dprQuery = window.matchMedia(`(resolution: ${window.devicePixelRatio}dppx)`);
      dprQuery.addEventListener?.('change', onDprChange);
    };
    window.addEventListener('resize', update);
    window.addEventListener('focus', update);
    document.addEventListener('visibilitychange', update);
    widthQueries.forEach(q => q.addEventListener?.('change', update));
    dprQuery.addEventListener?.('change', onDprChange);
    return () => {
      window.removeEventListener('resize', update);
      window.removeEventListener('focus', update);
      document.removeEventListener('visibilitychange', update);
      widthQueries.forEach(q => q.removeEventListener?.('change', update));
      dprQuery.removeEventListener?.('change', onDprChange);
    };
  }, []);

  return (
    <ViewportContext.Provider value={viewport}>
      {children}
    </ViewportContext.Provider>
  );
}
