import {GetChatTrace,GetExecutionTrace,ListAttemptSummaries,ListChatTraces} from "../wailsjs/go/cmd/ExecutionTracer";
import {ListIssueExecutions} from "../wailsjs/go/cmd/IssueRuntime";

export type Count=number|null;
export interface Span{id:string;parentId:string;name:string;kind:string;status:string;source:string;startMs:number;durationMs:Count;attributes:Record<string,string>}
export interface TraceEvent{id:string;spanId:string;name:string;atMs:number;source:string;attributes:Record<string,string>}
export interface Totals{records:number;costedRecords:number;uncachedInputTokens:Count;cacheReadTokens:Count;cacheCreationTokens:Count;outputTokens:Count;reasoningTokens:Count;costMicroUsd:Count;costCoverage:string;simulated:boolean}
export interface AttemptSummary{attempt:number;status:string;finalized:boolean;startedAt:string;endedAt:string;durationMs:Count;spanCount:number;totals:Totals}
export interface Usage{spanId:string;harness:string;model:string;uncachedInputTokens:Count;cacheReadTokens:Count;cacheCreationTokens:Count;outputTokens:Count;reasoningTokens:Count;costMicroUsd:Count;costKind:string;simulated:boolean}
export interface ContextItem{id:string;spanId:string;key:string;kind:string;action:string;loadPolicy:string;bytes:Count;estimatedTokens:Count;reason:string;source:string}
export interface Agent{id:string;agentId:string;role:string;harness:string}
export interface Turn{id:string;agentId:string;spanId:string;ordinal:number;phase:string;status:string;startMs:number;durationMs:Count}
export interface Budget{currency:string;limitMicroUsd:Count;coverage:string;enforcement:string}
export interface Completeness{status:"COMPLETE"|"PARTIAL"|"UNAVAILABLE";reasons:string[]}
export interface Pipeline{state:"ACTIVE"|"DEGRADED"|"UNAVAILABLE";reasons:string[];harnesses:Record<string,string>;admitted:number;rejected:number;duplicates:number;uncorrelated:number;persisted:number;pending:number;failed:number;dropped:number;abandoned:number}
export interface TokenCoverage{covered:number;turns:number;status:"COMPLETE"|"PARTIAL"|"UNAVAILABLE"}
export interface Attempt extends AttemptSummary{tokenCoverage?:TokenCoverage;
 traceId:string;spans:Span[];events:TraceEvent[];usage:Usage[];context:ContextItem[];agents:Agent[];turns:Turn[];
 budget:Budget|null;truncated:string[];completeness?:Completeness;
}
export interface IssueInfo{id:number;key:string;title:string;phase:string;active:boolean;currentAttempt:number;assignee:string;reviewer:string;repositoryCount:number}
export interface ChatInfo{projectId:number;agentId:number;conversationId:number;agent:string;harness:string;title:string}
export type Origin="ISSUE"|"CHAT";
export interface TraceView{schemaVersion:number;origin?:Origin;chat?:ChatInfo|null;available:boolean;reason:string;issue:IssueInfo;attempts:AttemptSummary[];attempt:Attempt|null;pipeline?:Pipeline|null}

/** A direct chat trace is routed as "chat:<project>:<agent>:<conversation>"; zero is no project. */
export function chatTraceRef(projectId:string|number,agentId:string|number,conversationId:string|number):string{
 const id=(v:string|number)=>/^\d+$/.test(String(v))?String(Number(v)):"0";
 return "chat:"+id(projectId)+":"+id(agentId)+":"+id(conversationId);
}
export function parseChatTraceRef(ref:string):{projectId:number;agentId:number;conversationId:number}|null{
 const m=/^chat:(\d+):(\d+):(\d+)$/.exec(ref);
 if(!m||Number(m[2])===0||Number(m[3])===0)return null;
 return {projectId:Number(m[1]),agentId:Number(m[2]),conversationId:Number(m[3])};
}
export const isChatTraceRef=(ref:string)=>ref.startsWith("chat:");

