import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

// Workspace: code-first, read-only inspection of linked repositories and the
// checkouts agents work in. The real app runs in jsdom; only the native
// bindings, the xterm renderer and the Monaco editor are test doubles.
const patch="diff --git a/src/import.ts b/src/import.ts\n@@ -1,1 +1,1 @@\n-old\n+fixed";
const run={issue_id:41,issue_key:"ANT-41",project_id:1,title:"Fix import reliability",phase:"IMPLEMENTING",active:true,attempt:2,metadata:{},metrics:{current:{},historical:{}},assignee:{id:7,name:"Emma"},reviewer:{id:8,name:"Rex"},repositories:[{name:"api",path:"/private/dev/api",assignee_dir:"/private/dev/api/.worktrees/ANT-41",checkout:{repository_id:5,base:"abc123",snapshot_commit:"def456",files:[{path:"src/import.ts",status:"M",added:1,deleted:1}]},patch}],runs:[],commands:[],updated_at:"2026-12-22T10:00:00Z"};
const issue={id:41,key:"ANT-41",project_id:1,title:run.title,description:"",status:"IN_PROGRESS",priority:"NO_PRIORITY",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};

const calls=[],terminalCalls=[];
let sequence=0,deferRead=false,finishRead,deferGit=false,finishGit;
const where=t=>[t.project_id,t.repository_id,t.issue_id,t.attempt].join(":");
const tree={
 "1:5:0:0":{"":[{name:"src",path:"src",directory:true,size:0},{name:"README.md",path:"README.md",directory:false,size:9},{name:"logo.png",path:"logo.png",directory:false,size:67}],src:[{name:"import.ts",path:"src/import.ts",directory:false,size:26}]},
 "1:5:41:2":{"":[{name:"AGENT.md",path:"AGENT.md",directory:false,size:12}]},
 "1:7:0:0":{"":[{name:"client.md",path:"client.md",directory:false,size:10}]},
 "2:6:0:0":{"":[{name:"operations.md",path:"operations.md",directory:false,size:10}]},
};
const content={"1:5:0:0|src/import.ts":"export const fixed = true;","1:5:0:0|README.md":"# api\nline two","1:5:41:2|AGENT.md":"agent notes","1:7:0:0|client.md":"client notes","2:6:0:0|operations.md":"operations notes"};
const chatRuns=[],chatStops=[],chatPermissions=[];
let finishChat;
const backend=defaultBackend({HarnessConsole:{
 ChatConversations:async k=>[{id:k.agent_id+100+(k.project_id-1)*1000,agent_id:k.agent_id,project_id:k.project_id,title:"Project "+k.project_id+" conversation",archived:false,messages:1}],
 ChatHistory:async k=>({conversation_id:k.conversation_id,repository_dir:k.project_id===1?"/private/dev/api":"/private/ops",messages:[{sender_type:"AGENT",sender:k.agent_id===7?"Emma":"Rex",content:"History for "+k.agent_id+" in project "+k.project_id,created_at:"2026-12-25T10:00:00Z"}]}),
 RunAgentContextChat:async(...args)=>{chatRuns.push(args);return new Promise(resolve=>{finishChat=()=>resolve({output:"Done",error:"",commands:[]})})},
 StopChat:async k=>{chatStops.push(k);finishChat()},
 RespondPermission:async(k,id,option)=>{chatPermissions.push([k,id,option])},
},IssueRuntime:{
 ListProjects:async()=>[{id:1,name:"Antra",key:"ANT",metadata:{},repositories:[{id:5,name:"api",local_path:"/private/dev/api"},{id:7,name:"client",local_path:"/private/dev/client"}]},{id:2,name:"Operations",key:"OPS",metadata:{},repositories:[{id:6,name:"ops-api",local_path:"/private/ops"}]}],
 ListWorkingIssues:async()=>[issue],
 ListIssueExecutions:async()=>[run],GetIssueExecution:async()=>run,IssueConversation:async()=>({messages:[],attempts:[],has_more:false}),
 ListWorkspaceFiles:async()=>assert.fail("checkout-aware builds use ListCheckoutFiles"),
 ListCheckoutFiles:async(target,path)=>{calls.push(["list",where(target),path]);const entries=tree[where(target)]?.[path];if(!entries)throw new Error("Path unavailable");return {path,entries,truncated:false}},
 ReadCheckoutFile:async(target,path)=>{calls.push(["read",where(target),path]);if(deferRead&&where(target)==="1:5:0:0")return new Promise(resolve=>{finishRead=()=>resolve({path,content:"stale preview",size:13})});if(path==="logo.png")return {path,content:"",size:67,image_mime:"image/png",image_base64:"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+9f1kAAAAASUVORK5CYII="};const text=content[where(target)+"|"+path];if(text===undefined)throw new Error("Path unavailable");return {path,content:text,size:text.length}},
 ReadCheckoutFileAtHead:async(target,path)=>{calls.push(["head",where(target),path]);return {path,content:"export const fixed = false;",size:27,exists:true}},
 IndexCheckoutFiles:async(target)=>{calls.push(["index",where(target)]);return {paths:Object.keys(content).filter(k=>k.startsWith(where(target)+"|")).map(k=>k.split("|")[1]),truncated:false}},
 CheckoutGitStatus:async(target)=>{calls.push(["git",where(target)]);const root=where(target)==="1:5:0:0";if(root&&deferGit)return new Promise(resolve=>{finishGit=()=>resolve({branch:"stale-root",detached:false,head:"old",upstream:"",ahead:0,behind:0,files:[],hidden:0,truncated:false,inspected_at:"2026-12-23T09:00:00Z"})});return {branch:root?"main":target.repository_id===7?"client-main":target.repository_id===6?"ops-main":"antra/ANT-41",detached:false,head:"def4567890",upstream:"",ahead:root?1:0,behind:0,files:root?[{path:"src/import.ts",original:"",status:"MODIFIED",staged:false,unstaged:true}]:[],hidden:root?1:0,truncated:false,inspected_at:"2026-12-23T09:00:00Z"}},
 StartWorkspaceTerminal:async(project,repo,issueId,attempt,cols,rows)=>{const id="pty-"+(++sequence);terminalCalls.push(["start",id,project,repo,issueId,attempt]);return id},
 ReadWorkspaceTerminal:async()=>({data:"",truncated:false,ended:false,exit_code:-1}),
 WriteWorkspaceTerminal:async(id,input)=>{terminalCalls.push(["write",id,input])},
 ResizeWorkspaceTerminal:async()=>{},
 StopWorkspaceTerminal:async(id)=>{terminalCalls.push(["stop",id])},
}});

