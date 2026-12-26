import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const dom=new JSDOM("<!doctype html><div id=root></div>",{pretendToBeVisual:true});
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement,HTMLInputElement:w.HTMLInputElement,HTMLTextAreaElement:w.HTMLTextAreaElement,HTMLSelectElement:w.HTMLSelectElement,CustomEvent:w.CustomEvent});
const calls=[];
w.go={cmd:{ProjectDocuments:{
 OrchestratePlan:async(id,state)=>{calls.push(["orchestrate",id,state]);return {id,orchestration:state};},
 ConversationDocuments:async()=>[],
}}};

const bundle=async entry=>{
 const {outputFiles:[out]}=await build({entryPoints:[new URL("../src/"+entry,import.meta.url).pathname],bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",loader:{".css":"empty"}});
 return import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));
};
const {renderOrchestrationCard,renderPlanMonitor,planState,issueState,controls,progress}=await bundle("components/orchestration-card.ts");
const {installPlanCardActions}=await bundle("pages/documents.ts");

const root=w.document.getElementById("root");
const settle=()=>new Promise(r=>setTimeout(r,0));
const click=async el=>{el.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));await settle();};
const andrew={id:"6",name:"Andrew (Claude)",harness:"CLAUDE"},matthew={id:"15",name:"Matthew (Codex)",harness:"CODEX"};
const plan=(over={})=>({id:9,key:"AEP-PLAN-2",title:"Lead orchestration",project:"1",revision:1,approvedRevision:1,orchestration:"RUNNING",...over});
const issue=(key,over={})=>({id:key.split("-")[1],key,title:"Work "+key,status:"TODO",dependsOn:[],assignee:andrew,reviewer:matthew,...over});

test("plan state is derived from approval, orchestration and the issues",()=>{
 assert.equal(planState(plan({approvedRevision:0}),[]),"AWAITING");
 assert.equal(planState(plan(),[]),"BREAKDOWN");
 assert.equal(planState(plan({orchestration:"PAUSED"}),[issue("AEP-1")]),"PAUSED");
 assert.equal(planState(plan({orchestration:"STOPPED"}),[issue("AEP-1")]),"STOPPED");
 assert.equal(planState(plan({revision:2}),[issue("AEP-1",{phase:"RUNNING",active:true})]),"REVISION");
 assert.equal(planState(plan(),[issue("AEP-1",{status:"DONE"}),issue("AEP-2",{status:"DONE"})]),"COMPLETED");
 // Seen in the overnight E2E: three reviewed issues read as "Running, 3 active".
 assert.equal(planState(plan(),[issue("AEP-1",{status:"DONE"}),issue("AEP-2",{status:"IN_REVIEW",phase:"IN_REVIEW",verdict:"APPROVED"})]),"ACCEPTANCE");
 assert.equal(planState(plan(),[issue("AEP-1",{status:"IN_PROGRESS",phase:"RUNNING",active:true}),issue("AEP-2",{dependsOn:["AEP-1"]})]),"RUNNING");
 // Every open issue is failed, or waits on one that is: nothing can progress.
 assert.equal(planState(plan(),[issue("AEP-1",{status:"IN_PROGRESS",phase:"FAILED",attemptsLeft:1}),issue("AEP-2",{dependsOn:["AEP-1"]}),issue("AEP-3",{status:"DONE"})]),"BLOCKED");
 // A ready issue that nothing blocks keeps the plan running.
 assert.equal(planState(plan(),[issue("AEP-1",{status:"IN_PROGRESS",phase:"FAILED"}),issue("AEP-2")]),"RUNNING");
});

test("issue words cover the execution phases",()=>{
 assert.equal(issueState(issue("AEP-1",{status:"DONE"})).label,"Done");
 assert.equal(issueState(issue("AEP-1",{phase:"RUNNING",active:true})).label,"In progress");
 assert.equal(issueState(issue("AEP-1",{phase:"IN_REVIEW",verdict:"APPROVED"})).label,"Ready to accept");
 assert.equal(issueState(issue("AEP-1",{phase:"FAILED",attemptsLeft:0})).label,"Failed · attempts used");
 assert.equal(issueState(issue("AEP-1",{phase:"INTERRUPTED"})).tone,"blocked");
 assert.equal(issueState(issue("AEP-1",{assignee:undefined})).label,"Unassigned");
 assert.deepEqual(progress([issue("AEP-1",{status:"DONE"}),issue("AEP-2",{phase:"RUNNING",active:true}),issue("AEP-3")]),{done:1,active:1,ready:0,total:3,percent:33});
 assert.deepEqual(progress([issue("AEP-1",{phase:"IN_REVIEW",verdict:"APPROVED"}),issue("AEP-2",{phase:"IN_REVIEW"})]),{done:0,active:1,ready:1,total:2,percent:0});
});

