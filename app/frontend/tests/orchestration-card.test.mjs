import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const dom=new JSDOM("<!doctype html><div id=root></div>",{pretendToBeVisual:true});
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement,HTMLInputElement:w.HTMLInputElement,HTMLTextAreaElement:w.HTMLTextAreaElement,HTMLSelectElement:w.HTMLSelectElement,CustomEvent:w.CustomEvent});
const calls=[];
let refusal="",stored;
w.go={cmd:{ProjectObjectives:{
 OrchestrateObjective:async(id,state)=>{calls.push(["orchestrate",id,state]);if(refusal)throw refusal;return {...stored,id,orchestration:state};},
 ApproveObjective:async approval=>{calls.push(["approve",JSON.parse(JSON.stringify(approval))]);return {...stored,stage:"APPROVED",approval_id:5};},
 GetObjective:async()=>stored,
 ListObjectives:async()=>[],
}}};

const {outputFiles:[out]}=await build({stdin:{contents:'export * from "./src/components/orchestration-card.ts";export * from "./src/components/objective-actions.ts";export {objectiveDetail,reloadObjectives} from "./src/services/objectives.ts";',resolveDir:new URL("..",import.meta.url).pathname,loader:"ts"},bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",loader:{".css":"empty"}});
const {renderOrchestrationCard,renderObjectiveMonitor,objectiveState,issueState,controls,percent,progressText,installObjectiveActions,approveButton,objectiveDetail,reloadObjectives}=await import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));

const root=w.document.getElementById("root");
const sent=[];
installObjectiveActions(root,(...args)=>sent.push(args));
const settle=async()=>{for(let i=0;i<6;i++)await new Promise(r=>setTimeout(r,0));};
const click=async el=>{assert.ok(Boolean(el),"control exists");el.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));await settle();};
const andrew={id:"6",name:"Andrew (Claude)",harness:"CLAUDE"},matthew={id:"15",name:"Matthew (Codex)",harness:"CODEX"};
const none={total:0,done:0,reviewed:0,integrated:0,active:0};
const objective=(over={})=>({id:9,key:"AEP-OBJ-2",title:"Lead orchestration",project:"1",stage:"IN_PROGRESS",orchestration:"RUNNING",planned:true,changePending:false,blockers:[],progress:none,...over});
const issue=(key,over={})=>({id:key.split("-")[1],key,title:"Work "+key,status:"TODO",planned:true,dependsOn:[],waiting:[],assignee:andrew,reviewer:matthew,...over});

test("the objective's state is derived from its stage, orchestration and issues",()=>{
 assert.equal(objectiveState(objective({stage:"DRAFT",planned:false}),[]),"DRAFT");
 assert.equal(objectiveState(objective({stage:"DRAFT"}),[]),"AWAITING");
 assert.equal(objectiveState(objective({stage:"APPROVED"}),[]),"BREAKDOWN");
 assert.equal(objectiveState(objective({orchestration:"PAUSED"}),[issue("AEP-1")]),"PAUSED");
 assert.equal(objectiveState(objective({orchestration:"STOPPED",changePending:true}),[issue("AEP-1")]),"STOPPED");
 assert.equal(objectiveState(objective({changePending:true}),[issue("AEP-1",{phase:"RUNNING",active:true})]),"CHANGE");
 assert.equal(objectiveState(objective({stage:"ACCEPTED"}),[issue("AEP-1",{status:"DONE"})]),"ACCEPTED");
 // Every issue passed review: the delivery is not accepted by that alone.
 const reviewed=[issue("AEP-1",{status:"DONE"}),issue("AEP-2",{status:"IN_REVIEW",phase:"IN_REVIEW",reviewed:true})];
 assert.equal(objectiveState(objective({stage:"DELIVERY_REVIEW",blockers:["it has no delivery report"]}),reviewed),"DELIVERY");
 assert.equal(objectiveState(objective({stage:"DELIVERY_REVIEW"}),reviewed),"READY");
 assert.equal(objectiveState(objective(),[issue("AEP-1",{status:"IN_PROGRESS",phase:"RUNNING",active:true}),issue("AEP-2",{waiting:["AEP-1"]})]),"RUNNING");
 // Every open issue is failed, or waits on one that is: nothing can progress.
 assert.equal(objectiveState(objective(),[issue("AEP-1",{status:"IN_PROGRESS",phase:"FAILED",attemptsLeft:1}),issue("AEP-2",{waiting:["AEP-1"]}),issue("AEP-3",{status:"DONE"})]),"BLOCKED");
 // A ready issue that nothing blocks keeps it running.
 assert.equal(objectiveState(objective(),[issue("AEP-1",{status:"IN_PROGRESS",phase:"FAILED"}),issue("AEP-2")]),"RUNNING");
 // Waiting for another objective is not a failure of this one.
 assert.equal(objectiveState(objective(),[issue("AEP-2",{waiting:["AEP-90"]})]),"RUNNING");
 // An issue outside the approved work decides nothing.
 assert.equal(objectiveState(objective(),[issue("AEP-1",{phase:"FAILED",planned:false})]),"BREAKDOWN");
});

