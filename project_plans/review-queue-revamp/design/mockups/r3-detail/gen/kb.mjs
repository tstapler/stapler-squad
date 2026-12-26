// Keyboard and focus scenarios. Prints PASS/FAIL lines.
import {launch,open} from './pw.mjs';
const b=await launch();let fails=0;
const ok=(n,c,extra='')=>{console.log(c?'PASS':'FAIL',n,c?'':extra);if(!c)fails++};
const fk=p=>p.evaluate(()=>{const a=document.activeElement;return a?(a.dataset&&a.dataset.fk)||a.tagName+'.'+a.className:'none'});
const st=(p,s)=>p.evaluate(s=>eval(s),s);
async function pg(f,q,w,h){const p=await open(b,f,q,w,h);await p.waitForTimeout(300);return p}
// 1 wide D1: j/k, t opens terminal, F6 leaves
{const p=await pg('d1-desktop.html','',1440,900);
 await p.click('[data-fk="row:q1"]');ok('wide: row click keeps focus on row',(await fk(p))==='row:q1',await fk(p));
 await p.keyboard.press('j');ok('wide: j moves to next row',(await fk(p))==='row:q2',await fk(p));
 ok('wide: aria-current follows j',await p.evaluate(()=>document.querySelector('[data-fk="row:q2"]').getAttribute('aria-current')==='true'));
 await p.keyboard.press('k');await p.keyboard.press('t');await p.waitForTimeout(250);
 ok('wide D1: t opens terminal and focuses it',(await fk(p))==='term',await fk(p));
 await p.keyboard.press('j');ok('wide: j inactive while terminal focused',(await fk(p))==='term');
 await p.keyboard.press('F6');ok('wide: F6 leaves terminal to title',(await fk(p))==='title',await fk(p));
 await p.close();await p.context().close()}
// 2 narrow modal: focus into title, list inert, Esc returns to row, Tab stays inside
{const p=await pg('d1-desktop.html','screen=list',700,900);
 await p.click('[data-fk="row:q2"]');await p.waitForTimeout(100);
 ok('modal: focus on detail title',(await fk(p))==='title',await fk(p));
 ok('modal: list is inert',await p.evaluate(()=>!!document.querySelector('.lcol').inert||document.querySelector('.lcol').hasAttribute('inert')));
 ok('modal: pane is aria-modal dialog',await p.evaluate(()=>document.querySelector('.pane').getAttribute('aria-modal')==='true'));
 for(let i=0;i<14;i++)await p.keyboard.press('Tab');
 ok('modal: Tab never reaches list or strip',await p.evaluate(()=>!!document.activeElement.closest('.pane')||document.activeElement.closest('.mockbar')!==null||document.activeElement===document.body),await fk(p));
 await p.keyboard.press('Escape');await p.waitForTimeout(100);
 ok('modal: Esc closes and returns focus to originating row',(await fk(p))==='row:q2',await fk(p));
 await p.close();await p.context().close()}
// 3 phone: armed critical, undo, focus after advance, history
{const p=await pg('d1-mobile.html','item=0',390,844);
 await p.click('[data-a=approve]');ok('armed: Approve focuses Confirm',(await fk(p))==='act-confirm',await fk(p));
 ok('armed: tray shows Cancel and Confirm only',await p.evaluate(()=>[...document.querySelectorAll('.tray [data-a]')].filter(e=>e.dataset.a!=='prev'&&e.dataset.a!=='next').map(e=>e.dataset.a).join()==='cancel,confirm'));
 await p.keyboard.press('Escape');ok('armed: Esc disarms, focus returns to Approve',(await fk(p))==='act-approve',await fk(p));
 await p.waitForTimeout(450);
 await p.click('[data-a=skip]');await p.waitForTimeout(100);
 ok('skip: focus moves to next item title',(await fk(p))==='title',await fk(p));
 ok('skip: snackbar has Undo',await p.evaluate(()=>!!document.querySelector('.snack.on [data-a=undo]')));
 await p.click('.snack [data-a=undo]');await p.waitForTimeout(100);
 ok('undo: restores the skipped item (title Clean build cache)',await p.evaluate(()=>document.querySelector('.dh h2').textContent==='Clean build cache'));
 await p.waitForTimeout(450);await p.click('[data-a=approve]');await p.click('[data-a=confirm]');await p.waitForTimeout(100);
 ok('approve: no Undo offered (sent, not undoable)',await p.evaluate(()=>!document.querySelector('.snack.on [data-a=undo]')&&/Not undoable/.test(document.querySelector('.snack').textContent)));
 await p.waitForTimeout(450);

 await p.close();await p.context().close()}
// 4 write guard 400 ms after advance
{const p=await pg('d1-mobile.html','item=1',390,844);
 await p.click('[data-a=skip]');await p.click('[data-a=skip]');
 ok('guard: second write within 400 ms ignored (9 items left)',await p.evaluate(()=>document.querySelector('.pos').textContent.endsWith('of 9')),await p.evaluate(()=>document.querySelector('.pos').textContent));
 await p.close();await p.context().close()}
