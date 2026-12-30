# A2UI v1.0 feasibility trial (2026-12-29)

## Recommendation: do not adopt A2UI for this feature

A2UI works, but for a fixed set of question kinds it adds about 105 KiB gzipped and a fast-moving 0.x
dependency, and removes none of the server work. Extend the typed `questions[]` proto and
`GuidanceQuestionForm` instead. This changes item 4 of the approved direction, so the owner decides.

Revisit if agents need to compose layouts that fixed question kinds cannot express. A server can emit
A2UI from typed questions later, so typed questions lose nothing.

Trial code (throwaway): `/home/tstapler/.cache/tmp/claude-1000/s/137207962118/scratchpad/a2ui-trial/`
(`app/`, `pw/`, `go/`, `shots/`). It is in scratch space and can be cleared. Paths below are relative to it.

## 1. Works with React and the bundler: yes

Versions: `@a2ui/react` 0.17.3 and `@a2ui/web_core` 0.19.1 (both npm `latest`), React 19.1.1 (the app's
`bun.lock`), zod 3.25.76, Bun 1.4.3, `@vanilla-extract/css` 1.21.3. The protocol `"1.0"` payload rendered
using the repo's own vanilla-extract Bun plugin (copied) and `Bun.build`.

`tsc --strict` passed once `globalStore = false` was set in the trial's `bunfig.toml`. With the trial's
in-folder global store, `@a2ui/react` could not find `@types/react` (it declares no peer on it).

The four-waiver payload, after changing ac2 to "keep" by keyboard and typing a comment, sent this to the
`MessageProcessor` action handler (`node pw/test.mjs`):

```json
{"name":"submit_answers","surfaceId":"item_903cb6d5","sourceComponentId":"submit",
 "timestamp":"2026-12-29T21:44:38.288Z",
 "context":{"answers":{
   "ac1":{"decision":"waive","comment":""},
   "ac2":{"decision":"keep","comment":"keep it, record a video"},
   "ac3":{"decision":"keep","comment":""},
   "ac4":{"decision":"waive","comment":""}}}}
```

- The shape of `context` is whatever the payload's `action.event.context` says. The agent authors it.
- The recommended default is only preselected because the payload's `dataModel` sets it.
- With nothing answered, Submit sends `{"answers":{}}`. Two clicks send two actions. Required-answer and
  double-submit handling are ours to write.

## 2. Bundle cost: +107,777 B gzipped (about 105 KiB)

`bun build.ts`: minified, per-file gzip level 9, JavaScript summed. All three builds use `splitting: true`.

| Build | JS minified | JS min+gz |
|---|---|---|
| React + react-markdown only | 347,776 | 106,531 |
| Same form, plain React (`plain.tsx`) | 352,234 | 108,359 |
| Same form through A2UI (`a2ui.tsx`) | 761,161 | 216,136 |

Both forms share `views.tsx` and `payload.ts`, so the difference is A2UI alone: +408,927 B minified.
Largest contributors (minified): `web_core` 308 KB, zod 59 KB, `zod-to-json-schema` 21 KB,
`@a2ui/react` 13 KB, `@preact/signals-core` 5 KB.

The app's growth gate allows `jsBytes` to grow 49,152 B over main (`web-app/build/budgets.json`,
run at `.github/workflows/lint.yml:798`). This adds about eight times that. `jsBytes` counts every chunk
(`build/stats.ts:64`), so lazy loading does not help that metric.

## 3. Styling and accessibility: good, because the components are ours

- No library CSS with a custom catalog: 1 stylesheet (ours), 0 `<style>` tags, 0 adopted sheets, 0 shadow
  roots, CSS gzip identical to the plain build (532 B).
- A2UI wraps each component in an `<a2ui-react-*>` element with inline `display: contents`. Direct-child
  CSS selectors do not cross them.
