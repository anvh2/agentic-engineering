import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const dom=new JSDOM("<!doctype html><div id=root></div>",{pretendToBeVisual:true});
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement,HTMLInputElement:w.HTMLInputElement,HTMLTextAreaElement:w.HTMLTextAreaElement,HTMLSelectElement:w.HTMLSelectElement,CustomEvent:w.CustomEvent});

// A fake ProjectDocuments binding over one plan with two revisions.
const calls=[];
const revision=(number,over={})=>({uid:"r"+number,number,base:number-1,title:"Ship documents",content:"# Ship documents\n\nRevision "+number+" body",author:"lead",actor:"RUNTIME",note:number===2?"Narrowed scope":"",approved_by:"",created_at:"2026-12-25T10:0"+number+":00Z",...over});
let plan;
const reset=()=>{plan={id:9,uid:"u9",key:"AEP-PLAN-1",project_id:7,type:"PLAN",title:"Ship documents",revision:2,approved_revision:0,orchestration:"IDLE",conversation_id:41,author:"lead",version:2,updated_at:"2026-12-25T10:02:00Z",project_key:"AEP",
 revisions:[revision(1),revision(2)],issues:[{id:5,key:"AEP-5",title:"Store revisions",status:"TODO",revision:2,depends_on:[]},{id:6,key:"AEP-6",title:"Render cards",status:"TODO",revision:2,depends_on:["AEP-5"]}],
 conversations:[{id:41,agent_id:3,project_id:7,revision:1,created_at:"2026-12-25T10:01:00Z"}],sync:"LOCAL"};};
