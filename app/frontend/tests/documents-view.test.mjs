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
const reset=()=>{plan={id:9,uid:"u9",key:"AEP-PLAN-1",project_id:7,type:"PLAN",title:"Ship documents",revision:2,approved_revision:0,conversation_id:41,author:"lead",version:2,created_at:"2026-12-25T10:01:00Z",updated_at:"2026-12-25T10:02:00Z",project_key:"AEP",
 revisions:[revision(1),revision(2)],
 conversations:[{id:52,agent_id:4,project_id:7,title:"",agent_name:"Rin",agent_harness:"CODEX",revision:2,created_at:"2026-12-25T11:00:00Z"},{id:41,agent_id:3,project_id:7,title:"# Plan the documents feature",agent_name:"Alex",agent_harness:"CLAUDE",revision:1,created_at:"2026-12-25T10:01:00Z"},{id:41,agent_id:3,project_id:7,title:"# Plan the documents feature",agent_name:"Alex",agent_harness:"CLAUDE",revision:2,created_at:"2026-12-25T10:02:00Z"}],sync:"LOCAL"};};
reset();
const view=n=>({...plan,shown:plan.revisions.find(r=>r.number===(n||plan.revision))});
let conflict=false;
const objectives=[{id:4,project_id:7,key:"AEP-OBJ-1",title:"Ship documents",stage:"IN_PROGRESS"},{id:5,project_id:7,key:"AEP-OBJ-2",title:"Old work",stage:"ACCEPTED"}];
w.go={cmd:{ProjectObjectives:{
 ListObjectives:async project=>project===7?objectives:[],
 GetObjective:async id=>({...objectives.find(o=>o.id===id),conversation:{id:41,agent_id:3,project_id:7,title:"Plan"}}),
 SetDocumentObjective:async(...args)=>{calls.push(["attach",...args]);},
},ProjectDocuments:{
 ListDocuments:async(project,type,text)=>{calls.push(["list",project,type,text]);if(!exists)return [];return text&&!"ship documents".includes(text.toLowerCase())?[]:[{...plan,snippet:text?"…Ship documents…":""}];},
 GetDocument:async(id,n)=>{calls.push(["get",id,n]);return view(n);},
 UpdateDocument:async(id,base,title,content,note)=>{calls.push(["update",id,base,title,content,note]);if(conflict)throw "conflict";plan.revisions.push(revision(3,{base,content,note}));plan.revision=3;return view(3);},
 ApproveDocument:async(id,n)=>{calls.push(["approve",id,n]);plan.revisions=plan.revisions.map(r=>r.number===n?{...r,approved_at:"2026-12-25T11:00:00Z",approved_by:"Owner"}:r);plan.approved_revision=n;return view(n);},
 CreateDocument:async(...args)=>{calls.push(["create",...args]);return {...view(),id:9};},
 DocumentTemplates:async()=>[{type:"PLAN",name:"Plan",content:"# Plan title\n\n## Goal\n",custom:false},{type:"GENERAL",name:"meeting-notes",content:"# Notes\n",custom:true}],
}}};

// Each load is a module of its own, as after a restart.
let loads=0;
const bundle=async(entry,more="")=>{
 const {outputFiles:[out]}=await build({stdin:{contents:'export * from "./src/'+entry+'";'+more,resolveDir:new URL("..",import.meta.url).pathname,loader:"ts"},bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",loader:{".css":"empty"}});
 return import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64")+"#"+loads++);
};
const {renderDocuments,installDocumentActions,documentsView,showDocument,reloadDocuments,withoutTitle,reloadObjectives}=await bundle("pages/documents.ts",'export {reloadObjectives} from "./src/services/objectives.ts";');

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
 assert.match($("[data-doc-select]").textContent,/Ship documents.*Plan · AEP-PLAN-1/s);
 assert.equal($('[data-doc-select="9"]').getAttribute("aria-current"),"true");
 assert.equal($(".docs-title").textContent,"Ship documents");
 assert.equal($(".docs-prose h1"),null,"the leading # title is not repeated in the body");
 assert.equal($(".docs-prose h2")?.textContent,"Goal","headings keep their hierarchy");
 assert.match($(".docs-meta").textContent,/AEP-PLAN-1.*Plan.*Awaiting approval/);
 assert.match($(".docs-byline").textContent,/Revision 2 of 2 · lead \(agent\).* from Plan the documents feature/);
 assert.deepEqual([...root.querySelectorAll("[data-doc-tab]")].map(b=>b.dataset.docTab),["document","activity","history"]);
 assert.equal($(".docs-properties"),null,"properties start closed");
 await click($("[data-doc-properties]"));
 assert.match($(".docs-properties").textContent,/Local · not synced/);
 await click($(".docs-properties [data-doc-properties]"));
 assert.equal($(".docs-properties"),null);
});

