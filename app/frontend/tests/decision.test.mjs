import {test} from "node:test";
import assert from "node:assert/strict";
import {assess, costSummary, leadDraft, reviewNote} from "../src/work/decision.mjs";

const task = {id:"1", project:"a", issueKey:"EX-1", title:"Update examples", description:"Docs"};
const repo = {name:"demo",snapshotCommit:"abc",patch:"patch",patchSha256:"verified",files:[{path:"docs/file.md"}]};
const run = {phase:"IN_REVIEW",attempt:2,approvedReview:"approved",repositories:[repo],reviews:[{turnId:"2"}],
  commands:[{turnId:"1",test:true,exitCode:0}],runs:[{turnId:"1",attempt:1,duty:"REVIEWER"},{turnId:"2",attempt:2,duty:"REVIEWER"}]};
test("short SQL objectives remain critical, then actual diff raises scope",()=>{
  assert.equal(assess({...task,title:"SQL fix"},null,1).risk,"Critical");
  assert.equal(assess(task,run).risk,"Lightweight");
  assert.equal(assess(task,{...run,repositories:[{...repo,files:[{path:"db/01.sql"}]}]}).risk,"Critical");
  assert.equal(assess(task,{...run,repositories:[{...repo,patchTruncated:true}]}).risk,"Uncertain");
});
test("stale or background commands never count as independent review",()=>{
  assert.equal(assess(task,run).evidence,"Evidence incomplete");
  const command={turnId:"2",test:true,exitCode:0};
  assert.equal(assess(task,{...run,commands:[command]}).evidence,"Reviewer checks observed");
  assert.equal(assess(task,{...run,commands:[{...command,background:true}]}).evidence,"Evidence incomplete");
});
test("Lead draft is bounded, scoped and does not overwrite the human boundary",()=>{
  const draft=leadDraft({...task,description:"x".repeat(30000)},run,assess(task,run),[],[task,{...task,id:"2",project:"b",title:"OTHER_PROJECT"}]);
  assert.ok(draft.length<3500);
  assert.ok(!draft.includes("OTHER_PROJECT"));
  assert.match(draft,/Do not start execution/);
  assert.match(reviewNote(repo,repo.files[0]),/demo\/docs\/file.md @ abc/);
});
test("cost kinds stay separate, unknown is never represented as zero",()=>{
  assert.deepEqual(costSummary([{usage:[]}]),{turns:1,unknown:1,observed:0,estimated:null,reported:null});
  const totals=costSummary([{usage:[{costKind:"REPORTED",costUsd:0.1}]},{usage:[{costKind:"ESTIMATED",costUsd:0.2,partial:true}]}]);
  assert.deepEqual(totals,{turns:2,unknown:1,observed:2,estimated:0.2,reported:0.1});
});
