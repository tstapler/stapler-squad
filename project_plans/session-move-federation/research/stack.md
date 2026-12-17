# Stack research: session-move-federation

Date: 2026-12-10. Read-only survey of the repo; nothing was executed. VERIFIED = I opened the cited line. INFERRED = reasoned from it. UNKNOWN = not found.

## Bottom line

No new module dependency is needed (INFERRED from the survey below). Every piece has an in-tree precedent; new code lands in new leaf packages.

## 1. Signed, body-covering, replay-protected peer POST

Current scheme (VERIFIED, `session/hostclaim/federation.go:57-100`): three headers, Ed25519 signature over `"peer-request\n" + method + "\n" + path + "\n" + timestamp` (`peerRequestPayload`, line 62-64), skew window `peerRequestMaxSkew = 30s` (line 59). No body, no query, no nonce. Verification goes through `HostRegistry.AuthorizePeerRequest`, which proves "enrolled key", not "operator approved".

Recommendation (INFERRED design, all stdlib plus existing deps):
- **Versioned payload.** Add `peer-request-v2\n` prefix plus `method\npath\nrawquery\ntimestamp\nnonce\nsha256(body)\nkey-id-of-target`. The v1 prefix keeps deployed GET peers working (requirements Rabbit Hole "signing scheme upgrade"). The domain-separation string already in v1 shows the pattern. Include the target host id in the payload so a captured request cannot be redirected to another peer.
- **Primitives.** `crypto/ed25519` (already used by `HostIdentity`, `session/hostclaim/host_identity.go:20-30`), `crypto/sha256`, `crypto/rand` for a 128-bit nonce. `golang.org/x/crypto v0.56.0` (go.mod:219) is present but nothing here needs it beyond stdlib.
- **Replay protection.** Timestamp skew (keep 30 s) plus a nonce cache keyed `(host id, nonce)` held for 2x skew; an in-memory TTL map is enough for single-process receivers, and a state-changing move step additionally gets durable idempotency from its `(move_id, step)` key. Precedent for a durable request ledger: ent `WebhookRequestLedger` (`session/ent/schema/webhook_request_ledger.go:11-30`: request_id plus keyed fingerprint, written in the same transaction as the mutation). Reuse that shape for move steps rather than a new mechanism.
- **Body hashing without buffering.** A signed `sha256(body)` header forces the receiver to hash while streaming (`io.TeeReader` into `sha256.New()`), and reject on mismatch after the stream ends; do not apply the effect (commit the import) until the hash verifies. For chunked upload (section 2) each chunk request carries its own body hash, and a final `commit` request carries the whole-bundle hash.
- **Confidentiality.** Transport TLS is self-signed with `InsecureSkipVerify` and app-layer identity (current-state section 1), which does not authenticate the server to the client at the TLS layer. A confidential bundle therefore needs the client to pin the peer's cert or key: INFERRED options are (a) pin the TLS cert fingerprint recorded at approval time (TOFU already exists in `host_registry.go`), (b) end-to-end encrypt the bundle to the target's key. Option (a) is simplest and needs no dependency. Option (b) would need X25519 and an AEAD: `golang.org/x/crypto/chacha20poly1305` and `crypto/ecdh` (stdlib) are available but add design surface; defer unless the transport cannot be pinned (e.g. over a command-wrapper tunnel, where the tunnel provides confidentiality).
- **Rejected:** mTLS with per-peer client certs (a second PKI parallel to the Ed25519 host identity); JWT/PASETO libraries (new deps, no benefit over a detached signature we already have); HTTP Message Signatures RFC 9421 (no library in go.mod, and the three-header scheme is already in use).

## 2. Bundle format and transfer

