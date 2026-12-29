import type {AttachmentView} from "./chat-attachments";
export interface PermissionChoice {id:string;name:string;kind:string}
/** A live permission request raised by the agent during this turn. status is
 * "pending" until the Owner answers, then the outcome reported by the runtime. */
export interface PermissionBlock {kind:"permission";id:string;toolCallId?:string;title:string;toolKind?:string;input?:string;options:PermissionChoice[];expiresAt?:string;status:string;optionId?:string;optionKind?:string;error?:string}
export interface DecisionOption {value:string;label:string;description?:string}
export interface DecisionField {key:string;title?:string;description?:string;kind:"single"|"multi"|"text"|"boolean"|"number";options?:DecisionOption[];required?:boolean;custom?:{key:string;title?:string;description?:string};default?:string[];min?:number;max?:number;integer?:boolean}
/** A live form the agent asked the Owner during this turn. values holds the
 * Owner's draft until it is sent; status is "pending" until answered, then the
 * outcome reported by the runtime, and action says how an answered form ended. */
export interface DecisionBlock {kind:"decision";id:string;title?:string;message:string;fields:DecisionField[];expiresAt?:string;status:string;action?:string;values:Record<string,string[]>;error?:string;/** Antra asks for an approval: accepting carries out what message lists. */confirm?:boolean}
export type ChatBlock = {kind:"text";text:string}|{kind:"tool";id:string;label:string;status:string;output:string}|PermissionBlock|DecisionBlock;
export interface ChatAvatar {initial:string;tone:"human"|"claude"|"codex"|"agent"|"system";title:string;color?:string}
export interface ChatMessage {
 author:string;
 body:string;
 /** Files sent with the message. */
 attachments?:AttachmentView[];
 /** Sent while the agent's turn ran, into that turn. */
 steered?:boolean;
 /** Waiting to be sent when the running turn ends. */
 queued?:boolean;
 /** waiting names what a message waits for before it is sent, such as a harness busy in another conversation. */
 waiting?:string;
 /** The slash command this message answers, shown in the command style. */
 commandReply?:string;
 blocks?:ChatBlock[];
 error?:string;
 footer?:string;
 markdown?:boolean;
 at?:string;
 avatar?:ChatAvatar;
}
const agentPalette = [
 "#344050","#493b40","#353f39","#41394d",
 "#4b4037","#343e47","#47454e","#344445",
 "#473a45","#3e4336","#3b3d50","#4a3e3a",
 "#364238","#43404c","#3b414b","#444133",
] as const;
const rolePalette:Record<string,string>={architect:"#3b3d50",developer:"#344050",lead:"#4b4037",reviewer:"#3e4336"};
const providerPalette={claude:"#624536",codex:"#34484a"} as const;

function avatarInitial(name:string):string {
 return Array.from(name.trim())[0]?.toUpperCase()||"?";
}
function agentAvatarColor(identity:string):string {
 if (/^[1-9][0-9]*$/.test(identity)) {
  const slot=Array.from(identity).reduce((value,digit)=>(value*10+Number(digit))%agentPalette.length,0);
  return agentPalette[(slot+agentPalette.length-1)%agentPalette.length];
 }
 let hash=2166136261;
 for (const character of identity) hash=Math.imul(hash^(character.codePointAt(0)??0),16777619);
 return agentPalette[(hash>>>0)%agentPalette.length];
}
export function agentChatAvatar(name:string,harness?:string,duty?:string,agentId?:string):ChatAvatar {
 const provider=harness?.toLowerCase();
 const tone=provider==="claude"||provider==="codex"?provider:"agent";
 return {initial:avatarInitial(name),tone,title:[name,duty,harness].filter(Boolean).join(" · "),color:agentAvatarColor(agentId||name.trim().toLowerCase())};
}
export function roleAvatar(name:string):ChatAvatar {
 return {initial:avatarInitial(name),tone:"agent",title:name,color:Object.entries(rolePalette).find(([key])=>key===name.trim().toLowerCase())?.[1]??"#3b414b"};
}
export function harnessAvatar(harness:string,name:string):ChatAvatar {
 const provider=harness.toLowerCase();
 const tone=provider==="claude"||provider==="codex"?provider:"agent";
 return {initial:avatarInitial(name),tone,title:name,color:tone==="agent"?"#3b414b":providerPalette[tone]};
}
export function systemChatMessage(body:string,at?:string):ChatMessage {
 return {author:"System",body,at,markdown:true,avatar:{initial:"S",tone:"system",title:"System-generated message"}};
}
/** automaticFollowUp is a prompt Antra sent the Lead about its objective, shown
 * as Antra's, never as the Owner's (ADR-024). */
export function automaticFollowUp(body:string,at?:string):ChatMessage {
 return {author:"Antra · follow-up",body,at,markdown:true,avatar:{initial:"A",tone:"system",title:"Automatic follow-up about a running objective"}};
}
export interface ChatConversation {messages:ChatMessage[];error:string;loaded?:boolean;loading?:boolean}
export function freshConversation():ChatConversation{return {messages:[],error:""}}
