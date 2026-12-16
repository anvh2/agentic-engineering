import type {NativeResult} from "./native-result";
import type {collaboration} from "../wailsjs/go/models";
import {dbId} from "./views";
import {freshConversation,type ChatConversation,type ChatBlock} from "./chat-conversation";
import type { Agent } from "../types";
import { agentStatus } from "./agent-connection";
import { consoleKey, readConversation } from "./chat-history";
interface ContextRequest {repositoryDir?:string;agentId:string;root:string;role:string;languages:string[];assigned:string[];task:string}
interface ConsoleBridge { DetectProjectTools():Promise<{name:string;path:string}[]>; ScanProjectFolder(path:string):Promise<string[]>; RunAgentContextChat(name:string,path:string,model:string,agentId:number,projectId:number,author:string,request:ContextRequest,prompt:string):Promise<collaboration.ChatResult>; BrowseRepository():Promise<string>; CurrentRepository():Promise<string>; RunPrompt(name:string,path:string,dir:string,prompt:string):Promise<collaboration.ChatResult>; StopPrompt(name:string):Promise<void>; AnswerPermission(name:string,id:string,allow:boolean):Promise<void>; OpenTerminal(name:string,path:string,dir:string):Promise<void> }
const bridge=()=> (window as unknown as {go?:{cmd?:{HarnessConsole?:ConsoleBridge}}}).go?.cmd?.HarnessConsole;
interface ConsoleState extends ChatConversation {dir:string;prompt:string;output:string;running:boolean;error:string;activity:string;blocks:ChatBlock[];acpContext?:NativeResult["acpContext"]}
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
 output:r.output,error:r.error,sessionId:r.session_id,sessionReused:r.session_reused,commands:r.commands??[],acpUsage:r.acp_usage,acpContext:r.acp_context,
});
export async function runPrompt(name:Agent,override?:string,context?:{request:ContextRequest;model:string;author:string;projectId:string}){
 const c=consoles[name];if(c.running||!(override??c.prompt).trim())return;
 const prompt=override??c.prompt;if(override===undefined){c.prompt="";c.messages.push({author:"You",body:prompt});}c.running=true;c.error="";c.output="";c.blocks=[];c.activity="Connecting to agent…";c.acpContext=undefined;
 try{
  const b=bridge();if(!b)throw Error("Native desktop required");
  const raw=context?await b.RunAgentContextChat(name,agentStatus(name).path,context.model,dbId(context.request.agentId),dbId(context.projectId),context.author,context.request,prompt):await b.RunPrompt(name,agentStatus(name).path,c.dir,prompt);
  const r=asResult(raw);
  c.output="";c.error=r.error;
  if(!context){const stored=await readConversation(consoleKey(name));c.messages=stored.messages;if(stored.messages[stored.messages.length-1]?.error===r.error)c.error="";}
  return r;
 }catch(e){c.error=String(e);return {output:"",error:c.error}}finally{c.running=false;c.activity=""}
}
export async function stopPrompt(name:Agent){await bridge()?.StopPrompt(name)}
/** Answers one pending permission request of the running Chat turn: allow it once or reject it. */
export async function answerPermission(name:Agent,id:string,allow:boolean){const b=bridge();if(!b)throw Error("Native desktop required");await b.AnswerPermission(name,id,allow)}
/** Inserts or updates a permission card from a "permission" chat event. */
export function applyPermissionEvent(blocks:ChatBlock[],body:string){let card:{id?:unknown;title?:unknown;kind?:unknown;paths?:unknown;state?:unknown;reason?:unknown};try{card=JSON.parse(body)}catch{return false}if(typeof card.id!=="string"||typeof card.state!=="string")return false;const next:Extract<ChatBlock,{kind:"permission"}>={kind:"permission",id:card.id,title:typeof card.title==="string"?card.title:"Tool call",toolKind:typeof card.kind==="string"?card.kind:undefined,paths:Array.isArray(card.paths)?card.paths.filter((p):p is string=>typeof p==="string"):[],state:card.state as Extract<ChatBlock,{kind:"permission"}>["state"],reason:typeof card.reason==="string"?card.reason:undefined};const old=blocks.find(b=>b.kind==="permission"&&b.id===next.id);if(old)Object.assign(old,next);else blocks.push(next);return true}
export async function openTerminal(name:Agent){const b=bridge();if(!b)throw Error("Native desktop required");await b.OpenTerminal(name,agentStatus(name).path,consoles[name].dir)}

export function subscribeChat(update:(name:Agent)=>void){const rt=(window as unknown as {runtime?:{EventsOn:(event:string,cb:(e:{name:Agent;kind:string;body:string})=>void)=>void}}).runtime;rt?.EventsOn("native-chat",e=>{const c=consoles[e.name];if(!c?.running)return;if(e.kind==="acp-usage"){try{c.acpContext=JSON.parse(e.body)??undefined;}catch{return;}}else if(e.kind==="text"){c.output+=e.body;const last=c.blocks[c.blocks.length-1];if(last?.kind==="text")last.text+=e.body;else c.blocks.push({kind:"text",text:e.body});}else if(e.kind==="tool"){try{const tool=JSON.parse(e.body) as Extract<ChatBlock,{kind:"tool"}>;const old=c.blocks.find(b=>b.kind==="tool"&&b.id===tool.id);if(old?.kind==="tool"){Object.assign(old,{...tool,label:tool.label||old.label});}else c.blocks.push({...tool,kind:"tool"});}catch{return;}}else if(e.kind==="permission"){if(!applyPermissionEvent(c.blocks,e.body))return;}else if(e.kind==="activity")c.activity=e.body;update(e.name)})}
export async function detectProjectTools(){const b=bridge();if(!b)throw Error("Native desktop required");return b.DetectProjectTools()}
export async function scanProjectFolder(path:string){const b=bridge();if(!b)throw Error("Native desktop required");return b.ScanProjectFolder(path)}
