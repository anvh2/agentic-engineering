// The orchestration card of an approved plan in the Lead's conversation, and
// its compact form in Session Monitor. Both render the plan's real issues and
// executions; nothing here keeps progress, timers or a copy of the plan.
import {escapeHTML as esc} from "./primitives";
import {renderChatAvatar} from "./chat-view";
import {agentChatAvatar} from "../services/chat-conversation";

export interface OrchestrationAgent {id:string;name:string;harness:string}
/** OrchestrationIssue is one plan issue joined with its board record and
 * current execution, as the frontend already holds them. */
export interface OrchestrationIssue {
 id:string;key:string;title:string;status:string;dependsOn:string[];
 assignee?:OrchestrationAgent;reviewer?:OrchestrationAgent;
 phase?:string;active?:boolean;verdict?:string;cause?:string;attemptsLeft?:number;reviewRounds?:number;
}
/** PlanFollowUps is where the plan's Lead follow-ups stand (ADR-024). */
export interface PlanFollowUps {state:string;today:number;cap:number;pending:number;unread?:boolean}
export interface OrchestrationPlan {id:number;key:string;title:string;project:string;revision:number;approvedRevision:number;orchestration:string;followUps?:PlanFollowUps}

export type PlanState="AWAITING"|"REVISION"|"BREAKDOWN"|"RUNNING"|"ACCEPTANCE"|"BLOCKED"|"PAUSED"|"STOPPED"|"COMPLETED";
const planWords:Record<PlanState,string>={AWAITING:"Awaiting approval",REVISION:"Revision awaits approval",BREAKDOWN:"Breaking down",RUNNING:"Running",ACCEPTANCE:"Awaiting your acceptance",BLOCKED:"Blocked",PAUSED:"Paused",STOPPED:"Stopped",COMPLETED:"Completed"};
export const planStateLabel=(state:PlanState)=>planWords[state];

export type IssueTone="done"|"active"|"review"|"waiting"|"blocked"|"idle";
/** issueState is the one word a plan issue is shown with, and its tone. */
export function issueState(issue:OrchestrationIssue):{label:string;tone:IssueTone}{
 if(issue.status==="DONE")return {label:"Done",tone:"done"};
 if(issue.active)return {label:issue.phase==="IN_REVIEW"?"Revising":"In progress",tone:"active"};
 switch(issue.phase){
  case "IN_REVIEW":return issue.verdict==="APPROVED"?{label:"Ready to accept",tone:"review"}:{label:"In review",tone:"review"};
  case "FAILED":return {label:issue.attemptsLeft===0?"Failed · attempts used":"Failed",tone:"blocked"};
  case "STOPPED":return {label:"Stopped",tone:"blocked"};
  case "INTERRUPTED":return {label:"Interrupted",tone:"blocked"};
  case "PREPARING":case "RUNNING":case "STOPPING":case "ACCEPTING":return {label:"In progress",tone:"active"};
 }
 if(!issue.assignee||!issue.reviewer)return {label:"Unassigned",tone:"idle"};
 return {label:"To do",tone:"idle"};
}

/** waitingFor lists the dependencies of an issue that are not done. */
export function waitingFor(issue:OrchestrationIssue,issues:OrchestrationIssue[]):string[]{
 return issue.dependsOn.filter(key=>issues.find(i=>i.key===key)?.status!=="DONE");
}

/** planState derives where a plan stands from its approval, orchestration
 * and issues. It is never stored. */
export function planState(plan:OrchestrationPlan,issues:OrchestrationIssue[]):PlanState{
 if(!plan.approvedRevision)return "AWAITING";
 if(plan.orchestration==="STOPPED")return "STOPPED";
 if(plan.orchestration==="PAUSED")return "PAUSED";
 if(issues.length&&issues.every(i=>i.status==="DONE"))return "COMPLETED";
 if(plan.revision>plan.approvedRevision)return "REVISION";
 if(!issues.length)return "BREAKDOWN";
 const open=issues.filter(i=>i.status!=="DONE");
 // Every open issue passed review and waits only for the Director.
 if(open.every(i=>!i.active&&i.phase==="IN_REVIEW"&&i.verdict==="APPROVED"))return "ACCEPTANCE";
 const stuck=(issue:OrchestrationIssue,seen=new Set<string>()):boolean=>{
  if(seen.has(issue.key))return false;seen.add(issue.key);
  const tone=issueState(issue).tone;
  if(tone==="blocked")return true;
  if(tone!=="idle")return false;
  const waiting=waitingFor(issue,issues).map(key=>issues.find(i=>i.key===key)).filter((i):i is OrchestrationIssue=>Boolean(i));
  return waiting.length>0&&waiting.every(dep=>stuck(dep,seen));
 };
 return open.every(issue=>stuck(issue))?"BLOCKED":"RUNNING";
}

