#!/usr/bin/env python3
"""Generate the R2 row-anatomy mockups from the committed R1 prototypes.

Usage: python3 gen/build.py   (run from anywhere; reads ../../r1-structure, writes ../)
R1 files are read, never written. Reuses R1's CSS tokens, strip, tray, pane and JS machinery.
"""
import html, json, os, re, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from r2css import COMMON, GALLERY

# Chip widths (px) used by variant E to indent the first ask line past the reason chip; measured by gen/chipw.mjs.
KW = {'approval': 84, 'question': 82, 'plan': 92, 'owner': 100, 'stuck': 60, 'error': 56, 'idle': 50, 'done': 80, 'commit': 104, 'working': 80, 'ended': 62}
if os.path.exists(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'chipw.json')):
    KW.update(json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'chipw.json'))))
for _k, _v in KW.items():
    COMMON = COMMON.replace('__KW_%s__' % _k, '%dpx' % _v)

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.abspath(os.path.join(HERE, '..'))
R1 = os.path.abspath(os.path.join(OUT, '..', 'r1-structure'))


def rd(n):
    return open(os.path.join(R1, n), encoding='utf-8').read()


def e(s):
    return html.escape(s, quote=True)


m_html, d_html = rd('v2-mobile.html'), rd('v3-desktop.html')
R1CSS = re.findall(r'<style>(.*?)</style>', m_html, re.S)[0]
ROWS = json.loads(re.search(r'window\.ROWS=(\[.*?\]);', m_html, re.S).group(1))
DARKVARS = re.search(r':root\[data-theme=dark\]\{(.*?)\}', R1CSS, re.S).group(1)

# Hypothetical AskSnippet text (Story 4.2) and the real fallback today (detector pattern label, design/measurements.md s2).
FB = {'question': 'Waiting for explicit user input', 'error': 'Error state detected', 'idle': 'Session idle - ready for next task',
      'done': 'Task completed successfully', 'commit': 'Uncommitted changes ready to commit'}
SNIP = {
    'Pick migration strategy': 'Which migration strategy? Expand then contract, big-bang cutover, or dual write',
    'Name the new package': 'Package name? sessionlint or sessionguard',
    'Choose log format': 'Log format? JSON lines or logfmt',
    'Pin tool versions': 'Pin tool versions? All, or majors only',
    'Rename token scope': 'Token scope name? read:queue or queue:read',
    'Bazel cutover step S3': 'bazel build //... failed: exit status 1 (//session:session_test)',
    'Docs coverage sweep': 'Finished the docs coverage sweep: 14 pages updated, 2 flagged. Ready for the next task.',
    'Mobile input audit': 'Audited 9 input sites and found 2 IME gaps. Ready for the next task.',
    'Ship PR #2091': 'PR #2091 opened: fixes ghostty link hit-testing. Branch diverged from main.',
    'Rename flagsvc helper': 'Renamed 3 helpers in flagsvc, tests pass. PR ready for review.',
    'Which port block?': 'Port block? 62871-62880 or 63100-63110',
    'Review PR comments': 'Replied to 6 review comments; 2 need your call. Ready for the next task.',
    'Update dashboards': '3 files changed under ops/dash (queue.json, sessions.json, +1). Ready to commit.',
    'Backfill registry': 'Backfilled 212 registry rows. PR #2094 is open.',
}
# Real stale-row text: detection.FormatDuration gives "31m 12s" / "5h 12m" (session/detection/idle.go:444-455),
# context string at session/review_queue_determiner.go:313-314.
STUCK = {'Refactor streamhub': '31m 12s', 'Fix flaky e2e': '18m 40s', 'Waiting on CI helper': '28m 5s'}
SEVR = {'critical': 0, 'high': 1, '': 1, 'medium': 2, 'low': 3}  # ReviewQueuePanel.tsx sort: unrecorded ranks with high (riskLevel.ts:8-16)
NEED = {'approval', 'question', 'plan', 'owner', 'stuck', 'error', 'commit'}  # R1's "need you" tier
for r in ROWS:
    r['snip'] = SNIP.get(r['title']) if r['needs'] else None
    r['fb'] = FB.get(r['k']) if r['needs'] else None
    if r['needs'] and not r['snip']:
        raise SystemExit('missing snippet for ' + r['title'])
    for f in ('ask', 'pre', 'note'):
        if f in r and r[f]:
            r[f] = r[f].replace(' (approve_plan)', '').replace(' (guidance request)', '')
    if r['title'] in STUCK:
        r['ask'] = 'No activity for %s - session may be stuck or waiting' % STUCK[r['title']]
        r['pre'] = r['ask']
    r['ask_orig'] = r['ask']
    if r['needs']:
        r['ask'] = r['snip']
    # Honest severity: risk_level exists only on hook-backed approvals (session/review_queue_poller.go:1079;
    # the panel renders SeverityBadge only with metadata.pending_approval_id, ReviewQueuePanel.tsx:1144-1146).
    r['sevF'], r['glyphF'], r['sevNameF'] = r['sev'], r['glyph'], r['sevName']
    if r['k'] != 'approval':
        r['sev'], r['glyph'], r['sevName'] = '', '', ''
# Default order = the real default sort (severity, unrecorded ranks with high), tier "needs you" first (R1 strip);
# oldest first inside equal severity is a PROPOSED tie-break.
ROWS.sort(key=lambda r: (0 if r['k'] in NEED else 1, SEVR[r['sev']], -r['min']))
ORDER_NOTE = ('Sorted by severity (Critical, then High and Not recorded together, then Medium, then Low), then oldest first; '
              'the "needs you" tier comes before informational rows.')


def lead(r, snippet=True):
    return 'ask' if (r['k'] == 'approval' or (r['needs'] and snippet)) else 'title'


