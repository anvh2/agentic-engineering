// Deterministic check of the turn and attempt status vocabulary (D-08, D-13).
// Run from app/frontend: node tests/activity-status.test.mjs
// It bundles src/services/activity-status.ts with the esbuild that Vite installs.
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

 // D-08: a succeeded turn of a failed attempt never reads as plain success.
 const failed={phase:"FAILED",attempt:2,active:false};
 assert.equal(activityStatus(failed,{state:"SUCCEEDED",attempt:2}),"Succeeded · attempt 2 failed");
 assert.equal(activityStatus(failed,{state:"FAILED",attempt:1}),"Failed · earlier attempt 1");
 assert.equal(activityStatus({phase:"IN_REVIEW",attempt:1,active:false},{state:"SUCCEEDED",attempt:1}),"Succeeded · attempt 1 ready for review");
 // A running attempt has no outcome yet.
 assert.equal(activityStatus({phase:"IMPLEMENTING",attempt:1,active:true},{state:"RUNNING",attempt:1}),"Running");

 // D-13: a turn cut short by Stop uses the execution's word.
 const stopped={phase:"STOPPED",attempt:3,active:false};
 assert.equal(turnLabel(stopped,{state:"INTERRUPTED",attempt:3}),"Stopped");
 assert.equal(activityStatus(stopped,{state:"INTERRUPTED",attempt:3}),"Stopped · attempt 3 stopped");
 // An application restart stays an interruption.
 assert.equal(turnLabel({phase:"INTERRUPTED",attempt:1,active:false},{state:"INTERRUPTED",attempt:1}),"Interrupted");
 assert.equal(turnLabel(stopped,{state:"WAITING_FOR_INPUT",attempt:3}),"Waiting for input");
 console.log("activity status ok");
}finally{
 await rm(dir,{recursive:true,force:true});
}
