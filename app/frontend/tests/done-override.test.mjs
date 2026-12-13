import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"done-override-"));
try{
 const outfile=join(dir,"done-override.mjs");
 await build({entryPoints:[join(root,"src/services/done-override.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const d=await import(pathToFileURL(outfile).href);

 assert.deepEqual(d.doneWarnings({phase:"",active:false}),[]);
 assert.equal(d.overrideStop({phase:"",active:false}),"NONE");

 assert.equal(d.overrideStop({phase:"IMPLEMENTING",active:true}),"STOP");
 assert.equal(d.overrideStop({phase:"STOPPING",active:true}),"STOP");
 assert.equal(d.overrideStop({phase:"ACCEPTING",active:true}),"WAIT");
 assert.deepEqual(d.doneWarnings({phase:"REVIEWING",active:true}),["The execution is running (reviewing).","No independent review approved this result."]);

 assert.deepEqual(d.doneWarnings({phase:"FAILED",active:false}),["The execution failed.","No independent review approved this result."]);
 assert.deepEqual(d.doneWarnings({phase:"IN_REVIEW",active:false,approvedReview:"r1"}),["The reviewed result waits for your acceptance and stays unaccepted."]);

 const blocked={status:"BLOCKED",repositories:[{status:"BLOCKED"}]};
 assert.deepEqual(d.doneWarnings({phase:"ACCEPTED",active:false,approvedReview:"r1",delivery:blocked}),["Delivery is blocked: 1 of 1 repositories not completed."]);
 assert.deepEqual(d.doneWarnings({phase:"ACCEPTED",active:false,delivery:{status:"COMPLETED",repositories:[{status:"COMPLETED"}]}}),[]);
 assert.deepEqual(d.doneWarnings({phase:"ACCEPTED",active:false}),[]);

 const history=[
  {from:"TODO",to:"IN_PROGRESS",actor:"Runtime",at:"2026-12-12T08:00:00Z"},
  {from:"IN_PROGRESS",to:"IN_REVIEW",actor:"Runtime",at:"2026-12-12T08:05:00Z"},
  {from:"IN_REVIEW",to:"DONE",actor:"Director",at:"2026-12-12T09:00:00Z",override:true,reason:"PR closed; shipped elsewhere"},
 ];
 assert.deepEqual(d.historyLine(history[0]),{actor:"Runtime",text:"moved this issue from Todo to In Progress"});
 assert.deepEqual(d.historyLine(history[2]),{actor:"You",text:"moved this issue from In Review to Done by manual override: PR closed; shipped elsewhere"});
 assert.deepEqual(d.historyLine({...history[2],reason:undefined}),{actor:"You",text:"moved this issue from In Review to Done by manual override"});

 assert.equal(d.manualDone({status:"DONE",history}),history[2]);
 const accepted=[...history.slice(0,2),{from:"IN_REVIEW",to:"DONE",actor:"Runtime",at:"2026-12-12T09:00:00Z"}];
 assert.equal(d.manualDone({status:"DONE",history:accepted}),undefined);
 assert.equal(d.manualDone({status:"TODO",history:[...history,{from:"DONE",to:"TODO",actor:"Director",at:"2026-12-12T10:00:00Z"}]}),undefined);
 assert.equal(d.manualDone({status:"DONE"}),undefined);
}finally{
 await rm(dir,{recursive:true,force:true});
}
