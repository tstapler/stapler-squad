// Measures, per variant/viewport/item: are the actions fully visible without scrolling, and how tall is the terminal region.
import {launch,open} from './pw.mjs';
import fs from 'fs';
const b=await launch();const out=[];
const V=[['desk',1440,900,'-desktop'],['desk',1024,768,'-desktop'],['phone',390,844,'-mobile']];
for(const v of ['d1','d2','d3'])for(const [m,w,h,suf] of V)for(const item of [1,3,5,6]){
 const p=await open(b,v+suf+'.html','item='+item+'&lat=140',w,h);await p.waitForTimeout(500);
 if(v==='d1'){await p.evaluate(()=>{const o=document.querySelector('[data-a=openterm]');o&&o.click()});await p.waitForTimeout(400)}
 const r=await p.evaluate(()=>{const pane=document.querySelector('.pane').getBoundingClientRect();
  const acts=[...document.querySelectorAll((document.querySelector('.tray')?'.tray':'.pane')+' [data-a]')].filter(e=>['approve','send','backlog','nudge','skip','pr'].includes(e.dataset.a));
  const vis=acts.length>0&&acts.every(e=>{const r=e.getBoundingClientRect();return r.top>=pane.top-1&&r.bottom<=pane.bottom+1});
  const wrap=document.querySelector('.dbody');const t=document.querySelector('.term');
  const tr=t?Math.round(t.getBoundingClientRect().height):0;
  const tvis=t?(()=>{const r=t.getBoundingClientRect();const wb=wrap.getBoundingClientRect();return Math.round(Math.max(0,Math.min(r.bottom,wb.bottom)-Math.max(r.top,wb.top)))})():0;
  return{actionsVisible:vis,termPx:tr,termVisiblePx:tvis,scrolls:wrap.scrollHeight>wrap.clientHeight+1}});
 out.push({v,w,h,item,...r});await p.ctx.close()}
fs.writeFileSync('measure.raw.json',JSON.stringify(out,null,1));
for(const o of out)console.log(o.v,o.w+'x'+o.h,'item',o.item,'actionsVisible',o.actionsVisible,'termVisiblePx',o.termVisiblePx,'scrolls',o.scrolls);
await b.close();
