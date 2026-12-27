"use client";

import { useEffect, useId, useRef, useState } from "react";
import { argvElementError, hasWhitespace, splitCommandLine } from "./remoteCommandValidation";
import { visuallyHidden } from "@/styles/a11y.css";
import * as formStyles from "./AddRemoteForm.css";
import * as styles from "./RemoteKindFields.css";

export interface ArgvEditorProps {
  value: string[];
  onChange: (next: string[]) => void;
  disabled?: boolean;
}

/**
 * One text field per argv element. There is no shell: a pasted command line is
 * split on whitespace into rows, and a row that contains whitespace is flagged
 * with a Split button rather than being silently joined or re-split.
 */
export function ArgvEditor({ value, onChange, disabled }: ArgvEditorProps) {
  const baseId = useId();
  const [pasteOpen, setPasteOpen] = useState(false);
  const [pasteText, setPasteText] = useState("");
  const [announcement, setAnnouncement] = useState("");

  // Stable per-row keys, kept parallel to `value`; reconciled by length if the parent resets the list.
  const nextId = useRef(0);
  const ids = useRef<number[]>([]);
  while (ids.current.length < value.length) ids.current.push(nextId.current++);
  ids.current.length = value.length;

  const inputRefs = useRef(new Map<number, HTMLInputElement>());
  const addRef = useRef<HTMLButtonElement>(null);
  // Row id (or "add") to focus after the next render, set by Add and Remove.
  const pendingFocus = useRef<number | "add" | null>(null);
  useEffect(() => {
    const target = pendingFocus.current;
    if (target === null) return;
    pendingFocus.current = null;
    // A target row that no longer exists falls back to Add rather than dropping focus to <body>.
    (target === "add" ? addRef.current : (inputRefs.current.get(target) ?? addRef.current))?.focus();
  });

  // Any later interaction clears the live region, so an identical announcement is re-announced.
  const setRow = (i: number, text: string) => {
    setAnnouncement("");
    onChange(value.map((v, j) => (j === i ? text : v)));
  };
  const addRow = () => {
    const id = nextId.current++;
    ids.current = [...ids.current, id];
    pendingFocus.current = id;
    setAnnouncement("");
    onChange([...value, ""]);
  };
  const removeRow = (i: number) => {
    pendingFocus.current = i > 0 ? ids.current[i - 1] : ids.current.length > 1 ? ids.current[1] : "add";
    ids.current = ids.current.filter((_, j) => j !== i);
    onChange(value.filter((_, j) => j !== i));
    setAnnouncement(`Removed argument ${i + 1}. ${value.length - 1} remain.`);
  };
  const splitRow = (i: number) => {
    const parts = splitCommandLine(value[i]);
    ids.current = [...ids.current.slice(0, i + 1), ...parts.slice(1).map(() => nextId.current++), ...ids.current.slice(i + 1)];
    pendingFocus.current = ids.current[i]; // the Split button unmounts once the row has no whitespace
    setAnnouncement(`Split into ${parts.length} arguments.`);
    onChange([...value.slice(0, i), ...parts, ...value.slice(i + 1)]);
  };
  const applyPaste = () => {
    const parts = splitCommandLine(pasteText);
    if (parts.length > 0) {
      ids.current = parts.map(() => nextId.current++);
      onChange(parts);
    }
    setAnnouncement("");
    setPasteText("");
    setPasteOpen(false);
  };

  return (
    <div className={formStyles.fieldGroup} data-testid="argv-editor">
      <span className={formStyles.label}>Command</span>
      <p className={formStyles.hint}>
        One argument per row, for example <code>&lt;wrapper&gt; ssh --stdio {"{target}"}</code>. Placeholders{" "}
        <code>{"{name}"}</code> and <code>{"{target}"}</code> are filled in for you. No shell runs, so quotes are not interpreted.
      </p>
      <p className={visuallyHidden} role="status" aria-live="polite" data-testid="argv-live">
        {announcement}
      </p>
      {value.map((element, i) => {
        // An empty row is reported by the form's own validation, not flagged while typing.
        const error = element === "" ? null : argvElementError(element);
        const errorId = `${baseId}-err-${i}`;
        return (
          <div key={ids.current[i]}>
            <div className={styles.argvRow}>
              <input
                type="text"
                className={styles.argvInput}
                value={element}
                onChange={(e) => setRow(i, e.target.value)}
                disabled={disabled}
                ref={(el) => {
                  if (el) inputRefs.current.set(ids.current[i], el);
                  else inputRefs.current.delete(ids.current[i]);
                }}
                aria-label={`Argument ${i + 1}`}
                aria-invalid={error ? "true" : undefined}
                aria-describedby={error ? errorId : undefined}
                data-testid={`argv-input-${i}`}
              />
              {hasWhitespace(element) && (
                <button
                  type="button"
                  className={styles.smallBtn}
                  onClick={() => splitRow(i)}
                  disabled={disabled}
                  aria-label={`Split argument ${i + 1}`}
                  data-testid={`argv-split-${i}`}
                >{/* analytics-exempt */}
                  Split
                </button>
              )}
              <button
                type="button"
                className={styles.smallBtn}
                onClick={() => removeRow(i)}
                disabled={disabled}
                aria-label={`Remove argument ${i + 1}`}
                data-testid={`argv-remove-${i}`}
              >{/* analytics-exempt */}
                Remove
              </button>
            </div>
            {error && (
              <p id={errorId} className={styles.fieldError} role="status" data-testid={`argv-error-${i}`}>
                {error}
              </p>
            )}
          </div>
        );
      })}
      <div className={styles.argvRow}>
        <button
          type="button"
          className={styles.smallBtn}
          ref={addRef}
          onClick={addRow}
          disabled={disabled}
          data-testid="argv-add"
        >{/* analytics-exempt */}
          Add argument
        </button>
        <button
          type="button"
          className={styles.smallBtn}
          onClick={() => setPasteOpen((open) => !open)}
          disabled={disabled}
          aria-expanded={pasteOpen}
          data-testid="argv-paste-toggle"
        >{/* analytics-exempt */}
          Paste a command line
        </button>
      </div>
      {pasteOpen && (
        <>
          <textarea
            className={styles.pasteArea}
            value={pasteText}
            onChange={(e) => setPasteText(e.target.value)}
            aria-label="Command line to split into arguments"
            data-testid="argv-paste-input"
          />
          <button type="button" className={styles.smallBtn} onClick={applyPaste} data-testid="argv-paste-apply">{/* analytics-exempt */}
            Split into rows
          </button>
        </>
      )}
    </div>
  );
}
