import {ChatHistory,RecordChatNote,SaveChatRepository} from "../wailsjs/go/cmd/HarnessConsole";
import {collaboration} from "../wailsjs/go/models";
import {SelectProject,Settings} from "../wailsjs/go/cmd/IssueRuntime";
import {systemChatMessage,type ChatBlock,type ChatMessage} from "./chat-conversation";
import type {NativeResult} from "./native-result";
import {dbId,viewId} from "./views";

export interface ChatKey {agentId:string;harness:string;projectId:string}
export interface StoredConversation {repositoryDir?:string;messages:ChatMessage[];lastResult?:NativeResult}

const available=()=>Boolean((window as unknown as {go?:{cmd?:{HarnessConsole?:unknown}}}).go?.cmd?.HarnessConsole);
export const agentKey=(agentId:string,projectId:string):ChatKey=>({agentId,harness:"",projectId:projectId==="all"?"":projectId});
export const consoleKey=(harness:string):ChatKey=>({agentId:"",harness,projectId:""});
const model=(key:ChatKey)=>collaboration.ChatKey.createFrom({agent_id:dbId(key.agentId),harness:key.harness,project_id:dbId(key.projectId)});

export async function readConversation(key:ChatKey):Promise<StoredConversation>{
 if(!available())return {messages:[]};
 const stored=await ChatHistory(model(key));
 const session=stored.latest_session;
 return {
  repositoryDir:stored.repository_dir||undefined,
  messages:(stored.messages??[]).map(m=>({
   ...(m.sender_type==="SYSTEM"?{...systemChatMessage(m.content,m.created_at),markdown:false}:{author:m.sender_type==="HUMAN"?"You":m.sender,body:m.content,at:m.created_at}),
   error:m.metadata?.error,
   blocks:(m.metadata?.blocks??[]).map(b=>b.kind==="TOOL"
    ?{kind:"tool",id:b.id,label:b.label??"",status:(b.status??"").toLowerCase(),output:b.output??""}
    :{kind:"text",text:b.text??""}) as ChatBlock[],
  })),
  lastResult:session?.session_id?{output:"",error:"",sessionId:session.session_id,
   acpContext:session.context_size?{used:session.context_used??0,size:session.context_size}:undefined}:undefined,
 };
}
export async function recordNote(key:ChatKey,prompt:string,reply:string):Promise<void>{
 if(available())await RecordChatNote(model(key),prompt,reply);
}
export async function saveRepository(key:ChatKey,directory:string):Promise<void>{
 if(available())await SaveChatRepository(model(key),directory);
}

const desktop=()=>Boolean((window as unknown as {go?:{cmd?:{IssueRuntime?:unknown}}}).go?.cmd?.IssueRuntime);
export async function readSelectedProject():Promise<string>{return desktop()?viewId((await Settings()).project_id)||"all":""}
export async function saveSelectedProject(projectId:string):Promise<void>{if(desktop())await SelectProject(dbId(projectId))}
