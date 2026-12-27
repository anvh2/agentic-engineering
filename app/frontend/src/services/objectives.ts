// Objectives: the typed adapter over the ProjectObjectives binding and the one
// cache of them, shared by the Objectives page, the Working Board, Documents
// and Chat. The runtime derives stage, progress and blockers on every read;
// nothing here computes or stores them again.
import {AcceptObjective,ApproveObjective,CreateObjective,GetObjective,ListObjectives,ObjectiveConversationOptions,OrchestrateObjective,SetDocumentObjective,SetIssueObjective,SetObjectiveConversation,UpdateObjective} from "../wailsjs/go/cmd/ProjectObjectives";
import {PlanEvidence} from "../wailsjs/go/cmd/ProjectDocuments";
import {document as documentapi,objective as api} from "../wailsjs/go/models";
import {EventsOn} from "../wailsjs/runtime/runtime";

export type ObjectiveSummary=api.Summary;
export type Objective=api.Objective;
export type ObjectiveIssue=api.Issue;
export type ObjectiveDocument=api.Document;
export type Evidence=documentapi.Evidence;
export type ConversationOptions=api.ConversationOptions;
export type Orchestration="RUNNING"|"PAUSED"|"STOPPED";

const hasBackend=()=>Boolean((window as unknown as {go?:{cmd?:{ProjectObjectives?:unknown}}}).go?.cmd?.ProjectObjectives);

interface Entry<T>{value?:T;loaded:boolean;stale:boolean;error:string;loading?:Promise<void>}
const lists=new Map<string,Entry<ObjectiveSummary[]>>();
const details=new Map<number,Entry<Objective>>();
const evidence=new Map<number,Entry<Evidence[]>>();
const listeners=new Set<()=>void>();
let version=0;
const changed=()=>{version++;listeners.forEach(listener=>listener());};
export function subscribeObjectives(listener:()=>void){listeners.add(listener);return()=>{listeners.delete(listener)};}
export const objectivesVersion=()=>version;

const fresh=<T>():Entry<T>=>({loaded:false,stale:true,error:""});
// A change during a read marks the entry stale again, so it is read once more.
function read<T>(entry:Entry<T>,get:()=>Promise<T>):Promise<void>{
 if(entry.loading){entry.stale=true;return entry.loading;}
 entry.stale=false;
 entry.loading=get().then(value=>{entry.value=value;entry.error="";}).catch(error=>{entry.error=reasonOf(error);})
  .finally(()=>{entry.loading=undefined;entry.loaded=true;if(entry.stale)void read(entry,get);else changed();});
 return entry.loading;
}
const readList=(project:string,entry:Entry<ObjectiveSummary[]>)=>read(entry,()=>ListObjectives(Number(project)).then(rows=>rows??[]));
const readEvidence=(plan:number,entry:Entry<Evidence[]>)=>read(entry,()=>PlanEvidence(plan).then(rows=>rows??[]));
const readDetail=(id:number,entry:Entry<Objective>)=>read(entry,()=>GetObjective(id));

/** objectiveList is what is known of a project's objectives; the first call
 * for a project starts reading them. */
export function objectiveList(project:string):Entry<ObjectiveSummary[]>{
 let entry=lists.get(project);
 if(!entry){entry=fresh();lists.set(project,entry);}
 if(entry.stale&&!entry.loading&&/^\d+$/.test(project)&&hasBackend())void readList(project,entry);
 return entry;
}
export const objectivesOf=(project:string):ObjectiveSummary[]=>objectiveList(project).value??[];
export const objectiveOf=(project:string,id:string|number):ObjectiveSummary|undefined=>id?objectivesOf(project).find(o=>String(o.id)===String(id)):undefined;

/** objectiveDetail is what is known of one objective with all it owns. */
export function objectiveDetail(id:number):Entry<Objective>{
 let entry=details.get(id);
 if(!entry){entry=fresh();details.set(id,entry);}
 if(entry.stale&&!entry.loading&&id&&hasBackend())void readDetail(id,entry);
 return entry;
}

/** planEvidence is what is known of the evidence recorded for a plan, oldest
 * first. */
export function planEvidence(plan:number):Entry<Evidence[]>{
 let entry=evidence.get(plan);
 if(!entry){entry=fresh();evidence.set(plan,entry);}
 if(entry.stale&&!entry.loading&&plan&&hasBackend())void readEvidence(plan,entry);
 return entry;
}

/** reloadObjectives reads everything shown so far again. */
export function reloadObjectives(){
 if(!hasBackend())return;
 for(const [project,entry] of lists)void readList(project,entry);
 for(const [id,entry] of details)void readDetail(id,entry);
 for(const [plan,entry] of evidence)void readEvidence(plan,entry);
}

let watching=false;
/** watchObjectives reads again when an objective, a document or an issue
 * changes. grouped runs after an objective changed: its issues may have. */
export function watchObjectives(grouped:()=>void){
 if(watching||!hasBackend())return;
 watching=true;
 EventsOn("project-objectives",()=>{reloadObjectives();grouped();});
 EventsOn("project-documents",reloadObjectives);
 EventsOn("issue-execution",reloadObjectives);
}

