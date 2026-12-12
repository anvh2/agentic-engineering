// Native issue execution for the Working board. The Go runtime owns execution
// state; this module mirrors it, applies board status rules and sends the
// Director's actions.
import {AcceptIssue,AcceptIssueWithDelivery,CommentOnIssue,CompleteIssueManually,SendConversationMessage,GetIssueExecution,ListIssueExecutions,StartIssue,StopIssue} from "../wailsjs/go/cmd/IssueRuntime";
import {workflow as model} from "../wailsjs/go/models";
import {EventsOn} from "../wailsjs/runtime/runtime";
import type {AppState} from "../types";
import {issues,loadBoard,saveIssue,type Issue} from "./work-board";
import {initDelivery,loadDelivery} from "./delivery";
import {refreshIssueConversation} from "./issue-conversation";
import {totals} from "./usage-totals";

export type Execution=model.Execution;
export const nativeRuntime=()=>Boolean((window as unknown as {go?:{cmd?:{IssueRuntime?:unknown}}}).go?.cmd?.IssueRuntime);
const needsDesktop="Open the desktop app (wails dev) to execute issues.";

const executions=new Map<string,Execution>();
const notices=new Map<string,string>();
const listeners=new Set<()=>void>();
let version=0;
function publish(){version++;listeners.forEach(listener=>listener());}
export function subscribe(listener:()=>void){listeners.add(listener);return()=>{listeners.delete(listener)};}
export const revision=()=>version;
export const execution=(issueId:string)=>executions.get(issueId);
export const allExecutions=()=>[...executions.values()];
export const notice=(issueId:string)=>notices.get(issueId)??"";
function tell(issueId:string,text:string){notices.set(issueId,text);publish();}

const assigned=(id?:string)=>Boolean(id)&&id!=="Unassigned";
function store(next:Execution){executions.set(next.issueId,next);}

const loading=new Set<string>();
const stale=new Set<string>();
export async function refresh(issueId:string){
 if(!nativeRuntime())return;
 if(loading.has(issueId)){stale.add(issueId);return;}
 loading.add(issueId);
 try{
  do{
   stale.delete(issueId);
   const next=await GetIssueExecution(issueId);
   const before=executions.get(issueId)?.phase;
   if(next.phase)store(next);else executions.delete(issueId);
   if(before!==next.phase)await loadBoard();
   publish();
   refreshIssueConversation(issueId,publish);
  }while(stale.has(issueId));
 }catch(e){tell(issueId,String(e));}
 finally{loading.delete(issueId);}
}

let initialized=false;
export function initIssueRuntime(changed:()=>void){
 if(initialized||!nativeRuntime())return;
 initialized=true;
 initDelivery();
 subscribe(changed);
 EventsOn("issue-execution",(issueId:string)=>{void refresh(issueId)});
 void ListIssueExecutions().then(list=>{
  for(const item of list??[])store(item);
  publish();
 }).catch(e=>console.error("ListIssueExecutions",e));
}

/**
 * Starts a new execution, or resumes a failed or stopped one. A fresh start
 * abandons its worktrees and native sessions and keeps the earlier records.
 */
export async function startIssue(issueId:string,state:AppState,fresh=false){
 const issue=issues().find(x=>x.id===issueId);
 if(!issue)return;
 notices.delete(issueId);
 try{
  if(!nativeRuntime())throw new Error(needsDesktop);
  const project=state.projects.find(p=>p.id===issue.project);
  if(!project)throw new Error("The issue's project no longer exists.");
  store(await StartIssue(model.StartRequest.createFrom({issueId:issue.id,requestId:crypto.randomUUID(),fresh})));
  await loadBoard();
  publish();
 }catch(e){tell(issueId,String(e));}
}

/** Board rules: execution status belongs to the runtime and acceptance to the Director. */
export async function moveIssue(issueId:string,next:Issue["status"],state:AppState){
 const issue=issues().find(x=>x.id===issueId);
 if(!issue||issue.status===next){publish();return;}
 const current=executions.get(issueId);
 const agentWork=assigned(issue.assignee)||assigned(issue.reviewer);
 // Done from any status is the Director's override, confirmed in a dialog
 // that stops a running execution first. It accepts, delivers and merges nothing.
 if(next==="DONE"){notices.delete(issueId);completion=issueId;publish();return;}
 if(current?.active)return tell(issueId,"Stop the execution before moving this issue.");
 if(issue.status==="DONE"&&next==="TODO"){await reopenIssue(issueId);return;}
 if(next==="IN_REVIEW")return tell(issueId,"In Review is set by the runtime after implementation and independent review.");
 if(current?.phase==="IN_REVIEW")return tell(issueId,"This result waits for you: Accept it, @mention an agent to request changes, or Stop it.");
 notices.delete(issueId);
 if(next==="IN_PROGRESS"&&agentWork){void startIssue(issueId,state);return;}
 try{await saveIssue({...issue,status:next});publish();}catch(error){console.error("Send issue message",error);
  tell(issueId,error instanceof TypeError?"Unable to send message. Restart the app and retry.":String(error));}
}

