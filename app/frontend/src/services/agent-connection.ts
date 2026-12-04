import type { Agent } from "../types";
import { readLegacyHarnessPaths } from "./legacy-state";
export interface AgentStatus { name: Agent; path:string; version:string; authentication:string; state:string; diagnostic:string }
type NativeBridge = { go?: { cmd?: { AgentConnection?: { ScanAgent(name:string,path:string):Promise<AgentStatus> } } } };
const bridge=()=> (window as unknown as NativeBridge).go?.cmd?.AgentConnection;
export const agentNames: Agent[]=["Claude","Codex"];
const statuses: Record<Agent,AgentStatus> = Object.fromEntries(agentNames.map(name=>[name,{name,path:"",version:"",authentication:"Unknown",state:"Not checked",diagnostic:""}])) as Record<Agent,AgentStatus>;
export const agentStatus=(name:Agent)=>statuses[name];
let paths: Partial<Record<string,string>> = {};
type SettingsBridge = { go?: { cmd?: { IssueRuntime?: { ConfigureHarnessPaths(paths:Record<string,string>,importing:boolean):Promise<Record<string,string>> } } } };
const settings=()=> (window as unknown as SettingsBridge).go?.cmd?.IssueRuntime;
export function configuredPath(name:Agent):string { return paths[name]??"" }
/** Reads the saved executable overrides, importing any kept by an earlier build. */
export async function loadHarnessPaths():Promise<void>{
 const native=settings();
 if(!native)return;
 try{paths=await native.ConfigureHarnessPaths(readLegacyHarnessPaths() as Record<string,string>,true);}
 catch(error){
  if(String(error).includes("desktop is not ready"))throw error;
  console.error("Import saved executable paths",error);
  paths=await native.ConfigureHarnessPaths({},false);
 }
}
export async function scanAgent(name:Agent,path=configuredPath(name)):Promise<void>{
 if(statuses[name].state==="Checking")return;
 statuses[name]={...statuses[name],state:"Checking"};
 try{
  const native=bridge();
  if(!native){statuses[name]={name,path:"",version:"",authentication:"Unknown",state:"Unavailable",diagnostic:"Open the native desktop app to discover CLIs."};return;}
  statuses[name]=await native.ScanAgent(name,path);
  const store=settings();
  if(store&&path!==configuredPath(name))paths=await store.ConfigureHarnessPaths({[name]:path},false);
 }catch{statuses[name]={name,path:"",version:"",authentication:"Unknown",state:"Error",diagnostic:"Native diagnostic request failed."}}
}
export async function scanAgents(){await Promise.all(agentNames.map(name=>scanAgent(name)))}