const readyToAccept=(i:OrchestrationIssue)=>i.status!=="DONE"&&!i.active&&i.phase==="IN_REVIEW"&&i.verdict==="APPROVED";
export function progress(issues:OrchestrationIssue[]){
 const done=issues.filter(i=>i.status==="DONE").length,ready=issues.filter(readyToAccept).length;
 const active=issues.filter(i=>{const t=issueState(i).tone;return (t==="active"||t==="review")&&!readyToAccept(i)}).length;
 return {done,active,ready,total:issues.length,percent:issues.length?Math.round(done/issues.length*100):0};
}
const counts=(p:{done:number;total:number;active:number;ready:number})=>p.done+'/'+p.total+' complete'+(p.active?' · '+p.active+' active':'')+(p.ready?' · '+p.ready+' ready to accept':'');

/** controls are the Owner's plan controls for a state: Pause while it runs,
 * Resume when paused or stopped, Stop while there is work to stop. */
export function controls(state:PlanState):("PAUSED"|"RUNNING"|"STOPPED")[]{
 switch(state){
  case "RUNNING":case "BLOCKED":case "BREAKDOWN":case "REVISION":case "ACCEPTANCE":return ["PAUSED","STOPPED"];
  case "PAUSED":return ["RUNNING","STOPPED"];
  case "STOPPED":return ["RUNNING"];
  default:return [];
 }
}
const controlLabel={PAUSED:"Pause",RUNNING:"Resume",STOPPED:"Stop"} as const;

function controlButtons(plan:OrchestrationPlan,state:PlanState):string{
 return controls(state).map(target=>'<button type="button" class="orchestration-control" data-plan-orchestrate="'+target+'" data-plan-id="'+plan.id+'" data-plan-key="'+esc(plan.key)+'">'+controlLabel[target]+'</button>').join("");
}

/** followUpControl is the Owner's switch for the Lead's follow-up turns,
 * with how many ran today and how many notes wait. */
export function followUpControl(plan:OrchestrationPlan):string{
 const f=plan.followUps;
 // The switch never just disappears: it says when its state is not known.
 if(!f)return '<button type="button" class="orchestration-follow-ups" disabled>Follow-ups: reading…</button>';
 if(f.unread)return '<small class="orchestration-pending" role="alert">The follow-up state could not be read.</small><button type="button" class="orchestration-follow-ups" data-plan-follow-ups-retry="'+plan.id+'">Retry</button>';
 const on=f.state==="ON",held=f.state==="HELD";
 const label=on?"Follow-ups on · "+f.today+" of "+f.cap+" today":held?"Follow-ups held after a provider limit":"Follow-ups off";
 const title=on?"Antra gives the Lead a turn when an issue is reviewed, accepted, fails or stops. Click to turn off.":"Turn on: Antra gives the Lead a turn when an issue is reviewed, accepted, fails or stops, at most "+f.cap+" a day.";
 return '<button type="button" class="orchestration-follow-ups" data-plan-follow-ups="'+(on?"OFF":"ON")+'" data-plan-id="'+plan.id+'" aria-pressed="'+on+'" title="'+esc(title)+'">'+esc(label)+'</button>'+
  (f.pending&&!on?'<small class="orchestration-pending">'+f.pending+' event'+(f.pending===1?"":"s")+' go with your next message</small>':"");
}

function row(issue:OrchestrationIssue,issues:OrchestrationIssue[],project:string):string{
 const state=issueState(issue),waiting=state.tone==="idle"?waitingFor(issue,issues):[];
 const who=issue.assignee;
 const avatar=who?renderChatAvatar(agentChatAvatar(who.name,who.harness,undefined,who.id),"chat-avatar"):'<span class="chat-avatar agent orchestration-empty-avatar" aria-hidden="true">·</span>';
 const meta=[issue.key,who?.name??"Unassigned",issue.reviewer?"review "+issue.reviewer.name:"",waiting.length?"waits for "+waiting.join(", "):""].filter(Boolean).map(esc).join(" · ");
 const label=waiting.length?"Waiting":state.label;
 return '<li><button type="button" class="orchestration-row" data-plan-issue="'+esc(issue.id)+'" data-plan-issue-project="'+esc(project)+'" title="Open '+esc(issue.key)+' in Working">'+avatar+
  '<span class="orchestration-row-text"><span class="orchestration-row-title">'+esc(issue.title||issue.key)+'</span><small>'+meta+'</small></span>'+
  '<span class="orchestration-chip" data-tone="'+(waiting.length?"waiting":state.tone)+'">'+esc(label)+'</span></button></li>';
}

