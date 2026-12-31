"use client";
// +feature: review-queue

import { KeyboardHints } from "@/components/ui/KeyboardHint";
import { useSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";
import { DENSE_KEY_MAP } from "./queueKeyMap";
import { helpNote } from "./QueueChrome.css";

/** Body of the dense `?` overlay; the page keeps the dialog frame so legacy mode is untouched. */
export function QueueShortcutHelp() {
  const singleCharEnabled = useSingleCharEnabled();
  return (
    <>
      <KeyboardHints hints={DENSE_KEY_MAP.filter((r) => singleCharEnabled || !["?", "] / ["].includes(String(r.keys)))} />
      <p className={helpNote} data-testid="queue-help-note">Shortcuts are off while a text field or the terminal has focus.</p>
      {singleCharEnabled && (
        <p className={helpNote} data-testid="queue-help-single-char-note">
          You can turn off the single-character shortcuts in Settings, under Keyboard shortcuts.
        </p>
      )}
    </>
  );
}
