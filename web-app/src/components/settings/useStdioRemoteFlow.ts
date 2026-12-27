"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import type {
  CreateRemoteInput,
  RemoteConfigInfo,
  TestConnectionResult,
  useRemotesService,
} from "@/lib/hooks/useRemotesService";

type RemotesApi = ReturnType<typeof useRemotesService>;

export type StdioPhase = "idle" | "saving" | "testing" | "done";

export interface StdioOutcome {
  success: boolean;
  /** The user aborted the test; the remote stays saved. */
  cancelled: boolean;
  result?: TestConnectionResult;
  errorMessage?: string;
}

export const KIND_READ_ONLY_TEXT = "To change how this remote connects, delete it and add it again.";

/** The server rejects a kind change with InvalidArgument; other InvalidArgument errors keep their own text. */
function isKindChange(err: unknown): boolean {
  return err instanceof ConnectError && err.code === Code.InvalidArgument && /kind cannot be changed/i.test(err.rawMessage);
}

function messageOf(err: unknown): string {
  if (err instanceof ConnectError) return err.rawMessage || err.message;
  if (err instanceof Error) return err.message;
  return String(err);
}

/**
 * Save-first flow for a command-bearing remote: save, then test the saved remote.
 * `TestRemoteConnection` stays unary, so Cancel aborts the request; the saved remote is never deleted on
 * failure. A host_key_unknown result leaves `pendingFingerprint` set for the confirmation dialog.
 */
export function useStdioRemoteFlow(
  api: Pick<RemotesApi, "createRemote" | "updateRemote" | "testRemoteConnectionSaved" | "trustRemoteHostKeySaved">,
  editing: RemoteConfigInfo | null = null
) {
  const { createRemote, updateRemote, testRemoteConnectionSaved, trustRemoteHostKeySaved } = api;
  const [phase, setPhase] = useState<StdioPhase>("idle");
  const [saved, setSaved] = useState<RemoteConfigInfo | null>(null);
  const [outcome, setOutcome] = useState<StdioOutcome | null>(null);
  const [pendingFingerprint, setPendingFingerprint] = useState<string | null>(null);
  const [trustBusy, setTrustBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const controllerRef = useRef<AbortController | null>(null);

  useEffect(() => () => controllerRef.current?.abort(), []);

  const runTest = useCallback(
    async (name: string) => {
      const controller = new AbortController();
      controllerRef.current = controller;
      setPhase("testing");
      setOutcome(null);
      try {
        const result = await testRemoteConnectionSaved(name, { signal: controller.signal });
        if (result.hostKeyUnknown) setPendingFingerprint(result.fingerprint);
        setOutcome({ success: result.success, cancelled: false, result, errorMessage: result.errorMessage });
      } catch (err) {
        const cancelled = controller.signal.aborted;
        setOutcome({ success: false, cancelled, errorMessage: cancelled ? undefined : messageOf(err) });
      } finally {
        controllerRef.current = null;
        setPhase("done");
      }
    },
    [testRemoteConnectionSaved]
  );

  /** Creates the remote (or updates the one being edited), then tests it unless `test` is false. */
  const save = useCallback(
    async (input: CreateRemoteInput, test: boolean): Promise<RemoteConfigInfo | null> => {
      setError(null);
      setPhase("saving");
      let remote: RemoteConfigInfo;
      try {
        remote = editing ? await updateRemote(input) : await createRemote(input);
      } catch (err) {
        setError(editing && isKindChange(err) ? KIND_READ_ONLY_TEXT : messageOf(err));
        setPhase("idle");
        return null;
      }
      setSaved(remote);
      if (test) await runTest(remote.name);
      else setPhase("idle");
      return remote;
    },
    [editing, createRemote, updateRemote, runTest]
  );

  const saveAndTest = useCallback((input: CreateRemoteInput) => save(input, true), [save]);
  const saveWithoutTesting = useCallback((input: CreateRemoteInput) => save(input, false), [save]);

  const retest = useCallback(async () => {
    if (saved) await runTest(saved.name);
  }, [saved, runTest]);

  const cancelTest = useCallback(() => controllerRef.current?.abort(), []);

  const dismissTrust = useCallback(() => setPendingFingerprint(null), []);

  const trust = useCallback(async () => {
    if (!saved || !pendingFingerprint) return;
    setTrustBusy(true);
    setError(null);
    try {
      const res = await trustRemoteHostKeySaved(saved.name, pendingFingerprint);
      setPendingFingerprint(null);
      if (res.success) await runTest(saved.name);
      else setError(res.errorMessage || "Trusting the host key failed.");
    } catch (err) {
      setPendingFingerprint(null);
      setError(messageOf(err));
    } finally {
      setTrustBusy(false);
    }
  }, [saved, pendingFingerprint, trustRemoteHostKeySaved, runTest]);

  return { phase, saved, outcome, pendingFingerprint, trustBusy, error, saveAndTest, saveWithoutTesting, retest, cancelTest, trust, dismissTrust };
}
