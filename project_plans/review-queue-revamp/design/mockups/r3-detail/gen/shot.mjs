import {launch,open} from './pw.mjs';
const out='/tmp/claude-1000/s/549287872060/scratchpad/r3/';
const jobs=JSON.parse(process.argv[2]); // [[file,query,w,h,name,full]]
const b=await launch();
for(const [f,q,w,h,n,full] of jobs){
 const p=await open(b,f,q,w,h);
 await p.screenshot({path:out+n+'.png',fullPage:!!full});
 if(p.errs.length)console.log(n,'ERR',p.errs.join(' | '));
 await p.ctx.close();
}
await b.close();
