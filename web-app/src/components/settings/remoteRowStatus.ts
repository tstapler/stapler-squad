import type { StdioOutcome } from "./useStdioRemoteFlow";

/** What the Remotes list shows for a command-bearing remote after the form or a row test. */
export type RowStatus =
  | { state: "unverified" }
  | { state: "needs-trust"; fingerprint?: string; justSaved?: boolean }
  | { state: "connected" }
  | { state: "failed"; message: string };

/** The status to leave a just-saved remote in when the form closes. A null outcome means it was never tested. */
export function statusFromOutcome(outcome: StdioOutcome | null): RowStatus {
  if (!outcome || outcome.cancelled) return { state: "unverified" };
  if (outcome.success) return { state: "connected" };
  if (outcome.result?.hostKeyUnknown) {
    return { state: "needs-trust", fingerprint: outcome.result.fingerprint, justSaved: true };
  }
  return { state: "unverified" };
}
