# ADR-002: `peer-request-v2` signs method, path, query, body hash, nonce and audience; move traffic is pinned to the peer's TLS leaf

**Status**: Proposed (pin vs sealed box is gated by spike SP-3, Story 0.3)
**Date**: 2026-12-10
**Related**: ADR-001 (trust), ADR-003 (state machine), `research/stack.md` 1, `research/pitfalls.md` T-2, T-3, T-5, D-3, `research/build-vs-buy.md` 1.

## Context

The deployed signature is Ed25519 over `"peer-request\n" + method + "\n" + path + "\n" + timestamp` with a 30 s skew window (`session/hostclaim/federation.go:57-100`). It covers no body, no query, no audience and no nonce, so a captured request can be replayed to the same or another peer within 30 s, and the terminal call's `?session=` is unsigned (`session_federation_terminal.go:110-115`). Peer TLS is self-signed with `InsecureSkipVerify`; identity is app-layer only (`host_advertiser.go:64`). A transcript-bearing bundle therefore has no confidentiality against a LAN attacker, and a forged response (`IMPORTED`, `STARTED`) could drive the commit logic. Deployed read-only peers must keep working.

## Decision

1. **Versioned payload, v1 untouched.** `peer-request-v2\n` + method + `\n` + path + `\n` + canonical query + `\n` + timestamp + `\n` + nonce + `\n` + audience host id + `\n` + `sha256_hex(body)`. Canonical query: keys sorted, values percent-encoded, empty when none. Fixed field order with newline delimiters and a domain-separation prefix so a v1 signature or any other signature by the same key cannot be reinterpreted. Headers: the existing three plus `X-Peer-Sig-Version: 2`, `X-Peer-Nonce` (128-bit random, base64), `X-Peer-Body-SHA256`, `X-Peer-Audience`. Missing version header means v1. New code lives in new files in `session/hostclaim` (`peer_request_v2.go`, `nonce_cache.go`); `AuthorizePeerRequest` is not modified.
2. **Receiver rules (two stages).** Stage 1 verifies the signature over the header-claimed `X-Peer-Body-SHA256`, the audience, version and skew, and does a read-only nonce `Peek`; it reads no body. After the trust gate (ADR-001) the nonce is `Commit`ted and the handler drains the body through a `BodyVerifier` (bounded by `http.MaxBytesReader`, hashing while streaming, never trusting the header) that returns `body_mismatch` at EOF; no effect is committed before the hash verifies. Reject in this order: skew (stage 1 checks it with the signature), audience mismatch, replayed nonce (`Peek`), then unapproved peers (trust gate), then `body_mismatch` at EOF.
3. **Downgrade table.** `SigVersionPolicy` maps each peer path to a minimum version: read-only federation paths `1`, every `/internal/session-move/*` path and `/internal/peer-pair` `2`. A v1 signature on a v2 path returns `426` with reason `downgrade`. Mutation test: remove the rule, see the test fail.
4. **Replay defence.** Timestamp skew stays 30 s as a coarse filter; the real defence is a bounded in-memory `NonceCache` keyed `(host_id, nonce)` with TTL 2x skew, a per-host quota (one host evicts only its own entries) and oldest-eviction counted as a metric, committed only after the trust gate so an enrolled but unapproved key cannot flush legitimate nonces; a receiver rejects any v2 request stamped before its own process start (closes the restart gap without persisting nonces). State-changing steps are additionally idempotent on `(move_id, step)` through the ledger (`WebhookRequestLedger` shape), so a replay inside the window is a no-op, and `/activate` also needs a valid unexpired grant plus the row state check. Clock skew beyond the window is reported as `skew` ("check the clock on <peer>"), not "bad signature"; correctness never depends on wall clocks (ordering is by `move_id`, step and epoch).
4a. **Grant lifetime.** The `ActivationGrant` (ADR-003) has a 15 min TTL (config `move_settings.grant_ttl_seconds`). The source enforces it against **its own monotonic clock**: a grant whose monotonic age exceeds the TTL is never sent, and `ResumeMove` re-signs a new one with the same `move_id` and epoch. The target's wall-clock comparison of `exp` is defence in depth with the 30 s skew allowance; a target clock error can at worst cause a spurious `grant_expired` that `ResumeMove` clears, and is never a safety input.
5. **Response authentication.** Responses to v2 requests carry `X-Peer-Resp-Sig` over `request_nonce || status || sha256(body)` by the responder's key; the client verifies before acting.
6. **Chunked upload.** Bundles travel as chunks (default 4 MiB, configurable); each chunk is a signed v2 POST whose canonical query carries `move_id` and `offset` (covered by the signature) and whose body hash covers the chunk; the manifest in `prepare` lists per-chunk and total hashes and a hard cap (default 256 MiB compressed, 1 GiB decoded); the total hash is verified at `commit` before any import.
7. **Confidentiality: pin the TLS leaf.** The peer's TLS leaf SPKI SHA-256 (`TLSPin`) is carried in its signed advertisement (additive field under a versioned signing payload) and stored at pairing (ADR-001/007). Move traffic verifies it in `VerifyPeerCertificate`, so a wrong host fails the handshake before any body is sent; POSTs refuse redirects (`CheckRedirect` returns an error). `InsecureSkipVerify` stays for existing gossip paths and is not changed by this project. Move target addresses must be ones advertised by the target itself (signed by its key), never learned via third-party re-gossip.
8. **Fallback gate (SP-3).** If the leaf cert rotates and the CA is not persisted so that pins would break on each restart, pin the CA SPKI instead; if neither is stable, seal the bundle to a target-published X25519 key (`crypto/ecdh` plus `golang.org/x/crypto/chacha20poly1305`, both already available) and keep v2 signing for integrity. Over a `peer-bridge` tunnel the TLS session is end to end (the bridge copies raw bytes), so the pin still holds (ADR-007).
9. **Terminal GET** adopts v2 for v2-capable peers so `?session=` is signed (Story 10.4); older peers still get v1.
10. **Implementation hygiene.** Stdlib `crypto/ed25519`, `crypto/sha256`, `crypto/rand`; constant-time compares for any MAC; golden vectors and a fuzz target on the canonicalizer; negative tests for tamper of body, query, path, method, audience, nonce, version; never log signatures, nonces or bodies; do not reuse the host identity key for anything but domain-tagged messages (`peer-request-v2`, `ssq-move-grant-v1`).

