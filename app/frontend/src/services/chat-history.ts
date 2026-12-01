// Stored conversations. Go writes them around each native run; the view reads
// them back and never keeps its own copy as the record.
import {ChatHistory,RecordChatNote,SaveChatRepository} from "../wailsjs/go/cmd/HarnessConsole";
import {chat} from "../wailsjs/go/models";
import {SelectedProject} from "../wailsjs/go/cmd/IssueRuntime";
import type {ChatBlock,ChatMessage} from "./chat-conversation";
import type {NativeResult} from "./native-result";

export interface ChatKey {agentId:string;harness:string;projectId:string}
export interface StoredConversation {repositoryDir?:string;messages:ChatMessage[];lastResult?:NativeResult}

const available=()=>Boolean((window as unknown as {go?:{cmd?:{HarnessConsole?:unknown}}}).go?.cmd?.HarnessConsole);
export const agentKey=(agentId:string,projectId:string):ChatKey=>({agentId,harness:"",projectId:projectId==="all"?"":projectId});
export const consoleKey=(harness:string):ChatKey=>({agentId:"",harness,projectId:""});
const model=(key:ChatKey)=>chat.Key.createFrom(key);

export async function readConversation(key:ChatKey):Promise<StoredConversation>{
 if(!available())return {messages:[]};
 const stored=await ChatHistory(model(key));
 const session=stored.lastSession as unknown as Partial<NativeResult>|undefined;
 return {
  repositoryDir:stored.repositoryDir||undefined,
  messages:(stored.messages??[]).map(m=>({author:m.author,body:m.body,blocks:(m.blocks??[]) as unknown as ChatBlock[],error:m.error})),
  lastResult:session?.sessionId?{output:"",error:"",...session}:undefined,
 };
}
export async function recordNote(key:ChatKey,prompt:string,reply:string):Promise<void>{
 if(available())await RecordChatNote(model(key),prompt,reply);
}
export async function saveRepository(key:ChatKey,directory:string):Promise<void>{
 if(available())await SaveChatRepository(model(key),directory);
}

const desktop=()=>Boolean((window as unknown as {go?:{cmd?:{IssueRuntime?:unknown}}}).go?.cmd?.IssueRuntime);
export async function readSelectedProject():Promise<string>{return desktop()?SelectedProject("",false):""}
export async function saveSelectedProject(projectId:string):Promise<void>{if(desktop())await SelectedProject(projectId,true)}
