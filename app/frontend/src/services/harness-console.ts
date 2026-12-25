import type {NativeResult} from "./native-result";
import type {collaboration} from "../wailsjs/go/models";
import {dbId} from "./views";
import {freshConversation,type ChatConversation,type ChatBlock,type PermissionBlock,type DecisionBlock} from "./chat-conversation";
import type { Agent } from "../types";
import type { FolderScan } from "./folder-link";
import { agentStatus } from "./agent-connection";
import { consoleKey, readConversation } from "./chat-history";
import { permissionEvent } from "./chat-permission";
import { decisionEvent, decisionValues, editDecision } from "./chat-decision";
interface ContextRequest {repositoryDir?:string;agentId:string;root:string;role:string;languages:string[];assigned:string[];task:string}
/** FollowUpInput names the plan-event notes a prompt carries (ADR-024). */
export interface FollowUpInput {plan:string;automatic?:boolean;carries:string[]}
interface ConsoleBridge { DetectProjectTools():Promise<{name:string;path:string}[]>; ScanProjectFolder(path:string):Promise<FolderScan>; InitializeRepository(path:string):Promise<{root:string;files:number;excluded?:string[]}>; CommitInitialFiles(root:string):Promise<string>; RunAgentContextChat(name:string,path:string,model:string,agentId:number,projectId:number,conversationId:number,author:string,request:ContextRequest,prompt:string,attachments:AttachmentPayload[],followUp:FollowUpInput|null):Promise<collaboration.ChatResult>; SteerAgentChat(key:ChatKeyInput,prompt:string,attachments:AttachmentPayload[],followUp:FollowUpInput|null):Promise<void>; AskAgentSide(name:string,path:string,model:string,agentId:number,projectId:number,conversationId:number,author:string,request:ContextRequest,question:string,inProgress:string):Promise<collaboration.ChatResult>; BrowseRepository():Promise<string>; CurrentRepository():Promise<string>; RunPrompt(name:string,path:string,dir:string,prompt:string):Promise<collaboration.ChatResult>; StopPrompt(name:string):Promise<void>; RespondPermission(key:ChatKeyInput,requestId:string,optionId:string):Promise<void>; RespondDecision(key:ChatKeyInput,requestId:string,answer:{action:string;values?:Record<string,string[]>}):Promise<void>; OpenTerminal(name:string,path:string,dir:string):Promise<void> }
type ChatKeyInput={agent_id:number;harness:string;project_id:number;conversation_id?:number};
type AttachmentPayload={name:string;mime_type:string;data:string};
const bridge=()=> (window as unknown as {go?:{cmd?:{HarnessConsole?:ConsoleBridge}}}).go?.cmd?.HarnessConsole;
interface ConsoleState extends ChatConversation {dir:string;prompt:string;output:string;running:boolean;error:string;activity:string;blocks:ChatBlock[];acpContext?:NativeResult["acpContext"];liveSessionId?:string;chatKey?:ChatKeyInput}
const fresh=():ConsoleState=>({...freshConversation(),dir:"",prompt:"",output:"",running:false,error:"",activity:"",blocks:[]});
export const consoles:Record<Agent,ConsoleState>={CLAUDE:fresh(),CODEX:fresh()};
export async function browseRepository(){return await bridge()?.BrowseRepository()||""}
export async function currentRepository(){return await bridge()?.CurrentRepository()||""}
export async function loadConsole(name:Agent,update:()=>void){
 const c=consoles[name];if(c.loaded||c.loading||c.running)return;
 c.loading=true;
 try{const stored=await readConversation(consoleKey(name));c.messages=stored.messages;c.dir=stored.repositoryDir??c.dir}
 catch(error){c.error="Could not load the console history. "+String(error)}
 finally{c.loaded=true;c.loading=false;update()}
}
const asResult=(r:collaboration.ChatResult):NativeResult=>({
 output:r.output,error:r.error,providerLimited:Boolean(r.provider_limited),sessionId:r.session_id,sessionReused:r.session_reused,commands:(r.commands??[]).map(c=>({name:c.name,description:c.description})),acpUsage:r.acp_usage,acpContext:r.acp_context,
});
// One chat turn runs per harness at a time (R-1, AEP-DESIGN-1). Whoever
// waits for a harness registers here and is called once it is free again.
const idleWaiters:Record<Agent,(()=>void)[]>={CLAUDE:[],CODEX:[]};
/** whenIdle calls run once the harness has no running turn. */
export function whenIdle(name:Agent,run:()=>void){if(!consoles[name].running){run();return}idleWaiters[name].push(run);}
function released(name:Agent){const waiting=idleWaiters[name].splice(0);for(const run of waiting){if(consoles[name].running){idleWaiters[name].push(run);continue}run();}}
export async function runPrompt(name:Agent,override?:string,context?:{request:ContextRequest;model:string;author:string;projectId:string;conversationId:string;attachments?:AttachmentPayload[];followUp?:FollowUpInput}){
 const c=consoles[name];if(c.running||!(override??c.prompt).trim())return;
 const prompt=override??c.prompt;if(override===undefined){c.prompt="";c.messages.push({author:"You",body:prompt});}c.running=true;c.error="";c.output="";c.blocks=[];c.activity="Connecting to agent…";c.acpContext=undefined;c.liveSessionId=undefined;c.chatKey=context?{agent_id:dbId(context.request.agentId),harness:"",project_id:dbId(context.projectId),conversation_id:dbId(context.conversationId)}:{agent_id:0,harness:name,project_id:0};
 try{
  const b=bridge();if(!b)throw Error("Native desktop required");
  const raw=context?await b.RunAgentContextChat(name,agentStatus(name).path,context.model,dbId(context.request.agentId),dbId(context.projectId),dbId(context.conversationId),context.author,context.request,prompt,context.attachments??[],context.followUp??null):await b.RunPrompt(name,agentStatus(name).path,c.dir,prompt);
  const r=asResult(raw);
  c.output="";c.error=r.error;
  if(!context){const stored=await readConversation(consoleKey(name));c.messages=stored.messages;if(stored.messages[stored.messages.length-1]?.error===r.error)c.error="";}
  return r;
 }catch(e){c.error=String(e);return {output:"",error:c.error}}finally{c.running=false;c.activity="";c.chatKey=undefined;queueMicrotask(()=>released(name));for(const b of c.blocks)if((b.kind==="permission"||b.kind==="decision")&&(b.status==="pending"||b.status==="answering"))b.status="stopped"}
}
export async function stopPrompt(name:Agent){await bridge()?.StopPrompt(name)}
/** Answers a side question (/btw) in a one-shot session of its own. Nothing
 * streams into the running turn and nothing is stored. */
