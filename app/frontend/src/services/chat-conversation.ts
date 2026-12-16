export type ChatBlock = {kind:"text";text:string}|{kind:"tool";id:string;label:string;status:string;output:string};
export interface ChatAvatar {initial:string;tone:"human"|"claude"|"codex"|"agent"|"system";title:string;hue?:number}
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
function agentAvatarHue(identity:string):number {
 // Sequential registry IDs land far apart on the colour wheel.
 if (/^[1-9][0-9]*$/.test(identity)) {
  const offset=Array.from(identity).reduce((value,digit)=>(value*10+Number(digit))%360,0);
  return (offset*137+24)%360;
 }
 let hash=2166136261;
 for (const character of identity) hash=Math.imul(hash^character.codePointAt(0)!,16777619);
 return (hash>>>0)%360;
}
export function agentChatAvatar(name:string,harness?:string,duty?:string,agentId?:string):ChatAvatar {
 const provider=harness?.toLowerCase();
 const tone=provider==="claude"||provider==="codex"?provider:"agent";
 const initial=Array.from(name.trim())[0]?.toUpperCase()||"?";
 return {initial,tone,title:[name,duty,harness].filter(Boolean).join(" · "),hue:agentAvatarHue(agentId||name.trim().toLowerCase())};
}
export function systemChatMessage(body:string,at?:string):ChatMessage {
 return {author:"System",body,at,markdown:true,avatar:{initial:"S",tone:"system",title:"System-generated message"}};
}
export interface ChatConversation {messages:ChatMessage[];error:string;loaded?:boolean;loading?:boolean}
export function freshConversation():ChatConversation{return {messages:[],error:""}}
