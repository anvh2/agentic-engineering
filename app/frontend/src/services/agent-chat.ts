import type {ChatMessage} from "./chat-conversation";
import type {AppState,Agent} from "../types";
import type {NativeResult} from "./native-result";
import {contextLabel,costLabel,turnCacheLabel,turnInputOutputLabel} from "./acp-usage";
import {runPrompt,consoles,stopPrompt} from "./harness-console";
import {agentKey,archiveConversation,deleteConversation,listConversations,readConversation,recordNote,renameConversation,restoreConversation,startConversation,type ConversationSummary} from "./chat-history";
export const profiles=(state:AppState)=>Object.entries(state.agentProfiles??{}).map(([id,profile])=>({...profile,id,name:profile.name||profile.username||id}));
export const conversations:Record<string,{repositoryDir?:string;messages:ChatMessage[];running:boolean;error:string;loaded?:boolean;loading?:Promise<void>;active?:{harness:Agent;name:string};cancelled?:boolean;lastResult?:NativeResult}>={};
export interface Thread {list:ConversationSummary[];selected:string;loaded:boolean;loading?:Promise<void>;renaming?:string}
export const threads:Record<string,Thread>={};
/** The direct conversations of one agent in one project scope, and the one on screen. */
export function thread(id:string,projectId="all"){return threads[JSON.stringify([projectId,id])]??={list:[],selected:"",loaded:false};}
export const conversationOf=(id:string,projectId:string,conversationId:string)=>{const key=JSON.stringify([projectId,id,conversationId]);return conversations[key]??=({messages:[],running:false,error:""});};
/** What the Owner has typed in a conversation's composer and not yet sent. */
export const agentChatDrafts=new Map<string,string>();
export const agentDraftKey=(id:string,projectId:string)=>JSON.stringify([projectId,id,thread(id,projectId).selected]);
export const conversation=(id:string,projectId="all")=>conversationOf(id,projectId,thread(id,projectId).selected);
export const selectedSummary=(id:string,projectId="all")=>{const t=thread(id,projectId);return t.list.find(c=>c.id===t.selected);};

async function refresh(id:string,projectId:string,conversationId:string){
 const c=conversationOf(id,projectId,conversationId),stored=await readConversation(agentKey(id,projectId,conversationId));
 c.messages=stored.messages;c.repositoryDir=stored.repositoryDir;
 // Keep what the last run reported that the history does not store (commands, usage, cost).
 c.lastResult=stored.lastResult||c.lastResult?{...c.lastResult,...stored.lastResult} as NativeResult:undefined;
}
async function reload(id:string,projectId:string){
 const t=thread(id,projectId);
 t.list=await listConversations(agentKey(id,projectId));
 if(!t.list.some(c=>c.id===t.selected))t.selected=t.list.find(c=>!c.archived)?.id??"";
}
export function loadConversation(id:string,projectId:string,update:()=>void):Promise<void>{
 const c=conversation(id,projectId),selected=thread(id,projectId).selected;
 if(c.loaded||c.running)return Promise.resolve();
 return c.loading??=refresh(id,projectId,selected)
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
 update();void loadConversation(id,projectId,update);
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

export async function sendAgentChat(state:AppState,id:string,prompt:string,update:()=>void,projectId="all"){
 if(!prompt.trim()||conversation(id,projectId).running)return;
 await loadThreads(id,projectId,update);
 const t=thread(id,projectId);
 // A draft typed before the first conversation exists is kept under no
 // conversation. It is sent now, so it must not come back later.
 const unsaved=agentDraftKey(id,projectId);
 try{await ensureConversation(id,projectId)}
 catch(error){failed(id,projectId,error);update();return}
 await loadConversation(id,projectId,update);
 const conversationId=t.selected,c=conversationOf(id,projectId,conversationId);
 if(c.running)return;
 if(selectedSummary(id,projectId)?.archived){c.error="This conversation is archived. Restore it to continue.";update();return}
 const key=agentKey(id,projectId,conversationId),draft=agentDraftKey(id,projectId);
 if(unsaved!==draft)agentChatDrafts.delete(unsaved);
 const project=state.projects.find(p=>p.id===projectId);
 const linked=state.repos.filter(r=>project?.repos.includes(r.id));
 const projectRepositoryDir=linked[0]?.path??"";
 const repositoryDir=c.repositoryDir??projectRepositoryDir;
 const command=prompt.trim().split(/\s+/)[0];
 const local=async(body:string)=>{
  try{await recordNote(key,prompt,body);agentChatDrafts.delete(draft);await refresh(id,projectId,conversationId);c.error=""}
  catch(error){c.error=String(error)}
  update();
 };
 if(command==="/help")return local(["/help — Available commands","/usage — Last reported session usage","/status — Last session details",...(c.lastResult?.commands??[]).filter(x=>!["help","usage","status","btw"].includes(x.name)).map(x=>"/"+x.name+" — "+x.description)].join("\n"));
 if(command==="/status")return local("Last session: "+(c.lastResult?.sessionId??"Not initialized")+"\nRepository: "+(repositoryDir||"Default workspace")+"\nSession may expire while idle.");
 if(command==="/usage"){const u=c.lastResult?.acpUsage,w=c.lastResult?.acpContext;return local(["Last turn input / output: "+turnInputOutputLabel(u),"Last turn cache read / write: "+turnCacheLabel(u),"Context: "+contextLabel(w),"Session cost (API estimate): "+costLabel(w?.cost)].join("\n"));}
 if(command==="/btw")return local("Isolated side questions are not supported yet.");
 if(command.startsWith("/")&&!(c.lastResult?.commands??[]).some(x=>"/"+x.name===command))return local("Command unavailable. Use /help.");
 const pack=state.knowledgePack;if(!pack){c.error="Connect knowledge first.";update();return;}
 const a=profiles(state).find(a=>a.id===id);
 if(!a){c.error="No matching agent.";update();return;}
 if(consoles[a.harness].running){c.error=a.name+": harness busy";update();return;}
 agentChatDrafts.delete(draft);c.running=true;c.cancelled=false;c.error="";c.messages.push({author:"You",body:prompt});c.active={harness:a.harness,name:a.name};update();
 try{
  const pending=runPrompt(a.harness,prompt,{request:{repositoryDir,agentId:a.id,root:pack.root,role:a.role,languages:state.agentLanguages?.[a.id]??[],assigned:state.agentKnowledge?.[a.id]??[],task:prompt},model:a.model,author:a.name,projectId:key.projectId,conversationId});
  update();const r=await pending;c.active=undefined;
  await refresh(id,projectId,conversationId);
  // The stored history keeps only the session and context size. The run's
  // own result also carries the harness commands, usage and cost.
  if(r)c.lastResult={...c.lastResult,...Object.fromEntries(Object.entries(r).filter(([,v])=>v!==undefined))} as NativeResult;
  if(r?.error&&c.messages[c.messages.length-1]?.error!==r.error)c.error=a.name+": "+r.error;
 }catch(error){c.error=String(error)}
 finally{
  c.active=undefined;c.running=false;
  // A prompt the backend refused before storing it goes back to the composer.
  if(!c.messages.some(m=>m.author==="You"&&m.body===prompt)&&!agentChatDrafts.get(draft))agentChatDrafts.set(draft,prompt);
  try{await reload(id,projectId)}catch{}update();
 }
}

export async function stopAgentChat(id:string,projectId="all"){const c=conversation(id,projectId);c.cancelled=true;if(c.active)await stopPrompt(c.active.harness);}
