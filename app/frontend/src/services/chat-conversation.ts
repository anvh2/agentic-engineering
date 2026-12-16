export type PermissionState = "pending"|"allowed"|"rejected"|"cancelled"|"refused";
export type ChatBlock = {kind:"text";text:string}|{kind:"tool";id:string;label:string;status:string;output:string}|{kind:"permission";id:string;title:string;toolKind?:string;paths:string[];state:PermissionState;reason?:string};
export interface ChatAvatar {initial:string;tone:"human"|"claude"|"codex"|"agent";title:string}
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
export interface ChatConversation {messages:ChatMessage[];error:string;loaded?:boolean;loading?:boolean}
export function freshConversation():ChatConversation{return {messages:[],error:""}}