test("issue words cover the execution phases, and keep reviewed and integrated apart",()=>{
 assert.equal(issueState(issue("AEP-1",{status:"DONE"})).label,"Done");
 assert.equal(issueState(issue("AEP-1",{phase:"RUNNING",active:true})).label,"In progress");
 assert.equal(issueState(issue("AEP-1",{phase:"IN_REVIEW"})).label,"In review");
 assert.deepEqual(issueState(issue("AEP-1",{phase:"IN_REVIEW",reviewed:true})),{label:"Reviewed · not integrated",tone:"review"});
 assert.deepEqual(issueState(issue("AEP-1",{phase:"IN_REVIEW",reviewed:true,integrated:true})),{label:"Reviewed · integrated",tone:"done"});
 assert.equal(issueState(issue("AEP-1",{phase:"FAILED",attemptsLeft:0})).label,"Failed · attempts used");
 assert.equal(issueState(issue("AEP-1",{phase:"INTERRUPTED"})).tone,"blocked");
 assert.equal(issueState(issue("AEP-1",{waiting:["AEP-2"]})).label,"Waiting");
 assert.equal(issueState(issue("AEP-1",{assignee:undefined})).label,"Unassigned");
 assert.equal(percent({...none,total:3,done:1,reviewed:1}),67);
 assert.equal(percent(none),0);
 assert.equal(progressText({total:4,done:1,reviewed:2,integrated:1,active:1}),"1 of 4 done · 2 reviewed · 1 not integrated · 1 active");
 assert.equal(progressText({...none,total:3,done:3}),"3 of 3 done");
});

test("controls follow the stage and the orchestration",()=>{
 const of=(stage,orchestration)=>controls({stage,orchestration});
 assert.deepEqual(of("IN_PROGRESS","RUNNING"),["PAUSED","STOPPED"]);
 assert.deepEqual(of("IN_PROGRESS","PAUSED"),["RUNNING","STOPPED"]);
 assert.deepEqual(of("DELIVERY_REVIEW","STOPPED"),["RUNNING"]);
 assert.deepEqual(of("ACCEPTED","RUNNING"),[]);
 assert.deepEqual(of("DRAFT","IDLE"),[]);
});

test("the card lists the objective's issues with agents, dependencies and status, escaped",()=>{
 const progress={total:3,done:1,reviewed:0,integrated:0,active:1};
 const issues=[issue("AEP-41",{status:"IN_PROGRESS",phase:"RUNNING",active:true,title:"<b>Fix</b> preview"}),issue("AEP-43",{dependsOn:["AEP-41"],waiting:["AEP-41"]}),issue("AEP-44",{status:"DONE"}),issue("AEP-45",{planned:false})];
 root.innerHTML=renderOrchestrationCard(objective({progress}),issues);
 const card=root.querySelector(".orchestration-card");
 assert.equal(card.dataset.objectiveState,"RUNNING");
 assert.match(card.querySelector(".orchestration-header").textContent,/1 of 3 done · 1 active/);
 const rows=[...card.querySelectorAll(".orchestration-row")];
 assert.equal(rows.length,3,"an issue outside the approved work is not in the orchestration");
 assert.match(rows[0].textContent,/<b>Fix<\/b> preview/);
 assert.equal(rows[0].querySelectorAll("b").length,0);
 assert.match(rows[1].textContent,/waits for AEP-41/);
 assert.equal(rows[1].querySelector(".orchestration-chip").textContent,"Waiting");
 assert.equal(rows[2].querySelector(".orchestration-chip").dataset.tone,"done");
 assert.deepEqual([...card.querySelectorAll("[data-objective-orchestrate]")].map(b=>b.textContent),["Pause","Stop"]);
 assert.equal(renderOrchestrationCard(objective({stage:"DRAFT"}),[]),"","no card before approval");
 root.innerHTML=renderOrchestrationCard(objective({stage:"APPROVED"}),[]);
 assert.match(root.textContent,/breaking the plan into issues/);
 root.innerHTML=renderOrchestrationCard(objective({stage:"ACCEPTED"}),[issue("AEP-1",{status:"DONE"})]);
 assert.equal(root.querySelectorAll("[data-objective-orchestrate],[data-follow-ups]").length,0,"an accepted objective has no controls");
});

