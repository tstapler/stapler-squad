"use client";

import { lazyComponent } from "@/lib/lazy";
import { useAuth } from "@/lib/contexts/AuthContext";
import * as styles from "./AuthIndicator.css";

const placeholder = () => <span className={styles.placeholder} aria-hidden="true" data-testid="auth-chip-placeholder" />;
const AuthIndicatorBody = lazyComponent(() => import("./AuthIndicator").then((m) => ({ default: m.AuthIndicator })), { loading: placeholder });

/**
 * First-paint gate for the auth chip: renders nothing until status says auth is on and the user is signed in,
 * and only then loads the chip code. The header keeps its slot reserved meanwhile so nothing shifts.
 */
export function AuthIndicator({ variant = "header", compact = false }: { variant?: "header" | "drawer"; compact?: boolean } = {}) {
  const { authEnabled, authenticated, loadState, hasLoaded } = useAuth();
  const settled = hasLoaded === true || loadState === "ready";
  if (!settled) return variant === "drawer" ? null : placeholder();
  if (!authEnabled || !authenticated) return null;
  return <AuthIndicatorBody variant={variant} compact={compact} />;
}
