# ADR-007: A fresh workspace is enrolled by `pair-offer` / `peer pair` over a typed peer address; the tunnel through a command wrapper is a `peer-bridge` subcommand unless spike SP-4 shows `direct-tcpip` works and is preferable

**Status**: Proposed (tunnel mechanism gated by spike SP-4, Story 0.4, which waits for Gate M and a running workspace)
**Date**: 2026-12-10
**Related**: ADR-001 (pairing and approval), ADR-002 (pin), `project_plans/remote-command-transport/decisions/ADR-001`, `-006` (`StartProcessConn`, `Transport`), `research/architecture.md` section 1, `research/build-vs-buy.md` 5, requirements Open Question 6, Assumption A-9.

## Context

- There is no seed mechanism today: `HostRegistry.Advertise` has three non-test callers; `BroadcastOnce` only iterates the registry, so an empty registry sends nothing (`research/architecture.md` 0.1). One successful `SendAdvertisement(ctx, addr, record)` already pairs both registries (the reply registers the receiver); what is missing is a trigger.
- Peer dials refuse loopback by design (`isPlausiblePeerAddress` at `host_registry.go:272-290`, `guardPeerDial` at `session_federation_dial.go:20-43`), so a port forward to `127.0.0.1:<port>` is not a workaround.
- A workspace behind a `work ssh`-style wrapper may not expose its `--remote-port`. remote-command-transport Path A (accepted) gives `cmdtransport.StartProcessConn(ctx, argv, opts)` yielding a `net.Conn`, and kind `stdio` carries SSH over it. Two ways to reach `127.0.0.1:<port>` on the workspace: (a) SSH `direct-tcpip` over the stdio SSH client (needs workspace sshd to allow TCP forwarding: UNKNOWN); (b) a tiny `stapler-squad peer-bridge` subcommand on the workspace that copies stdin/stdout to `127.0.0.1:<remote-port>`, run through `StartProcessConn`, with TLS layered end to end.
- Provisioning cloud workspaces is out of scope; we enrol one that already exists and can run a binary (A-5: never copy Claude credentials or git keys).

## Decision

1. **Seed = pair, not a seed list.** Add `stapler-squad peer pair-offer` (on the workspace) and `stapler-squad peer pair <addr | --via <remote-name>>` (the 130-bit code is read at a prompt or `--code-stdin`, never argv) and `peer add <addr | --via>` (on the owner's machine). Each calls the existing `SendAdvertisement` once. Seeding confers no trust; trust comes from the pairing proof or from `peer approve` (ADR-001). No new gossip protocol.
2. **Typed peer addresses.** `PeerAddress{Kind: direct|tunnel, ...}` is held as a local-only annotation beside the registry entry; tunnel addresses are never gossiped and are exempt from the loopback guard because they never resolve to an IP. Move traffic uses only addresses advertised by the target itself (ADR-002 item 7).
3. **Tunnel default: `peer-bridge`.** Wrapper-agnostic, works for kind `command` as well as `stdio`, needs no sshd forwarding. Cost: one process per peer connection; the bridge exits on stdin EOF so a killed local side leaves no orphan. The registry's `Transport` gains an optional `PeerConnDialer` capability (a consumer-side port in `peerhttp`); the TLS pin (ADR-002) verifies the workspace's cert end to end because the bridge copies raw bytes. If SP-4 shows `direct-tcpip` is allowed and the owner prefers it, implement that adapter instead or in addition; both sit behind the same port.
4. **Bootstrap script.** `scripts/bootstrap-workspace-peer.sh` (idempotent, `shellcheck`-clean via `make ready`): downloads a pinned release binary and verifies its sha256 against the published checksum (this proves download integrity only, not provenance, and the script says so; when the release publishes a detached signature it is verified against a public key pinned in the script), installs to `~/.local/bin/stapler-squad`, **writes `session_move` and `peer_write_channel` into the workspace's `config.json` (merge, atomic, config file only) and restarts so they are read**, starts it with `--enable-federation --remote-port <port>` (systemd user unit if available, else a background process), checks clock synchronisation, runs `peer pair-offer`, and prints the code and fingerprint. It detects and reports, never copies: `claude --version`, authenticated state, and `git ls-remote` of the repo. No company hostnames or workspace names in the script; placeholders only. Run through the owner's existing transport (`<wrapper> ssh <workspace> -- bash -s`).
5. **Success metric 5 wording (RA-6).** One command on the workspace (the bootstrap script, which also enables the two flags there) and one command on the owner's machine (`peer pair`), after a one-time `stapler-squad peer enable-moves` on the owner's instance (a local config edit; the flags are config-only and default off, so without it every move endpoint answers `404`). The browser shows the same instructions on the Peers page but cannot approve.
6. **Sequencing.** The tunnel dialer and `peer add --via` edit `server/services/remoteregistry/transport.go` and depend on `StartProcessConn`; they start only after the `remote-command-transport` merge (Gate M). The direct-address path and the pairing protocol do not and ship earlier (Phase A).

## Alternatives considered

| Alternative | Why rejected |
|---|---|
| Seed list in config or a flag | Static, per-host, stale; trust and reachability remain manual |
| Operator port forward to loopback, `peer add 127.0.0.1:<fwd>` | Refused by design (loopback guards) |
| SSH `direct-tcpip` as the only tunnel | Depends on workspace sshd policy (UNKNOWN); kept as optional adapter |
| Tailscale/Headscale as the network layer | External dependency; allowed as an owner choice beneath the signed channel (build-vs-buy 1d) |
| Ansible/pyinfra or cloud-init for provisioning | Heavy prerequisites on a throwaway workspace, wrong scope (build-vs-buy 5) |
| Copy credentials to the workspace | Violates A-5 and the out-of-scope list |

## Consequences

- Positive: a workspace with no reachable port still becomes a peer; one pairing proof both approves and pins; the tunnel layer is replaceable behind one port.
- Negative: a new subcommand on the workspace binary and a per-connection process; dependency on the other branch's `Transport` seam.
- Unknowns left to SP-4: sshd forwarding, throughput of 8 MiB through the wrapper, orphan behaviour; the plan proceeds on `peer-bridge` until SP-4 reports.
- Documentation: `docs/how-to/onboard-a-workspace-as-a-peer.md` covers the two commands, the fingerprint comparison, revocation and rebuild (a rebuilt workspace has a new host id and needs a new pairing).
