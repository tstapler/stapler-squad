# Enrol a dev workspace as a move target

Enrolment installs stapler-squad on a workspace reached only through
`work ssh <ws> -- <cmd>`, pairs it with this host, and turns session moves on at
both ends. It never opens a network port to the workspace: pairing and later move
traffic ride a tunnel (`peer-bridge`) over the same `work ssh` command, with TLS
end to end and the pinned leaf key checked as usual.

Status: the command is covered by a fake-transport test and the tunnel by
in-process tests. It ran against a real dev workspace in the 2026-12 live runs,
which moved a session to it and back. `--instance` ran live against a workspace that
already runs its own stapler-squad: the workspace's default config was untouched and the
new instance had its own state directory, tmux socket and web port. `--start-env` has
only fake-transport tests.

## Run it

Build a stapler-squad binary for the workspace's OS and architecture, then:

```bash
stapler-squad workspace enroll <workspace> --binary ./stapler-squad-linux-amd64
```

Use `stapler-squad` for `workspace enroll`. Moving a session afterwards uses the
separate `ssq` binary (`ssq session-move ...`; see
[move-a-session-between-instances.md](move-a-session-between-instances.md)).

The workspace's peer listener defaults to port 8444. If the workspace already runs
stapler-squad there, pass `--peer-port <free port>` so enrolment starts a second
instance instead of pairing with the live one; enrolment also probes the port and
stops with an error when something already listens on it (use `--skip-start` only
when that listener is the instance you mean to enrol).

To enrol next to a stapler-squad that already runs on the workspace, give the new
one its own identity with `--instance <name>`: every remote command then runs under
`STAPLER_SQUAD_INSTANCE=<name>`, `STAPLER_SQUAD_TMUX_SOCKET=ssq-<name>` and a
`PORT` derived from the name (`61000 + CRC32(name) mod 4525`, the repo's manual dev
port block), so the new instance shares no state directory, tmux server or web port
with the workspace's own. Add extra environment to the start command only with
`--start-env KEY=VALUE` (repeatable). The start command appends to
`~/stapler-squad.log` rather than truncating it.

`peer` commands also take `--via "<command>"`; a leading `~/` in the program is
expanded locally, and a relative program path (`./tunnel`) is refused.

Steps, in order (each prints an `[enroll]` line):

1. Streams the binary to `~/.local/bin/stapler-squad` over stdin.
2. Runs `peer enable-moves` on the workspace.
3. Probes the peer port on the workspace and refuses if a listener holds it, then
   starts stapler-squad there (`--start-cmd` overrides the shell command; the
   default is `nohup ~/.local/bin/stapler-squad --remote-access --remote-port <peer-port> --tmux-keep-server`;
   `--skip-start` skips both the probe and the start).
4. Runs `peer pair-offer` on the workspace and reads the one-time code from its
   output. The code never appears in any command line.
5. Pairs through the tunnel (`peer pair 127.0.0.1:<peer-port> --via "work ssh <ws> -- ~/.local/bin/stapler-squad peer-bridge 127.0.0.1:<peer-port>"`),
   which approves both directions and records the tunnel as that host's route
   (`peer_routes.json` in the config directory).
6. Enables session moves on this host. Restart stapler-squad here to apply.

Pairing with a code replaces the typed-fingerprint approval; `peer approve`
stays interactive on purpose and is not automated.

## Pieces you can use alone

- `peer pair <addr> --via "<command>"` and `peer add <addr> --via "<command>"`.
- `stapler-squad peer-bridge [host:port]` (hidden): splices stdin/stdout onto a
  local TCP port; the workspace half of the tunnel. It exits when stdin closes or
  its parent process (the `work ssh` session) goes away.
- `peer enable-moves [--disable]`.

## Known gaps

- The workspace must advertise an address the registry accepts (loopback is
  rejected). Whether a workspace's advertised address and the route lookup line up
  is untested; check `peer list` after enrolling.
- The default start command assumes the service is not managed by systemd there.
