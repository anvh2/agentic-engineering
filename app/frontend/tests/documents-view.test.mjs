import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const dom=new JSDOM("<!doctype html><div id=root></div>",{pretendToBeVisual:true,url:"https://antra.test"});
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement,HTMLInputElement:w.HTMLInputElement,HTMLTextAreaElement:w.HTMLTextAreaElement,HTMLSelectElement:w.HTMLSelectElement,CustomEvent:w.CustomEvent});

// A fake ProjectDocuments binding over one plan with two revisions.
const calls=[];
const revision=(number,over={})=>({uid:"r"+number,number,base:number-1,title:"Ship documents",content:"# Ship documents\n\n## Goal\n\nRevision "+number+" body",author:"lead",actor:"RUNTIME",note:number===2?"Narrowed scope":"",approved_by:"",created_at:"2026-12-25T10:0"+number+":00Z",...over});
let plan,exists=true;
const reset=()=>{plan={id:9,uid:"u9",key:"AEP-PLAN-1",project_id:7,type:"PLAN",title:"Ship documents",revision:2,approved_revision:0,orchestration:"IDLE",conversation_id:41,author:"lead",version:2,created_at:"2026-12-25T10:01:00Z",updated_at:"2026-12-25T10:02:00Z",project_key:"AEP",
 revisions:[revision(1),revision(2)],
 issues:[{id:5,key:"AEP-5",title:"Store revisions",status:"DONE",revision:2,depends_on:[]},{id:6,key:"AEP-6",title:"Render cards",status:"IN_PROGRESS",revision:2,depends_on:["AEP-5"]},{id:7,key:"AEP-7",title:"Ship",status:"TODO",revision:2,depends_on:["AEP-6"]}],
 conversations:[{id:52,agent_id:4,project_id:7,title:"",agent_name:"Rin",agent_harness:"CODEX",revision:2,created_at:"2026-12-25T11:00:00Z"},{id:41,agent_id:3,project_id:7,title:"# Plan the documents feature",agent_name:"Alex",agent_harness:"CLAUDE",revision:1,created_at:"2026-12-25T10:01:00Z"},{id:41,agent_id:3,project_id:7,title:"# Plan the documents feature",agent_name:"Alex",agent_harness:"CLAUDE",revision:2,created_at:"2026-12-25T10:02:00Z"}],sync:"LOCAL"};};
reset();
const view=n=>({...plan,shown:plan.revisions.find(r=>r.number===(n||plan.revision))});
let conflict=false;
// The plan's home, as PlanFollowUp answers it, and why a move is refused.
const linked=(id,title,agent_name)=>({id,agent_id:id===41?3:4,project_id:7,title,agent_name,agent_harness:"CLAUDE",revision:1,created_at:"2026-12-25T10:00:00Z"});
let home=linked(41,"# Plan the documents feature","Alex"),refusal="";
w.go={cmd:{ProjectDocuments:{
 DueFollowUps:async()=>[],
 PlanFollowUp:async id=>({document_id:id,plan:plan.key,state:"OFF",home:home??{id:0},notes:[],today:0,cap:12}),
 PlanHomeOptions:async()=>({leads:[{id:3,name:"Alex",harness:"CLAUDE"}],conversations:[linked(41,"# Plan the documents feature","Alex"),linked(52,"","Rin")]}),
 SetPlanHome:async(...args)=>{calls.push(["home",...args]);if(refusal)throw refusal;return view();},
 ListDocuments:async(project,type,text)=>{calls.push(["list",project,type,text]);if(!exists)return [];return text&&!"ship documents".includes(text.toLowerCase())?[]:[{...plan,snippet:text?"…Ship documents…":""}];},
 GetDocument:async(id,n)=>{calls.push(["get",id,n]);return view(n);},
 UpdateDocument:async(id,base,title,content,note)=>{calls.push(["update",id,base,title,content,note]);if(conflict)throw "conflict";plan.revisions.push(revision(3,{base,content,note}));plan.revision=3;return view(3);},
 ApproveDocument:async(id,n)=>{calls.push(["approve",id,n]);plan.revisions=plan.revisions.map(r=>r.number===n?{...r,approved_at:"2026-12-25T11:00:00Z",approved_by:"Owner"}:r);plan.approved_revision=n;plan.orchestration="RUNNING";return view(n);},
 OrchestratePlan:async(id,state)=>{calls.push(["orchestrate",id,state]);plan.orchestration=state;return view();},
 CreateDocument:async(project,type,title,content)=>{calls.push(["create",project,type,title,content]);return {...view(),id:9};},
 DocumentTemplates:async()=>[{type:"PLAN",name:"Plan",content:"# Plan title\n\n## Goal\n",custom:false},{type:"GENERAL",name:"meeting-notes",content:"# Notes\n",custom:true}],
}}};

