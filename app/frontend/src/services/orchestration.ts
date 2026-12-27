// The orchestration view of an objective, for its card in Chat, Session
// Monitor and the Overview: what the runtime says of its issues, with the
// team's names and what only the live execution knows.
import type {AppState} from "../types";
import {objectiveDetail,objectiveList,planOf,type Objective,type ObjectiveSummary} from "./objectives";
import {execution} from "./issue-runtime";
import {profiles} from "./agent-chat";
import {followUpUnread,objectiveFollowUp} from "./follow-ups";
import type {OrchestrationAgent,OrchestrationIssue,OrchestrationObjective} from "../components/orchestration-card";

const projectsOf=(state:AppState,project:string)=>project==="all"?state.projects.map(p=>p.id):[project];
const primaryIn=(rows:ObjectiveSummary[]|undefined,conversationId:string)=>(rows??[]).filter(o=>conversationId&&String(o.conversation_id??"")===conversationId);

/** objectivesIn are the objectives whose primary conversation this is, as far
 * as they are read. Their notes, follow-ups and orchestration belong here; a
 * document only shown here belongs to its own objective. */
export const objectivesIn=(state:AppState,project:string,conversationId:string):ObjectiveSummary[]=>
 projectsOf(state,project).flatMap(id=>primaryIn(objectiveList(id).value,conversationId));

/** primaryObjectives are the same, once they are read. */
export async function primaryObjectives(state:AppState,project:string,conversationId:string):Promise<ObjectiveSummary[]>{
 const found=await Promise.all(projectsOf(state,project).map(async id=>{const entry=objectiveList(id);await entry.loading;return primaryIn(entry.value,conversationId);}));
 return found.flat();
}

export interface OrchestrationView {objective:OrchestrationObjective;issues:OrchestrationIssue[]}

export function orchestrationView(state:AppState,o:Objective):OrchestrationView{
 const team=profiles(state);
 const agent=(id:number|undefined|null):OrchestrationAgent|undefined=>{const a=id?team.find(p=>p.id===String(id)):undefined;return a?{id:a.id,name:a.name,harness:a.harness}:undefined};
 const f=objectiveFollowUp(o.id);
 return {
  objective:{
   id:o.id,key:o.key,title:o.title,project:String(o.project_id),stage:o.stage,orchestration:o.orchestration,
   planned:Boolean(planOf(o)),changePending:o.change_pending,blockers:o.blockers??[],progress:o.progress,
   followUps:followUpUnread(o.id)?{unread:true,state:"",today:0,cap:0,pending:0}:f?{state:f.state,today:f.today,cap:f.cap,pending:f.notes?.length??0}:undefined,
  },
  issues:(o.issues??[]).map(i=>{
   const run=execution(String(i.id));
   return {
    id:String(i.id),key:i.key,title:i.title,status:i.status,planned:i.planned,dependsOn:i.depends_on??[],waiting:i.waiting??[],
    assignee:agent(i.assignee_id),reviewer:agent(i.reviewer_id),phase:i.phase||undefined,cause:i.cause||undefined,
    reviewed:i.reviewed,integrated:i.integrated,active:run?.active,attemptsLeft:run?.attemptsLeft,
   };
  }),
 };
}

export function orchestrationOf(state:AppState,id:number):OrchestrationView|undefined{
 const o=objectiveDetail(id).value;
 return o?orchestrationView(state,o):undefined;
}
