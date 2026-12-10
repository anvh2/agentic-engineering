// Deterministic check of the assignee/reviewer independence rule used when an issue is saved.
// Run from app/frontend: node tests/review-independence.test.mjs
// Regression: a new issue with neither agent chosen carries the "Unassigned" sentinel in both
// slots and was refused as "one agent as both assignee and reviewer".
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"review-independence-"));
try{
 const outfile=join(dir,"review-independence.mjs");
 await build({entryPoints:[join(root,"src/services/review-independence.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {reviewerIsAssignee,agentSlot}=await import(pathToFileURL(outfile).href);

 assert.equal(reviewerIsAssignee("a1","a1"),true,"one agent in both roles is refused");
 assert.equal(reviewerIsAssignee(" a1 ","a1"),true,"whitespace does not hide the conflict");
 assert.equal(reviewerIsAssignee("a1","a2"),false);
 assert.equal(reviewerIsAssignee("Unassigned","Unassigned"),false,"two empty slots are not a conflict");
 assert.equal(reviewerIsAssignee("","Unassigned"),false);
 assert.equal(reviewerIsAssignee("","") ,false);
 assert.equal(reviewerIsAssignee("a1","Unassigned"),false);
 assert.equal(reviewerIsAssignee("Unassigned","a1"),false);
 assert.equal(agentSlot("Unassigned"),"");
 console.log("review independence: ok");
}finally{await rm(dir,{recursive:true,force:true})}
