# Features Research: Session Permalinks Through MCP API

## Existing similar features in codebase

`create_session` and `create_session_for_pr` already return `ui_url` using the same `sessionUIURL()` helper and `STAPLER_SQUAD_PUBLIC_URL` env var. The pattern, naming, and conditionality are established. This feature brings the discovery tools into parity.

## What agents actually need

Beyond the explicit requirements, agents benefit from:

1. **Handoff link in every result** — not just in `get_session` but also in `list_sessions` and `search_sessions`, so an agent can produce a link immediately at the point of discovery without a follow-up `get_session` call.
2. **Stable across renames** — if a session is renamed, the old URL stops working. The URL is built from the current title at response time, so it's always current. No separate "permalink by UUID" scheme is needed unless the UI starts supporting UUID-based routing (it doesn't today).
3. **State-agnostic** — archived/hibernated sessions appear in discovery results today; the URL should work for them too. The `/?session=<title>` route in the UI handles all statuses.

## Edge cases and failure modes

| Scenario | Behavior |
|---|---|
| `STAPLER_SQUAD_PUBLIC_URL` not set | `ui_url` field absent (omitempty), no error |
| `STAPLER_SQUAD_PUBLIC_URL` set to invalid URL | `sessionUIURL` returns `""`, field absent |
| `STAPLER_SQUAD_PUBLIC_URL` contains userinfo (credentials) | `sessionUIURL` returns `""`, security guard fires |
| Session title contains URL-unsafe chars (spaces, `/`) | `url.Values` encoding handles this correctly (already tested in `session_ui_url_test.go`) |
| Session title is empty | `sessionUIURL` returns `""` per its `sessionID == ""` guard |
| Public URL has a path prefix (`/ssq/`) | Preserved correctly by `sessionUIURL` |

## Unstated user needs

- **Consistency**: agents already get `ui_url` from `create_session`. They expect the same field on discovery results without having to construct URLs themselves.
- **No re-fetch overhead**: including `ui_url` in `SessionSummary` (not just `SessionDetail`) means `list_sessions` and `search_sessions` can provide links without an extra `get_session` round-trip.
- **Discoverability**: tool description update (AC5) lets agents know the field exists, since MCP tool schemas are the only documentation they have.

## Comparable implementations

- GitHub REST API: every resource includes a `html_url` field for the web UI link alongside the `url` API self-link.
- Linear API: every issue includes a `url` field pointing to the app.
- Jira REST API: `self` (API) and `app.link.url` (UI) are always present on every issue.

The industry standard is to include the UI link in every resource response, not only at creation time.
