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

Not yet recorded. The owner's end-to-end run on a real workspace, including the wall time of session creation, is added here after Story 7.1.3.

## Turn it off

Set `ssh_command_remotes` to `false` under `feature_flags` in `config.json`. Saved command remotes stay in `config.json` but are not started, and plain SSH remotes are unaffected.

## Observability

Wrapper starts, probe steps and Test-connection cooldown refusals are counted as `cmdtransport.process_starts`, `remote.probe` and `remote.probe_cooldown_refusals`. At startup, one WARN per command remote names the remote and the binary it will run.
