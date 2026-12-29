import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const dom=new JSDOM("<!doctype html><div id=root></div>",{pretendToBeVisual:true});
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement,HTMLInputElement:w.HTMLInputElement,HTMLTextAreaElement:w.HTMLTextAreaElement,HTMLSelectElement:w.HTMLSelectElement,CustomEvent:w.CustomEvent});
const calls=[];
w.go={cmd:{ProjectObjectives:{ListObjectives:async()=>[]},ProjectDocuments:{
 ApproveDocument:async(id,revision)=>{calls.push(["approve",id,revision]);return {id,key:"AEP-PLAN-1",type:"PLAN",conversations:[],revisions:[],issues:[]};},
 ConversationDocuments:async id=>{calls.push(["cards",id]);return [];},
}}};

const bundle=async entry=>{
 const {outputFiles:[out]}=await build({entryPoints:[new URL("../src/"+entry,import.meta.url).pathname],bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",loader:{".css":"empty"}});
 return import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));
};
const {renderPlanCard,interleave,cardStatus,expandedPlanCards}=await bundle("components/plan-card.ts");
const {installPlanCardActions}=await bundle("pages/documents.ts");

const root=w.document.getElementById("root");
const settle=()=>new Promise(r=>setTimeout(r,0));
const click=async el=>{el.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));await settle();};
const scope={conversation:"41"};
const shown=(over={})=>({id:9,uid:"u",key:"AEP-PLAN-1",project_id:7,type:"PLAN",title:"Ship documents",revision:2,approved_revision:0,orchestration:"IDLE",author:"lead",version:1,project_key:"AEP",at:"2026-12-25T10:00:05Z",
 shown:{uid:"r",number:2,base:1,title:"Ship documents",content:"# Ship documents\n\n## Goal\n\nStore plans.",author:"lead",actor:"RUNTIME",note:"",approved_by:"",created_at:"2026-12-25T10:00:05Z"},...over});

test("a pending plan card shows the stored revision, its status and Approve",()=>{
 root.innerHTML=renderPlanCard(shown(),scope);
 const card=root.querySelector(".plan-card");
 assert.match(card.querySelector(".plan-card-meta").textContent,/AEP-PLAN-1 · Revision 2/);
 assert.equal(card.querySelector(".plan-card-status").textContent,"Awaiting your approval");
 assert.equal(card.querySelectorAll(".plan-card-preview .md-heading")[1]?.textContent,"Goal","the preview renders the stored Markdown");
 const approve=card.querySelector("[data-document-approve]");
 assert.equal(approve.dataset.documentRevision,"2");
 assert.equal(approve.dataset.documentConversation,"41");
 assert.ok(card.querySelector("[data-open-document][data-document-edit]"),"the latest revision can be edited");
});

test("an approved card has no Approve; an older revision says which one is the latest",()=>{
 const approved=shown({approved_revision:2,shown:{...shown().shown,approved_at:"2026-12-25T11:00:00Z",approved_by:"Owner"}});
 assert.deepEqual(cardStatus(approved),{label:"Approved",state:"APPROVED"});
 root.innerHTML=renderPlanCard(approved,scope);
 assert.equal(root.querySelectorAll("[data-document-approve]").length,0);
 const old=shown({revision:3,shown:{...shown().shown,number:2}});
 assert.equal(cardStatus(old).label,"Revision 3 is the latest");
 root.innerHTML=renderPlanCard(old,scope);
 assert.equal(root.querySelectorAll("[data-document-approve]").length,0,"an older revision is never approved from the card");
 assert.equal(root.querySelector("[data-document-edit]"),null);
 assert.match(root.querySelector(".plan-card-meta").textContent,/Revision 2 of 3/);
});

