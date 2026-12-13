# Stack research: command transport and SSH-config resolution

Date: 2026-12-08. Labels: VERIFIED = command run or source opened; INFERRED = reasoning, not tested.

## A. Go side

Versions (go.mod): `go 1.26.6`, `github.com/creack/pty v1.1.24`, `github.com/kevinburke/ssh_config v1.2.0`, `golang.org/x/crypto v0.56.0`, `golang.org/x/sys v0.47.0`.

| Need | Piece | Notes |
|---|---|---|
| Spawn prefix + remote command, argv not shell | `os/exec` | VERIFIED available. Set `Cmd.Cancel` to signal the wrapper and `Cmd.WaitDelay` so a stuck wrapper cannot hold `Wait` forever (Go 1.20+, well under 1.26). `SysProcAttr{Setpgid:true}` on Unix to kill the wrapper's process group; stdlib, no extra dependency. |
| Streaming `Start` (stdin/stdout) | `StdinPipe`/`StdoutPipe` | Same shape as `SSHRunner.Start` (`session/sshtransport/ssh_runner.go:484`), which returns `(io.WriteCloser, io.ReadCloser, wait func() error, error)`. |
| Local PTY to a wrapper | `creack/pty v1.1.24` (already imported by `server/services/sessionstream/stream_terminal.go` and `ssh_runner.go` for `pty.Winsize`) | `pty.StartWithSize(cmd, ws)` gives a local tty; `pty.Setsize` handles resize by SIGWINCH to the wrapper, which (INFERRED) then forwards a window change. Alternative with no local pty: pass the wrapper's tty flag (`-t`, see B) and feed it pipes; then resize cannot propagate, so the local-pty route is the right one for `SSHPtyFactory`'s `Resize`. |
| ssh_config parsing | `kevinburke/ssh_config v1.2.0` | Used today only in `session/repopath/pr_url_repo.go`. Source read (`config.go` in the module cache): `Match` is unsupported ("BUG: the Match directive is currently unsupported"; the decoder panics with "can't handle Match directives", config.go:28, 355, 390). `Include` is supported (depth limit 5, `ErrDepthExceeded`). `ProxyCommand`/`ProxyJump` are not special-cased: `Get(alias, key)` returns any key as a string, so the values are readable but `%h/%p/%r` token expansion and ProxyJump chain walking are the caller's job. No `Match` means stage 2 must either pre-scan for `Match` and report it as unsupported, or accept that parsing a config containing it errors out. |
| ProxyCommand / ProxyJump for the native client | `golang.org/x/crypto/ssh` `ssh.NewClientConn(conn, addr, cfg)` over any `net.Conn` | Wrap the child's stdin/stdout as a `net.Conn` (read from stdout, write to stdin, `Close` kills the child). `HostKeyCallback` is then verified against the target address, so TOFU pins the final hop, not the proxy (matches the stage-2 rabbit hole). ProxyJump = dial hop 1, `client.Dial("tcp", hop2)`, `NewClientConn` over that, repeated. Stdlib `net.Pipe` is not needed. |

## B. `work ssh` measurements (VERIFIED against the owner's dev workspace, `work` v2.36.4)

Setup caveats found while measuring:

1. The `/usr/local/bin/work` shell script re-downloads its binary when the cached copy is older than 5 minutes and blocks on that network call; with no connectivity to the download host it hung for 30s+ even on `--help`. The real binary is `~/.cache/work/work`. A command prefix that points at the shell script inherits that stall; one that points at the cached binary does not (INFERRED: the cache path is per-user and XDG-dependent, so the config should take whatever path the user types).
2. `work config-ssh` prints `coder command not supported in "work"` and does nothing (run with `--dry-run -y --ssh-config-file <empty temp file>`), so `work config-ssh` cannot be used to produce a ProxyCommand block in this build. Its `--help` (read fully) does describe a wildcard Host block (`ssh <workspace>.work`), `--no-wildcard` per-workspace blocks, `--work-binary-path` for the ProxyCommand binary, `-o` options and `--ssh-config-file`. The generated block was therefore NOT observed. Anything stage 2 says about its shape is from the help text only.
3. Midway the workspace began returning `workspace "<workspace>" has no agents` (it appears to have stopped; I did not start it). The SIGTERM test below is therefore inconclusive.

