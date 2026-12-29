/** A direct chat trace is routed as "chat:<project>:<agent>:<conversation>"; zero is no project. */
export function chatTraceRef(projectId:string|number,agentId:string|number,conversationId:string|number):string{
 const id=(v:string|number)=>/^\d+$/.test(String(v))?String(Number(v)):"0";
 return "chat:"+id(projectId)+":"+id(agentId)+":"+id(conversationId);
}
export function parseChatTraceRef(ref:string):{projectId:number;agentId:number;conversationId:number}|null{
 const m=/^chat:(\d+):(\d+):(\d+)$/.exec(ref);
 if(!m||Number(m[2])===0||Number(m[3])===0)return null;
 return {projectId:Number(m[1]),agentId:Number(m[2]),conversationId:Number(m[3])};
}
export const isChatTraceRef=(ref:string)=>ref.startsWith("chat:");
/** The trace of one direct conversation, or null while it has no stored reply or no stored IDs. */
export function chatTraceTarget(projectFilter:string,agentId:string,conversationId:string,hasReply:boolean):string|null{
 if(!hasReply||!/^\d+$/.test(agentId)||!/^\d+$/.test(conversationId))return null;
 const ref=chatTraceRef(projectFilter==="all"?0:projectFilter,agentId,conversationId);
 return parseChatTraceRef(ref)?ref:null;
}
export function originMatches(r:{origin?:string},origin:string):boolean{return origin==="All origins"||(origin==="Direct chat")===(r.origin==="CHAT");}
export function originLabel(r:{origin?:string}):string{return r.origin==="CHAT"?"Direct chat":"Issue";}
