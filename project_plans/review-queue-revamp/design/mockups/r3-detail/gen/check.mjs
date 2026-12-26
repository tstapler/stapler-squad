// axe (WCAG 2.0/2.1/2.2 A+AA) + target size + horizontal overflow + clipped text. Usage: node gen/check.mjs
import {launch,open,axePath} from './pw.mjs';
import fs from 'fs';
const axe=fs.readFileSync(axePath,'utf8');
const MW=[160,195,260,320,360,390,430],DW=[700,960,1024,1440],themes=['light','dark'];
const probe=()=>{
 const out={over:[],small:[],clip:[]};
 const vis=e=>e.getClientRects().length>0&&!e.closest('[hidden],[inert]')||false;
 const isVis=e=>e.getClientRects().length>0&&getComputedStyle(e).visibility!=='hidden';
 document.querySelectorAll('.frame button,.frame a[href],.frame select,.frame textarea,.mockbar button,.mockbar a,.mockp select,.mockp label').forEach(b=>{
  if(!isVis(b))return;const r=b.getBoundingClientRect();if(r.width===0)return;
  if(b.closest('.mockp')&&b.tagName==='LABEL'&&b.querySelector('select'))return;
  if(r.height<43.5||r.width<43.5){const nm=(b.getAttribute('aria-label')||b.textContent||b.className).trim().slice(0,30);out.small.push(nm+' '+Math.round(r.width)+'x'+Math.round(r.height))}
  if(b.scrollWidth>b.clientWidth+1&&b.tagName==='BUTTON')out.clip.push('btn clipped '+(b.textContent||'').trim().slice(0,20)+' '+b.scrollWidth+'>'+b.clientWidth)});
 document.querySelectorAll('.frame').forEach(f=>{const fr=f.getBoundingClientRect();
  f.querySelectorAll('.btn,.ib,.kind,.row,h2,.sev,.chipst,.band').forEach(e=>{if(!isVis(e))return;const r=e.getBoundingClientRect();if(r.width&&(r.right>fr.right+1||r.left<fr.left-1)&&!e.closest('.fscroll'))out.over.push((e.className||e.tagName)+' '+Math.round(r.left-fr.left)+','+Math.round(r.right-fr.left)+' of '+Math.round(fr.width))})});
 if(document.documentElement.scrollWidth>document.documentElement.clientWidth+1)out.over.push('page hscroll '+document.documentElement.scrollWidth+'>'+document.documentElement.clientWidth);
 return out};
const b=await launch();let bad=0,n=0;
async function run(file,w,h,theme,q=''){
 n++;
 const p=await open(b,file,'theme='+theme+(q?'&'+q:''),w,h);
 await p.waitForTimeout(500);
 await p.evaluate(axe);
 const ax=await p.evaluate(async()=>{const r=await axe.run(document,{runOnly:{type:'tag',values:['wcag2a','wcag2aa','wcag21a','wcag21aa','wcag22aa']},resultTypes:['violations']});return r.violations.map(v=>v.id+'('+v.nodes.length+') '+v.nodes.slice(0,2).map(n=>n.target.join(' ').slice(0,90)+' :: '+(n.any[0]?.message||n.all[0]?.message||'').slice(0,110)).join(' | '))});
 const pr=await p.evaluate(probe);
 const msg=[...ax,...pr.over.slice(0,4).map(x=>'OVER '+x),...pr.small.slice(0,5).map(x=>'SMALL '+x),...pr.clip.slice(0,3).map(x=>'CLIP '+x),...p.errs.filter(e=>!/404/.test(e)).map(x=>'ERR '+x)];
 if(msg.length){bad++;console.log('FAIL',file,w,theme,q,'\n  '+msg.join('\n  '))}
 await p.ctx.close()}
const only=process.argv[2];
for(const t of themes){
 for(const v of ['d1','d2','d3']){
  for(const w of MW)await run(v+'-mobile.html',w,w<300?640:844,t);
  for(const w of DW)await run(v+'-desktop.html',w,w<800?700:900,t);
  await run(v+'-mobile.html',390,844,t,'screen=list');
  await run(v+'-desktop.html',700,900,t,'screen=list');
 }
 for(const q of ['item=0','item=3','item=5','item=6','item=8','term=failed','term=ended','net=offline','overlay=answer&item=3','nav=flank','nav=header'])await run('d1-mobile.html',390,844,t,q);
 for(const q of ['item=0','item=3','net=offline','term=failed','overlay=answer&item=3'])await run('d3-desktop.html',1440,900,t,q);
 for(const q of ['item=3','overlay=answer&item=3'])await run('d1-desktop.html',700,900,t,q);
 for(const f of ['states-a.html','states-b.html','mobile-reach.html','index.html']){await run(f,1300,900,t);await run(f,390,844,t);await run(f,320,700,t)}
}
console.log('configs',n,'failing',bad);await b.close();
