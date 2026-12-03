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

const ADD_DEVICE_TITLE_ID = "add-device-title";
const REVOKE_TITLE_ID = "revoke-passkey-title";

function AddDeviceModal({ onClose, onSuccess }: { onClose: () => void; onSuccess: () => void }) {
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
      <ModalDialog titleId={ADD_DEVICE_TITLE_ID} onClose={onClose} canClose={!loading}>
          <h2 id={ADD_DEVICE_TITLE_ID} className={s.modalTitle}>Add New Device</h2>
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
    <ModalDialog titleId={ADD_DEVICE_TITLE_ID} onClose={onClose}>
        <h2 id={ADD_DEVICE_TITLE_ID} className={s.modalTitle}>Add New Device</h2>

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
  busy,
  error,
  onConfirm,
  onCancel,
}: {
  credential: CredentialInfo;
  isLast: boolean;
  /** The server also offers the sign-in command, so removing the last passkey is recoverable. */
  commandSignIn: boolean;
  busy: boolean;
  error: string;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <ModalDialog titleId={REVOKE_TITLE_ID} onClose={onCancel} canClose={!busy}>
        <h2 id={REVOKE_TITLE_ID} className={s.modalTitle}>Revoke passkey?</h2>
        <p className={s.stepDesc}>
          Remove <strong>{credential.display_name || "this passkey"}</strong>? The device will no longer be able to sign in.
        </p>
        {isLast && (
          <p className={s.warningText}>
            {commandSignIn
              ? "This is your last passkey. Removing it ends all sessions. You can sign in again with the sign-in command."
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
  showAddress,
  foreignAddress,
  onRevoke,
}: {
  cred: CredentialInfo;
  /** Label the address the passkey belongs to (servers that offer passkeys with the sign-in command). */
  showAddress: boolean;
  /** Registered on another address: a session here cannot revoke it (the server answers 404). */
  foreignAddress: boolean;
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
        {(showAddress || cred.rp_id) && (
          <span className={s.credentialMeta} data-testid="credential-address">
            {cred.rp_id || "Older passkey (address not recorded)"}
          </span>
        )}
        <span className={s.credentialMeta}>
          Registered {createdAt} · Last used {lastUsed}
        </span>
      </div>
      <button
        className={s.dangerButton}
        onClick={() => onRevoke(cred)}
        disabled={foreignAddress}
        title={foreignAddress ? `Remove it while signed in at ${cred.rp_id}` : "Revoke this passkey"}
      >{/* analytics-exempt */}
        Revoke
      </button>
    </div>
  );
}

/** The passkey list, add-device and revoke flows. */
export function AccountPasskeys() {
  const router = useRouter();
  const { authEnabled, authenticated, loading: authLoading, loginMethods } = useAuth();
  const commandSignIn = loginMethods?.includes("local_code") ?? false;
  const proxyPasskeys = commandSignIn && (loginMethods?.includes("passkey") ?? false);

  const [credentials, setCredentials] = useState<CredentialInfo[]>([]);
  const [credsLoading, setCredsLoading] = useState(true);
  const [credsError, setCredsError] = useState("");
  const [showAddModal, setShowAddModal] = useState(false);
  const [revoking, setRevoking] = useState<CredentialInfo | null>(null);
  const [removing, setRemoving] = useState(false);
  const [removeError, setRemoveError] = useState("");
  const [removedNotice, setRemovedNotice] = useState("");
  const removeInFlight = useRef(false);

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
      if (result.last_credential) {
        // Session cookie was invalidated server-side; redirect to login.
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

        {proxyPasskeys && <AddProxyPasskey onAdded={loadCredentials} />}
        {removedNotice && <p role="status" className={s.credentialMeta}>{removedNotice}</p>}

        {credsLoading ? (
          <p className={s.emptyState}>Loading passkeys…</p>
        ) : credsError ? (
          <p className={s.errorText}>{credsError}</p>
        ) : credentials.length === 0 ? (
          <p className={s.emptyState}>
            {proxyPasskeys ? "No passkeys yet. Add one for this address above." : "No passkeys registered."}
          </p>
        ) : (
          <div className={s.credentialList}>
            {credentials.map((cred) => (
              <CredentialRow
                key={cred.id}
                cred={cred}
                showAddress={proxyPasskeys}
                foreignAddress={proxyPasskeys && !!cred.rp_id && cred.rp_id !== window.location.hostname}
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
          busy={removing}
          error={removeError}
          onConfirm={() => void handleRevoke(revoking)}
          onCancel={() => setRevoking(null)}
        />
      )}
    </>
  );
}
