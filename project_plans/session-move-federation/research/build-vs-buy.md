# Build vs Buy: session-move-federation

Date: 2026-12-10. Scope: seven components of the move feature. Labels: VERIFIED = I opened the source/ran the command; INFERRED = reasoned; UNKNOWN = not established. Web claims are from search-result summaries and were not independently opened, so they are INFERRED unless stated. No code was run.

Repo facts VERIFIED this pass (`grep` over `go.mod` and `*.go`): `github.com/klauspost/compress` is a direct dep (zstd already imported by `session/scrollback/*`, `pkg/classifier`); `golang.org/x/crypto` direct; `tailscale.com v1.102.4` direct dep (used only in `netchange_source.go`, a network-change watcher, not as a transport); `go-git` is a forked `replace`; `archive/tar` is used in `server/integrations/contractarchive/archive.go`; no HTTP-signature, FSM, Temporal or Noise library is in `go.mod`. Hostclaim signing facts come from `research/current-state.md` section 1 (Ed25519 over `method+path+timestamp`, TOFU registry, self-signed TLS with `InsecureSkipVerify`).

## Summary table

| # | Component | Recommendation |
|---|---|---|
| 1 | Signed request + replay | Build a versioned v2 on hostclaim, using stdlib Ed25519 and a Content-Digest-style body hash; adopt a library only as a test oracle. Add a per-request nonce/move epoch. |
| 2 | Bulk transfer | Build: single-stream tar + zstd with hardened extractor, chunked HTTP PUT with offset resume. Do not adopt rsync/restic/tus/Syncthing. |
| 3 | Branch transport | Push to `origin` as default (A-8); git bundle host-to-host as owner-opt-in fallback, carried inside the same bundle. |
| 4 | Peer discovery/approval | Keep hostclaim; add an explicit approval state with fingerprint confirmation. Tailscale is an optional network layer, not the trust model. |
| 5 | Provisioning | Bootstrap script run over the existing ssh/remote-command-transport path; reuse `bootstrap-pyinfra` ideas, not the Ansible/Nix machinery. |
| 6 | State machine | Hand-rolled persisted FSM in ent (leaf package). No Temporal, no FSM library. |
| 7 | Claude transfer tooling | No official push/export path; copy the JSONL ourselves. Borrow the community tools' findings (sidecar dir, cwd rewrite), do not depend on them. |

---

## 1. Signed request and replay protection

Requirement (requirements.md Constraints): signature covers body hash and query; replay protection stronger than a skew window; must not break deployed read-only federation (versioned payload).

### Options

**1a. HTTP Message Signatures (RFC 9421) library.** Candidates found by search (INFERRED, not opened): `yaronf/httpsign` (most established; claims all RFC test vectors, auto Content-Digest, Ed25519, client and handler wrappers), `common-fate/httpsig` (strips unsigned headers, bounded body read when verifying digest), `igor-pavlenko/http-message-signatures-rfc9421-go` (needs Go 1.25+, streaming digest verify), `faustbrian/go-http-signature`, `sixfathoms/httpsig`.
- Pros: standard wire format; covered-component selection (`@method`, `@path`, `@query`, `content-digest`) is exactly the gap; test vectors catch canonicalization bugs that LLM-written code typically gets wrong (header folding, query normalization, base64 vs sf-binary quoting); `created`/`expires`/`nonce` params are built in.
- Cons: every library is small and single-maintainer (supply-chain surface; run `depscore`/socket check before adoption); RFC 9421 canonicalization of `@query` and `@target-uri` is a known interoperability trap through proxies, and this channel may traverse a command wrapper or tunnel that rewrites nothing but could change header casing/ordering; none of them provides replay protection beyond exposing `nonce` (the nonce store is ours either way); the whole peer network is one codebase, so interoperability, the main reason to pick a standard, is worth nothing here. Dependency adds Bazel/Gazelle churn.
- Verdict: **Viable**. Reasonable if the owner prefers not to own the canonicalization. Not necessary.

