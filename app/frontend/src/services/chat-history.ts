import {ArchiveChatConversation,ChatConversations,ChatHistory,DeleteChatConversation,NewChatConversation,RecordChatNote,RenameChatConversation,RestoreChatConversation,SaveChatRepository} from "../wailsjs/go/cmd/HarnessConsole";
import {collaboration} from "../wailsjs/go/models";
import {SelectProject,Settings} from "../wailsjs/go/cmd/IssueRuntime";
import {automaticFollowUp,systemChatMessage,type ChatBlock,type ChatMessage} from "./chat-conversation";
import type {NativeResult} from "./native-result";
import {dbId,viewId} from "./views";
import {storedView} from "./chat-attachments";

export interface ChatKey {agentId:string;harness:string;projectId:string;conversationId?:string}
export interface ConversationSummary {id:string;title:string;archived:boolean;messages:number;updatedAt:string}
export interface StoredConversation {conversationId?:string;title?:string;archived?:boolean;repositoryDir?:string;messages:ChatMessage[];lastResult?:NativeResult}

const available=()=>Boolean((window as unknown as {go?:{cmd?:{HarnessConsole?:unknown}}}).go?.cmd?.HarnessConsole);
export const agentKey=(agentId:string,projectId:string,conversationId=""):ChatKey=>({agentId,harness:"",projectId:projectId==="all"?"":projectId,conversationId});
export const consoleKey=(harness:string):ChatKey=>({agentId:"",harness,projectId:""});
const model=(key:ChatKey)=>collaboration.ChatKey.createFrom({agent_id:dbId(key.agentId),harness:key.harness,project_id:dbId(key.projectId),conversation_id:dbId(key.conversationId??"")});

export async function readConversation(key:ChatKey):Promise<StoredConversation>{
 if(!available())return {messages:[]};
 const stored=await ChatHistory(model(key));
 const session=stored.latest_session;
 return {
  conversationId:stored.conversation_id?viewId(stored.conversation_id):undefined,title:stored.title||undefined,archived:Boolean(stored.archived),
  repositoryDir:stored.repository_dir||undefined,
  messages:(stored.messages??[]).map(m=>({
   ...(m.sender_type==="SYSTEM"?{...systemChatMessage(m.content,m.created_at),markdown:false}
    :m.metadata?.follow_up?.automatic?automaticFollowUp(m.content,m.created_at)
    :{author:m.sender_type==="HUMAN"?"You":m.sender,body:m.content,at:m.created_at}),
   error:m.metadata?.error,
   attachments:(m.metadata?.attachments??[]).map(a=>storedView(a.name,a.mime_type??"",a.size)),
   steered:Boolean(m.metadata?.steered),
   // A stored permission or Decision card (APPROVAL) shows like a tool call:
   // what was asked, and what the Owner chose as its output.
   blocks:(m.metadata?.blocks??[]).map(b=>b.kind==="TOOL"||b.kind==="APPROVAL"
    ?{kind:"tool",id:b.id,label:b.label??"",status:(b.status??"").toLowerCase(),output:b.output??""}
    :{kind:"text",text:b.text??""}) as ChatBlock[],
  })),
  lastResult:session?.session_id?{output:"",error:"",sessionId:session.session_id,
   // Only a stored list replaces the commands the last run reported.
   ...(session.commands?.length?{commands:session.commands.map(c=>({name:c.name,description:c.description??"",hint:c.hint||undefined}))}:{}),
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

const summary=(c:collaboration.ConversationSummary):ConversationSummary=>({id:viewId(c.id),title:c.title,archived:Boolean(c.archived),messages:c.messages??0,updatedAt:String(c.updated_at??"")});
export async function listConversations(key:ChatKey):Promise<ConversationSummary[]>{return available()?((await ChatConversations(model(key)))??[]).map(summary):[]}
export async function startConversation(key:ChatKey):Promise<ConversationSummary>{return summary(await NewChatConversation(model(key)))}
export const renameConversation=(key:ChatKey,title:string)=>RenameChatConversation(model(key),title);
export const archiveConversation=(key:ChatKey)=>ArchiveChatConversation(model(key));
export const restoreConversation=(key:ChatKey)=>RestoreChatConversation(model(key));


export async function deleteConversation(key:ChatKey):Promise<void>{
 if(typeof (window as any).go?.cmd?.HarnessConsole?.DeleteChatConversation!=="function")throw Error("Deleting conversations requires the updated desktop build.");
 await DeleteChatConversation(model(key));
}
