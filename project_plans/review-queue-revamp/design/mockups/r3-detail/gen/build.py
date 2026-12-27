#!/usr/bin/env python3
"""Generate the R3 detail-view mockups. Usage: python3 gen/build.py (writes the parent directory).
Assets: r3.css = gen/tokens.css (R1 colour tokens, copied from r1-structure/v3-desktop.html) + gen/r3.src.css; r3.js = gen/r3.src.js.
Every frame is rendered client-side from one engine (r3.js) so the interactive pages and the state galleries cannot drift."""
import json, os, html

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.abspath(os.path.join(HERE, '..'))


def rd(n):
    return open(os.path.join(HERE, n), encoding='utf-8').read()


def wr(n, s):
    open(os.path.join(OUT, n), 'w', encoding='utf-8').write(s)


wr('r3.css', rd('tokens.css') + rd('r3.src.css'))
wr('r3.js', rd('r3.src.js'))
MEAS = json.load(open(os.path.join(HERE, 'measure.json'))) if os.path.exists(os.path.join(HERE, 'measure.json')) else {}

VAR = {'d1': ('D1', 'Ask first, terminal on demand'), 'd2': ('D2', 'Terminal first, ask docked'), 'd3': ('D3', 'Split: ask panel above terminal')}


def fr(cfg, cap=None, tag='div'):
    return '<%s data-frame=\'%s\'></%s>' % (tag, html.escape(json.dumps(cfg), quote=True).replace('&quot;', '"').replace("'", '&#39;'), tag)


def head(title, body_cls):
    return ('<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">'
            '<title>%s</title><link rel="stylesheet" href="r3.css"></head><body class="%s">' % (html.escape(title), body_cls))


MOCKP = '<div class="mockp" data-mp hidden></div>'


def mockbar(label):
    return ('<header class="mockbar"><a href="index.html">R3 index</a><b>%s</b><span class="sp"></span>'
            '<button data-mpb aria-expanded="false">Mockup controls</button>%s</header>' % (html.escape(label), MOCKP))


def desktop_page(v):
    t = 'R3 %s desktop: %s' % (VAR[v][0], VAR[v][1])
    return (head(t, 'pg-desk') + mockbar(t + ' (list + detail pane; pane becomes a modal at 960 px and below)') +
            '<main>' + fr({'mode': 'desk', 'variant': v, 'screen': 'detail', 'item': 1, 'primary': 1}) + '</main><script src="r3.js"></script></body></html>')


def mobile_page(v):
    t = 'R3 %s phone 390x844: %s' % (VAR[v][0], VAR[v][1])
    return (head(t, 'pg-phone') +
            '<main><h1 class="vh">%s</h1>' % html.escape(t) + fr({'mode': 'phone', 'variant': v, 'screen': 'detail', 'item': 1, 'primary': 1}) + '</main>'
            '<div class="below">' + mockbar(t).replace('class="mockbar"', 'class="mockbar" style="border-radius:8px"') +
            '<p>Open <a href="?screen=list">the list screen</a>, <a href="?item=0">Critical approval</a>, <a href="?item=3">question</a>, <a href="?item=5">plan review</a>, '
            '<a href="?item=6">stuck</a>. Prev/Next placement: <a href="?nav=stepper">stepper</a> (default), <a href="?nav=flank">flank</a>, <a href="?nav=header">header</a>.</p></div>'
            '<script src="r3.js"></script></body></html>')


def section(id_, title, desc, frames):
    return '<section class="sx" aria-labelledby="h-%s"><h2 id="h-%s">%s</h2><p class="d">%s</p><div class="fpair">%s</div></section>' % (id_, id_, html.escape(title), desc, ''.join(frames))


def cap(txt, inner, scroll=False, w=390):
    cls = 'fscroll' if scroll else ''
    return '<div class="fwrap" style="width:min(%dpx,100%%)"><p class="fcap">%s</p><div class="%s">%s</div></div>' % (w, html.escape(txt), cls, inner)


def dsk(cfg):
    c = dict(cfg)
    c.update({'mode': 'desk', 'static': 1, 'cls': 'fixed dsk1'})
    return cap('Desktop 1000x600 (list + pane)', fr(c), True, 1000)


def phn(cfg):
    c = dict(cfg)
    c.update({'mode': 'phone', 'static': 1, 'short': 1})
    return cap('Phone 390x640', fr(c))


def pane(cfg, label):
    c = dict(cfg)
    c.update({'mode': 'pane', 'static': 1})
    return cap(label, fr(c), True, 520)