let completion="";
let cancelled=0;
/** The issue whose manual completion waits for the Director's confirmation. */
export const completionRequest=()=>completion;
/** Counts abandoned confirmations, so a status control can show the stored status again. */
export const completionCancellations=()=>cancelled;
export function cancelCompletion(){completion="";cancelled++;publish();}

const stopPollMs=500,stopWaitMs=120_000;
/** Waits until the execution has stopped: the override never races a turn. */
async function stopped(issueId:string){
 for(const deadline=Date.now()+stopWaitMs;Date.now()<deadline;await new Promise(r=>setTimeout(r,stopPollMs))){
  const next=await GetIssueExecution(issueId);
  if(next.phase)store(next);
  publish();
  if(!next.active)return;
 }
 throw new Error("The execution is still stopping. Wait until it has stopped, then move the issue to Done again.");
}

/**
 * Records the confirmed override, stopping a running execution first and
 * waiting until it has stopped. Returns the reason it was refused, if it was.
 */
export async function completeManually(issueId:string,reason:string,progress:(text:string)=>void=()=>{}):Promise<string>{
 if(!issues().some(x=>x.id===issueId))return "The issue no longer exists.";
 try{
  if(executions.get(issueId)?.active){
   progress("Stopping the execution…");
   store(await StopIssue(issueId));
   publish();
   await stopped(issueId);
   await loadBoard();
  }
  const issue=issues().find(x=>x.id===issueId);
  if(!issue)return "The issue no longer exists.";
  progress("Moving to Done…");
  await CompleteIssueManually(issueId,reason,issue.revision);
  completion="";
  notices.delete(issueId);
  await loadBoard();
  publish();
  return "";
 }catch(error){
  await loadBoard().catch(refreshError=>console.error("Reload Working board",refreshError));
  publish();
  return String(error);
 }
}

export async function reopenIssue(issueId:string):Promise<boolean>{
 const issue=issues().find(x=>x.id===issueId);
 if(!issue||issue.status!=="DONE"||executions.get(issueId)?.active)return false;
 notices.delete(issueId);
 try{await saveIssue({...issue,status:"TODO"});await loadBoard();publish();return true;}
 catch(error){tell(issueId,String(error));return false;}
}

export async function stopIssue(issueId:string){
 notices.delete(issueId);
 try{store(await StopIssue(issueId));await loadBoard();publish();}catch(e){tell(issueId,String(e));}
}

export async function acceptIssue(issueId:string,note:string){
 notices.delete(issueId);
 try{store(await AcceptIssue(issueId,note));await loadBoard();publish();}
 catch(e){tell(issueId,String(e));await refresh(issueId);}
}

export interface DeliveryDecision {policy:string;planRevision:string;remoteAuthorized:boolean;dependencyConfirmed:boolean}
/**
 * Accepts the reviewed result and delivers it under the chosen policy. The
 * decision names the plan revision the Director reviewed; the backend refuses a
 * plan that changed since. Resolves false when the acceptance did not happen.
 */
export async function acceptIssueWithDelivery(issueId:string,note:string,decision:DeliveryDecision):Promise<boolean>{
 notices.delete(issueId);
 try{
  store(await AcceptIssueWithDelivery(issueId,note,model.DeliveryChoice.createFrom(decision)));
  await loadBoard();
  publish();
  const project=issues().find(x=>x.id===issueId)?.project;
  if(project)void loadDelivery(project,issueId);
  return true;
 }catch(e){tell(issueId,String(e));await refresh(issueId);return false;}
}

const deliveries:Record<string,string>={
 started:"Sent. The mentioned agent is responding.",
 queued:"Queued. The agent receives it in its next turn.",
 on_retry:"Saved. It is delivered when you retry.",
 recorded:"Saved to the collaboration log. @mention an agent to ask for a response."
};

export async function commentIssue(issueId:string,body:string,requestId:string=crypto.randomUUID(),target?:{attempt:number;agentIds:string[]}): Promise<boolean> {
 if(!issues().some(issue=>issue.id===issueId)||!body.trim())return false;
 notices.delete(issueId);
 try {
  const result=target?await SendConversationMessage(issueId,requestId,body.trim(),target.attempt,target.agentIds):await CommentOnIssue(issueId,requestId,body.trim());
  await loadBoard();
  await refresh(issueId);
  tell(issueId,deliveries[result.delivery]??result.delivery);
  return true;
 }catch(error){
  await loadBoard().catch(refreshError=>console.error("Reload Working comments",refreshError));
  tell(issueId,String(error));
  return false;
 }
}

export {cacheShare,cumulativeNote,money,nonCacheReadTokens,tokens,totals,type Totals} from "./usage-totals";

export interface Budget {limit:number;spent:number;costRuns:number;runs:number;exceeded:boolean}
/**
 * Compares an issue's reported cost estimate with its budget, in dollars.
 * Undefined means there is nothing to compare: no budget or no reported cost.
 * The total covers only the runs that reported one.
 */
export function budgetStatus(runs:model.Run[],budgetCents:number):Budget|undefined{
 const sum=totals(runs);
 if(budgetCents<=0||sum.cost==null)return undefined;
 return {limit:budgetCents/100,spent:sum.cost,costRuns:sum.costRuns,runs:sum.runs,exceeded:Math.round(sum.cost*100)>budgetCents};
}
