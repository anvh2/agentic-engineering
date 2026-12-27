// The orchestration card of an approved objective in its Lead's conversation,
// and its compact form in Session Monitor. Both show what the runtime says of
// the objective's issues; nothing here keeps progress, timers or a copy.
import {escapeHTML as esc} from "./primitives";
import {renderChatAvatar} from "./chat-view";
import {agentChatAvatar} from "../services/chat-conversation";

export interface OrchestrationAgent {id:string;name:string;harness:string}
/** OrchestrationIssue is one issue of an objective. Reviewed work passed
 * independent review; integrated says Antra found that exact change in the
 * target branch. Only planned issues are part of the approved work. */
export interface OrchestrationIssue {
 id:string;key:string;title:string;status:string;planned:boolean;dependsOn:string[];waiting:string[];
 assignee?:OrchestrationAgent;reviewer?:OrchestrationAgent;
 phase?:string;cause?:string;reviewed?:boolean;integrated?:boolean;active?:boolean;attemptsLeft?:number;
}
/** FollowUps is where the Lead's follow-ups stand (ADR-024). */
export interface FollowUps {state:string;today:number;cap:number;pending:number;unread?:boolean}
export interface Progress {total:number;done:number;reviewed:number;integrated:number;active:number}
export interface OrchestrationObjective {id:number;key:string;title:string;project:string;stage:string;orchestration:string;planned:boolean;changePending:boolean;blockers:string[];progress:Progress;followUps?:FollowUps}

export type ObjectiveState="DRAFT"|"AWAITING"|"CHANGE"|"BREAKDOWN"|"RUNNING"|"BLOCKED"|"DELIVERY"|"READY"|"PAUSED"|"STOPPED"|"ACCEPTED";
const stateWords:Record<ObjectiveState,string>={DRAFT:"Draft",AWAITING:"Awaiting your approval",CHANGE:"Change awaits approval",BREAKDOWN:"Breaking down",RUNNING:"Running",BLOCKED:"Blocked",DELIVERY:"Delivery review",READY:"Ready to accept",PAUSED:"Paused",STOPPED:"Stopped",ACCEPTED:"Accepted"};
export const objectiveStateLabel=(state:ObjectiveState)=>stateWords[state];

export type IssueTone="done"|"active"|"review"|"waiting"|"blocked"|"idle";
/** issueState is the one word an issue is shown with, and its tone. */
export function issueState(issue:OrchestrationIssue):{label:string;tone:IssueTone}{
 if(issue.status==="DONE")return {label:"Done",tone:"done"};
 if(issue.active)return {label:issue.phase==="IN_REVIEW"?"Revising":"In progress",tone:"active"};
 if(issue.reviewed)return issue.integrated?{label:"Reviewed · integrated",tone:"done"}:{label:"Reviewed · not integrated",tone:"review"};
 if(issue.phase==="IN_REVIEW")return {label:"In review",tone:"review"};
 if(issue.phase==="FAILED")return {label:issue.attemptsLeft===0?"Failed · attempts used":"Failed",tone:"blocked"};
 if(issue.phase==="STOPPED")return {label:"Stopped",tone:"blocked"};
 if(issue.phase==="INTERRUPTED")return {label:"Interrupted",tone:"blocked"};
 if(issue.phase&&["PREPARING","RUNNING","STOPPING","ACCEPTING"].includes(issue.phase))return {label:"In progress",tone:"active"};
 if(issue.waiting.length)return {label:"Waiting",tone:"waiting"};
 if(!issue.assignee||!issue.reviewer)return {label:"Unassigned",tone:"idle"};
 return {label:"To do",tone:"idle"};
}

const finished=(issue:OrchestrationIssue)=>issue.status==="DONE"||Boolean(issue.reviewed);

/** objectiveState derives the one state an objective is shown in, from what
 * the runtime says of it. It is never stored. */