export interface TraceSource{load(issueId:string,attempt:number):Promise<TraceView>}
export function withTurns(view:TraceView):TraceView{
 if(!view.attempt)return view;
 const spans=view.attempt.spans.filter(s=>s.kind==="AGENT"&&s.name==="agent.turn");
 const member=(s:Span)=>(s.attributes.agent??"")+":"+(s.attributes.harness??"");
 const agents=[...new Map(spans.map(s=>[member(s),{id:member(s),agentId:s.attributes.agent??"",role:s.attributes.role??"",harness:s.attributes.harness??""}])).values()];
 const turns=spans.map((s,i)=>({id:s.id,agentId:member(s),spanId:s.id,ordinal:Number(s.attributes.ordinal)||i+1,phase:s.attributes.phase??"",status:s.status,startMs:s.startMs,durationMs:s.durationMs}));
 return {...view,attempt:{...view.attempt,agents,turns}};
}
export const productionSource:TraceSource={async load(ref,attempt){
 if(isChatTraceRef(ref)){
  const chat=parseChatTraceRef(ref);
  if(!chat)throw new Error("This chat trace link is not valid.");
  return withTurns(await GetChatTrace(chat.projectId,chat.agentId,chat.conversationId) as unknown as TraceView);
 }
 return withTurns({origin:"ISSUE",...await GetExecutionTrace(Number(ref),attempt) as unknown as TraceView});
}};

export interface ExecutionRow{issueId:string;issueKey:string;projectId:string;title:string;phase:string;attempt:number;updatedAt:string}
export async function listExecutions():Promise<ExecutionRow[]>{
 const rows=((await ListIssueExecutions())??[]).map(r=>({
  issueId:String(r.issue_id||""),issueKey:r.issue_key,projectId:String(r.project_id||""),title:r.title,phase:r.phase,attempt:r.attempt,updatedAt:String(r.updated_at??""),
 }));
 return rows.filter(r=>r.issueId).sort((a,b)=>String(b.updatedAt??"").localeCompare(String(a.updatedAt??"")));
}

export const previewEnabled=import.meta.env.DEV;
export const fixtureSource:TraceSource={async load(){
 if(!previewEnabled)throw new Error("Fixture preview is only available in development builds.");
 const files=import.meta.glob("./fixtures/execution-trace.json",{import:"default"});
 const load=files["./fixtures/execution-trace.json"];
 if(!load)throw new Error("Fixture not found.");
 return fromFixture(await load() as LegacyFixture);
}};

interface LegacyFixture{
 trace:{issue_key:string;issue_title:string;attempt:number;status:string;duration_ms:number};
 budget_snapshot:{limit_usd:number;enforcement:string};
 spans:{span_id:string;parent_span_id:string|null;name:string;kind:string;start_ms:number;duration_ms:number;status:string;source:string;attributes:Record<string,unknown>}[];
 usage_records:{span_id:string;uncached_input_tokens:number;cache_read_tokens:number;cache_creation_tokens:number;output_tokens:number;cost_usd:number|null}[];
 span_events:{span_id:string;at_ms:number;name:string}[];
}
function fromFixture(f:LegacyFixture):TraceView{
 const usage:Usage[]=f.usage_records.map(u=>({spanId:u.span_id,harness:"FIXTURE",model:"fixture",uncachedInputTokens:u.uncached_input_tokens,cacheReadTokens:u.cache_read_tokens,cacheCreationTokens:u.cache_creation_tokens,outputTokens:u.output_tokens,reasoningTokens:null,costMicroUsd:u.cost_usd===null?null:Math.round(u.cost_usd*1e6),costKind:u.cost_usd===null?"UNAVAILABLE":"ESTIMATED",simulated:true}));
 const totals=sumUsage(usage);
 const summary:AttemptSummary={attempt:f.trace.attempt,status:f.trace.status,finalized:true,startedAt:"",endedAt:"",durationMs:f.trace.duration_ms,spanCount:f.spans.length,totals};
 const spans:Span[]=f.spans.map(s=>({id:s.span_id,parentId:s.parent_span_id??"",name:s.name,kind:s.kind,status:s.status,source:s.source,startMs:s.start_ms,durationMs:s.duration_ms,attributes:Object.fromEntries(Object.entries(s.attributes).map(([k,v])=>[k,String(v)]))}));
 return {schemaVersion:2,available:true,reason:"",
  issue:{id:0,key:f.trace.issue_key,title:f.trace.issue_title,phase:f.trace.status,active:false,currentAttempt:f.trace.attempt,assignee:"",reviewer:"",repositoryCount:0},
  attempts:[summary],
  attempt:{...summary,traceId:"fixture",spans,events:f.span_events.map((e,i)=>({id:"e"+i,spanId:e.span_id,name:e.name,atMs:e.at_ms,source:"FIXTURE",attributes:{}})),usage,context:[],agents:[],turns:[],budget:{currency:"USD",limitMicroUsd:f.budget_snapshot.limit_usd*1e6,coverage:totals.costCoverage,enforcement:f.budget_snapshot.enforcement},truncated:[]}};
}

