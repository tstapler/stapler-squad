---
title: 'Add a command remote'
description: 'A command remote reaches a host through a wrapper program you already use (a workspace CLI, a bastion helper) instead of a direct SSH address.'
---

# Add a command remote

A command remote reaches a host through a wrapper program you already use (a workspace CLI, a bastion helper) instead of a direct SSH address. Stapler Squad runs the wrapper, speaks SSH over its stdin and stdout, and treats the result like any other SSH remote: pooled connections, real exit codes, and a pinned host key.

Use this when `host` and `user` are not enough because the only way in is a wrapper command. For a normal SSH host, add a plain remote instead.

## Before you start

- The wrapper must have a mode that emits an SSH stream on stdin and stdout, the way `ssh -o ProxyCommand=...` expects. This guide writes it as `<wrapper> ssh --stdio {target}`. Check yours with `<wrapper> --help`.
- Turn on the `ssh_command_remotes` feature flag: set `"feature_flags": {"ssh_command_remotes": true}` in `config.json`. With the flag off, command remotes are refused.
- Point at the wrapper's cached binary, not a self-updating launcher script. A launcher can download or autostart a workspace on first run, which looks like a hang and can exceed the connection timeouts.
- If the wrapper can wake a stopped workspace, leave that off for the saved argv (its no-autostart flag) and make waking an explicit step you take. Wake-on-connect is an opt-in with a longer first-connect timeout. These behaviors are unmeasured here: confirm them with your wrapper.

## Add the remote from the UI

1. Open Settings, Remotes, choose Add remote, and under "How to connect" pick "SSH via command". The option appears only when `ssh_command_remotes` is on. In `config.json` this remote has `"kind": "stdio"`.
2. Set the command as separate arguments, one per row (Add argument), for example `<wrapper>`, `ssh`, `--stdio`, `{target}`. "Paste a command line" splits a pasted line into rows for you. Do not rely on a shell: there is none, and quotes are literal.
3. Set Workspace to the workspace or host name the wrapper expects. `{target}` in the command is replaced with it (this is the `target` field in `config.json`). Set Base path to the directory on the host that holds your code.
4. Optionally list environment variables to pass through (names only, separated by commas).
5. Choose Test and save. The remote is saved first and then tested, so a failed test never loses what you typed. "Save without testing" saves it as not yet verified. On the Remotes list, Test runs the same checks again and Edit changes the saved remote.

