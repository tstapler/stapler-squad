"use client";

import * as styles from "./RemoteKindFields.css";

export interface CommandPreviewProps {
  /** The expanded argv, one entry per argument. */
  argv: string[];
}

/** Shows each argument delimited, so a stray space or merged argument is visible before saving. */
export function CommandPreview({ argv }: CommandPreviewProps) {
  if (argv.length === 0) return null;
  return (
    <div data-testid="command-preview">
      <span className={styles.legend}>Preview ({argv.length} {argv.length === 1 ? "argument" : "arguments"})</span>
      <ol className={styles.previewList} aria-label="Command arguments">
        {argv.map((arg, i) => (
          <li key={i} className={styles.previewArg} data-testid={`command-preview-arg-${i}`}>
            &quot;{arg}&quot;
          </li>
        ))}
      </ol>
    </div>
  );
}
