// Audit harness: boots the real src/main.ts in jsdom against a mocked Wails
// runtime (window.go.cmd.* bindings and window.runtime events). Used by the
// audit-u-*.test.mjs files. Not part of the product.
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const root=join(dirname(fileURLToPath(import.meta.url)),"..","..");

export const tick=(ms=0)=>new Promise(r=>setTimeout(r,ms));
export async function settle(rounds=20){for(let i=0;i<rounds;i++)await tick(0);}

/** Default backend: one project, two agents, a knowledge pack, no issues. */
export function defaultBackend(over={}){
 const calls={};
 const count=(name)=>{calls[name]=(calls[name]??0)+1;};
 const settings={project_id:1,metadata:{desktop:{budget_cents:0,budget_enforcement:"WARN",native_profile:"NATIVE",knowledge_loading:"MANIFEST_FIRST"},harness_paths:{},knowledge_source:{root:"/pack",repository:"",ref:"",manifest:""}}};
 const agents=[
  {id:7,name:"Emma",username:"emma",role:{name:"Developer"},harness:"CLAUDE",model:"Default",effort:"",metadata:{knowledge_root:"/pack"}},
  {id:8,name:"Rex",username:"rex",role:{name:"Reviewer"},harness:"CODEX",model:"Default",effort:"",metadata:{knowledge_root:"/pack"}},
 ];
 const IssueRuntime={
  Settings:async()=>settings,
  ListRoles:async()=>[{id:1,name:"Developer",instructions:"",status:"ACTIVE",metadata:{}},{id:2,name:"Reviewer",instructions:"",status:"ACTIVE",metadata:{}}],
  ListKnowledge:async()=>[],
  ListTeamAgents:async()=>agents,
  ListInactiveTeamAgents:async()=>[],
  ListProjects:async()=>[{id:1,name:"Antra",description:"",key:"ANT",delivery_policy:"KEEP_ISOLATED",metadata:{},repositories:[]}],
  ListWorkingIssues:async()=>[],
  ListIssueExecutions:async()=>[],
  SelectProject:async()=>settings,
  TeamAgentActivity:async()=>[],
  ...over.IssueRuntime,
 };
 const KnowledgeSource={LoadLocal:async(r)=>({schemaVersion:1,id:"pack",version:"1",status:"",language:"",entries:[],root:r,ref:""}),...over.KnowledgeSource};
 const AgentConnection={ScanAgent:async(name)=>({name,path:"/bin/"+name.toLowerCase(),version:"1",authentication:"SIGNED_IN",state:"CONNECTED",diagnostic:"",runtime:{ready:true,adapter:{state:"INSTALLED",diagnostic:"",kind:"",retryable:false,version:"",done:0,total:0,action:"",notice:""},protocol:{state:"COMPATIBLE",diagnostic:"",kind:"",retryable:false,version:"",done:0,total:0,action:"",notice:""},execution:{state:"READY",diagnostic:"",kind:"",retryable:false,version:"",done:0,total:0,action:"",notice:""}}}),...over.AgentConnection};
 const alerts=[];
 const HarnessConsole={ChatConversations:async()=>[],ChatHistory:async()=>({messages:[]}),Confirm:async()=>true,Notify:async(m)=>{alerts.push(String(m));},...over.HarnessConsole};
 const ExecutionTracer={ListAttemptSummaries:async()=>[],GetExecutionTrace:async()=>({available:false,reason:"NO_TELEMETRY",attempts:[],issue:{}}),...over.ExecutionTracer};
 const wrap=(name,obj)=>new Proxy(obj,{get(t,k){if(typeof k!=="string")return t[k];return async(...a)=>{count(name+"."+k);if(k in t)return t[k](...a);return null;};},has(t,k){return true;}});
 return {calls,alerts,go:{cmd:{IssueRuntime:wrap("IssueRuntime",IssueRuntime),KnowledgeSource:wrap("KnowledgeSource",KnowledgeSource),AgentConnection:wrap("AgentConnection",AgentConnection),HarnessConsole:wrap("HarnessConsole",HarnessConsole),ExecutionTracer:wrap("ExecutionTracer",ExecutionTracer),DeliveryRuntime:wrap("DeliveryRuntime",{}),ProjectObjectives:wrap("ProjectObjectives",{ListObjectives:async()=>[],DueFollowUps:async()=>[],...over.ProjectObjectives})}}};
}

