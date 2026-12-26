// analytics-exempt
"use client";
// +feature: settings-remotes
//
// PageViewTracker (rendered below) calls usePageView() internally, so this
// page is exempt from analytics/require-page-analytics's literal-call check
// -- same pattern as pipeline-modes/page.tsx.

import { useCallback, useEffect, useRef, useState } from "react";
import { ConnectError } from "@connectrpc/connect";
import { useRemotesService, type RemoteConfigInfo } from "@/lib/hooks/useRemotesService";
import { PageViewTracker } from "@/components/analytics/PageViewTracker";
import { AddRemoteForm } from "@/components/settings/AddRemoteForm";
import { HostKeyTrustDialog } from "@/components/settings/HostKeyTrustDialog";
import { failureMessage, omitKey, type RowStatus } from "@/components/settings/remoteRowStatus";
import { RemoteRow, isCommandRemote } from "./RemoteRow";
import { canUseCommandRemotes, useCommandRemoteGate } from "@/lib/hooks/useCommandRemoteGate";
import * as styles from "./RemotesPage.css";

function errorMessage(err: unknown): string {
  if (err instanceof ConnectError) return err.message;
  if (err instanceof Error) return err.message;
  return String(err);
}

/**
 * Settings -> Remotes: lists configured SSH remotes with row-level Test/
 * Delete actions, and an "Add remote" form (ssh-remote-workspaces Phase 6,
 * Epic 6.1, Task 6.1.1a). Covers requirements.md AC1's UI half.
 */
