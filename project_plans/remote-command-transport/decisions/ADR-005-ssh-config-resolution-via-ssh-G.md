# ADR-005: Resolve ssh_config with `ssh -G`; delegate proxying to `ssh -W`; pin the final hop; treat the alias as hostile input

**Status**: Proposed.
**Date**: 2026-12-08 (injection controls added in the Phase 3 repair pass)

## Context

OpenSSH config semantics (first value wins, `Match`, `Include`, tokens, `ProxyJump` chains) are where a partial parser silently resolves the wrong host or key (`research/build-vs-buy.md` section b). `kevinburke/ssh_config v1.2.0` (already in `go.mod`) does not support `Match` and does no token expansion. `ssh -G <alias>` prints the effective config (OpenSSH 10.5p1 on the owner's machine, VERIFIED). An alias is request-supplied text that reaches `ssh -G` and `ssh -W` (which runs ProxyCommand by design), so an alias such as `-oProxyCommand=x` or a request-controlled `-F` file would turn the resolver into command execution.

## Decision

1. New leaf `session/sshconfig`: runs `ssh -G -- <alias>` with a timeout and the cleaned environment, parses `key value` lines, caches per alias keyed on config mtime. Resolution happens only for an alias the operator selected in a saved remote or in the explicit Resolve RPC, never speculatively on typed hostnames or peer input (`Match exec` runs commands).
2. **Injection controls (all required, each tested).**
   - `SSHConfigAlias` newtype in `session/domain/remotespec`: charset `^[A-Za-z0-9][A-Za-z0-9._@-]{0,127}$`, so no leading `-`, no whitespace, no `=`.
   - The alias is always the last argument after `--`: `ssh -G -- <alias>` and `ssh -W <host>:<port> -- <alias>`.
   - Server-side membership: before any spawn, the alias must match a `Host` pattern parsed (Host lines only, `Include` followed, negations honored, no `Match` evaluation) from the operator's ssh config; an alias with no matching `Host` entry is rejected (otherwise `ssh` would treat it as a literal hostname).
   - No request-controlled `-F`, and no per-remote config path. The path is a single global setting: a top-level `config.json` key `ssh_config_path` or the environment variable `STAPLER_SQUAD_SSH_CONFIG`; the default is no `-F` (the user's `~/.ssh/config`). It is not a field of `RemoteConfig` or of any proto message.
   - Alias kinds go through the ADR-002 item 6 fence (authenticated caller, config-file flag `ssh_config_remotes`), including the `ResolveSSHAlias` RPC, because `ssh -G` can run `Match exec`.
   - The provenance reflection test (Task 1.2.2a) covers `alias` and `ssh_config_path` (the latter must appear on no proto message at all); Story 6.1.4 tests an alias `-oProxyCommand=x` is rejected by the newtype and a `Host`-less alias is rejected by membership, and asserts the exact spawned argv.
   - `Match exec` and `CanonicalizeHostname` are **blocked**, not warned: a pre-scan of the config files (Include followed, no evaluation) that finds a `Match` line with an `exec` clause refuses before any `ssh -G` spawn, because `ssh -G` would run that command; an effective `canonicalizehostname yes|always` in the `ssh -G` output is refused (the resolved host may differ from the one the key is pinned for). Both give a blocking error naming the directive (UX Surface 7). Other `Match` forms (host, user, originalhost) are evaluated by `ssh -G` and allowed.
3. Supported keys: `hostname, port, user, identityfile, identitiesonly, proxyjump, proxycommand, hostkeyalias, userknownhostsfile, serveraliveinterval`. Other connection-changing directives (`certificatefile`, `forwardagent`, `controlmaster`, `stricthostkeychecking no|off|accept-new`) are reported as visible warnings, never silently honored.
4. When `proxyjump` or `proxycommand` is set (the final hop is always dialed this way, so the UI never shows a ProxyCommand argv or a "trust is the command's" note for an alias), the dial is `ssh -W <hostname>:<port> -- <alias>` run as an argv (no shell of ours), its stdio wrapped by `ProcessConn` (same adapter as stage 1 Path A); OpenSSH evaluates its own chain and tokens. Without a proxy, the native client dials TCP directly.
5. **Final-hop pinning**: `HostKeyCallback` runs on the final `ssh.NewClientConn` in `sshtransport`; the known-hosts entry is keyed by `HostKeyAlias` if set else `[hostname]:port`, passed as the `hostname` argument of `ssh.NewClientConn` (the store's callback keys on that argument and ignores `net.Addr`, `known_hosts.go:238-241`), never the jump host. A test covers this. Jump-hop keys are verified by the system `ssh`.
6. `kevinburke/ssh_config` is an optional fallback only when `ssh` is absent, and refuses (with an unsupported report) any config containing `Match` or `%` tokens, including in `Include`d files (tested).

## Alternatives rejected

Bespoke full parser (highest silent-wrong risk); native ProxyJump chaining via x/crypto (viable later, more code); running ProxyCommand strings through `sh -c` ourselves (token and quoting ownership).

## Consequences

Requires `ssh` on PATH for stage 2 (clear error otherwise). Resolution costs one spawn, cached. `work config-ssh` is unsupported in the owner's build, so its generated block is verified only against canned `ssh -G` fixtures (Task 6.1.6a) until a build that supports it is available.
