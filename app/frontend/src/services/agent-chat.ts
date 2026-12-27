import {automaticFollowUp,type ChatMessage} from "./chat-conversation";
import type {AppState,Agent} from "../types";
import type {NativeResult} from "./native-result";
import {contextLabel,costLabel,turnCacheLabel,turnInputOutputLabel} from "./acp-usage";
import {runPrompt,chatState,chatLiveId,stopChat,steerChat,askSide,whenCapacity,atCapacity,runningCount,type FollowUpInput} from "./harness-console";
import {dbId} from "./views";
import {agentProduct} from "./agent-connection";
import {asPayload,asView,pendingAttachments,restoreAttachments,takeAttachments,type PendingAttachment} from "./chat-attachments";
import {agentKey,archiveConversation,deleteConversation,listConversations,readConversation,recordNote,renameConversation,restoreConversation,startConversation,type ConversationSummary} from "./chat-history";
export const profiles=(state:AppState)=>Object.entries(state.agentProfiles??{}).map(([id,profile])=>({...profile,id,name:profile.name||profile.username||id}));
/** A message held until the running turn ends, because the agent could not
 * take it while it worked. */
interface HeldMessage {prompt:string;files:PendingAttachment[]}
/** A side question (/btw) and its answer, shown only to the Owner and never
 * stored or sent to the conversation's session. */
export interface SideQuestion {id:string;question:string;answer?:string;error?:string;pending:boolean}
export const conversations:Record<string,{repositoryDir?:string;messages:ChatMessage[];running:boolean;error:string;loaded?:boolean;loading?:Promise<void>;active?:{harness:Agent;name:string;command?:string};cancelled?:boolean;lastResult?:NativeResult;held?:HeldMessage[];side?:SideQuestion[]}>={};
export interface Thread {list:ConversationSummary[];selected:string;loaded:boolean;loading?:Promise<void>;renaming?:string}
export const threads:Record<string,Thread>={};
/** The direct conversations of one agent in one project scope, and the one on screen. */
export function thread(id:string,projectId="all"){return threads[JSON.stringify([projectId,id])]??={list:[],selected:"",loaded:false};}
/** The live output id of one conversation: what the runtime's events carry. */
export const liveIdOf=(id:string,projectId:string,conversationId:string)=>chatLiveId(dbId(id),dbId(agentKey(id,projectId).projectId),dbId(conversationId));
/** The live output of one conversation's running turn. */
export const liveOf=(id:string,projectId:string,conversationId:string)=>chatState(liveIdOf(id,projectId,conversationId));
export const conversationOf=(id:string,projectId:string,conversationId:string)=>{const key=JSON.stringify([projectId,id,conversationId]);return conversations[key]??=({messages:[],running:false,error:""});};
/** What the Owner has typed in a conversation's composer and not yet sent. */
export const agentChatDrafts=new Map<string,string>();
export const agentDraftKey=(id:string,projectId:string)=>JSON.stringify([projectId,id,thread(id,projectId).selected]);
export const conversation=(id:string,projectId="all")=>conversationOf(id,projectId,thread(id,projectId).selected);
export const selectedSummary=(id:string,projectId="all")=>{const t=thread(id,projectId);return t.list.find(c=>c.id===t.selected);};

async function refresh(id:string,projectId:string,conversationId:string){
 const c=conversationOf(id,projectId,conversationId),stored=await readConversation(agentKey(id,projectId,conversationId));
 // Messages still held for the running turn are not stored yet.
 c.messages=[...stored.messages,...c.messages.filter(m=>m.queued)];c.repositoryDir=stored.repositoryDir;
 // Keep what the last run reported that the history does not store (commands, usage, cost).
 c.lastResult=stored.lastResult||c.lastResult?{...c.lastResult,...stored.lastResult} as NativeResult:undefined;
}
async function reload(id:string,projectId:string){
 const t=thread(id,projectId);
 t.list=await listConversations(agentKey(id,projectId));
 // Only an empty selection is filled. One that is missing from the list stays
 // selected and says so: another conversation never takes its place.
 if(!t.selected)t.selected=t.list.find(c=>!c.archived)?.id??"";
}
export const cannotOpen="This conversation cannot be opened here. It may have been deleted, or it belongs to another project.";
/** Says whether a conversation can be opened, reading the list again when it
 * lacks it: it may have been made after the list was read. */
