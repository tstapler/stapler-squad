# Session move across federated instances: architecture research

Date: 2026-12-10. Read-only research; nothing was executed (no tests, no CLI runs). Builds on `research/current-state.md` (cited as CS section N) and `requirements.md` (RQ).
Labels: VERIFIED = I opened the cited line(s) and the code says it. INFERRED = reasoned from verified facts. UNKNOWN = not found or not checked. "VERIFIED" never means "run".

## 0. Corrections and additions to the prior survey

1. **There is no seed mechanism at all (VERIFIED, answers RQ Q6 part 1).** `HostRegistry.Advertise` has exactly three non-test callers: the inbound handler (`server/auth/host_advertisement.go:44`), the responder-reply registration inside `SendAdvertisement` (`session/hostclaim/host_advertiser.go:132`), and a test fixture. `BroadcastOnce` only iterates `registry.Snapshot()` (`host_advertiser.go:~85-92`), so an instance with an empty registry never sends anything. `main.go:1530-1540` builds only *self* addresses (hostnames and LAN IPs plus `--remote-port`); `grep` for seed/peers/bootstrap flags in `main.go`, `session/hostclaim`, `docs/how-to` found none; the only federation switch is `--enable-federation` (`main.go:930`, `startSessionFederation` at `main.go:1585`). So a first contact today happens only if some other process POSTs a signed advertisement to a peer's `/internal/host-advertisement`. CS section 1 listed this as UNKNOWN; it is now "absent" (INFERRED from absence of callers; I did not read operator docs for an out-of-band tool).
2. **Peer dials cannot go through a local tunnel as built (VERIFIED).** Two guards block loopback: `isPlausiblePeerAddress` rejects `localhost` and loopback IPs at advertisement time (`host_registry.go:272-290`), and `guardPeerDial` rejects loopback at connect time (`server/services/federation/session_federation_dial.go:20-43`, only a test knob `federationAllowLoopbackDials` lifts it). A `work ssh -L`-style forward to `127.0.0.1:<port>` is therefore refused by design; the tunnel needs a first-class peer-address kind (section 2).
3. **Archive kills the process (VERIFIED).** `releaseArchivedProcesses` stops shells and kills the pane when a session is archived (`server/services/archived_session_reaper.go:~25-37`). So archive is a real stop plus the `noarchivedrevival` fence, not just a flag. `UnarchiveSession` only clears `archived_at` and does not start anything (`session_service_lifecycle.go:695-715`).
4. **A retention sweeper deletes archived sessions (VERIFIED existence).** `server/services/sessionretention` (`session_retention_sweeper.go:30-33`) deletes archived sessions after a window, with an existing "item hold" concept (`session_retention_item_hold.go`). A move tombstone, and a target's pending import, must be held or the fence disappears. I did not read the hold's API (UNKNOWN shape).
5. **Peer-exempt paths are an exact-match allow-list (VERIFIED, `server/middleware/auth.go:142-150`).** New move endpoints need exact entries there and nowhere else; the file says "matched exactly, not by prefix".

## 1. Research Open Question 6: seed addresses and a command/stdio tunnel

### 1.1 How a peer learns of another today
- Identity: Ed25519 `HostIdentity`, `host_<ULID>` (CS section 1; `session/hostclaim/host_identity.go`). Registry file `host_registry.json`, TOFU pin by first-seen key (`host_registry.go:25,205-262`).
- Self-addresses come from detected hostnames and LAN IPs (`main.go:1530-1538`). The federation HTTP client connects to `"https://"+addr+path` (`session_federation.go:173`) with a self-signed cert and `InsecureSkipVerify` (`host_advertiser.go:~50-55`).
- Seeding: absent (section 0.1). The advertisement reply is auto-registered on the sender (`host_advertiser.go:132`), so **one successful `SendAdvertisement(ctx, addr, record)` call pairs both directions' registries** (the receiver registers the sender via the handler, the sender registers the receiver from the reply). That primitive already exists; what is missing is a trigger.

