"use client";

import { useState, useEffect, useCallback, useRef } from "react";
import { createClient } from "@connectrpc/connect";
import { SessionService } from "@/gen/session/v1/session_pb";
import { getConnectTransport } from "@/lib/api/transport";
import { scrollSettings, parseOverride } from "@/lib/terminal/scrollOverride";
import type { ScrollOverride } from "@/lib/terminal/scrollRouting";
import {
  container,
  sectionTitle,
  sectionDescription,
  optionRow,
  optionButton,
  optionButtonActive,
  optionLabel,
  optionDescription,
  optionDescriptionBlock,
  errorText,
  visuallyHidden,
} from "./InputModeSetting.css";

const OPTIONS: { value: ScrollOverride; label: string; description: string }[] = [
  {
    value: "auto",
    label: "Auto-detect (recommended)",
    description: "Page through Claude Code's own history in full-screen mode; tmux history otherwise.",
  },
  {
    value: "tui",
    label: "App history (page keys)",
    description: "Always forward PageUp/PageDown to the running program's own history navigation.",
  },
  {
    value: "local",
    label: "Terminal history (tmux)",
    description: "Always use tmux scrollback, restoring the previous behavior.",
  },
];

/** System-wide scroll mode, persisted to config.json (session_defaults.scroll_mode). */
export function ScrollModeSetting() {
  const [current, setCurrent] = useState<ScrollOverride>("auto");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [announcement, setAnnouncement] = useState("");
  const [error, setError] = useState<string | null>(null);
  const savingRef = useRef(false);

  useEffect(() => {
    const client = createClient(SessionService, getConnectTransport());
    client
      .getSessionDefaults({})
      .then((res) => setCurrent(parseOverride(res.defaults?.scrollMode)))
      .catch(() => {})
      .finally(() => setLoading(false));
  }, []);

  const handleSelect = useCallback(
    async (value: ScrollOverride) => {
      if (savingRef.current) return;
      savingRef.current = true;
      const previous = current;
      setSaving(true);
      setError(null);
      try {
        const client = createClient(SessionService, getConnectTransport());
        // UpdateGlobalDefaults replaces every field, so re-send the stored values.
        const { defaults: d } = await client.getSessionDefaults({});
        await client.updateGlobalDefaults({
          program: d?.program ?? "",
          autoYes: d?.autoYes ?? false,
          tags: d?.tags ?? [],
          envVars: d?.envVars ?? {},
          cliFlags: d?.cliFlags ?? "",
          oneOffBaseDir: d?.oneOffBaseDir ?? "",
          newProjectBaseDir: d?.newProjectBaseDir ?? "",
          maxAutoReworkIterations: d?.maxAutoReworkIterations ?? 0,
          maxConcurrentBacklogWorkItems: d?.maxConcurrentBacklogWorkItems ?? 0,
          staleSessionThresholdMinutes: d?.staleSessionThresholdMinutes ?? 0,
          staleSessionNotifyEnabled: d?.staleSessionNotifyEnabled ?? true,
          retryPolicy: d?.retryPolicy,
          autonomousMaxTurns: d?.autonomousMaxTurns ?? 0,
          scrollMode: value === "auto" ? "" : value,
        });
        // The saved value now governs this device too, replacing any per-device choice.
        scrollSettings.clearOverride();
        scrollSettings.setServerDefault(value);
        setCurrent(value);
        setAnnouncement(`${OPTIONS.find((o) => o.value === value)?.label ?? value} selected`);
      } catch {
        setCurrent(previous);
        setError("Failed to save scroll mode. Please try again.");
      } finally {
        savingRef.current = false;
        setSaving(false);
      }
    },
    [current],
  );

  return (
    <div className={container} aria-busy={saving}>
      <div>
        <h3 className={sectionTitle}>Scroll Mode</h3>
        <p className={sectionDescription}>
          How the scroll button and mouse wheel page through history. Saved on the server for every browser; a per-device choice from the session scroll picker still wins on that device.
        </p>
      </div>
      {error && (
        <p role="alert" className={errorText}>
          {error}
        </p>
      )}
      <div className={optionRow} role="radiogroup" aria-label="Scroll mode" aria-busy={loading}>
        {OPTIONS.map((opt) => {
          const isActive = current === opt.value;
          const descId = `scroll-mode-desc-${opt.value}`;
          return (
            <label key={opt.value} className={`${optionButton}${isActive ? ` ${optionButtonActive}` : ""}`}>
              <input
                type="radio"
                name="scroll-mode"
                value={opt.value}
                checked={isActive}
                onChange={() => handleSelect(opt.value)}
                disabled={loading}
                aria-describedby={descId}
                data-testid={`scroll-mode-option-${opt.value}`}
              />
              <span className={optionLabel}>{opt.label}</span>
              <span id={descId} className={`${optionDescription} ${optionDescriptionBlock}`}>
                {opt.description}
              </span>
            </label>
          );
        })}
      </div>
      <div role="status" aria-live="polite" aria-atomic="true" className={visuallyHidden}>
        {announcement}
      </div>
    </div>
  );
}