// A write returns the stored objective, which is shown at once.
async function keep(write:Promise<Objective>):Promise<Objective>{
 const saved=await write;
 const entry=details.get(saved.id)??fresh<Objective>();
 details.set(saved.id,entry);
 entry.value=saved;entry.loaded=true;entry.error="";
 for(const [project,list] of lists)void readList(project,list);
 changed();
 return saved;
}

export const createObjective=(project:number,title:string,description:string,scope:string)=>keep(CreateObjective(project,title,description,scope));
export const updateObjective=(o:Objective,title:string,description:string,scope:string)=>keep(UpdateObjective(o.id,o.version,title,description,scope));
export const orchestrateObjective=(id:number,state:Orchestration)=>keep(OrchestrateObjective(id,state));
export const moveConversation=(o:Objective,conversation:number,agent:number)=>keep(SetObjectiveConversation(o.id,o.version,conversation,agent));
export const conversationOptions=(id:number)=>ObjectiveConversationOptions(id);
export const setIssueObjective=async(issue:number,objective:number)=>{await SetIssueObjective(issue,objective);reloadObjectives();};
export const setDocumentObjective=async(document:number,objective:number)=>{await SetDocumentObjective(document,objective);reloadObjectives();};

/** approvable are the documents the Owner approves with an objective; reports
 * and retrospectives describe the work afterwards. */
export const approvable=(o:Objective):ObjectiveDocument[]=>(o.documents??[]).filter(d=>d.type!=="REPORT"&&d.type!=="RETROSPECTIVE");
export const planOf=(o:Objective):ObjectiveDocument|undefined=>(o.documents??[]).find(d=>d.type==="PLAN");
export const reportOf=(o:Objective):ObjectiveDocument|undefined=>(o.documents??[]).filter(d=>d.type==="REPORT").sort((a,b)=>b.id-a.id)[0];
/** needsApproval says a plan, or a material change of what was approved,
 * waits for the Owner. */
export const needsApproval=(o:ObjectiveSummary):boolean=>o.stage!=="ACCEPTED"&&(o.stage==="DRAFT"?Boolean(o.plan):o.change_pending);

/** ownerAsk is what an objective asks of the Owner now; empty when nothing
 * waits for them. */
export const ownerAsk=(o:ObjectiveSummary):string=>needsApproval(o)?(o.approval_id?"A change awaits your approval":"Awaiting your approval"):
 o.stage==="DELIVERY_REVIEW"&&o.ready?"Ready for you to accept":"";
/** byAttention orders objectives as the Owner works through them: what waits
 * for them, what goes on, then what is accepted. */
export function byAttention(rows:ObjectiveSummary[]):ObjectiveSummary[]{
 const rank=(o:ObjectiveSummary)=>ownerAsk(o)?0:o.stage==="ACCEPTED"?2:1;
 return [...rows].sort((a,b)=>rank(a)-rank(b));
}

/** approveObjective approves exactly the objective and the revisions shown;
 * the runtime refuses when any of them changed since. */
export const approveObjective=(o:Objective)=>keep(ApproveObjective(api.Approve.createFrom({
 objective_id:o.id,version:o.version,documents:approvable(o).map(d=>({document_id:d.id,revision:d.revision})),
})));

/** acceptance is what an acceptance covers: the report and the review of each
 * planned issue. */
export const acceptance=(o:Objective)=>{
 const report=reportOf(o);
 return {
  report:{document_id:report?.id??0,revision:report?.revision??0},
  issues:(o.issues??[]).filter(i=>i.planned).map(i=>({issue_id:i.id,execution_id:i.execution_id??0,review:i.review??""})),
 };
};
/** acceptObjective accepts exactly the report and the reviews shown. */
export const acceptObjective=(o:Objective,note:string)=>keep(AcceptObjective(api.Accept.createFrom({objective_id:o.id,note,...acceptance(o)})));

export const stageLabel=(stage:string)=>({DRAFT:"Draft",APPROVED:"Approved",IN_PROGRESS:"In progress",DELIVERY_REVIEW:"Delivery review",ACCEPTED:"Accepted"} as Record<string,string>)[stage]||stage;

/** reasonOf is the public text of a refused write, which says what to do. */
export const reasonOf=(error:unknown)=>String(error instanceof Error?error.message:error).replace(/^Error:\s*/,"");

/** kickoffText is what the Owner's approval asks the Lead, in the objective's
 * primary conversation. */
export function kickoffText(o:Objective):string{
 const revisions=approvable(o).map(d=>d.key+" revision "+d.revision).join(", ");
 if((o.issues??[]).some(i=>i.planned))return "I approved the change of "+o.key+" ("+revisions+"). Bring its issues in line with it and go on; `antra objective status "+o.key+"` shows where they stand.";
 return "I approved "+o.key+" ("+revisions+"). Break it into issues with `antra issue create --objective "+o.key+"` (dependencies with --depends-on) and "+
  "assign each a developer and a different reviewer from the team (`antra agent list`). Antra starts each issue when its dependencies are reviewed and integrated, and tells you here "+
  "when one is reviewed, fails or stops. Make routine, reversible decisions yourself and say what you chose; ask me only for what is mine to decide. "+
  "A change of scope needs my approval first.";
}
