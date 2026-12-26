"use client";

import { useMediaQuery } from "@/lib/hooks/useMediaQuery";

/**
 * True where the selected row shows its own decision buttons: only between the phone tray (899 px and below)
 * and the desktop detail pane (above 960 px), where the detail is a modal and nothing else carries them.
 * True where matchMedia is unavailable (tests), matching the pre-wiring behaviour.
 */
export function useInlineRowActions(): boolean {
  const phone = useMediaQuery("(max-width: 899px)");
  const pane = useMediaQuery("(min-width: 961px)");
  return !phone && !pane;
}