def states_a():
    S = []
    S.append(section('clear', 'Empty: All clear', 'UX-21: count of working agents and last-checked time, an exit to the Working list, never a blank panel. The strip keeps its place; the detail pane says the same thing so a deep link to a resolved item lands here.',
                     [dsk({'variant': 'd3', 'empty': 1}), phn({'variant': 'd1', 'empty': 1, 'screen': 'list'})]))
    S.append(section('offline', 'Offline', 'UX-15: one status slot (offline beats stale beats new). Approve, Deny, Answer, Nudge and Skip are disabled with the reason shown beside the buttons; Previous and Next and the list still work. The terminal shows Unavailable (offline).',
                     [dsk({'variant': 'd3', 'net': 'offline', 'item': 1}), phn({'variant': 'd1', 'net': 'offline', 'screen': 'detail', 'item': 1})]))
    S.append(section('stale', 'Stale data, 2 minutes', 'Proposed rule (R3): stale after 60 s without an update; actions stay enabled up to 4 min because a hook-backed approval itself times out at 4 min (findings-1.3-baseline.md, approval_handler.go:140 as cited there). The band shows the age and Retry.',
                     [dsk({'variant': 'd3', 'net': 'stale', 'item': 1}), phn({'variant': 'd1', 'net': 'stale', 'screen': 'detail', 'item': 1})]))
    S.append(section('stalelong', 'Stale data, 5 minutes (writes off)', 'Past the 4 min approval timeout the approval may already be gone, so writes are disabled with "Needs fresh data" until Retry succeeds. Navigation still works.',
                     [dsk({'variant': 'd3', 'net': 'stalelong', 'item': 1}), phn({'variant': 'd1', 'net': 'stalelong', 'screen': 'detail', 'item': 1})]))
    S.append(section('new', 'New items', 'UX-27: new arrivals never reorder under the cursor; the slot offers "Show". Same single slot as offline and stale.',
                     [dsk({'variant': 'd3', 'net': 'new', 'item': 1}), phn({'variant': 'd1', 'net': 'new', 'screen': 'list'})]))
    S.append(section('vanished', 'Item vanished: Resolved elsewhere', 'UX-17: the selected item was handled elsewhere. The queue advances, focus moves to the next row (desktop) or next detail title (phone), and a toast says "Resolved elsewhere". The button is "Show", not "Undo": another window made the decision and this UI cannot reverse it (UX-13 says never promise a reversal that cannot happen). Show opens the item read only; actions say "Resolved elsewhere".',
                     [dsk({'variant': 'd3', 'demo': 'vanish', 'item': 1}), phn({'variant': 'd1', 'demo': 'vanish', 'screen': 'detail', 'item': 1}),
                      dsk({'variant': 'd3', 'demo': 'ghost', 'item': 1}), phn({'variant': 'd1', 'demo': 'ghost', 'screen': 'detail', 'item': 1})]))
    S.append(section('skipundo', 'Skip with Undo', 'UX-13: Skip removes the item and offers Undo for 6.5 s (here, a persistent snackbar in the static frame). Approve, Deny and Answer say "sent" and have no Undo.',
                     [dsk({'variant': 'd3', 'demo': 'skip', 'item': 2}), phn({'variant': 'd1', 'demo': 'skip', 'screen': 'detail', 'item': 2})]))
    return S