export async function askSide(name:Agent,context:{request:ContextRequest;model:string;author:string;projectId:string;conversationId:string},question:string,inProgress:string):Promise<NativeResult>{
 const b=bridge();if(!b)throw Error("Native desktop required");
 if(typeof b.AskAgentSide!=="function")throw Error("Side questions need the updated desktop build.");
 return asResult(await b.AskAgentSide(name,agentStatus(name).path,context.model,dbId(context.request.agentId),dbId(context.projectId),dbId(context.conversationId),context.author,context.request,question,inProgress));
}
/** Sends a message into the turn running in a direct conversation. It
 * rejects when no turn runs there or the agent cannot take it. */
export async function steerChat(agentId:string,projectId:string,conversationId:string,prompt:string,attachments:AttachmentPayload[],followUp?:FollowUpInput){
 const b=bridge();if(!b)throw Error("Native desktop required");
 if(typeof b.SteerAgentChat!=="function")throw Error("this agent does not take messages while it works");
 await b.SteerAgentChat({agent_id:dbId(agentId),harness:"",project_id:dbId(projectId),conversation_id:dbId(conversationId)},prompt,attachments,followUp??null);
}
/** Sends the Owner's decision for a live permission request. Only an option
 * the agent offered for that request, in the running conversation, is sent. */