reset();
const view=n=>({...plan,shown:plan.revisions.find(r=>r.number===(n||plan.revision))});
let conflict=false;
w.go={cmd:{ProjectDocuments:{
 ListDocuments:async(project,type,text)=>{calls.push(["list",project,type,text]);return text&&!"ship documents".includes(text.toLowerCase())?[]:[{...plan,snippet:text?"…Ship documents…":""}];},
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
const {renderDocuments,installDocumentActions,documentsView,showDocument}=await bundle("pages/documents.ts");

const root=w.document.getElementById("root");
const ctx={state:{projects:[{id:"7",name:"Antra"},{id:"8",name:"Other"}]},nav:{page:"Engineering DNA",tab:"Documents",detail:"",projectFilter:"7"}};
const render=()=>{root.innerHTML=renderDocuments(ctx);};
installDocumentActions(root,ctx,render);
const settle=async()=>{for(let i=0;i<5;i++)await new Promise(r=>setTimeout(r,0));};
const click=async el=>{assert.ok(el,"control exists");el.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));await settle();};
const type=async(el,value)=>{el.value=value;el.dispatchEvent(new w.Event("input",{bubbles:true}));await settle();};
const open=async()=>{render();await settle();};

test("the view lists the project's documents and opens the first with its history, issues and sync status",async()=>{
 await open();
 assert.deepEqual(calls.find(c=>c[0]==="list"),["list",7,"",""]);
 const row=root.querySelector("[data-doc-select]");
 assert.match(row.textContent,/AEP-PLAN-1 · Plan · Revision 2/);
 const detail=root.querySelector(".docs-detail");
 assert.match(detail.querySelector(".docs-detail-head").textContent,/Awaiting your approval/);
 assert.match(detail.querySelector(".docs-rendered").textContent,/Revision 2 body/);
 assert.equal(detail.querySelectorAll(".docs-history li").length,2);
 assert.match(detail.querySelector(".docs-history").textContent,/Narrowed scope/);
 assert.match(detail.textContent,/AEP-6 Render cards/);
 assert.match(detail.textContent,/after AEP-5/);
 assert.match(detail.textContent,/Local · not synced/);
 assert.ok(detail.querySelector('[data-doc-chat="41"]'),"the originating chat can be opened");
});

test("an earlier revision is shown read-only and cannot be approved",async()=>{
 await click(root.querySelector('[data-doc-revision="1"]'));
 assert.deepEqual(calls.at(-1),["get",9,1]);
 const head=root.querySelector(".docs-detail-head");
 assert.match(head.textContent,/Superseded by revision 2/);
 assert.equal(root.querySelector("[data-doc-approve]"),null);
 assert.equal(root.querySelector("[data-doc-edit]"),null);
 await click(root.querySelector('[data-doc-revision="0"]'));
});

test("editing saves a new revision on the shown base, with its note",async()=>{
 await click(root.querySelector("[data-doc-edit]"));
 assert.match(root.querySelector(".docs-editor h2").textContent,/New revision/);
 await type(root.querySelector('[data-doc-draft="content"]'),"# Ship documents\n\nRevision 3 body");
 await type(root.querySelector('[data-doc-draft="note"]'),"Added cards");
 await click(root.querySelector("[data-doc-save]"));
 assert.deepEqual(calls.find(c=>c[0]==="update"),["update",9,2,"Ship documents","# Ship documents\n\nRevision 3 body","Added cards"]);
 assert.match(root.querySelector(".docs-notice").textContent,/Saved revision 3/);
});

test("a save against a stale base explains the conflict and keeps the draft",async()=>{
 conflict=true;
 await click(root.querySelector("[data-doc-edit]"));
 await type(root.querySelector('[data-doc-draft="content"]'),"stale edit");
 await click(root.querySelector("[data-doc-save]"));
 assert.match(root.querySelector(".docs-notice").textContent,/newer revision was stored/);
 assert.equal(root.querySelector('[data-doc-draft="content"]').value,"stale edit");
 conflict=false;
 await click(root.querySelector("[data-doc-cancel]"));
});

test("approving a plan offers to ask the Lead to start in the originating chat",async()=>{
 await click(root.querySelector('[data-doc-approve="3"]'));
 assert.deepEqual(calls.find(c=>c[0]==="approve"),["approve",9,3]);
 assert.match(root.querySelector(".docs-notice").textContent,/Approved revision 3 of AEP-PLAN-1/);
 const targets=[];
 w.addEventListener("ae:documents-navigate",e=>targets.push(e.detail),{once:true});
 await click(root.querySelector("[data-doc-kickoff]"));
 assert.equal(targets[0].kind,"chat");
 assert.equal(targets[0].agent,"3");
 assert.equal(targets[0].conversation,"41");
 assert.match(targets[0].send,/approved revision 3 of AEP-PLAN-1/);
});

test("a running plan can be paused and stopped, and resumed afterwards",async()=>{
 await open();
 assert.match(root.querySelector(".docs-facts").textContent,/Running/);
 await click(root.querySelector('[data-doc-orchestrate="STOPPED"]'));
 assert.deepEqual(calls.filter(c=>c[0]==="orchestrate").at(-1),["orchestrate",9,"STOPPED"]);
 assert.match(root.querySelector(".docs-notice").textContent,/nothing restarts until you resume/);
 documentsView.docKey="";await open();
 assert.ok(root.querySelector('[data-doc-orchestrate="RUNNING"]'),"a stopped plan offers Resume");
});

test("search and type filter go to the store; an empty result says so",async()=>{
 await type(root.querySelector("[data-doc-search]"),"nothing-matches");
 await new Promise(r=>setTimeout(r,300));await settle();
 assert.deepEqual(calls.filter(c=>c[0]==="list").at(-1),["list",7,"","nothing-matches"]);
 assert.match(root.querySelector(".docs-list").textContent,/No documents match/);
 const select=root.querySelector("[data-doc-type]");
 select.value="DECISION";select.dispatchEvent(new w.Event("change",{bubbles:true}));await settle();
 assert.deepEqual(calls.filter(c=>c[0]==="list").at(-1),["list",7,"DECISION","nothing-matches"]);
 documentsView.query="";documentsView.type="ALL";
});

test("a new document starts from the type's template with its title",async()=>{
 await open();
 await click(root.querySelector("[data-doc-new]"));
 await settle();render();
 const template=root.querySelector("[data-doc-template]");
 assert.deepEqual([...template.options].map(o=>o.value),["","Plan","meeting-notes"],"custom templates are offered too");
 await type(root.querySelector('[data-doc-draft="title"]'),"Release plan");
 template.value="Plan";template.dispatchEvent(new w.Event("change",{bubbles:true}));await settle();
 assert.equal(root.querySelector('[data-doc-draft="content"]').value,"# Release plan\n\n## Goal\n");
 await click(root.querySelector("[data-doc-create]"));
 assert.deepEqual(calls.find(c=>c[0]==="create"),["create",7,"PLAN","Release plan","# Release plan\n\n## Goal\n"]);
});

test("a plan card's Edit opens the latest revision in the editor",async()=>{
 showDocument({id:9,revision:1,edit:true});
 await settle();
 assert.equal(documentsView.mode,"edit");
 assert.equal(documentsView.draft.base,plan.revision);
 documentsView.mode="view";
});