def states_b():
    S = []
    names = [('connecting', 'Terminal connecting'), ('snapshot', 'Terminal snapshot (last known screen, going live)'), ('ready', 'Terminal ready'), ('failed', 'Terminal failed'), ('ended', 'Session ended')]
    for st, nm in names:
        fr_ = []
        for v in ('d1', 'd2', 'd3'):
            fr_.append(pane({'variant': v, 'term': st, 'item': 1}, '%s, %s, desktop pane 520x600' % (VAR[v][0], st)))
        for v in ('d1', 'd2', 'd3'):
            c = {'variant': v, 'term': st, 'screen': 'detail', 'item': 1}
            fr_.append(cap('%s, %s, phone 390x640' % (VAR[v][0], st), fr(dict(c, mode='phone', static=1, short=1))))
        desc = {'connecting': 'UX-20 / P2: the ask panel and every action stay usable while the terminal connects. Skeleton lines, no spinner-only state.',
                'snapshot': 'Snapshot-first paint (flag review_queue_snapshot_first): the last known screen paints at once, labelled with its age, and goes live when the stream attaches. Not measured here; the baseline cells measure only the warm re-select path.',
                'ready': 'Live. Keys go to the agent; F6 (and the Leave terminal button) returns focus to the detail heading.',
                'failed': 'UX-20: "Terminal unavailable" with Retry; the ask panel keeps working.',
                'ended': 'The session is gone: write actions are disabled with the reason, Skip still removes the item, the terminal region says so.'}[st]
        S.append(section('t-' + st, nm, desc, fr_))
    S.append(section('answer', 'Answer sheet for AskUserQuestion', 'Options are inline in the ask panel (UX-4: row, option, Send = 3 taps). "Other answer" opens this sheet; on phone it fills the viewport above a keyboard (about 290 px) so Send stays visible (UX-36). Escape or Close returns focus to "Other answer".',
                     [dsk({'variant': 'd1', 'item': 3, 'overlay': 'answer'}), phn({'variant': 'd1', 'item': 3, 'screen': 'detail', 'overlay': 'answer'})]))
    S.append(section('plan', 'Plan review', 'Plan text is not on ReviewItem (needs a fetch of the backlog item, or AskSnippet 4.2). Where in-place approve is not allowed the only primary action is "Open in backlog" with an arrow and the line that it leaves the page (UX-6).',
                     [dsk({'variant': 'd1', 'item': 5}), phn({'variant': 'd1', 'item': 5, 'screen': 'detail'})]))
    S.append(section('armed', 'Critical approval: armed confirm', 'R1 pattern kept: Approve on a Critical item turns the row into Cancel / Confirm approve with the exact command; it disarms after 8 s and on Escape. The two buttons are never the same size or adjacent to Deny.',
                     [dsk({'variant': 'd3', 'item': 0, 'armed': 1}), phn({'variant': 'd1', 'item': 0, 'screen': 'detail', 'armed': 1})]))
    S.append(section('nonapproval', 'Stuck and idle items (ask panel is only a label today)', 'Where AskSnippet is absent the ask panel carries the detector label or the duration, and the terminal is the evidence. This is why D1 alone is not enough for these reasons (see decision.md, DefaultTab by reason).',
                     [dsk({'variant': 'd1', 'item': 6}), phn({'variant': 'd1', 'item': 6, 'screen': 'detail'}), dsk({'variant': 'd3', 'item': 8}), phn({'variant': 'd3', 'item': 8, 'screen': 'detail'})]))
    return S


def sx_page(title, secs, desc):
    return (head(title, 'pg-states') + '<header class="mockbar"><a href="index.html">R3 index</a><b>%s</b></header><main class="ph"><h1>%s</h1><p>%s</p>%s</main><script src="r3.js"></script></body></html>' %
            (html.escape(title), html.escape(title), desc, ''.join(secs)))


def reach_page():
    fs = []
    for nav, nm in (('stepper', 'Stepper row above the actions (default)'), ('flank', 'Prev/Next flank the primary actions; Skip below'), ('header', 'Prev/Next in the header; tray holds actions only')):
        fs.append(cap('Prev/Next placement: ' + nm, fr({'mode': 'phone', 'variant': 'd1', 'screen': 'detail', 'item': 1, 'nav': nav, 'static': 1, 'cls': 'reachf'})))
    return (head('R3 mobile reach and Prev/Next placement', 'pg-states') + '<header class="mockbar"><a href="index.html">R3 index</a><b>Mobile reach and Prev/Next</b></header><main class="ph"><h1>Mobile reach and Prev/Next placement</h1>'
            '<p>Three placements of Prev/Next at 390x844 with the primary action required in the bottom third (y &gt;= 563 px) and above the 64 px BottomNav (y &lt;= 780 px). The shaded band is the bottom third. Measured values are in decision.md.</p>'
            '<div class="fpair">%s</div></main><script src="r3.js"></script><script>document.querySelectorAll(".reachf").forEach(function(f){var d=document.createElement("div");d.className="reach third";d.setAttribute("aria-hidden","true");f.appendChild(d)})</script></body></html>' % ''.join(fs))


