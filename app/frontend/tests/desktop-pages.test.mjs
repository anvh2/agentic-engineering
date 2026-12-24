import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";
const base={project_id:1,description:"",priority:"HIGH",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};
const backend=defaultBackend({IssueRuntime:{
 PreviewExecutionContext:async()=>({global_documents:{},project_knowledge:{},loaded_documents:[],available_documents:[],effective_instructions:"Review repository guidance."}),
 ListWorkingIssues:async()=>[{...base,id:41,key:"ANT-41",title:"Review context memory",status:"TODO",created_at:"2026-12-14T12:00:00Z"},{...base,id:42,key:"ANT-42",title:"Verify terminal",status:"IN_REVIEW",created_at:"2026-12-21T12:00:00Z"},{...base,id:43,key:"ANT-43",title:"Plan index",status:"BACKLOG",created_at:"2026-12-21T12:00:00Z"}],
},KnowledgeSource:{
 LoadLocal:async()=>({schemaVersion:1,id:"pack",version:"1",status:"approved",language:"en",root:"/pack",ref:"main",groups:[{id:"go",title:"Go"}],entries:[{id:"GO-01",title:"Go conventions",path:"go.md",kind:"standards",group:"go",load:"bootstrap",status:"approved",bytes:100,tokens:20}]})
}});
try{
 const app=await boot(backend),doc=app.doc;
 const nav=async p=>app.click('.app-rail [data-page="'+p+'"]');
 await app.click('[data-switch-project="1"]');
 assert.equal(doc.querySelectorAll(".home-overview table,.home-overview .daily-row").length,0,"Overview has no lists by default");
 assert.match(doc.querySelector(".overview-distribution").textContent,/Todo1/);
 assert.match(doc.querySelector(".overview-team-stats").textContent,/Registered/);
 assert.equal(doc.querySelectorAll(".overview-quick button").length,8);
 assert.match(doc.querySelector(".overview-today-heading").textContent,/Today/);
 assert.match(doc.querySelector(".overview-focus-item").textContent,/Verify terminal/);
 assert.ok(doc.querySelector('.overview-item[data-home-issue="41"]'),"queue links to an actual issue");
 await app.click('.overview-quick [data-page="Objectives"]');
 assert.ok(doc.querySelector("#work-root"));
 await nav("Overview");
 await nav("Objectives");
 assert.equal(doc.querySelectorAll(".desk-board .wk-card").length,2);
 await app.click('.desk-segment button[aria-pressed="false"]');
 assert.equal(doc.querySelectorAll(".desk-issue-list tbody tr").length,2);
 const mode=async label=>{const el=[...doc.querySelectorAll(".desk-segment button")].find(b=>b.textContent.trim()===label);assert.ok(el);el.click();await settle(20)};
 await mode("Backlog");
 assert.match(doc.querySelector(".desk-issue-list").textContent,/Plan index/);
 assert.ok(doc.querySelector('[aria-label="Move to Working"]'));
 assert.equal(doc.querySelectorAll(".desk-issue-list tbody tr").length,1);
 await mode("History");
 const week=doc.querySelector('[aria-label="Select issue week"]');
 assert.equal(week.options.length,2);
 week.value="2026-12-14";week.dispatchEvent(new app.w.Event("change",{bubbles:true}));await settle(20);
 assert.match(doc.querySelector(".desk-issue-list").textContent,/Review context memory/);
 assert.doesNotMatch(doc.querySelector(".desk-issue-list").textContent,/Verify terminal/);
 await mode("List");
 const filter=doc.querySelector('[aria-label="Filter issue status"]');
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
 assert.match(doc.querySelector("#overview-attention-root").textContent,/Needs attention/);
 assert.equal(doc.querySelector(".overview-attention-detail"),null);
 await app.click('[data-attention="reviews"]');
 assert.match(doc.querySelector("#overview-attention-root").textContent,/Verify terminal/);
 await nav("Projects");
 assert.ok(doc.querySelector(".desk-project-card"));
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0);
 assert.equal(backend.calls["IssueRuntime.SaveWorkingIssue"]??0,0);
 console.log("Desktop content pages preserve backend routing and the original issue and agent detail");
}finally{await cleanup();}
