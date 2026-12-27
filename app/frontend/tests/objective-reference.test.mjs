import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

// The objective reference on Working Board cards: read once per project from
// the ListObjectives binding, it opens the objective.
const dom=new JSDOM("<!doctype html><div id=app><div id=work></div></div>",{pretendToBeVisual:true});
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement,Node:w.Node,CustomEvent:w.CustomEvent,MouseEvent:w.MouseEvent,KeyboardEvent:w.KeyboardEvent});
globalThis.IS_REACT_ACT_ENVIRONMENT=false;

const calls=[];
const handlers={};
w.runtime={EventsOnMultiple:(name,cb)=>{handlers[name]=cb;return()=>{};}};
let rows=[{id:9,project_id:7,key:"AEP-OBJ-1",title:"Ship documents",stage:"IN_PROGRESS"}];
w.go={cmd:{ProjectObjectives:{ListObjectives:async project=>{calls.push(project);return rows;}}}};

const {outputFiles:[out]}=await build({stdin:{contents:`
import {createElement} from "react";
import {createRoot} from "react-dom/client";
import {flushSync} from "react-dom";
import {ObjectiveReference} from "./src/work/objective-reference";
export {watchObjectives,reloadObjectives} from "./src/services/objectives";
let root;
export function show(props){root??=createRoot(document.getElementById("work"));flushSync(()=>root.render(createElement("div",{className:"wk-card","data-board-id":"6"},createElement(ObjectiveReference,props))));}
`,resolveDir:new URL("..",import.meta.url).pathname,loader:"tsx"},bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",jsx:"automatic",loader:{".css":"empty"},define:{"process.env.NODE_ENV":'"production"'}});
const {show,watchObjectives,reloadObjectives}=await import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));

const settle=async()=>{for(let i=0;i<6;i++)await new Promise(r=>setTimeout(r,0));};
const $=selector=>w.document.querySelector(selector);
const present=selector=>Boolean($(selector));
const navigations=[];
w.addEventListener("ae:productivity-navigate",e=>navigations.push(e.detail));
const boardClicks=[];
w.document.getElementById("app").addEventListener("click",e=>{if(e.target.closest("[data-board-id]"))boardClicks.push(e.target.closest("[data-board-id]").dataset.boardId);});

test("a board card shows its objective's key and opens the objective without opening the issue",async()=>{
 show({project:"7",objective:"9"});
 assert.equal(present(".wk-card-objective"),false,"nothing shows before the objectives are read");
 await settle();
 assert.deepEqual(calls,[7],"the project's objectives are read once");
 const link=$(".wk-card-objective");
 assert.equal(link.textContent,"AEP-OBJ-1");
 assert.equal(link.title,"Ship documents · In progress");
 link.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));
 assert.deepEqual(navigations.at(-1),{kind:"objective",project:"7",id:"9"});
 link.dispatchEvent(new w.KeyboardEvent("keydown",{key:"Enter",bubbles:true}));
 assert.equal(navigations.length,2,"the keyboard opens it too");
 assert.deepEqual(boardClicks,[],"the card behind the link does not open");
 show({project:"7",objective:""});
 assert.equal(present(".wk-card-objective"),false,"a standalone issue shows nothing");
 assert.deepEqual(calls,[7]);
});

test("an objective, document or issue change reads the objectives again; only the first reloads the board",async()=>{
 let boards=0;
 watchObjectives(()=>{boards++;});
 show({project:"7",objective:"9"});
 rows=[{...rows[0],stage:"ACCEPTED"}];
 handlers["project-objectives"]();
 await settle();
 assert.equal($(".wk-card-objective").title,"Ship documents · Accepted");
 assert.equal(boards,1,"grouping may have changed the issues");
 handlers["project-documents"]();await settle();
 handlers["issue-execution"]();await settle();
 assert.deepEqual([calls.length,boards],[4,1]);
});

test("reading again without a desktop runtime does nothing",()=>{
 const go=w.go;w.go={cmd:{}};
 try{assert.doesNotThrow(()=>reloadObjectives());}finally{w.go=go;}
});
