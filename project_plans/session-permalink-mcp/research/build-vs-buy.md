# Build vs. Buy Research: Session Permalinks Through MCP API

## Option 1: Existing OSS library or framework

**Verdict: Not recommended.**

No library is relevant. URL construction for `/?session=<title>` is two lines using Go's `net/url` standard library, already implemented in `sessionUIURL()` (`server/mcp/session_ui_url.go`). The function already exists, is tested, and handles all edge cases (empty inputs, bad schemes, userinfo). There is nothing to source externally.

## Option 2: SaaS / managed API

**Verdict: Not applicable.**

This feature generates a URL to an internal service (`localhost:8543` or a configured `STAPLER_SQUAD_PUBLIC_URL`). No external service can generate these URLs. Not applicable.

## Option 3: LLM-generated vs. battle-tested library

**Verdict: Use existing code.**

The URL construction algorithm is already implemented and tested in the codebase. No new algorithm is needed. The risk of "LLM-generated implementation" is zero because no new algorithm is being written — only an existing, tested function is being called in a new location.

## Option 4: Fork or adapt

**Verdict: Not applicable.**

Nothing to fork. The entire solution is wiring an existing function into an existing handler struct.

## Recommendation

**Build using existing code.** The feature is 15–30 lines of Go: one new struct field, one parameter addition, three call-site updates, one wiring update, and two test cases. All building blocks exist and are tested. The correct approach is to extend the existing pattern, not to source anything externally.

Total estimated diff: ~40 lines changed (excluding test files).
