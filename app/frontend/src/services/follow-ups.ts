// Lead follow-ups (ADR-024). Antra writes a note in a plan's home conversation
// when something the Lead must act on happens to the plan's issues. When the
// Owner turned follow-ups on, the desktop gives the Lead one turn with the
// notes, through the same path as an Owner message, so the knowledge, model
// and launch settings are the same. The backend decides what is due (state,
// orchestration, the daily cap) and where it goes; this file only launches and
// holds. A follow-up never changes what the Owner has on screen.
import {DueFollowUps,PlanFollowUp,SetPlanFollowUps} from "../wailsjs/go/cmd/ProjectDocuments";
import type {document} from "../wailsjs/go/models";
import {EventsOn} from "../wailsjs/runtime/runtime";
import type {AppState} from "../types";
import {conversationOf,profiles,provideNotes,sendAgentChat} from "./agent-chat";
import {whenCapacity,type FollowUpInput} from "./harness-console";
import {conversationCards} from "./documents";
import {homedPlans} from "./orchestration";

export type FollowUp=document.FollowUp;
type Note=document.Note;

const hasBackend=()=>Boolean((window as unknown as {go?:{cmd?:{ProjectDocuments?:{DueFollowUps?:unknown}}}}).go?.cmd?.ProjectDocuments?.DueFollowUps);

// A plan's home and follow-up state for its cards, read again on every
// document or issue change.
interface Cached {value?:FollowUp;failed?:boolean;loading?:Promise<void>;stale:boolean}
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
/** followUpUnread says the last read of a plan's state failed. */
export const followUpUnread=(id:number)=>Boolean(cache.get(id)?.failed);
export function retryFollowUp(id:number){
 const entry=cache.get(id);
 if(!entry)return;
 entry.stale=true;
 if(!entry.loading)void load(id,entry);
}
function load(id:number,entry:Cached):Promise<void>{
 entry.stale=false;
 entry.loading=PlanFollowUp(id).then(v=>{entry.value=v;entry.failed=false;})
  .catch(error=>{entry.failed=true;console.error("follow-ups",error)})
  .finally(()=>{entry.loading=undefined;if(entry.stale)void load(id,entry);else changed();});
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
 update:(agent:string)=>()=>void;
}

let installed=false,retry:ReturnType<typeof setTimeout>|undefined;
// The plans with a follow-up under way, and whether another was due meanwhile.
const inFlight=new Map<number,boolean>();

export function installFollowUps(state:AppState,view:FollowUpView){
 if(installed||!hasBackend())return;
 installed=true;
 // The Owner's message takes the notes of every plan whose home it is in.
 provideNotes(async(agent,_project,conversationId)=>{
  const cards=conversationCards(conversationId);
  await cards.loading;
  const waiting:FollowUp[]=[];
  for(const plan of homedPlans(cards.shown,conversationId)){
   const f=await PlanFollowUp(plan.id);
   if(f.notes?.length&&String(f.conversation_id)===conversationId&&String(f.agent_id)===agent)waiting.push(f);
  }
  if(!waiting.length)return undefined;
  return {text:waiting.map(f=>notesForOwnerMessage(f.plan,f.notes)).join("\n\n"),followUp:{plan:waiting[0].plan,carries:waiting.flatMap(f=>f.notes.map(n=>n.key))}};
 });
 // Each plan's follow-up runs on its own: one turn does not hold back another.
 const run=async()=>{
  try{for(const f of await DueFollowUps()??[])void launch(state,view,f,later,soon).catch(error=>console.error("follow-ups",error));}
  catch(error){console.error("follow-ups",error)}
 };
 const soon=()=>void run();
 // A follow-up the running turn did not take is tried again a minute later,
 // not in a loop.
 const later=()=>{if(!retry)retry=setTimeout(()=>{retry=undefined;soon()},60_000)};
 EventsOn("project-documents",()=>{staleAll();soon()});
 EventsOn("issue-execution",()=>staleAll());
 soon();
}

async function launch(state:AppState,view:FollowUpView,f:FollowUp,later:()=>void,soon:()=>void){
 if(!f.notes?.length)return;
 if(inFlight.has(f.document_id)){inFlight.set(f.document_id,true);return}
 const agent=String(f.agent_id),project=f.project_id?String(f.project_id):"all",conversationId=String(f.conversation_id);
 if(!profiles(state).some(p=>p.id===agent))return;
 const followUp:FollowUpInput={plan:f.plan,automatic:true,carries:f.notes.map(n=>n.key)};
 inFlight.set(f.document_id,false);
 try{
  const deferred=await sendAgentChat(state,agent,followUpPrompt(f),view.update(agent),project,[],followUp,conversationId);
  // Every chat slot is in use: it goes when a turn ends.
  if(deferred==="full"){whenCapacity(soon);return}
  if(deferred==="busy"){later();return}
  const c=conversationOf(agent,project,conversationId),last=c.messages[c.messages.length-1];
  if(c.lastResult?.providerLimited||limited(c.error||last?.error||""))await SetPlanFollowUps(f.document_id,"HELD");
 }finally{
  const again=inFlight.get(f.document_id);
  inFlight.delete(f.document_id);staleAll();
  if(again)soon();
 }
}
