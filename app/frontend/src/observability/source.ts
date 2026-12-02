export interface Span {
 span_id:string; parent_span_id:string|null; name:string; kind:string;
 start_ms:number; duration_ms:number; status:string; source:string; attributes:Record<string,unknown>;
}
export interface Usage {
 span_id:string; uncached_input_tokens:number; cache_read_tokens:number;
 cache_creation_tokens:number; output_tokens:number; cost_usd:number|null;
}
export interface Trace {
 schema_version:number; fixture:boolean;
 trace:{issue_key:string;issue_title:string;attempt:number;status:string;duration_ms:number};
 budget_snapshot:{limit_usd:number;enforcement:string};
 spans:Span[]; usage_records:Usage[];
 span_events:{span_id:string;at_ms:number;name:string}[];
}
export interface TraceSource { load(issueId:string):Promise<Trace|null> }
export const productionSource:TraceSource={async load(){return null;}};
export const previewEnabled=import.meta.env.DEV;
export const fixtureSource:TraceSource={async load(){
 if(!previewEnabled)return null;
 const files=import.meta.glob("./fixtures/execution-trace.json",{import:"default"});
 const load=files["./fixtures/execution-trace.json"];
 return load?await load() as Trace:null;
}};
export function usageFor(trace:Trace,id:string){
 const ids=new Set([id]);
 let changed=true;
 while(changed){changed=false;for(const span of trace.spans)if(span.parent_span_id&&ids.has(span.parent_span_id)&&!ids.has(span.span_id)){ids.add(span.span_id);changed=true;}}
 const records=trace.usage_records.filter(u=>ids.has(u.span_id));
 return {records,cache:records.reduce((n,u)=>n+u.cache_read_tokens,0),cost:records.some(u=>u.cost_usd!==null)?records.reduce((n,u)=>n+(u.cost_usd??0),0):null,covered:records.filter(u=>u.cost_usd!==null).length};
}