test("controls follow the plan state",()=>{
 assert.deepEqual(controls("RUNNING"),["PAUSED","STOPPED"]);
 assert.deepEqual(controls("PAUSED"),["RUNNING","STOPPED"]);
 assert.deepEqual(controls("STOPPED"),["RUNNING"]);
 assert.deepEqual(controls("COMPLETED"),[]);
 assert.deepEqual(controls("AWAITING"),[]);
});

test("the card lists the plan's issues with agents, dependencies and status, escaped",()=>{
 const issues=[issue("AEP-41",{status:"IN_PROGRESS",phase:"RUNNING",active:true,title:"<b>Fix</b> preview"}),issue("AEP-43",{dependsOn:["AEP-41"]}),issue("AEP-44",{status:"DONE"})];
 root.innerHTML=renderOrchestrationCard(plan(),issues);
 const card=root.querySelector(".orchestration-card");
 assert.equal(card.dataset.planState,"RUNNING");
 assert.match(card.querySelector(".orchestration-header").textContent,/1\/3 complete · 1 active/);
 const rows=[...card.querySelectorAll(".orchestration-row")];
 assert.equal(rows.length,3);
 assert.match(rows[0].textContent,/<b>Fix<\/b> preview/);
 assert.equal(rows[0].querySelector("b"),null);
 assert.match(rows[1].textContent,/waits for AEP-41/);
 assert.equal(rows[1].querySelector(".orchestration-chip").textContent,"Waiting");
 assert.equal(rows[2].querySelector(".orchestration-chip").dataset.tone,"done");
 assert.deepEqual([...card.querySelectorAll("[data-plan-orchestrate]")].map(b=>b.textContent),["Pause","Stop"]);
 assert.equal(renderOrchestrationCard(plan({approvedRevision:0}),[]),"","no card before approval");
 root.innerHTML=renderOrchestrationCard(plan(),[]);
 assert.match(root.textContent,/breaking the plan into issues/);
 root.innerHTML=renderOrchestrationCard(plan(),[issue("AEP-1",{status:"DONE"})]);
 assert.equal(root.querySelectorAll("[data-plan-orchestrate]").length,0,"a completed plan has no controls");
});

test("Session Monitor shows the plan state, progress and the active issues",()=>{
 root.innerHTML=renderPlanMonitor(plan({orchestration:"PAUSED"}),[issue("AEP-1",{phase:"RUNNING",active:true}),issue("AEP-2")]);
 const monitor=root.querySelector(".orchestration-monitor");
 assert.match(monitor.textContent,/Paused · 0 of 2 done · 1 active/);
 assert.equal(monitor.querySelectorAll(".orchestration-mini").length,1);
 assert.deepEqual([...monitor.querySelectorAll("[data-plan-orchestrate]")].map(b=>b.textContent),["Resume","Stop"]);
});

test("Pause acts at once, Stop asks once more, rows navigate to the issue",async()=>{
 let refreshed=0;
 installPlanCardActions(root,()=>{refreshed++},()=>{});
 root.innerHTML=renderOrchestrationCard(plan(),[issue("AEP-41",{phase:"RUNNING",active:true})]);
 await click(root.querySelector('[data-plan-orchestrate="PAUSED"]'));
 assert.deepEqual(calls.at(-1),["orchestrate",9,"PAUSED"]);
 assert.ok(refreshed>0);
 calls.length=0;
 const stop=root.querySelector('[data-plan-orchestrate="STOPPED"]');
 stop.removeAttribute("disabled");
 await click(stop);
 assert.equal(calls.length,0,"the first Stop click only asks");
 assert.equal(stop.textContent,"Confirm stop");
 await click(stop);
 assert.deepEqual(calls.at(-1),["orchestrate",9,"STOPPED"]);
 const seen=[];
 w.addEventListener("ae:productivity-navigate",e=>seen.push(e.detail));
 await click(root.querySelector(".orchestration-row"));
 assert.deepEqual(seen.at(-1),{kind:"issue",id:"41",project:"1"});
 await click(root.querySelector("[data-plan-working]"));
 assert.deepEqual(seen.at(-1),{kind:"page",page:"Objectives"});
});
