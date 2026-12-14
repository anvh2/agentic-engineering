import {IssueDelivery,IssueDeliveryHistory,ProjectDeliveries,PullRequestStatus,RetryDelivery} from "../wailsjs/go/cmd/DeliveryRuntime";
import {toPullRequestStatus,type PullRequestStatusView} from "./pr-status";
import {PreviewDelivery} from "../wailsjs/go/cmd/IssueRuntime";
import {EventsOn} from "../wailsjs/runtime/runtime";
import {issues,loadBoard} from "./work-board";
import {dbId,toDeliveryGroup,toDeliveryPlan,type DeliveryGroup,type DeliveryPlanPreview} from "./views";

export type {DeliveryGroup,DeliveryPlanPreview} from "./views";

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

export function deliveryOf(issueId:string):DeliveryGroup|undefined{return states.get(issueId)?.group??projectGroups.get(issueId);}
export const deliveryState=(issueId:string)=>states.get(issueId);

const inflight=new Set<string>();
const again=new Set<string>();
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
   const found=await IssueDelivery(dbId(projectId),dbId(issueId));
   const next=found?toDeliveryGroup(found):undefined;
   s.group=next;
   s.loaded=true;
   s.error="";
   if(next)projectGroups.set(issueId,next);else projectGroups.delete(issueId);
   if(next&&before!==next.status)await loadBoard();
  }while(again.has(issueId));
 }catch(e){s.error=failure(e);}
 finally{inflight.delete(issueId);s.loading=false;publish();}
}

export async function loadHistory(projectId:string,issueId:string,more=false):Promise<void>{
 if(!hasBackend())return;
 const s=state(issueId);
 if(s.historyLoading)return;
 s.historyLoading=true;s.historyError="";publish();
 try{
  const before=more&&s.history?.length?s.history[s.history.length-1].attempt:0;
  const page=(await IssueDeliveryHistory(dbId(projectId),dbId(issueId),before,pageSize)??[]).map(toDeliveryGroup);
  s.history=more?[...(s.history??[]),...page]:page;
  s.historyMore=page.length===pageSize;
 }catch(e){s.historyError=failure(e);}
 finally{s.historyLoading=false;publish();}
}

export async function loadProjectDeliveries(projectId:string):Promise<void>{
 if(!hasBackend()||!projectId)return;
 try{
  const rows=(await ProjectDeliveries(dbId(projectId))??[]).map(toDeliveryGroup);
  const seen=new Set<string>();
  for(const row of rows){seen.add(row.issueId);projectOf.set(row.issueId,projectId);projectGroups.set(row.issueId,row);}
  for(const [issueId,project] of projectOf)if(project===projectId&&!seen.has(issueId))projectGroups.delete(issueId);
  publish();
 }catch(e){console.error("ProjectDeliveries",e);}
}

let listening=false;
export function initDelivery(){
 if(listening||!hasBackend())return;
 listening=true;
 EventsOn("issue-execution",(changed:number)=>{
  const issueId=String(changed);
  const project=projectOf.get(issueId)??issues().find(x=>x.id===issueId)?.project;
  if(project&&(states.has(issueId)||projectGroups.has(issueId)))void loadDelivery(project,issueId);
 });
}

export async function previewDelivery(issueId:string,policy:string):Promise<DeliveryPlanPreview>{return toDeliveryPlan(await PreviewDelivery(dbId(issueId),policy));}

export async function retryDelivery(projectId:string,issueId:string,path:string,revision:string):Promise<void>{
 const repository=deliveryOf(issueId)?.repositories.find(r=>r.path===path);
 try{
  if(!repository)throw new Error("The delivery repository is no longer available. Reload and retry.");
  await RetryDelivery(dbId(issueId),dbId(repository.id),Number(revision));
 }finally{await loadDelivery(projectId,issueId);}
}

// checkPullRequest reads what GitHub reports for a delivered pull request. It
// changes nothing, so it does not reload the delivery.
export async function checkPullRequest(projectId:string,issueId:string,repositoryId:string):Promise<PullRequestStatusView>{
 return toPullRequestStatus(await PullRequestStatus(dbId(projectId),dbId(issueId),dbId(repositoryId)));
}