**1b. Extend hostclaim v1 in place (versioned v2 payload).** Same Ed25519 key and TOFU registry; new header `X-Host-Sig-Version: 2`; signed string = `method \n path \n canonical-query \n ts \n nonce \n sha256(body) hex \n move_id \n epoch`. Receiver: verify enrolment AND approval state, reject if `ts` outside skew, reject nonce already seen (bounded LRU/ent table keyed by host id + nonce, TTL = 2x skew), reject if body hash mismatches (hash while streaming with a size cap, before any import work).
- Pros: smallest diff; keys, enrolment and registry exist (VERIFIED in current-state); one canonicalization we control (fixed field order, no header parsing); v1 endpoints untouched (read-only federation unchanged); easy to test exhaustively.
- Cons: bespoke crypto protocol, which is the exact category where LLM-generated code goes wrong (see correctness section); no off-the-shelf test vectors, so we must write our own negative tests (body tamper, query tamper, path tamper, replay, cross-endpoint replay, version downgrade).
- Verdict: **Recommended**, conditional on the mitigations in the correctness section.

**1c. mTLS with pinned peer certificates.** Replace the self-signed/`InsecureSkipVerify` TLS with mutual TLS pinned to the peer's cert fingerprint (cert derived from or bound to the host Ed25519 identity).
- Pros: channel authentication and confidentiality in one well-tested stack (`crypto/tls`); no custom signing; body integrity and replay are handled by TLS for the connection's lifetime.
- Cons: TLS authenticates the connection, not the request: a tunnel or wrapper that terminates TLS (remote-command-transport `stdio`/`command` kinds) breaks the end-to-end property; replay across connections of a captured request is impossible only because the attacker cannot open the TLS session, which is fine, but request-level audit ("peer X asked for move M") still wants a signature; Go does not support Ed25519 client-cert pinning with `InsecureSkipVerify` out of the box without a custom `VerifyPeerCertificate` (more crypto code, though short); changes the deployed listener, so it is not backward compatible with v1 peers without a second listener or opt-in.
- Verdict: **Viable** as defense-in-depth layered under 1b (bind the TLS cert to the host identity and pin in `VerifyPeerCertificate`). Not Recommended as the sole mechanism.

**1d. Noise / WireGuard / Tailscale as the channel.** `tailscale.com` is already a module dependency (VERIFIED, `netchange_source.go` only). Tailscale/Headscale gives authenticated, encrypted, NAT-traversing peer links and node identity. WireGuard/Noise libraries (`flynn/noise`, `wireguard-go`) give the primitives.
- Pros: strong, audited channel; solves reachability from a workspace behind NAT (research item A-9/Q6); node approval is a real control plane.
- Cons: requires the owner to run a tailnet (a hard external dependency; UNKNOWN whether dev workspaces can join one); embedding `tsnet` pulls a very large dependency graph and an auth key lifecycle into a single-binary app; roll-your-own Noise/WireGuard is strictly worse than 1b for an operator app; the project's threat model (same-network or private tunnel plus explicit approval) already assumes the network layer is the owner's choice.
- Verdict: **Not recommended** as built-in. **Viable** as an owner-chosen network layer beneath the signed channel (the app just dials the tailnet address); keep v2 signing on top because a tailnet ACL is not a per-request or per-move audit.

### Recommendation (component 1)

Build 1b on stdlib `crypto/ed25519` and `crypto/sha256`; optionally add 1c's pinning later. Use a library such as `yaronf/httpsign` only in tests as an independent cross-check, or switch to it if the owner wants standard-conformant signing (verdict Viable above). Replay design:
- Per-request random 128-bit nonce, stored for 2x skew window (state-changing endpoints only).
- Move-scoped fields (`move_id`, `epoch`) inside the signed string so a captured `prepare` cannot be replayed as `commit` and a stale epoch is refused (the two-generals tie-break in requirements.md Rabbit Holes).
- Downgrade protection: the receiver refuses v1 signatures on move endpoints and refuses unknown versions.
- Approval gate checked after signature verification and before reading the body beyond the digest cap.

### LLM-generated vs library correctness (crypto/signing)

- What goes wrong in generated signing code, by experience of the category (INFERRED, not measured here): ambiguous canonical strings (field concatenation without delimiters or length prefixes, so `path="/a" query="b"` collides with `path="/ab"`), comparing signatures or hashes with `==` rather than `subtle.ConstantTimeCompare` (hashes are public so low risk, MACs are not), verifying then using a different parse of the data than was signed (parser differential), checking timestamps without bounding the future side, nonce stores that grow unbounded or that evict before the skew window ends, accepting an absent header as "no signature needed", and logging signature bytes.
- A library fixes the canonicalization class (test vectors) but not: nonce storage, key-to-approval binding, downgrade, or the decision of which components to cover. Those are ours in every option, so choosing a library reduces risk only in the first category.
- Mitigations that apply whichever way: length-prefixed or newline-delimited canonical form with a domain-separation tag (`ssq-move-v2\n`) so a v1 signature or any other Ed25519 signature by the same key cannot be reinterpreted; Ed25519 verify via stdlib (no custom curve code); golden test vectors checked in and a fuzz test on the canonicalizer; negative tests enumerated in the validation plan (tamper body/query/path/method, replay, wrong epoch, v1-on-v2-endpoint, unapproved peer, oversized body); an independent review of the signing and verification file pair by `code:review` security agent plus the owner. Do not reuse the host identity key for anything but signed messages with distinct domain tags.

