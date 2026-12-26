Owner runbook: measure `<wrapper> ssh --stdio <workspace>` (ADR-001 gate)
=========================================================================

Purpose: produce one JSON document where every gate is pass|fail|unmeasured
(G1-G6, host-key stability, exit-status round trip, orphan result, latency).
An agent then records it in ADR-001 (Task 0.1.2b). The harness never prints
host keys, fingerprints, key paths or banner text; it only checks the
"SSH-2.0-" prefix. Wrapper stderr is discarded.

Placeholders: <wrapper> is your workspace CLI (use the real binary path, not a
self-updating launcher script, if the launcher blocks on a download);
<workspace> is the workspace name. Do not paste either into the repo.

Prerequisites
-------------
- Go toolchain (the repo's `go` works; the harness uses golang.org/x/crypto
  from the repo's go.mod). Run from the repo root.
- A SSH key the wrapper's sshd accepts, if `none` auth is not enough: either
  loaded in your agent (SSH_AUTH_SOCK set) or an UNENCRYPTED identity file
  passed with -i. Encrypted identity files are skipped.

Step 1: start the workspace and wait until it is up
---------------------------------------------------
Start it with your usual command and wait until it reports running. A stopped
workspace may autostart on first connect and the launcher may self-update, so
the first connection can be very slow. The harness does a warm-up run (up to
60 s, discarded) and then the measured run (30 s banner timeout); a silent
live process is reported `unmeasured`, never `fail`. Note whether the
workspace autostarted.

Step 2: run the harness (stdio form plus exec form)
---------------------------------------------------
  go run project_plans/remote-command-transport/spike/stdio_probe.go \
    -save-hostkey /tmp/rct-hostkey.hash \
    -exec-prefix "<wrapper> ssh <workspace> --" \
    -- <wrapper> ssh --stdio <workspace> > /tmp/rct-spike.json

Flags (all optional except the argv after `--`):
  -exec-prefix "<argv>"   exec-form prefix. Enables the N=4 and N=16 parallel
                          `true` latency runs and the exec-form orphan test.
                          Omit it and those report `unmeasured`.
  -i <identity file>      unencrypted private key to try after `none` and the agent
  -user <name>            SSH user (default $USER; never printed)
  -save-hostkey <file>    store a hash of the host key (0600) for Step 4
  -warmup-timeout 60s, -banner-timeout 30s, -op-timeout 30s
  -orphan-settle 2s, -orphan-wait 5s

Expect several minutes: auth attempts, the second connection for G4a, the
orphan tests and 20 exec-form runs each pay the wrapper's per-call latency
(about 5 s). It starts no processes except the wrapper argv you give it, and
only runs `exit 7`, `command -v <tool>`, `true`, `exec sleep <n>` and a
`ps | grep -c` count on the remote side.

Step 3: read the JSON
---------------------
  g1_banner           pass if the first bytes were SSH-2.0-; fail if the process
                      exited or sent other bytes; unmeasured if it stayed
                      silent. time_to_banner_ms is recorded.
  g2_auth_method      which of none, agent, identity_file worked (the server's
                      offered-method list is not exposed by x/crypto/ssh, so
                      methods are tried in order, one connection each). The
                      app-keychain key is not tested here.
  g3_exit_status      pass if `exit 7` returned status 7.
  g4a_hostkey_same    host key identical across two back-to-back connections.
  g4b_hostkey_...     unmeasured until Step 4.
  g5_streamlocal      accepted | no_path | refused | unmeasured, classified by
                      the SSH channel-open reason code for direct-streamlocal
                      to /tmp/ssq-probe.sock (no_path = CONNECT_FAILED,
                      refused = ADMINISTRATIVELY_PROHIBITED or
                      UNKNOWN_CHANNEL_TYPE, unmeasured = RESOURCE_SHORTAGE or
                      a dropped connection).
  g6_socat/timeout/sh/base64/mktemp
                      `command -v` over an exec channel: pass = present.
  orphan              survives | dies | unmeasured. survives if either
                      orphan_stdio or orphan_exec saw the remote `sleep`
                      outlive a SIGTERM to the local wrapper; dies only if all
                      measured forms died; unmeasured if the sleep never
                      started or no control connection existed.
  latency_n4/n16      wall_ms and max_ms for N parallel `true` via the exec
                      form; failed = number of runs that exited nonzero.

If any of G1-G3 is unmeasured, wait for the workspace to settle and rerun
once, then record the rerun.

Step 4 (optional): G4b host key across a workspace restart
----------------------------------------------------------
Keep /tmp/rct-hostkey.hash from Step 2. Restart the workspace, wait until it is
up, then rerun the same command adding `-compare-hostkey /tmp/rct-hostkey.hash`
and keep only the g4b_hostkey_same_after_restart value from that second JSON.

Step 5 (optional): manual SIGTERM/orphan cross-check on the exec form
---------------------------------------------------------------------
The harness already does this; to confirm by hand, use a marker number M
(1000-9999) not otherwise in use. Do not use `pgrep -f`, which matches itself.
  <wrapper> ssh <workspace> -- exec sleep M &
  sleep 3
  <wrapper> ssh <workspace> -- "ps -eo args | grep -c '^sleep M'"   # expect 1
  kill -TERM %1
  sleep 5
  <wrapper> ssh <workspace> -- "ps -eo args | grep -c '^sleep M'"   # 0 = dies, 1 = survives
  <wrapper> ssh <workspace> -- "kill \$(ps -eo pid=,args= | awk -v m=M '\$2==\"sleep\"&&\$3==m{print \$1}')"   # cleanup if it survived

Step 6: hand back the JSON
--------------------------
Give /tmp/rct-spike.json (and the g4b value, if run) to the agent for Task
0.1.2b. It contains no host key, fingerprint, banner text, key path or
workspace name. Delete /tmp/rct-hostkey.hash when done (a hash, not a key, but
there is no reason to keep it).
