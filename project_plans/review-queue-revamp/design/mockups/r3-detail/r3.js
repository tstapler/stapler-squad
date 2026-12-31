(function(){'use strict';
/* R3 detail-view mockup engine. One renderer for every frame: interactive pages and the static state galleries.
   Frame config (data-frame JSON): mode desk|phone|pane, variant d1|d2|d3, item, screen list|detail, term, net, overlay, empty, nav, ann, static, primary. */
var Q=new URLSearchParams(location.search);
var G={lat:+(Q.get('lat')||140),fail:Q.get('fail')==='1',ended:Q.get('ended')==='1',snap:Q.get('snap')!=='0',hist:Q.get('hist')||'push',ann:Q.get('ann')==='1'};
var KIND={approval:'Approval',question:'Question',plan:'Plan review',stuck:'Stuck',error:'Error',idle:'Idle',done:'Complete'};
var SEVN={critical:['\u25b2\u25b2','Critical'],high:['\u25b2','High'],medium:['\u25a0','Medium'],low:['\u25cf','Low']};
function tl(a){return a.map(function(l){return l})}
var ITEMS=[
{id:'a1',k:'approval',title:'Clean build cache',min:9,sev:'critical',repo:'ssq / chore/cache',ask:'Bash: rm -rf node_modules/.cache web-app/dist',cwd:'~/.stapler-squad/worktrees/cache',why:'Escalation: recursive delete. Needs a second confirm.',src:'hook',
 term:['$ du -sh node_modules/.cache web-app/dist','1.2G\tnode_modules/.cache','640M\tweb-app/dist','\u25cf Bash(rm -rf node_modules/.cache web-app/dist)','  Waiting for your approval...']},
{id:'a2',k:'approval',title:'Rework queue strip',min:14,sev:'high',repo:'ssq / feat/queue-strip',ask:'Bash: git push --force-with-lease origin feat/queue-strip',cwd:'~/.stapler-squad/worktrees/queue-strip',why:'Escalation: force push to a shared branch name.',src:'hook',
 term:['$ git log --oneline -3','a41c9e2 feat(queue): strip skeleton','7be03d1 test: strip states','\u25cf Bash(git push --force-with-lease origin feat/queue-strip)','  Waiting for your approval...']},
{id:'a3',k:'approval',title:'Add review_queue flags',min:11,sev:'medium',repo:'ssq / feat/flags',ask:'Edit: server/services/flagsvc/feature_flag_specs.go',cwd:'~/.stapler-squad/worktrees/flags',why:'Escalation: edits the shared flag registry.',src:'hook',
 term:['\u25cf Edit(server/services/flagsvc/feature_flag_specs.go)','  + 3 lines, - 0 lines','  Waiting for your approval...']},
{id:'q1',k:'question',title:'Pick migration strategy',min:8,repo:'ssq / feat/ent-split',ask:'Which migration strategy?',opts:['Expand then contract','Big-bang cutover','Dual write'],src:'questionkit',
 term:['? Which migration strategy?','  1. Expand then contract','  2. Big-bang cutover','  3. Dual write','  Waiting for your answer...']},
{id:'q2',k:'question',title:'Name the new package',min:7,repo:'dotfiles / main',ask:'Package name?',opts:['sessionlint','sessionguard'],src:'questionkit',
 term:['? Package name?','  1. sessionlint','  2. sessionguard','  Waiting for your answer...']},
{id:'p1',k:'plan',title:'Split session hub',min:22,repo:'backlog item BL-412',ask:'Plan awaiting approval: 6 steps across 3 packages',steps:['Extract the store interfaces','Move the registry into its own package','Re-key the guard lists','Add depguard rows','Migrate callers with the codemod','Delete the old aliases'],src:'plan',
 term:['\u25cf ExitPlanMode','  Plan ready: 6 steps, 3 packages','  Waiting for plan approval...']},
{id:'s1',k:'stuck',title:'Refactor streamhub',min:31,sev:'medium',repo:'ssq / refactor/hub',ask:'No activity for 31m 12s - session may be stuck or waiting',src:'context',
 term:['$ go test ./server/... -run StreamHub','ok  	server/streamhub	0.412s','--- FAIL: TestHubTeardown (30.00s)','(no output for 31 min)']},
{id:'e1',k:'error',title:'Bazel cutover step S3',min:5,sev:'high',repo:'ssq / chore/bazel-s3',ask:'bazel build //... failed: exit status 1 (//session:session_test)',src:'snippet',
 term:['\u2715 bazel build //... failed: exit status 1','  ERROR: //session:session_test: missing strict dependencies','  Error state detected']},
{id:'i1',k:'idle',title:'Docs coverage sweep',min:4,repo:'ssq / docs/coverage',ask:'Finished the docs coverage sweep: 14 pages updated, 2 flagged. Ready for the next task.',src:'snippet',
 term:['\u25cf Done. 14 pages updated, 2 flagged.','  Ready for the next task.']},
{id:'d1',k:'done',title:'Ship PR #2091',min:3,repo:'ssq / fix/ghostty-links',ask:'PR #2091 opened: fixes ghostty link hit-testing. Branch diverged from main.',src:'snippet',pr:true,
 term:['\u2713 PR #2091 opened','  Branch diverged from main']}
];
var SRC={hook:'hook metadata (tool_input_*, cwd, escalation_reason, risk_level)',questionkit:'questionkit pending question (text + options)',plan:'backlog item plan text (not on ReviewItem)',context:'ReviewItem.context (duration only)',snippet:'needs AskSnippet (Story 4.2)'};
var NEED={approval:1,question:1,plan:1,stuck:1,error:1};
function $(s,c){return(c||document).querySelector(s)}
function $$(s,c){return[].slice.call((c||document).querySelectorAll(s))}
function esc(s){return String(s).replace(/[&<>"]/g,function(c){return{'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]})}
function byId(id){return ITEMS.filter(function(i){return i.id===id})[0]}
function ageT(m){return m===0?'<1m':m+'m'}
function ageL(m){return m<=1?'1 minute':m+' minutes'}
var frames=[];

function mkState(root,cfg){
  var S={root:root,cfg:cfg,mode:cfg.mode||'desk',variant:cfg.variant||'d1',gone:{},ustack:[],picks:{},net:cfg.net||'on',overlay:cfg.overlay||null,
    screen:cfg.screen||(cfg.mode==='phone'?'list':'detail'),armed:null,lastAdv:0,wide:false,nav:cfg.nav||Q.get('nav')||'stepper',termOpen:false,term:'closed',expand:false,ann:!!cfg.ann,ghost:null,opener:null};
  if(cfg.empty)ITEMS.forEach(function(i){S.gone[i.id]=1});
  S.cur=cfg.item!=null&&ITEMS[cfg.item]?ITEMS[cfg.item].id:ITEMS[0].id;
  if(cfg.mode==='pane')S.screen='detail';
  S.termOpen=!!cfg.term&&cfg.term!=='closed';
  return S}
function live(S){return ITEMS.filter(function(i){return !S.gone[i.id]})}
function curItem(S){var l=live(S);return l.filter(function(i){return i.id===S.cur})[0]||l[0]||null}
function neigh(S){var l=live(S),p=l.indexOf(curItem(S));return{prev:p>0?l[p-1]:null,next:p>=0&&p<l.length-1?l[p+1]:null,pos:p+1,n:l.length}}
function blocked(S){return S.net==='offline'?'Needs connection':S.net==='stalelong'?'Needs fresh data':''}
function ended(S){return S.term==='ended'}
function announce(S,m){var l=$('[data-l]',S.root);l.textContent='';setTimeout(function(){l.textContent=m},30)}

/* ---------- terminal ---------- */
function startTerm(S){clearTimeout(S.tt);
  if(S.cfg.term&&S.cfg.static){S.term=S.cfg.term;return}
  if(S.variant==='d1'&&!S.termOpen){S.term='closed';return}
  if(G.ended){S.term='ended';return}
  if(S.net==='offline'){S.term='failed';return}
  S.term=G.snap?'snapshot':'connecting';
  S.tt=setTimeout(function(){S.term=G.fail?'failed':'ready';render(S)},G.fail?1200:G.lat)}
function termHTML(S,it,compact){
  var st=S.term,lines=compact?it.term.slice(-3):it.term;
  var chip={connecting:'<span class="chipst">Connecting\u2026</span>',snapshot:'<span class="chipst">Snapshot 4s ago, connecting live</span>',ready:'<span class="chipst live">\u25cf Live</span>',failed:'<span class="chipst bad">Unavailable</span>',ended:'<span class="chipst bad">Session ended</span>'}[st]||'';
  var body;
  if(st==='connecting')body='<div class="sk" style="width:70%"></div><div class="sk" style="width:90%"></div><div class="sk" style="width:55%"></div><div class="msg" style="margin:6px 0 0;align-items:flex-start"><span>Connecting\u2026 the ask above is ready to use.</span></div>';
  else if(st==='failed')body='<div class="msg"><strong>Terminal unavailable</strong><span>'+(S.net==='offline'?'You are offline. ':'')+'The ask panel still works.</span><button class="btn" data-a="retry">Retry terminal</button></div>';
  else if(st==='ended')body='<div class="msg"><strong>Session ended</strong><span>No more output. Skip or close this item.</span></div>';
  else body='<pre>'+esc(lines.join('\n'))+'</pre>'+(st==='ready'?'<span class="cur" aria-hidden="true"></span>':'<div class="dim" style="margin-top:6px">Last known screen. Live output resumes when connected.</div>');
  var focusable=st==='ready'||st==='snapshot';
  var close=S.variant==='d1'?'<button class="btn ghost" data-a="closeterm" data-fk="closeterm">Close terminal</button>':'';
  var leave=focusable?'<button class="btn ghost" data-a="leave" data-fk="leave">Leave terminal</button>':'';
  return '<div class="tmw"><div class="tmh"><b>Terminal</b>'+chip+'<span class="sp"></span>'+leave+close+'</div>'+
   '<div class="term'+(st==='snapshot'?' snap':'')+'"'+(focusable?' tabindex="0" role="group" aria-label="Terminal for '+esc(it.title)+'. Keys go to the agent. F6 leaves the terminal." data-fk="term"':'')+'>'+body+(focusable?'<span class="hintl">F6 leaves the terminal</span>':'')+'</div></div>'}

/* ---------- actions ---------- */
function actionsFor(S,it){
  var A=[],crit=it.sev==='critical';
  if(S.ghost)return[{id:'skip',label:'Skip',cls:'ghost',dis:'Resolved elsewhere'}];
  if(it.k==='approval'){
    if(S.armed===it.id)return[{id:'cancel',label:'Cancel',cls:'ghost'},{id:'confirm',label:'Confirm approve',cls:'armed',write:1}];
    return[{id:'deny',label:'Deny',cls:'deny',write:1,sep:1},{id:'skip',label:'Skip',cls:'ghost',write:1},{id:'approve',label:crit?'Approve\u2026':'Approve',cls:'pri',write:1}]}
  if(it.k==='question')return[{id:'skip',label:'Skip',cls:'ghost',write:1},{id:'send',label:'Send answer',cls:'pri',write:1,need:S.picks[it.id]==null?'Choose an option first':''}];
  if(it.k==='plan')return[{id:'skip',label:'Skip',cls:'ghost',write:1},{id:'backlog',label:'Open in backlog',cls:'pri',ext:1}];
  if(it.k==='stuck'||it.k==='error')return[{id:'skip',label:'Skip',cls:'ghost',write:1},{id:'nudge',label:'Nudge session',cls:'pri',write:1}];
  if(it.k==='done')return[{id:'skip',label:'Dismiss',cls:'ghost',write:1},{id:'pr',label:'Open PR',cls:'pri',ext:1}];
  return[{id:'skip',label:'Dismiss',cls:'pri',write:1}]}
function btn(S,a,tray){
  var why=a.write?blocked(S):'';var dis=!!(why||a.dis||a.need||(a.write&&ended(S)&&a.id!=='skip'&&a.id!=='cancel'));
  var ic=a.ext?' <span aria-hidden="true">\u2197</span>':'';
  var nm=a.label+(a.id==='confirm'?' ('+esc(curItem(S).ask)+')':'');
  var cls='btn '+(a.cls||'')+(tray?'':'');
  return '<button class="'+cls+'" data-a="'+a.id+'" data-fk="act-'+a.id+'"'+(dis?' disabled':'')+(a.id==='confirm'?' aria-label="'+esc(nm)+'"':'')+'>'+esc(a.label)+ic+'</button>'}
function reasonOf(S,it){
  var A=actionsFor(S,it),b=blocked(S);
  if(S.ghost)return'Resolved elsewhere. Nothing left to do on this item.';
  if(b&&A.some(function(a){return a.write}))return b+'. Approve, Deny, Answer and Skip are off; Previous and Next still work.';
  if(ended(S)&&A.some(function(a){return a.write&&a.id!=='skip'}))return'Session ended. The agent can no longer receive this; Skip removes it.';
  var n=A.filter(function(a){return a.need})[0];if(n)return n.need;
  if(S.armed===it.id)return'Confirm runs: '+it.ask;
  return''}
function actsInline(S,it){
  var A=actionsFor(S,it),r=reasonOf(S,it),h='';
  A.forEach(function(a){if(a.sep){h+=btn(S,a)+'<span class="sp"></span>'}else h+=btn(S,a)});
  if(it.k==='approval'&&S.armed!==it.id){/* order: Deny ..gap.. Skip Approve */}
  return '<div class="acts" role="group" aria-label="Actions">'+h+'</div>'+(r?'<p class="reason" role="status">'+esc(r)+'</p>':'')}

/* ---------- ask panel ---------- */
function sv(it){var s=SRC[it.src]||it.src;return '<span class="src" title="'+esc(s)+'">'+(it.src==='snippet'?'needs 4.2':it.src)+'</span>'}
function askBody(S,it){
  var h='';
  if(it.k==='approval'){
    h+='<p class="lbl">Wants to run'+sv(it)+'</p><pre class="cmd">'+esc(it.ask)+'</pre>';
    h+='<dl class="kv"><dt>Directory</dt><dd>'+esc(it.cwd)+'</dd><dt>Why flagged</dt><dd>'+esc(it.why.replace('Escalation: ',''))+'</dd></dl>';
    if(S.armed===it.id)h+='<p class="why"><strong>Critical.</strong> Confirm to run this exactly as shown. Not undoable.</p>'}
  else if(it.k==='question'){
    var ch=S.picks[it.id];
    h+='<p class="lbl">Agent asks'+sv(it)+'</p><fieldset class="opts"><legend>'+esc(it.ask)+'</legend>';
    it.opts.forEach(function(o,i){h+='<label class="opt"><input type="radio" name="q-'+it.id+'-'+S.n+'" value="'+i+'" data-a="pick" data-fk="opt'+i+'"'+(ch===i?' checked':'')+'> <span>'+esc(o)+'</span></label>'});
    h+='<button class="btn ghost" data-a="other" data-fk="other" style="justify-content:flex-start">Other answer\u2026</button></fieldset>'}
  else if(it.k==='plan'){
    h+='<p class="lbl">Plan'+sv(it)+'</p><p style="margin:0 0 6px;font-weight:600">'+esc(it.ask)+'</p><ol class="steps">'+it.steps.slice(0,S.mode==='phone'?3:6).map(function(s){return'<li>'+esc(s)+'</li>'}).join('')+'</ol>'+(S.mode==='phone'?'<p class="n" style="margin:0 0 8px;color:var(--mut)">+3 more steps in the backlog item</p>':'')+'<p class="why">In-place approve only where the item allows it (getAvailableActions); otherwise the button opens the backlog item and leaves this page.</p>'}
  else{
    h+='<p class="lbl">'+(it.k==='stuck'?'Why it is here':it.k==='error'?'What failed':'Last message')+sv(it)+'</p><p style="margin:0 0 10px">'+esc(it.ask)+'</p>';
    if(it.k==='stuck'||it.k==='error')h+='<p style="margin:0 0 10px;color:var(--mut)">The terminal shows the evidence; the line above is only a label until AskSnippet exists.</p>'}
  return h}
function metaHTML(S,it){
  var sv=it.sev?'<span class="sev sev-'+it.sev+'"><span aria-hidden="true">'+SEVN[it.sev][0]+'</span> '+SEVN[it.sev][1]+'</span>':'<span class="sev nosev">Severity not recorded</span>';
  return '<div class="meta"><span class="kind k-'+it.k+'">'+KIND[it.k]+'</span>'+sv+'<span>'+ageL(it.min)+' in queue<span class="src">detected_at</span></span><span>'+esc(it.repo)+'</span></div>'}

/* ---------- detail ---------- */
function headerHTML(S,it,nb){
  var tray=S.mode==='phone',navHdr=!tray||S.nav==='header';
  var back=S.mode==='phone'?'<button class="ib" data-a="close" data-fk="close" aria-label="Back to list">\u2039</button>':(S.wide?'':'<button class="ib" data-a="close" data-fk="close" aria-label="Close detail and return to list">\u2715</button>');
  var pn='';
  if(navHdr)pn='<button class="ib" data-a="prev" data-fk="prev" aria-label="Previous item'+(nb.prev?': '+esc(nb.prev.title):'')+'"'+(nb.prev?'':' disabled')+'>\u2039</button><button class="ib" data-a="next" data-fk="next" aria-label="Next item'+(nb.next?': '+esc(nb.next.title):'')+'"'+(nb.next?'':' disabled')+'>\u203a</button>';
  return '<div class="dh">'+back+'<h2 tabindex="-1" data-fk="title">'+esc(it.title)+'</h2><span class="pos">'+nb.pos+' of '+nb.n+'</span>'+pn+'</div>'}
function bandHTML(S){
  if(S.net==='on')return'';
  var m={offline:['Offline','Retry','Offline. Writes are off until you reconnect.'],stale:['Stale','Retry','Showing data from 2m ago.'],stalelong:['Stale','Retry','Showing data from 5m ago. Approvals may have expired.'],'new':['New','Show','3 new items. Tap to show.']}[S.net];
  return '<div class="band" data-band><span class="tx"><strong>'+m[0]+':</strong> '+m[2]+'</span><button data-a="band" data-fk="band">'+m[1]+'</button></div>'}
function ghostBand(S){return S.ghost?'<div class="band" data-ghost><span class="tx"><strong>Resolved elsewhere.</strong> This item was handled in another window. Read only.</span><button data-a="ghostclose" data-fk="ghostclose">Back to queue</button></div>':''}
function detailBody(S,it){
  var v=S.variant,ph=S.mode==='phone',acts=ph?'':actsInline(S,it),h='';
  var askp='<div class="askp" data-swipe>'+askBody(S,it)+acts+'</div>';
  if(v==='d1'){
    h=askp;
    if(S.termOpen&&S.term!=='closed')h+=termHTML(S,it);
    else h+='<div class="opent"><button class="btn" data-a="openterm" data-fk="openterm">Open terminal</button><span class="n">Not loaded, no stream open. Opens in about '+(G.lat<300?'0.15':'0.4')+' s. Key <kbd>t</kbd>.</span></div>'}
  else if(v==='d2'){
    var full=S.expand;
    h=termHTML(S,it)+'<div class="dock"><p class="askc'+(full?' full':'')+'">'+esc(it.k==='approval'?it.ask+' \u00b7 '+it.cwd:it.k==='question'?it.ask+' '+it.opts.join(' / '):it.ask)+sv(it)+'</p><button class="more" data-a="expand" data-fk="expand" aria-expanded="'+full+'">'+(full?'Hide full ask':'Show full ask')+'</button>'+(full?'<div>'+askBody(S,it).replace(/class="cmd"/,'class="cmd"')+'</div>':'')+acts+'</div>'}
  else{
    h=askp+termHTML(S,it,ph)}
  return '<div class="dbody '+v+'" tabindex="0" role="group" aria-label="Item detail, scrollable">'+h+'</div>'}
function trayHTML(S,it,nb){
  var A=actionsFor(S,it),r=reasonOf(S,it),row='';
  var prev='<button class="btn nav ib" data-a="prev" data-fk="prev" style="width:44px" aria-label="Previous item'+(nb.prev?': '+esc(nb.prev.title):'')+'"'+(nb.prev?'':' disabled')+'>\u2039</button>';
  var next='<button class="btn nav ib" data-a="next" data-fk="next" style="width:44px" aria-label="Next item'+(nb.next?': '+esc(nb.next.title):'')+'"'+(nb.next?'':' disabled')+'>\u203a</button>';
  A.forEach(function(a){row+=btn(S,a,1)});
  var h='';
  if(S.nav==='stepper'){
    h+='<div class="trow step">'+prev+'<span class="stx">'+(nb.next?'Next: '+esc(nb.next.title):'Last item')+'</span>'+next+'</div><div class="trow" role="group" aria-label="Actions">'+row+'</div>'}
  else if(S.nav==='flank'){
    var skip=A.filter(function(a){return a.id==='skip'})[0];var rest=A.filter(function(a){return a.id!=='skip'});
    h+='<div class="trow" role="group" aria-label="Actions">'+prev+rest.map(function(a){return btn(S,a,1)}).join('')+next+'</div>'+(skip?'<div class="trow" style="justify-content:center">'+btn(S,skip,1)+'</div>':'')}
  else h+='<div class="trow" role="group" aria-label="Actions">'+row+'</div>';
  return '<div class="tray">'+(r?'<p class="reason" role="status" style="margin:0">'+esc(r)+'</p>':'')+h+'</div>'}
function bnavHTML(){return '<div class="bnav"><a href="#" data-mock>Sessions</a><a href="#" data-mock aria-current="page">Review</a><a href="#" data-mock>Backlog</a><a href="#" data-mock>More</a></div>'}
function emptyHTML(S){return '<div class="empty"><h2 tabindex="-1" data-fk="title">All clear</h2><p>4 agents working. Checked 12 s ago.</p><button class="btn" data-a="working" data-fk="working">Show working (4)</button><p style="font-size:13px">Auto-refreshes. Nothing needs you.</p></div>'}
function paneHTML(S){
  var it=curItem(S),nb=neigh(S);
  if(!it)return '<div class="pane" '+paneAttr(S,null)+'>'+(S.mode==='phone'?'<div class="dh"><button class="ib" data-a="close" data-fk="close" aria-label="Back to list">\u2039</button><h2 tabindex="-1" data-fk="title">All clear</h2></div>':'')+emptyHTML(S)+'</div>';
  var g=S.ghost?ghostBand(S):'';
  return '<div class="pane" '+paneAttr(S,it)+'>'+headerHTML(S,it,nb)+g+bandNarrow(S)+metaHTML(S,it)+detailBody(S,it)+'</div>'}
function bandNarrow(S){return (S.wide&&S.mode!=='pane')?'':bandHTML(S)}
function paneAttr(S,it){var l=it?esc(it.title):'Detail';
  if(S.mode==='desk'&&!S.wide)return 'role="dialog" aria-modal="true" aria-label="Detail: '+l+'"';
  return 'role="group" aria-label="Detail: '+l+'"'}
function rowsHTML(S){
  var l=live(S);
  if(!l.length)return '<div class="empty"><h2 tabindex="-1" data-fk="title">All clear</h2><p>4 agents working. Checked 12 s ago.</p><button class="btn" data-a="working" data-fk="working">Show working (4)</button></div>';
  var h='<ul class="list" role="list" aria-label="Review queue, '+l.length+' items">';
  l.forEach(function(it){
    var cur=it.id===S.cur&&(S.wide||S.screen==='detail'||S.mode==='phone');
    var sevT=it.sev?SEVN[it.sev][0]+' '+SEVN[it.sev][1]:'No severity';var sevN=it.sev?SEVN[it.sev][1]+' severity':'Severity not recorded';
    var sevH=it.sev?'<small class="'+(it.sev==='critical'?'crit':'')+'"><span aria-hidden="true">'+SEVN[it.sev][0]+'</span> '+SEVN[it.sev][1]+'<span class="vh"> severity</span></small>':'<small><span aria-hidden="true">No severity</span><span class="vh">Severity not recorded</span></small>';
    h+='<li><button class="row" data-a="row" data-id="'+it.id+'" data-fk="row:'+it.id+'" aria-current="'+(cur&&S.wide?'true':'false')+'"><span class="age"><b>'+ageT(it.min)+'</b><span class="vh"> in queue.</span>'+sevH+'</span><span class="rb"><span class="l1"><span class="kind k-'+it.k+'">'+KIND[it.k]+'</span><span class="rt">'+esc(it.title)+'</span></span><span class="l2">'+esc(it.ask)+'</span></span></button></li>'});
  return h+'</ul>'}
function stripHTML(S){
  var l=live(S),need=l.filter(function(i){return NEED[i.k]}).length,old=l.length?Math.max.apply(0,l.map(function(i){return i.min})):0;
  return '<div class="strip"><h3>Review</h3><span class="cnt">'+need+'<span> need you</span></span><span class="old">oldest '+old+'m</span><button class="ib" data-a="mock" data-fk="filter" aria-label="Filter">\u25bd</button><button class="ib" data-a="mock" data-fk="more" aria-label="More actions">\u22ef</button></div>'}
function overlayHTML(S){
  if(!S.overlay)return'';
  var it=curItem(S);
  if(S.overlay==='answer'&&it&&it.k==='question'){
    var ch=S.picks[it.id];var kb=S.mode==='phone';
    var body='<header><h2 tabindex="-1" data-fk="sheet">Answer: '+esc(it.title)+'</h2><button class="ib" data-a="sheetclose" data-fk="sheetclose" aria-label="Close answer sheet">\u2715</button></header><div class="grow"><p style="margin:2px 0 6px">'+esc(it.ask)+' <span class="src">questionkit</span></p><label for="ans-'+S.n+'" style="font-weight:600">Your answer (sent to the agent as typed)</label><textarea id="ans-'+S.n+'" data-fk="ta" data-a="ta">'+(S.draft||'')+'</textarea></div><div class="trow" style="padding:8px 0"><button class="btn ghost" data-a="sheetclose" data-fk="cancelans">Cancel</button><button class="btn pri" data-a="sendother" data-fk="sendother"'+(blocked(S)?' disabled':'')+'>Send answer</button></div>'+(kb?'<div class="kbd" aria-hidden="true">on-screen keyboard (about 290 px)</div>':'');
    return '<div class="scrim" data-scrim><div class="sheet'+(kb?' kb':'')+'" role="dialog" aria-modal="true" aria-label="Answer sheet" data-sheet>'+body+'</div></div>'}
  return''}

/* ---------- render + focus manager ---------- */
function fkOf(S){var a=document.activeElement;if(a&&S.root.contains(a)&&a.dataset&&a.dataset.fk)return a.dataset.fk;return null}
function findFk(S,k){return k?$$('[data-fk]',S.root).filter(function(e){return e.dataset.fk===k})[0]:null}
function canFocus(e){return !!e&&e.isConnected&&!e.disabled&&!e.closest('[inert],[hidden]')&&e.getClientRects().length>0}
function fallback(S){var c=curItem(S);return(c&&findFk(S,S.screen==='detail'||S.mode==='pane'?'title':'row:'+c.id))||findFk(S,'title')||$('[data-fk]',S.root)}
function render(S){
  var want=S.focusTo||fkOf(S);S.focusTo=null;
  var wide=S.root.clientWidth>=961&&S.mode==='desk';
  if(wide!==S.wide||S.mode==='pane'){S.wide=wide||S.mode==='pane'}
  S.root.classList.toggle('wide',S.wide);S.root.classList.toggle('narrow',!S.wide&&S.mode==='desk');S.root.classList.toggle('ann',S.ann||G.ann);
  var u=$('[data-u]',S.root),h='';
  var it=curItem(S);if(it)S.cur=it.id;
  var modal=S.mode==='desk'&&!S.wide&&S.screen==='detail';
  if(S.mode==='pane')h=paneHTML(S);
  else if(S.mode==='phone'){
    if(S.screen==='detail'||(!live(S).length&&false))h=paneHTML(S)+(it?trayHTML(S,it,neigh(S)):'')+bnavHTML();
    else h=stripHTML(S)+bandHTML(S)+'<div class="lcol">'+rowsHTML(S)+'</div>'+bnavHTML()}
  else{
    var work='<div class="lcol"'+(modal?' inert':'')+'>'+rowsHTML(S)+'</div>';
    if(S.wide)work+=paneHTML(S);else if(S.screen==='detail')work+=paneHTML(S);
    h='<div'+(modal?' inert':'')+' style="display:contents">'+stripHTML(S)+bandHTML(S)+'</div>'+'<div class="work">'+work+'</div>'}
  u.innerHTML=h;
  if(modal){var p=$('.pane',u);var st=u.firstElementChild;if(st)st.setAttribute('inert','')}
  var o=$('[data-o]',S.root);o.innerHTML=overlayHTML(S);u.inert=!!S.overlay;
  S.n=S.n||Math.floor(Math.random()*1e6);
  var ta=$('textarea',o);if(ta)ta.addEventListener('input',function(){S.draft=ta.value});
  var tgt=findFk(S,want);
  if(S.inited&&(want||S.userTouched)&&(!S.cfg.static||S.userTouched)){if(!canFocus(tgt))tgt=fallback(S);if(tgt&&canFocus(tgt)&&document.activeElement!==tgt)tgt.focus({preventScroll:false})}
  hdrSync(S);
  if(S.cfg.primary)mockSync(S)}
function mockSync(S){var m=$('[data-hd]');if(m)m.textContent='History depth '+((history.state&&history.state.d)||0)+' ('+G.hist+')'}
function hdrSync(S){}

/* ---------- history ---------- */
function histStep(S,id,open){
  if(!S.cfg.primary)return;
  var d=(history.state&&history.state.d)||0;
  if(open){history.pushState({d:d+1,cur:id},'');return}
  if(G.hist==='push')history.pushState({d:d+1,cur:id},'');else history.replaceState({d:d||1,cur:id},'')}
window.addEventListener('popstate',function(e){var S=frames.filter(function(f){return f.cfg.primary})[0];if(!S)return;
  var st=e.state;
  if(st&&st.d){var c=byId(st.cur);if(c&&!S.gone[c.id]){S.cur=c.id}S.screen='detail'}else if(S.mode==='phone'||!S.wide){S.screen='list';S.focusTo='row:'+S.cur}
  S.armed=null;startTerm(S);render(S)});

/* ---------- actions ---------- */
function snack(S,msg,undoable){
  var s=$('[data-s]',S.root);s.innerHTML='<span>'+esc(msg)+'</span>'+(undoable?'<button data-a="undo" data-fk="undo">Undo</button>':'')+(undoable==='show'?'':'');s.classList.add('on');
  clearTimeout(S.sT);S.sT=setTimeout(function(){s.classList.remove('on');S.ustack=[]},6500)}
function hideSnack(S){var s=$('[data-s]',S.root);s.classList.remove('on');clearTimeout(S.sT)}
function snackPos(S){var s=$('[data-s]',S.root);if(S.mode==='phone')s.style.setProperty('--sb',S.screen==='detail'?'200px':'72px')}
function step(S,d){
  var nb=neigh(S),t=d<0?nb.prev:nb.next;if(!t)return;
  S.cur=t.id;S.armed=null;S.expand=false;startTerm(S);histStep(S,t.id,false);S.focusTo=S.mode==='desk'&&S.wide?fkOf(S):'title';
  if(S.focusTo&&S.focusTo.indexOf('row:')===0)S.focusTo='row:'+t.id;
  announce(S,'Item '+(neigh(S).pos)+' of '+neigh(S).n+': '+t.title);render(S);hideSnack(S)}
function advanceAfter(S,removed){
  var l=live(S).filter(function(i){return i.id!==removed.id});
  var all=live(S),p=all.indexOf(removed);S.gone[removed.id]=1;
  var nx=all[p+1]||all[p-1]||null;S.cur=nx?nx.id:null;S.armed=null;S.expand=false;S.ghost=null;S.lastAdv=Date.now();
  if(nx){startTerm(S);S.focusTo=(S.mode==='desk'&&S.wide)?'row:'+nx.id:'title';announce(S,'Done. '+l.length+' left. Now: '+nx.title)}
  else{S.screen=S.mode==='desk'?'list':'detail';S.focusTo='title';announce(S,'All clear')}
  histStep(S,nx?nx.id:null,false)}
function act(S,a){
  var it=curItem(S);if(!it&&a!=='working'&&a!=='mock')return;
  var w={approve:1,deny:1,skip:1,send:1,confirm:1,nudge:1,sendother:1};
  if(w[a]&&Date.now()-S.lastAdv<400){return}
  if(w[a]&&blocked(S)){return}
  switch(a){
    case 'row':return;
    case 'prev':return step(S,-1);case 'next':return step(S,1);
    case 'close':S.screen='list';S.focusTo='row:'+S.cur;S.armed=null;if(S.cfg.primary&&history.state&&history.state.d){history.back();return}render(S);return;
    case 'approve':if(it.sev==='critical'){S.armed=it.id;S.focusTo='act-confirm';clearTimeout(S.aT);S.aT=setTimeout(function(){if(S.armed){S.armed=null;S.focusTo='act-approve';render(S)}},8000);return render(S)}
      advanceAfter(S,it);snack(S,'Approved. Sent to the agent. Not undoable.');return render(S);
    case 'confirm':advanceAfter(S,it);snack(S,'Approved (Critical). Sent to the agent. Not undoable.');return render(S);
    case 'cancel':S.armed=null;S.focusTo='act-approve';return render(S);
    case 'deny':advanceAfter(S,it);snack(S,'Denied. Sent to the agent. Not undoable.');return render(S);
    case 'send':advanceAfter(S,it);snack(S,'Answer sent. Not undoable.');return render(S);
    case 'sendother':S.overlay=null;advanceAfter(S,it);snack(S,'Answer sent. Not undoable.');return render(S);
    case 'nudge':advanceAfter(S,it);snack(S,'Nudge sent to the session.');return render(S);
    case 'skip':var pos=live(S).indexOf(it);S.ustack.push({id:it.id});advanceAfter(S,it);snack(S,'Skipped "'+it.title+'".',true);return render(S);
    case 'undo':var h=S.ustack.pop();if(h){delete S.gone[h.id];S.cur=h.id;S.focusTo=S.mode==='desk'&&S.wide?'row:'+h.id:'title';startTerm(S);hideSnack(S);announce(S,'Restored '+byId(h.id).title);render(S)}return;
    case 'other':S.overlay='answer';S.opener='other';S.focusTo='sheet';return render(S);
    case 'sheetclose':S.overlay=null;S.focusTo=S.opener||'row:'+S.cur;return render(S);
    case 'openterm':S.termOpen=true;S.focusTo='term';startTerm(S);return render(S);
    case 'closeterm':S.termOpen=false;S.term='closed';clearTimeout(S.tt);S.focusTo='openterm';return render(S);
    case 'retry':S.cfg.static=false;S.cfg.term=null;G.fail=false;S.net=S.net==='offline'?'on':S.net;S.term=G.snap?'snapshot':'connecting';clearTimeout(S.tt);S.tt=setTimeout(function(){S.term='ready';render(S)},G.lat);S.focusTo='retry';return render(S);
    case 'leave':S.focusTo='title';return render(S);
    case 'expand':S.expand=!S.expand;S.focusTo='expand';return render(S);
    case 'band':S.net='on';if(S.term==='failed')startTerm(S);S.focusTo=S.screen==='detail'?'title':'row:'+S.cur;return render(S);
    case 'ghostclose':S.ghost=null;S.focusTo='title';return render(S);
    case 'working':snack(S,'Mockup: the Working list is not part of R3.');return;
    case 'backlog':case 'pr':snack(S,'Mockup: this leaves the page (opens '+(a==='pr'?'the PR':'the backlog item')+').');return;
    case 'mock':snack(S,'Mockup: not part of R3.');return;
  }}
function vanish(S){
  var it=curItem(S);if(!it)return;var all=live(S),p=all.indexOf(it);S.gone[it.id]=1;var nx=all[p+1]||all[p-1];
  S.lastGone=it.id;S.cur=nx?nx.id:null;S.armed=null;startTerm(S);S.focusTo=S.mode==='desk'&&S.wide?(nx?'row:'+nx.id:'title'):'title';
  announce(S,'Resolved elsewhere: '+it.title+'. Now showing '+(nx?nx.title:'nothing'));
  var s=$('[data-s]',S.root);s.innerHTML='<span>Resolved elsewhere: '+esc(it.title)+'</span><button data-a="showgone" data-fk="showgone">Show</button><button data-a="hidesnack" data-fk="hidesnack">Dismiss</button>';s.classList.add('on');clearTimeout(S.sT);S.sT=setTimeout(function(){s.classList.remove('on')},9000);render(S)}

/* ---------- events ---------- */
function bind(S){
  var r=S.root;
  r.addEventListener('click',function(e){var t=e.target.closest('[data-a]');if(!t||!r.contains(t))return;S.userTouched=true;
    if(t.dataset.a==='pick'){S.picks[curItem(S).id]=+t.value;S.focusTo=t.dataset.fk;return render(S)}
    if(t.dataset.a==='ta')return;
    if(t.dataset.a==='row'){var c=byId(t.dataset.id);S.cur=c.id;S.armed=null;S.expand=false;var wasList=S.screen==='list';S.screen='detail';startTerm(S);histStep(S,c.id,wasList&&!S.wide);S.focusTo=S.wide?t.dataset.fk:'title';announce(S,c.title);return render(S)}
    if(t.dataset.a==='showgone'){S.ghost=byId(S.lastGone);S.cur=S.lastGone;S.gone[S.lastGone]=0;hideSnack(S);S.focusTo='title';return render(S)}
    if(t.dataset.a==='hidesnack'){hideSnack(S);S.focusTo=S.screen==='detail'?'title':'row:'+S.cur;return render(S)}
    act(S,t.dataset.a)});
  r.addEventListener('click',function(e){var a=e.target.closest('[data-mock]');if(a){e.preventDefault();snack(S,'Mockup: navigation is not part of R3.')}});
  r.addEventListener('keydown',function(e){S.userTouched=true;
    var tm=e.target.closest&&e.target.closest('.term');
    if(tm){if(e.key==='F6'){e.preventDefault();S.focusTo='title';render(S)}return}
    if(e.key==='Escape'){if(S.overlay){e.stopPropagation();act(S,'sheetclose');return}
      if(S.armed){S.armed=null;S.focusTo='act-approve';render(S);return}
      if(S.mode!=='pane'&&S.screen==='detail'&&(S.mode==='phone'||!S.wide)){e.stopPropagation();act(S,'close')}}
    if(e.key==='Tab'&&S.overlay){var els=$$('button,textarea,input',$('[data-sheet]',r)).filter(function(x){return !x.disabled});if(!els.length)return;var f=els[0],l=els[els.length-1];if(e.shiftKey&&document.activeElement===f){e.preventDefault();l.focus()}else if(!e.shiftKey&&document.activeElement===l){e.preventDefault();f.focus()}}
  });
  /* swipe: accelerator only, steps items; never acts. Not on the terminal (it needs its own gestures). */
  var sx=null;r.addEventListener('pointerdown',function(e){if(e.pointerType==='mouse'||!e.target.closest('[data-swipe],.dbody:not(.d2)')||e.target.closest('.term,input,textarea,button'))return;sx={x:e.clientX,y:e.clientY}});
  r.addEventListener('pointerup',function(e){if(!sx)return;var dx=e.clientX-sx.x,dy=e.clientY-sx.y;sx=null;if(Math.abs(dx)>70&&Math.abs(dy)<40)step(S,dx<0?1:-1)});
}
document.addEventListener('keydown',function(e){
  var S=frames.filter(function(f){return f.cfg.primary})[0];if(!S||S.mode==='phone'&&false)return;
  var a=document.activeElement,tag=a&&a.tagName;
  if(/INPUT|TEXTAREA|SELECT/.test(tag)||(a&&a.closest&&a.closest('.term,.mockbar,.mockp'))||S.overlay||e.ctrlKey||e.metaKey||e.altKey)return;
  var k=e.key;S.userTouched=true;
  if(k==='j'||k==='ArrowDown'&&a&&a.closest&&a.closest('.list')){e.preventDefault();var nb=neigh(S);if(nb.next){S.cur=nb.next.id;startTerm(S);histStep(S,S.cur,false);S.focusTo='row:'+S.cur;render(S)}}
  else if(k==='k'||k==='ArrowUp'&&a&&a.closest&&a.closest('.list')){e.preventDefault();var n2=neigh(S);if(n2.prev){S.cur=n2.prev.id;startTerm(S);histStep(S,S.cur,false);S.focusTo='row:'+S.cur;render(S)}}
  else if(k===']'){step(S,1)}else if(k==='['){step(S,-1)}
  else if(k==='t'&&S.variant==='d1'&&S.screen==='detail'||k==='t'&&S.variant==='d1'&&S.wide){if(!S.termOpen)act(S,'openterm')}
  else if(!e.repeat&&(k==='a'||k==='d'||k==='s')&&(S.screen==='detail'||S.wide)){var it=curItem(S);if(!it)return;act(S,k==='s'?'skip':it.k==='approval'?(k==='a'?'approve':'deny'):'')}
  else if(k==='z'){act(S,'undo')}
  else if(k==='Enter'&&a&&a.classList.contains('row')){}
});
window.addEventListener('keydown',function(e){if(e.key==='Escape'&&!e.defaultPrevented){var S=frames.filter(function(f){return f.cfg.primary})[0];if(S&&S.screen==='detail'&&!S.wide&&S.mode==='desk'&&!S.overlay)act(S,'close')}});

/* ---------- init ---------- */
function mockBar(){
  var bar=$('.mockbar');if(!bar||!$('[data-mpb]'))return;
  var p=$('[data-mp]');var b=$('[data-mpb]');
  b.addEventListener('click',function(){var o=p.hidden;p.hidden=!o;b.setAttribute('aria-expanded',o)});
  document.addEventListener('keydown',function(e){if(e.key==='Escape'&&!p.hidden){p.hidden=true;b.setAttribute('aria-expanded','false');b.focus()}});
  var S=function(){return frames.filter(function(f){return f.cfg.primary})[0]};
  p.innerHTML='<label>Theme <select data-c="theme"><option value="">System</option><option value="light">Light</option><option value="dark">Dark</option></select></label>'+
  '<label>Terminal latency <select data-c="lat"><option value="140">Warm 140 ms (flags on, re-select)</option><option value="420">First select 420 ms (p50)</option><option value="1200">First select 1.2 s (p95)</option></select></label>'+
  '<label>Terminal outcome <select data-c="out"><option value="ok">Connects</option><option value="fail">Fails (Terminal unavailable)</option><option value="ended">Session ended</option></select></label>'+
  '<label>Network <select data-c="net"><option value="on">Online</option><option value="offline">Offline</option><option value="stale">Stale 2m</option><option value="stalelong">Stale 5m</option><option value="new">3 new items</option></select></label>'+
  '<label>Step history <select data-c="hist"><option value="push">push (Back walks items)</option><option value="replace">replace</option></select></label>'+
  '<label><input type="checkbox" data-c="snap" checked> Snapshot-first paint</label>'+
  '<label><input type="checkbox" data-c="ann"> Show data sources</label>'+
  '<button class="btn" data-c="vanish">Simulate: resolved elsewhere</button><button class="btn" data-c="reset">Reset items</button>'+
  '<p class="hint" data-hd></p><p class="hint">Keys: j/k step, a/d approve/deny, s skip, z undo, t open terminal (D1), F6 leaves terminal, Esc closes.</p>';
  p.addEventListener('change',function(e){var c=e.target.dataset.c,s=S();if(!c)return;
    if(c==='theme'){if(e.target.value)document.documentElement.setAttribute('data-theme',e.target.value);else document.documentElement.removeAttribute('data-theme')}
    if(c==='lat')G.lat=+e.target.value;if(c==='hist')G.hist=e.target.value;if(c==='snap')G.snap=e.target.checked;if(c==='ann')G.ann=e.target.checked;
    if(c==='out'){G.fail=e.target.value==='fail';G.ended=e.target.value==='ended'}
    if(c==='net'&&s){s.net=e.target.value}
    if(s){startTerm(s);render(s)}});
  p.addEventListener('click',function(e){var c=e.target.dataset&&e.target.dataset.c,s=S();if(c==='vanish'&&s){p.hidden=true;b.setAttribute('aria-expanded','false');vanish(s)}if(c==='reset'&&s){s.gone={};s.cur=ITEMS[0].id;s.armed=null;startTerm(s);render(s)}});
  var th=Q.get('theme');if(th){document.documentElement.setAttribute('data-theme',th);var sel=$('[data-c=theme]',p);if(sel)sel.value=th}
}
function init(){
  var th=Q.get('theme');if(th)document.documentElement.setAttribute('data-theme',th);
  $$('[data-frame]').forEach(function(root){
    var cfg=JSON.parse(root.getAttribute('data-frame'));
    if(cfg.primary){['item','term','net','screen','nav','variant'].forEach(function(k){if(Q.get(k)!==null)cfg[k]=Q.get(k)});if(cfg.item!=null)cfg.item=+cfg.item;if(Q.get('empty')==='1')cfg.empty=1;if(Q.get('overlay'))cfg.overlay=Q.get('overlay')}
    root.innerHTML='<div class="under" data-u></div><div data-o></div><div class="snack" data-s></div><div class="vh" role="status" data-l></div>';
    var S=mkState(root,cfg);S.n=frames.length+1;frames.push(S);
    root.classList.add('frame');root.classList.add(S.mode==='phone'?'phone':S.mode==='pane'?'pane':'desk');if(S.mode==='phone'&&cfg.short)root.classList.add('short');
    var classes=cfg.cls||'';if(classes)classes.split(' ').forEach(function(c){root.classList.add(c)});
    bind(S);startTerm(S);
    if(cfg.primary&&S.screen==='detail'&&S.mode!=='pane'&&(S.mode==='phone'||root.clientWidth<961)){history.replaceState(null,'');history.pushState({d:1,cur:S.cur},'')}
    else if(cfg.primary&&S.screen==='detail'){history.replaceState({d:1,cur:S.cur},'')}
    render(S);S.inited=true;snackPos(S);
    if(typeof ResizeObserver!=='undefined'){var w=root.clientWidth;new ResizeObserver(function(){var nw=root.clientWidth;if(nw!==w&&Math.abs(nw-w)>0){var was=S.wide;w=nw;if(S.mode==='desk'&&(nw>=961)!==was)render(S)}}).observe(root)}
    if(cfg.armed)S.armed=S.cur;
    if(cfg.demo==='vanish'){vanish(S)}else if(cfg.demo==='skip'){act(S,'skip')}else if(cfg.demo==='ghost'){vanish(S);S.ghost=byId(S.lastGone);S.cur=S.lastGone;S.gone[S.lastGone]=0;hideSnack(S);render(S)}
  });
  mockBar();
  if(Q.get('vanish')==='1'){var P=frames.filter(function(f){return f.cfg.primary})[0];if(P)vanish(P)}
}
window.R3={G:G,frames:frames,ITEMS:ITEMS,vanish:vanish,init:init};
if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',init);else init();
})();
