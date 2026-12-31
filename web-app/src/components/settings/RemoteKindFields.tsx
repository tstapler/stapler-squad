"use client";

import { ArgvEditor } from "./ArgvEditor";
import { SshAliasFields, type SshAliasApi } from "./SshAliasFields";
import { CommandPreview } from "./CommandPreview";
import { TrustNote } from "./TrustNote";
import { envNamesError, previewArgv, targetError } from "./remoteCommandValidation";
import { commandKindDisabledReason, type CommandRemoteGate } from "@/lib/hooks/useCommandRemoteGate";
import * as formStyles from "./AddRemoteForm.css";
import * as styles from "./RemoteKindFields.css";

/** The remote kinds this form can create. `ssh` is the default direct connection. */
export type FormRemoteKind = "ssh" | "stdio" | "sshconfig";

export interface DirectFieldsState {
  host: string;
  user: string;
  port: string;
}

export interface CommandFieldsState {
  argv: string[];
  target: string;
  envNames: string;
}

export const EMPTY_COMMAND_FIELDS: CommandFieldsState = { argv: [""], target: "", envNames: "" };

export interface RemoteKindRadiosProps {
  kind: FormRemoteKind;
  onChange: (kind: FormRemoteKind) => void;
  gate: CommandRemoteGate;
  disabled?: boolean;
}

/** Kind radios; rendered only when `ssh_command_remotes` is on. The stdio radio carries its own disabled reason. */
export function RemoteKindRadios({ kind, onChange, gate, disabled }: RemoteKindRadiosProps) {
  if (!gate.flagOn && !gate.aliasFlagOn) return null;
  const reason = commandKindDisabledReason(gate);
  return (
    <fieldset className={styles.fieldset} data-testid="add-remote-kind">
      <legend className={styles.legend}>How to connect</legend>
      <label className={styles.radioRow}>
        <input
          type="radio"
          name="add-remote-kind"
          checked={kind === "ssh"}
          onChange={() => onChange("ssh")}
          disabled={disabled}
          data-testid="add-remote-kind-ssh"
        />
        Direct SSH
      </label>
      {gate.flagOn && (
        <label className={styles.radioRow}>
          <input
            type="radio"
            name="add-remote-kind"
            checked={kind === "stdio"}
            onChange={() => onChange("stdio")}
            disabled={disabled || reason !== null}
            aria-describedby={reason ? "add-remote-kind-stdio-reason" : undefined}
            data-testid="add-remote-kind-stdio"
          />
          SSH via command
        </label>
      )}
      {gate.aliasFlagOn && (
        <label className={styles.radioRow}>
          <input
            type="radio"
            name="add-remote-kind"
            checked={kind === "sshconfig"}
            onChange={() => onChange("sshconfig")}
            disabled={disabled || reason !== null}
            aria-describedby={reason ? "add-remote-kind-stdio-reason" : undefined}
            data-testid="add-remote-kind-sshconfig"
          />
          SSH config alias
        </label>
      )}
      {reason && (
        <p id="add-remote-kind-stdio-reason" className={styles.reason} data-testid="add-remote-kind-stdio-reason">
          {reason}
        </p>
      )}
    </fieldset>
  );
}

export interface RemoteKindFieldsProps {
  kind: FormRemoteKind;
  /** The remote's name, used to expand `{name}` in the preview. */
  name: string;
  direct: DirectFieldsState;
  onDirectChange: (patch: Partial<DirectFieldsState>) => void;
  command: CommandFieldsState;
  onCommandChange: (patch: Partial<CommandFieldsState>) => void;
  locked: boolean;
  /** Required for kind "sshconfig": the alias RPCs and the selected alias. */
  aliasApi?: SshAliasApi;
  alias?: string;
  onAliasChange?: (alias: string) => void;
}

