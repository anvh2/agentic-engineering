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
/** FollowUpInput names the objective notes a prompt carries (ADR-024). */
export interface FollowUpInput {objective:string;automatic?:boolean;carries:string[]}
interface ConsoleBridge { DetectProjectTools():Promise<{name:string;path:string}[]>; ScanProjectFolder(path:string):Promise<FolderScan>; InitializeRepository(path:string):Promise<{root:string;files:number;excluded?:string[]}>; CommitInitialFiles(root:string):Promise<string>; RunAgentContextChat(name:string,path:string,model:string,agentId:number,projectId:number,conversationId:number,author:string,request:ContextRequest,prompt:string,attachments:AttachmentPayload[],followUp:FollowUpInput|null):Promise<collaboration.ChatResult>; SteerAgentChat(key:ChatKeyInput,prompt:string,attachments:AttachmentPayload[],followUp:FollowUpInput|null):Promise<void>; AskAgentSide(name:string,path:string,model:string,agentId:number,projectId:number,conversationId:number,author:string,request:ContextRequest,question:string,inProgress:string):Promise<collaboration.ChatResult>; BrowseRepository():Promise<string>; CurrentRepository():Promise<string>; RunPrompt(name:string,path:string,dir:string,prompt:string):Promise<collaboration.ChatResult>; StopPrompt(name:string):Promise<void>; StopChat(key:ChatKeyInput):Promise<void>; ChatCapacity():Promise<number>; RespondPermission(key:ChatKeyInput,requestId:string,optionId:string):Promise<void>; RespondDecision(key:ChatKeyInput,requestId:string,answer:{action:string;values?:Record<string,string[]>}):Promise<void>; OpenTerminal(name:string,path:string,dir:string):Promise<void> }
type ChatKeyInput={agent_id:number;harness:string;project_id:number;conversation_id?:number};
type AttachmentPayload={name:string;mime_type:string;data:string};
const bridge=()=> (window as unknown as {go?:{cmd?:{HarnessConsole?:ConsoleBridge}}}).go?.cmd?.HarnessConsole;
export interface ConsoleState extends ChatConversation {dir:string;prompt:string;output:string;running:boolean;error:string;activity:string;blocks:ChatBlock[];acpContext?:NativeResult["acpContext"];liveSessionId?:string;chatKey?:ChatKeyInput;harness?:Agent}
const fresh=():ConsoleState=>({...freshConversation(),dir:"",prompt:"",output:"",running:false,error:"",activity:"",blocks:[]});
/** The Harness console page keeps one live output per harness. */
export const consoles:Record<Agent,ConsoleState>={CLAUDE:fresh(),CODEX:fresh()};
/** Every direct conversation has a live output of its own (R-1, ADR-026), so
 * the Owner can chat with any agent while another conversation runs. */
