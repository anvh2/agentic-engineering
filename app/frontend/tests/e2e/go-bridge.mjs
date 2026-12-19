// Runs the real Go desktop handlers (IssueRuntime, HarnessConsole) on a
// temporary data directory and lets the jsdom harness call them like the
// Wails runtime would. Opt-in: needs the Go toolchain, so it is not part of
// `npm test`. Run with `npm run test:e2e`.
import {spawn} from "node:child_process";
import {mkdtemp,readFile,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath} from "node:url";
import {defaultBackend} from "../harness/app-harness.mjs";

const app=join(dirname(fileURLToPath(import.meta.url)),"..","..","..");
const sleep=ms=>new Promise(r=>setTimeout(r,ms));

export async function startGoBackend(){
 const dir=await mkdtemp(join(tmpdir(),"antra-bridge-"));
 const addrFile=join(dir,"addr");
 const child=spawn("go",["test","-count=1","-run","^TestServeUIBridge$","./cmd"],{cwd:app,env:{...process.env,ANTRA_UI_BRIDGE_ADDR_FILE:addrFile},stdio:["ignore","pipe","pipe"]});
 let output="";
 child.stdout.on("data",d=>{output+=d});child.stderr.on("data",d=>{output+=d});
 let addr="";
 for(let i=0;i<600&&!addr;i++){
  try{addr=(await readFile(addrFile,"utf8")).trim();}catch{await sleep(200);}
  if(child.exitCode!==null)throw new Error("the Go bridge exited early:\n"+output);
 }
 if(!addr)throw new Error("the Go bridge did not start:\n"+output);
 const call=async(object,method,args)=>{
  const response=await fetch(`http://${addr}/call/${object}/${method}`,{method:"POST",body:JSON.stringify(args)});
  const body=await response.json();
  // Wails rejects with the formatted error text, not an Error.
  if(body.error!==undefined)throw body.error;
  return body.result;
 };
 const stop=async()=>{await rm(addrFile,{force:true});await new Promise(r=>{child.on("exit",r);setTimeout(()=>{child.kill();r();},15000)});await rm(dir,{recursive:true,force:true});};
 return {call,stop,dir};
}

/**
 * A harness backend whose IssueRuntime and HarnessConsole are the real Go
 * handlers. Native dialogs and the folder picker stay scripted: they are the
 * Owner's answers, not backend behavior. `answers.pick` is the next folder the
 * picker returns; `confirms` records each question asked.
 */
export function realBackend(go,answers){
 const base=defaultBackend();
 const confirms=[],notices=[];
 const real=object=>new Proxy({}, {get:(_,method)=>typeof method==="string"?(...args)=>go.call(object,method,args):undefined});
 const issue=real("IssueRuntime"),consoleReal=real("HarnessConsole");
 const scripted={
  BrowseRepository:async()=>answers.pick??"",
  Confirm:async(message,label)=>{confirms.push({message,label});return answers.confirm?answers.confirm(message,label):true;},
  Notify:async(message)=>{notices.push(String(message));},
 };
 const count=name=>{base.calls[name]=(base.calls[name]??0)+1;};
 const wrap=(name,realObject,scriptedMethods)=>new Proxy({}, {get:(_,method)=>{
  if(typeof method!=="string")return undefined;
  return async(...args)=>{count(name+"."+method);if(method in scriptedMethods)return scriptedMethods[method](...args);return realObject[method](...args);};
 }});
 base.go.cmd.IssueRuntime=wrap("IssueRuntime",issue,{});
 base.go.cmd.HarnessConsole=wrap("HarnessConsole",consoleReal,scripted);
 return {backend:base,confirms,notices};
}
