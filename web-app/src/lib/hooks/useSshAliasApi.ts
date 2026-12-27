"use client";

import { useMemo } from "react";
import { createClient } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import {
  RemoteService,
  ListSSHAliasesRequestSchema,
  ResolveSSHAliasRequestSchema,
  type SSHAliasInfo,
} from "@/gen/session/v1/remote_pb";
import { getConnectTransport } from "@/lib/api/transport";
import type { CallOptions } from "@/lib/hooks/useRemotesService";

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

/**
 * The two ssh_config alias RPCs, for the Add Remote form. They are separate from useRemotesService because the
 * Omnibar pulls that hook into the initial bundle, while only the lazily loaded settings page needs these.
 */
export function useSshAliasApi() {
  return useMemo(() => {
    const client = createClient(RemoteService, getConnectTransport());

    const listSshAliases = async (opts: CallOptions = {}): Promise<SshAliasList> => {
      const resp = await client.listSSHAliases(create(ListSSHAliasesRequestSchema, {}), { signal: opts.signal });
      return { aliases: [...resp.aliases], blockedReason: resp.blockedReason };
    };

    const resolveSshAlias = async (hostEntry: string, opts: CallOptions = {}): Promise<ResolveSshAliasResult> => {
      const resp = await client.resolveSSHAlias(
        create(ResolveSSHAliasRequestSchema, { hostEntry }),
        { signal: opts.signal },
      );
      return { info: resp.info, errorMessage: resp.errorMessage };
    };

    return { listSshAliases, resolveSshAlias };
  }, []);
}