const bundle=async entry=>{
 const {outputFiles:[out]}=await build({entryPoints:[new URL("../src/"+entry,import.meta.url).pathname],bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",loader:{".css":"empty"}});
 return import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));
};
const {renderDocuments,installDocumentActions,documentsView,showDocument,reloadDocuments,withoutTitle,progressOf}=await bundle("pages/documents.ts");

const root=w.document.getElementById("root");
const ctx={state:{projects:[{id:"7",name:"Antra"},{id:"8",name:"Other"}],agentProfiles:{}},nav:{page:"Documents",tab:"",detail:"",projectFilter:"7"}};
const render=()=>{root.innerHTML=renderDocuments(ctx);};
installDocumentActions(root,ctx,render);
const settle=async()=>{for(let i=0;i<6;i++)await new Promise(r=>setTimeout(r,0));};
const click=async el=>{assert.ok(el,"control exists");el.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));await settle();};
const type=async(el,value)=>{el.value=value;el.dispatchEvent(new w.Event("input",{bubbles:true}));await settle();};
const open=async()=>{render();await settle();};
const $=selector=>root.querySelector(selector);
const tab=async name=>click($('[data-doc-tab="'+name+'"]'));
const lists=()=>calls.filter(c=>c[0]==="list").length;

test("the reader shows the document under one title, with Document, Activity and History views and properties closed",async()=>{
 await open();
 assert.deepEqual(calls.find(c=>c[0]==="list"),["list",7,"",""]);
 assert.match($("[data-doc-select]").textContent,/Ship documents.*AEP-PLAN-1 · Plan/s);
 assert.equal($('[data-doc-select="9"]').getAttribute("aria-current"),"true");
 assert.equal($(".docs-title").textContent,"Ship documents");
 assert.equal($(".docs-prose h1"),null,"the leading # title is not repeated in the body");
 assert.equal($(".docs-prose h2")?.textContent,"Goal","headings keep their hierarchy");
 assert.match($(".docs-meta").textContent,/AEP-PLAN-1.*Plan.*Awaiting approval/);
 assert.match($(".docs-byline").textContent,/Revision 2 of 2 · lead \(agent\).* in Plan the documents feature/);
 assert.deepEqual([...root.querySelectorAll("[data-doc-tab]")].map(b=>b.dataset.docTab),["document","activity","history"]);
 assert.equal($(".docs-properties"),null,"properties start closed");
 await click($("[data-doc-properties]"));
 assert.match($(".docs-properties").textContent,/Local · not synced/);
 await click($(".docs-properties [data-doc-properties]"));
 assert.equal($(".docs-properties"),null);
});