let bundled;
async function bundle(){
 if(bundled)return bundled;
 const dir=await mkdtemp(join(tmpdir(),"audit-u-app-"));
 const outfile=join(dir,"main.mjs");
 await build({entryPoints:[join(root,"src/main.ts")],bundle:true,platform:"browser",format:"esm",outfile,logLevel:"error",plugins:[{name:"mock-terminal-emulator",setup(build){build.onResolve({filter:/^@xterm\/(?:xterm|addon-fit)$/},()=>({path:join(root,"tests/harness/terminal-emulator.mjs")}));build.onResolve({filter:/\/monaco-setup$/},()=>({path:join(root,"tests/harness/monaco-editor.mjs")}))}}],loader:{".css":"empty",".svg":"text",".png":"dataurl",".json":"json"},define:{"import.meta.env.DEV":"false","process.env.NODE_ENV":'"production"'}});
 bundled={dir,outfile};
 return bundled;
}

/** Boots the app. Returns the DOM, the backend call counts and an emit(). */
export async function boot(backend=defaultBackend()){
 const dom=new JSDOM("<!doctype html><div id=root></div>",{pretendToBeVisual:true,url:"http://localhost/"});
 const w=dom.window;
 const listeners={};
 w.go=backend.go;
 w.runtime={EventsOnMultiple:(name,cb)=>{(listeners[name]??=[]).push(cb);return()=>{}},EventsOn:(name,cb)=>{(listeners[name]??=[]).push(cb);return()=>{}},EventsOff(){},EventsEmit(){},BrowserOpenURL(){},LogError(){},LogInfo(){}};
 // The macOS WebView answers window.confirm with false and shows no alert;
 // the app must use the native dialog bindings (HarnessConsole.Confirm/Notify).
 w.alert=()=>{};
 w.confirm=()=>false;
 for(const k of Object.getOwnPropertyNames(w)){if(!(k in globalThis)){try{globalThis[k]=w[k];}catch{}}}
 Object.defineProperty(globalThis,"navigator",{value:w.navigator,configurable:true,writable:true});
 Object.assign(globalThis,{window:w,document:w.document,HTMLElement:w.HTMLElement,Element:w.Element,Node:w.Node,HTMLInputElement:w.HTMLInputElement,HTMLTextAreaElement:w.HTMLTextAreaElement,HTMLSelectElement:w.HTMLSelectElement,HTMLButtonElement:w.HTMLButtonElement,HTMLDetailsElement:w.HTMLDetailsElement,HTMLAnchorElement:w.HTMLAnchorElement,Event:w.Event,CustomEvent:w.CustomEvent,KeyboardEvent:w.KeyboardEvent,MouseEvent:w.MouseEvent,getComputedStyle:w.getComputedStyle.bind(w),requestAnimationFrame:(cb)=>setTimeout(cb,0),cancelAnimationFrame:clearTimeout});
 const {outfile}=await bundle();
 await import(pathToFileURL(outfile).href+"?boot="+Math.random());
 await settle(60);
 const emit=async(name,payload)=>{for(const cb of listeners[name]??[])cb(payload);await settle(30);};
 const click=async(selector)=>{const el=w.document.querySelector(selector);if(!el)throw new Error("no element "+selector);el.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));await settle(30);return el;};
 return {dom,w,doc:w.document,calls:backend.calls,emit,click,backend};
}

export async function cleanup(){if(bundled){await rm(bundled.dir,{recursive:true,force:true});bundled=undefined;}}
