import {AcceptIssue,AcceptIssueWithDelivery,CommentOnIssue,CompleteIssueManually,IssueConversation,SendConversationMessage,GetIssueExecution,ListIssueExecutions,StartIssue,StopIssue} from "../wailsjs/go/cmd/IssueRuntime";
import {execution as model} from "../wailsjs/go/models";
import {dbId,toExecution,type Execution,type Run} from "./views";
import {EventsOn} from "../wailsjs/runtime/runtime";
import type {AppState} from "../types";
import {issues,loadBoard,saveIssue,type Issue} from "./work-board";
import {initDelivery,loadDelivery} from "./delivery";
import {refreshIssueConversation} from "./issue-conversation";
import {totals} from "./usage-totals";
import {confirmAction} from "./dialogs";

export type {Execution,Run} from "./views";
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
const messageLimit=200;
async function read(source:model.Execution):Promise<Execution>{
 if(!source.project_id||!source.issue_id)return toExecution(source);
 const page=await IssueConversation(source.project_id,source.issue_id,0,0,messageLimit);
 return toExecution(source,page.messages??[]);
}
function store(next:Execution){executions.set(next.issueId,next);}
async function keep(source:model.Execution){store(await read(source));}

const loading=new Set<string>();
const stale=new Set<string>();
export async function refresh(issueId:string){
 if(!nativeRuntime())return;
 if(loading.has(issueId)){stale.add(issueId);return;}
 loading.add(issueId);
 try{
  do{
   stale.delete(issueId);
   const next=await read(await GetIssueExecution(dbId(issueId)));
   const before=executions.get(issueId)?.phase;
   if(next.phase)store(next);else executions.delete(issueId);
   if(before!==next.phase)await loadBoard();
   publish();
   refreshIssueConversation(issueId,publish);
  }while(stale.has(issueId));
 }catch(e){tell(issueId,String(e));}
 finally{loading.delete(issueId);}
}

/** reloadBoard reads the issues again after something outside them changed. */
export async function reloadBoard(){
 try{await loadBoard();publish();}catch(e){console.error("ListWorkingIssues",e);}
}

let initialized=false;
export function initIssueRuntime(changed:()=>void){
 if(initialized||!nativeRuntime())return;
 initialized=true;
 initDelivery();
 subscribe(changed);
 EventsOn("issue-execution",(issueId:number)=>{void refresh(String(issueId))});
 void ListIssueExecutions().then(async list=>{
  for(const item of list??[])await keep(item);
  publish();
 }).catch(e=>console.error("ListIssueExecutions",e));
}

/** "continue" keeps the worktrees and the change with the agents the issue has now; "fresh" replaces both. */
export type StartMode="retry"|"continue"|"fresh";
export async function startIssue(issueId:string,state:AppState,mode:StartMode="retry"){
 const issue=issues().find(x=>x.id===issueId);
 if(!issue)return;
 notices.delete(issueId);
 try{
  if(!nativeRuntime())throw new Error(needsDesktop);
  const project=state.projects.find(p=>p.id===issue.project);
  if(!project)throw new Error("The issue's project no longer exists.");
  await keep(await StartIssue(model.StartRequest.createFrom({issue_id:dbId(issue.id),key:crypto.randomUUID(),fresh:mode==="fresh",continue:mode==="continue"})));
  await loadBoard();
  publish();
 }catch(e){tell(issueId,String(e));}
}