async function listed(id:string,projectId:string,conversationId:string){
 const t=thread(id,projectId);
 if(!t.list.some(c=>c.id===conversationId))await reload(id,projectId);
 const found=t.list.some(c=>c.id===conversationId),c=conversationOf(id,projectId,conversationId);
 if(!found){c.error=cannotOpen;c.loaded=true;}
 else if(c.error===cannotOpen){c.error="";c.loaded=false;}
 return found;
}
export function loadConversation(id:string,projectId:string,update:()=>void,conversationId=thread(id,projectId).selected):Promise<void>{
 const c=conversationOf(id,projectId,conversationId);
 if(c.loaded||c.running)return Promise.resolve();
 return c.loading??=refresh(id,projectId,conversationId)
  .catch(error=>{c.error="Could not load the conversation. "+String(error)})
  .finally(()=>{c.loaded=true;c.loading=undefined;update()});
}
/** Loads the conversation list of one agent and project scope once. */
export function loadThreadList(id:string,projectId:string,update:()=>void):Promise<void>{
 const t=thread(id,projectId);
 if(t.loaded)return Promise.resolve();
 return t.loading??=reload(id,projectId)
  .catch(error=>{conversation(id,projectId).error="Could not load the conversations. "+String(error)})
  .then(()=>{t.loaded=true})
  .finally(()=>{t.loading=undefined;update()});
}
/** Loads the conversation list, then the messages of the one on screen. */
export const loadThreads=(id:string,projectId:string,update:()=>void)=>loadThreadList(id,projectId,update).then(()=>loadConversation(id,projectId,update));
const failed=(id:string,projectId:string,error:unknown)=>{conversation(id,projectId).error=String(error).replace(/^Error:\s*/,"")};
async function change(id:string,projectId:string,update:()=>void,action:()=>Promise<void>){
 try{await action();await reload(id,projectId);conversation(id,projectId).error=""}catch(error){failed(id,projectId,error)}
 update();
}
export function selectConversation(id:string,projectId:string,conversationId:string,update:()=>void){
 const t=thread(id,projectId);t.selected=conversationId;t.renaming=undefined;
 const c=conversation(id,projectId);if(!c.running)c.loaded=false;
 update();
 if(!t.loaded||!conversationId||t.list.some(x=>x.id===conversationId)){void loadConversation(id,projectId,update);return}
 void listed(id,projectId,conversationId)
  .then(found=>found?loadConversation(id,projectId,update,conversationId):update())
  .catch(error=>{c.error="Could not load the conversations. "+String(error);update()});
}
/** Starts a conversation, or opens the empty one the agent already has. */
export function newConversation(id:string,projectId:string,update:()=>void){
 return change(id,projectId,update,async()=>{
  const started=await startConversation(agentKey(id,projectId));
  const t=thread(id,projectId);t.list=[started,...t.list.filter(c=>c.id!==started.id)];t.selected=started.id;t.renaming=undefined;
  conversationOf(id,projectId,started.id).loaded=false;
 }).then(()=>loadConversation(id,projectId,update));
}
export function renameThread(id:string,projectId:string,conversationId:string,title:string,update:()=>void){
 return change(id,projectId,update,async()=>{await renameConversation(agentKey(id,projectId,conversationId),title);thread(id,projectId).renaming=undefined});
}
export function archiveThread(id:string,projectId:string,conversationId:string,update:()=>void){
 return change(id,projectId,update,async()=>{
  await archiveConversation(agentKey(id,projectId,conversationId));
  const t=thread(id,projectId);if(t.selected===conversationId)t.selected="";
 }).then(()=>loadConversation(id,projectId,update));
}
export function restoreThread(id:string,projectId:string,conversationId:string,update:()=>void){
 return change(id,projectId,update,()=>restoreConversation(agentKey(id,projectId,conversationId)));
}

