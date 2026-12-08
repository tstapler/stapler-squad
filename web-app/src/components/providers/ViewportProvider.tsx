'use client';
import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { mobileDebug } from '@/lib/terminal/mobileDebug';

interface ViewportContextValue {
  isMobile: boolean;    // < 600px
  isFoldable: boolean;  // 600px–899px
  isInnerScreen: boolean; // >= 900px
  isLandscape: boolean; // narrower than 900px and wider than tall (a phone on its side)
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

    const update = () => {
      requestAnimationFrame(() => {
        // Must listen to both resize AND scroll events on iOS Safari —
        // scroll fires during keyboard transitions alongside resize.
        const kb = Math.max(0, window.innerHeight - vv.height - vv.offsetTop);
        document.documentElement.style.setProperty('--keyboard-height', `${kb}px`);
        document.documentElement.style.setProperty('--viewport-height', `${vv.height}px`);
        // Small threshold avoids false positives from browser chrome/rounding jitter.
        setViewport(prev => ({ ...prev, isVirtualKeyboardOpen: kb > 100 }));
      });
    };

    vv.addEventListener('resize', onResize);
    vv.addEventListener('scroll', onScroll);
    vv.addEventListener('resize', update);
    vv.addEventListener('scroll', update);
    update();
    return () => {
      vv.removeEventListener('resize', onResize);
      vv.removeEventListener('scroll', onScroll);
      vv.removeEventListener('resize', update);
      vv.removeEventListener('scroll', update);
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
      setViewport(prev => ({ ...prev, hasFinePointer: mq.matches }));
    };
    mq.addEventListener('change', update);
    update();
    return () => mq.removeEventListener('change', update);
  }, []);

  useEffect(() => {
    // Track breakpoint state for responsive rendering
    const update = () => {
      const w = window.innerWidth;
      setViewport(prev => ({
        ...prev,
        isMobile: w < 600,
        isFoldable: w >= 600 && w < 900,
        isInnerScreen: w >= 900,
        isLandscape: w < 900 && w > window.innerHeight,
      }));
    };
    update();
    // `resize` alone can be missed when the window moves between monitors (devicePixelRatio
    // change, or a background tab that never got the event), leaving JS breakpoints stale
    // while CSS media queries have already flipped. Re-measure on the media-query flips too.
    const queries = [
      window.matchMedia('(max-width: 599px)'),
      window.matchMedia('(max-width: 899px)'),
      window.matchMedia(`(resolution: ${window.devicePixelRatio}dppx)`),
    ];
    window.addEventListener('resize', update);
    window.addEventListener('focus', update);
    document.addEventListener('visibilitychange', update);
    queries.forEach(q => q.addEventListener?.('change', update));
    return () => {
      window.removeEventListener('resize', update);
      window.removeEventListener('focus', update);
      document.removeEventListener('visibilitychange', update);
      queries.forEach(q => q.removeEventListener?.('change', update));
    };
  }, []);

  return (
    <ViewportContext.Provider value={viewport}>
      {children}
    </ViewportContext.Provider>
  );
}
