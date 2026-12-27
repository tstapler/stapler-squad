"use client";

import { useEffect, useId, useMemo, useRef, useState } from "react";
import type { ResolveSshAliasResult, SshAliasList } from "@/lib/hooks/useSshAliasApi";
import * as formStyles from "./AddRemoteForm.css";
import * as styles from "./SshAliasFields.css";

export interface SshAliasApi {
  listSshAliases: (opts?: { signal?: AbortSignal }) => Promise<SshAliasList>;
  resolveSshAlias: (hostEntry: string, opts?: { signal?: AbortSignal }) => Promise<ResolveSshAliasResult>;
}

export interface SshAliasFieldsProps {
  api: SshAliasApi;
  /** The alias the user selected from the list, or "" when none is. */
  value: string;
  /** Called with the selected alias, or "" when the user edits the text after selecting. */
  onChange: (alias: string) => void;
  disabled?: boolean;
}

/**
 * ARIA 1.2 combobox over the ssh config's Host names. Only an entry picked from the list counts as a
 * selection: typed text that is not picked sets no alias, so a free-typed host never reaches `ssh -G`.
 */
export function SshAliasFields({ api, value, onChange, disabled }: SshAliasFieldsProps) {
  const id = useId();
  const listId = `${id}-list`;
  const [list, setList] = useState<SshAliasList | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [text, setText] = useState(value);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const [resolved, setResolved] = useState<ResolveSshAliasResult | null>(null);
  const apiRef = useRef(api);
  apiRef.current = api;

  useEffect(() => {
    const controller = new AbortController();
    apiRef.current
      .listSshAliases({ signal: controller.signal })
      .then((l) => !controller.signal.aborted && setList(l))
      .catch((e) => !controller.signal.aborted && setLoadError(e instanceof Error ? e.message : String(e)));
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (!value) {
      setResolved(null);
      return;
    }
    const controller = new AbortController();
    apiRef.current
      .resolveSshAlias(value, { signal: controller.signal })
      .then((r) => setResolved(r))
      .catch((e) => {
        if (!controller.signal.aborted) setResolved({ errorMessage: e instanceof Error ? e.message : String(e) });
      });
    return () => controller.abort();
  }, [value]);

  const matches = useMemo(() => {
    const q = text.trim().toLowerCase();
    return (list?.aliases ?? []).filter((a) => q === "" || a.toLowerCase().includes(q));
  }, [list, text]);

  const select = (alias: string) => {
    setText(alias);
    setOpen(false);
    onChange(alias);
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setOpen(true);
      setActive((i) => Math.min(i + 1, Math.max(matches.length - 1, 0)));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((i) => Math.max(i - 1, 0));
    } else if (e.key === "Enter" && open && matches[active]) {
      e.preventDefault();
      select(matches[active]);
    } else if (e.key === "Escape") {
      setOpen(false);
    }
  };

  const info = resolved?.info;
  return (
    <div className={formStyles.fieldGroup}>
      <label className={formStyles.label} htmlFor={`${id}-input`}>
        SSH config host<span aria-hidden="true">*</span>
      </label>
      <div className={styles.comboWrap}>
        <input
          id={`${id}-input`}
          type="text"
          role="combobox"
          aria-autocomplete="list"
          aria-expanded={open && matches.length > 0}
          aria-controls={listId}
          aria-activedescendant={open && matches[active] ? `${id}-opt-${active}` : undefined}
          className={formStyles.input}
          value={text}
          disabled={disabled}
          placeholder="dev-box"
          autoComplete="off"
          data-testid="add-remote-alias"
          onChange={(e) => {
            setText(e.target.value);
            setOpen(true);
            setActive(0);
            if (value) onChange("");
          }}
          onFocus={() => setOpen(true)}
          onBlur={() => setOpen(false)}
          onKeyDown={onKeyDown}
        />
        {open && matches.length > 0 && (
          <ul id={listId} role="listbox" className={styles.listbox} aria-label="SSH config hosts">
            {matches.map((alias, i) => (
              <li
                key={alias}
                id={`${id}-opt-${i}`}
                role="option"
                aria-selected={i === active}
                className={`${styles.option} ${i === active ? styles.optionActive : ""}`}
                // mousedown, not click: the input's blur would close the list before a click lands.
                onMouseDown={(e) => {
                  e.preventDefault();
                  select(alias);
                }}
              >
                {alias}
              </li>
            ))}
          </ul>
        )}
      </div>
      <p className={formStyles.hint}>Pick a Host entry from your ssh config. Typing a name that is not in the list does nothing.</p>
      {loadError && (
        <p className={styles.warning} role="status">
          Could not read the ssh config: {loadError}
        </p>
      )}
      {list?.blockedReason && (
        <p className={styles.warning} role="status" data-testid="alias-blocked">
          {list.blockedReason}
        </p>
      )}
      {resolved?.errorMessage && (
        <p className={styles.warning} role="status" data-testid="alias-resolve-error">
          {resolved.errorMessage}
        </p>
      )}
      {info && (
        <dl className={styles.resolved} aria-label="Resolved connection" data-testid="alias-resolved">
          <dt className={styles.resolvedTerm}>Host</dt>
          <dd>{info.host}</dd>
          <dt className={styles.resolvedTerm}>Port</dt>
          <dd>{info.port}</dd>
          <dt className={styles.resolvedTerm}>User</dt>
          <dd>{info.user}</dd>
          <dt className={styles.resolvedTerm}>Identity</dt>
          <dd>{info.identityFiles.join(", ") || "SSH agent"}</dd>
          {info.proxyVia && (
            <>
              <dt className={styles.resolvedTerm}>Reached via</dt>
              <dd>{info.proxyVia}</dd>
            </>
          )}
        </dl>
      )}
      {info?.unsupported.map((u) => (
        <p key={u} className={styles.warning} role="status" data-testid="alias-unsupported">
          {u} is set in your ssh config but is not honored.
        </p>
      ))}
    </div>
  );
}
