"use client";
// +feature: auth:sign-in-command

import { useEffect, useMemo, useRef, useState } from "react";
import { useAuth } from "@/lib/contexts/AuthContext";
import {
  WORKSPACE_PLACEHOLDER,
  isValidWorkspaceLabel,
  readWorkspaceLabel,
  signInCommand,
  usesDefaultHeaderPath,
  writeWorkspaceLabel,
} from "@/lib/auth/signInCommand";
import * as styles from "./authSurface.css";

const NAME_HINT = "Use letters, digits, dot, dash or underscore, starting with a letter or digit";
const COPIED_FOR_MS = 2000;

interface SignInCommandProps {
  /** `data-testid` of the command block: one per surface, so tests can tell them apart. */
  testId: string;
  /** `when-unset` hides the name field once a workspace name is remembered (banner and overlay). */
  nameInput?: "always" | "when-unset";
}

/** The sign-in command, its workspace-name field and the copy button: one builder for every surface. */
export function SignInCommand({ testId, nameInput = "always" }: SignInCommandProps) {
  const { localTokenHeaderHint } = useAuth();
  const [label, setLabel] = useState<string | undefined>(() => readWorkspaceLabel());
  const [nameHint, setNameHint] = useState<string | null>(null);
  const [copyState, setCopyState] = useState<"idle" | "copied">("idle");
  const [copyMessage, setCopyMessage] = useState("");
  const preRef = useRef<HTMLPreElement>(null);
  const copiedTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const origin = typeof window === "undefined" ? "" : window.location.origin;
  const command = useMemo(() => signInCommand(origin, label, localTokenHeaderHint), [origin, label, localTokenHeaderHint]);

  useEffect(() => () => {
    if (copiedTimer.current) clearTimeout(copiedTimer.current);
  }, []);

  if (command === null) {
    return (
      <p className={styles.hintText} data-testid="signin-origin-hint">
        Open this page from its normal address to get a sign-in command
      </p>
    );
  }

  const onNameChange = (value: string) => {
    if (value === "") {
      setLabel(undefined);
      setNameHint(null);
      writeWorkspaceLabel("");
    } else if (isValidWorkspaceLabel(value)) {
      setLabel(value);
      setNameHint(null);
      writeWorkspaceLabel(value);
    } else {
      setNameHint(NAME_HINT);
    }
  };

  const selectCommand = () => {
    const pre = preRef.current;
    const selection = window.getSelection();
    if (!pre || !selection) return;
    const range = document.createRange();
    range.selectNodeContents(pre);
    selection.removeAllRanges();
    selection.addRange(range);
  };

  const copy = async () => {
    try {
      if (!navigator.clipboard?.writeText) throw new Error("no clipboard");
      await navigator.clipboard.writeText(command);
    } catch {
      selectCommand();
      setCopyMessage("Press Ctrl/Cmd+C to copy");
      return;
    }
    setCopyState("copied");
    setCopyMessage("Command copied");
    if (copiedTimer.current) clearTimeout(copiedTimer.current);
    copiedTimer.current = setTimeout(() => setCopyState("idle"), COPIED_FOR_MS);
  };

  const [beforeName, afterName] = label === undefined ? command.split(` ${WORKSPACE_PLACEHOLDER} `) : [command, ""];
  const showName = nameInput === "always" || label === undefined;
  const hintId = `${testId}-name-hint`;

  return (
    <div className={styles.stack}>
      {showName && (
        <div className={styles.nameRow}>
          <label className={styles.nameLabel} htmlFor={`${testId}-name`}>Workspace name</label>
          <input
            id={`${testId}-name`}
            className={styles.nameInput}
            value={label ?? ""}
            placeholder={WORKSPACE_PLACEHOLDER}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            aria-describedby={hintId}
            onChange={(e) => onNameChange(e.target.value)}
          />
          <p id={hintId} className={styles.hintText}>
            {nameHint ?? (label === undefined ? `Replace ${WORKSPACE_PLACEHOLDER} with your workspace name before running` : "")}
          </p>
        </div>
      )}
      <pre ref={preRef} className={styles.commandBlock} tabIndex={0} data-testid={testId}>
        {label === undefined ? (
          <>
            {beforeName} <mark className={styles.placeholderMark} data-testid="workspace-placeholder">{WORKSPACE_PLACEHOLDER}</mark> {afterName}
          </>
        ) : (
          command
        )}
      </pre>
      {usesDefaultHeaderPath(localTokenHeaderHint) && (
        <p className={styles.hintText} data-testid="header-path-note">
          Using the default location. If the command fails, your config directory may differ.
        </p>
      )}
      <p className={styles.hintText} data-testid="port-note">
        The command assumes Stapler Squad listens on localhost:8543 on the workspace.
      </p>
      <button type="button" className={styles.actionButton} onClick={() => void copy()}>{/* analytics-exempt */}
        {copyState === "copied" ? "Copied" : "Copy command"}
      </button>
      <p className={styles.statusText} role="status" data-testid="copy-status">{copyMessage}</p>
    </div>
  );
}