/** The fields that differ per kind: host/user/port for direct SSH, the argv editor and workspace for `stdio`. */
export function RemoteKindFields({
  kind,
  name,
  direct,
  onDirectChange,
  command,
  onCommandChange,
  locked,
  aliasApi,
  alias = "",
  onAliasChange,
}: RemoteKindFieldsProps) {
  if (kind === "sshconfig" && aliasApi && onAliasChange) {
    return (
      <>
        <SshAliasFields api={aliasApi} value={alias} onChange={onAliasChange} disabled={locked} />
      </>
    );
  }
  if (kind === "stdio") {
    const targetMsg = command.target === "" ? null : targetError(command.target);
    const envMsg = envNamesError(command.envNames);
    return (
      <>
        <ArgvEditor value={command.argv} onChange={(argv) => onCommandChange({ argv })} disabled={locked} />
        <CommandPreview argv={previewArgv(command.argv.filter((a) => a !== ""), name, command.target)} />

        <div className={formStyles.fieldGroup}>
          <label className={formStyles.label} htmlFor="add-remote-target">
            Workspace<span aria-hidden="true">*</span>
          </label>
          <input
            id="add-remote-target"
            type="text"
            className={formStyles.input}
            value={command.target}
            onChange={(e) => onCommandChange({ target: e.target.value })}
            disabled={locked}
            required
            aria-required="true"
            aria-invalid={targetMsg ? "true" : undefined}
            aria-describedby={targetMsg ? "add-remote-target-error" : undefined}
            placeholder="my-workspace"
            data-testid="add-remote-target"
          />
          {targetMsg && (
            <p id="add-remote-target-error" className={styles.fieldError} role="status" data-testid="add-remote-target-error">
              {targetMsg}
            </p>
          )}
        </div>

        <div className={formStyles.fieldGroup}>
          <label className={formStyles.label} htmlFor="add-remote-env">
            Environment variables to pass through
          </label>
          <input
            id="add-remote-env"
            type="text"
            className={formStyles.input}
            value={command.envNames}
            onChange={(e) => onCommandChange({ envNames: e.target.value })}
            disabled={locked}
            aria-invalid={envMsg ? "true" : undefined}
            aria-describedby={envMsg ? "add-remote-env-error" : undefined}
            placeholder="HTTPS_PROXY, WRAPPER_PROFILE"
            data-testid="add-remote-env"
          />
          <p className={formStyles.hint}>Names only, separated by commas. Values are read from this machine when the command runs.</p>
          {envMsg && (
            <p id="add-remote-env-error" className={styles.fieldError} role="status" data-testid="add-remote-env-error">
              {envMsg}
            </p>
          )}
        </div>

        <TrustNote />
      </>
    );
  }

  return (
    <>
      <div className={formStyles.fieldGroup}>
        <label className={formStyles.label} htmlFor="add-remote-host">
          Host<span aria-hidden="true">*</span>
        </label>
        <input
          id="add-remote-host"
          type="text"
          className={formStyles.input}
          value={direct.host}
          onChange={(e) => onDirectChange({ host: e.target.value })}
          disabled={locked}
          required
          aria-required="true"
          placeholder="prod.example.com"
          data-testid="add-remote-host"
        />
      </div>

      <div className={formStyles.fieldGroup}>
        <label className={formStyles.label} htmlFor="add-remote-user">
          User<span aria-hidden="true">*</span>
        </label>
        <input
          id="add-remote-user"
          type="text"
          className={formStyles.input}
          value={direct.user}
          onChange={(e) => onDirectChange({ user: e.target.value })}
          disabled={locked}
          required
          aria-required="true"
          placeholder="tyler"
          data-testid="add-remote-user"
        />
      </div>

      <div className={formStyles.fieldGroup}>
        <label className={formStyles.label} htmlFor="add-remote-port">
          Port
        </label>
        <input
          id="add-remote-port"
          type="number"
          inputMode="numeric"
          className={formStyles.input}
          value={direct.port}
          onChange={(e) => onDirectChange({ port: e.target.value })}
          disabled={locked}
          placeholder="22"
          data-testid="add-remote-port"
        />
      </div>
    </>
  );
}