export function objectiveState(o:OrchestrationObjective,all:OrchestrationIssue[]):ObjectiveState{
 if(o.stage==="ACCEPTED")return "ACCEPTED";
 if(o.stage==="DRAFT")return o.planned?"AWAITING":"DRAFT";
 if(o.orchestration==="STOPPED")return "STOPPED";
 if(o.changePending)return "CHANGE";
 if(o.orchestration==="PAUSED")return "PAUSED";
 if(o.stage==="DELIVERY_REVIEW")return o.blockers.length?"DELIVERY":"READY";
 const issues=all.filter(i=>i.planned);
 if(!issues.length)return "BREAKDOWN";
 const stuck=(issue:OrchestrationIssue,seen=new Set<string>()):boolean=>{
  if(seen.has(issue.key))return false;seen.add(issue.key);
  const tone=issueState(issue).tone;
  if(tone==="blocked")return true;
  if(tone!=="waiting")return false;
  const waiting=issue.waiting.map(key=>issues.find(i=>i.key===key)).filter((i):i is OrchestrationIssue=>Boolean(i));
  return waiting.length>0&&waiting.every(dep=>stuck(dep,seen));
 };
 return issues.filter(i=>!finished(i)).every(issue=>stuck(issue))?"BLOCKED":"RUNNING";
}

/** percent is how much of the planned work is done or reviewed. */
export const percent=(p:Progress)=>p.total?Math.round((p.done+p.reviewed)/p.total*100):0;
/** progressText keeps done, reviewed and integrated apart: they are different
 * facts. */
export const progressText=(p:Progress)=>[
 p.done+" of "+p.total+" done",
 p.reviewed?p.reviewed+" reviewed":"",
 p.reviewed>p.integrated?p.reviewed-p.integrated+" not integrated":"",
 p.active?p.active+" active":"",
].filter(Boolean).join(" · ");

/** controls are the Owner's controls for a state: Pause while it runs, Resume
 * when paused or stopped, Stop while there is work to stop. */
export function controls(o:Pick<OrchestrationObjective,"stage"|"orchestration">):("PAUSED"|"RUNNING"|"STOPPED")[]{
 if(o.stage==="DRAFT"||o.stage==="ACCEPTED")return [];
 if(o.orchestration==="STOPPED")return ["RUNNING"];
 if(o.orchestration==="PAUSED")return ["RUNNING","STOPPED"];
 return ["PAUSED","STOPPED"];
}
const controlLabel={PAUSED:"Pause",RUNNING:"Resume",STOPPED:"Stop"} as const;

export function controlButtons(o:OrchestrationObjective,targets=controls(o)):string{
 return targets.map(target=>'<button type="button" class="orchestration-control" data-objective-orchestrate="'+target+'" data-objective-id="'+o.id+'">'+controlLabel[target]+'</button>').join("");
}

/** followUpControl is the Owner's switch for the Lead's follow-up turns,
 * with how many ran today and how many notes wait. */
export function followUpControl(o:OrchestrationObjective):string{
 const f=o.followUps;
 // The switch never just disappears: it says when its state is not known.
 if(!f)return '<button type="button" class="orchestration-follow-ups" disabled>Follow-ups: reading…</button>';
 if(f.unread)return '<small class="orchestration-pending" role="alert">The follow-up state could not be read.</small><button type="button" class="orchestration-follow-ups" data-follow-ups-retry="'+o.id+'">Retry</button>';
 const on=f.state==="ON",held=f.state==="HELD";
 const label=on?"Follow-ups on · "+f.today+" of "+f.cap+" today":held?"Follow-ups held after a provider limit":"Follow-ups off";
 const title=on?"Antra gives the Lead a turn when an issue is reviewed, fails or stops. Click to turn off.":"Turn on: Antra gives the Lead a turn when an issue is reviewed, fails or stops, at most "+f.cap+" a day.";
 return '<button type="button" class="orchestration-follow-ups" data-follow-ups="'+(on?"OFF":"ON")+'" data-objective-id="'+o.id+'" aria-pressed="'+on+'" title="'+esc(title)+'">'+esc(label)+'</button>'+
  (f.pending&&!on?'<small class="orchestration-pending">'+f.pending+' event'+(f.pending===1?"":"s")+' go with your next message</small>':"");
}

/** issueRow is one issue of an objective, which it opens. */
export function issueRow(issue:OrchestrationIssue,project:string):string{
 const state=issueState(issue),who=issue.assignee;
 const avatar=who?renderChatAvatar(agentChatAvatar(who.name,who.harness,undefined,who.id),"chat-avatar"):'<span class="chat-avatar agent orchestration-empty-avatar" aria-hidden="true">·</span>';
 const depends=issue.waiting.length?"waits for "+issue.waiting.join(", "):issue.dependsOn.length?"after "+issue.dependsOn.join(", "):"";
 const meta=[issue.key,who?.name??"Unassigned",issue.reviewer?"review "+issue.reviewer.name:"",depends,issue.planned?"":"not in the approved work"].filter(Boolean).map(esc).join(" · ");
 return '<li><button type="button" class="orchestration-row" data-objective-issue="'+esc(issue.id)+'" data-objective-project="'+esc(project)+'" title="Open '+esc(issue.key)+' in Working">'+avatar+
  '<span class="orchestration-row-text"><span class="orchestration-row-title">'+esc(issue.title||issue.key)+'</span><small>'+meta+'</small></span>'+
  '<span class="orchestration-chip" data-tone="'+state.tone+'">'+esc(state.label)+'</span></button></li>';
}

