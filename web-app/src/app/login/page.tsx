"use client";

import { useState, useEffect, Suspense } from "react";
import { usePageView } from "@/lib/analytics/usePageView";
import { useRouter, useSearchParams } from "@/lib/nav";
import { loginWithPasskey, registerPasskey } from "@/lib/auth/passkey";
import { useAuth } from "@/lib/contexts/AuthContext";
import * as styles from "./login.css";

function LoginContent() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { authEnabled, authenticated, hasCredentials, setupActive, loading, loadState, refresh } = useAuth();

  const [status, setStatus] = useState<"idle" | "working" | "error">("idle");
  const [errorMsg, setErrorMsg] = useState("");
  const isHttps = typeof window !== "undefined" && window.location.protocol === "https:";

  const setupToken = searchParams.get("setup_token") ?? undefined;
  const isSetup = !hasCredentials || !!setupToken;

  // If auth is not enabled or user is already authenticated, go home
  useEffect(() => {
    // A failed status fetch says nothing about auth being off: never navigate on error.
    if (!loading && loadState !== "error") {
      if (!authEnabled || authenticated) {
        router.replace("/");
      }
    }
  }, [loading, loadState, authEnabled, authenticated, router]);

  const handleLogin = async () => {
    setStatus("working");
    setErrorMsg("");
    try {
      await loginWithPasskey();
      await refresh();
      router.replace("/");
    } catch (e) {
      setStatus("error");
      setErrorMsg(e instanceof Error ? e.message : String(e));
    }
  };

  const handleRegister = async () => {
    setStatus("working");
    setErrorMsg("");
    try {
      await registerPasskey(setupToken);
      await refresh();
      router.replace("/");
    } catch (e) {
      setStatus("error");
      setErrorMsg(e instanceof Error ? e.message : String(e));
    }
  };

  if (loading) {
    return (
      <main id="main-content" className={styles.container}>
        <div className={styles.card}>
          <p className={styles.hint}>Checking auth status…</p>
        </div>
      </main>
    );
  }

  if (loadState === "error") {
    return (
      <main id="main-content" className={styles.container}>
        <div className={styles.card}>
          <p className={styles.error} role="alert">Can&apos;t reach the sign-in status check.</p>
          <button onClick={() => void refresh()} className="btn btn-primary">{/* analytics-exempt */}
            Retry
          </button>
        </div>
      </main>
    );
  }

  return (
    <main id="main-content" className={styles.container}>
      <div className={styles.card}>
        <div className={styles.logo}>⚔️</div>
        <h1 className={styles.title}>Stapler Squad</h1>

        {isSetup ? (
          <>
            <p className={styles.subtitle}>Set up remote access</p>
            <p className={styles.hint}>
              Register a passkey to secure remote access.
              Your browser or phone will prompt you to use Face ID, Touch ID, or a security key.
            </p>
            <button
              className={styles.button}
              onClick={handleRegister}
              disabled={status === "working"}
            >
              {/* analytics-exempt */}
              {status === "working" ? "Registering…" : "Register Passkey"}
            </button>
          </>
        ) : (
          <>
            <p className={styles.subtitle}>Sign in to continue</p>
            <p className={styles.hint}>
              Use your registered passkey (Face ID, Touch ID, or security key) to sign in.
            </p>
            <button
              className={styles.button}
              onClick={handleLogin}
              disabled={status === "working"}
            >
              {/* analytics-exempt */}
              {status === "working" ? "Signing in…" : "Sign in with Passkey"}
            </button>
          </>
        )}

        {status === "error" && (
          <p className={styles.error}>{errorMsg}</p>
        )}

        {!hasCredentials && !setupToken && (
          <p className={styles.setupHint}>
            To register, use the setup URL printed in the server console.
          </p>
        )}

        {isHttps && (
          <div className={styles.caDivider}>
            <p className={styles.hint}>
              First time on this device? Install the CA certificate so your browser trusts this server.
            </p>
            <a href="/auth/ca.pem" download className={styles.secondaryButton}>
              ⬇ Download CA Certificate
            </a>
          </div>
        )}
      </div>
    </main>
  );
}

export default function LoginPage() {
  usePageView();
  return (
    <Suspense>
      <LoginContent />
    </Suspense>
  );
}
