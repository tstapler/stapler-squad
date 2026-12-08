import { useEffect, useRef } from "react";
import { layoutFits, NARROW_VIEWPORT_PX } from "./paneAutoLayout";
import type { PaneNode } from "./paneTypes";

/**
 * Calls `reflow` when the viewport goes from narrow to wide and the saved tree does not fit
 * the new width. Wide to narrow never rewrites it: the narrow renderer shows one pane anyway,
 * so the arrangement must still be there on the way back.
 */
export function useReflowOnWiden(isNarrow: boolean, isRestored: boolean, root: PaneNode, reflow: () => void): void {
  const wasNarrowRef = useRef<boolean | null>(null);
  const latest = useRef({ root, reflow });
  latest.current = { root, reflow };
  useEffect(() => {
    const wasNarrow = wasNarrowRef.current;
    // Measured, not `isNarrow`: ViewportProvider reports mobile until its first effect, which is not a resize.
    const narrow = window.innerWidth < NARROW_VIEWPORT_PX;
    wasNarrowRef.current = narrow;
    if (!isRestored || wasNarrow !== true || narrow) return;
    if (!layoutFits(latest.current.root, window.innerWidth)) latest.current.reflow();
  }, [isNarrow, isRestored]);
}
