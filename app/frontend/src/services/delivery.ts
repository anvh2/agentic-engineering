// Delivery Management state for the Working screens. The Go runtime owns every
// delivery; this module mirrors it, never invents a status, and refreshes when
// the runtime reports a change. Nothing here is persisted in the browser.
import {IssueDelivery,IssueDeliveryHistory,MergeDelivery,ProjectDeliveries,RefreshDelivery,RetryDelivery} from "../wailsjs/go/cmd/DeliveryRuntime";
import {PreviewDelivery} from "../wailsjs/go/cmd/IssueRuntime";
import {deliveries} from "../wailsjs/go/models";
import {EventsOn} from "../wailsjs/runtime/runtime";
import {issues,loadBoard} from "./work-board";

export type DeliveryGroup=deliveries.GroupView;
export type DeliveryPlanPreview=deliveries.PlanView;

const hasBackend=()=>Boolean((window as unknown as {go?:{cmd?:{DeliveryRuntime?:unknown}}}).go?.cmd?.DeliveryRuntime);
const pageSize=10;

interface IssueState {
 group?:DeliveryGroup;
 loaded:boolean;
 loading:boolean;
 error:string;
 history?:DeliveryGroup[];
 historyLoading:boolean;
 historyError:string;
 historyMore:boolean;
}

const states=new Map<string,IssueState>();
const projectGroups=new Map<string,DeliveryGroup>();
const projectOf=new Map<string,string>();
const listeners=new Set<()=>void>();
let version=0;
function publish(){version++;listeners.forEach(listener=>listener());}
export function subscribeDelivery(listener:()=>void){listeners.add(listener);return()=>{listeners.delete(listener)};}
export const deliveryRevision=()=>version;

const blank=():IssueState=>({loaded:false,loading:false,error:"",historyLoading:false,historyError:"",historyMore:false});
function state(issueId:string){let s=states.get(issueId);if(!s){s=blank();states.set(issueId,s);}return s;}
const failure=(e:unknown)=>e instanceof Error?e.message:String(e);

/** Latest delivery of an issue. Prefers the detailed one, else the board summary. */
export function deliveryOf(issueId:string):DeliveryGroup|undefined{return states.get(issueId)?.group??projectGroups.get(issueId);}
export const deliveryState=(issueId:string)=>states.get(issueId);

const inflight=new Set<string>();
const again=new Set<string>();
/** Reads the issue's delivery. A change in status reloads the board, because an issue becomes Done with its delivery. */
export async function loadDelivery(projectId:string,issueId:string):Promise<void>{
 if(!hasBackend())return;
 projectOf.set(issueId,projectId);
 if(inflight.has(issueId)){again.add(issueId);return;}
 inflight.add(issueId);
 const s=state(issueId);
 s.loading=!s.loaded;
 publish();
 try{
  do{
   again.delete(issueId);
   const before=s.group?.status??projectGroups.get(issueId)?.status;
   const next=await IssueDelivery(projectId,issueId);
   s.group=next??undefined;
   s.loaded=true;
   s.error="";
   if(next)projectGroups.set(issueId,next);else projectGroups.delete(issueId);
   if(next&&before!==next.status)await loadBoard();
  }while(again.has(issueId));
 }catch(e){s.error=failure(e);}
 finally{inflight.delete(issueId);s.loading=false;publish();}
}

/** Reads one bounded page of earlier attempts' deliveries. */
export async function loadHistory(projectId:string,issueId:string,more=false):Promise<void>{
 if(!hasBackend())return;
 const s=state(issueId);
 if(s.historyLoading)return;
 s.historyLoading=true;s.historyError="";publish();
 try{
  const before=more&&s.history?.length?s.history[s.history.length-1].attempt:0;
  const page=await IssueDeliveryHistory(projectId,issueId,before,pageSize)??[];
  s.history=more?[...(s.history??[]),...page]:page;
  s.historyMore=page.length===pageSize;
 }catch(e){s.historyError=failure(e);}
 finally{s.historyLoading=false;publish();}
}

/** Reads the latest delivery of each issue of a project, for the board. */
export async function loadProjectDeliveries(projectId:string):Promise<void>{
 if(!hasBackend()||!projectId)return;
 try{
  const rows=await ProjectDeliveries(projectId)??[];
  const seen=new Set<string>();
  for(const row of rows){seen.add(row.issueId);projectOf.set(row.issueId,projectId);projectGroups.set(row.issueId,row);}
  for(const [issueId,project] of projectOf)if(project===projectId&&!seen.has(issueId))projectGroups.delete(issueId);
  publish();
 }catch(e){console.error("ProjectDeliveries",e);}
}

let listening=false;
/** Starts the realtime link: the runtime announces a changed issue, and any issue shown here is read again. */
export function initDelivery(){
 if(listening||!hasBackend())return;
 listening=true;
 EventsOn("issue-execution",(issueId:string)=>{
  const project=projectOf.get(issueId)??issues().find(x=>x.id===issueId)?.project;
  if(project&&(states.has(issueId)||projectGroups.has(issueId)))void loadDelivery(project,issueId);
 });
}

/** The plan the Director reviews before accepting under a policy. */
export async function previewDelivery(issueId:string,policy:string):Promise<DeliveryPlanPreview>{return PreviewDelivery(issueId,policy);}

export async function mergeDelivery(projectId:string,issueId:string,path:string,head:string):Promise<void>{
 try{await MergeDelivery(issueId,path,head);}finally{await loadDelivery(projectId,issueId);}
}
export async function retryDelivery(projectId:string,issueId:string,path:string,revision:string):Promise<void>{
 try{await RetryDelivery(issueId,path,revision);}finally{await loadDelivery(projectId,issueId);}
}
export async function refreshDelivery(projectId:string,issueId:string):Promise<void>{
 try{await RefreshDelivery(issueId);}finally{await loadDelivery(projectId,issueId);}
}
