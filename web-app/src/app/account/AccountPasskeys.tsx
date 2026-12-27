"use client";

import { useState, useEffect, useCallback, useRef } from "react";
import { useRouter } from "@/lib/nav";
import { useAuth } from "@/lib/contexts/AuthContext";
import { routes } from "@/lib/routes";
import {
  generateInvite,
  listCredentials,
  revokeCredential,
  PasskeyHttpError,
  type InviteResponse,
  type CredentialInfo,
} from "@/lib/auth/passkey";
import { AddProxyPasskey } from "./AddProxyPasskey";
import { ModalHeading } from "@/components/ui/ModalFrame";
import { ModalDialog } from "./ModalDialog";
import * as s from "./account.css";

// ─── Countdown ────────────────────────────────────────────────────────────────

function Countdown({ ttlSeconds }: { ttlSeconds: number }) {
  const [left, setLeft] = useState(ttlSeconds);

  useEffect(() => {
    if (left <= 0) return;
    const id = setInterval(() => {
      setLeft((n) => {
        if (n <= 1) {
          clearInterval(id);
          return 0;
        }
        return n - 1;
      });
    }, 1000);
    return () => clearInterval(id);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  if (left <= 0) {
    return <p className={`${s.countdown} ${s.countdownExpired}`}>Invite expired — generate a new one</p>;
  }

  const m = Math.floor(left / 60);
  const sec = left % 60;
  return (
    <p className={s.countdown}>
      Expires in {m}:{String(sec).padStart(2, "0")}
    </p>
  );
}

// ─── Add Device Modal ─────────────────────────────────────────────────────────

function AddDeviceModal({ onClose, onSuccess }: { onClose: () => void; onSuccess: () => void }) {
  // Captured once at mount: each step is its own frame, and by the second one the opener's focus is already gone.
  const openerRef = useRef<HTMLElement | null>(document.activeElement instanceof HTMLElement ? document.activeElement : null);
  const [label, setLabel] = useState("");
  const [invite, setInvite] = useState<InviteResponse | null>(null);
  const [showUrl, setShowUrl] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);

  const generate = async () => {
    setLoading(true);
    setError("");
    try {
      const data = await generateInvite(label || "New Device");
      setInvite(data);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  };

  const copyUrl = async () => {
    if (!invite) return;
    await navigator.clipboard.writeText(invite.registration_url);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  if (!invite) {
    return (
      <ModalDialog key="form" onClose={onClose} canClose={!loading} restore={openerRef}>
          <ModalHeading className={s.modalTitle}>Add New Device</ModalHeading>
          <p className={s.stepDesc}>
            Give this device a name so you can identify it later (e.g. &ldquo;iPhone 15&rdquo;).
          </p>
          <input
            type="text"
            placeholder="Device name (optional)"
            aria-label="Device name (optional)"
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && generate()}
            style={{
              width: "100%",
              padding: "0.5rem 0.75rem",
              borderRadius: "6px",
              border: "1px solid var(--border-color)",
              background: "var(--input-background)",
              color: "var(--input-text)",
              fontSize: "0.875rem",
              boxSizing: "border-box",
            }}
          />
          {error && <p className={s.errorText}>{error}</p>}
          <div className={s.modalActions}>
            <button className={s.ghostButton} onClick={onClose}>{/* analytics-exempt */}Cancel</button>
            <button className={s.primaryButton} onClick={generate} disabled={loading}>{/* analytics-exempt */}
              {loading ? "Generating…" : "Generate Invite"}
            </button>
          </div>
      </ModalDialog>
    );
  }

  return (
    <ModalDialog key="invite" onClose={onClose} restore={openerRef}>
        <ModalHeading className={s.modalTitle}>Add New Device</ModalHeading>

        <ol className={s.stepList}>
          {/* Step 1: Install CA cert */}
          <li className={s.step}>
            <span className={s.stepNumber}>1</span>
            <div className={s.stepContent}>
              <p className={s.stepTitle}>Install the CA certificate on the new device</p>
              <p className={s.stepDesc}>
                Scan the left QR code to download the certificate, then install it:
              </p>
              <p className={s.stepDesc}>
                <strong>iOS</strong>: Download → Settings → General → VPN &amp; Device Management → [cert] → Install.
                Then Settings → General → About → Certificate Trust Settings → enable.
              </p>
              <p className={s.stepDesc}>
                <strong>Android</strong>: Download → Settings → Security → Encryption &amp; credentials → Install a certificate → CA Certificate.
              </p>
              <p className={s.stepDesc}>
                <strong>macOS / Windows</strong>: Download and double-click the .pem file to add it to the trust store.
              </p>
              <div className={s.qrRow}>
                <div className={s.qrBlock}>
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img src={invite.ca_qr_data_url} alt="CA cert QR code" className={s.qrImage} />
                  <span className={s.qrLabel}>CA Certificate</span>
                </div>
              </div>
            </div>
          </li>

          {/* Step 2: Register passkey */}
          <li className={s.step}>
            <span className={s.stepNumber}>2</span>
            <div className={s.stepContent}>
              <p className={s.stepTitle}>Register a passkey on the new device</p>
              <p className={s.stepDesc}>
                Scan the QR code with the new device&rsquo;s camera, then follow the browser prompt.
              </p>
              <div className={s.qrRow}>
                <div className={s.qrBlock}>
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img src={invite.reg_qr_data_url} alt="Registration QR code" className={s.qrImage} />
                  <span className={s.qrLabel}>Registration</span>
                </div>
              </div>
              <Countdown ttlSeconds={invite.ttl_seconds} />
              {showUrl ? (
                <div className={s.urlRow}>
                  <span className={s.urlText} title={invite.registration_url}>
                    {invite.registration_url}
                  </span>
                  <button className={s.ghostButton} onClick={copyUrl}>{/* analytics-exempt */}
                    {copied ? "Copied!" : "Copy"}
                  </button>
                </div>
              ) : (
                <button
                  className={`${s.ghostButton} ${s.urlShowButton}`}
                  onClick={() => setShowUrl(true)}
                >{/* analytics-exempt */}
                  Can&rsquo;t scan? Show URL
                </button>
              )}
            </div>
          </li>
        </ol>

        <div className={s.modalActions}>
          <button className={s.ghostButton} onClick={() => { setInvite(null); setLabel(""); }}>{/* analytics-exempt */}
            Regenerate
          </button>
          <button className={s.primaryButton} onClick={() => { onSuccess(); onClose(); }}>{/* analytics-exempt */}
            Done
          </button>
        </div>
    </ModalDialog>
  );
}

// ─── Revoke Confirm Dialog ────────────────────────────────────────────────────

function RevokeConfirmDialog({
  credential,
  isLast,
  commandSignIn,
  rpId,
  busy,
  error,
  onConfirm,
  onCancel,
}: {
  credential: CredentialInfo;
  isLast: boolean;
  /** The server also offers the sign-in command, so removing the last passkey is recoverable. */
  commandSignIn: boolean;
  /** The proxy address when signed in on one: removing its last passkey ends only that address's sessions. */
  rpId?: string;
  busy: boolean;
  error: string;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <ModalDialog onClose={onCancel} canClose={!busy}>
        <ModalHeading className={s.modalTitle}>Revoke passkey?</ModalHeading>
        <p className={s.stepDesc}>
          Remove <strong>{credential.display_name || "this passkey"}</strong>? The device will no longer be able to sign in.
        </p>
        {isLast && (
          <p className={s.warningText}>
            {rpId
              ? `This is your last passkey for ${rpId}. Removing it ends your sessions at this address only. You can sign in again with the sign-in command.`
              : commandSignIn
              ? "This is your last passkey. If no other address has one, removing it ends all sessions. You can sign in again with the sign-in command."
              : "This is your last passkey. Revoking it will sign out all active sessions and lock you out of remote access until you use the CLI to register a new passkey."}
          </p>
        )}
        {error && <p className={s.errorText} role="alert">{error}</p>}
        <div className={s.modalActions}>
          <button className={s.ghostButton} onClick={onCancel} disabled={busy}>{/* analytics-exempt */}Cancel</button>
          <button className={s.dangerButton} onClick={onConfirm} aria-disabled={busy}>{/* analytics-exempt */}
            {busy ? "Removing..." : isLast && !commandSignIn ? "Revoke and lock out" : "Revoke"}
          </button>
        </div>
    </ModalDialog>
  );
}

// ─── Credential Row ───────────────────────────────────────────────────────────

function CredentialRow({
  cred,
  onRevoke,
}: {
  cred: CredentialInfo;
  onRevoke: (cred: CredentialInfo) => void;
}) {
  const createdAt = cred.created_at
    ? new Date(cred.created_at).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" })
    : "Unknown date";
  const lastUsed = cred.last_used_at
    ? new Date(cred.last_used_at).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" })
    : "Never";

  return (
    <div className={s.credentialRow}>
      <div className={s.credentialInfo}>
        <span className={s.credentialName}>{cred.display_name || "Passkey"}</span>
        {cred.rp_id && (
          <span className={s.credentialMeta} data-testid="credential-address">{cred.rp_id}</span>
        )}
        <span className={s.credentialMeta}>
          Registered {createdAt} · Last used {lastUsed}
        </span>
      </div>
      <button
        className={s.dangerButton}
        onClick={() => onRevoke(cred)}
        title="Revoke this passkey"
      >{/* analytics-exempt */}
        Revoke
      </button>
    </div>
  );
}

/** The passkey list, add-device and revoke flows. */
export function AccountPasskeys() {
  const router = useRouter();
  const { authEnabled, authenticated, loading: authLoading, loginMethods, passkeyRpId, refresh } = useAuth();
  const commandSignIn = loginMethods?.includes("local_code") ?? false;

  const [credentials, setCredentials] = useState<CredentialInfo[]>([]);
  const [credsLoading, setCredsLoading] = useState(true);
  const [credsError, setCredsError] = useState("");
  const [showAddModal, setShowAddModal] = useState(false);
  const [revoking, setRevoking] = useState<CredentialInfo | null>(null);
  const [removing, setRemoving] = useState(false);
  const [removeError, setRemoveError] = useState("");
  const [removedNotice, setRemovedNotice] = useState("");
  const removeInFlight = useRef(false);
  const noticeRef = useRef<HTMLParagraphElement>(null);

  // The revoked row's button (the dialog opener) is gone, so focus would drop to <body>.
  useEffect(() => {
    if (removedNotice) noticeRef.current?.focus();
  }, [removedNotice]);

  const loadCredentials = useCallback(async () => {
    setRemovedNotice("");
    setCredsLoading(true);
    setCredsError("");
    try {
      const data = await listCredentials();
      setCredentials(data);
    } catch (e) {
      setCredsError(e instanceof Error ? e.message : String(e));
    } finally {
      setCredsLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!authLoading && authEnabled && authenticated) {
      loadCredentials();
    }
  }, [authLoading, authEnabled, authenticated, loadCredentials]);

  const handleRevoke = async (cred: CredentialInfo) => {
    if (removeInFlight.current) return;
    removeInFlight.current = true;
    setRemoving(true);
    setRemoveError("");
    try {
      const result = await revokeCredential(cred.id);
      setRevoking(null);
      // On a proxy address last_credential ends only that address's sessions, so confirm ours is among them.
      if (result.last_credential && !(await refresh({ fresh: true }))) {
        router.replace(routes.login);
        return;
      }
      await loadCredentials();
      setRemovedNotice("Passkey removed.");
    } catch (e) {
      setRemoveError((e instanceof PasskeyHttpError && e.detail) || "Couldn't remove the passkey. Try again.");
    } finally {
      removeInFlight.current = false;
      setRemoving(false);
    }
  };

  return (
    <>
      <section className={s.section}>
        <h2 className={s.sectionTitle}>Your Passkeys</h2>

        {passkeyRpId && <AddProxyPasskey host={passkeyRpId} onAdded={loadCredentials} />}
        {removedNotice && <p ref={noticeRef} tabIndex={-1} role="status" className={s.credentialMeta}>{removedNotice}</p>}

        {credsLoading ? (
          <p className={s.emptyState}>Loading passkeys…</p>
        ) : credsError ? (
          <p className={s.errorText}>{credsError}</p>
        ) : credentials.length === 0 ? (
          <p className={s.emptyState}>
            {passkeyRpId ? "No passkeys yet. Add one for this address above." : "No passkeys registered."}
          </p>
        ) : (
          <div className={s.credentialList}>
            {credentials.map((cred) => (
              <CredentialRow
                key={cred.id}
                cred={cred}
                onRevoke={(c) => {
                  setRemoveError("");
                  setRemovedNotice("");
                  setRevoking(c);
                }}
              />
            ))}
          </div>
        )}

        <div>
          <button className={s.primaryButton} onClick={() => setShowAddModal(true)}>{/* analytics-exempt */}
            Add New Device
          </button>
        </div>
      </section>

      {showAddModal && (
        <AddDeviceModal
          onClose={() => setShowAddModal(false)}
          onSuccess={loadCredentials}
        />
      )}

      {revoking && (
        <RevokeConfirmDialog
          credential={revoking}
          isLast={credentials.length === 1}
          commandSignIn={commandSignIn}
          rpId={passkeyRpId}
          busy={removing}
          error={removeError}
          onConfirm={() => void handleRevoke(revoking)}
          onCancel={() => setRevoking(null)}
        />
      )}
    </>
  );
}
