import type {ChatMessage} from "./chat-conversation";
import type {AppState,Agent} from "../types";
import type {NativeResult} from "./native-result";
import {runPrompt,consoles,stopPrompt} from "./harness-console";
import {agentKey,readConversation,recordNote} from "./chat-history";
export const profiles=(state:AppState)=>Object.entries(state.agentProfiles??{}).map(([id,profile])=>({...profile,id,name:profile.name||profile.username||id}));
export const conversations:Record<string,{repositoryDir?:string;messages:ChatMessage[];running:boolean;error:string;loaded?:boolean;loading?:Promise<void>;active?:{harness:Agent;name:string};cancelled?:boolean;lastResult?:NativeResult}>={};
export function conversation(id:string,projectId="all"){const key=JSON.stringify([projectId,id]);return conversations[key]??=( {messages:[],running:false,error:""});}

/** Replaces the view of a conversation with what is stored. */
async function refresh(id:string,projectId:string){
 const c=conversation(id,projectId),stored=await readConversation(agentKey(id,projectId));
 c.messages=stored.messages;c.repositoryDir=stored.repositoryDir;c.lastResult=stored.lastResult;
}
/** Loads a conversation once. A failure is shown and not retried in a loop. */
export function loadConversation(id:string,projectId:string,update:()=>void):Promise<void>{
 const c=conversation(id,projectId);
 if(c.loaded||c.running)return Promise.resolve();
 return c.loading??=refresh(id,projectId)
  .catch(error=>{c.error="Could not load the conversation. "+String(error)})
  .finally(()=>{c.loaded=true;c.loading=undefined;update()});
}

export async function sendAgentChat(state:AppState,id:string,prompt:string,update:()=>void,projectId="all"){
 if(!prompt.trim()||conversation(id,projectId).running)return;
 await loadConversation(id,projectId,update);
 const project=state.projects.find(p=>p.id===projectId);
 const linked=state.repos.filter(r=>project?.repos.includes(r.id));
 const projectRepositoryDir=(linked.find(r=>r.id===project?.defaultRepo)||linked[0])?.path??"";
 const c=conversation(id,projectId);if(c.running)return;
 const repositoryDir=c.repositoryDir??projectRepositoryDir;
 const command=prompt.trim().split(/\s+/)[0];
 const local=async(body:string)=>{
  try{await recordNote(agentKey(id,projectId),prompt,body);await refresh(id,projectId);c.error=""}
  catch(error){c.error=String(error)}
  update();
 };
 if(command==="/help")return local(["/help — Available commands","/usage — Last reported session usage","/status — Last session details",...(c.lastResult?.commands??[]).filter(x=>!["help","usage","status","btw"].includes(x.name)).map(x=>"/"+x.name+" — "+x.description)].join("\n"));
 if(command==="/status")return local("Last session: "+(c.lastResult?.sessionId??"Not initialized")+"\nRepository: "+(repositoryDir||"Default workspace")+"\nSession may expire while idle.");
 if(command==="/usage"){const u=c.lastResult?.acpUsage,w=c.lastResult?.acpContext;return local([u?"Input: "+u.inputTokens+" · Output: "+u.outputTokens+" · Total: "+u.totalTokens:"Token usage unavailable",w?"Context: "+w.used+" / "+w.size:"Context usage unavailable",w?.cost?"Reported cost: "+w.cost.amount+" "+w.cost.currency:"Cost unavailable"].join("\n"));}
 if(command==="/btw")return local("Isolated side questions are not supported yet.");
 if(command.startsWith("/")&&!(c.lastResult?.commands??[]).some(x=>"/"+x.name===command))return local("Command unavailable. Use /help.");
 const pack=state.knowledgePack;if(!pack){c.error="Connect knowledge first.";update();return;}
 const a=profiles(state).find(a=>a.id===id);
 if(!a){c.error="No matching agent.";update();return;}
 if(consoles[a.harness].running){c.error=a.name+": harness busy";update();return;}
 c.running=true;c.cancelled=false;c.error="";c.messages.push({author:"You",body:prompt});c.active={harness:a.harness,name:a.name};update();
 try{
  const pending=runPrompt(a.harness,prompt,{request:{repositoryDir,agentId:a.id,root:pack.root,role:a.role,languages:state.agentLanguages?.[a.id]??[],assigned:state.agentKnowledge?.[a.id]??[],task:prompt},model:a.model,author:a.name,projectId:agentKey(id,projectId).projectId});
  update();const r=await pending;c.active=undefined;
  await refresh(id,projectId);
  // A failure Go stored with the reply is already shown in the transcript.
  if(r?.error&&c.messages[c.messages.length-1]?.error!==r.error)c.error=a.name+": "+r.error;
 }catch(error){c.error=String(error)}
 finally{c.active=undefined;c.running=false;update();}
}

export async function stopAgentChat(id:string,projectId="all"){const c=conversation(id,projectId);c.cancelled=true;if(c.active)await stopPrompt(c.active.harness);}
