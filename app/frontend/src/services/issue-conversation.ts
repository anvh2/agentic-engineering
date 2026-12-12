// Issue conversations are read on demand, one bounded page at a time. The
// execution view does not carry history, so an execution refresh costs the same
// however long a conversation grows: it re-reads only the newest page of a
// conversation that is already open.
import {IssueConversation} from "../wailsjs/go/cmd/IssueRuntime";
import type {collaboration} from "../wailsjs/go/models";

const pageSize=50;

export type ConversationStatus="loading"|"ready"|"error";
export interface IssueConversationState {
 project:string;
 issueId:string;
 /** Zero reads every attempt. */
 attempt:number;
 status:ConversationStatus;
 error:string;
 messages:collaboration.ConversationMessage[];
 attempts:collaboration.ConversationAttempt[];
 hasMore:boolean;
 loadingEarlier:boolean;
}

const states=new Map<string,IssueConversationState>();
const inflight=new Set<string>();
const stale=new Set<string>();
const key=(issueId:string,attempt:number)=>issueId+"|"+attempt;

export const conversationState=(issueId:string,attempt:number)=>states.get(key(issueId,attempt));
const available=()=>Boolean((window as unknown as {go?:{cmd?:{IssueRuntime?:unknown}}}).go?.cmd?.IssueRuntime);

/**
 * Keeps what is already loaded and replaces the newest page. A page read after a
 * refresh overlaps the loaded tail, so messages are matched by sequence.
 */
export function mergeNewest(loaded:collaboration.ConversationMessage[],newest:collaboration.ConversationMessage[]):collaboration.ConversationMessage[]{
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
   const page=await IssueConversation(state.project,state.issueId,state.attempt,0,pageSize);
   const newest=page.messages??[];
   const olderLoaded=newest.length>0&&state.messages.some(m=>m.seq<newest[0].seq);
   state.messages=mergeNewest(state.messages,newest);
   state.attempts=page.attempts??[];
   // Whether older messages exist is known from the page that reached furthest back.
   state.hasMore=olderLoaded?state.hasMore:page.hasMore;
   state.status="ready";state.error="";
  }while(stale.has(id));
 }catch(error){
  state.status="error";state.error=String(error);
 }finally{
  inflight.delete(id);
  changed();
 }
}

/** Reads a conversation the first time it is shown; later calls are free. */
export function ensureIssueConversation(project:string,issueId:string,attempt:number,changed:()=>void){
 if(!available()||states.has(key(issueId,attempt)))return;
 const state:IssueConversationState={project,issueId,attempt,status:"loading",error:"",messages:[],attempts:[],hasMore:false,loadingEarlier:false};
 states.set(key(issueId,attempt),state);
 void readNewest(state,changed);
}

/** Reads again after a failure. */
export function retryIssueConversation(issueId:string,attempt:number,changed:()=>void){
 const state=states.get(key(issueId,attempt));
 if(!state||state.status==="loading")return;
 state.status="loading";state.error="";changed();
 void readNewest(state,changed);
}

/** Re-reads the newest page of every open conversation of an issue. */
export function refreshIssueConversation(issueId:string,changed:()=>void){
 for(const state of states.values()){
  if(state.issueId===issueId&&state.status!=="loading")void readNewest(state,changed);
 }
}

/** Reads the page before the oldest loaded message. */
export async function loadEarlierMessages(issueId:string,attempt:number,changed:()=>void){
 const state=states.get(key(issueId,attempt));
 if(!state||!state.hasMore||state.loadingEarlier||!state.messages.length)return;
 state.loadingEarlier=true;changed();
 try{
  const page=await IssueConversation(state.project,issueId,attempt,state.messages[0].seq,pageSize);
  const known=new Set(state.messages.map(m=>m.seq));
  state.messages=[...(page.messages??[]).filter(m=>!known.has(m.seq)),...state.messages];
  state.hasMore=page.hasMore;
  state.error="";
 }catch(error){
  state.error=String(error);
 }finally{
  state.loadingEarlier=false;
  changed();
 }
}
