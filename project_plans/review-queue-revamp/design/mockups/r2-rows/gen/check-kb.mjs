// Keyboard / roving tabindex / accessible-name / inline-state checks on the interactive pages.
import {launch,open} from './pw.mjs';
const b=await launch();let fails=0;const ok=(c,m)=>{if(!c){fails++;console.log('FAIL',m)}};
const st=()=>({tab0:[...document.querySelectorAll('.list button.title')].filter(a=>a.tabIndex===0).length,cur:[...document.querySelectorAll('.list button.title[aria-current]')].length,
 act:document.activeElement.className+'|'+(document.activeElement.textContent||'').slice(0,24),inList:!!document.activeElement.closest('.list')});
for(const v of ['a','b','c','d','e']){
 for(const [file,w,h] of [[v+'-mobile.html',390,844],[v+'-desktop.html',1440,900]]){
  const p=await open(b,file,file.includes('mobile')?'solo=fl':'solo=x',w,h);
  let s=await p.evaluate(st);ok(s.tab0===1,file+' initial tab stops '+s.tab0);
  await p.focus('.list button.title[tabindex="0"]');
  await p.keyboard.press('j');await p.waitForTimeout(150);s=await p.evaluate(st);ok(s.tab0===1&&s.cur===1,file+' after j tab0='+s.tab0+' cur='+s.cur);
  const t1=await p.evaluate(()=>document.querySelector('.list button.title[aria-current]').textContent);
  await p.keyboard.press('k');await p.waitForTimeout(150);const t2=await p.evaluate(()=>document.querySelector('.list button.title[aria-current]').textContent);ok(t1!==t2,file+' j/k did not move');
  await p.keyboard.press('Tab');await p.waitForTimeout(100);s=await p.evaluate(st);ok(!s.inList,file+' Tab stayed in list (not roving): '+s.act);
  // accessible tree of one row: exactly one link, nothing else
  const snap=await p.locator('ul.list').ariaSnapshot();const snap1=snap.split('\n').slice(0,4).join('\n');
  ok(/- listitem:\n\s+- 'button "/.test(snap)&&!/\n {4}- (text|generic|img)/.test(snap),file+' list a11y tree: '+snap1.replace(/\n/g,' / '));
  if(file.includes('desktop')){await p.focus('.list button.title[tabindex="0"]');await p.keyboard.press('Enter');await p.waitForTimeout(200);
   const op=await p.evaluate(()=>document.activeElement.hasAttribute('data-dtitle'));ok(op,file+' Enter did not move focus into pane');
   await p.keyboard.press('Escape');await p.waitForTimeout(200);s=await p.evaluate(st);ok(s.inList,file+' Escape did not return focus to row: '+s.act)}
  else{const rw=p.locator('.list li:not([hidden]) .row').nth(2);await rw.scrollIntoViewIfNeeded();await rw.click({position:{x:150,y:30}});await p.waitForTimeout(150);const tg=await p.evaluate(()=>document.querySelector('.tgt').textContent);ok(/Acting on/.test(tg),file+' tap row did not retarget tray: '+tg)}
  ok(p.errs.filter(e=>!/404/.test(e)).length===0,file+' errors '+p.errs);await p.ctx.close();
 }
 for(const [state,re] of [['handled',/Already handled/],['actfail',/didn.t send/]]){
  const p=await open(b,v+'-mobile.html','solo=fl&state='+state,390,844);
  const r=await p.evaluate(()=>{const l=document.querySelector('.list li[data-i="0"] .l3');return{cls:l.className,hid:l.getAttribute('aria-hidden'),txt:l.textContent}});
  ok(re.test(r.txt)&&r.hid===null,v+' '+state+' inline msg hidden from AT: '+JSON.stringify(r));await p.ctx.close()}
}
console.log('kb checks done, failures:',fails);await b.close();
