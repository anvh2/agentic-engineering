import {IssueConversation} from "../wailsjs/go/cmd/IssueRuntime";
import {dbId,toMessage,type ConversationAttempt,type ConversationMessage} from "./views";

const pageSize=50;

export type ConversationStatus="loading"|"ready"|"error";
export interface IssueConversationState {
 project:string;
 issueId:string;
 attempt:number;
 status:ConversationStatus;
 error:string;
 messages:ConversationMessage[];
 attempts:ConversationAttempt[];
 hasMore:boolean;
 loadingEarlier:boolean;
}

const states=new Map<string,IssueConversationState>();
const inflight=new Set<string>();
const stale=new Set<string>();
const key=(issueId:string,attempt:number)=>issueId+"|"+attempt;

export const conversationState=(issueId:string,attempt:number)=>states.get(key(issueId,attempt));
const available=()=>Boolean((window as unknown as {go?:{cmd?:{IssueRuntime?:unknown}}}).go?.cmd?.IssueRuntime);

export function mergeNewest(loaded:ConversationMessage[],newest:ConversationMessage[]):ConversationMessage[]{
 if(!newest.length)return loaded;
 const first=newest[0].seq;
 return [...loaded.filter(m=>m.seq<first),...newest];
}

async function readNewest(state:IssueConversationState,changed:()=>void){
 const id=key(state.issueId,state.attempt);
 if(inflight.has(id)){stale.add(id);return;}
 inflight.add(id);
 try{
  do{
   stale.delete(id);
   const page=await IssueConversation(dbId(state.project),dbId(state.issueId),state.attempt,0,pageSize);
   const newest=(page.messages??[]).map(toMessage);
   const olderLoaded=newest.length>0&&state.messages.some(m=>m.seq<newest[0].seq);
   state.messages=mergeNewest(state.messages,newest);
   state.attempts=(page.attempts??[]).map(a=>({attempt:a.number,messages:a.messages,lastSeq:a.last_message_id}));
   state.hasMore=olderLoaded?state.hasMore:page.has_more;
   state.status="ready";state.error="";
  }while(stale.has(id));
 }catch(error){
  state.status="error";state.error=String(error);
 }finally{
  inflight.delete(id);
  changed();
 }
}

export function ensureIssueConversation(project:string,issueId:string,attempt:number,changed:()=>void){
 if(!available()||states.has(key(issueId,attempt)))return;
 const state:IssueConversationState={project,issueId,attempt,status:"loading",error:"",messages:[],attempts:[],hasMore:false,loadingEarlier:false};
 states.set(key(issueId,attempt),state);
 void readNewest(state,changed);
}

export function retryIssueConversation(issueId:string,attempt:number,changed:()=>void){
 const state=states.get(key(issueId,attempt));
 if(!state||state.status==="loading")return;
 state.status="loading";state.error="";changed();
 void readNewest(state,changed);
}

export function refreshIssueConversation(issueId:string,changed:()=>void){
 for(const state of states.values()){
  if(state.issueId===issueId&&state.status!=="loading")void readNewest(state,changed);
 }
}

export async function loadEarlierMessages(issueId:string,attempt:number,changed:()=>void){
 const state=states.get(key(issueId,attempt));
 if(!state||!state.hasMore||state.loadingEarlier||!state.messages.length)return;
 state.loadingEarlier=true;changed();
 try{
  const page=await IssueConversation(dbId(state.project),dbId(issueId),attempt,state.messages[0].seq,pageSize);
  const known=new Set(state.messages.map(m=>m.seq));
  state.messages=[...(page.messages??[]).map(toMessage).filter(m=>!known.has(m.seq)),...state.messages];
  state.hasMore=page.has_more;
  state.error="";
 }catch(error){
  state.error=String(error);
 }finally{
  state.loadingEarlier=false;
  changed();
 }
}