const deleting=new Set<string>();
/** Delete the stored conversation first; discard its local state only on success. */
export async function deleteThread(id:string,projectId:string,conversationId:string,update:()=>void){
 const cacheKey=JSON.stringify([projectId,id,conversationId]),t=thread(id,projectId);
 if(!conversationId||deleting.has(cacheKey)||!t.list.some(c=>c.id===conversationId))return;
 if(conversations[cacheKey]?.running){failed(id,projectId,"Stop the running conversation before deleting it.");update();return}
 deleting.add(cacheKey);
 try{
  await deleteConversation(agentKey(id,projectId,conversationId));
  delete conversations[cacheKey];agentChatDrafts.delete(cacheKey);
  t.list=t.list.filter(c=>c.id!==conversationId);
  if(t.renaming===conversationId)t.renaming=undefined;
  if(t.selected===conversationId)t.selected=t.list.find(c=>!c.archived)?.id??"";
  update();
  await loadConversation(id,projectId,update);
 }finally{deleting.delete(cacheKey)}
}

/** The conversation on screen, started first when the agent has none yet. */
export async function ensureConversation(id:string,projectId:string):Promise<string>{
 const t=thread(id,projectId);
 if(!t.selected){const started=await startConversation(agentKey(id,projectId));t.selected=started.id;await reload(id,projectId)}
 return t.selected;
}

/** Commands the composer answers itself; nothing reaches the agent. */
export const localCommands=new Set(["/help","/status","/usage","/cost","/btw","/clear","/new"]);
/** The commands Antra answers itself, for /help and the command menu. */
export const antraCommands=[
 {name:"btw",description:"Ask a side question without interrupting the agent; the answer is not added to the conversation",hint:"question"},
 {name:"clear",description:"Start a new conversation",hint:""},
 {name:"help",description:"Available commands",hint:""},
 {name:"status",description:"Last recorded session",hint:""},
 {name:"usage",description:"Last reported usage and cost",hint:""},
];
let sideCounter=0;
// The desktop's words for a message that must wait for its own turn.
const mustWait=(error:unknown)=>/no turn is running|does not take messages/i.test(String(error));
const failure=(error:unknown)=>String(error).replace(/^Error:\s*/,"");

/** Sends what the Owner typed. While the agent works, the message goes into
 * the running turn; the native harness queues it or steers the turn with it.
 * carried are files of held messages sent together once a turn ended. */
/** NoteProvider returns the objective notes the agent has not been given
 * in a conversation, to send with the next prompt (ADR-024). */
export type NoteProvider=(agentId:string,projectId:string,conversationId:string)=>Promise<{text:string;followUp:FollowUpInput}|undefined>;
let pendingNotes:NoteProvider|undefined;
export function provideNotes(provider:NoteProvider){pendingNotes=provider;}

/** An automatic follow-up that could not go now: every chat slot is in use
 * ("full"), or the running turn did not take it ("busy"). Its notes stay
 * stored, and the caller launches it again. */
export type Deferred="full"|"busy";

/** to names the conversation the prompt goes to, whatever is on screen; the
 * screen, the draft and the files the Owner has there are left alone. Without
 * it the prompt goes to the conversation the Owner is in. */
