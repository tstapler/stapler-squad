# Enrol a dev workspace as a move target

Enrolment installs stapler-squad on a workspace reached only through
`work ssh <ws> -- <cmd>`, pairs it with this host, and turns session moves on at
both ends. It never opens a network port to the workspace: pairing and later move
traffic ride a tunnel (`peer-bridge`) over the same `work ssh` command, with TLS
end to end and the pinned leaf key checked as usual.

Status: the command is covered by a fake-transport test and the tunnel by
in-process tests. It has not run against a real workspace.

## Run it

Build a stapler-squad binary for the workspace's OS and architecture, then:

```bash
stapler-squad workspace enroll <workspace> --binary ./stapler-squad-linux-amd64
```

Steps, in order (each prints an `[enroll]` line):

1. Streams the binary to `~/.local/bin/stapler-squad` over stdin.
2. Runs `peer enable-moves` on the workspace.
3. Starts stapler-squad there (`--start-cmd` overrides the shell command; the
   default is `nohup ~/.local/bin/stapler-squad --remote-access --remote-port 8444 --tmux-keep-server`;
   `--skip-start` skips this step).
4. Runs `peer pair-offer` on the workspace and reads the one-time code from its
   output. The code never appears in any command line.
5. Pairs through the tunnel (`peer pair 127.0.0.1:8444 --via "work ssh <ws> -- ~/.local/bin/stapler-squad peer-bridge 127.0.0.1:8444"`),
   which approves both directions and records the tunnel as that host's route
   (`peer_routes.json` in the config directory).
6. Enables session moves on this host. Restart stapler-squad here to apply.

Pairing with a code replaces the typed-fingerprint approval; `peer approve`
stays interactive on purpose and is not automated.

## Pieces you can use alone

- `peer pair <addr> --via "<command>"` and `peer add <addr> --via "<command>"`.
- `stapler-squad peer-bridge [host:port]` (hidden): splices stdin/stdout onto a
  local TCP port; the workspace half of the tunnel.
- `peer enable-moves [--disable]`.

## Known gaps

- The workspace must advertise an address the registry accepts (loopback is
  rejected). Whether a workspace's advertised address and the route lookup line up
  is untested; check `peer list` after enrolling.
- The default start command assumes the service is not managed by systemd there.