test("Session Monitor shows the objective's state, progress and the active issues",()=>{
 root.innerHTML=renderObjectiveMonitor(objective({orchestration:"PAUSED",progress:{...none,total:2,active:1}}),[issue("AEP-1",{phase:"RUNNING",active:true}),issue("AEP-2")]);
 const monitor=root.querySelector(".orchestration-monitor");
 assert.match(monitor.textContent,/Paused · 0 of 2 done · 1 active/);
 assert.equal(monitor.querySelectorAll(".orchestration-mini").length,1);
 assert.deepEqual([...monitor.querySelectorAll("[data-objective-orchestrate]")].map(b=>b.textContent),["Resume","Stop"]);
});

test("Pause acts at once, Stop asks once more, a refusal is shown, rows navigate",async()=>{
 stored={id:9,key:"AEP-OBJ-2"};
 const show=()=>{root.innerHTML=renderOrchestrationCard(objective(),[issue("AEP-41",{phase:"RUNNING",active:true})]);};
 show();
 await click(root.querySelector('[data-objective-orchestrate="PAUSED"]'));
 assert.deepEqual(calls.at(-1),["orchestrate",9,"PAUSED"]);
 calls.length=0;show();
 const stop=root.querySelector('[data-objective-orchestrate="STOPPED"]');
 await click(stop);
 assert.equal(calls.length,0,"the first Stop click only asks");
 assert.equal(stop.textContent,"Confirm stop");
 refusal="conflict: <i>AEP-OBJ-2</i> is accepted";
 await click(stop);
 assert.deepEqual(calls.at(-1),["orchestrate",9,"STOPPED"]);
 assert.equal(root.querySelector(".objective-error").textContent,refusal,"the reason is shown as text");
 assert.equal(stop.hasAttribute("disabled"),false,"and the control can be used again");
 refusal="";
 const seen=[];
 w.addEventListener("ae:productivity-navigate",e=>seen.push(e.detail));
 await click(root.querySelector(".orchestration-row"));
 assert.deepEqual(seen.at(-1),{kind:"issue",id:"41",project:"1"});
 await click(root.querySelector("[data-open-objective]"));
 assert.deepEqual(seen.at(-1),{kind:"objective",id:"9",project:"1"});
});

test("an approval covers exactly what was shown, then asks the Lead in the primary conversation",async()=>{
 calls.length=0;sent.length=0;
 stored={id:9,key:"AEP-OBJ-2",version:3,stage:"DRAFT",approval_id:0,issues:[],documents:[{id:4,key:"AEP-PLAN-2",type:"PLAN",revision:2},{id:5,key:"AEP-REPORT-1",type:"REPORT",revision:1}],conversation:{id:41,agent_id:3,project_id:7}};
 objectiveDetail(9);reloadObjectives();await settle();
 root.innerHTML='<div class="objective-decision">'+approveButton(objectiveDetail(9).value)+'</div>';
 const shown=root.querySelector("[data-objective-approve]");
 // The Lead stores a newer revision after the Owner's screen was drawn.
 stored={...stored,documents:[{...stored.documents[0],revision:3},stored.documents[1]]};
 reloadObjectives();await settle();
 await click(shown);
 assert.equal(calls.length,0,"a newer revision is never approved unseen");
 assert.match(root.querySelector(".objective-error").textContent,/changed since it was shown/);
 assert.equal(sent.length,0);

 root.innerHTML='<div class="objective-decision">'+approveButton(objectiveDetail(9).value)+'</div>';
 await click(root.querySelector("[data-objective-approve]"));
 assert.deepEqual(calls,[["approve",{objective_id:9,version:3,documents:[{document_id:4,revision:3}]}]],"a report is not part of an approval");
 assert.equal(sent.length,1);
 assert.deepEqual(sent[0].slice(0,3),["3","7","41"]);
 assert.match(sent[0][3],/I approved AEP-OBJ-2 \(AEP-PLAN-2 revision 3\).*antra issue create --objective AEP-OBJ-2/);
});