- **Container.** Stdlib `archive/tar` is not imported anywhere in `server/ session/ pkg/` today (grep returned nothing: UNKNOWN whether used elsewhere in tools/), so there is no tar precedent to follow, but it is stdlib. `github.com/klauspost/compress v1.20.3` is already a direct dependency (go.mod:37) and `zstd` is already imported (`server/middleware/gzip.go:12`). So **tar + zstd** costs no new module.
- **Layout (INFERRED).** `manifest.json` first (format version, move_id, source/target host ids, sha256 and size per member, Claude CLI version, transcript path encoding), then members: `instance.json` (a `domain.InstanceData`, VERIFIED to be the serializable full-instance DTO: `session/domain/instance_data.go`), `handoff_summary.json`, `transcript.jsonl`, optional `scrollback.jsonl`. Branch content is **not** in the bundle (section 4). Manifest first lets the receiver reject by version or size before reading the rest.
- **Streaming.** Producer: `tar.Writer` over `zstd.Encoder` over an `io.Pipe` or temp file; the transcript is copied with `io.Copy`, never `os.ReadFile`. Consumer: `zstd.NewReader` with `WithDecoderMaxMemory`, `tar.Reader`, each member through `io.LimitReader(size from manifest)` into a temp file under the destination directory, then `fsync`, hash check, `rename`. The repo has an atomic-write kernel: `server/services/fsops` (`file_atomic_test.go` exercises `AtomicReplace`; VERIFIED present, API not read: UNKNOWN whether it accepts an `io.Reader`). Decompression bombs: cap decoded bytes per member and in total (not just the compressed size).
- **Size caps.** Requirement says up to ~50 MB typical. Enforce a compressed cap (config knob, default INFERRED ~256 MB) and a decoded cap; connect-go reads are capped by `WithReadMaxBytes` (`server/files_recon_chain_test.go:47,102` shows both a capped and an uncapped chain), so the bundle upload should be a plain HTTP `POST` handler under `/internal/...` beside `session-federation`, not a unary Connect RPC, so large bodies do not hit the RPC read limit and so the signed-header scheme (not Connect interceptors) applies.
- **Chunked / resumable upload.** Do not adopt the tus protocol (no module in go.mod; a protocol spec with its own state). Use a small stateful scheme: `POST /internal/session-move/{move_id}/chunk?offset=N` with `Content-Length`, per-chunk sha256 in the signed payload, receiver appends to `<dir>/<move_id>.part` only if `offset == current size` (otherwise returns the current size so the sender resumes), then `POST .../commit` with the whole-bundle sha256. Offsets make every chunk idempotent. Chunk size INFERRED 4-8 MiB. Rejected alternatives: one monolithic POST (no resume), HTTP `Range` PUT (needs custom semantics on both ends anyway), rsync/scp over SSH (needs an SSH remote and bypasses the signed channel).
- **Hash.** SHA-256 (`crypto/sha256`) end to end; BLAKE3 would be a new dependency for no gain at these sizes.

## 3. Transcript copy and `ClaudeProjectDirName`

- `ClaudeProjectDirName` is at `session/claudeproc/history_detector.go:143-157` (VERIFIED): every byte that is not `[A-Za-z0-9]` becomes `-`. It is lossy (two different paths can encode identically, and the target dir name carries no trace of the source path).
- Target placement: `~/.claude/projects/<ClaudeProjectDirName(targetWorktreePath)>/<uuid>.jsonl`, mode 0600, directory 0700 (INFERRED from the requirement "inherits transcript file mode"). The home dir comes from the existing helper that `DetectByPath` uses (`history_detector.go:~160`; not re-read).
- **Import order matters:** the target worktree path must be known (worktree created) before the transcript is placed. The move state machine therefore runs `fetch branch -> create worktree -> place transcript -> start`.
- Transcript embeds cwd strings (requirements Rabbit Holes; coordinator VERIFIED one CLI version tolerates a renamed project dir). The code is the stdlib only: no rewrite is done in v1; a startup self-test that places a tiny synthetic transcript and runs `claude --resume` is a design item for the plan, not a library.
- Fallback path reuses `HandoffSummary` (ent `schema/handoff_summary.go`, VERIFIED to survive session deletion per current-state) and the ADR-001 restart-with-summary flow.
- Existing precedent for the stale-UUID clearing on a missed `--resume`: `session/instance/instance_claude.go:20-50` (current-state section 3.3). The move must set an explicit "fallback used" marker instead of letting this silent clear happen (success metric 4).

## 4. Branch transport via `session/git`