export async function sendAgentChat(state:AppState,id:string,prompt:string,update:()=>void,projectId="all",carried?:PendingAttachment[],followUp?:FollowUpInput,to?:string):Promise<Deferred|void>{
 const waiting=carried??(to?[]:pendingAttachments.get(agentDraftKey(id,projectId))??[]);
 if(!prompt.trim()&&waiting.length)prompt="Please look at the attached "+(waiting.length===1?"file.":"files.");
 if(!prompt.trim())return;
 const command=prompt.trim().split(/\s+/)[0];
 if(conversationOf(id,projectId,to??thread(id,projectId).selected).running&&!localCommands.has(command))return steerAgentChat(state,id,projectId,prompt,update,followUp,to,carried);
 let conversationId=to??"",unsaved="";
 if(to){
  await loadThreadList(id,projectId,update);
  try{if(!await listed(id,projectId,to)){update();return}}
  catch(error){conversationOf(id,projectId,to).error="Could not load the conversations. "+String(error);update();return}
 }else{
  await loadThreads(id,projectId,update);
  // A draft typed before the first conversation exists is kept under no
  // conversation. It is sent now, so it must not come back later.
  unsaved=agentDraftKey(id,projectId);
  try{conversationId=await ensureConversation(id,projectId)}
  catch(error){failed(id,projectId,error);update();return}
 }
 await loadConversation(id,projectId,update,conversationId);
 const c=conversationOf(id,projectId,conversationId);
 if(thread(id,projectId).list.find(x=>x.id===conversationId)?.archived){c.error="This conversation is archived. Restore it to continue.";update();return}
 const key=agentKey(id,projectId,conversationId),draft=JSON.stringify([projectId,id,conversationId]);
 if(unsaved&&unsaved!==draft){agentChatDrafts.delete(unsaved);restoreAttachments(draft,takeAttachments(unsaved));}
 const project=state.projects.find(p=>p.id===projectId);
 const linked=state.repos.filter(r=>project?.repos.includes(r.id));
 const projectRepositoryDir=linked[0]?.path??"";
 const repositoryDir=c.repositoryDir??projectRepositoryDir;
 const local=async(body:string)=>{
  try{await recordNote(key,prompt,body);agentChatDrafts.delete(draft);await refresh(id,projectId,conversationId);c.error=""}
  catch(error){c.error=String(error)}
  update();
 };
 const known=c.lastResult?.commands??[];
 if(command==="/clear"||command==="/new"){agentChatDrafts.delete(draft);return newConversation(id,projectId,update);}
 if(command==="/btw")return askSideQuestion(state,id,projectId,conversationId,prompt.trim().slice(4).trim(),update);
 if(command==="/help")return local([...antraCommands.map(x=>"/"+x.name+(x.hint?" <"+x.hint+">":"")+" — "+x.description),...known.filter(x=>!antraCommands.some(o=>o.name===x.name)).map(x=>"/"+x.name+(x.hint?" <"+x.hint+">":"")+" — "+x.description)].join("\n")+(known.length?"":"\n\nThe agent lists its own commands once its session starts."));
 if(command==="/status")return local("Last session: "+(c.lastResult?.sessionId??"Not initialized")+"\nRepository: "+(repositoryDir||"Default workspace")+"\nSession may expire while idle.");
 if(command==="/usage"||command==="/cost"){const u=c.lastResult?.acpUsage,w=c.lastResult?.acpContext;return local(["Last turn input / output: "+turnInputOutputLabel(u),"Last turn cache read / write: "+turnCacheLabel(u),"Context: "+contextLabel(w),"Session cost (API estimate): "+costLabel(w?.cost)].join("\n"));}
 if(c.running)return steerAgentChat(state,id,projectId,prompt,update,followUp,to,carried);
 // A session lists its commands once it starts; before that the agent decides.
 if(command.startsWith("/")&&known.length&&!known.some(x=>"/"+x.name===command))return local("Command unavailable. Use /help.");
 const pack=state.knowledgePack;if(!pack){c.error="Connect knowledge first.";update();return;}
 const a=profiles(state).find(a=>a.id===id);
 if(!a){c.error="No matching agent.";update();return;}
 // A follow-up is not queued here: its launcher tries again.
 if(followUp?.automatic&&atCapacity())return "full";
 const files=carried??(to?[]:takeAttachments(draft));
 // The runtime runs as many chat turns as its cap allows: a message over the
 // cap waits and is sent as soon as a turn ends, instead of failing.
 if(atCapacity()){
  if(!to)agentChatDrafts.delete(draft);
  const waiting:ChatMessage={author:"You",body:prompt,attachments:files.map(asView),at:new Date().toISOString(),waiting:runningCount()+" chats are running; sent when one ends"};
  c.messages.push(waiting);c.error="";update();
  whenCapacity(()=>{c.messages=c.messages.filter(m=>m!==waiting);void sendAgentChat(state,id,prompt,update,projectId,files,followUp,conversationId)});
  return;
 }
 // Objective events the Lead was not given yet go with the Owner's message.
 if(!followUp&&pendingNotes&&!command.startsWith("/")){
  const notes=await pendingNotes(id,key.projectId,conversationId).catch(()=>undefined);
  if(notes){prompt=prompt+"\n\n"+notes.text;followUp=notes.followUp;}
 }
 if(!to)agentChatDrafts.delete(draft);
 c.running=true;c.cancelled=false;c.error="";c.messages.push(followUp?.automatic?{...automaticFollowUp(prompt,new Date().toISOString())}:{author:"You",body:prompt,attachments:files.map(asView),at:new Date().toISOString()});c.active={harness:a.harness,name:a.name,command:command.startsWith("/")?command:undefined};update();
 try{
  const pending=runPrompt(a.harness,prompt,{request:{repositoryDir,agentId:a.id,root:pack.root,role:a.role,languages:state.agentLanguages?.[a.id]??[],assigned:state.agentKnowledge?.[a.id]??[],task:prompt},model:a.model,author:a.name,projectId:key.projectId,conversationId,attachments:files.map(asPayload),followUp});
  update();const r=await pending;c.active=undefined;
  await refresh(id,projectId,conversationId);
  // The stored history keeps the session, its context size and commands.
  // The run's own result also carries usage and cost.
  const listed=c.lastResult?.commands;
  if(r)c.lastResult={...c.lastResult,...Object.fromEntries(Object.entries(r).filter(([,v])=>v!==undefined))} as NativeResult;
  if(c.lastResult&&listed?.length)c.lastResult.commands=listed;
  if(r?.error&&c.messages[c.messages.length-1]?.error!==r.error)c.error=a.name+": "+r.error;
 }catch(error){c.error=String(error)}
 finally{
  c.active=undefined;c.running=false;
  // A prompt the backend refused before storing it goes back to the composer.
  if(!followUp?.automatic&&!c.messages.some(m=>m.author==="You"&&m.body===prompt&&!m.queued)){
   if(!agentChatDrafts.get(draft))agentChatDrafts.set(draft,prompt);
   restoreAttachments(draft,files);
  }
  try{await reload(id,projectId)}catch{}
  releaseHeld(state,id,projectId,conversationId,update);
  update();
 }
}

