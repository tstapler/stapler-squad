import type { TestConnectionResult } from "@/lib/hooks/useRemotesService";
import type { StdioOutcome } from "./useStdioRemoteFlow";

/** What the Remotes list shows for a command-bearing remote after the form or a row test. */
export type RowStatus =
  | { state: "unverified" }
  | { state: "needs-trust"; fingerprint?: string; justSaved?: boolean }
  | { state: "connected" }
  | { state: "failed"; message: string };

/** Why a test failed: the server's message, else the first failed probe step, else a generic line. */
export function failureMessage(result: TestConnectionResult | undefined, errorMessage?: string): string {
  const failed = result?.report?.steps.find((step) => step.outcome === "fail");
  return result?.errorMessage || errorMessage || (failed ? `${failed.id}: ${failed.cause}` : "Connection failed.");
}

/** A copy of record without key. */
export function omitKey<T>(record: Record<string, T>, key: string): Record<string, T> {
  const { [key]: _removed, ...rest } = record;
  return rest;
}

/** The status to leave a just-saved remote in when the form closes. A null outcome means it was never tested. */
export function statusFromOutcome(outcome: StdioOutcome | null): RowStatus {
  if (!outcome || outcome.cancelled) return { state: "unverified" };
  if (outcome.success) return { state: "connected" };
  if (outcome.result?.hostKeyUnknown) {
    return { state: "needs-trust", fingerprint: outcome.result.fingerprint, justSaved: true };
  }
  return { state: "failed", message: failureMessage(outcome.result, outcome.errorMessage) };
}
