import type {ContextItem,Count,Span} from "./source";

const components:Record<string,string>={KNOWLEDGE:"Engineering Knowledge",MEMORY:"Project Memory",REPOSITORY:"Repository Intelligence"};
export const componentLabel=(kind:string)=>components[kind]??"";

/** A call of the context discovery stage: a context tool or antra repo. */
const discoveryCall=(span:Span|undefined):span is Span=>span?.kind==="CONTEXT"&&span.name!=="context.discovery";

/** The recorded time of the call that produced an item: null when it was not measured, undefined when no call produced the item. */
export function callLatency(item:ContextItem,spans:Span[]):Count|undefined{
 const span=spans.find(s=>s.id===item.spanId);
 if(!discoveryCall(span))return undefined;
 if(item.kind==="REPOSITORY"&&span.attributes.latency_ms===undefined)return null;
 return span.durationMs;
}
export const discoveryRecorded=(spans:Span[])=>spans.some(s=>discoveryCall(s));