test("Activity names conversations by title and agent, origin first, and derives progress from the issues",async()=>{
 await tab("activity");
 const conversations=[...root.querySelectorAll(".docs-conversation")];
 assert.equal(conversations.length,2,"a conversation that showed two revisions is listed once");
 assert.equal(conversations[0].querySelector(".docs-conversation-text strong").textContent,"Plan the documents feature","the title drops its Markdown mark");
 assert.match(conversations[0].textContent,/Alex.*revisions 1, 2.*Home/s,"a plan's conversation is its home");
 assert.equal($('[data-doc-tab="activity"] small').textContent,"5","three issues and two conversations");
 assert.match(conversations[1].textContent,/Conversation with Rin/,"an untitled conversation is named by its agent");
 assert.ok(conversations[0].querySelector(".chat-avatar"),"each conversation shows its agent's avatar");
 assert.doesNotMatch($(".docs-activity").textContent,/Conversation 41|#41/,"no raw conversation ids");
 assert.equal($(".docs-progress").getAttribute("aria-valuenow"),"1");
 assert.match($(".docs-activity").textContent,/1 of 3 done/);
 const issues=[...root.querySelectorAll(".docs-issue")].map(i=>i.textContent);
 assert.match(issues[1],/In progress.*AEP-6 Render cards.*after AEP-5/s);
 assert.match(issues[2],/To do.*AEP-7 Ship.*waits for AEP-6/s);
 const targets=[];
 w.addEventListener("ae:documents-navigate",e=>targets.push(e.detail),{once:true});
 await click(conversations[0]);
 assert.deepEqual(targets[0],{kind:"chat",agent:"3",project:"7",conversation:"41"});
 const issueTargets=[];
 w.addEventListener("ae:productivity-navigate",e=>issueTargets.push(e.detail),{once:true});
 await click(root.querySelector('[data-doc-issue="6"]'));
 assert.deepEqual(issueTargets[0],{kind:"issue",id:"6",project:"7"});
 assert.deepEqual(progressOf([{status:"DONE"},{status:"IN_REVIEW"},{status:"TODO"},{status:"BACKLOG"}]),{total:4,done:1,active:1,waiting:2,percent:25});
 assert.deepEqual(progressOf([]),{total:0,done:0,active:0,waiting:0,percent:0});
});

test("History lists revisions; an earlier one opens read-only with the way back to the latest",async()=>{
 await tab("history");
 const rows=[...root.querySelectorAll(".docs-revision")];
 assert.equal(rows.length,2);
 assert.match(rows[0].textContent,/Revision 2.*Latest.*Narrowed scope/s);
 await click($('.docs-revision[data-doc-revision="1"]'));
 assert.deepEqual(calls.at(-1),["get",9,1]);
 assert.equal($('[data-doc-tab="document"]').getAttribute("aria-selected"),"true");
 assert.match($(".docs-banner").textContent,/Revision 1\. Revision 2 is the latest/);
 assert.match($(".docs-meta").textContent,/Superseded/);
 assert.equal($("[data-doc-approve]"),null);
 assert.equal($("[data-doc-edit]"),null);
 await click($(".docs-banner [data-doc-revision]"));
 assert.ok($("[data-doc-approve]"));
});

test("editing saves a new revision on the shown base with its note, and Preview renders the draft",async()=>{
 await click($("[data-doc-edit]"));
 assert.match($(".docs-editor .docs-meta").textContent,/based on revision 2/);
 await type($('[data-doc-draft="content"]'),"# Ship documents\n\n## Goal\n\nRevision 3 body");
 await click($('[data-doc-preview="1"]'));
 assert.equal($(".docs-preview h2")?.textContent,"Goal");
 assert.equal($(".docs-preview h1"),null);
 await click($('[data-doc-preview="0"]'));
 assert.equal($('[data-doc-draft="content"]').value,"# Ship documents\n\n## Goal\n\nRevision 3 body","the draft survives the preview");
 await type($('[data-doc-draft="note"]'),"Added cards");
 await click($("[data-doc-save]"));
 assert.deepEqual(calls.find(c=>c[0]==="update"),["update",9,2,"Ship documents","# Ship documents\n\n## Goal\n\nRevision 3 body","Added cards"]);
 assert.match($(".docs-notice").textContent,/Saved revision 3/);
});

test("a save against a stale base explains the conflict and keeps the draft",async()=>{
 conflict=true;
 await click($("[data-doc-edit]"));
 await type($('[data-doc-draft="content"]'),"stale edit");
 await click($("[data-doc-save]"));
 assert.match($(".docs-notice").textContent,/newer revision was stored/);
 assert.equal($('[data-doc-draft="content"]').value,"stale edit");
 conflict=false;
 await click($("[data-doc-cancel]"));
});

test("approving a plan offers to ask the Lead to start in the originating chat",async()=>{
 await click($('[data-doc-approve="3"]'));
 assert.deepEqual(calls.find(c=>c[0]==="approve"),["approve",9,3]);
 assert.match($(".docs-notice").textContent,/Approved revision 3 of AEP-PLAN-1/);
 const targets=[];
 w.addEventListener("ae:documents-navigate",e=>targets.push(e.detail),{once:true});
 await click($("[data-doc-kickoff]"));
 assert.equal(targets[0].kind,"chat");
 assert.equal(targets[0].agent,"3");
 assert.equal(targets[0].conversation,"41");
 assert.match(targets[0].send,/approved revision 3 of AEP-PLAN-1/);
});

test("a running plan can be paused and stopped, and resumed afterwards",async()=>{
 reloadDocuments();await open();
 await click($('[data-doc-orchestrate="STOPPED"]'));
 assert.deepEqual(calls.filter(c=>c[0]==="orchestrate").at(-1),["orchestrate",9,"STOPPED"]);
 assert.match($(".docs-notice").textContent,/nothing restarts until you resume/);
 reloadDocuments();await open();
 assert.ok($('[data-doc-orchestrate="RUNNING"]'),"a stopped plan offers Resume");
});

test("search and type filter go to the store; an empty result says so and Clear filters brings the list back",async()=>{
 await type($("[data-doc-search]"),"nothing-matches");
 await new Promise(r=>setTimeout(r,300));await settle();
 assert.deepEqual(calls.filter(c=>c[0]==="list").at(-1),["list",7,"","nothing-matches"]);
 assert.match($(".docs-nav").textContent,/No documents match “nothing-matches”/);
 const select=$("[data-doc-type]");
 select.value="DECISION";select.dispatchEvent(new w.Event("change",{bubbles:true}));await settle();
 assert.deepEqual(calls.filter(c=>c[0]==="list").at(-1),["list",7,"DECISION","nothing-matches"]);
 await click($(".docs-nav [data-doc-clear]"));
 assert.equal(documentsView.query,"");
 assert.equal(documentsView.type,"ALL");
 assert.equal(root.querySelectorAll("[data-doc-select]").length,1);
});

test("a project without documents shows an empty state; New document is an explicit action",async()=>{
 exists=false;documentsView.selected=0;documentsView.doc=undefined;reloadDocuments();
 await open();
 assert.match($(".docs-empty").textContent,/No documents in Antra/);
 assert.match($(".docs-nav").textContent,/No documents yet/);
 assert.equal($("[data-doc-draft]"),null,"no form until New document is chosen");
 await click($(".docs-empty [data-doc-new]"));
 assert.ok($('[data-doc-draft="title"]'));
 await click($("[data-doc-cancel]"));
 assert.equal($("[data-doc-draft]"),null);
});

test("a document opened while the list was read before it existed brings the list up to date, once",async()=>{
 // The list was read while the project had no documents; the Lead then
 // created one, and the view opens it by id.
 assert.equal(root.querySelectorAll("[data-doc-select]").length,0);
 exists=true;
 const before=lists();
 documentsView.selected=9;documentsView.docKey="";documentsView.recheck="";
 await open();await settle();
 assert.equal($(".docs-title").textContent,"Ship documents");
 assert.equal(root.querySelectorAll("[data-doc-select]").length,1,"the navigator shows the open document");
 assert.equal(lists(),before+1,"the list is read again once");
 render();await settle();
 assert.equal(lists(),before+1,"and not on every render");
});

test("any document change marks the list stale, so the next render reads it again",async()=>{
 const before=lists();
 reloadDocuments();await open();
 assert.equal(lists(),before+1);
 showDocument({id:9});await open();
 assert.equal(lists(),before+2,"opening from a plan card reads the list too");
});

test("switching project shows only that project's documents",async()=>{
 exists=false;ctx.nav.projectFilter="8";
 await open();
 assert.deepEqual(calls.filter(c=>c[0]==="list").at(-1),["list",8,"",""]);
 assert.equal($(".docs-title"),null,"the other project's document is not shown");
 assert.match($(".docs-empty").textContent,/No documents in Other/);
 exists=true;ctx.nav.projectFilter="7";
});

test("the navigator collapses and resizes within limits",async()=>{
 await open();
 await click($(".docs-nav [data-doc-nav-toggle]"));
 assert.equal($(".docs-nav"),null);
 assert.ok($(".docs-workspace.nav-collapsed"));
 await click($(".docs-nav-reopen"));
 assert.ok($(".docs-nav"));
 const handle=$("[data-doc-resize]"),width=documentsView.navWidth;
 handle.dispatchEvent(new w.KeyboardEvent("keydown",{key:"ArrowRight",bubbles:true}));
 assert.equal(documentsView.navWidth,width+16);
 assert.equal($(".docs-workspace").style.getPropertyValue("--docs-nav-width"),(width+16)+"px");
 for(let i=0;i<40;i++)handle.dispatchEvent(new w.KeyboardEvent("keydown",{key:"ArrowLeft",bubbles:true}));
 assert.equal(documentsView.navWidth,200,"the navigator keeps a usable width");
 for(let i=0;i<40;i++)handle.dispatchEvent(new w.KeyboardEvent("keydown",{key:"ArrowRight",bubbles:true}));
 assert.equal(documentsView.navWidth,420,"and leaves the reader its room");
 documentsView.navWidth=272;
});

test("a new document starts from the type's template with its title",async()=>{
 await open();
 await click($(".docs-nav [data-doc-new]"));
 await settle();render();
 const template=$("[data-doc-template]");
 assert.deepEqual([...template.options].map(o=>o.value),["","Plan","meeting-notes"],"custom templates are offered too");
 await type($('[data-doc-draft="title"]'),"Release plan");
 template.value="Plan";template.dispatchEvent(new w.Event("change",{bubbles:true}));await settle();
 assert.equal($('[data-doc-draft="content"]').value,"# Release plan\n\n## Goal\n");
 await click($("[data-doc-create]"));
 assert.deepEqual(calls.find(c=>c[0]==="create"),["create",7,"PLAN","Release plan","# Release plan\n\n## Goal\n"]);
});

test("a plan card's Edit opens the latest revision in the editor",async()=>{
 showDocument({id:9,revision:1,edit:true});
 await settle();
 assert.equal(documentsView.mode,"edit");
 assert.equal(documentsView.draft.base,plan.revision);
 documentsView.mode="view";
});

test("the reader leaves out only a first heading that repeats the title",()=>{
 assert.equal(withoutTitle("# Ship documents\n\nBody","Ship documents"),"Body");
 assert.equal(withoutTitle("  # ship DOCUMENTS #\nBody","Ship documents"),"Body");
 assert.equal(withoutTitle("# Other\n\nBody","Ship documents"),"# Other\n\nBody");
 assert.equal(withoutTitle("Intro\n# Ship documents","Ship documents"),"Intro\n# Ship documents");
});


test("navigator groups in type order, counts unknown types as General and persists collapse",async()=>{
 await open();
 const original=documentsView.list;
 documentsView.list=["GENERAL","REPORT","RETROSPECTIVE","GUIDELINE","SPECIFICATION","DECISION","DESIGN","PLAN","FUTURE"].map((type,i)=>({...original[0],id:100+i,type}));
 render();
 assert.deepEqual([...root.querySelectorAll("[data-doc-group]")].map(b=>b.textContent),["Plans1","Designs1","Decisions1","Specifications1","Guidelines1","Retrospectives1","Reports1","General2"]);
 await click($('[data-doc-group="GENERAL"]'));
 assert.equal($('[data-doc-group="GENERAL"]').getAttribute("aria-expanded"),"false");
 assert.equal(root.querySelectorAll('[data-doc-group="GENERAL"] + button').length,0);
 assert.ok(JSON.parse(w.localStorage.getItem("antra.documents.navigator")).collapsed.includes("GENERAL"));
 const restored=await bundle("pages/documents.ts");
 assert.ok(restored.documentsView.collapsedGroups.has("GENERAL"),"collapse survives module reload");
 render();
 assert.equal($('[data-doc-group="GENERAL"]').getAttribute("aria-expanded"),"false");
 documentsView.query="match";
 documentsView.listKey=JSON.stringify(["7","ALL","match"]);
 render();
 assert.ok([...root.querySelectorAll("[data-doc-group]")].every(b=>b.getAttribute("aria-expanded")==="true"));
 assert.equal(root.querySelectorAll("[data-doc-select]").length,9);
 documentsView.query="";documentsView.list=original;reloadDocuments();await open();
 documentsView.collapsedGroups.add("PLAN");render();
 showDocument({id:9});await open();
 assert.equal($('[data-doc-group="PLAN"]').getAttribute("aria-expanded"),"true");
});

test("Copy writes exact older revision through Wails and reports refusal",async()=>{
 reset();showDocument({id:9,revision:1});await open();
 const content="# Ship documents\r\n\r\n  exact **Markdown**  \n";
 documentsView.doc.shown.content=content;
 let copied;
 w.runtime={ClipboardSetText:async text=>{copied=text;return true;}};
 await click($("[data-doc-copy]"));
 assert.equal(copied,content);
 assert.match($(".docs-notice").textContent,/Copied revision 1/);
 w.runtime.ClipboardSetText=async()=>false;
 await click($("[data-doc-copy]"));
 assert.doesNotMatch($(".docs-notice").textContent,/Copied revision/);
 assert.match($(".docs-notice").textContent,/Clipboard refused/);
 delete w.runtime;
 Object.defineProperty(w.navigator,"clipboard",{configurable:true,value:{writeText:async text=>{copied=text;}}});
 copied=undefined;
 await click($("[data-doc-copy]"));
 assert.equal(copied,content);
 assert.match($(".docs-notice").textContent,/Copied revision 1/);
 documentsView.docLoading=true;render();
 assert.equal($("[data-doc-copy]").disabled,true);
 documentsView.docLoading=false;
 showDocument({id:9,edit:true});await open();
 assert.equal($("[data-doc-copy]"),null);
 documentsView.mode="view";
});

const moves=()=>calls.filter(c=>c[0]==="home").map(c=>c.slice(1));

test("a plan's header opens its home, and its Activity tab moves it and chooses a conversation",async()=>{
 reset();showDocument({id:9,tab:"activity"});await open();await open();
 const targets=[];const seen=e=>targets.push(e.detail);
 w.addEventListener("ae:documents-navigate",seen);
 await click($("[data-doc-home]"));
 w.removeEventListener("ae:documents-navigate",seen);
 assert.deepEqual(targets,[{kind:"chat",agent:"3",project:"7",conversation:"41"}]);
 assert.match($(".docs-activity").textContent,/go to “Plan the documents feature” with Alex/);

 await click($("[data-doc-move]"));await open();
 assert.deepEqual(moves().at(-1),[9,2,0,0],"a new conversation with the Lead it has, against the version shown");

 await click($("[data-doc-choose]"));
 assert.equal($('[data-doc-move-to="41"]'),null,"its own home is not offered");
 await click($('[data-doc-move-to="52"]'));await open();
 assert.deepEqual(moves().at(-1),[9,2,52,0]);

 refusal="invalid argument: this conversation is the home of AEP-PLAN-4";
 await click($("[data-doc-move]"));await open();
 assert.match($(".docs-notice").textContent,/Could not move the plan\. invalid argument: this conversation is the home of AEP-PLAN-4/);
});

test("a plan without a home offers to start one with the only Lead",async()=>{
 // A refused move reads the home again; by now it is gone.
 home=undefined;
 await click($("[data-doc-move]"));await open();
 refusal="";
 assert.match($(".docs-activity").textContent,/no conversation, so it gets no notes and no follow-ups/);
 await click($("[data-doc-home]"));
 assert.match($(".docs-notice").textContent,/no conversation yet/);
 await click($("[data-doc-start]"));
 assert.deepEqual(moves().at(-1),[9,2,0,3]);
});
