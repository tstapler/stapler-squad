// axe + target-size + overflow + non-text contrast + keyboard checks. Usage: node gen/check.mjs [variants e.g. abcd]
import {launch,open,axePath} from './pw.mjs';
import fs from 'fs';
const axe=fs.readFileSync(axePath,'utf8');
const vars=(process.argv[2]||'abcde').split('');
const MW=[160,195,260,320,360,390,430],DW=[700,960,1024,1440],themes=['light','dark'];
const probe=()=>{
 const out={over:[],small:[],noncon:[]};
 const lum=c=>{const [r,g,b]=c.map(v=>{v/=255;return v<=.03928?v/12.92:Math.pow((v+.055)/1.055,2.4)});return .2126*r+.7152*g+.0722*b};
 const rgb=s=>{const m=s.match(/rgba?\(([\d.]+), ([\d.]+), ([\d.]+)(?:, ([\d.]+))?/);return m?[+m[1],+m[2],+m[3],m[4]===undefined?1:+m[4]]:null};
 const cr=(a,b)=>{const x=lum(a),y=lum(b);return (Math.max(x,y)+.05)/(Math.min(x,y)+.05)};
 const rows=[...document.querySelectorAll('.list .row')].filter(r=>r.offsetParent);
 rows.forEach((r,i)=>{const rr=r.getBoundingClientRect();
  if(r.scrollWidth>r.clientWidth+1)out.over.push('row'+i+' scrollW '+r.scrollWidth+'>'+r.clientWidth);
  if(rr.height<44||rr.width<44)out.small.push('row'+i+' '+Math.round(rr.width)+'x'+Math.round(rr.height));
  [...r.children].forEach(c=>{if(getComputedStyle(c).display==='none')return;const cb=c.getBoundingClientRect();if(cb.right>rr.right+1||cb.left<rr.left-1)out.over.push('row'+i+' '+c.className+' x['+Math.round(cb.left-rr.left)+','+Math.round(cb.right-rr.left)+'] in '+Math.round(rr.width))});
  // text clipped without ellipsis path: kind/sev/age must never be clipped
  ['.kind','.sev','.age'].forEach(s=>{const c=r.querySelector(s);if(c&&c.scrollWidth>c.clientWidth+1&&getComputedStyle(c).display!=='none')out.over.push('row'+i+' '+s+' clipped '+c.scrollWidth+'>'+c.clientWidth)});
  const a=r.querySelector('.title'),ar=getComputedStyle(a,'::after');if(ar.position!=='absolute')out.small.push('row'+i+' no stretch');r.scrollIntoView({block:'center'});const rr2=r.getBoundingClientRect();const hp=document.elementFromPoint(rr2.left+3,rr2.top+3),hq=document.elementFromPoint(rr2.right-3,rr2.bottom-3);if(!(hp&&hp.closest('.row')===r&&hq&&hq.closest('.row')===r))out.small.push('row'+i+' corners not one target');
  // non-text contrast: kind border and rail vs card
  const card=rgb(getComputedStyle(r).backgroundColor);const bg=card&&card[3]>0?card:[255,255,255,1];
  const k=r.querySelector('.kind');if(k){const cs=getComputedStyle(k);const bc=rgb(cs.borderBottomColor)||rgb(cs.borderTopColor);if(parseFloat(cs.borderBottomWidth)>0||parseFloat(cs.borderTopWidth)>0){const c=cr(bc,bg);if(c<3)out.noncon.push('row'+i+' kind border '+c.toFixed(2))}}
  const rl=r.querySelector('.rail');if(rl&&getComputedStyle(rl).display!=='none'){const rb=rgb(getComputedStyle(rl).backgroundColor);if(rb&&rb[3]>0){const c=cr(rb,bg);if(c<3)out.noncon.push('row'+i+' rail '+c.toFixed(2))}}
 });
 if(document.documentElement.scrollWidth>document.documentElement.clientWidth+1)out.over.push('page hscroll '+document.documentElement.scrollWidth+'>'+document.documentElement.clientWidth);
 return out};
const b=await launch();let bad=0;
async function run(file,w,h,theme,q=''){
 const p=await open(b,file,'theme='+theme+(q?'&'+q:''),w,h);
 await p.evaluate(axe);
 const ax=await p.evaluate(async()=>{const r=await axe.run(document,{runOnly:{type:'tag',values:['wcag2a','wcag2aa','wcag21a','wcag21aa','wcag22aa']},resultTypes:['violations']});return r.violations.map(v=>v.id+'('+v.nodes.length+') '+v.nodes.slice(0,2).map(n=>n.target.join(' ')).join(' | '))});
 const pr=await p.evaluate(probe);
 const msg=[...ax,...pr.over.slice(0,4).map(x=>'OVER '+x),...pr.small.slice(0,3).map(x=>'SMALL '+x),...pr.noncon.slice(0,3).map(x=>'NONTEXT '+x),...p.errs.filter(e=>!/404/.test(e)).map(x=>'ERR '+x)];
 if(msg.length){bad++;console.log('FAIL',file,w,theme,q,'\n  '+msg.join('\n  '))}
 await p.ctx.close()}
for(const v of vars){
 for(const t of themes){
  for(const w of MW)await run(v+'-mobile.html',w,w<300?640:844,t,'solo=fl');
  for(const w of DW)await run(v+'-desktop.html',w,w<800?700:900,t,'solo=x');
  await run(v+'-states.html',1300,900,t);await run(v+'-states.html',390,844,t);
 }
 await run(v+'-mobile.html',390,844,'light','solo=fl&snippet=0');
}
await run('index.html',1300,900,'light');await run('index.html',390,844,'dark');
console.log('done, failing configs:',bad);await b.close();
