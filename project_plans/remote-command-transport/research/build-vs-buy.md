# Build vs Buy: remote-command-transport

Research for `project_plans/remote-command-transport/requirements.md`. Extends `project_plans/ssh-remote-workspaces/research/build-vs-buy.md` (which settled `golang.org/x/crypto/ssh` for the direct client and rejected wholesale platforms such as Coder; not repeated here).

Confidence labels: VERIFIED = checked in this repo or on this machine this session; INFERRED = from prior knowledge of the library, not re-checked online (no web access used). Re-verify license, last-release date and star counts before adopting any INFERRED candidate.

## Already in the dependency graph (VERIFIED, `go.mod`)

| Module | Use today | Relevance |
|---|---|---|
| `golang.org/x/crypto v0.56.0` | direct SSH client | ssh.NewClientConn over any `net.Conn` (basis of (c)) |
| `github.com/kevinburke/ssh_config v1.2.0` | imported by `session/repopath/pr_url_repo.go` | candidate for (b); its README says `Match` is unsupported |
| `github.com/creack/pty v1.1.24` | used in server tests (e.g. `server/services/session_service_test.go`) | candidate for (d) |
| `github.com/kballard/go-shellquote`, `github.com/google/shlex` | indirect/other uses | argv-from-string parsing if a prefix is ever entered as one string |
| a PTY-expect test library | present in `go.mod` (test tooling) | not a candidate for production |

Local `ssh` is OpenSSH 10.5p1 (VERIFIED, `ssh -V`) and `ssh -G localhost` prints the fully resolved config (`host`, `user`, ...) (VERIFIED), so the `ssh -G` route is available on the owner's machine.

## (a) Command transport: exec wrapper as Runner / Start / PTY

Need: argv-prefix + remote command, `Run`, `RunStdout`, streaming `Start`, PTY start, bounded concurrency, cancellation that kills the local wrapper.

The exec primitive is `os/exec` (stdlib). The only real design surface is stdin/stdout/stderr plumbing, process-group kill, and a semaphore.

### 1. OSS library
- **Pros:** `os/exec` is the substrate; wrappers such as `go-cmd/cmd`, `bitfield/script` or `mvdan.cc/sh` add streaming/line helpers (INFERRED).
- **Cons:** none adds anything this seam needs: `Start` already has a streaming contract in `session/sshtransport`/`backend.Runner`, and extra process-wrapper dependencies would add a second abstraction under a seam that must stay unforked (requirements, Constraints).
- **License/maintenance:** stdlib for `os/exec`; wrappers are MIT/Apache (INFERRED), small-maintainer.
- **Verdict: Not recommended** for third-party wrappers; use stdlib `os/exec`.

### 2. SaaS
- **Pros/Cons:** No SaaS fits; the transport is a local process spawn for a single operator. Hosted remote-exec services (Coder, Teleport, Tailscale SSH) are connectivity products the user already has outside the app; embedding them is rejected in the prior build-vs-buy doc.
- **Verdict: Not recommended.**

### 3. LLM-generated bespoke vs battle-tested
- **Pros:** The code is small (~200-400 lines): an `execRunner` implementing the existing interfaces, `exec.CommandContext` with `Cancel`/`WaitDelay`, a channel semaphore, and argv validation. It is the stdlib doing the heavy work, so bespoke here is low-risk. Tests can use a fake wrapper script on `PATH` (the repo already tests with fakes).
- **Cons:** The risks are semantic, not parsing: tty handling, exit-code mapping, orphaned remote processes after a dropped tunnel, stdout pollution. These must be **measured against the real wrapper**, not assumed (requirements, Constraints). Placeholder substitution into argv needs validation (leading `-`, NUL, whitespace policy).
- **Verdict: Recommended**, with a contract-test suite run against a fake wrapper and one owner run against the real one.

### 4. Fork / adapt
- **Pros:** Adapt the existing `SSHRunner` shape: same method set behind a smaller interface, so `backend.Runner`/`StdoutRunner`, `SSHPtyFactory` and the approval relay take either runner without a fork of callers.
- **Cons:** `SSHRunner` is coupled to `*ssh.Client`; extract a consumer-side interface first (project rule: interfaces defined where consumed, justified by two implementations: SSH and exec).
- **Verdict: Recommended** (combined with option 3): adapt the interface, not the implementation.

## (b) SSH-config resolution

Need (stage 2): alias, `HostName`, `Port`, `User`, `IdentityFile`, `ProxyCommand`/`ProxyJump`, `Include`, and `work config-ssh` output, with a clear report for unsupported directives.

