// Measures the natural width of each reason chip (variant E) -> gen/chipw.json (read by build.py).
import {launch,open} from './pw.mjs';
import fs from 'fs';
const b=await launch();const p=await open(b,'e-states.html','',900,900);
const w=await p.evaluate(()=>{const o={};document.querySelectorAll('.row[data-kind] .kind').forEach(k=>{const kd=k.closest('.row').dataset.kind;const cw=Math.ceil(k.getBoundingClientRect().width);o[kd]=Math.max(o[kd]||0,cw)});return o});
fs.writeFileSync(new URL('./chipw.json',import.meta.url),JSON.stringify(w,null,1));console.log(JSON.stringify(w));await b.close();
