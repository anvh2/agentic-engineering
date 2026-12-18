// Labels for what an ACP adapter reported about one Direct Chat session.
// The prompt response's usage is the last turn's tokens, with inputTokens
// counting only uncached input; usage_update's used/size is the context
// window's current occupancy and size, and its cost is the session's
// cumulative cost. Nothing here is estimated: a count the adapter did not
// send reads "Unavailable", never 0.

export interface ACPTurnUsage {inputTokens:number;outputTokens:number;cachedReadTokens?:number;cachedWriteTokens?:number;totalTokens:number}
export interface ACPContextReport {used:number;size:number;cost?:{amount:number;currency:string};_meta?:Record<string,unknown>}

const count=(n:number)=>n.toLocaleString("en-US");

/** Total input for the turn: uncached input plus cache reads and writes, or undefined when a cache count was not reported. */
export function totalInput(u:ACPTurnUsage):number|undefined{
 if(u.cachedReadTokens==null||u.cachedWriteTokens==null)return undefined;
 return u.inputTokens+u.cachedReadTokens+u.cachedWriteTokens;
}

export function turnInputOutputLabel(u:ACPTurnUsage|undefined):string{
 if(!u)return "Unavailable";
 const input=totalInput(u);
 return (input===undefined?count(u.inputTokens)+" uncached":count(input))+" / "+count(u.outputTokens);
}

export function turnCacheLabel(u:ACPTurnUsage|undefined):string{
 if(!u)return "Unavailable";
 const part=(n:number|undefined)=>n==null?"Unavailable":count(n);
 return part(u.cachedReadTokens)+" / "+part(u.cachedWriteTokens);
}

export function contextLabel(w:ACPContextReport|undefined):string{
 return w?count(w.used)+" / "+count(w.size):"Unavailable";
}

/** A reported cost rounded for display only; stored cost keeps micro-USD precision. */
export function costLabel(cost:{amount:number;currency:string}|undefined):string{
 if(!cost||!Number.isFinite(cost.amount))return "Unavailable";
 const amount=cost.amount>0&&cost.amount<0.0001?"<"+(cost.currency==="USD"?"$":"")+"0.0001":(cost.currency==="USD"?"$":"")+cost.amount.toFixed(4);
 return cost.currency==="USD"?amount:amount+" "+cost.currency;
}

/** The model Claude's adapter says produced the last reply; Codex's adapter reports none. */
export function reportedModel(w:ACPContextReport|undefined):string{
 const model=w?._meta?.["_claude/model"];
 return typeof model==="string"&&model?model:"Unavailable";
}