- Accessibility comes from our markup: `fieldset`/`legend`, labelled radios and inputs. Tab order and
  arrow-key selection worked. axe-core 4.10.3 reported the same two findings for A2UI and plain (an
  unstyled blue link's contrast, no `h1`), both from the trial page.
- 390px: `scrollWidth` 390 = `clientWidth` 390. Screenshots: `shots/a2ui-390.png`, `shots/a2ui-1280.png`,
  `shots/a2ui-mixed-390.png`, `shots/plain-390.png`.

## 4. Server-side validation in Go: possible, not turnkey

`Catalog.toJson()` and `Catalog.validationSchema` export draft 2020-12 JSON Schema from the zod
definitions (`app/dump.ts`). `go/main.go` validates it. Problems found:

1. The schema does not compile as exported. `ComponentId` uses `\p{XID_Start}`, which Go's RE2 lacks, in
   both `santhosh-tekuri/jsonschema/v6` and `google/jsonschema-go`. The trial substituted
   `[\p{L}_][\p{L}\p{N}\p{Mn}\p{Pc}]*`, an approximation.
2. `.strict()` is lost: an unknown `dangerouslySetInnerHTML` prop was **accepted** until
   `unevaluatedProperties: false` was added to each component.
3. Components sit under a non-standard top-level `components` key. `google/jsonschema-go` v0.4.2 (already
   an indirect dependency) could not resolve into it until moved under `$defs`.
4. Even when tightened, the schema **accepts** a function call `openUrl` in a string or action, an action
   named `delete_repository`, and markdown with `javascript:` links or remote images. The server needs its
   own rules to reject `@call`/`functionCall` and pin the action name.
5. Unique ids, root, cycles, dangling references and size limits are graph rules, not schema rules. They
   would be rewritten in Go.

After the fixes, santhosh accepted 11/11 good components and google 7/7 (waiver payload).

The repo's direct dependency `xeipuuv/gojsonschema` does not support draft 2020-12; it was not tried.

## 5. Security

Tested with `node pw/hostile.mjs`, `validationConfig: STRICT_VALIDATION` unless noted.

Blocked:

- Raw `<img onerror>`, `<script>`, `<iframe>` in markdown rendered as text (react-markdown, ours).
  `javascript:`, `data:`, `vbscript:` hrefs were emptied. No dialogs or popups.
- Unknown component, unknown prop, `openUrl` anywhere, the basic catalog (not registered), cycles,
  duplicate ids, missing root: whole surface rejected.
- `callRendererFunction` for `openUrl`, `eval`, `@index`: `Function not found`. With a catalog that
  registers no functions there is nothing to call.
- `__proto__` data path rejected.

Not blocked:

- **Remote image requested** on render (`https://attacker.example/pixel?leak=1`), and `https` phishing
  links kept. This is our markdown component; the plain form would do the same unless it strips images.
- **The agent can overwrite the owner's unsent answer.** Owner chose "Keep", a later `updateDataModel`
  switched it to "Waive", accepted with no notice.
- **The agent chooses the action name and context** (`delete_repository`, `force: true`, answers for a
  criterion that was never shown) behind a button labelled "Looks fine".
- 3,000 components were accepted (about 1.1 s to render). No count limit seen.
- **Without `validationConfig` (the constructor default)**, an unknown component and `openUrl` calls were
  accepted and a cycle rendered blank with no error. Strict mode must be set explicitly.

If adopted anyway: the server, not the agent, should build the A2UI messages from typed questions, and
should read answers only for question ids it issued.

## 6. Compared with extending `questions[]` and `GuidanceQuestionForm`

Today `GuidanceQuestion` has `question`, `header`, `options[{label,description}]`, `multi_select`
(`proto/session/v1/guidance_request.proto`). The form already does option buttons, checkboxes, a select
above 8 options, free-text "Other", drafts, one Submit for multiple questions, disabled and delivery
states, and read-only mode. A2UI provides none of those behaviors; each would be re-implemented inside
catalog components.

| Needed | Typed extension | A2UI |
|---|---|---|
| Kind (free text, waive, approve/revise), question id, criterion id | new proto fields | catalog components |
| Recommended default, comment box | new fields, form change | component code |
| Context markdown, diff, links | new fields, one component | component code |
| Typed answers for server effects | new answer message | still needed, parsed from untyped `context` |
| Server validation | proto plus Go checks | schema workarounds plus Go rules (section 4) |
| Agent tool input | `ask_owner` typed args | A2UI component JSON, more for an agent to get wrong |
| Phone push and Slack rendering | reads typed fields | must interpret A2UI or keep a typed copy |
| Client cost | about 2 KB gz in the trial | about 105 KiB gz more |
| Upkeep | ours | 30 `BREAKING CHANGE` entries in `web_core` 0.15.0 to 0.19.1; 0.15.0 is dated 2026-11-02 |

The last row is from `web_core`'s `CHANGELOG.md` and `npm view @a2ui/web_core time`.

## Not verified

- The app's real build pipeline (`build.ts` stages, theme, CSP or embed step) and its growth gate run.
- Jest: `web_core` is ESM-only (`"type": "module"`), so config changes are likely; not run.
- Initial-chunk cost with lazy loading; brotli sizes.
- A screen reader, a real phone, iOS Safari. Only headless Chromium 1194.
- Incremental `updateComponents` streaming, and validating whole protocol messages (not just components)
  in Go.
- The Go validation of `ChoiceQuestion`/`FreeTextQuestion` with the google library.
- Phone push and Slack rows in the table above are reasoning, not tested.
