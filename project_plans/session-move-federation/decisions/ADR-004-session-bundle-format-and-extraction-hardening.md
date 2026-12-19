# ADR-004: The move bundle is a framed container of closed-kind members carrying an allow-list projection, extracted only into paths the target computes

**Status**: Proposed
**Date**: 2026-12-10
**Related**: ADR-002 (chunked transport and hashes), ADR-006 (transcript placement), `research/pitfalls.md` T-6, T-7, T-11, T-14, `research/stack.md` 2, `research/build-vs-buy.md` 2.

## Context

- `InstanceData` fields `program`, `launch_command`, `existing_worktree`, `path`, `tmux_*`, `backend`, `mcp_server_url` are executed or used as filesystem paths on restore (`instance_serialization.go:344,508,583,589`; `proccontract.ShellLaunch(instance.Program)`). A bundle that carries `InstanceData` verbatim is remote code execution and arbitrary-path access for any peer that can send one (pitfalls section 0 item 1, T-6).
- A tar plus zstd bundle needs an extractor that turns attacker-influenced names into paths; the known failure classes are traversal, absolute paths, symlink-then-write, hardlinks, duplicates, bombs and prefix checks without a trailing separator (build-vs-buy 2). `archive/tar` is used elsewhere (`server/integrations/contractarchive`) and `klauspost/compress` zstd is already direct, so tar costs no dependency, but it is not required.
- Transcripts contain source code and pasted secrets; bundles are confidential (requirements NFR). Size: typical up to about 50 MB; need a hard cap and resumable transfer.

## Decision

1. **Container.** A single length-prefixed framed stream: the signed `MoveManifest` first (format version, `move_id`, source and target host ids, per-member `{kind, size, sha256}`, caps, Claude CLI version, branch `TipSHA`, `epoch_next`; scrollback is not carried and has no member kind; recorded as requirements amendment RA-12), then members. Members are identified by a closed `MemberKind` enum: `instance`, `handoff_summary`, `transcript`, `sidecar_file` (and `git_bundle` only when ADR-005 bundle mode is enabled, plus `pr_tombstone` rows). There are no archive filenames except the relative name of a `sidecar_file`, which must satisfy `filepath.IsLocal`, contain no backslash, have depth at most 4, appear in the manifest, and be unique. The manifest is read and validated before any member. Compression (zstd) applies per member with decoder memory bounded by `WithDecoderMaxMemory` and decoded bytes capped by `io.LimitReader`.
2. **Caps (config, agreed in `prepare`, enforced in the reader).** Compressed total default 256 MiB, decoded total 1 GiB, per-member cap, manifest size cap, member-count cap (default 256), string and field length caps, per-peer concurrent moves 1, free-disk check before accept.
3. **Allow-list projection.** The bundle carries `InstanceProjection`, a purpose-built data-only struct, never `InstanceData`: title, branch, base sha, category, tags, note, prompt text, session type, boolean display flags, `ProgramKind` (an enum; the target maps it to its own configured command), GitHub owner/repo identity and PR URLs. Host-local and executable fields (`program`, `launch_command`, `path`, `working_dir` absolute forms, `existing_worktree`, `tmux_*`, `tymux_session_id`, `backend`, `mcp_server_url`, `history_file_path`, `cloned_repo_path`, `main_repo_path`, `workflow_id`, `project_id`) are recomputed on the target. Privilege-granting flags (`auto_yes`, `auto_approve`, `autonomous_mode`) are not portable and default off on the target. Decode is strict (`DisallowUnknownFields`); titles reject control characters and newlines because the title becomes a tmux name and a path component; branch names are validated like `git check-ref-format` and never passed through a shell.
4. **Reflection test.** A test enumerates `InstanceProjection` fields and fails if any command-bearing or host-local field name appears (pattern of remote-command-transport ADR-002 item 5).
5. **Extractor rules.** Destination paths are computed by the target (`ClaudeProjectDirName(targetWorktree)` plus a validated leaf; conversation uuid validated `^[0-9a-f-]{36}$`). Write via `os.Root` (Go version confirmed in SP-7) or `O_EXCL|O_NOFOLLOW` into a fresh temp directory created by the target, `Lstat` refuse symlinks, fsync, verify per-member sha256 against the manifest, then atomic rename; modes forced `0600`/`0700` regardless of any header; duplicate and unknown kinds rejected; temp files removed on failure and by the startup sweeper.
6. **Integrity chain.** Chunk hash (signed per request), total bundle hash (checked at `commit`), per-member hash (checked at extract), manifest signed in `prepare`. Mismatch aborts before import (invariant I6).
7. **Test corpus.** A table of malicious inputs (`traversal_dotdot`, `absolute_path`, `symlink_then_write`, `hardlink`, `duplicate_name`, `oversize_header`, `zstd_bomb`, `name_collision_after_normalization`, `backslash_name`, `member_count_exceeded`, `unknown_member_kind`) built by code, plus a fuzz target on the reader; a mutation check weakens one validator and must fail a case.
8. **Secrets.** Do not carry `mcp_server_url`, tokens, env, cookies or remote URLs. The existing `secretscan` leaf runs over non-transcript fields as a cheap guard and advisory over the transcript. The move dialog warns that secrets pasted into the conversation move with it.

## Alternatives considered

| Alternative | Why rejected |
|---|---|
| tar + zstd with a hardened extractor | Viable but leaves a class (names to paths) we must defend forever; the framed form makes most cases inexpressible |
| Carry `InstanceData` and blocklist dangerous fields | Blocklists rot; a new field defaults to carried |
| JSON-only with base64 blobs | Inflates size by a third, no streaming |
| rsync / scp over SSH | Bypasses the signed channel and approval gate; does not fit a command-wrapper transport |
| tus protocol or library | New dependency and state for a need met by offset-append chunks |
| Copy `.git/worktrees` metadata | Worktrees are local metadata; transfer the branch and recreate the worktree (ADR-005) |

## Consequences

- Positive: a hostile bundle cannot execute code or write outside directories the target created; most extraction failure classes are unrepresentable.
- Negative: a custom format needs its own tests and docs; mitigated by the corpus, fuzzing and a pure, dependency-free leaf (`session/movebundle`) that needs no network or tmux to test.
- Adding a new member kind (for example `git_bundle`) is an explicit enum plus manifest-version change, which is the intended friction.
- Cross-link: the extractor and the v2 verifier are the two code areas reserved for independent security review.