test("Activity names conversations by title and agent, origin first",async()=>{
 await tab("activity");
 const conversations=[...root.querySelectorAll(".docs-conversation")];
 assert.equal(conversations.length,2,"a conversation that showed two revisions is listed once");
 assert.equal(conversations[0].querySelector(".docs-conversation-text strong").textContent,"Plan the documents feature","the title drops its Markdown mark");
 assert.match(conversations[0].textContent,/Alex.*revisions 1, 2.*Origin/s);
 assert.equal($('[data-doc-tab="activity"] small').textContent,"2");
 assert.match(conversations[1].textContent,/Conversation with Rin/,"an untitled conversation is named by its agent");
 assert.ok(conversations[0].querySelector(".chat-avatar"),"each conversation shows its agent's avatar");
 assert.doesNotMatch($(".docs-activity").textContent,/Conversation 41|#41/,"no raw conversation ids");
 const targets=[];
 w.addEventListener("ae:documents-navigate",e=>targets.push(e.detail),{once:true});
 await click(conversations[0]);
 assert.deepEqual(targets[0],{kind:"chat",agent:"3",project:"7",conversation:"41"});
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

test("a standalone document is approved here; one of an objective is approved with it",async()=>{
 await click($('[data-doc-approve="3"]'));
 assert.deepEqual(calls.find(c=>c[0]==="approve"),["approve",9,3]);
 assert.match($(".docs-notice").textContent,/Approved revision 3 of AEP-PLAN-1/);
 plan.approved_revision=0;plan.revisions.at(-1).approved_at=undefined;plan.objective_id=4;plan.objective_key="AEP-OBJ-1";
 reloadDocuments();await open();
 assert.equal(root.querySelectorAll("[data-doc-approve]").length,0,"never approved on its own");
 const link=$("[data-open-objective]");
 assert.deepEqual([link.textContent,link.dataset.openObjective,link.dataset.objectiveProject],["Open objective","4","7"]);
 assert.equal($("[data-doc-group]").dataset.docGroup,"objective:4");
 // Its reader leads to the objective, naming what waits there, and to the Lead.
 await settle();render();
 const chat=$(".docs-actions [data-doc-chat]");
 assert.deepEqual([chat.textContent,chat.dataset.docChat,chat.dataset.docChatAgent,chat.dataset.docChatProject],["Chat with Lead","41","3","7"]);
 const stage=objectives[0].stage;
 Object.assign(objectives[0],{stage:"DRAFT",plan:"AEP-PLAN-1"});reloadObjectives();await settle();render();
 assert.equal($("[data-open-objective]").textContent,"Review and approve");
 Object.assign(objectives[0],{stage:"DELIVERY_REVIEW",ready:true});reloadObjectives();await settle();render();
 assert.equal($("[data-open-objective]").textContent,"Review and accept");
 Object.assign(objectives[0],{stage,ready:false});reloadObjectives();await settle();render();
});

test("the reader says what an approval replaces, and what replaced a document",async()=>{
 plan.approved_revision=0;plan.revisions.at(-1).approved_at=undefined;plan.supersedes="AEP-DECISION-1";
 reloadDocuments();await open();
 assert.match($(".docs-banner").textContent,/Your approval of this document replaces AEP-DECISION-1/);
 plan.supersedes=undefined;plan.superseded_by="AEP-DECISION-3";
 reloadDocuments();await open();
 assert.match($(".docs-banner").textContent,/AEP-DECISION-3 replaced this document/);
 assert.match($(".docs-meta").textContent,/Superseded/);
});

test("a plan stays with its objective; another document can move to one that is not accepted",async()=>{
 await click($("[data-doc-properties]"));
 assert.equal(root.querySelectorAll("[data-doc-objective]").length,0);
 assert.match($(".docs-properties").textContent,/ObjectiveAEP-OBJ-1/);
 plan.type="DESIGN";plan.objective_id=undefined;plan.objective_key="";
 reloadDocuments();await open();await open();
 const select=$("select[data-doc-objective]");
 assert.deepEqual([...select.options].map(o=>o.textContent),["None","AEP-OBJ-1 · Ship documents"]);
 select.value="4";select.dispatchEvent(new w.Event("change",{bubbles:true}));await settle();
 assert.deepEqual(calls.filter(c=>c[0]==="attach"),[["attach",9,4]]);
 plan.type="PLAN";
 await click($(".docs-properties [data-doc-properties]"));
 reloadDocuments();await open();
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
 assert.deepEqual(calls.find(c=>c[0]==="create"),["create",7,0,"PLAN","Release plan","# Release plan\n\n## Goal\n"]);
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


test("the navigator keeps the documents of an objective together, its plan first, and persists collapse",async()=>{
 await open();
 const original=documentsView.list,row=(id,type,objective)=>({...original[0],id,type,title:type,objective_id:objective,objective_key:objective?"AEP-OBJ-"+objective:""});
 documentsView.list=[row(100,"REPORT",4),row(101,"FUTURE",4),row(102,"DECISION",4),row(103,"PLAN",4),row(104,"DESIGN",4),row(105,"PLAN",5),row(106,"GUIDELINE"),row(107,"DESIGN",99)];
 render();
 const groups=()=>[...root.querySelectorAll("[data-doc-group]")];
 assert.deepEqual(groups().map(b=>b.textContent),["Ship documents5","AEP-OBJ-991","Project documents1","Old work1"],"open work, the project's own, then what is accepted; an unread objective by its key");
 const rows=key=>[...$('[data-doc-group="'+key+'"]').parentElement.querySelectorAll("[data-doc-select]")].map(b=>Number(b.dataset.docSelect));
 assert.deepEqual(rows("objective:4"),[103,104,102,101,100],"plan, design, decision, an unknown type as General, report");
 await click($('[data-doc-group="project"]'));
 assert.equal($('[data-doc-group="project"]').getAttribute("aria-expanded"),"false");
 assert.deepEqual(rows("project"),[]);
 const key="antra.documents.navigator",saved=JSON.parse(w.localStorage.getItem(key));
 assert.deepEqual(saved.collapsed,["project"]);
 w.localStorage.setItem(key,JSON.stringify({...saved,collapsed:["PLAN","project"]}));
 const restored=await bundle("pages/documents.ts");
 assert.deepEqual([...restored.documentsView.collapsedGroups],["project"],"collapse survives a reload; a group by type no longer exists");
 documentsView.query="match";
 documentsView.listKey=JSON.stringify(["7","ALL","match"]);
 render();
 assert.ok(groups().every(b=>b.getAttribute("aria-expanded")==="true"));
 assert.equal(root.querySelectorAll("[data-doc-select]").length,8);
 documentsView.query="";documentsView.list=original;reloadDocuments();await open();
 const own=$("[data-doc-group]").dataset.docGroup;
 documentsView.collapsedGroups.add(own);render();
 showDocument({id:9});await open();
 assert.equal($('[data-doc-group="'+own+'"]').getAttribute("aria-expanded"),"true","a document opened from elsewhere is shown in its group");
});

test("a link opens its document also when the project's documents were never listed",async()=>{
 const bindings=w.go.cmd.ProjectDocuments,list=bindings.ListDocuments;
 bindings.ListDocuments=async()=>[{...plan,id:77,title:"Newest"},{...plan}];
 const fresh=await bundle("pages/documents.ts");
 fresh.showDocument({id:9,project:"7"});
 fresh.renderDocuments(ctx);await settle();
 assert.equal(fresh.documentsView.selected,9);
 assert.match(fresh.renderDocuments(ctx),/data-shown="document:9:/);
 const unasked=await bundle("pages/documents.ts");
 unasked.renderDocuments(ctx);await settle();
 assert.equal(unasked.documentsView.selected,77,"without a link the newest is shown");
 bindings.ListDocuments=list;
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
