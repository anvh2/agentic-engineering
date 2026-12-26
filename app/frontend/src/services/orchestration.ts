// Joins a plan's issues with the Working Board records, the current
// executions and the team, for the orchestration card and Session Monitor.
// Everything comes from stores the frontend already keeps up to date.
import type {AppState} from "../types";
import {planDocument,type ShownRevision} from "./documents";
import {issues} from "./work-board";
import {execution} from "./issue-runtime";
import {profiles} from "./agent-chat";
import {followUpUnread,planFollowUp} from "./follow-ups";
import type {OrchestrationAgent,OrchestrationIssue,OrchestrationPlan} from "../components/orchestration-card";

/** homedPlans are the plans whose home is this conversation, each once. Their
 * notes, follow-ups and orchestration belong here; a plan only shown here
 * belongs to its own home. */
export function homedPlans(shown:ShownRevision[],conversationId:string):ShownRevision[]{
 return [...new Map(shown.filter(s=>s.type==="PLAN"&&String(s.conversation_id)===conversationId).map(s=>[s.id,s])).values()];
}

export function orchestrationOf(state:AppState,planId:number):{plan:OrchestrationPlan;issues:OrchestrationIssue[]}|undefined{
 const doc=planDocument(planId);
 if(!doc)return undefined;
 const team=profiles(state);
 const agent=(id:string|undefined):OrchestrationAgent|undefined=>{const a=team.find(p=>p.id===id);return a?{id:a.id,name:a.name,harness:a.harness}:undefined};
 const board=issues();
 const f=planFollowUp(planId);
 const plan:OrchestrationPlan={id:doc.id,key:doc.key,title:doc.title,project:String(doc.project_id),revision:doc.revision,approvedRevision:doc.approved_revision,orchestration:doc.orchestration,
  followUps:followUpUnread(planId)?{unread:true,state:"",today:0,cap:0,pending:0}:f?{state:f.state,today:f.today,cap:f.cap,pending:f.notes?.length??0}:undefined};
 return {plan,issues:(doc.issues??[]).map(linked=>{
  const id=String(linked.id),record=board.find(i=>i.id===id),run=execution(id);
  return {
   id,key:linked.key,title:linked.title||record?.title||linked.key,status:record?.status??linked.status,dependsOn:linked.depends_on??[],
   assignee:agent(record?.assignee),reviewer:agent(record?.reviewer),
   phase:run?.phase||undefined,active:run?.active,cause:run?.cause||undefined,attemptsLeft:run?.attemptsLeft,reviewRounds:run?.reviewRounds,
   verdict:run?.approvedReview?"APPROVED":undefined,
  };
 })};
}
