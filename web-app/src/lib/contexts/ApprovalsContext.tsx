"use client";
// +feature: approval-enter-detection

import type { Code} from "@connectrpc/connect";
import { ConnectError } from "@connectrpc/connect";
import type { ReactNode} from "react";
import { createContext, useContext, useCallback, useEffect, useMemo, useState, useRef } from "react";
import { useGetApprovalsQuery, useResolveApprovalMutation } from "@/lib/api/approvalsApi";
import type { PlainApproval } from "@/lib/api/approvalsApi";
import { toErrorOrNull } from "@/lib/utils/rtkQueryError";
import { usePageVisible } from "@/lib/utils/pageVisibility";

export interface ApprovalsContextValue {
  approvals: PlainApproval[];
  pendingCount: number;
  loading: boolean;
  error: Error | null;
  approve: (approvalId: string) => Promise<void>;
  deny: (approvalId: string, message?: string) => Promise<void>;
  refresh: () => Promise<void>;
  clearForSession: (sessionId: string) => void;
  clearedSessions: ReadonlySet<string>;
}

const PENDING_POLL_MS = 5_000;
const IDLE_POLL_MS = 15_000;

const ApprovalsContext = createContext<ApprovalsContextValue | null>(null);

/** Fallback returned by useApprovalsContext when used outside ApprovalsProvider. */
const noopAsync = async () => {};

const FALLBACK_CONTEXT: ApprovalsContextValue = {
  approvals: [],
  pendingCount: 0,
  loading: false,
  error: null,
  approve: noopAsync,
  deny: noopAsync,
  refresh: noopAsync,
  clearForSession: () => {},
  clearedSessions: new Set(),
};

// RTK rejects with a plain {error, code}; callers classify failures with ConnectError.from(err).code.
function rethrowAsConnectError(err: unknown): never {
  if (err && typeof err === "object" && "code" in err && "error" in err) {
    throw new ConnectError(String((err as { error: unknown }).error), (err as { code: Code }).code);
  }
  throw err;
}

export function ApprovalsProvider({ children }: { children: ReactNode }) {
  // RTK Query, the single authoritative source for the entire app. Polls every 5 s while approvals are
  // pending, every 15 s when none are (a new one also arrives as a notification), and not at all in a
  // background tab; one refetch on return catches up.
  const visible = usePageVisible();
  const [anyPending, setAnyPending] = useState(false);
  const { data, isLoading, error: queryError, refetch } = useGetApprovalsQuery(undefined, {
    pollingInterval: !visible ? 0 : anyPending ? PENDING_POLL_MS : IDLE_POLL_MS,
  });
  useEffect(() => setAnyPending((data?.approvals.length ?? 0) > 0), [data]);
  const wasVisible = useRef(visible);
  useEffect(() => {
    if (visible && !wasVisible.current) void refetch();
    wasVisible.current = visible;
  }, [visible, refetch]);

  const [resolveApproval] = useResolveApprovalMutation();
  const [clearedSessions, setClearedSessions] = useState<Set<string>>(new Set());
  // In-flight count per session prevents premature removal when Enter is pressed twice rapidly
  const clearCountRef = useRef<Record<string, number>>({});

  const approve = useCallback(async (approvalId: string) => {
    // .unwrap() is required for the returned promise to actually reject on failure --
    // an RTK Query mutation trigger resolves to a {data}/{error} result object by default,
    // it never rejects on its own, which silently broke every try/catch caller expecting
    // this Promise<void> contract to reject (e.g. SessionBoard.tsx's approveNeedsReview).
    await resolveApproval({ approvalId, decision: "allow" }).unwrap().catch(rethrowAsConnectError);
  }, [resolveApproval]);

  const deny = useCallback(async (approvalId: string, message?: string) => {
    await resolveApproval({ approvalId, decision: "deny", message }).unwrap().catch(rethrowAsConnectError);
  }, [resolveApproval]);

  const refresh = useCallback(async () => {
    await refetch();
  }, [refetch]);

  const clearForSession = useCallback((sessionId: string) => {
    clearCountRef.current[sessionId] = (clearCountRef.current[sessionId] ?? 0) + 1;
    setClearedSessions(prev => new Set(prev).add(sessionId));
    void (async () => {
      try {
        await refetch();
      } catch (err) {
        console.error("[ApprovalsContext] refetch failed during optimistic clear:", err);
      } finally {
        clearCountRef.current[sessionId]--;
        if ((clearCountRef.current[sessionId] ?? 0) <= 0) {
          delete clearCountRef.current[sessionId];
          setClearedSessions(prev => {
            const next = new Set(prev);
            next.delete(sessionId);
            return next;
          });
        }
      }
    })();
  }, [refetch]);

  const filteredApprovals = useMemo(
    () => (data?.approvals ?? []).filter(a => !clearedSessions.has(a.sessionId)),
    [data, clearedSessions]
  );

  const error = toErrorOrNull(queryError);
  const pendingCount = filteredApprovals.length;

  const value = useMemo<ApprovalsContextValue>(
    () => ({ approvals: filteredApprovals, pendingCount, loading: isLoading, error, approve, deny, refresh, clearForSession, clearedSessions }),
    [filteredApprovals, pendingCount, isLoading, error, approve, deny, refresh, clearForSession, clearedSessions]
  );

  return (
    <ApprovalsContext.Provider value={value}>
      {children}
    </ApprovalsContext.Provider>
  );
}

/**
 * Returns the approvals context value.
 * Safe to call outside ApprovalsProvider — returns a no-op fallback instead of throwing.
 */
export function useApprovalsContext(): ApprovalsContextValue {
  const ctx = useContext(ApprovalsContext);
  return ctx ?? FALLBACK_CONTEXT;
}
