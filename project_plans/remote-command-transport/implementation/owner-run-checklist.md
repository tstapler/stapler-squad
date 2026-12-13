# Owner run checklist: stdio remote on a real `<workspace>` (Story 7.1.3)

Not run by the implementer. This is the one step that needs a real wrapper and a running `<workspace>`. Record results in `docs/how-to/add-a-command-remote.md` ("Recorded real run").

## 0. Prerequisite

- [ ] Use a manual instance (ports 62873/62874, `STAPLER_SQUAD_TMUX_SOCKET=ssq-manual-2`) or your own instance; the UI path needs `require_local_auth` on, or the `:8444` listener. Otherwise hand-edit `config.json` and run `stapler-squad remote trust <name>` (Task 7.1.3b).
- [ ] `feature_flags.ssh_command_remotes` is `true` in that instance's `config.json`.
- [ ] `<workspace>` is running (no autostart through the saved argv).

## 1. Add and trust

- [ ] Add a `stdio` remote with the wrapper's cached binary, `ssh --stdio {target}`, and an identity file or agent.
- [ ] Test connection: record each step result and `time_to_banner`. Expected: `wrapper_found` through `exit_roundtrip` pass; `host_key` first shows the fingerprint.
- [ ] Trust the fingerprint (UI or `remote trust`); Test again and confirm every step passes.

## 2. Open questions the spike left unmeasured (ADR-001 G1-G6, O)

- [ ] G4b: does the host key survive a workspace restart? (restart, then Test again)
- [ ] G5: `approvals` step result (accepted, no_path, or prohibited)
- [ ] G6: `shell_tools` step result (`socat`, `timeout`, `sh`, `base64`, `mktemp`)
- [ ] O: stop a session mid-command and confirm no orphaned remote process (`ps -eo args | grep -c <marker>`)

## 3. Session end to end

- [ ] Create a session on the remote from the UI; note wall time from click to a running terminal.
- [ ] Worktree exists on the remote; tmux session exists; the terminal streams and accepts input.
- [ ] An approval prompt round-trips (approve one tool call).
- [ ] Close the session; worktree and tmux session are cleaned up.

## 4. Rollback

- [ ] Set `ssh_command_remotes` to `false`; the saved remote is no longer started and direct SSH remotes still work.

## Result

Paste the wall time, the failing steps (if any), and the G4b/G5/G6/O values into the how-to and ADR-001's measurement table.
