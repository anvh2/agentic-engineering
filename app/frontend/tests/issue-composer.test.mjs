// New issue form: the first character typed into an untouched draft is kept.
// Run from app/frontend: node tests/issue-composer.test.mjs
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"issue-composer-"));
const {window}=new JSDOM("<!doctype html><body></body>",{pretendToBeVisual:true});
// React reads these from the global scope when it is loaded.
for(const name of ["window","document","navigator","HTMLElement","Event"])Object.defineProperty(globalThis,name,{value:name==="window"?window:window[name],configurable:true});
try{
 const outfile=join(dir,"issue-composer.cjs");
 await build({stdin:{resolveDir:root,loader:"js",contents:`
  export {createElement} from "react";
  export {createRoot} from "react-dom/client";
  export {flushSync} from "react-dom";
  export {IssueComposer} from "./src/work/issue-composer/IssueComposer.tsx";
 `},bundle:true,platform:"node",format:"cjs",jsx:"automatic",loader:{".css":"empty"},define:{"process.env.NODE_ENV":'"production"'},outfile,logLevel:"error"});
 const {createElement,createRoot,flushSync,IssueComposer}=(await import(pathToFileURL(outfile).href)).default;

 // Stands in for the mention box of the work board: a controlled textarea.
 const MentionArea=({id,controlledValue,textareaRef,onDraftChange})=>createElement("textarea",{id,ref:textareaRef,value:controlledValue,onChange:e=>onDraftChange(e.target.value)});
 const settle=()=>new Promise(done=>setTimeout(done,0));

 // Sets the field as the browser does on a keystroke. A trusted input event also
 // runs pending React work between two listeners, which a scripted event does not,
 // so the target listener flushes it there.
 const type=async(field,text)=>{
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field),"value").set.call(field,text);
  field.addEventListener("input",()=>flushSync(()=>{}),{once:true});
  field.dispatchEvent(new window.Event("input",{bubbles:true}));
  await settle();
 };

 for(const selector of ["#issue-title","#issue-description"]){
  const container=window.document.body.appendChild(window.document.createElement("div"));
  const view=createRoot(container);
  flushSync(()=>view.render(createElement(IssueComposer,{projectName:"Demo",properties:null,agents:[],MentionArea})));
  await settle();
  const field=container.querySelector(selector);
  assert.equal(container.querySelector(".wk-issue-draft").textContent,"Draft",selector);

  await type(field,"H");
  assert.equal(field.value,"H",`${selector}: first character`);
  assert.equal(container.querySelector(".wk-issue-draft").textContent,"Unsaved draft",selector);

  await type(field,"Hi");
  assert.equal(field.value,"Hi",`${selector}: second character`);
  view.unmount();
  container.remove();
 }
}finally{window.close();await rm(dir,{recursive:true,force:true});}