---

## 2. Bulk transfer (transcript + branch objects + record)

Payload (requirements.md): session record, transcript JSONL (up to ~50 MB INFERRED), sidecar subagent dir, optional scrollback, optional git bundle, handoff summary, manifest with hashes. Needs size cap, integrity, confidentiality in transit, resume of an interrupted transfer.

| Option | Pros | Cons | Verdict |
|---|---|---|---|
| **tar + zstd, own endpoint** | One self-describing stream; `klauspost/compress/zstd` and `archive/tar` already in the tree (VERIFIED); transcripts are highly compressible JSONL; bundle can carry a manifest first so the receiver rejects early | Extraction hardening is ours (tar-slip, below) | **Recommended** (build, thin) |
| **JSON/proto manifest + separately hashed blobs, no tar** | Avoids tar-slip entirely: the receiver never maps archive names to paths, it writes known blobs to paths it computes | Slightly more code than tar for the sidecar directory tree | **Recommended as the stricter variant**; decide in plan. If sidecar tree is flattened to a list of (relative-name, hash) entries validated against an allow-list, it is safe and tar is unnecessary |
| **rsync (over ssh)** | Delta, resume, mature | Needs ssh access target-ward and rsync on both ends; bypasses the signed peer channel and the approval gate; does not fit a `stdio`/command-wrapper transport; ships trust to ssh keys | Not recommended |
| **restic / rclone** | Dedup, encryption at rest | Repository/remote setup state; heavy for a one-shot 50 MB; another credential surface | Not recommended |
| **git bundle (for branch only)** | See component 3 | Only for git objects | Viable (component 3) |
| **tus resumable upload (RFC-like protocol, `tusd`)** | Standard resume semantics | A server library to embed plus auth integration; our resume need is simple (offset + hash per chunk) | Not recommended; copy the idea (HEAD to learn offset, PATCH to append, final digest) in ~100 lines |
| **Syncthing** | Handles peer sync | Continuous sync, wrong model; a second device-ID trust system | Not recommended |

Resume design (build): fixed-size chunks (e.g. 4 MiB, INFERRED reasonable), each `PUT /move/<id>/chunk/<n>` signed under v2 with the chunk hash in the signed string, target persists received-chunk set in the move row, `HEAD`-style status call returns the next offset, final `commit` call carries whole-bundle hash and the manifest. Server enforces a hard cap before accepting data (declared size in `prepare`, rejected if over cap).

### LLM-generated vs library correctness (bundle extraction, tar slip)

- The risky part is any code that turns attacker-influenced archive entry names into file paths. Known failure classes: `..` traversal, absolute paths, symlink/hardlink entries pointing outside the root then written through, Windows-style separators, entry names that collide after normalization, devices/FIFOs, decompression bombs (unbounded zstd expansion), duplicate entries overwriting an earlier validated file, and sparse/PAX header size lies. Generated code frequently checks `strings.Contains(name, "..")` or `filepath.Clean` and misses symlink-then-write or the prefix check without a trailing separator (`/root-evil` passes `HasPrefix(root)`).
- Go 1.20+ `filepath.IsLocal` and Go 1.24's `os.Root` (`os.OpenRoot`, confined file operations) exist and remove most of this class. INFERRED from release notes memory: not verified against this repo's pinned Go version (`go.mod` toolchain not read); check `tools/bzl/supported-go.txt` before depending on `os.Root`.
- Recommended extractor rules: allow only regular files and directories (reject symlinks, hardlinks, devices); names must satisfy `filepath.IsLocal`, no backslash, and must match an expected-name allow-list from the manifest (transcript `<uuid>.jsonl`, `<uuid>/subagents/...`, `bundle.git`, `scrollback.jsonl`, `handoff.md`), never a caller-chosen path; destination path computed by us (`ClaudeProjectDirName(targetWorktree)` + validated leaf); write via `os.Root` or open with `O_EXCL|O_NOFOLLOW` into a fresh temp directory, verify per-file SHA-256 against the manifest, then atomic rename; cap per-file and total decompressed bytes with `io.LimitReader` around the zstd reader and bound the zstd decoder window/memory; mode forced to 0600/0700 regardless of archive header; reject duplicate names.
- Tests: a corpus of malicious archives (traversal, absolute, symlink-then-write, bomb, duplicate, oversize header) as table tests plus a fuzz target on the extractor. If the manifest-and-blobs variant is chosen, most of these cases cannot even be expressed.

