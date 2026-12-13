// Director Chat usage, kept apart from issue executions. A chat reply is not an
// execution, so its usage is never added to an execution's totals; the Go side
// stores it once per reply, and unknown stays unknown rather than zero.
import { escapeHTML as e } from "../components/primitives";
import { agentLabel } from "./agent-connection";

export interface ChatProviderUsage {
 provider:string;replies:number;inputTokens:number;cacheReadTokens:number;cacheWriteTokens:number;
 outputTokens:number;costReplies:number;costUsd:number;
}
export interface ChatUsageSummary {providers:ChatProviderUsage[];unrecorded:number}

let summary:ChatUsageSummary|null=null;
let failed=false;

export const chatUsageSummary=()=>summary;
export const hasChatUsage=()=>!!summary&&summary.providers.some(p=>p.replies>0);

export async function loadChatUsage():Promise<void>{
 const api=(window as unknown as {go?:{cmd?:{HarnessConsole?:{ChatUsage():Promise<ChatUsageSummary>}}}}).go?.cmd?.HarnessConsole;
 if(!api?.ChatUsage)return;
 try{summary=await api.ChatUsage();failed=false;}catch{failed=true;}
}

const count=(n:number)=>n.toLocaleString("en-US");

/** The cost cell: a figure only for replies that reported one. */
export function chatCostLabel(p:ChatProviderUsage):string{
 if(p.costReplies===0)return "Not reported";
 const cost="$"+p.costUsd.toFixed(4);
 return p.costReplies<p.replies?cost+" ("+p.costReplies+" of "+p.replies+" replies reported a cost)":cost;
}

export function renderChatUsage():string{
 if(failed)return '<section class="home-section"><h2>Director Chat</h2><p class="note">Chat usage could not be read.</p></section>';
 if(!summary||!hasChatUsage())return "";
 const rows=summary.providers.filter(p=>p.replies>0).map(p=>
  "<tr><td>"+e(agentLabel(p.provider))+"</td><td>"+count(p.replies)+"</td><td>"+count(p.inputTokens)+"</td><td>"+count(p.cacheReadTokens)+"</td><td>"+
  count(p.cacheWriteTokens)+"</td><td>"+count(p.outputTokens)+"</td><td>"+e(chatCostLabel(p))+"</td></tr>").join("");
 const note=summary.unrecorded>0?" "+summary.unrecorded+(summary.unrecorded===1?" chat reply has":" chat replies have")+" no usage record: it was sent before usage was kept, or the harness reported none.":"";
 return '<section class="home-section" data-chat-usage><h2>Director Chat</h2><div class="overflow"><table><thead><tr><th>Harness</th><th>Replies</th><th>Input</th><th>Cache read</th><th>Cache write</th><th>Output</th><th>Estimated cost</th></tr></thead><tbody>'+
  rows+'</tbody></table></div><p class="note">Chat replies are counted here once and apart from issue executions; they are never added to execution totals. Tokens are as the harness reported them.'+note+'</p></section>';
}