const chats=new Map<string,ConsoleState>();
/** The id of a conversation's live output: its key as the runtime names it. */
export const chatLiveId=(agentId:number,projectId:number,conversationId:number)=>agentId+":"+projectId+":"+conversationId;
const keyLiveId=(k:{agent_id:number;project_id:number;conversation_id?:number})=>chatLiveId(k.agent_id,k.project_id,k.conversation_id??0);
/** The live output of a conversation, created empty on first use. */
export const chatState=(id:string)=>{let c=chats.get(id);if(!c){c=fresh();chats.set(id,c)}return c};
/** The live output behind a live id: a harness console or a conversation. */
export const liveState=(id:string):ConsoleState|undefined=>id==="CLAUDE"||id==="CODEX"?consoles[id]:chats.get(id);
/** Every turn running now, in the console or in a conversation. */
export const runningTurns=()=>[...Object.values(consoles),...chats.values()].filter(c=>c.running);
/** The turns running in direct conversations. */
export const runningChats=()=>[...chats.entries()].filter(([,c])=>c.running).map(([id,state])=>({id,state}));
/** Every running turn with its live id and harness: the consoles and the conversations. */
export const runningLive=()=>[...(["CLAUDE","CODEX"] as Agent[]).map(h=>({id:h as string,harness:h,state:consoles[h]})),...[...chats.entries()].map(([id,state])=>({id,harness:state.harness??"CLAUDE" as Agent,state}))].filter(l=>l.state.running);
/** Stops the turn behind a live output: its conversation, or the harness console. */
export const stopLive=(l:{harness:Agent;state:ConsoleState})=>{const k=l.state.chatKey;return k&&k.agent_id>0?stopChat(String(k.agent_id),String(k.project_id),String(k.conversation_id??0)):stopPrompt(l.harness)};
/** The live output of a direct conversation's turn, if it runs. */
export const liveChat=(agentId:string,projectId:string,conversationId:string)=>{const c=chats.get(chatLiveId(dbId(agentId),dbId(projectId),dbId(conversationId)));return c?.running?c:undefined};
export const pendingBlocks=(c:ConsoleState)=>c.running?c.blocks.filter((b):b is PermissionBlock|DecisionBlock=>(b.kind==="permission"||b.kind==="decision")&&b.status==="pending"):[];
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
// One chat turn runs per conversation, and no more than the runtime's cap run
// at once (R-1, ADR-026). A message over the cap waits here and is sent when a
// turn ends.
let chatCap=3;
const capWaiters:(()=>void)[]=[];
/** Reads the runtime's cap on concurrent chat turns. Until it answers, the default applies. */
export async function loadChatCap(){try{const n=await bridge()?.ChatCapacity?.();if(typeof n==="number"&&n>0)chatCap=n}catch{}}
/** The number of turns running across all conversations. */
export const runningCount=()=>runningTurns().length;
/** Whether another turn would be over the cap. */
export const atCapacity=()=>runningCount()>=chatCap;
/** whenCapacity calls run once a turn may start. */
export function whenCapacity(run:()=>void){if(!atCapacity()){run();return}capWaiters.push(run)}
function released(){const free=Math.max(0,chatCap-runningCount());for(const run of capWaiters.splice(0,free))run()}
export async function runPrompt(name:Agent,override?:string,context?:{request:ContextRequest;model:string;author:string;projectId:string;conversationId:string;attachments?:AttachmentPayload[];followUp?:FollowUpInput}){
 const live=context?chatLiveId(dbId(context.request.agentId),dbId(context.projectId),dbId(context.conversationId)):name,c=context?chatState(live):consoles[name];if(c.running||!(override??c.prompt).trim())return;
 const prompt=override??c.prompt;if(override===undefined){c.prompt="";c.messages.push({author:"You",body:prompt});}c.running=true;c.harness=name;c.error="";c.output="";c.blocks=[];c.activity="Connecting to agent…";c.acpContext=undefined;c.liveSessionId=undefined;c.chatKey=context?{agent_id:dbId(context.request.agentId),harness:"",project_id:dbId(context.projectId),conversation_id:dbId(context.conversationId)}:{agent_id:0,harness:name,project_id:0};
 try{
  const b=bridge();if(!b)throw Error("Native desktop required");
  const raw=context?await b.RunAgentContextChat(name,agentStatus(name).path,context.model,dbId(context.request.agentId),dbId(context.projectId),dbId(context.conversationId),context.author,context.request,prompt,context.attachments??[],context.followUp??null):await b.RunPrompt(name,agentStatus(name).path,c.dir,prompt);
  const r=asResult(raw);
  c.output="";c.error=r.error;
  if(!context){const stored=await readConversation(consoleKey(name));c.messages=stored.messages;if(stored.messages[stored.messages.length-1]?.error===r.error)c.error="";}
  return r;
 }catch(e){c.error=String(e);return {output:"",error:c.error}}finally{c.running=false;c.activity="";c.chatKey=undefined;queueMicrotask(released);for(const b of c.blocks)if((b.kind==="permission"||b.kind==="decision")&&(b.status==="pending"||b.status==="answering"))b.status="stopped"}
}
export async function stopPrompt(name:Agent){await bridge()?.StopPrompt(name)}
/** Stops the turn of one conversation, and no other. */
export async function stopChat(agentId:string,projectId:string,conversationId:string){await bridge()?.StopChat({agent_id:dbId(agentId),harness:"",project_id:dbId(projectId),conversation_id:dbId(conversationId)})}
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
export async function respondPermission(live:string,requestId:string,optionId:string,update:()=>void){
 const c=liveState(live);if(!c)return;const block=c.blocks.find((b):b is PermissionBlock=>b.kind==="permission"&&b.id===requestId);
 if(!c.running||!c.chatKey||!block||block.status!=="pending"||!block.options.some(o=>o.id===optionId))return;
 const b=bridge();if(!b)return;
 block.status="answering";block.optionId=optionId;block.error="";update();
 try{await b.RespondPermission(c.chatKey,requestId,optionId)}
 catch(e){if(block.status==="answering"){block.status="failed";block.error=String(e)}}
 update();
}

