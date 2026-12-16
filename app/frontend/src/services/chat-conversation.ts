export type ChatBlock = {kind:"text";text:string}|{kind:"tool";id:string;label:string;status:string;output:string};
export interface ChatAvatar {initial:string;tone:"human"|"claude"|"codex"|"agent"|"system";title:string}
export interface ChatMessage {
 author:string;
 body:string;
 blocks?:ChatBlock[];
 error?:string;
 footer?:string;
 markdown?:boolean;
 at?:string;
 avatar?:ChatAvatar;
}
export function agentChatAvatar(name:string,harness?:string,duty?:string):ChatAvatar {
 const provider=harness?.toLowerCase();
 const tone=provider==="claude"||provider==="codex"?provider:"agent";
 const initial=Array.from(name.trim())[0]?.toUpperCase()||"?";
 return {initial,tone,title:[name,duty,harness].filter(Boolean).join(" · ")};
}
export function systemChatMessage(body:string,at?:string):ChatMessage {
 return {author:"System",body,at,markdown:true,avatar:{initial:"S",tone:"system",title:"System-generated message"}};
}
export interface ChatConversation {messages:ChatMessage[];error:string;loaded?:boolean;loading?:boolean}
export function freshConversation():ChatConversation{return {messages:[],error:""}}
