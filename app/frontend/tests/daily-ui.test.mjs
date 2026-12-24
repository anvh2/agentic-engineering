import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

const baseIssue={id:41,key:"ANT-41",project_id:1,title:"Fix import",description:"",status:"IN_PROGRESS",priority:"NO_PRIORITY",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};
const review={...baseIssue,id:42,key:"OPS-42",project_id:2,title:"Review database change",status:"IN_REVIEW"};
let execution={issue_id:41,issue_key:"ANT-41",project_id:1,title:"Fix import",phase:"IMPLEMENTING",active:true,attempt:1,max_review_rounds:3,pending_comments:0,metadata:{},metrics:{current:{},historical:{}},assignee:{id:7,name:"Emma",username:"emma"},reviewer:{id:8,name:"Rex",username:"rex"},repositories:[],runs:[],commands:[],updated_at:"2026-12-22T10:00:00Z"};
let confirmAnswer=false,saved,stops=0,checks=0,deliveryReads=0;
const backend=defaultBackend({
 IssueRuntime:{
  ListProjects:async()=>[{id:1,name:"Antra",key:"ANT",metadata:{},repositories:[]},{id:2,name:"Operations",key:"OPS",metadata:{},repositories:[]}],
  ListWorkingIssues:async()=>[baseIssue,review],ListIssueExecutions:async()=>[execution],GetIssueExecution:async()=>execution,
  IssueConversation:async()=>({messages:[],attempts:[],has_more:false}),
  StopIssue:async(id)=>{assert.equal(id,41);stops++;execution={...execution,phase:"INTERRUPTED",active:false};return execution},
  SaveWorkingIssue:async(record)=>{saved=record;return {...record,id:43,key:"OPS-43",version:1}},
 },
 HarnessConsole:{Confirm:async()=>confirmAnswer},
});
backend.go.cmd.DeliveryRuntime={
 IssueDelivery:async()=>null,
 ProjectDeliveries:async(id)=>{deliveryReads++;return id===2?[{id:9,issue_id:42,attempt_number:1,status:"COMPLETED",repositories:[{repository_id:5,name:"ops-api",path:"/ops",version:1,status:"COMPLETED",delivery_branch:"feature/test",target_branch:"main",pull_request_url:"https://github.com/example/ops-api/pull/7",pull_request_head:"abc123"}]}]:[]},
 PullRequestStatus:async(...args)=>{assert.deepEqual(args,[2,42,5]);checks++;return {number:7,state:"OPEN",draft:true,ci:"FAILED",approvals:"CHANGES_REQUESTED",protection:"BLOCKED",checked_at:"2026-12-22T10:15:00Z"}}
};
try{
 const app=await boot(backend);
 const view=()=>app.doc.querySelector("#daily-root, #overview-attention-root");
 const button=(label)=>[...view().querySelectorAll("button")].find(b=>b.textContent.trim()===label);
 const click=async(el)=>{assert.ok(el);el.click();await settle(30)};
 const nav=async(page)=>{app.w.dispatchEvent(new app.w.CustomEvent("ae:productivity-navigate",{detail:{kind:"page",page}}));await settle(30)};
 await nav("Overview");
 assert.equal(view().querySelector(".daily-row"),null,"overview shows counts, not an issue list");
 assert.match(view().querySelector('[data-attention="reviews"]').textContent,/0.*Owner review/s,"selected project excludes unrelated reviews");
 assert.equal(checks,0,"opening Overview does not call GitHub");
 assert.ok(deliveryReads>=2);
 // Cross-project filtering and navigation work without starting a task.
 await app.click('[data-switch-project="2"]');await settle(30);
 await click(view().querySelector('[data-attention="reviews"]'));
 assert.doesNotMatch(view().textContent,/Fix import/);
 await click(view().querySelector('[data-daily-issue="42"]'));
 assert.ok(app.doc.querySelector("#work-root"));
 assert.match(app.doc.querySelector("#work-root").textContent,/OPS-42/);
 // Runtime actions require explicit approval; quota is not guessed.
 await app.click('.rail-item[data-page="Sessions"]');await nav("Runtime Control");
 assert.match(view().textContent,/Fix import/);
 assert.match(view().textContent,/Subscription quota.*Unavailable/s);
 assert.ok(button("Stop all").disabled);
 await click(button("Stop"));assert.equal(stops,0);
 confirmAnswer=true;await click(button("Stop"));assert.equal(stops,1);
 assert.match(view().textContent,/No active issue executions observed/);
 // PR status is read-only, requested manually, and visible in Today.
 await app.click('.rail-item[data-page="Objectives"]');await nav("Pull Requests");
 assert.match(view().textContent,/ops-api/);assert.equal(checks,0);
 await click(button("Check GitHub"));assert.equal(checks,1);
 assert.match(view().textContent,/Changes requested/);assert.match(view().textContent,/Failed/);
 assert.ok(button("Fix CI with agent").disabled);
 await app.click('.rail-item[data-page="Overview"]');await nav("Overview");
 assert.match(view().querySelector('[data-attention="pr"]').textContent,/1.*PR checks failed/s);
 await click(view().querySelector('[data-attention="pr"]'));
 assert.match(view().textContent,/ops-api/);
 // Playbook selection, preview, and issue creation use existing work board API.
 await app.click('.rail-item[data-page="Objectives"]');await nav("Playbooks");
 assert.equal(view().querySelectorAll(".daily-playbook").length,8);
 await click(view().querySelectorAll(".daily-playbook")[2]);
 assert.match(view().textContent,/CI failure investigation/);
 assert.ok(button("Create backlog issue").disabled);
 const input=view().querySelector("textarea");
 Object.getOwnPropertyDescriptor(app.w.HTMLTextAreaElement.prototype,"value").set.call(input,"Reproduce failed checks");
 input.dispatchEvent(new app.w.Event("input",{bubbles:true}));await settle(10);
 assert.equal(button("Create backlog issue").disabled,false);
 confirmAnswer=false;await click(button("Create backlog issue"));assert.equal(saved,undefined);
 confirmAnswer=true;await click(button("Create backlog issue"));
 assert.equal(saved.status,"BACKLOG");assert.equal(saved.assignee_id,null);
 assert.match(saved.description,/Reproduce failed checks/);
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0);
 assert.equal(backend.calls["HarnessConsole.RunAgentContextChat"]??0,0);
 console.log("Daily UI: navigation, project scope, explicit stop, read-only PR checks, safe backlog creation passed");
}finally{await cleanup()}

