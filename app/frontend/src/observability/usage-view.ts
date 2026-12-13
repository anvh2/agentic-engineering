import type {Count,Totals} from "./source";

export interface Figure{value:Count;lowerBound:boolean}

const sum=(values:Count[])=>values.every(v=>v===null)?null:values.reduce<number>((s,v)=>s+(v??0),0);
const figure=(values:Count[],partial:boolean):Figure=>({value:sum(values),lowerBound:partial||values.some(v=>v===null)});

export const inputExcludingCacheReads=(t:Totals,partial=false)=>figure([t.uncachedInputTokens,t.cacheCreationTokens],partial);
export const output=(t:Totals,partial=false)=>figure([t.outputTokens],partial);
export const nonCacheRead=(t:Totals,partial=false)=>figure([t.uncachedInputTokens,t.cacheCreationTokens,t.outputTokens],partial);
export const cumulative=(t:Totals,partial=false)=>figure([t.uncachedInputTokens,t.cacheReadTokens,t.cacheCreationTokens,t.outputTokens],partial);

const count=(v:string|undefined):Count=>v!==undefined&&/^\d+$/.test(v)&&Number.isSafeInteger(Number(v))?Number(v):null;
const streamed=(a:Record<string,string>)=>a.output_evidence==="STREAM_LOWER_BOUND";

export function requestInput(a:Record<string,string>):Figure{
 const uncached=count(a.input_tokens),creation=count(a.cache_creation_tokens);
 return {value:uncached===null||creation===null?null:uncached+creation,lowerBound:false};
}
export const requestOutput=(a:Record<string,string>):Figure=>({value:count(a.output_tokens),lowerBound:streamed(a)});
export function requestCumulative(a:Record<string,string>):Figure{
 const prompt=count(a.prompt_tokens),out=count(a.output_tokens);
 return {value:prompt===null||out===null?null:prompt+out,lowerBound:streamed(a)};
}

export type RowUsage="NONE"|"SUBTOTAL"|"TOTAL";
export function rowUsage(row:{records:number;hasChildren:boolean;expanded:boolean}):RowUsage{
 if(row.records===0)return "NONE";
 return row.hasChildren&&row.expanded?"SUBTOTAL":"TOTAL";
}

export const formatFigure=(f:Figure)=>f.value===null?"—":(f.lowerBound?"≥":"")+f.value.toLocaleString();
