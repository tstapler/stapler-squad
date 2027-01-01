/**
 * The dense review queue's key map as the `?` overlay shows it. Every row is a key that is actually bound
 * (R4 spec section 4); `a`/`d`/`s`/`t` and a bare-letter undo are deliberately absent until the owner confirms them.
 */
export interface KeyMapRow {
  keys: string | string[];
  description: string;
}

export const DENSE_KEY_MAP: readonly KeyMapRow[] = [
  { keys: "?", description: "Show or hide this help" },
  { keys: "Escape", description: "Close this help, else close the open item" },
  { keys: "j / ArrowDown", description: "Next row (while a row has focus)" },
  { keys: "k / ArrowUp", description: "Previous row (while a row has focus)" },
  { keys: "Home / End", description: "First / last row (while a row has focus)" },
  { keys: "Enter", description: "Open the focused row" },
  { keys: "] / [", description: "Next / previous item; non-session items open in Needs you or the backlog" },
  { keys: ["Shift", "→ / ←"], description: "Next / previous item while an item is open" },
  { keys: ["Ctrl or Cmd", "Z"], description: "Undo the last skip while its notice is showing" },
];