The form has no field for an identity file. Authentication uses your SSH agent (`SSH_AUTH_SOCK` in the server's environment); to use a key file instead, add `identity_file` in `config.json` (see below).

The UI path needs `require_local_auth` on (or the `:8444` listener), because command-bearing remotes need the local API token or a signed-in session. A token-holding agent session can also create one; this is an accepted residual.

## Add the remote by editing `config.json`

On a default config, edit the file directly. Add an entry to `remotes`:

```json
{
  "name": "dev-1",
  "kind": "stdio",
  "command": ["<wrapper>", "ssh", "--stdio", "{target}"],
  "target": "<workspace>",
  "base_path": "/home/you/code",
  "env_passthrough": ["WRAPPER_TOKEN"],
  "identity_file": "/home/you/.ssh/id_ed25519"
}
```

`identity_file` is optional and config-only. It must be a regular file readable only by you (mode 600) with no passphrase; the SSH agent is tried first and the file second. Changing it or `SSH_AUTH_SOCK` makes the next command open a fresh connection.

Only the names in `env_passthrough` are copied from the server's environment into the wrapper, along with a small fixed set. Values never appear in logs.

## Trust the host key

A stdio remote has no stable network address, so it uses a stable identity string, `[stdio.<name>.invalid]:22`, in known hosts. The first connection cannot be trusted automatically.

- In the UI, Test and save (or Test on the list) stops at the host key step and offers to trust the fingerprint. Compare it with a value you know, then confirm; the test then runs again. A remote still waiting for trust shows Trust on the list.
- From a terminal, run `stapler-squad remote trust <name>`. It starts the wrapper, prints the fingerprint and identity, and writes known hosts only after you type `yes`. `--fingerprint SHA256:<value>` trusts without a prompt if the key matches, and fails otherwise.

Changing `target` or `command` returns the remote to needing trust. A changed key on a trusted remote is refused until you replace the entry deliberately.

## Read the test report

The test runs ordered steps and stops at the first failure; a failed test leaves the remote saved and shows the failing step on its row:

| Step | Meaning |
|---|---|
| `wrapper_found` | the first argument resolves to an executable |
| `ssh_banner` | the wrapper's stdout begins with `SSH-2.0-` before the timeout |
| `host_key` | the presented key matches the pinned one (or shows the fingerprint to trust) |
| `ssh_auth` | the SSH agent or `identity_file` was accepted |
| `command_ran` | a command ran on the host |
| `exit_roundtrip` | a command exiting with status 7 reported 7 |
| `base_path`, `tmux_git`, `shell_tools` | the host can run sessions |
| `approvals` | the host permits unix-socket forwarding for approvals |

A `ssh_banner` failure covers a wrapper that wrote anything other than an SSH banner first. (The `stdout_clean` step shown in the UI's step labels belongs to the exec-style command kind, which is not built, so this kind never reports it.) A failing `ssh_banner` usually means the wrapper printed something other than SSH, or needs a login: run the same command in a terminal and read what it prints. If `approvals` warns, sessions still run, but approval prompts relay only where the server allows stream-local forwarding.

## Create sessions

Choose the remote when creating a session. Worktree creation, tmux and the terminal stream run over the same connection. The wrapper starts once per pooled connection, not once per command.

## Recorded real run

First run, 2026-12-10, against a running dev workspace through its cached wrapper binary: connection, trust, probe and remote session creation worked; streaming, close cleanup and approvals failed. The causes (the remote name was not persisted, the tmux, git, restore and cleanup paths only knew local paths, the approval hook required `socat`) were fixed.

Re-run, 2026-12-11, on the fixed build against the same workspace (not restarted), on an isolated instance with `require_local_auth` on, the flag set in `config.json`, authentication `none`, and the remote added by editing `config.json`. The re-run found one more class of bug, which was fixed before the numbers below were taken: a new remote session went `ACTIVE` then `STOPPED` within seconds because the tmux reconcile, every `capture-pane` variant and the worktree health check still ran against this machine. All steps passed on the final build.

| Step | Result |
|---|---|
| Test connection before trust | `wrapper_found` and `ssh_banner` pass; `host_key` fails and shows the fingerprint; the later steps are skipped (4.7 s) |
| Trust, then Test connection | trusted by the fingerprint shown (RPC); all ten steps pass: `wrapper_found`, `ssh_banner`, `host_key`, `ssh_auth`, `command_ran`, `exit_roundtrip`, `tmux_git`, `base_path`, `shell_tools`, `approvals`; 8.6 s |
| Create session | `CreateSession` returned `creating` in about 1.5 s; `ACTIVE` about 3 s after the call and stayed `ACTIVE` for a further 30 s of polling |
| Remote worktree and tmux | the worktree, on a new branch, and the tmux session were created on the workspace under the base path |
| Terminal stream | `StreamTerminal` over WebSocket streamed the remote prompt and echoed typed input (`echo RTMARK_$((6*7))_OK` printed `RTMARK_42_OK`) |
| Approval round trip | with `socat` absent on the workspace the injected hook used its `nc -U` fallback: a rule allow (`echo ...`) returned `allow`, a rule deny (`git push --force`) returned `deny`, and a human decision (`terraform apply -auto-approve`) appeared in the pending list under the remote session and `ResolveApproval deny` reached the hook as `deny` with its message |
| Restart of the local instance only | the session reloaded `ACTIVE` with its remote name, streamed again, stayed `ACTIVE` for 30 s, and the log shows no "tmux session missing", no "doesn't exist" and no local tmux session for it |
| Close session | the call returned in 0.3 s; the remote worktree directory, the branch, the tmux session and a `sleep <marker>` started in the pane were all gone (read back over the wrapper) |
| Orphan check (O) | a `sleep <marker>` started through an exec channel over the wrapper's stdio stream survived SIGTERM of the local wrapper (count 1 after 6 s and 26 s) and was removed by hand; session close kills the remote tmux session itself, which is what removed the pane's `sleep` (observed) |
| Rollback | with the flag `false` and the instance restarted, the saved remote stayed listed, no wrapper process started, and Test connection returned `failed_precondition: ... ssh_command_remotes is off`; direct SSH remotes were not exercised (no direct host available) |

Not measured: whether the host key survives a workspace restart (G4b), because the workspace was deliberately left running.

Known gap: a remote session created without a `branch` (Directory mode) is refused with `path does not exist`, apparently because the instance-construction step stats the repository path on this machine (inferred from the error, not traced), and it leaves a tmux session on the remote host behind. Create remote sessions with a branch (a worktree session), or remove the leftover with `tmux kill-session`.

## Add an ssh_config alias remote

A remote of kind `sshconfig` names a `Host` entry from your `~/.ssh/config` instead of an address or a wrapper. Stapler Squad runs `ssh -G` to read what OpenSSH would use (hostname, port, user, identity, `ProxyJump`/`ProxyCommand`), then connects itself. A direct alias dials TCP. An alias with a proxy runs `ssh -W <host>:<port> -- <alias>` and speaks SSH over its stdio, so OpenSSH evaluates the jump chain and tokens. The final hop's host key is pinned by Stapler Squad, keyed by `HostKeyAlias` when set, else `[hostname]:port`, never the jump host.

- Needs `ssh` on `PATH` and `"feature_flags": {"ssh_config_remotes": true}` in `config.json`. Adding one from the UI needs the same sign-in as a command remote.
- Pick the alias from the list; a typed name that is not a `Host` entry is rejected without running `ssh -G`.
- Refused outright: any `Match ... exec` in the config or an `Include`d file (it would run a command during `ssh -G`), and `CanonicalizeHostname yes|always`.
- Shown as warnings and not honored: `certificatefile`, `ForwardAgent`, `ControlMaster`, a non-default `UserKnownHostsFile`, and `StrictHostKeyChecking no|accept-new` (trust on first use is always enforced).
- To read a different ssh config, set `STAPLER_SQUAD_SSH_CONFIG` in the server's environment. There is no per-remote or API setting for it.
- Trust the key the same way as a command remote; the prompt reads "Host dev.example.com:2222, reached through jump.example.com" for a proxied alias.
- Not observed: a `work config-ssh` generated block. It is covered only by a canned `ssh -G` fixture (`session/sshconfig/testdata/config_ssh_wildcard.txt`). Owner real run with a live alias: not yet recorded.

## Turn it off

Set `ssh_command_remotes` to `false` under `feature_flags` in `config.json`. Saved command remotes stay in `config.json` but are not started, and plain SSH remotes are unaffected. A connection that was already open ends at the next use or lookup (its wrapper process is stopped), not only new connections.

## Observability

Wrapper starts, probe steps and Test-connection cooldown refusals are counted as `cmdtransport.process_starts`, `remote.probe` and `remote.probe_cooldown_refusals`. At startup, one WARN per command remote names the remote and the binary it will run.