/** Asks a side question in a session of its own, with the conversation and
 * the running turn's output so far as context. The answer is shown only to
 * the Owner, like the native /btw; the agent's work is not interrupted. */
async function askSideQuestion(state:AppState,id:string,projectId:string,conversationId:string,question:string,update:()=>void){
 const c=conversationOf(id,projectId,conversationId),draft=agentDraftKey(id,projectId);
 if(!question){c.error="Ask a question after /btw, for example: /btw what does this error mean?";update();return}
 const a=profiles(state).find(a=>a.id===id);
 if(!a){c.error="No matching agent.";update();return}
 const entry:SideQuestion={id:"side-"+(++sideCounter),question,pending:true};
 (c.side??=[]).push(entry);agentChatDrafts.delete(draft);c.error="";update();
 const project=state.projects.find(p=>p.id===projectId);
 const repositoryDir=c.repositoryDir??state.repos.find(r=>project?.repos.includes(r.id))?.path??"";
 const inProgress=c.running&&c.active?liveOf(id,projectId,conversationId).output:"";
 try{
  const r=await askSide(a.harness,{request:{repositoryDir,agentId:a.id,root:state.knowledgePack?.root??"",role:a.role,languages:state.agentLanguages?.[a.id]??[],assigned:state.agentKnowledge?.[a.id]??[],task:question},model:a.model,author:a.name,projectId:agentKey(id,projectId).projectId,conversationId},question,inProgress);
  entry.answer=r.output;entry.error=r.error||(r.output?undefined:"No answer was returned.");
 }catch(error){entry.error=failure(error)}
 entry.pending=false;update();
}
/** Removes a side question's card. */
export function dismissSide(id:string,projectId:string,sideId:string){
 const c=conversation(id,projectId);c.side=c.side?.filter(s=>s.id!==sideId);
}

