# Build vs. Buy Research: mcp-session-permalinks

## 1. Existing OSS library or framework

No external library needed.  `net/url` (stdlib) is already used by `sessionUIURL()`.
The URL-building logic is already implemented and tested in `server/mcp/session_ui_url.go`.

**Verdict: Not applicable — build from existing in-codebase logic.**

## 2. SaaS / managed API

Not applicable.  This is a URL-assembly problem against a local server, not a hosted
service.

**Verdict: Not applicable.**

## 3. LLM-generated implementation vs. battle-tested library

The core logic (`sessionUIURL`) already exists and has unit tests
(`server/mcp/session_ui_url_test.go` with 10 cases including edge cases for userinfo,
non-HTTP schemes, missing host, etc.).  No new algorithm is involved.

**Verdict: Reuse existing, tested in-codebase code.**

## 4. Fork or adapt

Not applicable.  The function signature is already correct for the new use case.

## Recommendation

**Build from existing** — wire `publicURLFromEnv()` into `discoveryHandlers` and call
`sessionUIURL` in `instanceToSummary`.  No new library, no new algorithm, no forking.
This is a 3–5 file wiring change following an already-established pattern.
