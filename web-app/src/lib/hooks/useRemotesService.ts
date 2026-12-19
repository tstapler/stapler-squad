"use client";

import { useMemo } from "react";
import { createClient } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import {
  RemoteService,
  RemoteConfigProtoSchema,
  DraftRemoteTargetSchema,
  TestRemoteConnectionRequestSchema,
  TrustRemoteHostKeyRequestSchema,
  GenerateRemoteIdentityRequestSchema,
  ListRemotesRequestSchema,
  CreateRemoteRequestSchema,
  DeleteRemoteRequestSchema,
  UpdateRemoteRequestSchema,
  ListSSHAliasesRequestSchema,
  ResolveSSHAliasRequestSchema,
  type SSHAliasInfo,
  type ProbeReportProto,
  type RemoteConfigProto,
} from "@/gen/session/v1/remote_pb";
import { getConnectTransport } from "@/lib/api/transport";

/** A remote host, as listed/created via the Settings -> Remotes UI. */
export type RemoteConfigInfo = RemoteConfigProto;

/**
 * Inline connection coordinates for a remote that has NOT yet been saved to
 * config.json -- the Add Remote form's shape before "Test connection" /
 * "Trust and connect" have confirmed it's reachable (ssh-remote-workspaces
 * Phase 6, Epic 6.1). Mirrors the backend's DraftRemoteTarget message.
 */
export interface DraftRemoteTarget {
  name: string;
  host: string;
  user: string;
  /** 0 = default (22). */
  port: number;
}

export interface TestConnectionResult {
  success: boolean;
  hostKeyUnknown: boolean;
  fingerprint: string;
  errorMessage: string;
  /** Structured per-step result; present for a saved command-bearing remote. */
  report?: ProbeReportProto;
}

export interface TrustHostKeyResult {
  success: boolean;
  errorMessage: string;
}

export interface GeneratedIdentityInfo {
  publicKeyText: string;
  authorizedKeysLine: string;
}

export interface CreateRemoteInput {
  name: string;
  host: string;
  user: string;
  /** 0 = default (22). */
  port: number;
  basePath: string;
  /** "ssh" or empty is a direct remote; "stdio" runs `command` and speaks SSH over its stdin/stdout. */
  kind?: string;
  command?: string[];
  target?: string;
  /** The ssh_config Host alias for kind "sshconfig". */
  alias?: string;
  envPassthrough?: string[];
  /** UX contract only: must be true for command-bearing kinds; never treated as authorization. */
  acknowledgeTrust?: boolean;
}

/** The ssh_config Host names the server offers, or why none can be offered. */
export interface SshAliasList {
  aliases: string[];
  /** Set when the config uses a directive (such as Match exec) that makes it unusable. */
  blockedReason: string;
}

/** The server's reading of one alias (`ssh -G`), limited to the supported fields. */
export type ResolvedSshAlias = SSHAliasInfo;

/** The result of resolving an alias: the info, or the reason it could not be resolved. */
export interface ResolveSshAliasResult {
  info?: ResolvedSshAlias;
  errorMessage: string;
}

/** Per-call options for an RPC that can be cancelled. */
export interface CallOptions {
  signal?: AbortSignal;
}

/** Command-bearing fields, spread into a request only for kinds that carry them. */
function commandFields(input: CreateRemoteInput) {
  if (!input.kind || input.kind === "ssh") return {};
  return {
    kind: input.kind,
    command: input.command ?? [],
    target: input.target ?? "",
    alias: input.alias ?? "",
    envPassthrough: input.envPassthrough ?? [],
    acknowledgeTrust: input.acknowledgeTrust ?? false,
  };
}

/**
 * React hook wrapping the ConnectRPC RemoteService client: the Settings ->
 * Remotes list (ListRemotes/DeleteRemote) and the Add Remote form's
 * generate-identity -> test-connection -> trust -> create-remote flow
 * (ssh-remote-workspaces Phase 6, Epic 6.1). A fresh client is constructed
 * per hook instance from the shared transport singleton (getConnectTransport),
 * mirroring useGitHubEnterpriseHosts/useApprovalRules's pattern.
 */