Candidates:
- **`kevinburke/ssh_config` v1.2.0** (already in `go.mod`; MIT, INFERRED). README: "the `Match` directive is currently unsupported" (VERIFIED, module README line 72). `Include` is implemented with a depth limit (VERIFIED, `config.go` `Include`, `ErrDepthExceeded`). It does not expand `%h`/`%p`/`%r` tokens in `ProxyCommand`/`IdentityFile` (my grep of `config.go` found no token expansion; treat as VERIFIED-by-absence, INFERRED beyond that). It returns raw values for a host; it does not apply OpenSSH's "first obtained value wins" across all `Host` blocks identically in every edge case (INFERRED).
- **`ssh -G <alias>` output parsing:** OpenSSH itself evaluates `Include`, `Match` (including `exec`, `host`, `originalhost`, `canonical`), token expansion and defaults, and prints one `key value` per line (VERIFIED the command works here). Parsing that output is a trivial line split. Cost: requires an `ssh` binary on `PATH` (OpenSSH, ubiquitous on Linux/macOS), a process spawn per resolve, and `Match exec` can run arbitrary user commands (same as the user's own `ssh`). Output is normalized (lowercase keys, repeated `identityfile`).
- **Other Go libs** (`skeletonkey` and similar, INFERRED, names/licences not verified): small or unmaintained parsers with the same gaps as `kevinburke/ssh_config`; no known full OpenSSH-semantics implementation in Go.

**Correctness risk of bespoke ssh_config parsing (explicit):** OpenSSH config semantics are order-dependent (first value wins per keyword, `Host` negation and wildcards, `Match` conditions with `exec`/`canonical`, `Include` inside `Host`/`Match` blocks, token expansion `%h %p %r %n %d %u %C ...`, `~`/`%d` path expansion, `ProxyJump` chains with per-hop config). A hand-written parser, or a library that skips `Match` and tokens, silently resolves the wrong host, user, port or key for configs like `work config-ssh` output, with no error. The failure mode is security-relevant: TOFU pins the wrong final hop or sends a key to the wrong host. This is the single strongest argument against bespoke or partial parsing.

### 1. OSS library (`kevinburke/ssh_config`)
- **Pros:** Already a dependency; no new subprocess; pure Go; round-trips comments; adequate for simple `Host` blocks.
- **Cons:** No `Match`, no token expansion, `ProxyJump` chain semantics left to the caller; silent wrong answers for configs using them. Maintenance is low-activity (INFERRED, v1.2.0 is the pinned release).
- **Verdict: Viable** only as a fallback when `ssh` is absent, with an explicit "unsupported directive" report when it sees `Match` or tokens. Not the primary path.

### 2. SaaS
- **Verdict: Not recommended.** No relevant service; config lives on the operator's disk.

### 3. LLM-generated bespoke vs battle-tested
- **Pros:** Could support exactly the needed subset.
- **Cons:** The subset boundary (tokens, `Match`, `Include`-in-`Match`, `ProxyJump` chains) is where the correctness risk above lives; the repo would own a parser forever, and LLM-generated code with a plausible-looking test suite is the highest-risk place to be subtly wrong.
- **Verdict: Not recommended.** Battle-tested OpenSSH already evaluates its own config.

### 4. Fork / adapt (shell `ssh -G`, adapt output)
- **Pros:** OpenSSH semantics for free, including `Include`, `Match`, tokens, `work config-ssh` output; the parse is a ~30-line map builder; tests can feed canned `ssh -G` transcripts without invoking ssh. Unsupported directives can be reported by diffing against a supported-key allow-list (`proxycommand`, `proxyjump`, `hostname`, `port`, `user`, `identityfile`, `identitiesonly`, `userknownhostsfile`).
- **Cons:** Needs `ssh` on `PATH`; one spawn per resolve (cacheable per remote, invalidate on config mtime); `Match exec` side effects; `ssh -G` output varies slightly by version (key names are stable; INFERRED).
- **Verdict: Recommended** as the stage-2 primary resolver, with `kevinburke/ssh_config` as an optional fallback.

## (c) ProxyCommand / ProxyJump adapter for `x/crypto/ssh`

Need: dial the final hop through a command's stdio (`ProxyCommand`) or through intermediate hops (`ProxyJump`), then run `ssh.NewClientConn` over the resulting `net.Conn`, with TOFU pinning the final hop (requirements, Rabbit Holes).

### 1. OSS library
- **Candidates:** `golang.org/x/crypto/ssh` itself covers `ProxyJump`: dial hop 1, `client.Dial("tcp", hop2)`, then `ssh.NewClientConn` over that `net.Conn` (VERIFIED as an API pattern in prior knowledge of x/crypto; confirm with a spike). No widely adopted maintained library for `ProxyCommand` stdio-to-`net.Conn` was identified (INFERRED; not searched online). Small gists and repos implement a `net.Conn` over `cmd.StdinPipe/StdoutPipe`; many are single-file and unmaintained.
- **Pros:** `ProxyJump` needs no extra dependency.
- **Cons:** `ProxyCommand` has no standard library; adopting a tiny repo adds a supply-chain dependency for ~80 lines.
- **Verdict: Viable** for `ProxyJump` via x/crypto (stdlib-class); **Not recommended** to take a dependency for `ProxyCommand`.

### 2. SaaS
- **Verdict: Not recommended** (no fit; same as above).

### 3. LLM-generated bespoke vs battle-tested
- **Pros:** The `ProxyCommand` adapter is small: a struct embedding `io.Reader`/`io.Writer` from `cmd.StdoutPipe`/`cmd.StdinPipe`, `Close` kills the process, `LocalAddr`/`RemoteAddr` stubs, deadlines as no-ops or timers. Token expansion for the command string is already resolved by `ssh -G` (option (b.4)), which removes the riskiest part.
- **Cons:** Deadlines on a pipe-backed `net.Conn` are not natively supported (`SetDeadline` must be emulated or return an error; x/crypto's handshake may rely on it only via the caller's own timeout); process lifecycle and stderr draining are easy to get wrong (a full stderr pipe stalls the child). Needs tests for kill-on-close and handshake timeout.
- **Verdict: Recommended** for `ProxyCommand`, kept to one file with those tests.

### 4. Fork / adapt (shell out to `ssh -W` / `ssh -J`)
- **Pros:** Delegate the whole proxy to the system `ssh`: spawn `ssh -W host:port <alias>` (or use the resolved `ProxyCommand` string via a shell-free argv) and use its stdio as the `net.Conn`. OpenSSH handles `ProxyJump` chains and per-hop config. Same adapter as option 3, but the "command" is always `ssh -W`.
- **Cons:** Requires the `ssh` binary (already assumed in (b.4)); stricter dependency on user environment; per-hop auth prompts need non-interactive config (agent or key) or `BatchMode`.
- **Verdict: Viable**, and a good first cut for `ProxyJump` because it avoids reimplementing hop dialing; revisit native x/crypto chaining only if the `ssh` dependency is unacceptable. Host-key trust then belongs to the app's TOFU on the final `ssh.NewClientConn`, with the proxy hop's keys handled by the system `ssh`.

## (d) Local PTY libraries

Need: PTY start for the wrapper process (so tmux and interactive tools see a tty) with window-size resize; macOS and Linux only (Windows out of scope).

### 1. OSS library
- **`creack/pty` v1.1.24** (already in `go.mod`, MIT, VERIFIED present; widely used, INFERRED). `pty.StartWithSize`, `pty.Setsize`; Unix only. Used in the repo's tests; verify whether production code imports it before treating it as a production dependency (test-only today per grep; the `go.mod` entry is direct, VERIFIED).
- **Alternatives:** `aymanbagabas/go-pty` (adds Windows ConPTY, MIT, INFERRED), `UserExistsError/conpty` (Windows only), `ActiveState/termtest` (test harness). None are needed with Windows out of scope.
- **Pros:** Zero new dependency; the small API matches the need.
- **Cons:** Unix-only (fine); raw-mode and `SIGWINCH` forwarding to a wrapper are the caller's job.
- **Verdict: Recommended** (`creack/pty`).

### 2. SaaS
- **Verdict: Not recommended.**

### 3. LLM-generated bespoke vs battle-tested
- **Pros:** `posix_openpt` via `syscall` is short.
- **Cons:** Platform-specific ioctl numbers differ between Linux and Darwin; this is exactly what `creack/pty` already handles and tests.
- **Verdict: Not recommended.**

### 4. Fork / adapt
- **Pros:** None needed; `creack/pty` is already pinned.
- **Cons:** Forking adds maintenance with no demonstrated defect.
- **Verdict: Not recommended** unless the wrapper's tty/resize behavior exposes a bug upstream will not fix.

## Summary table

| Area | Recommended | Viable | Not recommended |
|---|---|---|---|
| (a) transport | stdlib `os/exec` bespoke runner behind an extracted interface | n/a | third-party process wrappers, SaaS |
| (b) ssh_config | `ssh -G` parse (adapt) | `kevinburke/ssh_config` as fallback with unsupported-directive report | bespoke full parser, other Go libs, SaaS |
| (c) proxy adapter | small bespoke `ProxyCommand` `net.Conn`; `ssh -W` for `ProxyJump` | x/crypto native hop chaining | taking a dependency for `ProxyCommand` |
| (d) PTY | `creack/pty` | n/a | bespoke ioctl, fork |

## Open verification items
- Confirm `creack/pty` production use vs test-only (grep above found only test files, but the sample was `head -3`).
- Re-check licenses and last-release dates for `kevinburke/ssh_config` and any alternative before adoption (not checked online).
- Spike: x/crypto `NewClientConn` over a pipe-backed `net.Conn` with a handshake timeout, and over a `client.Dial` hop.
- Measure the real wrapper's stdin piping, exit codes, stderr separation and tty behavior before locking the Runner contract.