## Alternatives considered

| Alternative | Why rejected |
|---|---|
| RFC 9421 HTTP Message Signatures library (`yaronf/httpsign` and similar) | Viable (build-vs-buy 1a) but single-maintainer dependencies, canonicalization traps through wrappers, no interoperability value in one codebase; kept only as an optional test oracle |
| mTLS with per-peer client certs as the only mechanism | A second PKI beside the Ed25519 identity; authenticates the connection not the request; not backward compatible with v1 peers without a second listener |
| Tailscale/WireGuard/Noise as the channel | Hard external dependency, unknown workspace support, does not give per-request or per-move audit; allowed as an owner-chosen network layer beneath v2 |
| Timestamp-only replay protection | 30 s window is exactly the current weakness |
| Sealed box to a target key as the primary mechanism | More design surface (key publication, rotation) for no gain if the pin works; retained as the SP-3 fallback |
| Modify v1 in place | Breaks deployed read-only peers |

## Consequences

- Positive: tamper, replay, redirection and downgrade are rejected with bounded reason labels; transcripts are not exposed to a LAN MITM.
- Negative: bespoke crypto is the category where generated code goes wrong; mitigated by golden vectors, fuzzing, negative suites and an independent security review before enablement.
- Memory: the nonce cache is bounded; eviction is a metric, not a silent drop.
- The pairing flow becomes the single place a pin is established; a rebuilt workspace needs a new pairing (no silent re-pin).
