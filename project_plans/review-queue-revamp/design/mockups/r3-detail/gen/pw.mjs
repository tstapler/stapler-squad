// Shared Playwright launcher. Env: PW_DIR (a dir whose node_modules has playwright), CHROME, BASE (http://127.0.0.1:62876/), AXE (path to axe.min.js).
import {createRequire} from 'module';
const PW_DIR=process.env.PW_DIR||'/home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/stapler-squad-promi-mayerials_18e6c1246f915049/tests/e2e/';
const require=createRequire(PW_DIR);
export const {chromium}=require('playwright');
export const base=process.env.BASE||'http://127.0.0.1:62876/';
export const axePath=process.env.AXE||'/tmp/claude-1000/s/549287872060/scratchpad/axe.min.js';
export const launch=()=>chromium.launch({executablePath:process.env.CHROME||'/opt/google/chrome/chrome',args:['--no-sandbox']});
export async function open(browser,file,q,w,h){
 const ctx=await browser.newContext({viewport:{width:w,height:h},hasTouch:w<700});
 const p=await ctx.newPage();p.errs=[];p.on('pageerror',e=>p.errs.push(String(e)));
 await p.goto(base+file+(q?'?'+q:''));await p.waitForTimeout(600);p.ctx=ctx;return p}