try{
 const app=await boot(backend);
 let copied="";
 Object.defineProperty(app.w.navigator,"clipboard",{configurable:true,value:{writeText:async v=>{copied=v}}});
 const view=()=>app.doc.querySelector("#daily-root .workspace-view");
 const q=(sel,root=view())=>root?.querySelector(sel);
 const click=async el=>{assert.ok(el,"element exists");el.dispatchEvent(new app.w.MouseEvent("click",{bubbles:true}));await settle(30)};
 const dbl=async el=>{assert.ok(el);el.dispatchEvent(new app.w.MouseEvent("dblclick",{bubbles:true}));await settle(30)};
 const change=async(el,value)=>{assert.ok(el);const ctor=el instanceof app.w.HTMLSelectElement?app.w.HTMLSelectElement:el instanceof app.w.HTMLTextAreaElement?app.w.HTMLTextAreaElement:app.w.HTMLInputElement;Object.getOwnPropertyDescriptor(ctor.prototype,"value").set.call(el,value);el.dispatchEvent(new app.w.Event(ctor===app.w.HTMLSelectElement?"change":"input",{bubbles:true}));await settle(30)};
 const key=async(k,opts={},target=app.w)=>{const e=new app.w.KeyboardEvent("keydown",{key:k,metaKey:true,bubbles:true,cancelable:true,...opts});target.dispatchEvent(e);await settle(40);return e.defaultPrevented};
 const side=name=>[...view().querySelectorAll('.ws-side-tabs [role="tab"]')].find(b=>b.textContent.startsWith(name));
 const item=label=>q(`[role="treeitem"][aria-label="${label}"]`);
 const tabs=()=>[...view().querySelectorAll('.ws-tabbar [role="tab"]')].map(t=>t.textContent);
 const editor=()=>q(".ws-monaco:not(.ws-diff)");
 const terminal=()=>q('[aria-label="Integrated terminal"]');
 const starts=()=>terminalCalls.filter(c=>c[0]==="start");
 const stops=()=>terminalCalls.filter(c=>c[0]==="stop");

 await app.click('.app-rail [data-page="Workspace"]');
 assert.ok(view(),"Workspace mounts");
 // Files is the default view; the tree is read lazily and nothing is opened.
 assert.equal(side("Files").getAttribute("aria-selected"),"true");
 const follows=(after,before)=>Boolean(before.compareDocumentPosition(after)&app.w.Node.DOCUMENT_POSITION_FOLLOWING);
 assert.ok(follows(q('[aria-label="Checkouts"]'),q('.ws-explorer')),"checkout navigator is below the file explorer");
 assert.ok(follows(q('.ws-body'),q('[aria-label="Workspace controls"]')),"scope controls stay above the editor and sidebar");
 assert.ok(follows(q(".ws-sidebar-content"),q(".ws-side-tabs")),"Files / Changes / Activity tabs stay above the scrollable explorer");
 assert.ok(item("src"));assert.ok(item("README.md"));
 assert.deepEqual(calls.filter(c=>c[0]==="list"),[["list","1:5:0:0",""]],"only the root folder is listed");
 assert.ok(!calls.some(c=>c[0]==="read"),"no file is opened automatically");
 assert.match(q(".ws-empty").textContent,/No file open/);
 assert.equal(q('[aria-label="Select current checkout"]').getAttribute("aria-current"),"true");
 assert.ok(q('[aria-label="Select worktree ANT-41"]'),"recorded agent worktree is directly accessible");
 assert.match(q('[aria-label="Checkouts"]').textContent,/Current checkout.*Issue worktrees.*ANT-41.*Running/s);
 const groups=()=>q('[aria-label="Checkouts"]').querySelectorAll(".ws-checkout-disclosure");
 assert.equal(groups().length,1,"only worktrees have a disclosure");
 await click(groups()[0]);assert.equal(q('[aria-label="Select worktree ANT-41"]'),null);
 assert.ok(q('[aria-label="Select current checkout"]'),"current checkout stays selectable while worktrees are collapsed");
 await click(groups()[0]);assert.ok(q('[aria-label="Select worktree ANT-41"]'));
 assert.deepEqual([...q('[aria-label="Linked repositories"]').querySelectorAll(".ws-repo-toggle")].map(b=>b.textContent),["api","client"],"only repositories linked to the selected global project are visible");
 assert.equal(q('[aria-label="Select project"]'),null);
 assert.equal(q('[aria-label="Select repository"]'),null);
 assert.equal(q('[aria-label="Copy checkout path"]'),null);
 assert.equal(q('[aria-label="Push from current checkout terminal"]'),null);
 await click(q('[aria-label="Toggle agent chat"]'));
 assert.ok(q('[aria-label="Workspace chat"]'));
 assert.equal(q('[aria-label="Toggle details panel"]'),null);
 assert.equal(q('.ws-chat select[aria-label*="model"]'),null);
 assert.match(q(".ws-chat-host").textContent,/History for 7/);
 assert.match(q(".ws-chat-host .chat-header-title").textContent,/Project 1 conversation/);
 assert.doesNotMatch(q(".ws-chat-host").textContent,/Project chat ·/);
 const chatAgent=q('.chat-composer [aria-label="Chat agent"]');
 await change(chatAgent,"8");
 assert.match(q(".ws-chat-host").textContent,/History for 8/);
 assert.doesNotMatch(q(".ws-chat-host").textContent,/History for 7/);
 assert.equal(chatRuns.length,0,"opening or switching the chat never starts inference");
 const chatPrompt=q("#workspace-chat-prompt");
 await change(chatPrompt,"Review the code");
 await click(q("[data-ws-send]"));await settle(40);
 assert.equal(chatRuns.length,1);
 assert.deepEqual(chatRuns[0].slice(3,6),[8,1,108],"uses the existing agent, project and conversation");
 assert.equal(chatRuns[0][8],"Review the code");
 const chatKey={agent_id:8,project_id:1,conversation_id:108};
 await app.emit("native-chat",{name:"CODEX",key:chatKey,kind:"text",body:"Reading the code"});
 assert.match(q(".ws-chat-host").textContent,/Reading the code/);
 await app.emit("native-chat",{name:"CODEX",key:chatKey,kind:"permission",body:JSON.stringify({id:"p1",title:"Read file",options:[{id:"allow",name:"Allow once",kind:"allow_once"}]})});
 assert.ok(q('[data-permission-option="allow"]'),"native permission card is shared");
 await click(q('[data-permission-option="allow"]'));
 assert.equal(chatPermissions.length,1);
 assert.deepEqual(chatPermissions[0],[{...chatKey,harness:""},"p1","allow"]);
 await click(q("[data-ws-stop]"));await settle(40);
 assert.deepEqual(chatStops,[{...chatKey,harness:""}]);

 await click(q('[aria-label="Close chat panel"]'));
 assert.equal(q('[aria-label="Workspace chat"]'),null);
 // Git status is read-only and decorates the tree; the status bar shows it.
 assert.ok(calls.some(c=>c[0]==="git"&&c[1]==="1:5:0:0"));
 assert.equal(q('.ws-git-mark',item("src")).textContent,"•","folders with changes are marked");
 const branch=app.doc.querySelector(".app-statusbar [data-status-branch]");
 assert.ok(branch);assert.match(branch.textContent,/api · main · 1 changed/);
 assert.match(branch.getAttribute("title"),/read-only/);

 // Lazy expand, open a file in a tab with a read-only editor.
 await click(item("src"));
 assert.equal(item("src").getAttribute("aria-expanded"),"true");
 assert.equal(q(".ws-git-mark",item("import.ts")).textContent,"M");
 await click(item("import.ts"));await settle(40);
 assert.deepEqual(calls.filter(c=>c[0]==="read").at(-1),["read","1:5:0:0","src/import.ts"]);
 assert.deepEqual(tabs(),["import.ts"]);
 assert.match(editor().textContent,/export const fixed = true;/);
 assert.equal(editor().dataset.readOnly,"true","the editor never writes to a checkout");
 assert.equal(editor().dataset.language,"typescript");
 assert.ok(item("import.ts").classList.contains("active"),"open file is highlighted in the tree");
 assert.match(q(".ws-breadcrumbs").textContent,/api.*src.*import\.ts/s);
 assert.match(q(".ws-editor-foot").textContent,/TypeScript.*Read-only/s);
 assert.equal(q(".ws-tab").dataset.preview,"true");
 await click(item("README.md"));assert.deepEqual(tabs(),["README.md"],"single-click replaces the preview");
 await click(item("logo.png"));assert.deepEqual(tabs(),["logo.png"]);
 assert.match(q(".ws-image-preview img").getAttribute("src"),/^data:image\/png;base64,/);
 assert.equal(editor(),null,"binary image never enters the text editor");
 await click(item("import.ts"));await dbl(item("import.ts"));await settle(40);
 assert.equal(q(".ws-tab").dataset.preview,"false","double-click pins the file");
 await click(item("logo.png"));assert.deepEqual(tabs(),["import.ts","logo.png"]);
 await click(q('[aria-label="Close logo.png"]'));
 assert.deepEqual(tabs(),["import.ts"]);


 // Cmd+P quick open opens a second tab; each tab keeps its own view state.
 editor().__editor.__scroll(180,12);
 assert.ok(await key("p"));
 const search=()=>app.doc.querySelector('[role="dialog"][aria-label="Search workspace files"]');
 assert.ok(search());assert.deepEqual(calls.at(-1),["index","1:5:0:0"]);
 const query=search().querySelector('[aria-label="Search file by name or path"]');
 await change(query,"readme");
 query.dispatchEvent(new app.w.KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}));await settle(40);
 assert.equal(search(),null);
 assert.deepEqual(tabs(),["import.ts","README.md"]);
 assert.match(editor().textContent,/# api/);
 await click([...view().querySelectorAll('.ws-tabbar [role="tab"]')].find(t=>t.textContent==="import.ts"));
 assert.equal(editor().dataset.scrollTop,"180","switching back restores scroll and cursor");
 // Cmd+F / Cmd+G drive the editor's own find and go-to-line.
 assert.ok(await key("f"));assert.equal(editor().dataset.lastAction,"actions.find");
 assert.ok(await key("g"));assert.equal(editor().dataset.lastAction,"editor.action.gotoLine");
 assert.equal(q('[aria-label="Toggle word wrap"]'),null);
 assert.equal(q('[aria-label="Copy code"]'),null);
 // Leaving the page and coming back keeps tabs, the active tab and its view.
 await app.click('.app-rail [data-page="Overview"]');assert.equal(view(),null);
 await app.click('.app-rail [data-page="Workspace"]');await settle(40);
 assert.deepEqual(tabs(),["import.ts","README.md"]);
 assert.equal(editor().dataset.scrollTop,"180");
 assert.equal(item("src").getAttribute("aria-expanded"),"true","expanded folders survive navigation");
 // Cmd+W closes the active tab.
 assert.ok(await key("w"));assert.deepEqual(tabs(),["README.md"]);

 // Git changes open a HEAD ↔ working tree diff, side by side or inline.
 await click(q('[aria-label="Review diff: api"]'));
 assert.equal(side("Changes").getAttribute("aria-selected"),"true");
 assert.match(q(".ws-branch").textContent,/main/);
 assert.match(q('[aria-label="Changed files"]').textContent,/import\.ts/);
 assert.match(q(".ws-changes").textContent,/1 excluded path .* also changed/,"excluded paths are counted, not named");
 await click(q('[aria-label="Show changes in src/import.ts"]'));await settle(40);
 assert.deepEqual(calls.filter(c=>c[0]==="head").at(-1),["head","1:5:0:0","src/import.ts"]);
 const diff=q(".ws-diff");assert.ok(diff);
 assert.match(q(".mock-diff-original",diff).textContent,/false/);
 assert.match(q(".mock-diff-modified",diff).textContent,/true/);
 assert.equal(diff.dataset.sideBySide,"true");
 await click(q('[aria-label="Inline diff"]'));assert.equal(q(".ws-diff").dataset.sideBySide,"false");
 await click(q('[aria-label="Open file"]'));assert.match(editor().textContent,/export const fixed/);
 assert.equal(side("Files").getAttribute("aria-selected"),"true","opening the file returns to Explorer");

 // Activity is secondary: selecting an execution inspects it here; the issue
 // opens only through an explicit action.
 await click(side("Activity"));
 assert.match(q('[aria-label="Repository activity"]').textContent,/ANT-41/);
 await click(q('[aria-label^="Inspect ANT-41"]'));
 assert.ok(view(),"inspecting does not navigate away");
 assert.match(q(".wk-changes").textContent,/src\/import\.ts/);
 assert.match(q(".wk-changes").textContent,/\+fixed/);
 assert.ok([...view().querySelectorAll("button")].some(b=>/Open issue/.test(b.textContent)));
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0);

 // Browsing the agent worktree uses its own scope: separate tree, tabs, Git.
 await click(q('[aria-label="Browse checkout of ANT-41"]'));await settle(40);
 assert.equal(q('[aria-label="Select worktree ANT-41"]').getAttribute("aria-current"),"true");
 assert.equal(q('[aria-label="Open delivery for ANT-41"]'),null,"delivery remains in the issue");
 assert.ok(calls.some(c=>c[0]==="list"&&c[1]==="1:5:41:2"));
 assert.ok(item("AGENT.md"));assert.equal(item("src"),null);
 assert.deepEqual(tabs(),[],"root tabs stay with the root checkout");
 assert.match(app.doc.querySelector(".app-statusbar [data-status-branch]").textContent,/api · .*ANT-41.* · antra\/ANT-41/);
 await click(item("AGENT.md"));await settle(40);
 assert.deepEqual(calls.filter(c=>c[0]==="read").at(-1),["read","1:5:41:2","AGENT.md"]);
 await click(q('[aria-label="Review worktree ANT-41"]'));
 assert.equal(side("Changes").getAttribute("aria-selected"),"true");
 assert.match(q(".wk-changes").textContent,/src\/import\.ts/,"committed/captured review evidence opens in the worktree editor, not Issue Detail");
 assert.ok(tabs().includes("AGENT.md"),"review keeps that worktree's open editors");
 await click(side("Files"));
 await click(q('[aria-label="Select current checkout"]'));
 assert.ok(item("src"));assert.ok(tabs().includes("import.ts"),"returning to the root restores its tabs");

 // A late file answer never renders in another repository.
 await click(item("README.md"));
 deferRead=true;
 await click(q('[aria-label="Reload file"]'));
 assert.ok(finishRead);
 await click(side("Files"));
 if(!item("client.md"))await click([...view().querySelectorAll(".ws-repo-toggle")].find(b=>b.textContent==="client"));
 await click(item("client.md"));
 finishRead();await settle(30);deferRead=false;
 assert.ok(item("client.md"));
 assert.doesNotMatch(view().textContent,/stale preview/);
 await click(side("Files"));
 if(!item("README.md"))await click([...view().querySelectorAll(".ws-repo-toggle")].find(b=>b.textContent==="api"));
 await click(item("README.md"));

 // A late status response must not overwrite the selected checkout's branch.
 await click(side("Changes"));deferGit=true;
 await click(q('[aria-label="Refresh Git status"]'));assert.ok(finishGit);
 await click(side("Files"));
 if(!item("client.md"))await click([...view().querySelectorAll(".ws-repo-toggle")].find(b=>b.textContent==="client"));
 await click(item("client.md"));
 assert.match(app.doc.querySelector(".app-statusbar [data-status-branch]").textContent,/client-main/);
 finishGit();deferGit=false;await settle(30);
 assert.match(app.doc.querySelector(".app-statusbar [data-status-branch]").textContent,/client-main/);
 await click(side("Files"));
 if(!item("README.md"))await click([...view().querySelectorAll(".ws-repo-toggle")].find(b=>b.textContent==="api"));
 await click(item("README.md"));
 await click(side("Files"));

 // Terminal: Cmd+J toggles a docked shell; hiding keeps the session.
 assert.equal(terminal(),null);
 assert.ok(await key("j"));await new Promise(r=>setTimeout(r,250));await settle(20);
 assert.ok(terminal());assert.equal(terminal().hidden,false);
 assert.deepEqual(starts()[0].slice(2),[1,5,0,0],"root shell starts in the linked repository");
 const input=()=>q('[aria-label="Mock terminal input"]',terminal());
 await change(input(),"pwd\n");assert.deepEqual(terminalCalls.find(c=>c[0]==="write"),["write",starts()[0][1],"pwd\n"]);
 for(const k of ["p","j","k","w"]){const e=new app.w.KeyboardEvent("keydown",{key:k,ctrlKey:true,bubbles:true,cancelable:true});input().dispatchEvent(e);await settle(20);assert.equal(e.defaultPrevented,false,"Ctrl+"+k+" belongs to the shell")}
 assert.equal(search(),null);assert.equal(terminal().hidden,false);
 await key("j");assert.equal(terminal().hidden,true);
 await key("j");assert.equal(terminal().hidden,false);
 assert.equal(starts().length,1);assert.equal(stops().length,0);
 // Leaving the Workspace keeps the shell running.
 await app.click('.app-rail [data-page="Overview"]');
 await app.click('.app-rail [data-page="Workspace"]');await settle(40);
 assert.ok(terminal());assert.equal(starts().length,1);assert.equal(stops().length,0);
 // A second session from Activity opens in the agent's checkout.
 await click(side("Activity"));
 await click(q('[aria-label="Open terminal for ANT-41"]'));await new Promise(r=>setTimeout(r,250));await settle(20);
 assert.deepEqual(starts().at(-1).slice(2),[1,5,41,2]);
 assert.equal(terminal().querySelectorAll('[role="tab"]').length,2);
 // Another project's view never shows these shells, and never stops them.
 await app.click('[data-switch-project="2"]');
 await click(side("Files"));
 assert.ok(item("operations.md"));assert.equal(terminal(),null);assert.equal(stops().length,0);
 assert.doesNotMatch(view().textContent,/\/private\/dev\/api|export const fixed|ANT-41/);
 assert.deepEqual([...q('[aria-label="Linked repositories"]').querySelectorAll(".ws-repo-toggle")].map(b=>b.textContent),["ops-api"]);
 await click(q('[aria-label="Toggle agent chat"]'));
 assert.match(q(".ws-chat-host").textContent,/History for 7 in project 2/);
 assert.doesNotMatch(q(".ws-chat-host").textContent,/in project 1/);
 await change(q("#workspace-chat-prompt"),"Operations private draft");
 await app.click('[data-switch-project="all"]');
 assert.match(view().textContent,/Select a project/);
 assert.equal(q('[aria-label="Linked repositories"]'),null);
 assert.equal(q('[aria-label="Workspace chat"]'),null);

 await app.click('[data-switch-project="1"]');
 assert.equal(terminal().querySelectorAll('[role="tab"]').length,2);
 assert.equal(q('[aria-label="Workspace chat"]'),null,"project 2 panel state is isolated");
 await click(q('[aria-label="Toggle agent chat"]'));
 assert.equal(q("#workspace-chat-prompt").value.includes("Operations private draft"),false);
 assert.doesNotMatch(q(".ws-chat-host").textContent,/in project 2/);
 await click(q('[aria-label="Close chat panel"]'));
 // Close stops exactly the closed session.
 const agentShell=starts().at(-1)[1];
 await click(q('[aria-label="Close terminal ANT-41"]',terminal()));
 assert.deepEqual(stops(),[["stop",agentShell]]);
 assert.equal(terminal().querySelectorAll('[role="tab"]').length,1);
 await click(q('[aria-label="Clear terminal"]',terminal()));
 await click(q('[aria-label="Close terminal"]',terminal()));
 assert.equal(terminal(),null);assert.deepEqual(stops().map(s=>s[1]),[agentShell,starts()[0][1]]);
 // Workspace does not expose a push or delivery shortcut.
 assert.equal(q('[aria-label="Push from current checkout terminal"]'),null);
 // A replaced attempt is no longer a valid target: never silently switch to root.
 await click(q('[aria-label="Select worktree ANT-41"]'));
 run.attempt=3;
 await app.emit("issue-execution",41);await settle(40);
 assert.match(view().textContent,/Checkout no longer available/);
 assert.equal(q('[aria-label="Push from current checkout terminal"]'),null);
 assert.equal(q('[aria-label="Search workspace files"]'),null);
 await click(q('[aria-label="Select current checkout"]'));
 assert.ok(item("src"));
 assert.equal(backend.calls["HarnessConsole.RunAgentContextChat"]??0,1,"only the explicit chat send starts a turn");
 if(!tabs().length)await click(item("README.md"));
 await click(q('[aria-label="Close all editor tabs"]'));assert.deepEqual(tabs(),[]);
 assert.match(q(".ws-empty").textContent,/No file open/);
 // Unmounting stops the Git refresh timer.
 await app.click('.app-rail [data-page="Overview"]');
 console.log("Workspace: files default, lazy tree, tabs, quick open, editor actions, Git diff, activity, checkout and project isolation, terminal persistence passed");
}finally{await cleanup()}