export default function RemotesPage() {
  const { listRemotes, deleteRemote, testRemoteConnectionSaved, trustRemoteHostKeySaved } = useRemotesService();

  const [remotes, setRemotes] = useState<RemoteConfigInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [formOpen, setFormOpen] = useState(false);

  const [testingName, setTestingName] = useState<string | null>(null);
  const [testStatus, setTestStatus] = useState<Record<string, string>>({});
  // Command-bearing rows keep a structured status (the server does not report one on list).
  const [rowStatus, setRowStatus] = useState<Record<string, RowStatus>>({});
  // Names deleted while a test was in flight: that test's late result must not repopulate their status.
  const deletedNames = useRef(new Set<string>());
  const [editing, setEditing] = useState<RemoteConfigInfo | null>(null);
  const [trusting, setTrusting] = useState<{ name: string; target: string; fingerprint: string } | null>(null);
  const [trustBusy, setTrustBusy] = useState(false);

  const [confirmDeleteName, setConfirmDeleteName] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);

  const refresh = useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    try {
      const list = await listRemotes();
      setRemotes(list);
    } catch (err) {
      setLoadError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, [listRemotes]);

  useEffect(() => {
    refresh();
  }, [refresh]);

  const gate = useCommandRemoteGate(remotes.some(isCommandRemote));
  const canTrust = canUseCommandRemotes(gate);

  const handleSaved = useCallback((remote: RemoteConfigInfo, status?: RowStatus) => {
    deletedNames.current.delete(remote.name);
    if (status) setRowStatus((prev) => ({ ...prev, [remote.name]: status }));
    setEditing(null);
    setRemotes((prev) => {
      const idx = prev.findIndex((r) => r.name === remote.name);
      if (idx === -1) return [...prev, remote];
      const next = [...prev];
      next[idx] = remote;
      return next;
    });
    setFormOpen(false);
  }, []);

  const handleTest = useCallback(
    async (name: string) => {
      setTestingName(name);
      setTestStatus((prev) => ({ ...prev, [name]: "" }));
      try {
        const result = await testRemoteConnectionSaved(name);
        if (remotes.some((r) => r.name === name && isCommandRemote(r))) {
          setRowStatus((prev) => ({
            ...prev,
            [name]: result.success
              ? { state: "connected" }
              : result.hostKeyUnknown
                ? { state: "needs-trust", fingerprint: result.fingerprint }
                : { state: "failed", message: failureMessage(result) },
          }));
        } else if (result.success) {
          setTestStatus((prev) => ({ ...prev, [name]: "Connected" }));
        } else if (result.hostKeyUnknown) {
          setTestStatus((prev) => ({
            ...prev,
            [name]: "Host key changed or not yet trusted — re-add this remote to re-trust it.",
          }));
        } else {
          setTestStatus((prev) => ({ ...prev, [name]: result.errorMessage || "Connection failed." }));
        }
      } catch (err) {
        if (remotes.some((r) => r.name === name && isCommandRemote(r))) {
          setRowStatus((prev) => ({ ...prev, [name]: { state: "failed", message: errorMessage(err) } }));
        } else {
          setTestStatus((prev) => ({ ...prev, [name]: errorMessage(err) }));
        }
      } finally {
        if (deletedNames.current.has(name)) {
          setRowStatus((prev) => omitKey(prev, name));
          setTestStatus((prev) => omitKey(prev, name));
        }
        setTestingName(null);
      }
    },
    [testRemoteConnectionSaved, remotes]
  );

  const handleTrust = useCallback(async () => {
    if (!trusting) return;
    setTrustBusy(true);
    try {
      const res = await trustRemoteHostKeySaved(trusting.name, trusting.fingerprint);
      const name = trusting.name;
      setTrusting(null);
      if (res.success) await handleTest(name);
      else setRowStatus((prev) => ({ ...prev, [name]: { state: "failed", message: res.errorMessage || "Trusting the host key failed." } }));
    } catch (err) {
      setTrusting(null);
      setLoadError(errorMessage(err));
    } finally {
      setTrustBusy(false);
    }
  }, [trusting, trustRemoteHostKeySaved, handleTest]);

  const handleDeleteConfirm = useCallback(
    async (name: string) => {
      setDeleting(true);
      try {
        await deleteRemote(name);
        deletedNames.current.add(name);
        setRemotes((prev) => prev.filter((r) => r.name !== name));
        // A same-named remote added later must not inherit the deleted one's status.
        setRowStatus((prev) => omitKey(prev, name));
        setTestStatus((prev) => omitKey(prev, name));
        setConfirmDeleteName(null);
      } catch (err) {
        setLoadError(errorMessage(err));
      } finally {
        setDeleting(false);
      }
    },
    [deleteRemote]
  );

  return (
    <>
      <PageViewTracker />
      <main id="main-content" className={styles.container}>
        <div className={styles.headerRow}>
          <div>
            <h1 className={styles.title}>Remotes</h1>
            <p className={styles.description}>
              Register a remote host to run sessions on a dedicated Linux box instead of this machine.
            </p>
          </div>
          {!formOpen && (
            <button className={styles.newBtn} onClick={() => setFormOpen(true)} data-testid="remotes-add-button">{/* analytics-exempt */}
              + Add remote
            </button>
          )}
        </div>

        {loadError && (
          <div className={styles.errorMessage} role="alert">
            {loadError}
          </div>
        )}

        {(formOpen || editing) && (
          <div className={styles.formOverlay}>
            <AddRemoteForm
              key={editing?.name ?? "new"}
              editing={editing}
              onSaved={handleSaved}
              onCancel={() => {
                setFormOpen(false);
                setEditing(null);
              }}
            />
          </div>
        )}

        {trusting && (
          <HostKeyTrustDialog
            host={trusting.target}
            port={0}
            showPort={false}
            fingerprint={trusting.fingerprint}
            onTrust={() => {
              if (!trustBusy) void handleTrust();
            }}
            onCancel={() => setTrusting(null)}
          />
        )}

        <div className={styles.list}>
          {loading ? (
            <span className={styles.empty}>Loading…</span>
          ) : remotes.length === 0 ? (
            !formOpen && (
              <div className={styles.emptyState} data-testid="remotes-empty-state">
                <p className={styles.empty}>No remotes configured yet.</p>
                <p className={styles.description}>
                  Register a remote host to run sessions on a dedicated Linux box instead of this machine.
                </p>
                <button className={styles.newBtn} onClick={() => setFormOpen(true)}>{/* analytics-exempt */}
                  + Add remote
                </button>
              </div>
            )
          ) : (
            remotes.map((r) => (
              <RemoteRow
                key={r.name}
                remote={r}
                flagOn={gate.flagOn}
                authEnabled={gate.authEnabled}
                canManageCommand={canTrust}
                testStatus={testStatus[r.name]}
                rowStatus={rowStatus[r.name]}
                testing={testingName === r.name}
                confirmingDelete={confirmDeleteName === r.name}
                deleting={deleting}
                onTest={() => handleTest(r.name)}
                onEdit={() => setEditing(r)}
                onTrust={() => {
                  const st = rowStatus[r.name];
                  if (st?.state === "needs-trust" && st.fingerprint) {
                    setTrusting({ name: r.name, target: r.target, fingerprint: st.fingerprint });
                  }
                }}
                onAskDelete={() => setConfirmDeleteName(r.name)}
                onConfirmDelete={() => handleDeleteConfirm(r.name)}
                onCancelDelete={() => setConfirmDeleteName(null)}
              />
            ))
          )}
        </div>
      </main>
    </>
  );
}