### 1.2 Design: `peer add` as the seed, over a new address kind
- New operator command `ssq peer add (<host:port> | --via <remote-name>)` and an RPC behind it. It calls the existing `SendAdvertisement` once. No new gossip protocol.
- **Peer address kinds.** Today an address is a bare `host:port` string. Add a typed `PeerAddress{Kind: direct|tunnel, Host/Port | RemoteName}` held in a *local-only* annotation next to the registry entry. Tunnel addresses are never gossiped (they are meaningful only to the owner's instance, which holds the remote config), and are exempt from `isPlausiblePeerAddress`/`guardPeerDial` because they never resolve to an IP: the dial goes through the remote's transport instead.
- **Tunnel mechanics, kind `command`/`stdio` (INFERRED, builds on remote-command-transport Path A, ADR-001/006).** `cmdtransport.StartProcessConn(ctx, argv, opts)` already yields a `net.Conn` over a process (ADR-006 "Handshake ownership"). Two ways to reach `127.0.0.1:<remote-port>` on the workspace:
  - (a) For kind `stdio` (SSH over wrapper stdio): open an SSH client over the conn and use `ssh.Client.Dial("tcp","127.0.0.1:<port>")` (direct-tcpip). Needs the workspace sshd to allow TCP forwarding (UNKNOWN for a `work ssh`-style wrapper; Epic 0 spike did not cover it, CS section 4 item 8).
  - (b) Recommended, wrapper-agnostic: a tiny subcommand on the workspace binary, `stapler-squad peer-bridge`, that copies stdin/stdout to `127.0.0.1:<remote-port>`; the source runs `<wrapper> -- stapler-squad peer-bridge` via `StartProcessConn` and layers TLS on that conn. Works for kind `command` too (no SSH needed), at the cost of one process per peer connection. Because `StartProcessConn` lives in `session/cmdtransport` and `Transport` has no TCP-dial method today (`remoteregistry/transport.go`, ADR-006 Transport struct), add an optional `PeerConnDialer` capability to the registry's `Transport` (a new port, consumer-side in the new `peerhttp` kernel, section 4.1).
- **TLS identity must stop being InsecureSkipVerify for write traffic.** Both transports otherwise leave bundle confidentiality to "hope no MITM" (`host_advertiser.go` comment says TLS is transport-only). Recommendation: carry the peer's TLS leaf SHA-256 in the *signed* advertisement (additive field, versioned signing payload at `host_registry.go:99`) and pin it with `VerifyPeerCertificate`; the pairing flow (section 6.3) establishes it on first contact. Fallback if cert lifetime/rotation is unworkable: sealed-box the bundle to a key derived from the pinned Ed25519 identity. UNKNOWN: whether `server/tlscert` persists its CA across restarts (not opened); this decides rotation handling.
- **Reachability alternative with no new code:** the owner runs their own port forward and `peer add 127.0.0.1:<fwd>` fails today by design (section 0.2). Not a workaround.

### 1.3 Answer for the requirement
A fresh workspace needs: the binary running with `--enable-federation` and `--remote-port` reachable; the owner's instance runs `ssq peer add --via <remote-name>` (tunnel) or `peer add <host:port>` (direct). Both go through one `SendAdvertisement`. Seeding does not confer trust (section 6); trust is a separate approval.

## 2. Research Open Question 7: what is re-registered on session start

### 2.1 Where each thing is wired (all VERIFIED unless marked)
| Concern | Where it is established | Carried by a move? | On the target |
|---|---|---|---|
| MCP URL | `Instance.mcpServerURLProvider` atomic func (`session/instance/instance_actor_setters.go:31`), set by the service before relaunch (`session_service_lifecycle.go:121,165`; provider body `session_service_wiring.go:201-206`); `launch.resolveMCPServerURL` prefers the provider, else the persisted fallback `InstanceData.MCPServerURL` (`session/launch/mcp.go:100-108`; field at `session/domain/instance_data.go:213-215`) | No: drop `mcp_server_url` from the bundle | Import must call `SetMCPServerURLProvider` before the first launch (as the two resume handlers do) so the target's own URL is used |
| MCP credential | `claudeMCPConfigArgs` reads the **target's** local API token (`localtoken.FromConfigDir`, `mcp.go:156-168`) and a per-session proof from the process-wide provider (`SetMCPProofProvider`, `mcp.go:79`; wired `server/mcp_proofs_wiring.go:80`; the provider writes a proof file and returns `HeaderValue(uuid)`, `server/services/approvals/mcp_proof.go:68-80`). The config is a 0600 file `<configDir>/mcp/<uuid>.json` (`mcp.go:186-216`) | No. Never carry the token or proof | **No new credential protocol is needed (answers RQ Q7 second half):** a launch on Y mints Y's own from Y's own secrets. Y must call `Provider()` for the session UUID at launch, which `launch` already does. Cleanup of the source's proof/config files happens through the normal delete path (`mcp_proof.go:~96 RemoveFiles`), or retention |
| Permission hook (approvals) | Written into `<worktree>/.claude/settings.local.json` by `approvals.InjectHookConfig(rootDir, title, uuid)` (`server/services/approvals/approval_handler.go:957-1000`) from the session-create pipeline only (`server/services/sessioncreate/pipeline.go:322`), after `Start()` and the worktree exist. I found no other non-test caller of the singular `InjectHookConfig` in `server/` or `session/` (grep) | No. The file is also filtered out of commits as injected content (`session/git/injected_settings.go:24-33`) so it does not travel in git either | The import path is **not** the create pipeline, so it must re-run this step explicitly, with the hook base URL of Y (`hookApprovalURL()` reads `getHookBaseURLFn`, `approval_handler.go:~950`) |
| Stop/pre-tool/post-tool/prompt-submit hooks | `InjectHooksConfig` (`approvals/hook_injector.go`), receivers in `server/services/hookrecv` | No | Same re-injection point; I did not trace which of these are called at create (INFERRED same block) |
| Post-start listeners | `pipeline.go:~333-345`: `BacklogListener().WireToInstance`, summary listener, `StatusManager` + `StartController` | No | Must be re-run on Y after activation; today they live only in the create pipeline, a duplicated-logic risk (section 8) |
| Pending approvals | In-memory `approvalkit.ApprovalStore`, persisted to disk (`approvalkit/approval_store.go:355`), `GetBySession` and `CancelSession` exist (`:144,266`) | **No; refuse or drain** | Prepare fails if `GetBySession(session)` is non-empty (idle precondition, A-3), or the operator confirms "cancel N pending approvals"; S calls `CancelSession` as part of quiesce. Never replayed on Y |
| Approval rules (`approvalrule`) | ent table (CS section 2) | Not moved in v1 | Y uses its own rules (INFERRED host config); whether rules are per-session or global: UNKNOWN, check before deciding |
| tmux/process backend | `tmux_*`, `tymux_session_id`, backend field on Session | No | Y chooses its own backend via the `ProcessManager` seam (`instance.pm()`, CS section 3 item 8) |
| Backlog / PR links | `item_session`, `session_pr` rows on X's DB | Link carried as a deep link only | Leave the item on X (RQ Q4 default): Y stores `moved_from {host_id, backlog_item_id}`; `DeepLinkResolver` (`federation/deep_link_resolver.go`) already resolves host links. PR polling restarts on Y from `github_pr_*` URLs (INFERRED) |

### 2.2 Repo and worktree on a target without a clone
- Sessions come in four creation shapes (`instance.go:582`, `SessionTypeDirectory`, `NewWorktree`, `ExistingWorktree`, `NewProject`). For GitHub-URL sessions the pipeline resolves and **clones** with `GitHubResolver()` (`pipeline.go:182-206`), then records `ClonedRepoPath`, owner, repo, branch via `SetGitHubResolution`. That is the target recipe: import calls the same resolver with the bundle's `SourceRef`, then creates a worktree for the moved branch. `domain.WorkspaceKey(owner, repo, mainRepoPath, path)` (`instance_data.go:~11-22`) is the identity for "same repository" (`gh:owner/repo`, else `path:...`).
- Restart of a paused session already recreates the worktree via `gitManager.Setup()` and clears the Claude UUID because the path changed (`instance.go:1803-1812`). The move import must **not** go through that path blindly: it clears the conversation, which is exactly what the move wants to keep. The import therefore sets the worktree path first, places the transcript under `ClaudeProjectDirName(<that path>)` (`session/claudeproc/history_detector.go:143-154`: every non-alphanumeric byte becomes `-`), then starts with the UUID intact.
- For sessions with no GitHub identity (path-only repos), v1 refuses with a clear reason in `prepare` (INFERRED: no portable repo identity or remote URL; owner may want a mapped-path option later).
- Branch fetch: `PushBranch` = `git push -u origin <branch>` (`session/git/worktree_git.go:596-603`) on S, then fetch on T. UNKNOWN: whether `GitWorktree.Setup` can create a worktree for a branch that exists only on `origin/<branch>` of a fresh clone (`session/git/worktree.go`, I did not open `Setup`); `session/git/AGENTS.md` says fix the go-git fork rather than work around, so a gap here is a fork change, not a shell-out. Credentials in the remote URL must be stripped before the URL enters a bundle (secret rule).

### 2.3 Answer to RQ Q9 (handoff summary)
Generate the summary on S **always, best effort, bounded by a deadline, before the fence** (the generator is already an RPC, `summaryrpc/handoff_summary_service.go:71 TriggerHandoffSummary`, and the row survives session deletion, `schema/handoff_summary.go:10-24`). Include it in the bundle when ready; never block the commit on it. Reason: the transcript carry can fail silently only on T after S is already fenced, when S can no longer be asked (partition) and AI generation would race the fallback. Cost: one AI call per move; skip when the session has no conversation. Fallback is chosen on T by an explicit resume check, never by silence (RQ success metric 4).

## 3. Layering and leaf packages

Follow `.claude/rules/leaf-packages.md`: new concern, new leaf, one registration at the composition root.

```
session/domain/movespec        (stdlib only)  value types: MoveID, Phase, Manifest, ActivationGrant,
                                              OwnershipRecord, error sentinels, wire constants
session/movebundle   (leaf)    pure export/import: Build(ports) -> Bundle; Verify; Unpack. No network, no tmux.
                               imports: movespec, session/domain, session/claudeproc (ClaudeProjectDirName), stdlib
session/movestore    (leaf)    ent-backed store of session_move + session_ownership; embedded in
                               session.EntRepository per standards 1-4 (New(client, Ports{}) + initStores)
session/peertrust    (leaf)    trust levels and pairing codes, file-backed like host_registry.json
                               imports: stdlib, hostclaim (HostID type only; isolate row must list it) or strings
session/hostclaim    (existing leaf, extended) v2 request signing/verification + nonce cache (section 7)
server/services/peerhttp (leaf, extracted kernel) peer HTTP client: TLS pin, SSRF guard, PeerAddress dialers
                               (direct + tunnel). Moved out of federation, see 4.1. imports: hostclaim, log, stdlib
server/services/sessionmove (leaf) orchestrator + peer HTTP handlers + operator RPC (MoveSession, GetMove,
                               CancelMove, RollbackMove, ListMoves). imports: movespec, movebundle, peertrust,
                               peerhttp, hostclaim; all session/instance interaction through consumer-side ports
```
- **Dependency direction** (`server -> session -> config/pkg`): `sessionmove` is a handler leaf under `server/services`; `movebundle` and `movestore` are under `session`; `session` never imports `server`. The pure/impure split is the point: `movebundle` is testable with fixtures and has no clock, network or tmux, so most correctness tests need no remote.
- **Ports (consumer-side, passed as `Ports{}` per standard 3):** `SessionPort` (Quiesce, ExportRecord, ImportRecord, StartImported, Fence, Unfence), `GitPort` (CommitDirty, PushBranch, EnsureRepo, FetchAndWorktree), `TranscriptPort` (Locate, Place), `ApprovalPort` (CountPending, CancelAll), `SummaryPort`, `PeerClient`, `Store`, `Clock`. Adapters sit in a new `server/dependencies_sessionmove.go` (composition root, the one place naming concrete types; `server/dependencies.go` is already ~1000+ lines per ADR-006, so a new file, not an edit).
- **Siblings.** `sessionmove` must not import `server/services/federation` (a sibling leaf; `federation` stays read-only and in the `noarchivedrevival` list). The shared HTTP/dial code both need is extracted to `peerhttp` (4.1), not imported across.
- **Bazel/depguard.** Each new package needs an `isolate_<leaf>` row (strict allow-list covering every real non-test import), a `boundaries.txt` row, `scoping budget` rows, `go_sources` entries in both `data` lists (`go run ./tools/bzl/scandata -fix .`), `make gazelle`, `.cfgcaddy`-irrelevant. A new `session/` leaf with ent access adds the embedded-store test (`TestEntRepository_should_BuildEveryEmbeddedStore_...`) coverage automatically.
- **ent changes.** New tables only (additive), generated output not committed (project rule). `session_move(move_id PK, session_uuid, role, peer_host_id, state, epoch, bundle_sha256, bundle_bytes, intent_at, deadline_at, fallback_reason, last_error_class, created_at, updated_at)` and `session_ownership(session_uuid PK, owner_host_id, epoch, state, moved_to_host_id, tombstone_at)`. A `moves` audit view is a query over `session_move`. No column on the hub `Session` table. Both sides run both tables.

## 4. Seams and extractions the move forces

### 4.1 `peerhttp` kernel (Extract, then use from two leaves)
`PeerTLSTransport` and `federationTransport()` with `guardPeerDial` live in `server/services/federation` (`session_federation_dial.go`). The move leaf needs the same client plus the tunnel dialer plus cert pinning. Move them to `server/services/peerhttp` (git mv plus codemod, no lasting alias, one cluster per PR per the layout rules), re-point `federation`. Federation behaviour stays identical (existing tests unchanged); that is the regression gate.

### 4.2 Post-start wiring extraction
`pipeline.go:286-345` mixes "create worktree/Start" with "post-start wiring" (hook injection, backlog and summary listeners, status manager, controller). The target needs the second half without the first. Extract `WirePostStart(inst, rootDir)` (Extract Function in `sessioncreate`, called from the pipeline and from `sessionmove`'s `SessionPort` adapter). Without it the import path would copy ~60 lines and drift (the same class of bug that `fsops/settings_file_atomic_write.go` documents for concurrent settings writers).

### 4.3 Auth fence reuse
ADR-002 item 6 defines `requireAuthenticatedCaller(ctx)` in `server/services/remote` (`auth_fence.go`, new file under ADR-006). `sessionmove` cannot import that sibling leaf; extract the helper to a tiny `server/services/authfence` (or `server/middleware`-adjacent) used by both. This is a small prerequisite in the other branch's territory: coordinate, do not edit `remote*` from this project (another agent is on it).

## 5. Move state machine

### 5.1 Roles and durable state
S = source, T = target. Both persist `session_move` rows (same `move_id`, ULID minted on S) and `session_ownership`. Every transition is `write-then-act`: the row is committed durably before the side effect it authorises, so a crash re-reads its last state and re-drives idempotently.

### 5.2 Phases
| # | S state | Side effect | T state | Reversible? |
|---|---|---|---|---|
| 1 | `PREPARING` | S asks T `/prepare` (dry-run safe): trust level of S on T, flag on, claude present and authenticated (detect and report, A-5), claude version vs S, free disk vs bundle size, repo present or clonable, branch fetchable (`git ls-remote`), no pending approvals, no same-UUID non-archived session, no tmux name clash | `PREPARED` (soft reservation, TTL) | yes, nothing changed |
| 2 | `QUIESCING` | S: session marked `moving` (blocks automation starts), best-effort handoff summary, pause (commit dirty, kill pane, remove worktree; `instance.go:1429-1540`), `PushBranch`, `CancelSession` approvals | - | yes, via local resume (5.5) |
| 3 | `TRANSFERRING` | Chunked signed uploads of the bundle (7.4) | `RECEIVING` then `RECEIVED` after total-hash verify | yes, T discards |
| 4 | `IMPORT_REQUESTED` | S asks T to import | T: clone/fetch, worktree, `movebundle.Unpack`, place transcript under `ClaudeProjectDirName(newPath)`, create record **archived with `import_pending`** (see 6.2), run resume self-check, `WirePostStart` deferred | yes, `/abort` on T deletes the import |
| 5 | `IMPORTED` | T reports `IMPORTED{worktree_path, resume_ok}` | `IMPORTED` | yes (abort) |
| 6 | **`FENCED` (commit point)** | S durably writes `session_ownership{owner=T, epoch=e+1}`, archives the S record with tombstone `moved_to=T`, holds it from retention, **then** signs `ActivationGrant{move_id, session_uuid, from=S, to=T, epoch=e+1, bundle_sha256, nbf, exp}` | `IMPORTED` | **no (see 5.4)** |
| 7 | `ACTIVATING` | S sends `/activate{grant}` (idempotent, retried) | T verifies grant (S's pinned key, `to==self`, epoch, move row state `IMPORTED`, not aborted, not expired), clears archive and starts via the single annotated path (6.2), `WirePostStart`, returns `STARTED{mode: resumed|summary_fallback}` | no |
| 8 | `FINALIZED` | S records outcome, notification, deep link on tombstone | `ACTIVE`, ownership `epoch=e+1 owner=T` | - |
Terminal: `FINALIZED`, `ABORTED` (pre-commit), `ROLLED_BACK` (post-commit, with T attestation or forced), `FORCED_TAKEOVER`.

### 5.3 Idempotency, timeouts
- Every request carries `move_id` and a step name; the idempotency key is `sha256(move_id || step)`. The receiver stores the response for that key and replays it on a duplicate; a different body under a seen key is rejected (`409`). Chunk uploads key on `(move_id, index, chunk_sha256)`.
- Per-step deadlines (config, not constants; defaults INFERRED): prepare 30 s, quiesce bounded by pause's own timeouts, each chunk 60 s with resumable retry, import 5 min (clone dominates), activate 60 s. A step passing its deadline moves the row to a `*_TIMED_OUT` sub-state that raises the "stuck move" owner notification (RQ observability); it does not auto-advance past the commit point.
- Operator surface: `CancelMove` (pre-commit only), `RollbackMove` (5.4), `ResumeMove` (re-drive from persisted state).

### 5.4 Ownership lease/epoch, tie-break, partition behaviour
- Ownership is `(owner_host_id, epoch)`; epoch is a per-session monotone integer, bumped only at the commit point. The authority for "who may run this session" is the **highest epoch seen by any trusted party**; a host holding a lower epoch must be inactive.
- **Safety by ordering, not by consensus:** S fences (durable tombstone, pane already dead because archive kills it) *before* a grant can exist; T cannot start without a grant that S signed. So "both active" requires S to have signed a grant it did not fence for, which the order forbids. This is the answer to the two-generals confirm problem: the commit point is a single local durable write on S; T's acknowledgement is liveness, not safety.
- **Failure matrix:**
  - Link or T dies before step 6: S is still the owner. Auto-abort after the step deadline: S resumes locally (5.5), `/abort` sent best effort. T's stale `RECEIVED/IMPORTED` is GC'd on TTL; it is archived and inert.
  - S crashes after the tombstone, before `/activate` delivered: on boot S sees `FENCED` with an unacknowledged grant and re-sends `/activate`. Session is stopped on both sides meanwhile (liveness gap, safe).
  - T unreachable after the commit point: S cannot know whether T started. **Rollback is not allowed to infer**; allowed paths are (i) T later returns a signed `NEVER_STARTED{move_id}` attestation (T writes an abort-tombstone for that move id that makes any late `/activate` fail), then S rolls back to owner at epoch e+2; or (ii) operator `RollbackMove --force-takeover`: S unarchives, sets `owner=S, epoch=e+2`, the UI states the dual-run risk. On heal, T sees epoch e+2 > e+1 from a trusted peer and self-fences (stop, archive).
  - Concurrent forced takeovers at the same epoch (operator error): deterministic tie-break `(epoch, lexicographically smaller host_id wins)`, the loser self-fences on first contact. Counter `session_move_fence_conflict_total`.
- **Detective control (v1.1, optional):** add `owner_epoch` to the read-only federation snapshot so each side can notice a peer showing the same session active at a higher or equal epoch. Additive proto field on the existing session snapshot; tolerated by older peers.
- Partition during `TRANSFERRING`: resumable by chunk index; S stays owner throughout. Partition affects only liveness after step 6.

### 5.5 Source rollback pre-commit
Pre-commit abort resumes a session that the move paused. It is not archived, so `noarchivedrevival` is not violated, but the resume must still carry the archive check lexically; the new file goes in the analyzer's file set (6.2).

## 6. The fence, `noarchivedrevival`, trust

### 6.1 Fence on S
Archive plus tombstone: `ArchivedAt` set (archive already kills pane and shells, `archived_session_reaper.go`), `session_ownership.state=moved`, `moved_to_host_id`, and a **retention hold** so `sessionretention` never deletes it (extend `session_retention_item_hold.go`'s mechanism; UNKNOWN API). Every automated start path already checks `IsArchived()` (`.claude/rules/noarchivedrevival.md`, seven sites after PR #810), so S cannot be revived by health checker, driver, review poller or boot loop.

### 6.2 Fence on T and the single activation path
- T's imported record is created **archived** with `import_pending`, so the same guards protect T against automated start (health checker `recoverMissingSession`, boot start loop). INFERRED benefit: no need to audit every T-side automation; the analyzer already ratchets them. (Alternative, status `Paused`, relies on each automation skipping paused sessions: UNKNOWN, not verified.)
- Activation = clear archive plus start, in **one** function `sessionmove.activate` in `server/services/sessionmove/activate.go`. That file is added to the analyzer's file set (`tools/lint/noarchivedrevival`, rule file list) and its one `Start(false)` carries `//nolint:noarchivedrevival user-initiated move activation, grant verified`. The function takes an unexported-constructor `ActivationToken` value that only `ActivationGrant.Verify(...)` can produce, so no other caller can compile a revival (type-driven fence). Before the call it re-checks: ownership row says `owner==self && epoch==grant.epoch`, no live pane for the tmux name, move row `IMPORTED`, grant not expired, `move_id` not in the abort-tombstone set.
- **Durable operator intent.** A retry of `/activate` after a crash is a continuation of an operator action that is persisted (`intent_at` on the move row); the grant carries `exp` (default 24 h, configurable) so a grant cannot be used long afterwards.
- Source rollback with unarchive uses an explicit user-intent RPC; its file is likewise in the analyzer set with an annotation. `UnarchiveSession` (`session_service_lifecycle.go:695`) must refuse a session whose ownership row says `moved` unless the call is the move rollback path (otherwise a user clicking Unarchive on a tombstone yields dual-live).

### 6.3 Peer approval gate (trust levels)
Open enrolment stays for the read-only channel (`hostclaim/federation.go:78-80`); it does **not** authorize writes. New store `session/peertrust`, persisted like `host_registry.json`:
| Level | Meaning | Granted by |
|---|---|---|
| 0 `enrolled` | key pinned by TOFU; read-only federation only (today's behaviour) | automatic |
| 1 `send` | I may send move bundles to this peer | owner, on my instance |
| 2 `receive` | this peer may send me bundles and start requests | owner, on my instance |
Direction matters: S needs `send` for T and T needs `receive` for S, each approved on its own instance. A peer with level 0 gets `403` on all `/internal/session-move/*` before any body is read; counter `peer_approval_denied_total{reason}`.
- **Approval channel.** ADR-002 item 6's accepted residual says a bearer-token holder (including a prompt-injected agent) passes the "token or session" fence and cookie vs bearer cannot separate them. For a grant that lets a peer ship the owner's transcripts, that residual is too weak. Approve only through (a) a TTY CLI `stapler-squad peer approve <host_id> --fingerprint SHA256:...` (same trusted channel as `remote trust`, ADR-002 hand-edit rationale) or (b) a hand-edit of the trust file. The UI shows "pending approval" and the command to run; it cannot approve. Flags `session_move` and `peer_write_channel` are config-file only (ADR-002 item 7 pattern).
- **One-command onboarding (RQ success metric 5).** Pairing code: on the workspace, `stapler-squad peer pair-offer` prints a single-use 128-bit code (expires in minutes) and the host fingerprint. On the owner's machine `ssq peer pair <name-or-addr> --code <code>`: S sends its signed advertisement plus `HMAC(code, S_id||T_id||nonce)`; T verifies, approves S at level 2 automatically (the code is the explicit approval, typed by the owner), replies with its own `HMAC(code, T_id||S_id||nonce)` plus its TLS pin; S verifies and approves T at level 1 and pins the cert. A network attacker never learns the code (only HMACs of it) and cannot pair. Manual fingerprint confirmation is the fallback. This resolves RQ Q1's shared-secret option safely; the owner still decides.

## 7. Signing v2 (hostclaim)

### 7.1 What exists (VERIFIED)
v1 payload is `"peer-request\n"+method+"\n"+path+"\n"+timestamp` signed by Ed25519, three headers, 30 s skew, no body, no query, no nonce, no audience (`session/hostclaim/federation.go:62-100`). The terminal call signs only the path, so `?session=` is unsigned (CS section 1).

### 7.2 v2 design
- Payload: `"peer-request-v2\n" + method + "\n" + path + "\n" + canonical_query + "\n" + timestamp + "\n" + nonce + "\n" + audience_host_id + "\n" + sha256_hex(body)`. `canonical_query` = keys sorted, values percent-encoded, empty string when none. `audience_host_id` binds the request to the intended target so a captured request cannot be replayed to a third peer. Empty body hashes to the constant sha256 of the empty string.
- Headers: existing three plus `X-Peer-Sig-Version: 2`, `X-Peer-Nonce` (128-bit random, base64), `X-Peer-Body-SHA256`, `X-Peer-Audience`. The receiver recomputes the body hash from the bytes it read (bounded by `http.MaxBytesReader`; never trusts the header alone) and rejects a mismatch.
- **Versioning/downgrade.** Missing version header means v1. A path table maps each exempt peer path to its minimum version; read-only federation paths stay `min=1` (deployed peers keep working), every `/internal/session-move/*` path is `min=2` and a v1-signed request there is `426`-style rejected. New code verifying v2 lands in new files in `hostclaim`; `AuthorizePeerRequest` (v1) is untouched.
- **Nonce cache.** Bounded in-memory map keyed `(host_id, nonce)` with TTL = 2 x skew, size cap with oldest-eviction counted as a metric. Restart gap: remember the process start time and reject v2 requests whose timestamp precedes it, closing the replay window after a restart without persisting nonces. Defence in depth is the move idempotency key (5.3): a replayed `/prepare` or chunk is harmless, a replayed `/activate` needs a valid unexpired grant and the row state check.
- **Response authentication.** Because TLS is not CA-verified today, a forged "STARTED" or "IMPORTED" response is an attack on the commit logic. Responses to v2 requests carry `X-Peer-Resp-Sig` over `request_nonce || status || sha256(body)` by the responder's key; the client verifies before acting. With the TLS pin (1.2) this is belt and braces.
- **Large bodies.** Hashing needs the full body. Bundles go as chunks (default 4 MiB, configurable), each chunk a signed v2 POST carrying its own hash; the manifest (signed in the `begin` call) lists per-chunk and total sha256, total size and a hard cap (default 256 MiB, INFERRED vs the 50 MB expectation in RQ; owner may set). T verifies the total hash on `commit`. No streaming-signature scheme needed.
- Metrics/log hygiene: reason-bounded rejection counters (`bad_signature`, `replayed_nonce`, `body_mismatch`, `audience_mismatch`, `downgrade`, `untrusted`, `skew`); never log signatures, nonces' secrets or bodies.
- Bundle confidentiality at rest: staging dir 0700, files 0600 (transcript inherits the CLI's mode), staged bundles deleted on finalize/abort/TTL; transcripts never enter logs (RQ NFR).

## 8. Consistency requirements (stated as invariants)
- **I1 At-most-one-active:** at any instant at most one host has a live pane for a session UUID. Enforced by order (fence durable before grant, grant required for start), by T archived-until-activation, and by T's tmux-name/live-pane precondition. Verified by failure-injection tests that kill X, Y or the link at every state boundary (RQ metric 2/3).
- **I2 No loss:** until `FENCED`, S holds the full session, branch and worktree artifacts; after `FENCED`, S's data is archived, not deleted, and held from retention. Deletion of the source worktree/branch is a separate later explicit step.
- **I3 Single commit point:** the S-side durable write of ownership `epoch=e+1`; everything before is abortable, everything after is roll-forward (or a forced takeover with a higher epoch).
- **I4 Monotone epoch:** a host never accepts or acts on a lower epoch than it has recorded for the session; persisted, not in memory.
- **I5 Idempotent re-drive:** every step is safe to repeat after a crash at any point; verified by a test that crashes after each persisted state write.
- **I6 Bundle integrity:** transcript and record are accepted only if the signed manifest hash chain verifies; a mismatch aborts before import.
- **Not guaranteed (state plainly):** live agent turns and scrollback do not move (A-3); read-only federation lists may show both a tombstone and the new copy for up to one refresh interval (10 s poll, CS section 1); a transcript copy that Claude cannot resume degrades to the summary start and says so.

## 9. Event-Command-Policy table (EventStorming grammar)

| Domain Event | Policy trigger | Command | Actor / System |
|---|---|---|---|
| OperatorRequestedMove | caller passes auth fence and flags `session_move` and `peer_write_channel` are on | `PrepareMove` (creates `session_move` row on S) | Operator via UI/`ssq`; SessionMove service |
| PeerHandshakeRequested | v2 signature valid, audience matches, nonce unseen, trust level on T for S >= `receive` | `AcceptPrepare` (dry-run checks) | Target instance |
| PrepareFailed(reason) | any precondition fails (no trust, no auth, no repo, branch unfetchable, pending approvals) | `AbortMove` + owner notification with the reason | Source service |
| PrepareSucceeded | all checks green | `QuiesceSession` (summary, pause, push, cancel approvals) | Source service |
| SessionQuiesced | pane dead, work committed and pushed | `BuildBundle` (pure `movebundle`) | Source service |
| BundleBuilt | manifest signed | `UploadChunk(i)` repeat; `CommitUpload` | Source service |
| UploadCommitted | total sha256 verified on T | `ImportBundle` (clone/fetch, worktree, place transcript, create archived `import_pending` record) | Target service |
| ChunkTimedOut / LinkLost (pre-commit) | step deadline passed | `AbortMove` (S resumes locally, `/abort` best effort); stuck-move notification | Source recoverer |
| BundleImported(resume_ok?) | T reports IMPORTED | `CommitFence` (durable ownership epoch e+1, archive S, retention hold, sign grant) | Source service |
| OwnershipFenced | grant signed | `ActivateTarget(grant)` | Source service |
| ActivationRequested | grant verifies, ownership and move row state match, no live pane | `StartImported` (single annotated user-intent path, `WirePostStart`) | Target service |
| ImportedSessionStarted(mode) | claude process up | `ConfirmMove`; `FinalizeMove`; record audit, deep link on tombstone | Target then source |
| ResumeMissed (post-import self-check fails) | `--resume` cannot find conversation | `StartWithHandoffSummary`, flag `fallback_reason`, visible banner | Target service |
| ActivateTimedOut (post-commit) | no ack by deadline | retry `ActivateTarget`; escalate stuck-move notification; await operator | Source recoverer |
| OperatorRequestedRollback | operator choice | `RollbackPreCommit` or, post-commit, request `NEVER_STARTED` attestation, else `ForceTakeover(epoch e+2)` | Operator; source |
| HigherEpochObserved | trusted peer reports higher epoch for a session this host holds active | `SelfFence` (stop, archive, tombstone), `session_move_fence_conflict_total` | Reconciler on either host |
| ProcessRestarted | non-terminal `session_move` rows exist | `RecoverMove` per 5.4 matrix (never starts an archived session itself) | Recoverer on boot |
| PeerEnrolled (advertisement accepted) | open enrolment | none for moves (level 0 stays read-only) | HostRegistry |
| PairingCodeRedeemed | HMAC and expiry verify | `ApprovePeer(level)` and pin TLS fingerprint | Peertrust, after owner typed the code |
| PeerApprovalRequested (UI) | none | UI shows the TTY command; only `peer approve` or hand-edit grants | Operator terminal |

Policies the table makes explicit: no automation may call `StartImported`; only the grant path may; and the retention sweeper treats `moved` tombstones and `import_pending` records as held.

## 10. Tech-debt disposition per hub

| Hub | Disposition | Why, and what exactly |
|---|---|---|
| `session` (about 9.5k top-level lines, being split, per CLAUDE.md package-layout section) | **Isolate via seam** | All new logic goes in `session/movebundle`, `session/movestore`, `session/peertrust`, `session/domain/movespec`. Touch the hub only for the embedded `initStores()` registration, and reuse existing `Pause`, `PushBranch`, `Storage.Create(InstanceData)`. No refactor-first: nothing in the move path requires splitting `session` further. |
| `server/services` (about 42.6k top-level lines) | **Isolate via seam, with two small refactor-first prerequisites** | New leaf `sessionmove`. Prerequisite 1: extract `WirePostStart` from `sessioncreate/pipeline.go` (4.2) so import reuses, not copies, the wiring. Prerequisite 2: extract `peerhttp` from `federation` (4.1) and the auth fence helper (4.3). Everything else (RPC handler, peer handlers) is new files in the leaf; `UnarchiveSession` gets one guard line for tombstones. `server/dependencies.go` and `main.go` get append-only registrations in new files (`dependencies_sessionmove.go`, one call beside `startSessionFederation` at `main.go:1585`). |
| `session/hostclaim` (small leaf, 17 files) | **Extend as-is** | Add `peer_request_v2.go` and `nonce_cache.go`; add the TLS-pin field to the advertisement via a versioned signing payload. No restructuring. Keep v1 verbatim. Mutation-check the downgrade rule. |
| `server/middleware/auth.go` | **Extend as-is** | Add exact paths to `exemptPeerPaths` (`:142-150`); no prefix. |
| `noarchivedrevival` analyzer file set | **Extend as-is** | Add `server/services/sessionmove/activate.go` and the rollback file to the in-scope list (the rule document lists the files). |

## 11. Risks and open items for the next phases
1. **Transcript portability** (RQ Q8, not in this task): cwd embedded in JSONL vs directory name; version-pinned self-check on T before the commit point is the mitigation. UNKNOWN until run on the real CLI.
2. **`Setup` for origin-only branch** and credential handling for the fetch (section 2.2): decides whether `prepare` can promise fetchability.
3. **TLS pin vs cert rotation** (1.2): read `server/tlscert` before choosing pin vs sealed box.
4. **Retention hold API** (6.1): read `session_retention_item_hold.go` before the plan fixes the field.
5. **Tunnel**: (a) SSH direct-tcpip needs forwarding allowed on the workspace sshd; (b) `peer-bridge` needs a new subcommand and one process per connection. Pick in the plan after reading the `remote-command-transport` spike outputs and checking `peer-bridge` cost.
6. **Coordination:** `peerhttp` extraction touches `server/services/federation`; `authfence` extraction touches `server/services/remote`, which the other agent is editing on `sdd/remote-command-transport`. Sequence after that merge or agree the extraction point.
7. **Approval-rule scope** (2.1) and **health-checker behaviour on paused sessions** (6.2 alternative) are UNKNOWN; neither blocks the recommended design.