export async function respondPermission(name:Agent,requestId:string,optionId:string,update:()=>void){
 const c=consoles[name];const block=c.blocks.find((b):b is PermissionBlock=>b.kind==="permission"&&b.id===requestId);
 if(!c.running||!c.chatKey||!block||block.status!=="pending"||!block.options.some(o=>o.id===optionId))return;
 const b=bridge();if(!b)return;
 block.status="answering";block.optionId=optionId;block.error="";update();
 try{await b.RespondPermission(c.chatKey,requestId,optionId)}
 catch(e){if(block.status==="answering"){block.status="failed";block.error=String(e)}}
 update();
}

const liveDecision=(name:Agent,id:string)=>{const c=consoles[name];const block=c.blocks.find((b):b is DecisionBlock=>b.kind==="decision"&&b.id===id);return block&&c.running&&c.chatKey?{c,block}:undefined};
/** Records the Owner's draft for a live form. It sends nothing. */
export function editDecisionField(name:Agent,id:string,key:string,value:string,checked:boolean){
 const live=liveDecision(name,id);if(!live)return;
 editDecision(live.block,key,value,checked);
 return live.block;
}
/** Sends the Owner's answer to a live form: "accept" with the values the
 * Owner filled, or "decline". The runtime checks it against the form the agent
 * asked; a refused answer leaves the form pending so it can be corrected. */
export async function respondDecision(name:Agent,id:string,action:"accept"|"decline",update:()=>void){
 const live=liveDecision(name,id);
 if(!live||live.block.status!=="pending")return;
 const b=bridge();if(!b)return;
 const {c,block}=live;
 block.status="answering";block.error="";update();
 try{await b.RespondDecision(c.chatKey!,id,action==="accept"?{action,values:decisionValues(block)}:{action})}
 catch(e){
  if(block.status==="answering"){
   const message=String(e).replace(/^Error:\s*/,"");
   block.status=/no longer waiting/i.test(message)?"failed":"pending";block.error=message;
  }
 }
 update();
}

export async function openTerminal(name:Agent){const b=bridge();if(!b)throw Error("Native desktop required");await b.OpenTerminal(name,agentStatus(name).path,consoles[name].dir)}

export function subscribeChat(update:(name:Agent)=>void){const rt=(window as unknown as {runtime?:{EventsOn:(event:string,cb:(e:{name:Agent;kind:string;body:string})=>void)=>void}}).runtime;rt?.EventsOn("native-chat",e=>{const c=consoles[e.name];if(!c?.running)return;if(e.kind==="acp-usage"){try{c.acpContext=JSON.parse(e.body)??undefined;}catch{return;}}else if(e.kind==="acp-session")c.liveSessionId=e.body||undefined;else if(e.kind==="text"){c.output+=e.body;const last=c.blocks[c.blocks.length-1];if(last?.kind==="text")last.text+=e.body;else c.blocks.push({kind:"text",text:e.body});}else if(e.kind==="tool"){try{const tool=JSON.parse(e.body) as Extract<ChatBlock,{kind:"tool"}>;const old=c.blocks.find(b=>b.kind==="tool"&&b.id===tool.id);if(old?.kind==="tool"){Object.assign(old,{...tool,label:tool.label||old.label});}else c.blocks.push({...tool,kind:"tool"});}catch{return;}}else if(e.kind==="permission"||e.kind==="permission-resolved")permissionEvent(c,e.kind,e.body);else if(e.kind==="decision"||e.kind==="decision-resolved")decisionEvent(c,e.kind,e.body);else if(e.kind==="activity"&&!c.blocks.some(b=>(b.kind==="permission"||b.kind==="decision")&&b.status==="pending"))c.activity=e.body;update(e.name)})}
export async function detectProjectTools(){const b=bridge();if(!b)throw Error("Native desktop required");return b.DetectProjectTools()}
export async function scanProjectFolder(path:string){const b=bridge();if(!b)throw Error("Native desktop required");return b.ScanProjectFolder(path)}
export async function initializeRepository(path:string){const b=bridge();if(!b)throw Error("Native desktop required");return b.InitializeRepository(path)}
export async function commitInitialFiles(root:string){const b=bridge();if(!b)throw Error("Native desktop required");return b.CommitInitialFiles(root)}
