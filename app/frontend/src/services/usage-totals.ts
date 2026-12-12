/** The usage counters a run reports per model; null or undefined means not reported. */
export interface UsageCounters {
 partial?:boolean;
 inputTokens?:number|null;uncachedInput?:number|null;cacheRead?:number|null;cacheWrite?:number|null;
 outputTokens?:number|null;costUsd?:number|null;peakContext?:number|null;
}
export interface Totals {
 /** Processed input: uncached + cache read + cache write, summed over every request. */
 input:number|null;uncached:number|null;cacheRead:number|null;cacheWrite:number|null;
 /** Tokens not served from the prompt cache: uncached input + cache write + output. */
 nonCacheRead:number|null;
 /** A usage row was partial: nonCacheRead is a lower bound. */
 nonCacheReadPartial:boolean;
 output:number|null;cost:number|null;
 /** The largest input context a single request carried; a maximum, never a sum. */
 peakContext:number|null;
 /** Every usage row supplying cache/input data can contribute to the same ratio. */
 cacheShareAvailable:boolean;
 inputRuns:number;outputRuns:number;costRuns:number;peakRuns:number;nonCacheReadRuns:number;runs:number;
}
const add=(sum:number|null,n:number|null|undefined)=>n==null?sum:(sum??0)+n;
/** Sums only provider-reported values; null means none was reported. */
export function totals(runs:{usage?:UsageCounters[]}[]):Totals{
 const result:Totals={input:null,uncached:null,cacheRead:null,cacheWrite:null,nonCacheRead:null,nonCacheReadPartial:false,output:null,cost:null,
  peakContext:null,cacheShareAvailable:true,inputRuns:0,outputRuns:0,costRuns:0,peakRuns:0,nonCacheReadRuns:0,runs:runs.length};
 for(const run of runs){
  let costed=false,input=false,output=false,peak=false;
  // A run counts toward non-cache-read tokens only when every one of its rows
  // reports all three components; a missing one is unknown, not zero.
  let fresh:number|null=(run.usage??[]).length?0:null;
  for(const usage of run.usage??[]){
   if(fresh!==null&&usage.uncachedInput!=null&&usage.cacheWrite!=null&&usage.outputTokens!=null){
    fresh+=usage.uncachedInput+usage.cacheWrite+usage.outputTokens;
    if(usage.partial)result.nonCacheReadPartial=true;
   }else fresh=null;
   if(usage.partial || usage.inputTokens==null || usage.cacheRead==null || usage.cacheRead>usage.inputTokens){
    result.cacheShareAvailable=false;
   }
   if(usage.inputTokens!=null){result.input=add(result.input,usage.inputTokens);input=true;}
   result.uncached=add(result.uncached,usage.uncachedInput);
   result.cacheRead=add(result.cacheRead,usage.cacheRead);
   result.cacheWrite=add(result.cacheWrite,usage.cacheWrite);
   if(usage.outputTokens!=null){result.output=add(result.output,usage.outputTokens);output=true;}
   if(usage.costUsd!=null){result.cost=add(result.cost,usage.costUsd);costed=true;}
   if(usage.peakContext!=null){result.peakContext=Math.max(result.peakContext??0,usage.peakContext);peak=true;}
  }
  if(fresh!==null){result.nonCacheRead=(result.nonCacheRead??0)+fresh;result.nonCacheReadRuns++;}
  if(input)result.inputRuns++;
  if(output)result.outputRuns++;
  if(costed)result.costRuns++;
  if(peak)result.peakRuns++;
 }
 return result;
}
/** The share of processed input served from the prompt cache, when both are known. */
export function cacheShare(sum:Totals):string{
 if(!sum.cacheShareAvailable||sum.cacheRead==null||!sum.input)return "Unavailable";
 return Math.round(sum.cacheRead/sum.input*100)+"%";
}
export const tokens=(n:number|null|undefined)=>n==null?"Unavailable":n.toLocaleString();
export const money=(n:number|null|undefined)=>n==null?"Unavailable":"$"+n.toFixed(4);
/** Non-cache-read tokens, marked ≥ when a row was a partial measurement. */
export const nonCacheReadTokens=(sum:Totals)=>sum.nonCacheRead==null?"Unavailable":(sum.nonCacheReadPartial?"≥":"")+sum.nonCacheRead.toLocaleString();
/** Shown wherever cumulative (processed) tokens appear. */
export const cumulativeNote="Cumulative processed tokens count each request's whole input again, including the context it read from the prompt cache. They are not subscription quota consumption.";