const footers:Record<ObjectiveState,string>={
 DRAFT:"",AWAITING:"",ACCEPTED:"You accepted the result",
 CHANGE:"A material change awaits your approval · planned issues go on",
 BREAKDOWN:"Chat stays available while the Lead works",RUNNING:"Chat stays available while the team works",
 BLOCKED:"Nothing can progress until a blocked issue is handled",
 DELIVERY:"Every planned issue passed review; the delivery is being verified",
 READY:"The delivery report is ready for you",
 PAUSED:"No new issue starts · running work finishes",STOPPED:"Nothing starts until you resume",
};
const progressBar=(o:OrchestrationObjective)=>'<div class="orchestration-progress" role="progressbar" aria-label="'+esc(o.key)+' work done or reviewed" aria-valuemin="0" aria-valuemax="'+o.progress.total+'" aria-valuenow="'+(o.progress.done+o.progress.reviewed)+'"><span style="width:'+percent(o.progress)+'%"></span></div>';
const openButton=(o:OrchestrationObjective,label:string)=>'<button type="button" class="orchestration-link" data-open-objective="'+o.id+'" data-objective-project="'+esc(o.project)+'">'+esc(label)+'</button>';

/** renderOrchestrationCard is the card under an objective's latest document
 * card in Chat. */
export function renderOrchestrationCard(o:OrchestrationObjective,all:OrchestrationIssue[]):string{
 const state=objectiveState(o,all),issues=all.filter(i=>i.planned);
 if(state==="DRAFT"||state==="AWAITING")return "";
 const body=issues.length?'<ul class="orchestration-list">'+issues.map(i=>issueRow(i,o.project)).join("")+'</ul>':'<p class="orchestration-empty">The Lead is breaking the plan into issues.</p>';
 return '<section class="orchestration-card" data-objective-state="'+state+'" data-orchestration-objective="'+o.id+'" aria-label="Orchestration of '+esc(o.key)+'">'+
  '<header class="orchestration-header"><strong>'+esc(o.key)+'</strong><small>'+esc(progressText(o.progress))+'</small>'+
  '<span class="orchestration-state" data-objective-state="'+state+'">'+esc(stateWords[state])+'</span><span class="plan-card-grow"></span>'+
  openButton(o,state==="READY"?"Review and accept":state==="CHANGE"?"Review the change":"Open objective")+'</header>'+progressBar(o)+
  body+'<footer class="orchestration-footer"><small>'+esc(footers[state])+'</small><span class="plan-card-grow"></span>'+controlButtons(o)+'</footer>'+
  (state==="ACCEPTED"?"":'<div class="orchestration-follow-up-row">'+followUpControl(o)+'</div>')+'</section>';
}

/** renderObjectiveMonitor is an objective's section of Session Monitor. */
export function renderObjectiveMonitor(o:OrchestrationObjective,issues:OrchestrationIssue[]):string{
 const state=objectiveState(o,issues);
 const active=issues.filter(i=>i.planned&&["active","review","blocked"].includes(issueState(i).tone));
 const rows=active.map(i=>'<li><button type="button" class="orchestration-mini" data-objective-issue="'+esc(i.id)+'" data-objective-project="'+esc(o.project)+'"><span>'+esc(i.key)+'</span><small>'+esc(issueState(i).label+(i.assignee?" · "+i.assignee.name:""))+'</small></button></li>').join("");
 const buttons=controlButtons(o);
 return '<section class="orchestration-monitor" data-objective-state="'+state+'" aria-label="Objective '+esc(o.key)+'"><div class="orchestration-monitor-head"><strong>Objective</strong>'+openButton(o,o.key)+'</div>'+
  '<small>'+esc(stateWords[state])+(o.progress.total?' · '+esc(progressText(o.progress)):"")+'</small>'+(o.progress.total?progressBar(o):"")+
  (rows?'<ul class="orchestration-mini-list">'+rows+'</ul>':"")+(buttons?'<div class="orchestration-monitor-controls">'+buttons+'</div>':"")+'</section>';
}
