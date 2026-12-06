export type ChatBlock = {kind:"text";text:string}|{kind:"tool";id:string;label:string;status:string;output:string};
export interface ChatMessage {author:string;body:string;blocks?:ChatBlock[];error?:string;/** Trusted markup the caller built, shown under the message. */footer?:string}
export interface ChatConversation {messages:ChatMessage[];error:string;loaded?:boolean;loading?:boolean}
export function freshConversation():ChatConversation{return {messages:[],error:""}}
