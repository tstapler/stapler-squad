"use client";
// +feature: session-move

import { useState, useEffect, useCallback, useMemo } from "react";
import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { SessionMoveService, type SessionMoveStatus, type SessionMoveCheck } from "@/gen/session/v1/session_move_pb";
import { getConnectTransport } from "@/lib/api/transport";
import * as styles from "./StreamHubRolloutPanel.css";

// Poll while a move is in flight; the server ends the move itself, so this only reads.
const POLL_MS = 3000;

function describe(err: unknown): string {
  if (err instanceof ConnectError) {
    if (err.code === Code.FailedPrecondition) {
      return "Session moves are off. Turn on session_move and peer_write_channel in the config file on both hosts.";
    }
    return err.rawMessage;
  }
  return "Request failed";
}

/**
 * Starts a session move to a paired host and shows the moves in flight. A move is the whole
 * session (code, conversation, process) handed to another host, so the target must already be
 * paired (`stapler-squad peer pair`).
 */
export function SessionMovePanel() {
  const transport = useMemo(() => getConnectTransport(), []);
  const client = useMemo(() => createClient(SessionMoveService, transport), [transport]);

  const [sessionUuid, setSessionUuid] = useState("");
  const [targetHostId, setTargetHostId] = useState("");
  const [interrupt, setInterrupt] = useState(false);
  const [moves, setMoves] = useState<SessionMoveStatus[]>([]);
  const [checks, setChecks] = useState<SessionMoveCheck[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const res = await client.listSessionMoves({});
      setMoves(res.moves);
      setError(null);
    } catch (e) {
      setError(describe(e));
    }
  }, [client]);

  useEffect(() => {
    void refresh();
    const id = setInterval(() => void refresh(), POLL_MS);
    return () => clearInterval(id);
  }, [refresh]);

  const ready = sessionUuid.trim() !== "" && targetHostId.trim() !== "";

  const check = async () => {
    setBusy(true);
    try {
      const res = await client.checkSessionMove({ sessionUuid: sessionUuid.trim(), targetHostId: targetHostId.trim() });
      setChecks(res.checks);
      setError(null);
    } catch (e) {
      setError(describe(e));
    } finally {
      setBusy(false);
    }
  };

  const start = async () => {
    setBusy(true);
    try {
      await client.startSessionMove({ sessionUuid: sessionUuid.trim(), targetHostId: targetHostId.trim(), interrupt });
      setChecks(null);
      await refresh();
    } catch (e) {
      setError(describe(e));
    } finally {
      setBusy(false);
    }
  };

  const cancel = async (moveId: string) => {
    try {
      await client.cancelSessionMove({ moveId });
      await refresh();
    } catch (e) {
      setError(describe(e));
    }
  };

  return (
    <section className={styles.panel} data-testid="session-move-panel">
      <h2 className={styles.heading}>Move a session to another host</h2>
      <p className={styles.description}>
        Hands one session (its branch, conversation and process) to a paired host. Check first: it
        changes nothing on either side.
      </p>
      {error && <p className={styles.errorMessage} role="alert">{error}</p>}
      <div className={styles.addRow}>
        <input
          className={styles.input}
          placeholder="Session UUID"
          aria-label="Session UUID"
          value={sessionUuid}
          onChange={(e) => setSessionUuid(e.target.value)}
          data-testid="session-move-uuid"
        />
        <input
          className={styles.input}
          placeholder="Target host id"
          aria-label="Target host id"
          value={targetHostId}
          onChange={(e) => setTargetHostId(e.target.value)}
          data-testid="session-move-host"
        />
      </div>
      <label className={styles.hint}>
        <input
          type="checkbox"
          checked={interrupt}
          onChange={(e) => setInterrupt(e.target.checked)}
          data-testid="session-move-interrupt"
        />{" "}
        Interrupt a busy session and cancel its pending approvals
      </label>
      <div className={styles.addRow}>
        <button className={styles.actionButton} disabled={busy || !ready} onClick={check} data-testid="session-move-check">{/* analytics-exempt */}
          Check
        </button>
        <button className={styles.actionButton} disabled={busy || !ready} onClick={start} data-testid="session-move-start">{/* analytics-exempt */}
          Move
        </button>
      </div>
      {checks && (
        <ul data-testid="session-move-checks">
          {checks.map((c) => (
            <li key={c.id}>
              {c.id}: {c.status}
              {c.fixHint ? ` (${c.fixHint})` : ""}
            </li>
          ))}
        </ul>
      )}
      <h3 className={styles.subheading}>Moves in flight</h3>
      {moves.length === 0 ? (
        <p className={styles.description}>None.</p>
      ) : (
        <ul className={styles.overrideList} data-testid="session-move-list">
          {moves.map((m) => (
            <li className={styles.overrideRow} key={m.moveId}>
              <span>
                {m.sessionUuid} ({m.role}) &rarr; {m.peerHostId}: {m.phase}
                {m.transcriptMode ? `, conversation ${m.transcriptMode}` : ""}
              </span>
              <button className={styles.removeButton} onClick={() => cancel(m.moveId)} aria-label={`Cancel move ${m.moveId}`}>{/* analytics-exempt */}
                Cancel
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