def index_page():
    rows = ''.join('<tr><td>%s</td><td><a href="%s-desktop.html">desktop</a> (1440x900, 1024x768)</td><td><a href="%s-mobile.html">phone 390x844</a></td><td>%s</td></tr>' % (VAR[v][0] + ' ' + VAR[v][1], v, v, d)
                   for v, d in (('d1', 'Ask panel first, full ask, actions inline. Terminal loads only after "Open terminal" (key t). No stream is opened for items decided from the ask.'),
                                ('d2', 'Terminal first (snapshot-first paint if the flag is on). Ask is a docked 2-line clamp with a "Show full ask" disclosure and the actions.'),
                                ('d3', 'Split: ask panel on top, terminal below, both visible. Phone: full ask above a compact terminal strip.')))
    m = MEAS.get('summary', '')
    return (head('R3 detail view, default tab, mobile navigation', 'pg-states') + '<header class="mockbar"><b>Review queue revamp: Design Round R3</b></header><main class="ph">'
            '<h1>R3: detail view, default tab, mobile navigation</h1>'
            '<p>Builds on the owner pick of R1 (V3 desktop master-detail, V2 phone strip + bottom action tray) and the provisional R2 row E. Hypotheses tested: H3, H4, H5, H8; criteria UX-5, UX-12, UX-13, UX-15 to UX-21, UX-24 to UX-26, UX-36. '
            'Every page is rendered by one script (<code>r3.js</code>); the open "Mockup controls" button on each variant page changes terminal latency (warm 140 ms, first select 420 ms and p95 1.2 s from findings-1.3-baseline.md), outcome, network state, history mode and shows data sources.</p>'
            '<h2>Variants</h2><div class="tw" tabindex="0" role="region" aria-label="Table, scrollable"><table><thead><tr><th scope="col">Variant</th><th scope="col">Desktop</th><th scope="col">Phone</th><th scope="col">What it is</th></tr></thead><tbody>%s</tbody></table></div>'
            '<h2>Other pages</h2><ul><li><a href="states-a.html">Edge states, list level</a>: All clear, offline, stale, new items, resolved elsewhere, skip with undo (desktop and phone frame each).</li>'
            '<li><a href="states-b.html">Edge states, detail level</a>: terminal connecting, snapshot, ready, failed, session ended for all three variants (desktop and phone), answer sheet, plan review, armed Critical, stuck and idle items.</li>'
            '<li><a href="mobile-reach.html">Mobile reach and Prev/Next placement</a>: three placements with the bottom-third band.</li>'
            '<li><a href="../../ux.md">design/ux.md</a> S6, S7, S8; <a href="decision.md">decision.md</a>; <a href="review.md">review.md</a>.</li></ul>'
            '<h2>Ask panel data and sources</h2><p>Toggle "Show data sources" in the controls to see these tags on the panel.</p><div class="tw" tabindex="0" role="region" aria-label="Table, scrollable"><table><thead><tr><th scope="col">Reason</th><th scope="col">Ask panel needs</th><th scope="col">Source today</th><th scope="col">Gap</th></tr></thead><tbody>'
            '<tr><td>Approval (hook-backed)</td><td>command or file, cwd, why flagged, severity</td><td><code>ReviewItem.metadata</code>: <code>tool_input_command</code>/<code>tool_input_file</code>, <code>cwd</code>, <code>escalation_reason</code>, <code>risk_level</code> (measurements.md s2)</td><td>None</td></tr>'
            '<tr><td>Approval (scraped, no hook)</td><td>same</td><td><code>context</code> pattern label only</td><td>Needs AskSnippet (Story 4.2); no severity</td></tr>'
            '<tr><td>Question (AskUserQuestion)</td><td>question text, options</td><td>Not on <code>ReviewItem</code>; exists in <code>questionkit</code> (measurements.md s2 note)</td><td>Needs AskSnippet or a questionkit join (4.2 decides)</td></tr>'
            '<tr><td>Plan review / owner action</td><td>plan title, steps</td><td>Backlog item, not <code>ReviewItem</code></td><td>Needs a fetch or AskSnippet</td></tr>'
            '<tr><td>Stuck</td><td>duration</td><td><code>context</code> "No activity for 31m 12s ..."</td><td>Last output lines come from the terminal</td></tr>'
            '<tr><td>Error, idle, complete, uncommitted</td><td>what failed / last agent message / PR state</td><td><code>context</code> pattern label only</td><td>Needs AskSnippet (Story 4.2)</td></tr>'
            '<tr><td>All</td><td>age, repo/branch, reason</td><td><code>detected_at</code>, session fields, reason</td><td>None</td></tr></tbody></table></div>%s'
            '</main></body></html>') % (rows, m)


wr('d1-desktop.html', desktop_page('d1'))
wr('d2-desktop.html', desktop_page('d2'))
wr('d3-desktop.html', desktop_page('d3'))
wr('d1-mobile.html', mobile_page('d1'))
wr('d2-mobile.html', mobile_page('d2'))
wr('d3-mobile.html', mobile_page('d3'))
wr('states-a.html', sx_page('R3 edge states: list level', states_a(), 'Each state has a desktop frame (list + pane) and a phone frame. Frames are live: you can click inside them.'))
wr('states-b.html', sx_page('R3 edge states: detail level', states_b(), 'Terminal states for all three variants, desktop pane and phone, with the ask panel usable in every one. Frames are live.'))
wr('mobile-reach.html', reach_page())
wr('index.html', index_page())
print('built', len(os.listdir(OUT)), 'files in', OUT)
