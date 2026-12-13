// First-run readiness is derived from existing status data and states what to do next.
// Run from app/frontend: node tests/readiness.test.mjs
import assert from "node:assert/strict";
import {mkdtemp,readFile,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"readiness-"));
try{
 const outfile=join(dir,"readiness.mjs");
 await build({entryPoints:[join(root,"src/services/readiness.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {harnessReadiness,budgetGuidance,SUGGESTED_BUDGET_USD}=await import(pathToFileURL(outfile).href);
 const status=(name,state,authentication,runtime)=>({name,state,authentication,diagnostic:"",runtime});
 const adapter={ready:true};

 const ready=harnessReadiness(status("Claude","Connected","Authenticated",adapter));
 assert.equal(ready.ready,true);
 assert.equal(ready.guidance,"");

 // Each failure says what to do, with the native CLI's own command.
 const login=harnessReadiness(status("Claude","Login required","Login required"));
 assert.equal(login.ready,false);
 assert.equal(login.command,"claude auth login");
 assert.equal(harnessReadiness(status("Codex","Login required","Login required")).command,"codex login");
 assert.equal(harnessReadiness(status("Codex","Detected","Unknown")).command,"codex login status");
 assert.match(harnessReadiness(status("Claude","Not installed","Unknown")).guidance,/Install it, or set its path/);
 assert.match(harnessReadiness(status("Claude","Connected","Authenticated",{ready:false})).headline,/Adapter not ready/);
 assert.equal(harnessReadiness(status("Claude","Connected","Unknown",adapter)).ready,false,"connected without a verified sign-in is not ready");

 // Unchecked statuses are neither ready nor a failure to fix.
 for(const state of ["Not checked","Checking"]){
  const r=harnessReadiness(status("Claude",state,"Unknown"));
  assert.equal(r.ready,false);
  assert.equal(r.guidance,"");
 }

 // The Overview shows the readiness rows above its empty state, so only a page
 // that is nothing but an empty state may drop the page padding.
 const style=await readFile(join(root,"src/style.css"),"utf8");
 assert.doesNotMatch(style,/\.page-content:has\(>\s*\.ae-empty\)/);

 // Budget guidance is a recommendation; a set budget is never overridden.
 assert.equal(SUGGESTED_BUDGET_USD,10);
 const none=budgetGuidance(0,"WARN");
 assert.equal(none.configured,false);
 assert.match(none.text,/\$10 per issue with Stop before the next turn/);
 assert.match(none.text,/not interrupted/);
 assert.match(none.text,/Nothing changes until you save/);
 const set=budgetGuidance(300,"WARN");
 assert.equal(set.configured,true);
 assert.match(set.text,/\$3\.00/);
 assert.doesNotMatch(set.text,/suggest/i);
}finally{await rm(dir,{recursive:true,force:true});}
