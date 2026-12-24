import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";
const base={project_id:1,description:"",priority:"HIGH",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};
const backend=defaultBackend({IssueRuntime:{
 PreviewExecutionContext:async()=>({global_documents:{},project_knowledge:{},loaded_documents:[],available_documents:[],effective_instructions:"Review repository guidance."}),
 ListWorkingIssues:async()=>[{...base,id:41,key:"ANT-41",title:"Review context memory",status:"TODO"},{...base,id:42,key:"ANT-42",title:"Verify terminal",status:"IN_REVIEW"},{...base,id:43,key:"ANT-43",title:"Plan index",status:"BACKLOG"}],
},KnowledgeSource:{
 LoadLocal:async()=>({schemaVersion:1,id:"pack",version:"1",status:"approved",language:"en",root:"/pack",ref:"main",groups:[{id:"go",title:"Go"}],entries:[{id:"GO-01",title:"Go conventions",path:"go.md",kind:"standards",group:"go",load:"bootstrap",status:"approved",bytes:100,tokens:20}]})
}});
try{
 const app=await boot(backend),doc=app.doc;
 const nav=async p=>app.click('.app-rail [data-page="'+p+'"]');
 await app.click('[data-switch-project="1"]');
 assert.equal(doc.querySelectorAll(".desk-overview-grid table tbody tr").length,2);
 assert.match(doc.querySelector(".desk-grid-two").textContent,/Delivery & context/);
 await nav("Objectives");
 assert.equal(doc.querySelectorAll(".desk-board .wk-card").length,3);
 await app.click('.desk-segment button[aria-pressed="false"]');
 assert.equal(doc.querySelectorAll(".desk-issue-list tbody tr").length,3);
 const filter=doc.querySelector('[aria-label="Filter issue status"]');
 filter.value="BACKLOG";filter.dispatchEvent(new app.w.Event("change",{bubbles:true}));await settle(20);
 assert.match(doc.querySelector(".desk-issue-list").textContent,/Plan index/);
 assert.ok(doc.querySelector('[aria-label="Move to Working"]'));
 filter.value="TODO";filter.dispatchEvent(new app.w.Event("change",{bubbles:true}));await settle(20);
 assert.equal(doc.querySelectorAll(".desk-issue-list tbody tr").length,1);
 assert.match(doc.querySelector(".desk-issue-list").textContent,/Review context memory/);
 assert.doesNotMatch(doc.querySelector(".desk-issue-list").textContent,/Verify terminal/);
 await app.click('.desk-issue-list [data-board-id="41"]');
 assert.ok(doc.querySelector(".wk-detail"),"list opens original issue detail");
 await nav("Team");
 assert.equal(doc.querySelectorAll(".desk-agent-card").length,2);
 assert.equal(doc.querySelector(".section-sidebar"),null,"Team tabs are inline rather than a duplicate sidebar");
 await app.click('.desk-agent-card [data-harness="7"]');
 assert.ok(doc.querySelector(".team-split"),"agent card opens original detail");
 assert.match(doc.querySelector("[data-execution-context-preview]").textContent,/Review repository guidance/);
 await nav("Engineering DNA");
 assert.match(doc.querySelector(".kn-library").textContent,/Go conventions/);
 assert.equal(doc.querySelectorAll("#knowledge-list tr").length,1);
 await nav("Overview");
 assert.match(doc.querySelector("#overview-attention-root").textContent,/Attention inbox/);
 assert.match(doc.querySelector("#overview-attention-root").textContent,/Verify terminal/);
 await nav("Projects");
 assert.ok(doc.querySelector(".desk-project-card"));
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0);
 assert.equal(backend.calls["IssueRuntime.SaveWorkingIssue"]??0,0);
 console.log("Desktop content pages preserve backend routing and the original issue and agent detail");
}finally{await cleanup();}
