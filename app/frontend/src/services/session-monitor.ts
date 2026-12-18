import type {NativeResult} from "./native-result";

// What the Session monitor shows for one conversation. Every figure comes
// from the agent's own reports: the live ACP usage update while a turn runs,
// and the turn's result once it ends. A figure the agent has not reported is
// said to be missing, never shown as zero.
export interface MonitorInput {
 running:boolean;
 live?:{acpContext?:NativeResult["acpContext"];sessionId?:string};
 last?:Pick<NativeResult,"sessionId"|"acpUsage"|"acpContext">;
}
export interface MonitorView {status:string;percent?:number;rows:[string,string][];sessionLabel:string;sessionId?:string}

const notReported="Not reported";
const waiting="Waiting for the agent's first report";
const atTurnEnd="Reported when the turn ends";
const count=(value:number|undefined)=>value===undefined?notReported:value.toLocaleString("en-US");

export function sessionMonitor(input:MonitorInput):MonitorView {
 const {running,live,last}=input;
 const context=running?live?.acpContext:last?.acpContext;
 const percent=context&&context.size>0?Math.max(0,Math.min(100,Math.round(context.used/context.size*100))):undefined;
 const status=running?"Running":last?.sessionId?"Last session":"Ready";
 const missing=running?waiting:notReported;
 const usage=running?undefined:last?.acpUsage;
 const rows:[string,string][]=[
  ["Context",context?count(context.used)+" / "+count(context.size):missing],
  ["Input / output",running?atTurnEnd:usage?count(usage.inputTokens)+" / "+count(usage.outputTokens):notReported],
  ["Cache read / write",running?atTurnEnd:usage&&(usage.cachedReadTokens!==undefined||usage.cachedWriteTokens!==undefined)?count(usage.cachedReadTokens)+" / "+count(usage.cachedWriteTokens):notReported],
  ["Reported cost (session)",context?.cost?String(context.cost.amount)+" "+context.cost.currency:missing],
 ];
 return running
  ?{status,percent,rows,sessionLabel:"Session ID",sessionId:live?.sessionId||"Starting…"}
  :{status,percent,rows,sessionLabel:"Last session ID",sessionId:last?.sessionId};
}
