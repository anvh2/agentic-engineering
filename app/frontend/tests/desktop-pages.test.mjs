import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";
const base={project_id:1,description:"",priority:"HIGH",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};
let created=false;
const backend=defaultBackend({IssueRuntime:{
 PreviewExecutionContext:async()=>({global_documents:{},project_knowledge:{},loaded_documents:[],available_documents:[],effective_instructions:"Review repository guidance."}),
 ListWorkingIssues:async()=>[{...base,id:41,key:"ANT-41",title:"Review context memory",status:"TODO",created_at:"2026-12-14T12:00:00Z"},{...base,id:42,key:"ANT-42",title:"Verify terminal",status:"IN_REVIEW",created_at:"2026-12-21T12:00:00Z"},{...base,id:43,key:"ANT-43",title:"Plan index",status:"BACKLOG",created_at:"2026-12-21T12:00:00Z"}],
},HarnessConsole:{
 ChatConversations:async k=>k.agent_id===7?[{id:19,title:"Review workspace index",messages:2,archived:false,updated_at:"2026-12-24T10:00:00Z"},{id:20,title:"Archived chat",messages:1,archived:true,updated_at:"2026-12-24T11:00:00Z"},...(created?[{id:21,title:"New conversation",messages:0,archived:false}]:[])]:[],
 NewChatConversation:async k=>{assert.equal(k.agent_id,7);created=true;return {id:21,title:"New conversation",messages:0,archived:false}},
},KnowledgeSource:{
 LoadLocal:async()=>({schemaVersion:1,id:"pack",version:"1",status:"approved",language:"en",root:"/pack",ref:"main",groups:[{id:"go",title:"Go"}],entries:[{id:"GO-01",title:"Go conventions",path:"go.md",kind:"standards",group:"go",load:"bootstrap",status:"approved",bytes:100,tokens:20}]})
}});
try{
 const app=await boot(backend),doc=app.doc;
 const nav=async p=>app.click('.app-rail [data-page="'+p+'"]');
 await app.click('[data-switch-project="1"]');
 assert.equal(doc.querySelectorAll(".home-overview table,.home-overview .metric").length,0,"No vanity metrics or large tables");
 assert.equal(doc.querySelectorAll(".ov-quick button").length,3);
 // Overview is inside the desktop shell's main landmark; layout tags must
 // not inherit the shell's global main/aside sizing and sticky styles.
 assert.equal(doc.querySelector(".overview-command main, .overview-command aside"),null);
 assert.equal(doc.querySelector(".ov-main").tagName,"DIV");
 assert.equal(doc.querySelector(".ov-aside").getAttribute("aria-label"),"Resume and shortcuts");
 assert.match(doc.querySelector(".ov-heading").textContent,/Today/);
 assert.match(doc.querySelector(".ov-attention-rows").textContent,/Verify terminal/);
 assert.match(doc.querySelector(".ov-main").textContent,/Review context memory/);
 await app.click('[data-attention="reviews"] button');
 assert.ok(doc.querySelector(".ov-drawer[open]"));
 await app.click('.ov-drawer [aria-label="Close preview"]');
 assert.equal(doc.querySelector(".ov-drawer"),null);
 assert.match(doc.querySelector(".ov-aside").textContent,/Review workspace index/);
 assert.doesNotMatch(doc.querySelector(".ov-aside").textContent,/Archived chat/);
 await app.click('[data-overview-conversation="19"]');
 assert.ok(doc.querySelector("#agent-chat-prompt"));
 await nav("Overview");
 await app.click(".ov-quick button:nth-child(2)");
 await app.click('[data-overview-new-chat="7"]');
 assert.equal(backend.calls["HarnessConsole.NewChatConversation"],1);
 assert.ok(doc.querySelector("#agent-chat-prompt"));
 await nav("Overview");
 await app.click(".ov-quick [data-home-issue=new]");
 assert.match(doc.querySelector("#work-root").textContent,/New issue/i);
 await nav("Overview");
 await app.click('.ov-main [data-page="Objectives"]');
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
 // Context discovery is a simulated flow, not evidence of new runtime reads.
 const graph=()=>doc.querySelector("[data-context-overview]");
 const details=()=>doc.querySelector("[data-knowledge-details]");
 assert.equal(Number(graph().getAttribute("viewBox").split(" ")[3]),312,"The overview stays compact");
 assert.equal(details().open,false,"Knowledge document details are collapsed by default");
 for(const [key,label] of [["engineering-knowledge","Engineering Knowledge"],["project-memory","Project Memory"],["repository-intelligence","Repository Intelligence"],["context-manifest","Issue Context Manifest"]]){
  assert.equal(graph().querySelector('[data-context-stage="'+key+'"]').getAttribute("aria-label"),label);
 }
 assert.match(graph().querySelector('[data-context-stage="project-memory"]').textContent,/Target · not measured/);
 assert.match(graph().querySelector('[data-context-stage="repository-intelligence"]').textContent,/Target · not measured/);
 assert.equal(JSON.parse(doc.querySelector("[data-knowledge-preview]").getAttribute("data-knowledge-entries")).length,1,"Only configured engineering documents contribute to preview estimates");
 await app.click("[data-knowledge-details] summary");
 assert.ok(details().open,"Document groups can be opened on demand");
 await app.click("[data-knowledge-group-toggle]");
 assert.equal(details().querySelector("[data-knowledge-group-toggle]").getAttribute("aria-expanded"),"true");
 assert.ok(details().querySelector("[data-knowledge-label]"));
 assert.equal(graph().getAttribute("viewBox"),"0 0 840 312","Expanding documents must not resize the overview");
 await app.click('[data-tab="Knowledge Timeline"]');
 assert.ok(doc.querySelector("[data-knowledge-preview] table"));
 assert.match(doc.querySelector("[data-knowledge-preview] table").textContent,/Go conventions/);
 await app.click('[data-tab="Knowledge Context"]');
 assert.ok(doc.querySelector("[data-knowledge-category]"));
 await app.click('[data-tab="Knowledge Graph"]');
 assert.ok(graph());
 assert.equal(details().open,false);
 await app.click("[data-knowledge-details] summary");
 assert.equal(details().querySelector("[data-knowledge-group-toggle]").getAttribute("aria-expanded"),"true");
 await app.click("[data-knowledge-replay]");
 assert.match(doc.querySelector("[data-knowledge-phase]").textContent,/Waiting/);
 await nav("Engineering DNA");
 assert.match(doc.querySelector(".kn-library").textContent,/Go conventions/);
 assert.equal(doc.querySelectorAll("#knowledge-list tr").length,1);
 await nav("Overview");
 assert.match(doc.querySelector("#overview-attention-root").textContent,/Needs your attention/);
 await app.click('[data-attention="reviews"] button');
 assert.match(doc.querySelector(".ov-drawer").textContent,/Verify terminal/);
 assert.ok(doc.querySelector('.ov-drawer [data-daily-issue="42"]'));
 await app.click('.ov-drawer [aria-label="Close preview"]');
 await nav("Projects");
 assert.ok(doc.querySelector(".desk-project-card"));
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0);
 assert.equal(backend.calls["IssueRuntime.SaveWorkingIssue"]??0,0);
 console.log("Desktop content pages preserve backend routing and the original issue and agent detail");
}finally{await cleanup();}
