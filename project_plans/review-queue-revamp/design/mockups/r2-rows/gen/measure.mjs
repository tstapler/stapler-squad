// Rows above the fold per variant and viewport -> gen/density.json (read by build.py for index.html).
// Desktop frames are the true viewport (100dvh). Also records where the Critical approval lands.
import {launch,open} from './pw.mjs';
import fs from 'fs';
const count=()=>{const l=document.querySelector('.list');l.scrollTop=0;const lr=l.getBoundingClientRect();let full=0,part=0,crit=0,critFull=false,pos=0;const hs=[];
 [...l.querySelectorAll('li')].filter(x=>!x.hidden).forEach(x=>{pos++;const r=x.getBoundingClientRect();hs.push(Math.round(r.height));const isC=x.querySelector('.row').dataset.sev==='critical';
  const inside=r.top>=lr.top-1&&r.bottom<=lr.bottom+1;if(isC&&!crit){crit=pos;critFull=inside}
  if(inside)full++;else if(r.top<lr.bottom&&r.bottom>lr.top)part++});
 return{full,part,listH:Math.round(lr.height),listW:Math.round(lr.width),minRowH:Math.min(...hs),maxRowH:Math.max(...hs),crit,critFull}};
const b=await launch();const res={};
for(const v of ['a','b','c','d','e']){
 const r={};
 let p=await open(b,v+'-mobile.html','solo=fl',390,844);let m=await p.evaluate(count);r.m_full=m.full;r.m_part=m.full+m.part;r.m_listH=m.listH;r.minRowH=m.minRowH;r.maxRowH=m.maxRowH;r.m_crit=m.crit+(m.critFull?'':' (not fully visible)');await p.ctx.close();
 for(const w of [360,320]){p=await open(b,v+'-mobile.html','solo=fl',w,w===360?780:640);m=await p.evaluate(count);r['m'+w+'_full']=m.full;await p.ctx.close()}
 p=await open(b,v+'-mobile.html','solo=fl&snippet=0',390,844);m=await p.evaluate(count);r.m_snip0_full=m.full;await p.ctx.close();
 for(const [w,h,k] of [[1440,900,'1440'],[1280,800,'1280'],[1024,768,'1024']]){
  p=await open(b,v+'-desktop.html','solo=x',w,h);m=await p.evaluate(count);r['v3_'+k+'_full']=m.full;r['v3_'+k+'_listH']=m.listH;r['v3_'+k+'_listW']=m.listW;r['v3_'+k+'_minRowH']=m.minRowH;r['v3_'+k+'_crit']=m.crit;
  await p.click('[data-pclose]');await p.waitForTimeout(250);m=await p.evaluate(count);r['v3_'+(k==='1440'?'closed':k+'_closed')+'_full']=m.full;r['v3_'+k+'_closed_minRowH']=m.minRowH;await p.ctx.close()}
 res[v]=r}
fs.writeFileSync(new URL('./density.json',import.meta.url),JSON.stringify(res,null,1));
for(const v in res)console.log(v,JSON.stringify(res[v]));await b.close();
