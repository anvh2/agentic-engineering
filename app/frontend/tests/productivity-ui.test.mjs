import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

const first={id:41,key:"ANT-41",project_id:1,title:"Fix import reliability",description:"Reproduce the failure",status:"IN_PROGRESS",priority:"NO_PRIORITY",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};
const other={...first,id:42,key:"OPS-42",project_id:2,title:"Review database change",status:"IN_REVIEW"};
const patch="diff --git a/src/import.ts b/src/import.ts\n@@ -1,1 +1,1 @@\n-old\n+fixed";
const run={issue_id:41,issue_key:"ANT-41",project_id:1,title:first.title,phase:"IMPLEMENTING",active:true,attempt:2,metadata:{},metrics:{current:{},historical:{}},assignee:{id:7,name:"Emma"},reviewer:{id:8,name:"Rex"},repositories:[{name:"api",path:"/private/dev/api",assignee_dir:"/private/dev/api/.worktrees/ANT-41",checkout:{repository_id:5,base:"abc123",snapshot_commit:"def456",files:[{path:"src/import.ts",status:"M",added:1,deleted:1}]},patch}],runs:[],commands:[],updated_at:"2026-12-22T10:00:00Z"};
let saved,confirmAnswer=false,copied="";
const fileCalls=[],terminalCalls=[];
let terminalSequence=0;
let deferPreview=false,finishPreview;
const backend=defaultBackend({IssueRuntime:{
 ListProjects:async()=>[{id:1,name:"Antra",key:"ANT",metadata:{profile:{application:"Desktop",architecture:"Modular monolith",instructions:"Internal instructions"}},repositories:[{id:5,name:"api",local_path:"/private/dev/api"},{id:7,name:"client",local_path:"/private/dev/client"}]},{id:2,name:"Operations",key:"OPS",metadata:{},repositories:[{id:6,name:"ops-api",local_path:"/private/ops"}]}],
 ListWorkspaceFiles:async(project,repo,path)=>{fileCalls.push(["list",project,repo,path]);assert.ok((project===1&&(repo===5||repo===7))||(project===2&&repo===6));return {path,entries:repo===5?(path==="src"?[{name:"import.ts",path:"src/import.ts",directory:false,size:18}]:[{name:"src",path:"src",directory:true,size:0}]):[{name:repo===7?"client.md":"operations.md",path:repo===7?"client.md":"operations.md",directory:false,size:10}],truncated:false}},
 ReadWorkspaceFile:async(project,repo,path)=>{fileCalls.push(["read",project,repo,path]);assert.deepEqual([project,repo,path],[1,5,"src/import.ts"]);if(deferPreview)return new Promise(resolve=>{finishPreview=()=>resolve({path,content:"stale preview",size:13})});return {path,content:"export const fixed = true;",size:26}},
 IndexWorkspaceFiles:async(project,repo)=>{fileCalls.push(["index",project,repo]);return {paths:repo===5?["README.md","src/import.ts","src/other.ts"]:["client.md"],truncated:false}},
 StartWorkspaceTerminal:async(project,repo,issue,attempt,cols,rows)=>{const id="pty-"+(++terminalSequence);terminalCalls.push(["start",id,project,repo,issue,attempt,cols,rows]);return id},
 ReadWorkspaceTerminal:async()=>({data:"",truncated:false,ended:false,exit_code:-1}),
 WriteWorkspaceTerminal:async(id,input)=>{terminalCalls.push(["write",id,input])},
 ResizeWorkspaceTerminal:async(id,cols,rows)=>{terminalCalls.push(["resize",id,cols,rows])},
 StopWorkspaceTerminal:async(id)=>{terminalCalls.push(["stop",id])},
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
 assert.match(topSearch.querySelector(".native-command-label").textContent,/Search anything/);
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
 assert.equal(app.doc.querySelector(".project-switcher-name").textContent,"Operations","sidebar project selector reflects project context");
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
 // Compact activity-first workspace has no persistent file/sidebar panes.
 await palette("Workspace");assert.equal(view().querySelector("h1").textContent,"Workspace");assert.ok(app.doc.querySelector('.app-rail [data-page="Workspace"]'));await change(view().querySelector('[aria-label="Select project"]'),"1");
 assert.ok(view().querySelector(".ws-activity-table"));assert.equal(view().querySelector(".ws-repositories"),null);assert.equal(view().querySelector(".ws-source"),null);
 assert.equal(fileCalls.length,0,"activity does not access the filesystem");
 assert.match(view().textContent,/Active attempt/);assert.match(view().textContent,/def456/);
 const tab=async name=>click([...view().querySelectorAll(".ws-tabs button")].find(b=>b.textContent.includes(name)));
 const filterActivity=async name=>click([...view().querySelectorAll(".ws-filters button")].find(b=>b.textContent.startsWith(name)));
 await filterActivity("Worktrees");assert.match(view().textContent,/ANT-41/);
 await click(view().querySelector('[aria-label="Copy checkout path"]'));assert.equal(copied,"/private/dev/api/.worktrees/ANT-41");
 await filterActivity("Changes");await click(view().querySelector(".ws-change-link"));
 assert.match(view().querySelector(".wk-changes").textContent,/src\/import.ts/);
 assert.match(view().querySelector(".wk-changes").textContent,/\+fixed/);
 await click(view().querySelector('[aria-label="Back to issue"]'));
 await change(view().querySelector('[aria-label="Search activity"]'),"not found");assert.match(view().textContent,/No matching activity/);
 await change(view().querySelector('[aria-label="Search activity"]'),"Emma");assert.match(view().textContent,/ANT-41/);
 await tab("Files");assert.equal(view().querySelector(".ws-source"),null);
 assert.ok(!fileCalls.some(c=>c[0]==="read"),"no file is opened automatically");
 await click(view().querySelector('[aria-label="src"]'));await change(view().querySelector('[aria-label="Filter files"]'),"import");await click(view().querySelector('[aria-label="import.ts"]'));
 assert.match(view().querySelector(".ws-code").textContent,/export const fixed/);
 assert.ok(view().querySelector(".ws-file-list"),"explorer stays available beside the preview");
 assert.equal(view().querySelector(".ws-line-number").textContent,"1");
 assert.deepEqual(fileCalls.at(-1),["read",1,5,"src/import.ts"]);
 await change(view().querySelector('[aria-label="Find in displayed lines"]'),"fixed");assert.equal(view().querySelector(".ws-code mark").textContent,"fixed");
 await click(view().querySelector('[aria-label="Copy relative path"]'));assert.equal(copied,"src/import.ts");
 await click(view().querySelector('[aria-label="Copy contents"]'));assert.equal(copied,"export const fixed = true;");
 await click(view().querySelector(".ws-preview-toolbar button"));assert.equal(view().querySelector('[aria-label="Filter files"]').value,"import");
 assert.ok(view().querySelector('[aria-label="import.ts"]'),"folder selection survives closing preview");
 await change(view().querySelector('[aria-label="Select project"]'),"2");
 assert.match(view().textContent,/operations.md/);assert.doesNotMatch(view().textContent,/def456|\/private\/dev\/api|export const fixed/);
 assert.deepEqual(fileCalls.at(-1),["list",2,6,""]);
 // A delayed native preview must never render in another linked repository.
 await change(view().querySelector('[aria-label="Select project"]'),"1");
 deferPreview=true;await click(view().querySelector('[aria-label="src"]'));await click(view().querySelector('[aria-label="import.ts"]'));assert.ok(finishPreview);
 await change(view().querySelector('[aria-label="Select repository"]'),"7");finishPreview();await settle(20);
 assert.match(view().textContent,/client.md/);
 assert.doesNotMatch(view().textContent,/stale preview|export const fixed/);
 assert.deepEqual(fileCalls.at(-1),["list",1,7,""]);

 // Workspace-local shortcuts: file quick open never starts a shell or model.
 deferPreview=false;
 await change(view().querySelector('[aria-label="Select repository"]'),"5");
 const workspaceShortcut=async key=>{const event=new app.w.KeyboardEvent("keydown",{key,metaKey:true,bubbles:true,cancelable:true});app.w.dispatchEvent(event);await settle(40);return event.defaultPrevented};
 assert.equal(terminalCalls.length,0);
 assert.ok(await workspaceShortcut("p"));
 const fileSearch=()=>app.doc.querySelector('[aria-label="Search workspace files"][role="dialog"]');
 assert.ok(fileSearch());assert.deepEqual(fileCalls.at(-1),["index",1,5]);
 const query=fileSearch().querySelector('[aria-label="Search file by name or path"]');
 assert.equal(app.doc.activeElement,query);
 await change(query,"import");assert.equal(fileSearch().querySelectorAll('[role="option"]').length,1);
 query.dispatchEvent(new app.w.KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}));await settle(40);
 assert.equal(fileSearch(),null);assert.match(view().querySelector(".ws-code").textContent,/export const fixed/);
 assert.deepEqual(fileCalls.at(-1),["read",1,5,"src/import.ts"]);
 // Real panel lifecycle and keyboard forwarding, with only the xterm renderer mocked.
 assert.ok(await workspaceShortcut("j"));await new Promise(r=>setTimeout(r,400));const terminalPanel=()=>view().querySelector('[aria-label="Integrated terminal"]');
 assert.ok(terminalPanel());assert.ok(!terminalPanel().hidden);
 const rootStart=terminalCalls.find(c=>c[0]==="start");assert.deepEqual(rootStart.slice(2,6),[1,5,0,0]);
 await change(terminalPanel().querySelector('[aria-label="Mock terminal input"]'),"pwd\n");assert.deepEqual(terminalCalls.find(c=>c[0]==="write"),["write",rootStart[1],"pwd\n"]);
 // Ctrl+P and Ctrl+J typed in the shell belong to the shell: no file search, no hide.
 for(const key of ["p","j","k"]){const input=terminalPanel().querySelector('[aria-label="Mock terminal input"]');const event=new app.w.KeyboardEvent("keydown",{key,ctrlKey:true,bubbles:true,cancelable:true});input.dispatchEvent(event);await settle(20);assert.equal(event.defaultPrevented,false,"Ctrl+"+key+" was taken from the terminal");}
 assert.equal(fileSearch(),null);assert.ok(!terminalPanel().hidden);
 await workspaceShortcut("j");assert.ok(terminalPanel().hidden);assert.equal(terminalCalls.filter(c=>c[0]==="stop").length,0);
 await workspaceShortcut("j");assert.ok(!terminalPanel().hidden);assert.equal(terminalCalls.filter(c=>c[0]==="start").length,1);
 await click(terminalPanel().querySelector('[aria-label="Close terminal"]'));assert.equal(terminalPanel(),null);assert.deepEqual(terminalCalls.at(-1),["stop",rootStart[1]]);
 await tab("Activity");await click(view().querySelector('[aria-label="Open terminal for ANT-41"]'));await new Promise(r=>setTimeout(r,350));await settle(40);
 const checkoutStart=terminalCalls.filter(c=>c[0]==="start").at(-1);assert.deepEqual(checkoutStart.slice(2,6),[1,5,41,2]);
 await change(view().querySelector('[aria-label="Select repository"]'),"7");assert.equal(terminalPanel(),null);assert.deepEqual(terminalCalls.at(-1),["stop",checkoutStart[1]]);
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
 console.log("Productivity UI: global navigation, shared issue composer, scoped workspace browsing, captured diff, and isolated handoff passed");
}finally{await cleanup()}