---

## 3. Branch transport

| Option | Pros | Cons | Verdict |
|---|---|---|---|
| **Push to `origin`, target fetches** (A-8) | Reuses `PushBranch` (`session/git/worktree_git.go:151-157,596-603`, VERIFIED per current-state), `go-git` fork; no bundle code; target also gets normal remote tracking and PR link works unchanged; small payload | Needs write access on source and fetch access on target (A-5: detect in prepare, fail before anything destructive); unfinished/private work reaches origin (Owner Q2); protected branches may refuse a session branch name | **Recommended default** |
| **git bundle host-to-host** (`git bundle create <file> <branch> ^<base_commit_sha>`, `git fetch <bundle>`) | No origin involvement; works when the target has no remote credentials; delta limited by base commit; verifiable (`git bundle verify`) | Target must already have the base commit (a clone) or the bundle must be full; submodules/LFS not covered; bundle rides the bulk channel so it counts against the size cap; session/git policy says go-git first and fork fixes (`session/git/AGENTS.md`, listed in CLAUDE.md index): bundle read/write support in go-git is UNKNOWN | **Viable** as owner-opt-in per move ("do not push") |
| **git over the existing ssh remotes** (source pushes to target's repo, or target pulls from source over ssh) | Uses ssh-remote-workspaces/remote-command-transport reachability; no origin | Requires the target to accept pushes into its worktree repo or expose a bare mirror; splits the trust model (ssh keys vs peer approval); the peer channel is the only gate we can approve per peer | **Not recommended** for v1 |

Recommendation: prepare phase runs a dry check on both sides (`git ls-remote` reachability from target, push permission probe on source via `--dry-run`); if it fails and the owner has not allowed bundle mode, the move refuses before pause. Uncommitted ignored files (`.env`) are not carried unless an allow-list is configured (Owner Q5).

---

## 4. Peer discovery and approval

| Option | Pros | Cons | Verdict |
|---|---|---|---|
| **Existing hostclaim (Ed25519 host identity, TOFU registry, gossip)** + new approval state | Already deployed; identity is immutable (`host_<ULID>`, VERIFIED); approval is one new column and a UI action; fingerprint of the public key is the confirmation token (shown on both sides) | Open enrolment by default (VERIFIED); gossip re-advertisement means a malicious enrolled peer can advertise addresses, so approval must be explicit and per peer, not inherited from gossip; seed addresses are UNKNOWN (current-state) | **Recommended** |
| **Tailscale / Headscale** | Real device approval control plane, MagicDNS, NAT traversal, ACLs | External service the owner must run; UNKNOWN workspace support; two trust systems; does not bind to host identity in our DB | **Viable** as optional network layer; not the approval source |
| **Syncthing-style device IDs** (hash of public key, confirm out of band on both sides) | The right UX model: show a short fingerprint, owner confirms on both ends | Pattern only, no need for the program | Adopt the **idea**: derive a display fingerprint from the Ed25519 public key (e.g. SHA-256, grouped), require confirmation on the source and, for enrolment from a new workspace, a one-time pairing code printed by the workspace command and typed/confirmed on the owner's instance |

Recommendation: approval is a persisted per-peer state (`unapproved|approved|revoked`) separate from the registry's TOFU pin; gossip never upgrades it; move endpoints and the bundle receive path check it. Pairing code at enrolment prevents the "approved the wrong box on the LAN" race. Answers Owner Q1 in favour of fingerprint confirmation, global open-enrolment decision stays the owner's.

---

## 5. Workspace provisioning and install

Out of scope: creating the workspace. In scope: bring a running dev workspace up as an enrolled peer (requirements In Scope 1). Reachability depends on the remote-command-transport branch (Path A, kinds `stdio`/`command`/`sshconfig`) which is in flight on `sdd/remote-command-transport`.

| Option | Pros | Cons | Verdict |
|---|---|---|---|
| **Bootstrap script run through the existing remote transport** (`curl`-free: the source pushes a pinned binary or the script via the ssh/`work ssh` path; script installs, starts the service, prints a pairing code) | Minimal; matches "one command on the workspace plus one confirmation" (metric 5); works wherever the owner can already run a command; no new agent on the workspace | Ad hoc per OS/arch; binary acquisition and verification (checksum/signature of the released binary) is ours; start-as-service differs (systemd vs none in containers) | **Recommended** (small, idempotent shell script, shellcheck-gated by `make ready`) |
| **Ansible / pyinfra (repo already has `bootstrap/`, `bootstrap-pyinfra/`)** | Idempotent, inventory-driven, already the repo's idiom | Heavy prerequisites on a throwaway workspace (Python, SSH inventory); those playbooks provision the owner's dotfiles environment, not a service peer; the pyinfra tree is mid-migration | **Viable** only for long-lived workspaces; Not recommended as the default path |
| **cloud-init** | Fits VM-style workspaces at creation | Only runs at first boot of a workspace the owner creates, which is out of scope; unknown whether the workspace platform exposes user-data | **Not recommended** (could be documented as a snippet) |
| **Nix** | Reproducible | Not assumed on workspaces; large dependency | **Not recommended** |

Constraints to carry: do not copy Claude credentials or git keys (A-5); detect and report (`claude --version`, authenticated check, `git ls-remote` of the repo) as a preflight step; no company hostnames in the public script (placeholders). UNKNOWN: how a `work ssh` workspace exposes the federation port (Q6); if it does not, the peer channel itself needs a transport over the command wrapper (Feasibility Risk 4), which is a plan-phase design decision, not a buy decision.

---

## 6. State machine / workflow

States (requirements): prepare, transfer, import, start, confirm, fence, finalize, plus cancel/rollback. Requires persisted state on both hosts, idempotent steps, resumable after crash, one operator action to resume or roll back, bounded per-phase timeouts.

| Option | Pros | Cons | Verdict |
|---|---|---|---|
| **Hand-rolled persisted FSM in ent** (a `session_move` table: `move_id`, role, phase, epoch, peer id, bundle hash, last error class, timestamps; transitions as a table-driven function with compare-and-set on `(move_id, phase, epoch)`) | Uses the repo's persistence idiom and leaf-package rules (new `session/<concept>` leaf with `New(client, ...)` store, depguard row, Bazel `go_sources`); transitions are a small pure function testable by exhaustive enumeration and by failure injection at each boundary; no new runtime | We own correctness of crash recovery; must write the transition table carefully | **Recommended** |
| **looplab/fsm and similar in-memory FSM libraries** | Tidy transition declarations | In-memory: persistence, recovery and the epoch fence are the hard part and are not provided; adds a dependency for ~40 lines of table | Not recommended |
| **Temporal** | Durable execution, retries, timers, visibility | Requires running a Temporal cluster (or dev server) next to a single-binary localhost app; the two hosts would need a shared cluster or per-host workflows with cross-host signals, which re-creates the problem; a heavy operational dependency for a one-operator tool | Not recommended |
| **Small durable-workflow libraries (e.g. DBOS-style, `go-workflows`)** | Persisted steps | Each assumes its own storage layer and runtime model; UNKNOWN fit with ent/SQLite; the existing repo already has a workflow engine (`workflowengine`, status writes allow-listed per leaf-packages rule 7, INFERRED unrelated to cross-host moves) | Not recommended; do not conflate with the backlog workflow engine |

Design notes carried from requirements: source stays intact until target confirms; fence is `ArchivedAt` plus tombstone naming the target (current-state gap 6); epoch is monotonic per session and every cross-host call carries it; the tie-break on a partitioned confirm is "target holds the highest accepted epoch and an unconfirmed source stays active, never auto-archived by timeout" (a decision for the ADR); `noarchivedrevival` stays in force, and rollback unarchive goes through an annotated user-intent path.

---

## 7. Existing Claude session transfer tooling (as of 2026)

Findings from search (INFERRED: search-result summaries, primary docs not opened; verify before citing in an ADR). Primary doc to open next: https://code.claude.com/docs/en/claude-code-on-the-web.

- **Official, one-way, account-bound.** `claude --teleport` and `/teleport` pull a *cloud* session into the terminal; `claude --cloud` / "Continue in cloud" starts or sends work to Anthropic cloud. Requirements reported: claude.ai subscription auth (not API key/Bedrock/Vertex), clean git state, same repository, session branch pushed. A teleported copy forks. There is no official terminal-to-terminal or host-to-host transfer, so teleport does not substitute for this feature (the target must be a stapler-squad-managed tmux session, and auth mode may differ).
- **Remote Control** moves only access to a running session (control from phone/web), execution stays on the original machine; same limitation as architecture B.
- **`claude --resume <id>`** searches the current project then other projects on the machine; reportedly also accepts a path to a `.jsonl`. If that holds on the CLI version in use, it would loosen the dependence on `ClaudeProjectDirName(targetWorktree)`. UNKNOWN: needs a test on the real CLI (this is research Q8; also add as a startup self-test candidate).
- **Community export/import tools (unofficial, reverse-engineered):** `Dangelo123/claude-code-export-import`, `TomSOhm/claude-session-port` (single-session tar.gz, remaps home prefix), sync tools (`claude-sync`, `claude-code-sync`), `hopsesh`. They report: the project directory name derives from the cwd; the cwd is repeated on every JSONL line, so a faithful move rewrites both the directory name and the embedded paths; a sidecar `<session-id>/` directory holds subagent/workflow transcripts and must travel with the JSONL; the source session should be exited first because Claude flushes the transcript on exit.
- Upstream feature requests for session export/import exist (`anthropics/claude-code` #18645 reportedly closed as duplicate/not planned, #73639, #115250), so an official portable format should not be assumed.

Verdict by option:
- Depend on a community tool: **Not recommended** (unofficial, Python/slash-command, reverse-engineered format, adds a runtime dependency and a trust problem on a confidential payload).
- Use `--teleport`/cloud: **Not recommended** for this goal (cloud account, one-way, not peer-to-peer).
- Build our own copier informed by those findings: **Recommended**. Specifics from the findings that change requirements: (a) carry the sidecar directory, not just the `.jsonl`; (b) decide whether to rewrite embedded cwd/path strings or leave them (UNKNOWN whether Claude validates them; the coordinator's VERIFIED result covers only one CLI version and the directory rename); (c) stop or interrupt the source session before export so the file is flushed (aligns with A-3); (d) a version-pinned startup self-test and the handoff-summary fallback remain mandatory since the format is not a public contract.

---

## Overall build-vs-adopt

Adopt (already in the tree or stdlib): `crypto/ed25519`, `crypto/sha256`, `crypto/tls`, `klauspost/compress/zstd`, `archive/tar` or own manifest format, `go-git` fork, `os.Root`/`filepath.IsLocal` where the Go version allows, hostclaim identity and registry, `PushBranch`, ent, existing pause/`InstanceData`/handoff-summary code, remote-command-transport for reachability.

Build (thin, test-heavy): signing v2 with nonce and move epoch; chunked resumable bundle transfer with a hardened extractor; the `session_move` persisted FSM leaf; peer approval state and fingerprint/pairing UI; the Claude transcript copier and self-test; bootstrap script.

Do not adopt: Temporal, FSM libraries, rsync/restic/rclone/tus/Syncthing, Noise/WireGuard primitives, community Claude session tools, cloud teleport.

Optional adopt (owner choice, no design impact): an RFC 9421 library instead of bespoke v2 canonicalization (Viable, after a supply-chain check); mTLS pinning as defense-in-depth; Tailscale/Headscale as the owner's network layer.

Where an LLM-written implementation is riskiest and needs review beyond the author: the v2 canonical string and verifier (component 1), the extractor/transcript placement code (component 2), and the FSM's crash-recovery and epoch compare-and-set (component 6). Each should have enumerated negative tests, a fuzz target where input is attacker-influenced, and an independent security review before the flag leaves default-off.

## Open items surfaced

1. Go toolchain version for `os.Root` (check `tools/bzl/supported-go.txt`, `go.mod`).
2. Whether go-git (fork) can create/read bundles; otherwise a bundle fallback shells out, which conflicts with `prefer-go-git-over-subshells` and needs an owner exception.
3. Real-CLI test of `claude --resume <path>.jsonl`, embedded-cwd tolerance, and sidecar-directory necessity.
4. How a `work ssh` workspace exposes the federation port, or whether the peer channel must itself run over the command transport.
5. Supply-chain check (`depscore`) on any chosen RFC 9421 library before adoption.
