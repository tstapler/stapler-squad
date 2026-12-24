# UX Research: Session Permalinks Through MCP API

## Surface

This feature is a pure backend/MCP API change — there is no user-facing UI surface. The "user" is the agent (LLM) calling the MCP tools, and the "UX" is the tool schema and response shape.

## Agent-facing UX considerations

### Tool schema discoverability (AC5)

Agents learn what fields a tool returns from the tool description in the MCP schema. The tool descriptions for `list_sessions`, `get_session`, and `search_sessions` must be updated to mention `ui_url` and its conditionality. Without this, agents have no way to know the field exists.

Recommended description addendum pattern (matches `create_session`'s description style):

> "Includes ui_url (a direct link to the session in the web UI) when STAPLER_SQUAD_PUBLIC_URL is configured."

### Consistency with `create_session`

Agents that already handle `create_session`'s `ui_url` field will immediately understand the same field in discovery responses. Naming it differently (e.g. `permalink`) would create a split vocabulary that agents need to handle with two patterns. `ui_url` is the established name.

### Field omission vs empty string

Using `omitempty` (field absent when no URL) is better UX than including `"ui_url": ""` for two reasons:
1. An empty string is not a URL and would produce unhelpful output if the agent includes it verbatim in a response.
2. Field absence is the convention already used by `create_session`.

## Conclusion

N/A for end-user UI. The agent-facing UX is fully covered by naming consistency (`ui_url`) and tool description update (AC5).
