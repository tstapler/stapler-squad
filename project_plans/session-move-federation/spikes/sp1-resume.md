# SP-1: `claude --resume` across a path rename

Run 2026-12-11 on Claude Code CLI `2.1.345` (macOS, API auth through the work wrapper). Gates ADR-006 and Story 7.3.

## Method

1. In `/tmp/ssq-src/wt-a` (resolved by the CLI to `/private/tmp/ssq-src/wt-a`) create a real conversation with a fixed id: `claude --session-id 7f3c2a10-1111-4222-8333-944455556666 -p "Remember the marker ssq-marker-41. Reply with just: ok"`. The CLI wrote `~/.claude/projects/-private-tmp-ssq-src-wt-a/<uuid>.jsonl` (21 records carry `"cwd":"/private/tmp/ssq-src/wt-a"`) and a `memory/` directory beside it. No `<uuid>/` sidecar directory and no `file-history` entry existed, because the session ran no subagents or file edits.
2. For each variant, copy into a fresh `~/.claude/projects/-private-tmp-ssq-dst-wt-b/`, then run from `/tmp/ssq-dst/wt-b`: `claude --resume <uuid> -p "What marker did I ask you to remember earlier? Reply with only the marker text."`.

## Outcome table

| Variant | Placed content | Exit | `ssq-marker-41` in stdout |
|---|---|---|---|
| V1 as-is | transcript unchanged (stale `cwd`) + `memory/` | 0 | yes |
| V2 cwd rewritten | transcript with `cwd` replaced by the destination path + `memory/` | 0 | yes |
| V3 sidecar omitted | transcript only, unchanged | 0 | yes |
| V4 also no file-history | same as V3 (no file-history existed to omit) | 0 | yes |

Raw lines: `sp1-results.txt`. Stdout holds only the marker; transcript text is not recorded here.

## Decision

- The CLI tolerates a stale embedded `cwd` and locates the conversation by project directory name plus uuid: copy bytes unmodified (Story 7.3 is a byte-equality regression test, no rewrite).
- `memory/` and a sidecar `<uuid>/` directory are not required for resume. Sidecar carry stays optional (a sidecar is carried when present and within caps, as ADR-006 item 1 says).
- Not measured: a transcript that has subagent sidecars or file-history (the fixture had none), and CLI versions other than `2.1.345`. The lazy self-test (Story 7.2) re-checks on every CLI version change, as ADR-006 item 9 says.
