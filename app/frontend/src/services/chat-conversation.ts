export type ChatBlock = {kind:"text";text:string}|{kind:"tool";id:string;label:string;status:string;output:string};
/** Who a message is from, for the avatar: a tone that selects its colour and a hover title. */
export interface ChatAvatar {initial:string;tone:"human"|"claude"|"codex"|"agent";title:string}
export interface ChatMessage {
 author:string;
 body:string;
 blocks?:ChatBlock[];
 error?:string;
 /** Trusted markup the caller built, shown under the message. */
 footer?:string;
 /** Render the body as safe Markdown. Direct Chat leaves it unset and shows plain text. */
 markdown?:boolean;
 /** When the message was written, as an RFC 3339 time. */
 at?:string;
 /** Overrides the avatar derived from the author name. */
 avatar?:ChatAvatar;
}
export interface ChatConversation {messages:ChatMessage[];error:string;loaded?:boolean;loading?:boolean}
export function freshConversation():ChatConversation{return {messages:[],error:""}}