const liveDecision=(live:string,id:string)=>{const c=liveState(live);if(!c)return;const block=c.blocks.find((b):b is DecisionBlock=>b.kind==="decision"&&b.id===id);return block&&c.running&&c.chatKey?{c,block}:undefined};
/** Records the Owner's draft for a live form. It sends nothing. */
export function editDecisionField(live:string,id:string,key:string,value:string,checked:boolean){
 const found=liveDecision(live,id);if(!found)return;
 editDecision(found.block,key,value,checked);
 return found.block;
}
/** Sends the Owner's answer to a live form: "accept" with the values the
 * Owner filled, or "decline". The runtime checks it against the form the agent
 * asked; a refused answer leaves the form pending so it can be corrected. */
export async function respondDecision(target:string,id:string,action:"accept"|"decline",update:()=>void){
 const live=liveDecision(target,id);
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

/** subscribeChat routes every native-chat event to the live output of the
 * conversation it names, or to the harness console when it names none. */
export function subscribeChat(update:(live:string,harness:Agent)=>void){const rt=(window as unknown as {runtime?:{EventsOn:(event:string,cb:(e:{name:Agent;kind:string;body:string;key?:{agent_id:number;project_id:number;conversation_id?:number}})=>void)=>void}}).runtime;rt?.EventsOn("native-chat",e=>{const id=e.key&&e.key.agent_id>0?keyLiveId(e.key):e.name,c=liveState(id);if(!c?.running)return;if(e.kind==="acp-usage"){try{c.acpContext=JSON.parse(e.body)??undefined;}catch{return;}}else if(e.kind==="acp-session")c.liveSessionId=e.body||undefined;else if(e.kind==="text"){c.output+=e.body;const last=c.blocks[c.blocks.length-1];if(last?.kind==="text")last.text+=e.body;else c.blocks.push({kind:"text",text:e.body});}else if(e.kind==="tool"){try{const tool=JSON.parse(e.body) as Extract<ChatBlock,{kind:"tool"}>;const old=c.blocks.find(b=>b.kind==="tool"&&b.id===tool.id);if(old?.kind==="tool"){Object.assign(old,{...tool,label:tool.label||old.label});}else c.blocks.push({...tool,kind:"tool"});}catch{return;}}else if(e.kind==="permission"||e.kind==="permission-resolved")permissionEvent(c,e.kind,e.body);else if(e.kind==="decision"||e.kind==="decision-resolved")decisionEvent(c,e.kind,e.body);else if(e.kind==="activity"&&!c.blocks.some(b=>(b.kind==="permission"||b.kind==="decision")&&b.status==="pending"))c.activity=e.body;update(id,e.name)})}
export async function detectProjectTools(){const b=bridge();if(!b)throw Error("Native desktop required");return b.DetectProjectTools()}
export async function scanProjectFolder(path:string){const b=bridge();if(!b)throw Error("Native desktop required");return b.ScanProjectFolder(path)}
export async function initializeRepository(path:string){const b=bridge();if(!b)throw Error("Native desktop required");return b.InitializeRepository(path)}
export async function commitInitialFiles(root:string){const b=bridge();if(!b)throw Error("Native desktop required");return b.CommitInitialFiles(root)}
