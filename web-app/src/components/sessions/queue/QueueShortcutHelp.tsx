"use client";
// +feature: review-queue

import { KeyboardHints } from "@/components/ui/KeyboardHint";
import { DENSE_KEY_MAP } from "./queueKeyMap";
import { helpNote } from "./QueueChrome.css";

/** Body of the dense `?` overlay; the page keeps the dialog frame so legacy mode is untouched. */
export function QueueShortcutHelp() {
  return (
    <>
      <KeyboardHints hints={[...DENSE_KEY_MAP]} />
      <p className={helpNote} data-testid="queue-help-note">Shortcuts are off while a text field or the terminal has focus.</p>
    </>
  );
}