test("a long plan starts compact and expands in place",async()=>{
 const long=shown({shown:{...shown().shown,content:Array.from({length:30},(_,i)=>"- step "+i).join("\n")}});
 expandedPlanCards.clear();
 root.innerHTML=renderPlanCard(long,scope);
 installPlanCardActions(root,()=>{});
 const preview=root.querySelector(".plan-card-preview");
 assert.ok(preview.classList.contains("compact"));
 await click(root.querySelector("[data-plan-expand]"));
 assert.ok(!preview.classList.contains("compact"));
 assert.equal(root.querySelector("[data-plan-expand]").getAttribute("aria-expanded"),"true");
});

test("cards follow the reply of the turn that wrote them; a live turn's cards come last",()=>{
 const messages=[{author:"You",body:"Plan it",at:"2026-12-25T10:00:00Z"},{author:"Lead",body:"Here is the plan",at:"2026-12-25T10:00:10Z"},{author:"You",body:"Thanks",at:"2026-12-25T10:05:00Z"}];
 const html=interleave(messages,messages.map((m,i)=>"[m"+i+"]"),[shown(),shown({id:10,at:"2026-12-25T10:06:00Z"})],s=>"[card"+s.id+"]");
 assert.equal(html,"[m0][m1][card9][m2][card10]");
 const beforeOwner=interleave(messages.slice(0,1).concat(messages[2]),["[a]","[b]"],[shown()],s=>"[card"+s.id+"]");
 assert.equal(beforeOwner,"[a][card9][b]","a card written without a reply comes before the Owner's next message");
});

test("a standalone document is approved from its card, and starts nothing",async()=>{
 calls.length=0;
 root.innerHTML=renderPlanCard(shown({type:"DESIGN"}),scope);
 await click(root.querySelector("[data-document-approve]"));
 await settle();
 assert.deepEqual(calls.filter(c=>c[0]==="approve"),[["approve",9,2]]);
});

test("a document of an objective is approved only with it, and in place only when the card shows all it covers",()=>{
 const plan={id:9,type:"PLAN",revision:2,approved_revision:0};
 const objective=(over={})=>({id:4,version:3,project_id:7,stage:"DRAFT",approval_id:0,change_pending:false,plan:"AEP-PLAN-1",description:"",scope:"",documents:[plan],...over});
 const owned=shown({objective_id:4,objective_key:"AEP-OBJ-1"});
 const show=(s,o)=>{root.innerHTML=renderPlanCard(s,scope,o);return {place:root.querySelectorAll("[data-objective-approve]").length,review:root.querySelectorAll(".plan-card-approve[data-open-objective]").length,alone:root.querySelectorAll("[data-document-approve]").length};};
 assert.deepEqual(show(owned,objective()),{place:1,review:0,alone:0});
 assert.equal(root.querySelector("[data-objective-approve]").dataset.objectiveSnapshot,"3:9.2");
 for(const over of [{scope:"Only text"},{description:"Why"},{documents:[plan,{id:12,type:"DESIGN",revision:1}]}])
  assert.deepEqual(show(owned,objective(over)),{place:0,review:1,alone:0},"what the card does not show is reviewed on the objective");
 assert.deepEqual(show(owned,undefined),{place:0,review:0,alone:0},"nothing to approve before the objective is read");
 assert.deepEqual(show(shown({objective_id:4,shown:{...shown().shown,approved_at:"2026-12-25T11:00:00Z"}}),objective({stage:"APPROVED"})),{place:0,review:0,alone:0});
 assert.equal(cardStatus(shown({type:"REPORT"})).state,"RECORD","a report asks for no approval");
 assert.equal(cardStatus(shown({approved_revision:1,shown:{...shown().shown,impact:"MINOR"}})).state,"RECORD","a minor change asks for none either");
});

test("Open goes to the Documents view with the card's revision",async()=>{
 root.innerHTML=renderPlanCard(shown(),scope);
 const targets=[];
 w.addEventListener("ae:documents-navigate",e=>targets.push(e.detail),{once:true});
 await click(root.querySelector("[data-open-document]:not([data-document-edit])"));
 assert.deepEqual(targets[0],{kind:"documents",project:"7",id:9,revision:2,edit:false});
});
