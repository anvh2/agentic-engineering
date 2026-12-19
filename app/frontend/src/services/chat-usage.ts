import { escapeHTML as e } from "../components/primitives";
import { agentLabel } from "./agent-connection";

export interface ChatProviderUsage {
 provider:string;replies:number;tokenReplies:number;inputTokens:number;cacheReadTokens:number;cacheWriteTokens:number;
 outputTokens:number;costReplies:number;costUsd:number;
}
// The shape the desktop binding returns (Go's ChatUsageRow JSON).
interface ChatUsageRow {harness:string;replies:number;token_replies?:number;input:number;cache_read:number;cache_write:number;output:number;cost_replies:number;cost_micro_usd:number}

export function providerUsage(r:ChatUsageRow):ChatProviderUsage{
 return {provider:r.harness,replies:r.replies,tokenReplies:r.token_replies??0,inputTokens:r.input,cacheReadTokens:r.cache_read,
  cacheWriteTokens:r.cache_write,outputTokens:r.output,costReplies:r.cost_replies,costUsd:r.cost_micro_usd/1e6};
}
export interface ChatUsageSummary {providers:ChatProviderUsage[];unrecorded:number}

let summary:ChatUsageSummary|null=null;
let failed=false;

export const chatUsageSummary=()=>summary;
export const hasChatUsage=()=>!!summary&&summary.providers.some(p=>p.replies>0);

export async function loadChatUsage():Promise<void>{
 const api=(window as unknown as {go?:{cmd?:{HarnessConsole?:{ChatUsage():Promise<{providers:ChatUsageRow[]|null;unrecorded:number}>}}}}).go?.cmd?.HarnessConsole;
 if(!api?.ChatUsage)return;
 try{const raw=await api.ChatUsage();summary={providers:(raw.providers??[]).map(providerUsage),unrecorded:raw.unrecorded};failed=false;}catch{failed=true;}
}

const count=(n:number)=>n.toLocaleString("en-US");

export function chatCostLabel(p:ChatProviderUsage):string{
 if(p.costReplies===0)return "Not reported";
 const cost="$"+p.costUsd.toFixed(4);
 return p.costReplies<p.replies?cost+" ("+p.costReplies+" of "+p.replies+" replies reported a cost)":cost;
}

export function renderChatUsage():string{
 if(failed)return '<section class="home-section"><h2>Director Chat</h2><p class="note">Chat usage could not be read.</p></section>';
 if(!summary||!hasChatUsage())return "";
 const rows=summary.providers.filter(p=>p.replies>0).map(p=>{
  const tokens=(n:number)=>p.tokenReplies===0?"Not reported":count(n);
  return "<tr><td>"+e(agentLabel(p.provider))+"</td><td>"+count(p.replies)+(p.tokenReplies<p.replies?" ("+p.tokenReplies+" reported tokens)":"")+"</td><td>"+tokens(p.inputTokens)+"</td><td>"+tokens(p.cacheReadTokens)+"</td><td>"+
  tokens(p.cacheWriteTokens)+"</td><td>"+tokens(p.outputTokens)+"</td><td>"+e(chatCostLabel(p))+"</td></tr>";}).join("");
 const note=summary.unrecorded>0?" "+summary.unrecorded+(summary.unrecorded===1?" chat reply has":" chat replies have")+" no usage record: it was sent before usage was kept, or the harness reported none.":"";
 return '<section class="home-section" data-chat-usage><h2>Director Chat</h2><div class="overflow"><table><thead><tr><th>Harness</th><th>Replies</th><th>Uncached input</th><th>Cache read</th><th>Cache write</th><th>Output</th><th>Estimated cost</th></tr></thead><tbody>'+
  rows+'</tbody></table></div><p class="note">Chat replies are counted here once and apart from issue executions; they are never added to execution totals. Tokens are as the harness reported them.'+note+'</p></section>';
}