// 5 answer sheet
{const p=await pg('d1-mobile.html','item=3',390,844);
 ok('question: Send disabled until an option is chosen',await p.evaluate(()=>document.querySelector('[data-a=send]').disabled));
 await p.click('[data-fk=opt1]');ok('question: option enables Send',await p.evaluate(()=>!document.querySelector('[data-a=send]').disabled));
 await p.click('[data-a=other]');await p.waitForTimeout(100);
 ok('sheet: focus on sheet heading',(await fk(p))==='sheet',await fk(p));
 ok('sheet: background inert',await p.evaluate(()=>document.querySelector('[data-u]').inert));
 ok('sheet: Send visible above keyboard (bottom of viewport)',await p.evaluate(()=>{const r=document.querySelector('[data-a=sendother]').getBoundingClientRect();return r.bottom<=844-200&&r.top>0}));
 for(let i=0;i<8;i++)await p.keyboard.press('Tab');
 ok('sheet: Tab trapped inside',await p.evaluate(()=>!!document.activeElement.closest('[data-sheet]')),await fk(p));
 await p.keyboard.press('Escape');await p.waitForTimeout(100);
 ok('sheet: Esc closes, focus returns to Other answer',(await fk(p))==='other',await fk(p));
 await p.close();await p.context().close()}
// 6 offline / ended disables writes
{const p=await pg('d3-desktop.html','net=offline&item=1',1440,900);
 ok('offline: Approve/Deny/Skip disabled',await p.evaluate(()=>['approve','deny','skip'].every(a=>document.querySelector('.pane [data-a='+a+']').disabled)));
 ok('offline: reason shown',await p.evaluate(()=>/Needs connection/.test(document.querySelector('.pane .reason').textContent)));
 ok('offline: Next still works',await p.evaluate(()=>!document.querySelector('.pane [data-a=next]').disabled));
 await p.close();await p.context().close()}
{const p=await pg('d2-desktop.html','ended=1&item=1',1440,900);await p.waitForTimeout(200);
 ok('ended: Approve disabled, Skip enabled',await p.evaluate(()=>document.querySelector('.pane [data-a=approve]').disabled&&!document.querySelector('.pane [data-a=skip]').disabled));
 await p.close();await p.context().close()}
// 7 terminal failure keeps ask usable
{const p=await pg('d3-desktop.html','fail=1&item=1',1440,900);await p.waitForTimeout(1500);
 ok('failed: Terminal unavailable + Retry shown',await p.evaluate(()=>/Terminal unavailable/.test(document.querySelector('.term').textContent)&&!!document.querySelector('[data-a=retry]')));
 ok('failed: Approve still enabled',await p.evaluate(()=>!document.querySelector('.pane [data-a=approve]').disabled));
 await p.close();await p.context().close()}
// 8 history push vs replace
for(const mode of ['push','replace']){const p=await pg('d1-mobile.html','screen=list&hist='+mode,390,844);
 await p.click('[data-fk="row:a1"]');await p.waitForTimeout(100);
 await p.click('[data-a=next]');await p.waitForTimeout(450);await p.click('[data-a=next]');await p.waitForTimeout(100);
 const d=await p.evaluate(()=>history.state&&history.state.d);
 ok('history '+mode+': depth after open + 2 steps = '+(mode==='push'?3:1),d===(mode==='push'?3:1),'got '+d);
 const t0=await p.evaluate(()=>document.querySelector('.dh h2').textContent);
 await p.goBack();await p.waitForTimeout(150);
 const t1=await p.evaluate(()=>document.querySelector('.dh h2')?document.querySelector('.dh h2').textContent:'(list)');
 ok('history '+mode+': one Back '+(mode==='push'?'goes to previous item':'returns to list'),mode==='push'?(t1!==t0&&t1!=='(list)'):t1==='(list)',t1);
 await p.close();await p.context().close()}
// 9 swipe accelerator + single-pointer alternative
{const ctx=await b.newContext({viewport:{width:390,height:844},hasTouch:true});const p=await ctx.newPage();await p.goto('http://127.0.0.1:62876/d1-mobile.html?item=1');await p.waitForTimeout(400);
 const before=await p.evaluate(()=>document.querySelector('.dh h2').textContent);
 await p.evaluate(()=>{const e=document.querySelector('.askp');const mk=(t,x,y)=>new PointerEvent(t,{bubbles:true,pointerType:'touch',clientX:x,clientY:y});e.dispatchEvent(mk('pointerdown',300,300));e.dispatchEvent(mk('pointerup',120,305))});
 await p.waitForTimeout(150);
 const after=await p.evaluate(()=>document.querySelector('.dh h2').textContent);
 ok('swipe left steps to next item (accelerator)',before!==after,before+'->'+after);
 ok('swipe alternative: Prev/Next buttons exist',await p.evaluate(()=>!!document.querySelector('[data-a=prev]')&&!!document.querySelector('[data-a=next]')));
 await ctx.close()}
// 10 reach: primary in bottom third above 64 px nav (measured)
for(const nav of ['stepper','flank','header']){const p=await pg('d1-mobile.html','item=1&nav='+nav,390,844);
 const r=await p.evaluate(()=>{const f=document.querySelector('.frame').getBoundingClientRect();const a=document.querySelector('[data-a=approve]').getBoundingClientRect();const n=document.querySelector('.bnav').getBoundingClientRect();return{top:Math.round(a.top-f.top),bottom:Math.round(a.bottom-f.top),cy:Math.round((a.top+a.bottom)/2-f.top),navTop:Math.round(n.top-f.top),tray:Math.round(document.querySelector('.tray').getBoundingClientRect().height),h:Math.round(f.height)}});
 console.log('REACH',nav,JSON.stringify(r));ok('reach '+nav+': Approve centre in bottom third and above nav',r.cy>=r.h*2/3&&r.bottom<=r.navTop,JSON.stringify(r));
 await p.close();await p.context().close()}
console.log('kb failures',fails);await b.close();
