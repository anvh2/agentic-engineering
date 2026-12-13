import type { Agent } from "../types";
export interface RuntimeLayer { state:string; diagnostic:string; kind:string; retryable:boolean; version:string; done:number; total:number; action:string; notice:string }
export interface Runtime { ready:boolean; adapter:RuntimeLayer; protocol:RuntimeLayer; execution:RuntimeLayer }
export interface AgentStatus { name: Agent; path:string; version:string; authentication:string; state:string; diagnostic:string; runtime?:Runtime }
type NativeBridge = { go?: { cmd?: { AgentConnection?: { ScanAgent(name:string,path:string):Promise<AgentStatus>; InstallAdapter(name:string,consent:boolean):Promise<RuntimeLayer> } } } };
const bridge=()=> (window as unknown as NativeBridge).go?.cmd?.AgentConnection;
export const agentNames: Agent[]=["CLAUDE","CODEX"];
/** A state or kind enum as a person reads it: NOT_INSTALLED is "Not installed". The API sends the enum (DB-20). */
export const stateLabel=(value:string):string=>value?value[0]+value.slice(1).toLowerCase().replace(/_/g," "):value;
const readableLayer=(layer:RuntimeLayer):RuntimeLayer=>({...layer,state:stateLabel(layer.state),action:layer.action.toLowerCase()});
/** Translates the enums of a scan result into the labels the screens compare and show. */
const readable=(status:AgentStatus):AgentStatus=>({...status,state:stateLabel(status.state),authentication:stateLabel(status.authentication),
 runtime:status.runtime&&{...status.runtime,adapter:readableLayer(status.runtime.adapter),protocol:readableLayer(status.runtime.protocol),execution:readableLayer(status.runtime.execution)}});
/** The harness as a person reads it. The stored value stays CLAUDE or CODEX (DB-20). */
export const agentLabel=(name:string):string=>name.toUpperCase()==="CLAUDE"?"Claude":name.toUpperCase()==="CODEX"?"Codex":name;
/** The native CLI behind the harness. */
export const agentProduct=(name:string):string=>name.toUpperCase()==="CLAUDE"?"Claude Code":name.toUpperCase()==="CODEX"?"Codex CLI":name;
const statuses: Record<Agent,AgentStatus> = Object.fromEntries(agentNames.map(name=>[name,{name,path:"",version:"",authentication:"Unknown",state:"Not checked",diagnostic:""}])) as Record<Agent,AgentStatus>;
export const agentStatus=(name:Agent)=>statuses[name];
/** What the harness can do for chat, not only whether its CLI answers. "Connected" means the ACP runtime is ready. */
export function harnessLabel(name:Agent):string{
 const s=statuses[name],rt=s.runtime;
 if(s.state!=="Connected"||!rt)return s.state;
 if(rt.ready)return "Connected";
 const a=rt.adapter;
 if(a.state==="Installing")return a.total>0?`Installing adapter ${Math.min(100,Math.floor(100*a.done/a.total))}%`:"Installing adapter";
 if(a.state==="Installed")return rt.protocol.state==="Incompatible"?"Incompatible":"Adapter check failed";
 return a.state==="Not installed"?"Adapter not installed":a.state==="Confirmation needed"?"Confirmation needed":"Adapter "+a.state.toLowerCase();
}
export const harnessReady=(name:Agent)=>harnessLabel(name)==="Connected";
/** Why the last install request could not even start (the backend refused it); empty otherwise. */
export const installErrors:Record<string,string>={};
export const adapterBusy=(name:Agent)=>statuses[name].runtime?.adapter.state==="Installing";
/** Starts the managed adapter installation, then follows it until it settles. */
export async function installAdapter(name:Agent,consent:boolean,onChange:()=>void):Promise<void>{
 const native=bridge();
 if(!native)return;
 installErrors[name]="";
 try{await native.InstallAdapter(name,consent);}
 catch(error){installErrors[name]=String(error).replace(/^Error:\s*/,"")||"The installation could not be started.";}
 for(let i=0;i<600;i++){
  await scanAgent(name,configuredPath(name),true);onChange();
  if(!adapterBusy(name))return;
  await new Promise(r=>setTimeout(r,1000));
 }
}
let paths: Partial<Record<string,string>> = {};
type SettingsBridge = { go?: { cmd?: { IssueRuntime?: { ConfigureHarnessPaths(paths:Record<string,string>):Promise<Record<string,string>> } } } };
const settings=()=> (window as unknown as SettingsBridge).go?.cmd?.IssueRuntime;
export function configuredPath(name:Agent):string { return paths[name]??"" }
/** Reads the saved executable overrides. */
export async function loadHarnessPaths():Promise<void>{
 const native=settings();
 if(!native)return;
 paths=await native.ConfigureHarnessPaths({});
}
export async function scanAgent(name:Agent,path=configuredPath(name),quiet=false):Promise<void>{
 if(statuses[name].state==="Checking")return;
 if(!quiet)statuses[name]={...statuses[name],state:"Checking"};
 try{
  const native=bridge();
  if(!native){statuses[name]={name,path:"",version:"",authentication:"Unknown",state:"Unavailable",diagnostic:"Open the native desktop app to discover CLIs."};return;}
  statuses[name]=readable(await native.ScanAgent(name,path));
  const store=settings();
  if(store&&path!==configuredPath(name))paths=await store.ConfigureHarnessPaths({[name]:path});
 }catch{statuses[name]={name,path:"",version:"",authentication:"Unknown",state:"Error",diagnostic:"Native diagnostic request failed."}}
}
export async function scanAgents(){await Promise.all(agentNames.map(name=>scanAgent(name)))}