/** renderOrchestrationCard is the card under a plan's latest card in Chat. */
export function renderOrchestrationCard(plan:OrchestrationPlan,issues:OrchestrationIssue[]):string{
 const state=planState(plan,issues),p=progress(issues);
 if(state==="AWAITING")return "";
 const body=issues.length?'<ul class="orchestration-list">'+issues.map(i=>row(i,issues,plan.project)).join("")+'</ul>':
  '<p class="orchestration-empty">'+(state==="BREAKDOWN"?"The Lead is breaking the plan into issues.":"No issues yet.")+'</p>';
 const footer=state==="REVISION"?"Revision "+plan.revision+" awaits your approval · existing issues go on":state==="COMPLETED"?"Every issue is done":state==="ACCEPTANCE"?"Every open issue passed review; accept them in Working":state==="BLOCKED"?"Nothing can progress until a blocked issue is handled":state==="PAUSED"?"No new issue starts · running work finishes":state==="STOPPED"?"Nothing starts until you resume":"Chat stays available while the team works";
 return '<section class="orchestration-card" data-plan-state="'+state+'" data-orchestration-plan="'+plan.id+'" aria-label="Orchestration of '+esc(plan.key)+'">'+
  '<header class="orchestration-header"><strong>Orchestration</strong><small>'+esc(counts(p))+'</small>'+
  '<span class="orchestration-state" data-plan-state="'+state+'">'+esc(planWords[state])+'</span><span class="plan-card-grow"></span>'+
  '<button type="button" class="orchestration-link" data-plan-working="'+esc(plan.project)+'">Working</button></header>'+
  '<div class="orchestration-progress" role="progressbar" aria-label="'+esc(plan.key)+' issues done" aria-valuemin="0" aria-valuemax="'+p.total+'" aria-valuenow="'+p.done+'"><span style="width:'+p.percent+'%"></span></div>'+
  body+'<footer class="orchestration-footer"><small>'+esc(footer)+'</small><span class="plan-card-grow"></span>'+controlButtons(plan,state)+'</footer>'+
  (p.total&&p.done===p.total?"":'<div class="orchestration-follow-up-row">'+followUpControl(plan)+'</div>')+'</section>';
}

/** renderPlanMonitor is the plan section of Session Monitor. */
export function renderPlanMonitor(plan:OrchestrationPlan,issues:OrchestrationIssue[]):string{
 const state=planState(plan,issues),p=progress(issues);
 const active=issues.filter(i=>{const t=issueState(i).tone;return t==="active"||t==="review"||t==="blocked"});
 const rows=active.map(i=>'<li><button type="button" class="orchestration-mini" data-plan-issue="'+esc(i.id)+'" data-plan-issue-project="'+esc(plan.project)+'"><span>'+esc(i.key)+'</span><small>'+esc(issueState(i).label+(i.assignee?" · "+i.assignee.name:""))+'</small></button></li>').join("");
 return '<section class="orchestration-monitor" data-plan-state="'+state+'" aria-label="Plan '+esc(plan.key)+'"><div class="orchestration-monitor-head"><strong>Plan</strong><button type="button" class="orchestration-link" data-open-plan="'+plan.id+'" data-plan-project="'+esc(plan.project)+'">'+esc(plan.key)+'</button></div>'+
  '<small>'+esc(planWords[state])+' · '+p.done+' of '+p.total+' done'+(p.active?' · '+p.active+' active':'')+(p.ready?' · '+p.ready+' to accept':'')+'</small>'+
  '<div class="orchestration-progress"><span style="width:'+p.percent+'%"></span></div>'+
  (rows?'<ul class="orchestration-mini-list">'+rows+'</ul>':"")+
  (controls(state).length?'<div class="orchestration-monitor-controls">'+controlButtons(plan,state)+'</div>':"")+'</section>';
}
