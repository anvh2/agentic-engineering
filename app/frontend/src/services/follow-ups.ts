// Lead follow-ups (ADR-024). Antra writes a note in a plan's conversation
// when something the Lead must act on happens to the plan's issues. When the
// Owner turned follow-ups on, the desktop gives the Lead one turn with the
// notes, through the same path as an Owner message, so the knowledge, model
// and launch settings are the same. The backend decides what is due (state,
// orchestration, the daily cap); this file only launches and holds.
import {DueFollowUps,PlanFollowUp,SetPlanFollowUps} from "../wailsjs/go/cmd/ProjectDocuments";
import type {document} from "../wailsjs/go/models";
import {EventsOn} from "../wailsjs/runtime/runtime";
import type {AppState} from "../types";
import {conversationOf,profiles,provideNotes,sendAgentChat,thread} from "./agent-chat";
import {consoles,whenIdle,type FollowUpInput} from "./harness-console";
import {conversationCards} from "./documents";
import {latestPlan} from "./orchestration";

export type FollowUp=document.FollowUp;
type Note=document.Note;

const hasBackend=()=>Boolean((window as unknown as {go?:{cmd?:{ProjectDocuments?:{DueFollowUps?:unknown}}}}).go?.cmd?.ProjectDocuments?.DueFollowUps);

// Follow-up state per plan for the orchestration card, read again on every
// document or issue change.
interface Cached {value?:FollowUp;loading?:Promise<void>;stale:boolean}
const cache=new Map<number,Cached>();
const listeners=new Set<()=>void>();
export function subscribeFollowUps(listener:()=>void){listeners.add(listener);return()=>{listeners.delete(listener)};}
const changed=()=>listeners.forEach(l=>l());
export function planFollowUp(id:number):FollowUp|undefined{
 let entry=cache.get(id);
 if(!entry){entry={stale:true};cache.set(id,entry);}
 if(entry.stale&&!entry.loading&&hasBackend())void load(id,entry);
 return entry.value;
}
function load(id:number,entry:Cached):Promise<void>{
 entry.stale=false;
 entry.loading=PlanFollowUp(id).then(v=>{entry.value=v;}).catch(()=>{}).finally(()=>{entry.loading=undefined;if(entry.stale)void load(id,entry);else changed();});
 return entry.loading;
}
function staleAll(){for(const [id,entry] of cache){entry.stale=true;if(!entry.loading)void load(id,entry);}}

/** setFollowUps is the Owner turning a plan's follow-ups on or off. */
export async function setFollowUps(id:number,state:"ON"|"OFF"){await SetPlanFollowUps(id,state);staleAll();}

const bullets=(notes:Note[])=>notes.map(n=>"- "+n.text).join("\n");

/** followUpPrompt is the automatic turn's prompt: the notes, the one place
 * to read the full state, and a bounded instruction. */
export function followUpPrompt(f:{plan:string;notes:Note[];today:number;cap:number}):string{
 return "Automatic follow-up on "+f.plan+" ("+(f.today+1)+" of "+f.cap+" today). Plan events since your last turn:\n"+bullets(f.notes)+
  "\n\nRun `antra documents status "+f.plan+"` if you need the full state. Take the next step that is yours, then tell the Owner in two or three sentences what you did and what waits for them. If nothing is yours to do, say so and stop.";
}
/** notesForOwnerMessage is what goes with the Owner's own message when notes
 * were not given to the Lead yet (follow-ups off, held or capped). */
export function notesForOwnerMessage(plan:string,notes:Note[]):string{
 return "(From Antra: "+plan+" events since your last turn)\n"+bullets(notes);
}
/** limited says a turn ended on a provider usage or rate limit. */
// The runtime classifies limits (result.providerLimited); the text check
// covers a result that did not come back, such as a reload mid-turn.
export const limited=(error:string)=>/usage limit|rate limit|rate_limit|quota|limit reached|hit your [^.]*limit/i.test(error);

export interface FollowUpView {
 /** viewing says the Owner is looking at this agent's chat right now. */
 viewing:(agent:string)=>boolean;
 update:(agent:string)=>()=>void;
}

let installed=false,running=false,again=false,retry:ReturnType<typeof setTimeout>|undefined;
const inFlight=new Set<number>();

export function installFollowUps(state:AppState,view:FollowUpView){
 if(installed||!hasBackend())return;
 installed=true;
 provideNotes(async(agent,project,conversationId)=>{
  const plan=latestPlan(conversationCards(conversationId).shown);
  if(!plan)return undefined;
  const f=await PlanFollowUp(plan.id);
  if(!f.notes?.length||String(f.conversation_id)!==conversationId||String(f.agent_id)!==agent)return undefined;
  return {text:notesForOwnerMessage(f.plan,f.notes),followUp:{plan:f.plan,carries:f.notes.map(n=>n.key)}};
 });
 const run=async()=>{
  if(running){again=true;return}
  running=true;
  try{for(const f of await DueFollowUps()??[])await launch(state,view,f,schedule,()=>void run());}
  catch(error){console.error("follow-ups",error)}
  finally{running=false;if(again){again=false;void run()}}
 };
 // A follow-up waits for a busy harness to be free, and for the Owner's
 // screen it is tried again once a minute later, not in a loop.
 const schedule=()=>{if(!retry)retry=setTimeout(()=>{retry=undefined;void run()},60_000)};
 EventsOn("project-documents",()=>{staleAll();void run()});
 EventsOn("issue-execution",()=>staleAll());
 void run();
}

async function launch(state:AppState,view:FollowUpView,f:FollowUp,later:()=>void,soon:()=>void){
 if(inFlight.has(f.document_id)||!f.notes?.length)return;
 const agent=String(f.agent_id),project=String(f.project_id),conversationId=String(f.conversation_id);
 const lead=profiles(state).find(p=>p.id===agent);
 if(!lead)return;
 const t=thread(agent,project),c=conversationOf(agent,project,conversationId);
 // Never pull the Owner's screen to another conversation of the same agent.
 if(t.selected&&t.selected!==conversationId&&view.viewing(agent)){later();return}
 const harness=lead.harness as "CLAUDE"|"CODEX";
 if(!c.running&&consoles[harness]?.running){whenIdle(harness,soon);return}
 const followUp:FollowUpInput={plan:f.plan,automatic:true,carries:f.notes.map(n=>n.key)};
 inFlight.add(f.document_id);
 try{
  t.selected=conversationId;
  await sendAgentChat(state,agent,followUpPrompt(f),view.update(agent),project,[],followUp);
  const last=c.messages[c.messages.length-1];
  if(c.lastResult?.providerLimited||limited(c.error||last?.error||""))await SetPlanFollowUps(f.document_id,"HELD");
 }finally{inFlight.delete(f.document_id);staleAll();}
}
