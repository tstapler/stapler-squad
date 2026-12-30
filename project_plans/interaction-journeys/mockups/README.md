# Novelty mockups

Open `index.html` (works from `file://`, no network). `?theme=clean` on an item page switches to the clean theme;
the default is grimdark. Tokens are copied from `web-app/src/styles/theme.css.ts`. All data is fake.

Files: `data.js` (item list, from `../research/index.md`), `shared/{app.css,shell.js,fonts.css}`, `items/N##.html`.
Built: all 109 UI-mockable items (N81 and N111 have no UI).

## Add an item

1. Copy the template below to `items/N##.html` (keep the script tags).
2. In `data.js` set that row's `"done": true`. Title, verdict, value, effort and journeys come from there.

```html
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>N50 mockup</title>
<link rel="stylesheet" href="../shared/fonts.css"><link rel="stylesheet" href="../shared/app.css"></head>
<body data-id="N50">
<div data-where>One or two sentences: which screen/component, and what exists today. Cite code you checked.</div>
<template data-desktop data-tab="diff">
  <div class="pad"><div class="card new"><b>Thing <span class="newtag">NEW</span></b></div></div>
</template>
<template data-phone data-tab="diff">
  <div class="pad">…</div>
</template>
<script src="../data.js"></script><script src="../shared/shell.js"></script><script>SSQ_render()</script>
</body></html>
```

## Template attributes (both frames)

| Attribute | Values | Effect |
|---|---|---|
| `data-view` | `session` (default) | drawer, session list, session tabs (desktop); session header, tabs, bottom nav (phone) |
| | `page` | drawer + titled page (desktop); title bar + bottom nav (phone). Use `data-title` |
| | `lock` | phone only: OS lock screen for `.push` cards |
| | `bare` | phone only: status bar and your content |
| `data-tab` | `terminal` (default), `chat`, `diff`, `vcs`, `files`, `logs`, `info`, … | selected tab; `chat` adds the Chat tab. Phone shows only the first 5 (6 with Chat) |
| `data-nav` | drawer label, or bottom-nav label (`Sessions`, `Review`, `Alerts`, `More`) | highlighted entry |
| `data-head` | text | extra header content |
| `data-keys` | `false` | phone terminal tab: hide the key row (use when you add a `.composer`) |
| `data-bnav` | `false` | phone: hide the bottom nav |

Inside a template: `<x-term></x-term>` is the fake terminal; `<x-chat>extra</x-chat>` the fake transcript plus your
extra bubbles (`<x-chat data-empty>` for only yours). An element with `data-overlay` (`.modal`, `.sheet`, `.scrim`,
`.menu`, `.toast`) is positioned against the whole frame.

## Classes (see `shared/app.css`)

Layout `pad scroll row col wrap between end grow`; text `h muted small big b`; `card` (`warn err ok info`);
`btn` (`primary ok danger ghost off sm`); `badge` (`ok warn err info solid`); `code input(.ph) chip`;
`seg > span.on`; `tog(.on) radio(.on) check(.on) opt(.on) set table`; `banner` (`err info`);
`modal sheet menu toast scrim`; `composer > .box`; `bubble(.user) tool meter > i(.hot)`; `dot`; `push > .who, .acts`.
Mark proposed UI with `new` (dashed outline) and `<span class="newtag">NEW</span>`.
