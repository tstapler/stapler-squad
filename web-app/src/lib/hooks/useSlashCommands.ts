import { useState, useEffect } from "react";
import { createClient } from "@connectrpc/connect";
import { SessionService } from "@/gen/session/v1/session_pb";
import type { SlashCommandInfo } from "@/gen/session/v1/session_pb";
import { getConnectTransport } from "@/lib/api/transport";
import { useDebounce } from "./useDebounce";

export type { SlashCommandInfo };

interface UseSlashCommandsResult {
  commands: SlashCommandInfo[];
  isLoading: boolean;
}

const NO_COMMANDS: SlashCommandInfo[] = [];

/** Quiet time before a typed directory is scanned. */
export const SLASH_COMMANDS_DEBOUNCE_MS = 300;
/** How long a directory's listing is reused, so new skills still show up. */
export const SLASH_COMMANDS_TTL_MS = 30_000;
const MAX_CACHED_DIRECTORIES = 10;

interface Listing {
  directory: string;
  commands: SlashCommandInfo[];
  fetchedAt: number;
}

const cache = new Map<string, Listing>();

function freshListing(directory: string): Listing | undefined {
  const listing = cache.get(directory);
  return listing && Date.now() - listing.fetchedAt < SLASH_COMMANDS_TTL_MS ? listing : undefined;
}

function remember(listing: Listing) {
  cache.delete(listing.directory);
  cache.set(listing.directory, listing);
  if (cache.size > MAX_CACHED_DIRECTORIES) {
    cache.delete(cache.keys().next().value as string);
  }
}

/** Test seam: forgets cached listings. */
export function clearSlashCommandsCache() {
  cache.clear();
}

/**
 * Fetches available slash commands for a given target directory: skills, commands,
 * plugin entries and built-ins. Directory changes are debounced, listings are cached
 * briefly, and a reply for a directory that is no longer current is dropped.
 */
export function useSlashCommands(targetDirectory: string): UseSlashCommandsResult {
  const directory = useDebounce(targetDirectory, SLASH_COMMANDS_DEBOUNCE_MS);
  const [listing, setListing] = useState<Listing | null>(null);
  const [isLoading, setIsLoading] = useState(false);

  useEffect(() => {
    const cached = freshListing(directory);
    if (cached) {
      setListing(cached);
      setIsLoading(false);
      return;
    }

    const abort = new AbortController();
    setIsLoading(true);

    const client = createClient(SessionService, getConnectTransport());
    client
      .listSlashCommands({ targetDirectory: directory }, { signal: abort.signal })
      .then((resp) => {
        if (abort.signal.aborted) return;
        const next = { directory, commands: resp.commands, fetchedAt: Date.now() };
        remember(next);
        setListing(next);
      })
      .catch(() => {
        /* ignore abort errors */
      })
      .finally(() => {
        if (!abort.signal.aborted) {
          setIsLoading(false);
        }
      });

    return () => {
      abort.abort();
    };
  }, [directory]);

  // Another directory's project commands must not be offered.
  return { commands: listing?.directory === directory ? listing.commands : NO_COMMANDS, isLoading };
}
