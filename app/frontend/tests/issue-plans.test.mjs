import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

// The plan reference on Working Board cards and in Issue Details: read once
// per project from the IssuePlans binding, it opens the plan in Documents.
const dom=new JSDOM("<!doctype html><div id=app><div id=work></div></div>",{pretendToBeVisual:true});
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement,Node:w.Node,CustomEvent:w.CustomEvent,MouseEvent:w.MouseEvent,KeyboardEvent:w.KeyboardEvent});
globalThis.IS_REACT_ACT_ENVIRONMENT=false;

const calls=[];
const handlers={};
w.runtime={EventsOnMultiple:(name,cb)=>{handlers[name]=cb;return()=>{};}};
let rows=[{issue_id:6,document_id:9,project_id:7,key:"AEP-PLAN-1",title:"Ship documents",revision:2,approved_revision:2}];
w.go={cmd:{ProjectDocuments:{IssuePlans:async project=>{calls.push(project);return rows;}}}};

const {outputFiles:[out]}=await build({stdin:{contents:`
import {createElement} from "react";
import {createRoot} from "react-dom/client";
import {flushSync} from "react-dom";
import {PlanReference} from "./src/work/plan-reference";
export {watchIssuePlans} from "./src/services/issue-plans";
let root;
export function show(props){root??=createRoot(document.getElementById("work"));flushSync(()=>root.render(createElement("div",{className:"wk-card","data-board-id":props.issueID},createElement(PlanReference,props))));}
`,resolveDir:new URL("..",import.meta.url).pathname,loader:"tsx"},bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",jsx:"automatic",loader:{".css":"empty"},define:{"process.env.NODE_ENV":'"production"'}});
const {show,watchIssuePlans}=await import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));

const settle=async()=>{for(let i=0;i<6;i++)await new Promise(r=>setTimeout(r,0));};
const $=selector=>w.document.querySelector(selector);
const navigations=[];
w.addEventListener("ae:documents-navigate",e=>navigations.push(e.detail));
const boardClicks=[];
w.document.getElementById("app").addEventListener("click",e=>{if(e.target.closest("[data-board-id]"))boardClicks.push(e.target.closest("[data-board-id]").dataset.boardId);});

test("a board card shows its plan's key and opens the plan without opening the issue",async()=>{
 show({project:"7",issueID:"6"});
 assert.equal($(".wk-card-plan"),null,"nothing shows before the plans are read");
 await settle();
 assert.deepEqual(calls,[7],"the project's plans are read once");
 const link=$(".wk-card-plan");
 assert.equal(link.textContent,"AEP-PLAN-1");
 assert.match(link.title,/Ship documents · created from approved revision 2/);
 link.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));
 assert.deepEqual(navigations.at(-1),{kind:"documents",project:"7",id:9,revision:0});
 assert.deepEqual(boardClicks,[],"the card behind the link does not open");
 show({project:"7",issueID:"5"});
 assert.equal($(".wk-card-plan"),null,"an issue outside any plan shows nothing");
 assert.deepEqual(calls,[7]);
});

test("Issue Details names the plan with the revision the issue came from",async()=>{
 show({project:"7",issueID:"6",detail:true});
 const link=$("[data-issue-plan]");
 assert.equal(link.textContent,"AEP-PLAN-1 · r2");
 assert.equal(link.closest(".wk-property").firstChild.textContent,"Plan");
 link.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));
 assert.deepEqual(navigations.at(-1),{kind:"documents",project:"7",id:9,revision:2},"Details open the revision the issue came from");
});

test("a later approved revision is named, and a document change reads the plans again",async()=>{
 watchIssuePlans();
 rows=[{...rows[0],approved_revision:3}];
 handlers["project-documents"]?.();
 await settle();
 assert.deepEqual(calls,[7,7]);
 show({project:"7",issueID:"6",detail:true});
 assert.match($("[data-issue-plan]").title,/revision 3 is approved now/);
});
