import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"activity-status-"));
try{
 const outfile=join(dir,"activity-status.mjs");
 await build({entryPoints:[join(root,"src/services/activity-status.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {activityStatus,turnLabel}=await import(pathToFileURL(outfile).href);

 const failed={phase:"FAILED",attempt:2,active:false};
 assert.equal(activityStatus(failed,{state:"SUCCEEDED",attempt:2}),"Succeeded · attempt 2 failed");
 assert.equal(activityStatus(failed,{state:"FAILED",attempt:1}),"Failed · earlier attempt 1");
 assert.equal(activityStatus({phase:"IN_REVIEW",attempt:1,active:false},{state:"SUCCEEDED",attempt:1}),"Succeeded · attempt 1 ready for review");
 assert.equal(activityStatus({phase:"IMPLEMENTING",attempt:1,active:true},{state:"RUNNING",attempt:1}),"Running");

 const stopped={phase:"STOPPED",attempt:3,active:false};
 assert.equal(turnLabel(stopped,{state:"INTERRUPTED",attempt:3}),"Stopped");
 assert.equal(activityStatus(stopped,{state:"INTERRUPTED",attempt:3}),"Stopped · attempt 3 stopped");
 assert.equal(turnLabel({phase:"INTERRUPTED",attempt:1,active:false},{state:"INTERRUPTED",attempt:1}),"Interrupted");
 assert.equal(turnLabel(stopped,{state:"WAITING_FOR_INPUT",attempt:3}),"Waiting for input");
 console.log("activity status ok");
}finally{
 await rm(dir,{recursive:true,force:true});
}
