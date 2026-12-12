"use client";

import { useEffect, useState } from "react";
import type { ProbeReportProto } from "@/gen/session/v1/remote_pb";
import * as styles from "./RemoteKindFields.css";

/** The elapsed counter appears only once a test has run this long, so quick tests stay quiet. */
export const ELAPSED_COUNTER_AFTER_MS = 5000;

const STEP_LABELS: Record<string, string> = {
  wrapper_found: "Command found",
  ssh_banner: "SSH banner",
  host_key: "Host key",
  ssh_auth: "SSH authentication",
  command_ran: "Command ran",
  stdout_clean: "Clean stdout",
  exit_roundtrip: "Exit status round trip",
  shell_tools: "Shell tools",
  base_path: "Base path",
  tmux_git: "tmux and git",
  approvals: "Approvals",
};

const OUTCOME: Record<string, { icon: string; text: string; className?: string }> = {
  pass: { icon: "✓", text: "Passed" },
  fail: { icon: "✗", text: "Failed", className: styles.stepFail },
  warn: { icon: "!", text: "Warning", className: styles.stepWarn },
  skipped: { icon: "–", text: "Skipped", className: styles.stepMuted },
};

export interface ProbeRunningProps {
  onCancel: () => void;
}

/** One status line with a spinner, an elapsed counter after 5 s, and Cancel. No per-step list while the unary RPC runs. */
export function ProbeRunning({ onCancel }: ProbeRunningProps) {
  const [elapsedMs, setElapsedMs] = useState(0);
  useEffect(() => {
    const started = Date.now();
    const timer = window.setInterval(() => setElapsedMs(Date.now() - started), 1000);
    return () => window.clearInterval(timer);
  }, []);

  return (
    <div className={styles.probeBox} data-testid="probe-running">
      <div className={styles.statusLine} role="status">
        <span className={styles.spinner} aria-hidden="true" />
        <span>Testing the connection…</span>
        {elapsedMs >= ELAPSED_COUNTER_AFTER_MS && (
          <span aria-hidden="true" data-testid="probe-elapsed">
            {Math.floor(elapsedMs / 1000)} s
          </span>
        )}
      </div>
      <div>
        <button type="button" className={styles.smallBtn} onClick={onCancel} data-testid="probe-cancel">{/* analytics-exempt */}
          Cancel test
        </button>
      </div>
    </div>
  );
}

export interface ProbeResultProps {
  success: boolean;
  report?: ProbeReportProto;
  errorMessage?: string;
  /** Replaces the default one-line summary, e.g. for a cancelled test. */
  summary?: string;
}

function defaultSummary(success: boolean, report: ProbeReportProto | undefined, errorMessage?: string): string {
  if (success) return "Connection test passed.";
  const failed = report?.steps.find((step) => step.outcome === "fail");
  const detail = failed ? `${STEP_LABELS[failed.id] ?? failed.id}${failed.cause ? `: ${failed.cause}` : ""}` : errorMessage;
  return detail ? `Connection test failed. ${detail}` : "Connection test failed.";
}

/**
 * The finished test: every step at once, each with an icon and text, one terminal announcement, and the wrapper's
 * stderr tail in a focusable `<pre>`. Stdout is never displayed.
 */
export function ProbeResult({ success, report, errorMessage, summary }: ProbeResultProps) {
  const steps = report?.steps ?? [];
  return (
    <div className={styles.probeBox} data-testid="probe-result">
      <div role="status" aria-live="polite" className={styles.statusLine} data-testid="probe-summary">
        {summary ?? defaultSummary(success, report, errorMessage)}
      </div>
      {steps.length > 0 && (
        <ol className={styles.probeSteps} aria-label="Connection test steps">
          {steps.map((step) => {
            const outcome = OUTCOME[step.outcome] ?? { icon: "?", text: step.outcome };
            return (
              <li key={step.id} className={outcome.className} data-testid={`probe-step-${step.id}`}>
                <span className={styles.stepIcon} aria-hidden="true">
                  {outcome.icon}
                </span>
                {STEP_LABELS[step.id] ?? step.id}: {outcome.text}
                {step.cause ? `. ${step.cause}` : ""}
              </li>
            );
          })}
        </ol>
      )}
      {report?.resolvedPath && <p className={styles.note}>Ran {report.resolvedPath}</p>}
      {report?.stderrTail && (
        <pre className={styles.stderrPre} tabIndex={0} aria-label="Command error output (stderr, last lines)" data-testid="probe-stderr">
          {report.stderrTail}
        </pre>
      )}
    </div>
  );
}