export function useRemotesService() {
  const client = useMemo(
    () => createClient(RemoteService, getConnectTransport()),
    [],
  );

  // The whole returned API is wrapped in useMemo (keyed on the already-stable `client`) so its
  // methods keep a stable identity across re-renders. Without this, every call to
  // useRemotesService() returned brand-new function objects, which is a footgun for any
  // caller putting one of them in a useEffect/useCallback dependency array (exactly what
  // RemotesPage.tsx's `refresh` does, depending on `listRemotes`) -- a fresh function identity
  // every render makes that effect re-fire every render, which re-triggers the state update
  // that caused the render, which changes identity again: an infinite ListRemotes fetch loop.
  // Found while writing remote-workspaces.spec.ts (ssh-remote-workspaces Phase 6 Epic 6.3):
  // the live page was issuing thousands of ListRemotes calls per second and the remotes list
  // was re-rendering continuously, which is also why row buttons kept "detaching" mid-click in
  // that spec before this fix.
  return useMemo(() => {
    const listRemotes = async (): Promise<RemoteConfigInfo[]> => {
      const resp = await client.listRemotes(
        create(ListRemotesRequestSchema, {}),
      );
      return resp.remotes;
    };

    const createRemote = async (
      input: CreateRemoteInput,
    ): Promise<RemoteConfigInfo> => {
      const resp = await client.createRemote(
        create(CreateRemoteRequestSchema, {
          name: input.name,
          host: input.host,
          user: input.user,
          port: input.port,
          basePath: input.basePath,
          ...commandFields(input),
        }),
      );
      if (!resp.remote) {
        // Defensive: the backend always populates this on success (a failure
        // surfaces as a thrown ConnectError instead) -- this only guards
        // against a future contract drift silently producing a null remote.
        throw new Error("CreateRemote succeeded but returned no remote");
      }
      return resp.remote;
    };

    const updateRemote = async (
      input: CreateRemoteInput,
    ): Promise<RemoteConfigInfo> => {
      const resp = await client.updateRemote(
        create(UpdateRemoteRequestSchema, {
          name: input.name,
          host: input.host,
          user: input.user,
          port: input.port,
          basePath: input.basePath,
          ...commandFields(input),
        }),
      );
      if (!resp.remote) {
        throw new Error("UpdateRemote succeeded but returned no remote");
      }
      return resp.remote;
    };

    const listSshAliases = async (): Promise<SshAliasList> => {
      const resp = await client.listSSHAliases(create(ListSSHAliasesRequestSchema, {}));
      return { aliases: [...resp.aliases], blockedReason: resp.blockedReason };
    };

    const resolveSshAlias = async (hostEntry: string, opts: CallOptions = {}): Promise<ResolveSshAliasResult> => {
      const resp = await client.resolveSSHAlias(
        create(ResolveSSHAliasRequestSchema, { hostEntry }),
        { signal: opts.signal },
      );
      return { info: resp.info, errorMessage: resp.errorMessage };
    };

    const deleteRemote = async (name: string): Promise<void> => {
      await client.deleteRemote(create(DeleteRemoteRequestSchema, { name }));
    };

    const generateRemoteIdentity = async (
      name: string,
    ): Promise<GeneratedIdentityInfo> => {
      const resp = await client.generateRemoteIdentity(
        create(GenerateRemoteIdentityRequestSchema, { name }),
      );
      return {
        publicKeyText: resp.publicKeyText,
        authorizedKeysLine: resp.authorizedKeysLine,
      };
    };

    const toDraftProto = (draft: DraftRemoteTarget) =>
      create(DraftRemoteTargetSchema, {
        name: draft.name,
        host: draft.host,
        user: draft.user,
        port: draft.port,
      });

    const testRemoteConnectionDraft = async (
      draft: DraftRemoteTarget,
    ): Promise<TestConnectionResult> => {
      const resp = await client.testRemoteConnection(
        create(TestRemoteConnectionRequestSchema, {
          draft: toDraftProto(draft),
        }),
      );
      return {
        success: resp.success,
        hostKeyUnknown: resp.hostKeyUnknown,
        fingerprint: resp.fingerprint,
        errorMessage: resp.errorMessage,
      };
    };

    const testRemoteConnectionSaved = async (
      remoteName: string,
      options?: CallOptions,
    ): Promise<TestConnectionResult> => {
      const resp = await client.testRemoteConnection(
        create(TestRemoteConnectionRequestSchema, { remoteName }),
        options?.signal ? { signal: options.signal } : undefined,
      );
      return {
        success: resp.success,
        hostKeyUnknown: resp.hostKeyUnknown,
        fingerprint: resp.fingerprint,
        errorMessage: resp.errorMessage,
        report: resp.report,
      };
    };

    const trustRemoteHostKeyDraft = async (
      draft: DraftRemoteTarget,
      fingerprint: string,
    ): Promise<TrustHostKeyResult> => {
      const resp = await client.trustRemoteHostKey(
        create(TrustRemoteHostKeyRequestSchema, {
          draft: toDraftProto(draft),
          fingerprint,
        }),
      );
      return { success: resp.success, errorMessage: resp.errorMessage };
    };

    const trustRemoteHostKeySaved = async (
      remoteName: string,
      fingerprint: string,
    ): Promise<TrustHostKeyResult> => {
      const resp = await client.trustRemoteHostKey(
        create(TrustRemoteHostKeyRequestSchema, { remoteName, fingerprint }),
      );
      return { success: resp.success, errorMessage: resp.errorMessage };
    };

    return {
      listRemotes,
      createRemote,
      updateRemote,
      deleteRemote,
      listSshAliases,
      resolveSshAlias,
      generateRemoteIdentity,
      testRemoteConnectionDraft,
      testRemoteConnectionSaved,
      trustRemoteHostKeyDraft,
      trustRemoteHostKeySaved,
    };
  }, [client]);
}

// Re-exported so consumers (e.g. AddRemoteForm) don't need to import
// straight from the generated proto module for the plain message type.
export type { RemoteConfigProto };
export { RemoteConfigProtoSchema };