/** Sends a message into the running turn. A message the agent cannot take
 * now is held and sent as the next turn; a refused one goes back to the
 * composer. */
async function steerAgentChat(state:AppState,id:string,projectId:string,prompt:string,update:()=>void,followUp?:FollowUpInput,to?:string,carried?:PendingAttachment[]):Promise<Deferred|void>{
 const conversationId=to??thread(id,projectId).selected,c=conversationOf(id,projectId,conversationId);
 const draft=JSON.stringify([projectId,id,conversationId]),files=carried??(to?[]:takeAttachments(draft));
 if(!to)agentChatDrafts.delete(draft);
 const at=new Date().toISOString();
 const message:ChatMessage=followUp?.automatic?{...automaticFollowUp(prompt,at),steered:true}:{author:"You",body:prompt,attachments:files.map(asView),at,steered:true};
 c.messages.push(message);c.error="";update();
 try{await steerChat(id,agentKey(id,projectId).projectId,conversationId,prompt,files.map(asPayload),followUp)}
 catch(error){
  // A follow-up is never held as the Owner's next message or put in the
  // composer: nobody typed it.
  if(followUp?.automatic){
   c.messages=c.messages.filter(m=>m!==message);
   if(!mustWait(error))c.error=failure(error);
   update();return "busy";
  }
  if(mustWait(error)&&c.running){message.steered=false;message.queued=true;(c.held??=[]).push({prompt,files});}
  else{
   c.messages=c.messages.filter(m=>m!==message);
   if(mustWait(error)){update();return sendAgentChat(state,id,prompt,update,projectId,files,followUp,conversationId)}
   agentChatDrafts.set(draft,[prompt,agentChatDrafts.get(draft)??""].filter(Boolean).join("\n\n"));restoreAttachments(draft,files);c.error=failure(error);
  }
 }
 update();
}

/** After a turn, held messages are sent together as the next turn. After a
 * stop they go back to the composer instead, as the Owner may not want them. */
function releaseHeld(state:AppState,id:string,projectId:string,conversationId:string,update:()=>void){
 const c=conversationOf(id,projectId,conversationId),held=c.held?.splice(0)??[];
 c.messages=c.messages.filter(m=>!m.queued);
 if(!held.length)return;
 const prompt=held.map(h=>h.prompt).join("\n\n"),files=held.flatMap(h=>h.files);
 const draft=JSON.stringify([projectId,id,conversationId]);
 if(c.cancelled||thread(id,projectId).selected!==conversationId){
  agentChatDrafts.set(draft,[prompt,agentChatDrafts.get(draft)??""].filter(Boolean).join("\n\n"));restoreAttachments(draft,files);return;
 }
 void sendAgentChat(state,id,prompt,update,projectId,files);
}

export async function stopAgentChat(id:string,projectId="all"){const c=conversation(id,projectId);c.cancelled=true;if(c.active)await stopChat(id,agentKey(id,projectId).projectId,thread(id,projectId).selected);}
