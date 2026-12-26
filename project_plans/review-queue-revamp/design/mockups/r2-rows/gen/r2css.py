"""R2 row-anatomy CSS. Layered on the committed R1 stylesheet (tokens, strip, tray, pane, focus rules).

Every variant uses the same row DOM; only grid areas and type scale differ, so the R1 JS
(roving tabindex, selection, undo, inert overlays) keeps working unchanged.
"""

COMMON = r'''
:root{--prsov:rgba(0,0,0,.07)}
:root[data-theme=dark]{--prsov:rgba(255,255,255,.09)}
@media (prefers-color-scheme:dark){:root:not([data-theme=light]){--prsov:rgba(255,255,255,.09)}}
.thm-dark{--prsov:rgba(255,255,255,.09)}
/* R2 page chrome */
section[aria-labelledby=tg-h],[data-r2] .col:has(#fd){display:none}
.r2n{max-width:960px;padding:8px 16px;color:var(--pfg);font-size:14px}.r2n h2{font-size:16px;margin:8px 0 4px}.r2n p{margin:0 0 6px}.r2n a{color:inherit;display:inline-block;min-height:44px;line-height:44px;padding:0 6px}
.r2n table,.tbl{border-collapse:collapse;width:100%;font-size:13px;background:var(--card);color:var(--fg)}
.r2n th,.r2n td,.tbl th,.tbl td{border:1px solid var(--line);padding:4px 8px;text-align:left;vertical-align:top}
.r2n th,.tbl th{background:var(--dbg)}
.solo .r2n{display:none}
.r2n{overflow-wrap:anywhere}
.r2n code{font:12px ui-monospace,monospace}
.legend{font-size:13px;color:var(--pfg)}
.r2cap{margin:0;padding:2px 12px;font-size:12px;line-height:16px;color:var(--mut);background:var(--bg);border-bottom:1px solid var(--div);flex:none;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
@media (max-width:340px){.r2cap{white-space:normal}}
.noann .r2cap .lg{display:none}
.r2cap.hyp{color:var(--crit);font-weight:700}
/* true viewport frame for the desktop shell (R1 capped it at 1280x800) */
body[data-shell=v3] .desk{max-width:none;height:100dvh;min-height:380px}
body[data-shell=v3] .stage.d{min-height:100dvh}
/* row grid */
[data-r2] .list{container-type:inline-size;container-name:lst}
body[data-shell=v3] .cols:not(.closed):not(.nopane) .list{container-name:lstp}
[data-r2] .sk{height:var(--rh)}
[data-r2] .row{display:grid;position:relative;width:100%;height:var(--rh);padding:var(--rp);column-gap:8px;row-gap:2px;align-content:center;align-items:center;text-align:left;overflow:hidden;background:var(--card);border-bottom:1px solid var(--div)}
[data-r2] .row>*{min-width:0}
[data-r2] .row.cur{background:var(--sel)}
[data-r2] .row:active,[data-r2] .row.press{background-image:linear-gradient(var(--prsov),var(--prsov))}
[data-r2] .row.foc{outline:3px dashed var(--fg);outline-offset:-6px}
[data-r2] .row .rail{display:none}
[data-r2] .row .kind{grid-area:kind;display:inline-flex;align-items:center;gap:4px;justify-self:start;max-width:100%;white-space:nowrap;overflow:hidden;font-size:13px;line-height:14px}
[data-r2] .row .kind .gl{display:none;font-weight:700}
[data-r2] .row .sev{grid-area:sev;display:inline-flex;gap:4px;align-items:center;white-space:nowrap;font-size:13px;overflow:hidden;justify-self:start}
[data-r2] .row .sev .short{display:none}
[data-r2] .row .sev .sg{font-size:13px}
[data-r2] .row .nosev .sg{display:inline-flex;width:16px;height:16px;border:2px dotted currentColor;border-radius:50%;align-items:center;justify-content:center;font-size:12px;line-height:1;font-weight:700;flex:none}
[data-r2] .row .age{grid-area:age;justify-self:end;white-space:nowrap;font-size:14px;color:var(--mut);font-variant-numeric:tabular-nums}
[data-r2] .row .title{grid-area:title;display:block;font-size:16px;font-weight:700;line-height:22px;min-width:0;background:none;border:0;padding:0;margin:0;font-family:inherit;text-align:left;cursor:pointer;width:100%;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;color:inherit}
[data-r2] .row .l3{grid-area:ask;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:var(--lc,2);overflow:hidden;line-height:var(--ll,18px);height:calc(var(--lc,2)*var(--ll,18px));font-size:14px;overflow-wrap:anywhere;color:var(--fg);flex:none}
[data-r2] .row .l3.inl{color:var(--fg);font-weight:600}[data-r2] .row .l3.err{color:var(--crit)}
[data-r2] .row[data-kind=stuck] .l3:not(.inl){--lc:1}
body:not(.noann):not(.nosnip) .row[data-needs] .l3:not(.inl)::before{content:'\2021\00a0';color:var(--warn);font-weight:700}
/* short severity token on narrow phones for the variants that normally show the literal text */
@container (max-width:339px){[data-r2=a] .row .sev .full,[data-r2=c] .row .sev .full,[data-r2=e] .row .sev .full{display:none}[data-r2=a] .row .sev .short,[data-r2=c] .row .sev .short,[data-r2=e] .row .sev .short{display:inline}}
/* ---- A: reason-led, three lines ---- */
[data-r2=a]{--rh:96px;--rp:6px 12px}
[data-r2=a] .row{grid-template-columns:auto auto 1fr auto;grid-template-rows:22px 22px 36px;grid-template-areas:"kind sev . age" "title title title title" "ask ask ask ask"}
[data-r2=a] .row .age{font-weight:600;color:var(--fg)}
/* ---- B: dense, reason rail ---- */
[data-r2=b]{--rh:56px;--rp:6px 12px 6px 18px}
[data-r2=b] .row{grid-template-columns:auto 1fr auto auto;grid-template-rows:22px 20px;grid-template-areas:"title title sev age" "kind ask ask ask";row-gap:0}
[data-r2=b] .row .l3{--lc:1;--ll:20px}
[data-r2=b] .row[data-kind=approval]{--rh:78px;grid-template-rows:22px 40px}
[data-r2=b] .row[data-kind=approval] .l3{--lc:2}
[data-r2=b] .row[data-kind=approval] .kind{align-self:start;margin-top:1px}
[data-r2=b] .row .sev .full{display:none}[data-r2=b] .row .sev .short{display:inline}
[data-r2=b] .row .nosev{color:var(--mut);font-weight:400}
[data-r2=b] .row .rail{display:block;position:absolute;left:0;top:0;bottom:0;width:8px;background:var(--fg)}
[data-r2=b] .rail.rk-approval,[data-r2=b] .rail.rk-question,[data-r2=b] .rail.rk-plan,[data-r2=b] .rail.rk-owner{background:var(--rc)}
[data-r2=b] .rail.rk-stuck,[data-r2=b] .rail.rk-error{background:repeating-linear-gradient(0deg,var(--rc) 0 6px,transparent 6px 9px)}
[data-r2=b] .rail.rk-idle,[data-r2=b] .rail.rk-done,[data-r2=b] .rail.rk-commit,[data-r2=b] .rail.rk-working,[data-r2=b] .rail.rk-ended{background:radial-gradient(circle,var(--rc) 0 2.5px,transparent 3px) 50% 0/8px 9px repeat-y}
[data-r2=b] .rail.rk-approval{--rc:var(--k-approval)}[data-r2=b] .rail.rk-question{--rc:var(--k-question)}[data-r2=b] .rail.rk-plan,[data-r2=b] .rail.rk-owner{--rc:var(--k-plan)}[data-r2=b] .rail.rk-stuck,[data-r2=b] .rail.rk-error{--rc:var(--k-stuck)}[data-r2=b] .rail.rk-idle,[data-r2=b] .rail.rk-done,[data-r2=b] .rail.rk-commit,[data-r2=b] .rail.rk-working,[data-r2=b] .rail.rk-ended{--rc:var(--k-idle)}
[data-r2=b] .rail.s-critical{width:14px;background:var(--crit)}
[data-r2=b] .row.cur{box-shadow:inset 0 0 0 3px var(--pri)}
/* ---- C: ask first where the ask is the decision, else title first ---- */
[data-r2=c]{--rh:104px;--rp:10px 12px}
[data-r2=c] .row{grid-template-columns:auto auto 1fr auto;grid-template-rows:22px 36px 22px;grid-template-areas:"title title title title" "ask ask ask ask" "kind sev . age"}
[data-r2=c] .row .l3{--lc:2;--ll:18px;color:var(--mut);align-self:start}
[data-r2=c] .row .kind{border:0;padding:0;background:none;font-size:13px;font-weight:700;gap:6px}
[data-r2=c] .row .kind .gl{display:inline-flex;width:20px;height:20px;align-items:center;justify-content:center;border:2px solid;border-radius:4px;font-size:12px;line-height:1}
[data-r2=c] .row .kind.k-stuck .gl,[data-r2=c] .row .kind.k-error .gl{border-style:double}
[data-r2=c] .row .kind.k-idle .gl,[data-r2=c] .row .kind.k-done .gl,[data-r2=c] .row .kind.k-commit .gl,[data-r2=c] .row .kind.k-working .gl,[data-r2=c] .row .kind.k-ended .gl{border-style:dashed}
[data-r2=c] .row .kind.k-stuck,[data-r2=c] .row .kind.k-error{border-width:0}
[data-r2=c] .row[data-lead=ask]{grid-template-rows:40px 18px 22px;grid-template-areas:"ask ask ask ask" "title title title title" "kind sev . age"}
[data-r2=c] .row[data-lead=ask] .l3{--ll:20px;font-size:16px;font-weight:600;color:var(--fg);align-self:end}
[data-r2=c] .row[data-lead=ask] .title{font-size:14px;font-weight:400;line-height:18px;color:var(--mut)}
[data-r2=c] .row.cur[data-lead=ask] .title{color:var(--fg)}
/* ---- D: age first column ---- */
[data-r2=d]{--rh:72px;--rp:6px 12px 6px 4px}
[data-r2=d] .row{grid-template-columns:76px auto 1fr;grid-template-rows:22px 36px;grid-template-areas:"age kind title" "sev ask ask"}
[data-r2=d] .row .age{justify-self:center;font-size:16px;font-weight:700;color:var(--fg);line-height:22px}
[data-r2=d] .row .sev{flex-direction:column;gap:0;line-height:15px;text-align:center;justify-self:center;align-self:start;white-space:nowrap;font-size:12px}
[data-r2=d] .row .sev .full{display:none}[data-r2=d] .row .sev .short{display:inline}
[data-r2=d] .row .nosev{color:var(--mut);font-weight:400}
/* ---- E: D's age column + A's literal severity and reason text, larger type; chip leads the ask ---- */
[data-r2=e]{--rh:76px;--rp:8px 12px 8px 4px}
[data-r2=e] .row{grid-template-columns:92px 1fr;grid-template-rows:22px 36px;grid-template-areas:"age title" "sev ask";row-gap:2px}
[data-r2=e] .row .age{justify-self:start;padding-left:8px;font-size:16px;font-weight:700;color:var(--fg);line-height:22px}
[data-r2=e] .row .sev{display:block;justify-self:start;align-self:start;padding-left:8px;white-space:normal;line-height:15px;font-size:13px;overflow:visible}
[data-r2=e] .row .sev .sg{vertical-align:-3px;margin-right:4px}
[data-r2=e] .row .sev .sw{display:inline}
[data-r2=e] .row .nosev{color:var(--mut);font-weight:400}
[data-r2=e] .row .kind{grid-area:ask;align-self:start;justify-self:start;margin-top:0;z-index:1;padding:0 6px}
[data-r2=e] .row .l3{text-indent:calc(var(--kw,88px) + 6px)}
[data-r2=e] .row[data-kind=approval]{--kw:__KW_approval__}[data-r2=e] .row[data-kind=question]{--kw:__KW_question__}[data-r2=e] .row[data-kind=plan]{--kw:__KW_plan__}[data-r2=e] .row[data-kind=owner]{--kw:__KW_owner__}[data-r2=e] .row[data-kind=stuck]{--kw:__KW_stuck__}[data-r2=e] .row[data-kind=error]{--kw:__KW_error__}[data-r2=e] .row[data-kind=idle]{--kw:__KW_idle__}[data-r2=e] .row[data-kind=done]{--kw:__KW_done__}[data-r2=e] .row[data-kind=commit]{--kw:__KW_commit__}[data-r2=e] .row[data-kind=working]{--kw:__KW_working__}[data-r2=e] .row[data-kind=ended]{--kw:__KW_ended__}
/* ---- compact: desktop shell with the detail pane open, at any list width (the list is a different container, lstp, so the wide table never applies). The pane shows the full ask, so asks drop to one line. ---- */
 body[data-shell=v3][data-r2=a] .cols:not(.closed):not(.nopane) .row{--rh:76px;grid-template-rows:22px 22px 20px}
 body[data-shell=v3][data-r2=a] .cols:not(.closed):not(.nopane) .row .l3{--lc:1;--ll:20px}
 body[data-shell=v3][data-r2=b] .cols:not(.closed):not(.nopane) .row[data-kind]{--rh:56px;grid-template-rows:22px 20px}
 body[data-shell=v3][data-r2=b] .cols:not(.closed):not(.nopane) .row[data-kind] .l3{--lc:1;--ll:20px}
 body[data-shell=v3][data-r2=c] .cols:not(.closed):not(.nopane) .row{--rh:80px;--rp:8px 12px;grid-template-rows:22px 20px 22px}
 body[data-shell=v3][data-r2=c] .cols:not(.closed):not(.nopane) .row .l3{--lc:1;--ll:20px}
 body[data-shell=v3][data-r2=c] .cols:not(.closed):not(.nopane) .row[data-lead=ask]{grid-template-rows:22px 18px 22px}
 body[data-shell=v3][data-r2=d] .cols:not(.closed):not(.nopane) .row{--rh:58px;grid-template-columns:96px auto 1fr;grid-template-rows:22px 20px}
 body[data-shell=v3][data-r2=d] .cols:not(.closed):not(.nopane) .row .sev{flex-direction:row;gap:4px}
 body[data-shell=v3][data-r2=d] .cols:not(.closed):not(.nopane) .row .l3{--lc:1;--ll:20px}
 body[data-shell=v3][data-r2=e] .cols:not(.closed):not(.nopane) .row{--rh:64px;--rp:6px 12px 6px 4px;grid-template-rows:22px 30px;row-gap:0}
 body[data-shell=v3][data-r2=e] .cols:not(.closed):not(.nopane) .row .l3{--lc:1;--ll:20px;align-self:start}
/* ---- wide list (pane closed, or desktop with a >= 700 px list column) ---- */
@container lst (min-width:700px){
 [data-r2] .row,[data-r2] .row[data-kind],[data-r2] .row[data-lead]{--lc:1;--ll:20px;grid-template-rows:auto;column-gap:12px;align-content:center;text-indent:0}
 [data-r2] .row .l3{--lc:1;--ll:20px;font-size:14px;font-weight:400;color:var(--fg);text-indent:0;align-self:center}
 [data-r2] .row .title{font-size:16px;font-weight:700;color:var(--fg);line-height:22px}
 [data-r2] .row .age{font-size:14px}
 [data-r2] .row .sev .full{display:inline}[data-r2] .row .sev .short{display:none}
 [data-r2] .row .sev{flex-direction:row;gap:4px;font-size:13px;line-height:inherit;padding-left:0;justify-self:start;align-self:center;text-align:left;white-space:nowrap}
 [data-r2=a] .row{--rh:52px;--rp:0 16px;grid-template-columns:116px 176px minmax(140px,.9fr) minmax(0,1.6fr) 56px;grid-template-areas:"kind sev title ask age"}
 [data-r2=b] .row,[data-r2=b] .row[data-kind]{--rh:48px;--rp:0 16px 0 24px;grid-template-columns:116px minmax(140px,.8fr) minmax(0,1.6fr) 176px 56px;grid-template-areas:"kind title ask sev age"}
 [data-r2=b] .row .kind{align-self:center;margin-top:0}
 [data-r2=c] .row,[data-r2=c] .row[data-lead]{--rh:56px;--rp:0 16px;grid-template-columns:minmax(0,1.5fr) minmax(120px,.8fr) 126px 176px 56px;grid-template-areas:"title ask kind sev age"}
 [data-r2=c] .row[data-lead=ask]{grid-template-areas:"ask title kind sev age"}
 [data-r2=c] .row .l3{--ll:22px;color:var(--fg)}
 [data-r2=c] .row[data-lead=ask] .l3{font-size:16px;font-weight:600}
 [data-r2=c] .row .title{font-size:16px;font-weight:700;color:var(--fg)}
 [data-r2=c] .row[data-lead=ask] .title{font-size:14px;font-weight:400;color:var(--mut)}
 [data-r2=c] .row.cur[data-lead=ask] .title{color:var(--fg)}
 [data-r2=d] .row{--rh:52px;--rp:0 16px 0 4px;grid-template-columns:60px 176px 118px minmax(120px,.8fr) minmax(0,1.5fr);grid-template-areas:"age sev kind title ask"}
 [data-r2=d] .row .age,[data-r2=e] .row .age{font-size:16px;font-weight:700;color:var(--fg);justify-self:center;padding-left:0}
 [data-r2=d] .row .sev{justify-self:start;text-align:left}
 [data-r2=e] .row{--rh:52px;--rp:0 16px 0 4px;grid-template-columns:60px 176px 118px minmax(120px,.8fr) minmax(0,1.5fr);grid-template-areas:"age sev kind title ask"}
 [data-r2=e] .row .kind{grid-area:kind;align-self:center;justify-self:start}
}
/* ---- narrow list (zoom, 160-260 px): stack, taller fixed height ---- */
@container (max-width:260px){
 [data-r2] .row,[data-r2] .row[data-kind],[data-r2] .row[data-lead]{--rh:150px;--rp:6px 8px;grid-template-columns:1fr auto;grid-template-rows:auto;grid-template-areas:"kind kind" "title title" "ask ask" "sev age";align-content:center;row-gap:2px}
 [data-r2] .row .title,[data-r2=c] .row[data-lead=ask] .title{font-size:16px;font-weight:700;color:var(--fg);line-height:20px}
 [data-r2] .row .l3,[data-r2] .row[data-kind] .l3,[data-r2=c] .row[data-lead=ask] .l3{--lc:2;--ll:18px;font-size:14px;font-weight:400;color:var(--fg);align-self:center;text-indent:0}
 [data-r2] .row .sev{white-space:normal;flex-direction:row;line-height:15px;text-align:left;justify-self:start;padding-left:0}
 [data-r2] .row .sev .full{display:inline}[data-r2] .row .sev .short{display:none}
 [data-r2] .row .age{font-size:14px;font-weight:600;color:var(--fg);justify-self:end;padding-left:0;line-height:18px}
 [data-r2] .row .kind{grid-area:kind;align-self:start;margin-top:0}
 [data-r2=b] .row{--rp:6px 8px 6px 16px}
 [data-r2=d] .row,[data-r2=e] .row{--rp:6px 8px}
}
@media (forced-colors:active){[data-r2] .row .rail{forced-color-adjust:none;background:CanvasText!important}}
'''

GALLERY = r'''
.gal{max-width:1680px;margin:0 auto;padding:8px 16px 40px;color:var(--pfg)}
.gal h2{font-size:18px;margin:20px 0 6px}.gal h3{font-size:14px;margin:10px 0 4px}
.gal .cells{display:flex;flex-wrap:wrap;gap:12px;align-items:flex-start}
.gal .cell{width:390px;max-width:100%;flex:none}
.gal .cell>b{display:block;font-size:12px;margin:0 0 2px;color:var(--pfg)}
.gal .list{overflow:visible;flex:none;border:1px solid var(--line);background:var(--card);color:var(--fg)}
.gal .thm-dark{background:var(--bg);color:var(--fg);padding:8px;border:1px solid var(--line)}
.gal .mini{width:390px;max-width:100%;border:1px solid var(--line);background:var(--bg);color:var(--fg)}
.gal .mini .band,.gal .mini .dock{position:static}
.gal .cap{font-size:12px;margin:2px 0 0}
.gal .sk{border-bottom:1px solid var(--div)}
.gal .wrap{overflow-x:auto}
'''
