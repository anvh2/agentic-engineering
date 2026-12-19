// U-01: the Executions page (nav "Sessions") is a React tree that layout.ts
// unmounts and re-creates on every controller render, and the controller
// renders on every issue-runtime publish while that page is open. Each
// "issue-execution" event therefore re-fetches every attempt summary and
// throws away the Owner's search, status filter and sort.
import assert from "node:assert/strict";
import {boot,cleanup,settle} from "./harness/app-harness.mjs";
import {defaultBackend} from "./harness/app-harness.mjs";

const execution={issue_id:41,issue_key:"ANT-41",project_id:1,title:"Fix import",phase:"IMPLEMENTING",active:true,attempt:1,max_review_rounds:3,pending_comments:0,metadata:{},metrics:{current:{},historical:{}},assignee:{id:7,name:"Emma",username:"emma"},reviewer:{id:8,name:"Rex",username:"rex"},repositories:[],runs:[],commands:[],updated_at:"2026-12-17T10:00:00Z"};
const backend=defaultBackend({
 IssueRuntime:{
  ListIssueExecutions:async()=>[execution],
  GetIssueExecution:async()=>execution,
  IssueConversation:async()=>({messages:[],attempts:[],has_more:false}),
  ListWorkingIssues:async()=>[{id:41,key:"ANT-41",project_id:1,title:"Fix import",description:"",status:"IN_PROGRESS",priority:"NO_PRIORITY",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8}],
 },
 ExecutionTracer:{ListAttemptSummaries:async()=>[{attempt:1,status:"RUNNING",finalized:false,startedAt:"2026-12-17T10:00:00Z",endedAt:"",durationMs:null,spanCount:3,totals:{records:0,costedRecords:0,uncachedInputTokens:null,cacheReadTokens:null,cacheCreationTokens:null,outputTokens:null,reasoningTokens:null,costMicroUsd:null,costCoverage:"UNAVAILABLE",simulated:false}}]},
});
try{
 const app=await boot(backend);
 await app.click('[data-page="Sessions"]');
 await settle(40);
 const input=app.doc.querySelector('.tracer-executions input');
 assert.ok(input,"the Executions page is shown");
 const setter=Object.getOwnPropertyDescriptor(app.w.HTMLInputElement.prototype,"value").set;
 setter.call(input,"fix");
 input.dispatchEvent(new app.w.Event("input",{bubbles:true}));
 await settle(10);
 const before=app.calls["ExecutionTracer.ListAttemptSummaries"]??0;
 assert.equal(app.doc.querySelector(".tracer-executions input").value,"fix","precondition: the search took the text");
 // Three status changes of the running issue, as the runtime emits them.
 for(let i=0;i<3;i++)await app.emit("issue-execution",41);
 // The list refreshes once the events settle (1.5 s), in place.
 await new Promise(r=>setTimeout(r,2000));await settle(10);
 const after=app.calls["ExecutionTracer.ListAttemptSummaries"]??0;
 console.log("ListAttemptSummaries calls before/after 3 events:",before,after);
 assert.equal(app.doc.querySelector('.tracer-executions input')?.value,"fix","the Owner's search survives an execution update");
 assert.equal(after-before,1,"three execution updates refresh the list once (was "+before+", now "+after+")");
}finally{await cleanup();}