- Policy (`session/git/AGENTS.md:6-20`, VERIFIED): implemented on go-git (fork `tstapler/go-git` pinned at `v5.19.3-ssq.7`, `go.mod:232`), match git's behaviour, **fix the fork rather than work around it, never shell out to `git` except in tests as an oracle**. So the feature may not shell out to `git bundle`/`git push` as a fallback.
- API: `GitWorktree.PushBranch()` (`session/git/worktree_git.go:596-603`) wraps `pushSetUpstream` -> `gitBackend().Push(ctx, loc, backend.PushRequest{Remote: "origin", Branch, SetUpstream: true})` (`worktree_git.go:152-159`), fixed 60 s timeout. The backend interface also has `Fetch` (`session/git/backend/routed_methods.go:218`, `backend.go:93` for `Push`); `FetchRequest` fields were not read (UNKNOWN whether it can fetch a specific refspec with auth).
- Needs for the move that the existing API does not give (INFERRED): a push with a caller-supplied context/timeout (60 s is fixed), force-with-lease vs create-only semantics (a move must not force-push over a diverged remote branch), and reporting "push impossible" distinctly from transient failure so `prepare` fails early.
- Credentials: go-git auth against `origin` uses whatever the backend wires today (not traced: UNKNOWN). A-5 says the target already has credentials; `prepare` should do a `ls-remote`-equivalent reachability check on the target (go-git remote `List`) instead of discovering a missing key at fetch time.
- **Host-to-host git bundle** (A-8 fallback): go-git has no `git bundle` format writer/reader in the upstream module (INFERRED from memory of go-git's feature table, not verified here). Producing a packfile by hand via `plumbing/packfile` encoders is possible but is exactly the "re-implement git in this package" the AGENTS policy forbids; it would be a fork change (new `ssq/v5` tag, `README-SSQ.md`, `docs/how-to/roll-back-go-git-fork.md`, steps at `AGENTS.md:44-55`). Treat as a deferred owner decision (Open Question 2), not a v1 dependency.
- Rejected: `git` CLI shell-out (policy); `go-git` `Repository.Push` called directly from the new leaf (bypasses the backend router and its telemetry; use the backend).

## 5. ent schema additions and migrations

- Migration mechanism (VERIFIED, `session/ent_repository.go:205-222`): automatic `client.Schema.Create` at startup, serialized by `dbpool.EntSchemaCreateMu`. There are no versioned migration files for additive changes; an additive table or nullable column is created on next start. One-time data corrections are handled by explicit startup code (the `workflowEnabledColumnAlreadyExisted` pattern at `ent_repository.go:~230`), which a move does not need.
- Generate command (project CLAUDE.md, VERIFIED): `go run -mod=mod entgo.io/ent/cmd/ent generate --feature sql/upsert ./session/ent/schema`; generated output is not committed, only `session/ent/schema/*.go`.
- Additions (INFERRED design): new table `SessionMove` (move_id ULID, session uuid, role source|target, peer host id, phase, epoch, bundle sha256, size, fallback_reason, error class, timestamps) as the durable state machine and audit record; a tombstone as either nullable fields on `Session` (`moved_to_host`, `moved_at`, `moved_move_id`) or a separate `SessionMoveTombstone`. Prefer nullable columns on `Session` for the fence read (no join on the hot list path) plus the `SessionMove` row for history. Mirror precedent: `session_pr_tombstone.go` and `webhook_request_ledger.go`.
- Leaf rules (`.claude/rules/leaf-packages.md`, VERIFIED): the store is its own leaf type built by `New(client, ...)`, embedded by `session.EntRepository`, built in `initStores()` on every constructor path; ports are consumer-side `Ports{}`; depguard `isolate_<leaf>` row plus `boundaries.txt` row; `go run ./tools/bzl/scoping budget` clean; Bazel `go_sources` via `go run ./tools/bzl/scandata -fix .` then `make gazelle`. DTOs go in `session/domain` (no lasting type aliases).
- `noarchivedrevival` and Session status writes: archiving the source writes an `archived_at`; any new `Start`/revive on the target must carry the escape-hatch comment or live in a new guarded file (`.claude/rules/noarchivedrevival.md`).

## 6. Proto and ConnectRPC; `ssq` CLI

- Modules (go.mod, VERIFIED): `connectrpc.com/connect v1.20.0`, `connectrpc.com/otelconnect v0.8.0`, `google.golang.org/protobuf v1.36.12`. Generation: `make proto-gen` (project CLAUDE.md); protos live in `proto/session/v1/` (list above includes `remote.proto`, `handoff_summary.proto`, `session.proto`; no `move.proto` yet).
- Plan: a new `proto/session/v1/session_move.proto` with `SessionMoveService` (`StartMove`, `GetMove`, `ListMoves`, `CancelMove`/`RollbackMove`, `DryRunMove`) and a new feature registry row (`make registry-generate`, `tested:true` + testIds needed per MEMORY.md). New service file means a new handler leaf (`server/services/sessionmove`) registered in `server/server.go` and `server/dependencies.go`. The peer-to-peer bundle/chunk endpoints are plain HTTP (section 2), not part of the proto service.
- `ssq` CLI (VERIFIED, `internal/ssqcli/spec.go:1-40`): commands are generated at runtime from `protoregistry.GlobalFiles` for every **unary** RPC in package `session.v1`; streaming RPCs are omitted. Consequences: the move RPCs appear in `ssq` automatically as `ssq session-move start ...` if they are unary; a progress stream must be a poll (`GetMove`) for the CLI, optionally a streaming variant for the UI. Per-field flags come from the input message descriptor, so keep request messages flat and scalar-friendly.
- `protobreaking` check exists (`tools/ci/protobreaking/main.go`): new messages are additive and safe.
- UI: `web-app/` generated TS client path was not traced (UNKNOWN); follow "New API Endpoints" in project CLAUDE.md.

## 7. Feature flags

- Mechanism (VERIFIED, `server/services/featureflags/registry.go:16-26`): `featureflags.Spec{Name, Description, Default, Scopes, ConfigOnly}`. `ConfigOnly: true` means `UpdateFeatureFlag` refuses it, so no listener caller can flip it. That matches the requirement that `session_move` and `peer_write_channel` be config-file only, default off.
- A leaf declares its own Spec and the composition root appends it (comment at `server/services/flagsvc/feature_flag_specs.go:11-13`). Name constants live in `featureflags/feature_flag_names.go` (file exists; names not read).
- UNKNOWN: how a `ConfigOnly` flag is read from the config file (which struct field in `config/`); check before the plan so the flag is wired like the existing ones (grep `ConfigOnly: true` for a worked example).

## 8. Metrics and logging

- OpenTelemetry metrics, not Prometheus: go.mod has `go.opentelemetry.io/otel v1.46.0`, `otel/metric v1.46.0`, `otel/sdk/metric v1.46.0`, OTLP metric exporter (lines 54-58, 214). Existing instrument files to copy the pattern from: `server/listener_metrics.go`, `server/auth/metrics.go`, `session/scrollfwd/metrics.go`, `server/services/internal/streammetrics/must.go` (VERIFIED present; contents not read). The required `session_move_*` counters and histograms (requirements "Observability") become a `metrics.go` in the new leaf with a bounded `phase`/`outcome`/`reason` label set.
- Logging: `slog` JSON lines (project CLAUDE.md). Never log transcript bytes, signatures or tokens (requirements).

## 9. Dependencies summary

| Need | Choice | Version | New? |
|---|---|---|---|
| Signatures | stdlib `crypto/ed25519`, `crypto/sha256`, `crypto/rand` | Go 1.26.6 | no |
| Container + compression | stdlib `archive/tar`, `github.com/klauspost/compress/zstd` | v1.20.3 | no (already direct) |
| IDs | `github.com/oklog/ulid/v2` (move_id), `github.com/google/uuid` | v2.1.2, v1.6.0 | no |
| RPC | `connectrpc.com/connect`, `google.golang.org/protobuf` | v1.20.0, v1.36.12 | no |
| DB | `entgo.io/ent` | v0.14.5 | no |
| Git | `github.com/go-git/go-git/v5` via the `tstapler/go-git` replace | v5.19.3-ssq.7 | no |
| Metrics | `go.opentelemetry.io/otel/metric` | v1.46.0 | no |
| CLI | existing `internal/ssqcli` (descriptor-driven), `spf13/cobra` | v1.10.2 | no |
| Optional E2E encryption | `golang.org/x/crypto/chacha20poly1305`, stdlib `crypto/ecdh` | x/crypto v0.56.0 | no (deferred) |

## 10. Alternatives rejected (consolidated)

- tus resumable-upload protocol or a library: new dependency plus protocol state; offset-append chunks are simpler and sufficient.
- JWT/PASETO/RFC 9421 libraries: Ed25519 detached signature already deployed.
- mTLS per-peer client certs: parallel PKI.
- `git` CLI or `git bundle` shell-out: forbidden by `session/git/AGENTS.md:19`.
- Putting the bundle through a unary Connect RPC: read-size limits and no streaming for the `ssq` CLI.
- BLAKE3, zip, gzip-only: no benefit over sha256/tar/zstd already in tree.
- Separate migration tool (goose/atlas versioned): the repo relies on `Schema.Create` auto-migrate and the changes are additive.

## 11. Open items for the plan

1. Confirm `fsops` atomic write accepts a stream (UNKNOWN).
2. Confirm go-git `FetchRequest` can fetch a named branch with the auth the backend uses (UNKNOWN), and what credentials the target's backend wires.
3. How a `ConfigOnly` flag is sourced from config (UNKNOWN).
4. Whether go-git (fork) can produce/consume a bundle for the no-origin case (INFERRED no); owner decision per Open Question 2.
5. Decide TLS-pin vs E2E-encrypt for bundle confidentiality given the self-signed `InsecureSkipVerify` transport.
