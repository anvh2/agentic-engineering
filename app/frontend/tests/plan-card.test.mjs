import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const dom=new JSDOM("<!doctype html><div id=root></div>",{pretendToBeVisual:true});
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement,HTMLInputElement:w.HTMLInputElement,HTMLTextAreaElement:w.HTMLTextAreaElement,HTMLSelectElement:w.HTMLSelectElement,CustomEvent:w.CustomEvent});
const calls=[];
w.go={cmd:{ProjectDocuments:{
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
const scope={agent:"3",project:"7",conversation:"41"};
const shown=(over={})=>({id:9,uid:"u",key:"AEP-PLAN-1",project_id:7,type:"PLAN",title:"Ship documents",revision:2,approved_revision:0,orchestration:"IDLE",author:"lead",version:1,project_key:"AEP",at:"2026-12-25T10:00:05Z",
 shown:{uid:"r",number:2,base:1,title:"Ship documents",content:"# Ship documents\n\n## Goal\n\nStore plans.",author:"lead",actor:"RUNTIME",note:"",approved_by:"",created_at:"2026-12-25T10:00:05Z"},...over});

test("a pending plan card shows the stored revision, its status and Approve",()=>{
 root.innerHTML=renderPlanCard(shown(),scope);
 const card=root.querySelector(".plan-card");
 assert.match(card.querySelector(".plan-card-meta").textContent,/AEP-PLAN-1 · Revision 2/);
 assert.equal(card.querySelector(".plan-card-status").textContent,"Awaiting your approval");
 assert.equal(card.querySelectorAll(".plan-card-preview .md-heading")[1]?.textContent,"Goal","the preview renders the stored Markdown");
 const approve=card.querySelector("[data-plan-approve]");
 assert.equal(approve.dataset.planRevision,"2");
 assert.equal(approve.dataset.planConversation,"41");
 assert.ok(card.querySelector("[data-open-document][data-document-edit]"),"the latest revision can be edited");
});

test("an approved card has no Approve; an older revision says which one is the latest",()=>{
 const approved=shown({approved_revision:2,shown:{...shown().shown,approved_at:"2026-12-25T11:00:00Z",approved_by:"Owner"}});
 assert.deepEqual(cardStatus(approved),{label:"Approved",state:"APPROVED"});
 root.innerHTML=renderPlanCard(approved,scope);
 assert.equal(root.querySelector("[data-plan-approve]"),null);
 const old=shown({revision:3,shown:{...shown().shown,number:2}});
 assert.equal(cardStatus(old).label,"Revision 3 is the latest");
 root.innerHTML=renderPlanCard(old,scope);
 assert.equal(root.querySelector("[data-plan-approve]"),null,"an older revision is never approved from the card");
 assert.equal(root.querySelector("[data-document-edit]"),null);
 assert.match(root.querySelector(".plan-card-meta").textContent,/Revision 2 of 3/);
});

test("a long plan starts compact and expands in place",async()=>{
 const long=shown({shown:{...shown().shown,content:Array.from({length:30},(_,i)=>"- step "+i).join("\n")}});
 expandedPlanCards.clear();
 root.innerHTML=renderPlanCard(long,scope);
 installPlanCardActions(root,()=>{},()=>{});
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

test("approving a plan from its card asks the Lead in that conversation to start",async()=>{
 root.innerHTML=renderPlanCard(shown(),scope);
 const sent=[];
 installPlanCardActions(root,()=>{},(agent,project,text)=>sent.push({agent,project,text}));
 await click(root.querySelector("[data-plan-approve]"));
 await settle();
 assert.deepEqual(calls.find(c=>c[0]==="approve"),["approve",9,2]);
 assert.equal(sent.length,1);
 assert.equal(sent[0].agent,"3");
 assert.equal(sent[0].project,"7");
 assert.match(sent[0].text,/approved revision 2 of AEP-PLAN-1/);
 assert.match(sent[0].text,/antra issue create --plan AEP-PLAN-1/);
 // The kickoff names only roles every team has and leaves routine choices to
 // the Lead: a QA role the team may not have once forced a question.
 assert.doesNotMatch(sent[0].text,/QA/);
 assert.match(sent[0].text,/a different reviewer/);
 assert.match(sent[0].text,/routine, reversible decisions yourself/);
});

test("Open goes to the Documents view with the card's revision",async()=>{
 root.innerHTML=renderPlanCard(shown(),scope);
 const targets=[];
 w.addEventListener("ae:documents-navigate",e=>targets.push(e.detail),{once:true});
 await click(root.querySelector("[data-open-document]:not([data-document-edit])"));
 assert.deepEqual(targets[0],{kind:"documents",project:"7",id:9,revision:2,edit:false});
});
