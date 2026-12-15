import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"pr-status-"));
try{
 const outfile=join(dir,"pr-status.mjs");
 await build({entryPoints:[join(root,"src/services/pr-status.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const p=await import(pathToFileURL(outfile).href);

 // GitHub hides branch protection while a pull request is a draft, so the
 // merge line says what is known instead of promising a merge.
 const open=p.toPullRequestStatus({number:12,url:"https://github.com/o/r/pull/12",state:"OPEN",draft:true,ci:"FAILED",approvals:"CHANGES_REQUESTED",protection:"UNKNOWN",
  detail:"No conflicts; GitHub checks branch protection once the pull request is marked ready.",checked_at:"2026-12-14T17:00:00Z"});
 assert.equal(open.number,12);
 assert.equal(open.checkedAt,"2026-12-14T17:00:00Z");
 assert.deepEqual(p.pullRequestLines(open).map(l=>[l.label,l.value,l.tone]),[
  ["State","Open, draft","neutral"],
  ["Checks","Failed","danger"],
  ["Review","Changes requested","danger"],
  ["Merge","No conflicts; GitHub checks branch protection once the pull request is marked ready.","neutral"],
 ]);
 const ready=p.pullRequestLines(p.toPullRequestStatus({state:"OPEN",ci:"PASSED",approvals:"SATISFIED",protection:"SATISFIED"}));
 assert.deepEqual(ready.at(-1),{label:"Merge",value:"Mergeable",tone:"success"});

 const none=p.pullRequestLines(p.toPullRequestStatus({state:"OPEN",ci:"NONE",approvals:"PENDING",protection:"BLOCKED",detail:"Branch protection or the base branch blocks the merge (behind)."}));
 assert.deepEqual(none.map(l=>l.value),["Open","No checks reported","Waiting for review","Branch protection or the base branch blocks the merge (behind)."]);

 const merged=p.pullRequestLines(p.toPullRequestStatus({state:"MERGED",ci:"PASSED",approvals:"SATISFIED",protection:"UNKNOWN"}));
 assert.deepEqual(merged.map(l=>l.label),["State","Checks","Review"],"a merged pull request shows no merge gate");

 const moved=p.pullRequestLines(p.toPullRequestStatus({state:"OPEN",ci:"PENDING",approvals:"SATISFIED",protection:"SATISFIED",head_moved:true}));
 assert.equal(moved.at(-1).label,"Head");
 assert.equal(moved.at(-1).tone,"warning");
 assert.equal(moved[1].value,"Running");

 assert.equal(p.toPullRequestStatus({}).checkedAt,"");
}finally{await rm(dir,{recursive:true,force:true});}