`work ssh --help` (read fully): usage `work ssh [flags] <workspace> [command]`; "does not have full parity with the standard SSH command"; `--` separates remote argv. Relevant flags: `-t/--tty` ("Interactive shell sessions request one by default; command sessions do not unless this flag is set"), `--stdio` (emit SSH protocol over stdin/stdout, for use as a ProxyCommand), `--wait yes|no|auto`, `--disable-autostart`, `-e/--env`, `-A/--forward-agent`, `-R/--remote-forward`, `--hostname-suffix`, `--ssh-host-prefix`, `-l/--log-dir`. There is no `-T`/`--no-tty` flag because none is needed: no tty is the default for commands.

Results (each run with stdin and stdout/stderr redirected separately):

| Question | Result |
|---|---|
| stdin streams for a non-tty command | YES. `printf abc \| work ssh <ws> -- cat` returned exactly `abc` (3 bytes). A 1 MiB random binary file round-tripped through `cat` byte-identical (`cmp` clean). EOF on stdin propagates (`wc -l` terminated and printed the count). |
| exit code propagation | PARTIAL. `exit 0` gives 0; `exit 3` and `exit 7` and `exit 200` all give local exit 1. The real code appears only in a stderr log line (`... exit code 7`). So success/failure is reliable, the numeric code is not, and the real code must be parsed from stderr (fragile) or encoded by the remote command, e.g. `sh -c '...; echo $? >&3'`-style wrapping or `printf` a sentinel on stdout. |
| stdout vs stderr separation, banner noise | Clean on stdout: `true` produced 0 bytes on stdout, `echo OUT; echo ERR >&2` put `OUT\n` on stdout and `ERR` on stderr. No MOTD or banner on stdout. stderr carries extra noise from the wrapper on every run (`Accept SSH listener connection: EOF`, and an error log block on failure), so stderr must never be parsed as the command's stderr verbatim. |
| tty allocation | None by default (`tty` printed `not a tty`, exit 1). With `-t`, `tty` printed a `/dev/pts/N` device and exit 0. |
| no-tty flag | Not needed or present; default is no tty for commands. |
| latency per invocation | 4.9s, 5.7s, 5.9s for `true` (3 runs, `/usr/bin/time -p`); a fourth run took 7.4s including startup. Each command pays a full tunnel setup of roughly 5s. This makes per-command git calls very slow and strengthens the connection-reuse and bounded-concurrency requirements. |
| remote process after local SIGTERM | NOT DETERMINED. First attempt used `pgrep -fc <marker>` which self-matches (count of 2 both before and after), so it is invalid. The second attempt hit the stopped-workspace error before any measurement. Needs a rerun with `ps -eo args \| grep -c '^sleep 3171'`-style counting when the workspace is up. Note for the rerun: the local wrapper exited with rc 1 on SIGTERM. |

## C. Implications for the design (INFERRED from the above)

- `Run` and `Start` over the wrapper are viable (clean stdin/stdout, binary-safe, EOF works).
- `RunStdout` is safe for `git -z` because stdout is clean; stderr must be captured separately and not mixed.
- Exit codes: treat nonzero as failure, and where the numeric code matters (git exit 1 vs 128, probe results) wrap the remote command to report it in-band.
- The roughly 5s per-invocation latency argues for a persistent long-lived session (one `work ssh <ws> -- sh` with a command protocol, or `--stdio` carrying a real SSH session so the pooled `x/crypto/ssh` client is reused) over one process per git call. `--stdio` is the lead to investigate: if it speaks the SSH protocol on stdio, a `net.Conn` over it plugs into the existing pooled client and the `direct-streamlocal` approval channel (ADR-003) with no new mechanism. Not tested here.
- The PTY path should use `creack/pty` with `-t`, not an SSH `RequestPty`.

## Open items for a rerun

Items 1-2 were closed by the Epic 0 owner run (2026-12-10; table in ADR-001):

1. SIGTERM propagation to the remote process: **survives** over stdio (`orphan_stdio`); `orphan_exec` unmeasured. Path A's `Close` relies on SSH channel close and is tested.
2. `--stdio` presents an sshd-compatible stream: **yes** (`SSH-2.0-` banner in 3695 ms, authentication method `none`, `exit 7` round trip, stable host key across back-to-back connections, `direct-streamlocal` supported). `socat` is absent, so approvals use streamlocal, not the bridge.
3. The generated `config-ssh` Host block on a build where the command is supported: still open (stage 2).