GLYPH = {'approval': 'A', 'question': 'Q', 'plan': 'P', 'owner': 'O', 'stuck': 'S', 'error': 'E', 'idle': 'I', 'done': 'C',
         'commit': 'U', 'working': 'W', 'ended': 'X'}
SEV = {'critical': ('\u25b2\u25b2', 'Critical'), 'high': ('\u25b2', 'High'), 'medium': ('\u25a0', 'Medium'), 'low': ('\u25cf', 'Low')}

VARIANTS = {
    'a': ('A', 'Reason-led', 'Line 1 reason chip, severity, age; line 2 title; line 3 ask (2 lines). 96 px; 76 px with the desktop pane open.'),
    'b': ('B', 'Dense, reason rail', 'Title, severity token, age; line 2 reason chip plus ask (1 line, approvals 2 lines). Left rail = reason pattern, Critical = red. 56 px (approval 78 px); 56 px with the pane open.'),
    'c': ('C', 'Ask-first where the ask decides', 'Approval (and, with AskSnippet, question and result) rows lead with the ask; every other row leads with the title. Meta line: reason icon + label, severity, age. 104 px; 80 px with the pane open.'),
    'd': ('D', 'Age-first column', 'Time in queue (age over short severity token) leads; reason chip and title on line 1; ask (2 lines) on line 2. 72 px; 58 px with the pane open.'),
    'e': ('E', 'Hybrid: age column + literal text', 'D\'s age column with A\'s literal "Severity not recorded" in the left column; the reason chip leads the ask text; larger type (age 16 px bold, chip and severity 13 px). 76 px; 64 px with the pane open.'),
}
HEIGHT = {'a': 96, 'b': 56, 'c': 104, 'd': 72, 'e': 76}
HEIGHT_B_APPROVAL = 78
COMPACT = {'a': 76, 'b': 56, 'c': 80, 'd': 58, 'e': 64}


