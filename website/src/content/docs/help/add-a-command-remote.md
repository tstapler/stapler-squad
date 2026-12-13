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

1. Open Settings, Remotes, and add a remote of the `stdio` kind.
2. Set the command as separate arguments, one per row, for example `<wrapper>`, `ssh`, `--stdio`, `{target}`. Do not paste a shell line: there is no shell, and quotes are literal.
3. Set `target` to the workspace or host name the wrapper expects. `{target}` in the command is replaced with it.
4. Optionally name an identity file to authenticate with. It must be a regular file readable only by you, with no passphrase.
5. Save, then choose Test connection.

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
  "env_passthrough": ["WRAPPER_TOKEN"]
}
```

Only the names in `env_passthrough` are copied from the server's environment into the wrapper, along with a small fixed set. Values never appear in logs.

## Trust the host key

A stdio remote has no stable network address, so it uses a stable identity string, `[stdio.<name>.invalid]:22`, in known hosts. The first connection cannot be trusted automatically.

- In the UI, Test connection reports the host key step and offers to trust the fingerprint. Compare it with a value you know, then confirm.
- From a terminal, run `stapler-squad remote trust <name>`. It starts the wrapper, prints the fingerprint and identity, and writes known hosts only after you type `yes`. `--fingerprint SHA256:<value>` trusts without a prompt if the key matches, and fails otherwise.

Changing `target` or `command` returns the remote to needing trust. A changed key on a trusted remote is refused until you replace the entry deliberately.

## Read the test report

Test connection runs ordered steps and stops at the first failure:

| Step | Meaning |
|---|---|
| `wrapper_found` | the first argument resolves to an executable |
| `ssh_banner` | the wrapper's stdout begins with `SSH-2.0-` before the timeout |
| `host_key` | the presented key matches the pinned one (or shows the fingerprint to trust) |
| `ssh_auth` | the SSH agent or identity file was accepted |
| `command_ran` | a command ran on the host |
| `exit_roundtrip` | a command exiting with status 7 reported 7 |
| `base_path`, `tmux_git`, `shell_tools` | the host can run sessions |
| `approvals` | the host permits unix-socket forwarding for approvals |

A failing `ssh_banner` usually means the wrapper printed something other than SSH, or needs a login: run the same command in a terminal and read what it prints. If `approvals` warns, sessions still run, but approval prompts relay only where the server allows stream-local forwarding.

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

## Turn it off

Set `ssh_command_remotes` to `false` under `feature_flags` in `config.json`. Saved command remotes stay in `config.json` but are not started, and plain SSH remotes are unaffected.

## Observability

Wrapper starts, probe steps and Test-connection cooldown refusals are counted as `cmdtransport.process_starts`, `remote.probe` and `remote.probe_cooldown_refusals`. At startup, one WARN per command remote names the remote and the binary it will run.
