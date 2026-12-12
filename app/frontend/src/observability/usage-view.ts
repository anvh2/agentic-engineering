// Token figures the Tracer shows, kept apart from rendering so the rules are
// tested. Input excluding cache reads is uncached input plus cache creation:
// the input the provider did not serve from its prompt cache. Unknown stays
// null; a figure that covers only part of what it describes is a lower bound.
import type {Count,Totals} from "./source";

export interface Figure{value:Count;lowerBound:boolean}

const sum=(values:Count[])=>values.every(v=>v===null)?null:values.reduce<number>((s,v)=>s+(v??0),0);
const figure=(values:Count[],partial:boolean):Figure=>({value:sum(values),lowerBound:partial||values.some(v=>v===null)});

/** Input excluding cache reads of a span's usage records. */
export const inputExcludingCacheReads=(t:Totals,partial=false)=>figure([t.uncachedInputTokens,t.cacheCreationTokens],partial);
export const output=(t:Totals,partial=false)=>figure([t.outputTokens],partial);
/** Input excluding cache reads plus output. */
export const nonCacheRead=(t:Totals,partial=false)=>figure([t.uncachedInputTokens,t.cacheCreationTokens,t.outputTokens],partial);
/** Every input token of every request, cache reads included, plus output. */
export const cumulative=(t:Totals,partial=false)=>figure([t.uncachedInputTokens,t.cacheReadTokens,t.cacheCreationTokens,t.outputTokens],partial);

const count=(v:string|undefined):Count=>v!==undefined&&/^\d+$/.test(v)&&Number.isSafeInteger(Number(v))?Number(v):null;
// A Claude output count taken from the stream is what had been generated when
// the event was written; it bounds the request's final output from below.
const streamed=(a:Record<string,string>)=>a.output_evidence==="STREAM_LOWER_BOUND";

/** A model.request event's input excluding cache reads: uncached input plus cache creation. */
export function requestInput(a:Record<string,string>):Figure{
 const uncached=count(a.input_tokens),creation=count(a.cache_creation_tokens);
 return {value:uncached===null||creation===null?null:uncached+creation,lowerBound:false};
}
export const requestOutput=(a:Record<string,string>):Figure=>({value:count(a.output_tokens),lowerBound:streamed(a)});
/** A model.request event's cumulative processed tokens: its whole prompt plus output. */
export function requestCumulative(a:Record<string,string>):Figure{
 const prompt=count(a.prompt_tokens),out=count(a.output_tokens);
 return {value:prompt===null||out===null?null:prompt+out,lowerBound:streamed(a)};
}

/**
 * What a span row of the waterfall shows, so no figure is shown twice:
 * - NONE: the span and its descendants hold no usage record ("—");
 * - CHILDREN: the rows below carry it (an expanded parent, or a turn's model
 *   usage that its model.request rows break down); the cell stays empty;
 * - SHOW: the span's own usage, or its descendants' aggregate when collapsed.
 */
export type RowUsage="NONE"|"CHILDREN"|"SHOW";
export function rowUsage(row:{records:number;hasChildren:boolean;expanded:boolean;brokenDownByRequests:boolean}):RowUsage{
 if(row.records===0)return "NONE";
 if(row.hasChildren&&row.expanded)return "CHILDREN";
 return row.brokenDownByRequests?"CHILDREN":"SHOW";
}

export const formatFigure=(f:Figure)=>f.value===null?"—":(f.lowerBound?"≥":"")+f.value.toLocaleString();
