import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

const first={id:41,key:"ANT-41",project_id:1,title:"Fix import reliability",description:"Reproduce the failure",status:"IN_PROGRESS",priority:"NO_PRIORITY",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};
const other={...first,id:42,key:"OPS-42",project_id:2,title:"Review database change",status:"IN_REVIEW"};
const patch="diff --git a/src/import.ts b/src/import.ts\n@@ -1,1 +1,1 @@\n-old\n+fixed";
const run={issue_id:41,issue_key:"ANT-41",project_id:1,title:first.title,phase:"IMPLEMENTING",active:true,attempt:2,metadata:{},metrics:{current:{},historical:{}},assignee:{id:7,name:"Emma"},reviewer:{id:8,name:"Rex"},repositories:[{name:"api",path:"/private/dev/api",checkout:{repository_id:5,base:"abc123",snapshot_commit:"def456",files:[{path:"src/import.ts",status:"M",added:1,deleted:1}]},patch}],runs:[],commands:[],updated_at:"2026-12-22T10:00:00Z"};
let saved,confirmAnswer=false,copied="";
const backend=defaultBackend({IssueRuntime:{
 ListProjects:async()=>[{id:1,name:"Antra",key:"ANT",metadata:{profile:{application:"Desktop",architecture:"Modular monolith",instructions:"Internal instructions"}},repositories:[{id:5,name:"api",local_path:"/private/dev/api"}]},{id:2,name:"Operations",key:"OPS",metadata:{},repositories:[{id:6,name:"ops-api",local_path:"/private/ops"}]}],
 ListWorkingIssues:async()=>[first,other,...(saved?[{...saved,id:43,key:"OPS-43",version:1}]:[])],
 ListIssueExecutions:async()=>[run],GetIssueExecution:async()=>run,IssueConversation:async()=>({messages:[],attempts:[],has_more:false}),
 SaveWorkingIssue:async(record)=>{saved=record;return {...record,id:43,key:"OPS-43",version:1}},
},HarnessConsole:{Confirm:async()=>confirmAnswer}});
try{
 const app=await boot(backend);
 Object.defineProperty(app.w.navigator,"clipboard",{configurable:true,value:{writeText:async(value)=>{copied=value}}});
 const view=()=>app.doc.querySelector("#daily-root");
 const button=(label,root=view())=>[...root.querySelectorAll("button")].find(b=>b.textContent.trim()===label);
 const click=async(el)=>{assert.ok(el);el.click();await settle(20)};
 const change=async(el,value)=>{assert.ok(el);const ctor=el instanceof app.w.HTMLTextAreaElement?app.w.HTMLTextAreaElement:el instanceof app.w.HTMLSelectElement?app.w.HTMLSelectElement:app.w.HTMLInputElement;Object.getOwnPropertyDescriptor(ctor.prototype,"value").set.call(el,value);el.dispatchEvent(new app.w.Event(ctor===app.w.HTMLSelectElement?"change":"input",{bubbles:true}));await settle(10)};
 const shortcut=async()=>{app.w.dispatchEvent(new app.w.KeyboardEvent("keydown",{key:"k",metaKey:true,bubbles:true,cancelable:true}));await settle(10)};
 const search=()=>app.doc.querySelector('[aria-label="Search quick actions"]');
 const enter=async()=>{search().dispatchEvent(new app.w.KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}));await settle(30)};
 const palette=async(query)=>{await shortcut();await change(search(),query);await enter()};
 // The sole search control lives in the native top bar and opens the same
 // palette as the keyboard shortcut; the drag region itself remains intact.
 const topSearch=app.doc.querySelector(".native-dragbar [data-quick-actions]");
 assert.ok(topSearch,"top bar search is present");
 assert.match(topSearch.querySelector(".native-command-label").textContent,/Antra|Operations/);
 assert.ok(topSearch.querySelector(".native-command-shortcut"));
 assert.equal(app.doc.querySelectorAll("[data-quick-actions]").length,1);
 assert.equal(app.doc.querySelector(".app-rail [data-quick-actions]"),null);
 assert.equal(topSearch.closest('[aria-hidden="true"]'),null);
 await click(topSearch);assert.ok(search());
 search().dispatchEvent(new app.w.KeyboardEvent("keydown",{key:"Escape",bubbles:true,cancelable:true}));await settle(10);
 assert.equal(search(),null);
 // Opening the global palette does not re-render or execute anything.
 await shortcut();assert.ok(search());assert.equal(app.doc.activeElement,search());
 await change(search(),"OPS-42");assert.match(app.doc.querySelector("#quick-results").textContent,/Review database change/);
 await enter();assert.equal(search(),null);assert.match(app.doc.querySelector("#work-root").textContent,/OPS-42/);
 assert.equal(app.doc.querySelector(".native-command-label").textContent,"Operations","command center reflects project context");
 // Capture into the original Manual composer rather than a duplicate page.
 assert.equal(app.doc.querySelector('[data-page="Quick Task"]'),null);
 await palette("Create issue");
 const dialog=()=>app.doc.querySelector('[role="dialog"][aria-label="Create issue"]');
 assert.ok(dialog(),"palette opens the existing issue composer");
 assert.match(dialog().textContent,/Operations.*Create issue/s);
 const title=dialog().querySelector("#issue-title");
 assert.equal(app.doc.activeElement,title);
 assert.equal(dialog().querySelector("#issue-status").value,"TODO");
 await change(title,"Add regression case");
 assert.equal(saved,undefined,"opening the composer does not persist an issue");
 // Do not interrupt an unsaved composer with another palette.
 await shortcut();assert.equal(search(),null);assert.equal(title.value,"Add regression case");
 await click(dialog().querySelector('[data-board-close]'));
 assert.ok(dialog(),"declining the existing draft discard preserves it");
 title.dispatchEvent(new app.w.KeyboardEvent("keydown",{key:"Enter",metaKey:true,bubbles:true,cancelable:true}));await settle(30);
 assert.equal(dialog(),null);
 assert.equal(saved.project_id,2);assert.equal(saved.title,"Add regression case");assert.equal(saved.status,"TODO");assert.equal(saved.assignee_id,null);
 assert.match(app.doc.querySelector("#work-root").textContent,/Add regression case/);
 // All-projects scope provides explicit project choices, not an arbitrary
 // default that could accidentally create an issue in the wrong project.
 await click(app.doc.querySelector('[data-switch-project="all"]'));
 await shortcut();await change(search(),"Create issue");
 const choices=[...app.doc.querySelectorAll("#quick-results [role=option]")];
 assert.equal(choices.length,2);
 const antra=choices.find(el=>el.textContent.includes("Antra"));assert.ok(antra);await click(antra);
 assert.ok(dialog());assert.match(dialog().textContent,/Antra.*Create issue/s);
 assert.equal(app.doc.activeElement,dialog().querySelector("#issue-title"));
 await click(dialog().querySelector('[data-board-close]'));assert.equal(dialog(),null);
 // Developer workspace reads only captured repository evidence.
 await palette("Workspace");assert.equal(view().querySelector("h1").textContent,"Workspace");assert.ok(app.doc.querySelector('.section-sidebar [data-page="Workspace"]'));await change(view().querySelector('[aria-label="Select project"]'),"1");await change(view().querySelector('[aria-label="Select issue"]'),"41");
 assert.match(view().textContent,/def456/);
 await click(button("Open read-only diff & evidence"));assert.match(view().querySelector(".wk-changes").textContent,/src\/import.ts/);
 assert.match(view().querySelector(".wk-changes").textContent,/\+fixed/);
 await click(view().querySelector('[aria-label="Back to issue"]'));
 assert.ok(button("Execution trace"));
 await change(view().querySelector('[aria-label="Select project"]'),"2");
 assert.doesNotMatch(view().textContent,/def456|\/private\/dev\/api/);
 // Context handoff is scoped, truthful, and explicit; no chat or filesystem
 // output is included, and drafts don't leak to another project.
 await palette("Context Handoff");await change(view().querySelector('[aria-label="Select project"]'),"1");await change(view().querySelector('[aria-label="Select issue"]'),"41");
 const notes=view().querySelectorAll("textarea");
 await change(notes[0],"Reproduced the failure");await change(notes[2],"Verify tests after review");
 const preview=()=>view().querySelector('[aria-label="Handoff preview"]').textContent;
 assert.match(preview(),/ANT-41/);assert.match(preview(),/def456/);assert.match(preview(),/Verify tests after review/);
 assert.doesNotMatch(preview(),/\/private\/dev\/api|Internal instructions|\+fixed/);
 await click(button("Copy handoff"));assert.equal(copied,preview());
 await change(view().querySelector('[aria-label="Select project"]'),"2");assert.doesNotMatch(preview(),/ANT-41|Reproduced the failure|def456/);
 await change(view().querySelector('[aria-label="Select project"]'),"1");await change(view().querySelector('[aria-label="Select issue"]'),"41");assert.match(preview(),/Reproduced the failure/);
 await click(button("Clear draft"));assert.doesNotMatch(preview(),/Reproduced the failure/);
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0);
 assert.equal(backend.calls["HarnessConsole.RunAgentContextChat"]??0,0);
 console.log("Productivity UI: global navigation, shared issue composer, captured diff, and isolated handoff passed");
}finally{await cleanup()}
