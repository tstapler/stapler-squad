"use client";

import { useEffect, useState } from "react";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";
import { getAuthStatus } from "@/lib/auth/passkey";

export const SSH_COMMAND_REMOTES_FLAG = "ssh_command_remotes";
export const SSH_CONFIG_REMOTES_FLAG = "ssh_config_remotes";

export interface CommandRemoteGate {
  /** `ssh_command_remotes` is on (config file only; the UI cannot change it). */
  flagOn: boolean;
  /** `ssh_config_remotes` is on (config file only): ssh_config alias remotes may be added. */
  aliasFlagOn: boolean;
  /** "idle" until auth status is needed, then "loading" -> "ready" | "error". */
  authState: "idle" | "loading" | "ready" | "error";
  authEnabled: boolean;
  authenticated: boolean;
}

/**
 * Advisory state for command-bearing remotes: the flag plus `GET /auth/status`.
 * The server fence stays authoritative. Auth status is read only when the flag is
 * on or `alwaysReadAuth` is set, so a page with no command remotes makes no request.
 */
export function useCommandRemoteGate(alwaysReadAuth = false): CommandRemoteGate {
  const flagOn = useFeatureFlag(SSH_COMMAND_REMOTES_FLAG);
  const aliasFlagOn = useFeatureFlag(SSH_CONFIG_REMOTES_FLAG);
  const needAuth = flagOn || aliasFlagOn || alwaysReadAuth;
  const [auth, setAuth] = useState<{ state: CommandRemoteGate["authState"]; enabled: boolean; authenticated: boolean }>({
    state: "idle",
    enabled: false,
    authenticated: false,
  });

  useEffect(() => {
    if (!needAuth) return;
    let live = true;
    setAuth((prev) => ({ ...prev, state: "loading" }));
    getAuthStatus()
      .then((status) => {
        if (live) setAuth({ state: "ready", enabled: status.auth_enabled, authenticated: status.authenticated });
      })
      .catch(() => {
        if (live) setAuth({ state: "error", enabled: false, authenticated: false });
      });
    return () => {
      live = false;
    };
  }, [needAuth]);

  return { flagOn, aliasFlagOn, authState: auth.state, authEnabled: auth.enabled, authenticated: auth.authenticated };
}

/** True when the caller may add or trust a command-bearing remote from this UI. */
export function canUseCommandRemotes(gate: CommandRemoteGate): boolean {
  return (gate.flagOn || gate.aliasFlagOn) && gate.authState === "ready" && gate.authEnabled && gate.authenticated;
}

/** Why the "SSH via command" kind is unavailable, or null when it is available. */
export function commandKindDisabledReason(gate: CommandRemoteGate): string | null {
  if (gate.authState === "idle" || gate.authState === "loading") return "Checking sign-in state…";
  if (gate.authState === "error") return "Could not check sign-in state. Reload the page to try again.";
  if (!gate.authEnabled) {
    return "Adding a command remote needs authentication. Add it in config.json instead, then run `stapler-squad remote trust <name>`.";
  }
  if (!gate.authenticated) return "Sign in to add a remote that runs a command on this machine.";
  return null;
}