def agetxt(m):
    return '<1m' if m == 0 else '%dm' % m if m < 60 else '%dh' % (m // 60) if m < 1440 else '%dd' % (m // 1440)


def agelong(m):
    if m == 0:
        return 'under a minute'
    if m < 60:
        return '%d minute%s' % (m, '' if m == 1 else 's')
    if m < 1440:
        return '%d hour%s' % (m // 60, '' if m // 60 == 1 else 's')
    return '%d day%s' % (m // 1440, '' if m // 1440 == 1 else 's')


def mk(**k):
    d = dict(n=99, k='approval', label='Approval', title='', min=5, sev='', sevName='', repo='', ask='', needs=False, fb=None, snip=None, pending=False, ro=False)
    d.update(k)
    return d


def sev_html(r):
    if r.get('ro'):
        return '<span class="sev" aria-hidden="true"></span>'
    if r['sev']:
        g, n = SEV[r['sev']]
        return '<span class="sev sev-%s" aria-hidden="true"><span class="sg">%s</span> <span class="sw">%s</span></span>' % (r['sev'], g, n)
    return ('<span class="sev nosev" aria-hidden="true"><span class="sg">?</span><span class="sw"><span class="full">Severity not recorded</span>'
            '<span class="short">No severity</span></span></span>')


def sev_name(r):
    if r.get('ro'):
        return ''
    return ('%s severity' % SEV[r['sev']][1]) if r['sev'] else 'Severity not recorded'


def rname(r, ask, a_l):
    """Accessible name, urgent facts first (UX-30 order): reason, severity, age, then title and ask."""
    head = r['label']
    if sev_name(r):
        head += ', ' + sev_name(r)
    head += ', ' + a_l
    return '%s: %s. %s.' % (head, r['title'], ask.rstrip('.'))


def row_li(i, r, *, cls='', tab=None, hidden=None, agev=None, agel=None, snippet=True, state=''):
    """One list item. The only focusable child is the stretched title button; everything else is aria-hidden."""
    fbmode = (not snippet) and r['needs']
    ask = (r['fb'] if fbmode else r['ask'])
    sev = r['sev'] or 'none'
    a_s = agev if agev is not None else r.get('agev') or agetxt(r['min'])
    if r.get('ro'):
        a_l = agel or r.get('agel') or 'Last activity %s ago' % agelong(r['min'])
    else:
        a_l = (agel or agelong(r['min'])) + ' in queue'
    a_l = a_l[0].upper() + a_l[1:]
    nm = rname(r, ask, a_l)
    if tab is None:
        tab = 0 if i == 0 else -1
    hid = ' hidden' if (r['pending'] if hidden is None else hidden) else ''
    needs = ' data-needs' if (r['needs'] and snippet) else ''
    fb = ' data-fb' if fbmode else ''
    lbl_fb = ''
    if r['needs']:
        nmfb = rname(r, r['fb'], a_l)
        lbl_fb = ' data-lbl-fb="%s" data-lbl-snip="%s"' % (e(nmfb), e(nm))
    return ('<li%s data-i="%d"%s><div class="row%s" data-kind="%s" data-sev="%s" data-lead="%s"%s%s><i class="rail s-%s rk-%s" aria-hidden="true"></i>'
            '<span class="kind k-%s" aria-hidden="true"><b class="gl">%s</b><span class="kt">%s</span></span>%s'
            '<span class="age" aria-hidden="true">%s</span>'
            '<button type="button" class="title" tabindex="%d" aria-label="%s">%s</button>'
            '<div class="l3" aria-hidden="true">%s</div></div></li>') % (
        hid, i, lbl_fb, (' ' + cls) if cls else '', r['k'], sev, lead(r, snippet), needs, fb, sev, r['k'], r['k'], GLYPH[r['k']], e(r['label']), sev_html(r), a_s, tab, e(nm), e(r['title']), e(ask))


def list_ul(label, rows=None, **kw):
    rows = ROWS if rows is None else rows
    return '<ul class="list" aria-label="%s">' % e(label) + ''.join(row_li(i, r, **kw) for i, r in enumerate(rows)) + '</ul>'


PRELUDE = r'''(function(){var Q=new URLSearchParams(location.search),B=document.body;
if(Q.get('ann')==='0')B.classList.add('noann');
function nameOf(r,ask){var s=r.sev?({critical:'Critical',high:'High',medium:'Medium',low:'Low'}[r.sev]+' severity'):'Severity not recorded';return s}
if(Q.get('snippet')==='0'){B.classList.add('nosnip');ROWS.forEach(function(r){if(r.needs)r.ask=r.fb});
 [].forEach.call(document.querySelectorAll('li[data-lbl-fb]'),function(li){var row=li.querySelector('.row');row.setAttribute('data-fb','');row.removeAttribute('data-needs');row.setAttribute('data-lead','title');li.querySelector('.l3').textContent=ROWS[+li.dataset.i].fb;li.querySelector('.title').setAttribute('aria-label',li.dataset.lblFb)});
 var cp=document.querySelector('.r2cap .lg');if(cp)cp.remove()}
if(Q.get('sev')==='future'){var G={critical:'\u25b2\u25b2',high:'\u25b2',medium:'\u25a0',low:'\u25cf'},N={critical:'Critical',high:'High',medium:'Medium',low:'Low'};
 [].forEach.call(document.querySelectorAll('.list li[data-i]'),function(li){var r=ROWS[+li.dataset.i];if(!r.sevF||r.sev===r.sevF)return;
  var old=r.sev?N[r.sev]+' severity':'Severity not recorded';r.sev=r.sevF;r.glyph=r.glyphF;r.sevName=r.sevNameF;
  var row=li.querySelector('.row');row.setAttribute('data-sev',r.sev);var rl=row.querySelector('.rail');rl.className=rl.className.replace(/s-\w+/,'s-'+r.sev);
  var sv=row.querySelector('.sev');sv.className='sev sev-'+r.sev;sv.innerHTML='<span class="sg">'+G[r.sev]+'</span><span class="sw">'+N[r.sev]+'</span>';
  var t=li.querySelector('.title');t.setAttribute('aria-label',t.getAttribute('aria-label').replace(old,N[r.sev]+' severity'));
  if(li.dataset.lblFb)li.dataset.lblFb=li.dataset.lblFb.replace(old,N[r.sev]+' severity')});
 var cp=document.querySelector('.r2cap');if(cp){cp.classList.add('hyp');cp.textContent='HYPOTHETICAL: severities below are invented; only approvals have a source today'}}
var mo=new MutationObserver(function(ms){ms.forEach(function(m){var l=m.target;if(l.classList.contains('inl'))l.removeAttribute('aria-hidden');else l.setAttribute('aria-hidden','true')})});
[].forEach.call(document.querySelectorAll('.row .l3'),function(l){mo.observe(l,{attributes:true,attributeFilter:['class']})});
})();'''


def toggles(file):
    return ('<p class="legend">Toggles: <a href="%s?snippet=0">no AskSnippet (today)</a> <a href="%s">with AskSnippet</a> '
            '<a href="%s?sev=future">hypothetical severities (invented)</a> '
            '<a href="%s?ann=0">hide annotation</a> <a href="%s?theme=dark">dark</a> <a href="%s?theme=light">light</a> '
            '<a href="%s?state=offline">offline</a> <a href="%s?state=actfail">action failed</a> <a href="%s?state=handled">already handled</a> '
            '<a href="%s?state=loading">loading</a></p>' % ((file,) * 10))


def nav(v, cur):
    s = ['<a href="index.html">Summary</a>']
    for k, (L, nm, _) in VARIANTS.items():
        s.append('<a href="%s-mobile.html"%s>%s mobile</a> <a href="%s-desktop.html"%s>%s desktop</a> <a href="%s-states.html"%s>%s states</a>' % (
            k, ' aria-current="page"' if cur == k + '-mobile' else '', L, k, ' aria-current="page"' if cur == k + '-desktop' else '', L,
            k, ' aria-current="page"' if cur == k + '-states' else '', L))
    return '<p>%s</p>' % ' &middot; '.join(s)


LEGEND = ('<p class="legend">Legend: <b>&#8225;</b> at the start of an ask marks text that <b>needs AskSnippet (Story 4.2)</b>; '
          'with <code>?snippet=0</code> the row shows today\'s detector label instead (no marker). Severity exists only on hook-backed approvals; '
          'every other row reads "Severity not recorded" (see <code>?sev=future</code> for the invented version). Working and Ended rows are in the states page.</p>')

CAP = ('<p class="r2cap" data-r2cap>Severity first, then oldest<span class="lg"> &middot; &#8225; needs AskSnippet (Story 4.2)</span></p>')


def interactive(v, desk):
    L, nm, one = VARIANTS[v]
    src = d_html if desk else m_html
    h = src
    # swap the list
    h = re.sub(r'<ul class="list"[^>]*>.*?</ul>', lambda m: CAP + list_ul('Review queue, 20 items: 14 need you, 6 informational'), h, count=1, flags=re.S)
    h = re.sub(r'window\.ROWS=\[.*?\];', lambda m: 'window.ROWS=' + json.dumps(ROWS, ensure_ascii=False) + ';', h, count=1, flags=re.S)
    # R1 JS patches: default sort = severity (real default), unrecorded ranks with high, needs-you tier first, no middle ellipsis
    h = h.replace("sortM='old'", "sortM='sev'", 1)
    h = h.replace("var SEVR={critical:0,high:1,'':1.5,medium:2,low:3};", "var SEVR={critical:0,high:1,'':1,medium:2,low:3};", 1)
    h = h.replace("var ra=ROWS[a],rb=ROWS[b];if(sortM==='sev')", "var ra=ROWS[a],rb=ROWS[b],ta=NEED[ra.k]?0:1,tb=NEED[rb.k]?0:1;if(ta!==tb)return ta-tb;if(sortM==='sev')", 1)
    h = h.replace("function fitAsks(){if(!lis.length)return;", "function fitAsks(){return;if(!lis.length)return;", 1)
    h = h.replace('</script>', '</script><script>' + PRELUDE + '</script>', 1)
    title = 'R2 %s %s %s' % (L, nm, 'desktop (V3 shell)' if desk else 'mobile 390x844 (V2 shell)')
    h = re.sub(r'<title>.*?</title>', '<title>%s</title>' % title, h, count=1)
    h = h.replace('</style>', COMMON + '</style>', 1)
    h = re.sub(r'<body data-v="(\d)">', r'<body data-v="\1" data-r2="%s" data-shell="%s">' % (v, 'v3' if desk else 'v2'), h, count=1)
    file = '%s-%s.html' % (v, 'desktop' if desk else 'mobile')
    head = '<header class="ph"><h1>%s</h1></header>' % title
    h = re.sub(r'<header class="ph">.*?</header>', lambda m: head, h, count=1, flags=re.S)
    hb = ' (approval rows %d px: 2-line command)' % HEIGHT_B_APPROVAL if v == 'b' else ''
    note = ('<div class="r2n"><h2>Navigate and toggle</h2>' + nav(v, file[:-5]) + toggles(file) + LEGEND + '<h2>%s notes</h2><p>%s</p><p>R1 shell reused (strip, tray, pane, focus manager, Undo stack, inert layers); only the row differs. '
            'Sort order: <b>%s</b> This is the app\'s real default (<code>ReviewQueuePanel.tsx:172-177,596</code>, <code>riskLevel.ts:8-16</code>); oldest-first inside a severity is a <b>proposed</b> tie-break. '
            'Row height %s. Asks end with an ellipsis after their last line: an approval command is never middle-truncated (the head, verb and first arguments always show). '
            'The whole row is one <code>&lt;button&gt;</code> target (the title stretches over the row); every other child is aria-hidden and the button name carries reason, severity, age, title and ask, in that order. '
            'The Working lane list is R1\'s and is not restyled here (see the states page for Working and Ended rows).</p></div>') % (
        L, e(one), ORDER_NOTE, '%d px (phone/narrow list)%s' % (HEIGHT[v], hb) + (', %d px compact with the desktop pane open (one-line ask), ' % COMPACT[v] if desk else ', ') + '48-56 px single-line when the list is 700 px or wider')
    h = re.sub(r'<div class="note">.*?</div>', lambda m: note, h, count=1, flags=re.S)
    h = re.sub(r'<p>Terminal: .*?</p>', '', h, count=1, flags=re.S)
    return h


# ---------------------------------------------------------------- states page
def cells(label, rows, width=390, theme='', **kw):
    return '<div class="cell" style="width:%dpx"><b>%s</b>%s</div>' % (
        width, e(label), list_ul(label, rows, **kw).replace('<ul class="list"', '<ul class="list" style="width:%dpx;max-width:100%%"' % width, 1))


def one(r, cls='', **kw):
    return list_ul(r['title'], [r], **dict(kw, cls=cls, tab=-1))


def cell(label, r, cls='', width=390, **kw):
    ul = one(r, cls, **kw).replace('<ul class="list"', '<ul class="list" style="width:%dpx;max-width:100%%"' % width, 1)
    return '<div class="cell" style="width:%dpx;max-width:100%%"><b>%s</b>%s</div>' % (width, e(label), ul)


def S(kind, label, title, m, sev, ask, needs=False, fb=None, ro=False):
    return mk(k=kind, label=label, title=title, min=m, sev=sev, sevName=SEV[sev][1] if sev else '', ask=ask, needs=needs, fb=fb, snip=ask if needs else None, ro=ro)


REASON_SAMPLES = [
    S('approval', 'Approval', 'Rework queue strip', 14, 'high', 'Bash: git push --force-with-lease origin feat/queue-strip'),
    S('question', 'Question', 'Pick migration strategy', 8, '', 'Which migration strategy? Expand then contract, big-bang cutover, or dual write', True, FB['question']),
    S('plan', 'Plan review', 'Split session hub', 22, '', 'Plan awaiting approval'),
    S('owner', 'Owner action', 'License header', 19, '', 'Waiting for your decision'),
    S('idle', 'Idle', 'Docs coverage sweep', 4, '', 'Finished the docs coverage sweep: 14 pages updated, 2 flagged. Ready for the next task.', True, FB['idle']),
    S('stuck', 'Stuck', 'Refactor streamhub', 31, '', 'No activity for 31m 12s - session may be stuck or waiting'),
    S('error', 'Error', 'Bazel cutover step S3', 5, '', 'bazel build //... failed: exit status 1 (//session:session_test)', True, FB['error']),
    S('done', 'Complete', 'Ship PR #2091', 3, '', 'PR #2091 opened: fixes ghostty link hit-testing. Branch diverged from main.', True, FB['done']),
    S('commit', 'Uncommitted', 'Update dashboards', 1, '', '3 files changed under ops/dash (queue.json, sessions.json, +1). Ready to commit.', True, FB['commit']),
    S('working', 'Working', 'Index the docs tree', 0, '', 'Working: last output 12 seconds ago. Nothing needed from you.', ro=True),
    S('ended', 'Ended', 'Spike: tmux control mode', 3, '', 'Session ended 3 minutes ago. Skip to remove it, or open it.', ro=True),
]
# Working/Ended age is time since last activity / end
REASON_SAMPLES[-2].update(min=0, agev='12s', agel='last activity 12 seconds ago')
REASON_SAMPLES[-1].update(agev='3m', agel='ended 3 minutes ago')

LONG_T = 'Reconcile the session-store migration with the legacy JSON importer and the ent schema drift check'
LONG_A = ('Bash: find /home/tstapler/.stapler-squad/workspaces -name "*.orig" -type f -mtime +30 -print0 | xargs -0 rm -v --one-file-system '
          '&& git -C /home/tstapler/code/github.com/tstapler/stapler-squad worktree prune --verbose')


def agepair(r):
    return dict(agev=r.get('agev'))


def states_page(v):
    L, nm, one_line = VARIANTS[v]
    out = []
    A = out.append
    # 1 reason x state
    A('<h2 id="reasons">1. Every reason x unselected / selected / focused / pressed (390 px list, light)</h2><p>Focused = the dashed focus ring that R1 draws for keyboard focus; pressed = overlay while the pointer is down. &#8225; marks text that needs AskSnippet (Story 4.2). Working and Ended are read-only lane rows (no severity; age = last activity / time since end).</p>')
    for r in REASON_SAMPLES:
        kw = dict(agev=r.get('agev'))
        A('<h3>%s</h3><div class="cells">' % e(r['label']))
        for lab, cls in (('unselected', ''), ('selected', 'cur'), ('focused', 'foc'), ('pressed', 'press')):
            A(cell(lab, r, cls, **kw))
        A('</div>')
    # 2 severity
    A('<h2 id="severity">2. Severity: what exists today (hook-backed approvals only) and the not-recorded form</h2><p>Severity comes from <code>metadata.risk_level</code>, written only for a hook-backed approval (<code>session/review_queue_poller.go:1079</code>); the panel shows a badge only when <code>metadata.pending_approval_id</code> exists (<code>ReviewQueuePanel.tsx:1144-1146</code>). Every other row reads "Severity not recorded" (B and D: short token, full text in the accessible name). Empty is never shown as Low.</p><div class="cells">')
    base = REASON_SAMPLES[0]
    for s_ in ('critical', 'high', 'medium', 'low', ''):
        r = dict(base, sev=s_, sevName=SEV[s_][1] if s_ else '', title='Run the integration suite', ask='Bash: go test ./server/... -count=1 -race')
        A(cell(SEV[s_][1] if s_ else 'approval with empty risk_level (never Low)', r))
    A('</div><h3>Hypothetical: severity on non-approval rows (invented, no data source; would need new backend work)</h3><div class="cells">')
    for r in (REASON_SAMPLES[5], REASON_SAMPLES[6], REASON_SAMPLES[4]):
        A(cell(r['label'] + ' (hypothetical Medium / High / Low)', dict(r, sev={'stuck': 'medium', 'error': 'high', 'idle': 'low'}[r['k']], sevName={'stuck': 'Medium', 'error': 'High', 'idle': 'Low'}[r['k']])))
    A('</div>')
    # 3 long
    A('<h2 id="long">3. Long title, long ask, very old age (fixed height, clamped)</h2><div class="cells">')
    A(cell('long title', dict(base, title=LONG_T, min=14)))
    A(cell('long command ask', dict(base, title='Prune stale worktrees', ask=LONG_A, sev='critical', sevName='Critical')))
    A(cell('long question ask', dict(REASON_SAMPLES[1], ask='Which migration strategy should we use for the ent schema split given that the legacy importer still writes JSON and two backlog items depend on the old tables, and is a dual-write window acceptable?')))
    A(cell('very old (18 days)', dict(REASON_SAMPLES[5], min=18 * 1440 + 30, ask='No activity for 432h 0m - session may be stuck or waiting')))
    A(cell('old (5 hours)', dict(REASON_SAMPLES[5], min=5 * 60 + 12, ask='No activity for 5h 12m - session may be stuck or waiting')))
    A('</div><p class="cap">Truncation: every ask ends with an ellipsis after its last line (<code>line-clamp</code>); a command is never middle-truncated, so the verb, flags and first arguments always show. Stale rows show one line (the generic tail is cut first). Full text is always in the button name and the detail pane.</p>')
    # 4 no snippet vs snippet
    A('<h2 id="snippet">4. With and without AskSnippet (Story 4.2)</h2><p>Left: target, marked &#8225; because the text does not exist in <code>ReviewItem</code> today. Right: what ships if 4.2 is not done (the detector pattern label, measurements.md section 2). Hook-backed approvals, Stuck (<code>detection.FormatDuration</code> text) and Plan/Owner rows are not affected.</p><div class="cells">')
    for r in [x for x in REASON_SAMPLES if x['needs']][:5]:
        A(cell(r['label'] + ' with snippet', r))
        A(cell(r['label'] + ' without (fallback)', r, snippet=False))
    A('</div>')
    # 5 states
    A('<h2 id="states">5. Row-level states</h2><div class="cells">')
    ap = REASON_SAMPLES[0]
    A(cell('Action failure (inline, still actionable)', dict(ap, ask='\u26a0 Approve didn\u2019t send. Retry or skip.')).replace('<div class="l3" aria-hidden="true">', '<div class="l3 inl err">', 1).replace('class="title" tabindex="-1" aria-label="', 'class="title" tabindex="-1" aria-label="Action failed. ', 1))
    A(cell('Already handled (no error styling)', dict(ap, ask='Already handled elsewhere. Moving on.')).replace('<div class="l3" aria-hidden="true">', '<div class="l3 inl">', 1))
    A(cell('Auto-resolved by rule', dict(ap, ask='Auto-resolved by rule "allow go test", no action needed. Why?')).replace('<div class="l3" aria-hidden="true">', '<div class="l3 inl">', 1))
    A(cell('Expired approval (Skip only)', dict(ap, ask='Expired. The agent is no longer waiting. Skip to remove.')).replace('<div class="l3" aria-hidden="true">', '<div class="l3 inl">', 1))
    A('<div class="cell"><b>Skeleton / loading row (real row height)</b><ul class="list" style="width:390px;max-width:100%" aria-hidden="true">' + '<li class="sk"><i style="width:55%"></i><i style="width:30%"></i><i style="width:80%"></i></li>' * 3 + '</ul></div>')
    A('</div>')
    A('<h3>Offline / stale: writes disabled (tray and band state; the row itself is unchanged)</h3><div class="cells">')
    for lab, bt, ic in (('Offline', 'Offline', '\u2715'), ('Stale 6m', 'Showing data from 6m ago', '\u25f7')):
        A('<div class="cell"><b>%s</b><div class="mini"><div class="band"><button class="band-b"><span aria-hidden="true">%s</span> <span>%s</span> <span class="act">Retry</span></button></div>%s'
          '<div class="dock"><div class="tray"><div class="tgt warn">Needs connection. Approve, Deny and Skip are off.</div><div class="trow"><button class="btn nav" disabled aria-label="Previous">&lsaquo;</button><button class="btn deny" disabled>Deny</button><button class="btn pri" disabled>Approve</button><button class="btn" disabled>Skip</button><button class="btn nav" disabled aria-label="Next">&rsaquo;</button></div></div></div></div></div>' % (
              lab, ic, bt, one(dict(ap), 'cur')))
    A('</div>')
    # 6 dark
    A('<h2 id="dark">6. Dark theme (every reason, unselected and selected)</h2><div class="thm-dark" data-theme-scope="dark"><div class="cells">')
    for r in REASON_SAMPLES:
        A(cell(r['label'] + ' (dark)', r, agev=r.get('agev')))
        A(cell(r['label'] + ' selected (dark)', r, 'cur', agev=r.get('agev')))
    A('</div></div>')
    # 7 widths
    A('<h2 id="widths">7. Width ladder (list container width)</h2>')
    for w in (160, 195, 260, 320, 360, 390, 430, 457, 580, 640, 760, 1100):
        A('<h3>%d px</h3><div class="wrap"><div class="cells">' % w + ''.join(cell('%s at %d' % (r['label'], w), r, width=w, agev=r.get('agev')) for r in (REASON_SAMPLES[0], REASON_SAMPLES[1], REASON_SAMPLES[4], REASON_SAMPLES[5])) + '</div></div>')
    # 8 anatomy
    A(anatomy(v))
    body = ''.join(out)
    css = R1CSS + COMMON + GALLERY + '.thm-dark{%s}' % DARKVARS + '.thm-dark .row .k-approval{}'
    ttl = 'R2 %s %s: state gallery and row anatomy' % (L, nm)
    head = '<header class="ph"><h1>%s</h1><p>%s</p>%s<p class="legend">Static page (no R1 script). Jump: <a href="#reasons">reasons</a> <a href="#severity">severity</a> <a href="#long">long</a> <a href="#snippet">snippet</a> <a href="#states">states</a> <a href="#dark">dark</a> <a href="#widths">widths</a> <a href="#anatomy">anatomy</a></p></header>' % (ttl, e(one_line), nav(v, v + '-states'))
    return page(ttl, css, '<body data-r2="%s">' % v, '<main class="gal" aria-label="%s">%s%s</main>' % (e(ttl), head, body))


def page(title, css, body_open, body):
    cnt = [0]

    def lab(m):
        cnt[0] += 1
        return '<div class="wrap" tabindex="0" role="region" aria-label="Scrollable content %d">' % cnt[0]
    body = re.sub(r'<div class="wrap">', lab, body)
    return ('<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">'
            '<meta name="color-scheme" content="light dark"><title>%s</title><style>%s</style></head>%s%s<script>(function(){var q=new URLSearchParams(location.search);if(q.get("theme"))document.documentElement.setAttribute("data-theme",q.get("theme"))})()</script></body></html>') % (e(title), css, body_open, body)

# ---------------------------------------------------------------- anatomy table
def anatomy(v):
    L, nm, one_line = VARIANTS[v]
    pos = {
        'a': {'reason': 'Line 1, left: bordered chip, 13 px bold (label text; border style by reason)', 'sev': 'Line 1, after the chip, 13 px: glyph + word; unknown reads "? Severity not recorded" in full (short token below a 340 px list)',
              'age': 'Line 1, right, 14 px semibold', 'title': 'Line 2, bold 16 px', 'ask': 'Line 3, 14 px, 2-line clamp (1 line with the desktop pane open)'},
        'b': {'reason': 'Line 2, left: bordered chip 13 px bold; the left rail repeats the reason (solid = needs a decision, striped = stuck/error, dotted = informational) and turns red 14 px wide for Critical', 'sev': 'Line 1, right of title, 13 px: glyph + word; unknown reads "? No severity" (short, muted). Nothing else depends on severity, so most rows carry only the muted token',
              'age': 'Line 1, far right, 14 px', 'title': 'Line 1, bold 16 px', 'ask': 'Line 2 after the chip, 14 px, 1-line clamp; <b>approval rows are 78 px with a 2-line command</b> (never middle-truncated)'},
        'c': {'reason': 'Meta line, left: letter icon + label, 13 px bold', 'sev': 'Meta line, after the reason, 13 px: glyph + word; unknown reads "? Severity not recorded" in full (short token below a 340 px list)',
              'age': 'Meta line, right, 14 px', 'title': 'Ask-led rows (approval; question and result rows once AskSnippet exists): line 2, 14 px muted. Every other row: line 1, bold 16 px', 'ask': 'Ask-led rows: line 1, 16 px semibold, 2-line clamp. Other rows: line 2, 14 px muted'},
        'd': {'reason': 'Line 1, bordered chip after the age column, 13 px bold', 'sev': 'Age column, under the age, 13 px: glyph over word; unknown reads "? / No severity" (short, muted)',
              'age': 'Left column, 16 px bold (the sort key)', 'title': 'Line 1 after the chip, bold 16 px', 'ask': 'Line 2, 14 px, 2-line clamp (1 line with the desktop pane open)'},
        'e': {'reason': 'Bordered chip, 13 px bold, leads the ask text (text indent, same line); the chip is the first thing in the ask', 'sev': 'Left column under the age, 13 px, wraps to two lines: "? Severity / not recorded" (literal text; short token below a 340 px list)',
              'age': 'Left column, 16 px bold (the sort key)', 'title': 'Line 1, full width of the right column, bold 16 px', 'ask': 'Lines 2-3 right column, 14 px, 2-line clamp (1 line with the desktop pane open); indented past the chip'},
    }[v]
    rows = [
        ('Reason', '<code>ReviewItem.reason</code> (<code>AttentionReason</code>); Working and Ended from <code>status</code>/<code>working_state</code>', pos['reason'], 'Never truncated (labels are 4-12 characters; Uncommitted is the longest). Chip text, never colour only.', 'Part of the button name, first: "Approval, ..."'),
        ('Title', '<code>ReviewItem.session_name</code>', pos['title'], 'One line, end ellipsis; full text in the button name and the detail pane.', 'The stretched <code>&lt;button&gt;</code> text; its <code>aria-label</code> is the composed name below'),
        ('Ask', 'Approval: <code>metadata.tool_name</code> + <code>tool_input_command</code> / <code>tool_input_file</code> (hook-backed, exists, <code>review_queue_poller.go:1070-1072</code>). Stuck: <code>context</code> (exists, text from <code>detection.FormatDuration</code>, e.g. "31m 12s"). Plan: "Plan awaiting approval"; Owner: "Waiting for your decision" (the current page text, <code>review-queue/page.tsx:334,356</code>). Question, Idle, Error, Complete, Uncommitted: <b>needs AskSnippet (Story 4.2)</b>; fallback <code>context</code> (pattern label)', pos['ask'],
         '<b>End ellipsis only. A command is never middle-truncated</b>: the verb, flags and first arguments always show; the tail may be cut (full text in the pane and the button name). Approvals get 2 lines on the phone (B: 78 px rows). Stale rows clamp to one line (the repeated "stuck or waiting" tail is cut first).', 'Last sentence of the button name, full untruncated text; the visual copy is <code>aria-hidden</code> (no duplicate)'),
        ('Severity', '<code>metadata.risk_level</code>, <b>only on hook-backed approvals</b> (<code>review_queue_poller.go:1079</code>; badge rendered only with <code>pending_approval_id</code>, <code>ReviewQueuePanel.tsx:1144-1146</code>). Every other row, and an approval with an empty value, shows "Severity not recorded", never Low (ADR-001, UX-9)', pos['sev'], 'Never truncated; short token only where the variant says so (UX-9 amendment needs the owner).', 'Second item of the name: "High severity" or "Severity not recorded"; Working/Ended rows omit it'),
        ('Age', '<code>ReviewItem.detected_at</code> (time in queue, H9); Working/Ended: <code>last_activity</code>', pos['age'], 'Never truncated: 12s, 14m, 5h, 18d; under a minute shows &lt;1m.', 'Third item of the name: "14 minutes in queue" (Working: "Last activity 12 seconds ago")'),
        ('Whole row', 'n/a', '%d px fixed (phone list)%s; %d px with the desktop pane open (list 420-699 px); 48-56 px when the list is 700 px or wider; 150 px at 260 px or narrower' % (HEIGHT[v], ' (approval 78 px)' if v == 'b' else '', COMPACT[v]), 'Fixed height per reason; nothing grows with content.', '<code>&lt;li&gt;</code> in <code>&lt;ul aria-label&gt;</code>; one tab stop (roving), one 44 px+ target (button stretched with <code>::after</code>). Note for Story 4.6: UX-30/S5 want a button or option role; selection is <code>aria-current</code> here (R1 behaviour), decide between <code>aria-current</code>, <code>aria-pressed</code> and a listbox <code>option</code>'),
        ('Not on the row', 'path, program, branch, tags, repo (UX-10)', 'Detail pane / detail screen', 'n/a', 'n/a'),
    ]
    t = ''.join('<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>' % r for r in rows)
    ex = REASON_SAMPLES[0]
    name = rname(ex, ex['ask'], agelong(ex['min']) + ' in queue')
    return ('<h2 id="anatomy">8. Row anatomy spec: variant %s (%s)</h2><div class="wrap"><table class="tbl"><thead><tr><th>Field</th><th>Source (proto / data)</th><th>Placement and type</th><th>Truncation rule</th><th>Accessible name / role</th></tr></thead><tbody>%s</tbody></table></div>'
            '<p class="cap">Example composed name: <code>%s</code></p>') % (L, nm, t, e(name))


# ---------------------------------------------------------------- index
def crit_positions():
    """1-based position of the Critical approval and of every approval in the default order (needs-you rows, hidden 'new' rows excluded)."""
    vis = [r for r in ROWS if not r['pending']]
    return {r['title']: i + 1 for i, r in enumerate(vis)}


def index():
    dens = {}
    p = os.path.join(HERE, 'density.json')
    if os.path.exists(p):
        dens = json.load(open(p))
    css = R1CSS + COMMON + GALLERY + '.thm-dark{%s}' % DARKVARS
    rows = ''
    for k, (L, nm, one_line) in VARIANTS.items():
        d = dens.get(k, {})

        def g(key):
            return d.get(key, 'n/a')
        rows += ('<tr><td><b>%s</b> %s</td><td>%s</td><td>%s / %s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>' % (
            L, nm, HEIGHT[k] if k != 'b' else '56 (approval 78)', g('m_full'), g('m_part'), g('m_crit'), g('v3_1440_full'), g('v3_1280_full'), g('v3_1024_full'), g('v3_closed_full'), g('v3_1024_closed_full'), g('m_snip0_full')))
    comp = ''
    for k, (L, nm, one_line) in VARIANTS.items():
        comp += ('<div class="cell" data-r2="%s" style="width:390px"><b>%s %s</b>%s</div>' % (
            k, L, e(nm), list_ul('Variant %s sample, first 8 items' % L, ROWS[:8], tab=-1).replace('<ul class="list"', '<ul class="list" style="width:390px;max-width:100%"', 1)))
    wide = ''
    for k, (L, nm, one_line) in VARIANTS.items():
        wide += ('<div class="cell" data-r2="%s" style="width:1100px;max-width:100%%"><b>%s wide list (1100 px)</b>%s</div>' % (
            k, L, list_ul('Variant %s wide sample' % L, ROWS[:4], tab=-1).replace('<ul class="list"', '<ul class="list" style="width:1100px;max-width:100%"', 1)))
    comp_dark = ''.join('<div class="thm-dark cell" data-r2="%s" style="width:390px"><b>%s (dark)</b>%s</div>' % (
        k, VARIANTS[k][0], list_ul('Variant %s dark sample' % VARIANTS[k][0], ROWS[:6], tab=-1).replace('<ul class="list"', '<ul class="list" style="width:390px;max-width:100%"', 1)) for k in VARIANTS)
    links = ''.join('<tr><td><b>%s</b> %s</td><td>%s</td><td><a href="%s-mobile.html">mobile 390x844</a></td><td><a href="%s-desktop.html">desktop V3</a></td><td><a href="%s-states.html">states and anatomy</a></td></tr>' % (
        L, nm, e(one_line), k, k, k) for k, (L, nm, one_line) in VARIANTS.items())
    pos = crit_positions()
    body = ('<main class="gal" aria-label="R2 row anatomy summary"><header class="ph"><h1>R2 row anatomy: summary (round 2 fixes)</h1>'
            '<p>Five row hierarchies for the R1 pick (V3 desktop master-detail list column; V2 phone strip + bottom tray). The R1 shell, tokens and JS are reused; only the row differs. Owner pick: PENDING (see decision.md).</p>'
            '<p><b>Sort order used in every sample:</b> %s This is the app\'s real default sort (<code>ReviewQueuePanel.tsx:172-177</code> default <code>severity</code>; <code>:596</code> comparator; <code>riskLevel.ts:8-16</code> ranks Not recorded with High). '
            'The oldest-first tie-break is <b>proposed</b> (today ties keep the queue\'s natural order); R1\'s strip counts Stuck as needing you, while the determiner marks stale rows low priority (<code>review_queue_determiner.go:312-317</code>), so the tier split is also proposed. '
            'The Critical approval ("Clean build cache") is row %d of the shown list in every variant; with R2\'s old oldest-first sample it was row 8.</p>'
            '<p><b>Severity honesty:</b> only hook-backed approvals carry a severity (<code>review_queue_poller.go:1079</code>, <code>ReviewQueuePanel.tsx:1144-1146</code>); all other rows read "Severity not recorded". Append <code>?sev=future</code> to a mockup to see the invented severities, labelled hypothetical.</p></header>'
            '<h2>Variants</h2><div class="wrap"><table class="tbl"><thead><tr><th>Variant</th><th>Hierarchy</th><th>Phone</th><th>Desktop</th><th>States</th></tr></thead><tbody>%s</tbody></table></div>'
            '<h2>Density (measured by gen/measure.mjs)</h2><div class="wrap"><table class="tbl"><thead><tr><th>Variant</th><th>Row px (phone)</th><th>Rows fully / fully+partly visible, 390x844 (V2 list, 20-item sample)</th><th>Critical approval fully visible at row</th><th>1440x900 V3, pane open</th><th>1280x800 V3, pane open</th><th>1024x768 V3, pane open</th><th>1440x900, pane closed (wide rows)</th><th>1024x768, pane closed</th><th>390x844 without AskSnippet</th></tr></thead><tbody>%s</tbody></table></div>'
            '<p class="cap">"Fully visible" = row bottom within the list box. Phone list box = 844 - strip - sort caption (22 px) - tray - BottomNav. Desktop frames are the true viewport (100dvh, full width), including the 22 px sort caption. Pane open at 1440 gives a 736 px list (wide rows); at 1280 and 1024 the list is 579 and 456 px and uses the compact rows. Measured on static HTML, not the live app.</p>'
            '<h2>Side by side: first 8 items at 390 px (light)</h2><div class="cells">%s</div>'
            '<h2>Side by side: first 6 items (dark)</h2><div class="cells">%s</div>'
            '<h2>Wide list (pane closed, 1100 px): first 4 items</h2><div class="cells">%s</div></main>') % (ORDER_NOTE, pos.get('Clean build cache', 0), links, rows, comp, comp_dark, wide)
    return page('R2 row anatomy: summary', css, '<body>', body)


def main():
    for v in VARIANTS:
        open(os.path.join(OUT, v + '-mobile.html'), 'w', encoding='utf-8').write(interactive(v, False))
        open(os.path.join(OUT, v + '-desktop.html'), 'w', encoding='utf-8').write(interactive(v, True))
        open(os.path.join(OUT, v + '-states.html'), 'w', encoding='utf-8').write(states_page(v))
    open(os.path.join(OUT, 'index.html'), 'w', encoding='utf-8').write(index())
    print('ok', sorted(os.listdir(OUT)))


if __name__ == '__main__':
    main()