export async function moveIssue(issueId:string,next:Issue["status"],state:AppState){
 const issue=issues().find(x=>x.id===issueId);
 if(!issue||issue.status===next){publish();return;}
 const current=executions.get(issueId);
 const agentWork=assigned(issue.assignee)||assigned(issue.reviewer);
 if(next==="DONE"){notices.delete(issueId);completion=issueId;publish();return;}
 if(current?.active)return tell(issueId,"Stop the execution before moving this issue.");
 if(issue.status==="DONE"&&next==="TODO"){await reopenIssue(issueId);return;}
 if(next==="IN_REVIEW")return tell(issueId,"In Review is set by the runtime after implementation and independent review.");
 if(current?.phase==="IN_REVIEW")return tell(issueId,"This result waits for you: Accept it, @mention an agent to request changes, or Stop it.");
 notices.delete(issueId);
 if(next==="IN_PROGRESS"&&agentWork){
  // A drag or a status pick is easy to make by accident, and this starts the
  // assigned agents on the repository, which uses Claude or Codex budget.
  if(!await confirmAction("Start execution of "+issue.issueKey+"? The assigned agents will work on its repository and use Claude or Codex usage.","Start"))return publish();
  void startIssue(issueId,state);return;
 }
 try{await saveIssue({...issue,status:next});publish();}catch(error){console.error("Send issue message",error);
  tell(issueId,error instanceof TypeError?"Unable to send message. Restart the app and retry.":String(error));}
}

let completion="";
let cancelled=0;
export const completionRequest=()=>completion;
export const completionCancellations=()=>cancelled;
export function cancelCompletion(){completion="";cancelled++;publish();}

const stopPollMs=500,stopWaitMs=120_000;
async function stopped(issueId:string){
 for(const deadline=Date.now()+stopWaitMs;Date.now()<deadline;await new Promise(r=>setTimeout(r,stopPollMs))){
  const next=await read(await GetIssueExecution(dbId(issueId)));
  if(next.phase)store(next);
  publish();
  if(!next.active)return;
 }
 throw new Error("The execution is still stopping. Wait until it has stopped, then move the issue to Done again.");
}

export async function completeManually(issueId:string,reason:string,progress:(text:string)=>void=()=>{}):Promise<string>{
 if(!issues().some(x=>x.id===issueId))return "The issue no longer exists.";
 try{
  if(executions.get(issueId)?.active){
   progress("Stopping the execution…");
   await keep(await StopIssue(dbId(issueId)));
   publish();
   await stopped(issueId);
   await loadBoard();
  }
  const issue=issues().find(x=>x.id===issueId);
  if(!issue)return "The issue no longer exists.";
  progress("Moving to Done…");
  await CompleteIssueManually(dbId(issueId),issue.revision,reason);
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
 try{await keep(await StopIssue(dbId(issueId)));await loadBoard();publish();}catch(e){tell(issueId,String(e));}
}

export async function acceptIssue(issueId:string,note:string){
 notices.delete(issueId);
 try{await keep(await AcceptIssue(dbId(issueId),note));await loadBoard();publish();}
 catch(e){tell(issueId,String(e));await refresh(issueId);}
}

export interface DeliveryDecision {policy:string;planRevision:string;remoteAuthorized:boolean}
export async function acceptIssueWithDelivery(issueId:string,note:string,decision:DeliveryDecision):Promise<boolean>{
 notices.delete(issueId);
 try{
  await keep(await AcceptIssueWithDelivery(dbId(issueId),note,model.DeliveryChoice.createFrom({policy:decision.policy,plan_revision:decision.planRevision,remote_authorized:decision.remoteAuthorized})));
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
  const result=target?await SendConversationMessage(dbId(issueId),requestId,body.trim(),target.attempt,target.agentIds.map(dbId)):await CommentOnIssue(dbId(issueId),requestId,body.trim());
  await loadBoard();
  await refresh(issueId);
  tell(issueId,deliveries[result.disposition]??result.disposition);
  return true;
 }catch(error){
  await loadBoard().catch(refreshError=>console.error("Reload Working comments",refreshError));
  tell(issueId,String(error));
  return false;
 }
}

export {cacheShare,cumulativeNote,money,nonCacheReadTokens,reportedContextWindow,tokens,totals,type Totals} from "./usage-totals";

export interface Budget {limit:number;spent:number;costRuns:number;runs:number;exceeded:boolean}
export function budgetStatus(runs:Run[],budgetCents:number):Budget|undefined{
 const sum=totals(runs);
 if(budgetCents<=0||sum.cost==null)return undefined;
 return {limit:budgetCents/100,spent:sum.cost,costRuns:sum.costRuns,runs:sum.runs,exceeded:Math.round(sum.cost*100)>budgetCents};
}
