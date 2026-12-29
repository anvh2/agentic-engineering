// The Owner's controls of an objective, wherever they are shown: the cards in
// Chat, Session Monitor and the Overview. One handler, so a control does the
// same everywhere. A change is shown when the objective store announces it.
import {escapeHTML as esc} from "./primitives";
import {navigateProductivity} from "../daily/navigation";
import {retryFollowUp,setFollowUps} from "../services/follow-ups";
import {approvable,approveObjective,kickoffText,objectiveDetail,orchestrateObjective,reasonOf,reloadObjectives,type Objective,type Orchestration} from "../services/objectives";

/** SendToLead gives the Lead a message in a conversation, by its id; the
 * Owner's screen stays where it is. */
export type SendToLead=(agent:string,project:string,conversation:string,text:string)=>void;

/** snapshotOf names exactly what an approval covers, so a click approves what
 * was on screen and nothing newer. */
export const snapshotOf=(o:Objective)=>[o.version,...approvable(o).map(d=>d.id+"."+d.revision)].join(":");

export function approveButton(o:Objective):string{
 return '<button type="button" class="primary plan-card-approve" data-objective-approve="'+o.id+'" data-objective-snapshot="'+esc(snapshotOf(o))+'">'+(o.approval_id?"Approve the change":"Approve objective")+'</button>';
}

/** approveAndStart approves what was shown and asks the Lead, in the primary
 * conversation, to go on. */
async function approveAndStart(id:number,snapshot:string,send:SendToLead){
 const shown=objectiveDetail(id).value;
 if(!shown||snapshotOf(shown)!==snapshot)throw new Error("The objective changed since it was shown. Review it again before approving.");
 const o=await approveObjective(shown),c=o.conversation;
 if(c?.id)send(String(c.agent_id),c.project_id?String(c.project_id):"all",String(c.id),kickoffText(o));
}

const scopes=".plan-card,.orchestration-card,.orchestration-monitor,.objective-decision,.docs-head,.docs-section";
function fail(el:HTMLElement,error:unknown){
 const section=el.closest(scopes);
 section?.querySelector(".objective-error")?.remove();
 section?.insertAdjacentHTML("beforeend",'<div class="objective-error plan-card-error" role="alert">'+esc(reasonOf(error))+'</div>');
}
/** act runs a change from a button, which stays off until it ends. */
function act(el:HTMLElement,change:()=>Promise<unknown>){
 el.setAttribute("disabled","");
 change().catch(error=>{el.removeAttribute("disabled");fail(el,error);});
}

// A Stop asks once more on the same button before it stops running work.
const armed=new WeakSet<HTMLElement>();
function confirmed(el:HTMLElement):boolean{
 if(armed.has(el))return true;
 armed.add(el);el.textContent="Confirm stop";el.setAttribute("aria-label","Confirm: stop the objective and its running executions");
 setTimeout(()=>{if(el.isConnected){armed.delete(el);el.textContent="Stop";el.removeAttribute("aria-label");}},5000);
 return false;
}

export function installObjectiveActions(root:HTMLElement,send:SendToLead){
 root.addEventListener("click",event=>{
  const el=event.target instanceof Element?event.target.closest<HTMLElement>("button"):null;
  if(!el)return;
  const data=el.dataset,id=Number(data.objectiveId);
  if(data.openObjective){navigateProductivity({kind:"objective",id:data.openObjective,project:data.objectiveProject??""});return;}
  if(data.objectiveIssue){navigateProductivity({kind:"issue",id:data.objectiveIssue,project:data.objectiveProject??""});return;}
  if(data.followUpsRetry){retryFollowUp(Number(data.followUpsRetry));return;}
  if(data.followUps){act(el,()=>setFollowUps(id,data.followUps as "ON"|"OFF").then(reloadObjectives));return;}
  if(data.objectiveApprove){act(el,()=>approveAndStart(Number(data.objectiveApprove),data.objectiveSnapshot??"",send));return;}
  if(!data.objectiveOrchestrate)return;
  if(data.objectiveOrchestrate==="STOPPED"&&!confirmed(el))return;
  act(el,()=>orchestrateObjective(id,data.objectiveOrchestrate as Orchestration));
 });
}