const add=(a:Count,b:Count):Count=>b===null?a:(a??0)+b;
export function sumUsage(records:Usage[]):Totals{
 const t:Totals={records:records.length,costedRecords:0,uncachedInputTokens:null,cacheReadTokens:null,cacheCreationTokens:null,outputTokens:null,reasoningTokens:null,costMicroUsd:null,costCoverage:"UNAVAILABLE",simulated:records.length>0&&records.every(r=>r.simulated)};
 for(const r of records){
  t.uncachedInputTokens=add(t.uncachedInputTokens,r.uncachedInputTokens);t.cacheReadTokens=add(t.cacheReadTokens,r.cacheReadTokens);
  t.cacheCreationTokens=add(t.cacheCreationTokens,r.cacheCreationTokens);t.outputTokens=add(t.outputTokens,r.outputTokens);t.reasoningTokens=add(t.reasoningTokens,r.reasoningTokens);
  if(r.costMicroUsd!==null){t.costedRecords++;t.costMicroUsd=add(t.costMicroUsd,r.costMicroUsd);}
 }
 if(t.costedRecords>0)t.costCoverage=t.costedRecords===t.records?"COMPLETE":"PARTIAL";
 return t;
}
export function descendants(spans:Span[],id:string):Set<string>{
 const ids=new Set([id]);
 let changed=true;
 while(changed){changed=false;for(const s of spans)if(s.parentId&&ids.has(s.parentId)&&!ids.has(s.id)){ids.add(s.id);changed=true;}}
 return ids;
}
export function tokenCoverage(attempt:Attempt):TokenCoverage{
 if(attempt.tokenCoverage)return attempt.tokenCoverage;
 const turns=attempt.turns.length,covered=attempt.turns.filter(t=>usageFor(attempt,t.spanId).records>0).length;
 return {covered,turns,status:covered===0?"UNAVAILABLE":covered===turns?"COMPLETE":"PARTIAL"};
}
export function tokenCoverageLabel(attempt:Attempt):string{
 const c=tokenCoverage(attempt);
 return c.status==="COMPLETE"?"Token usage from all "+c.turns+" turns":c.status==="PARTIAL"?"Partial token usage: "+c.covered+"/"+c.turns+" turns reported; totals are a lower bound":"Token usage unavailable";
}
export function usageFor(attempt:Attempt,id:string):Totals{
 const ids=descendants(attempt.spans,id);
 return sumUsage(attempt.usage.filter(u=>ids.has(u.spanId)));
}

/** issueId is the route to the trace: an issue id, or a chat trace ref for a direct conversation. */
export type ExplorerRow=AttemptSummary & {issueId:string;issueKey:string;title:string;origin:Origin};
interface ChatTraceSummary{chat:ChatInfo;summary:AttemptSummary}
export function chatRows(rows:ChatTraceSummary[]):ExplorerRow[]{
 return rows.map(r=>({...r.summary,issueId:chatTraceRef(r.chat.projectId,r.chat.agentId,r.chat.conversationId),issueKey:r.chat.agent||"Direct chat",title:r.chat.title||"Untitled conversation",origin:"CHAT"}));
}
export async function listTraceSummaries(projectId="all"):Promise<{rows:ExplorerRow[];limited:boolean;failed:number}>{
 const issues=(await listExecutions()).filter(r=>projectId==="all"||r.projectId===projectId);
 const selected=issues.slice(0,100);
 const rows:ExplorerRow[]=[];
 let failed=0;
 for(let i=0;i<selected.length;i+=4){
  await Promise.all(selected.slice(i,i+4).map(async issue=>{
   try{
    const attempts=await ListAttemptSummaries(Number(issue.issueId)) as unknown as AttemptSummary[];
    for(const a of attempts)rows.push({...a,issueId:issue.issueId,issueKey:issue.issueKey,title:issue.title,origin:"ISSUE"});
   }catch{failed++;}
  }));
 }
 try{rows.push(...chatRows((await ListChatTraces(projectId==="all"?0:Number(projectId)||0)??[]) as unknown as ChatTraceSummary[]));}catch{failed++;}
 return {rows,limited:issues.length>100||rows.length>=50&&selected.some(issue=>rows.filter(r=>r.issueId===issue.issueId).length>=50),failed};
}
