import {useEffect,useMemo,useState} from "react";
import {Activity,ChevronDown,ChevronRight,PanelRight,Search,RefreshCw,ArrowUpRight,Brain,Terminal} from "lucide-react";
import {isChatTraceRef,listTraceSummaries,productionSource,tokenCoverage,tokenCoverageLabel,usageFor,type Attempt,type ExplorerRow,type AttemptSummary,type Count,type Span,type Totals,type TraceView} from "./source";
import {cumulative,formatFigure,inputExcludingCacheReads,nonCacheRead,output,requestCumulative,requestInput,requestOutput,rowUsage,type Figure} from "./usage-view";
import {callLatency,componentLabel,discoveryRecorded} from "./context-view";
import {cumulativeNote} from "../services/usage-totals";
import "./tracer.css";
import {EventsOn} from "../wailsjs/runtime/runtime";
import {originMatches,originLabel} from "./chat-ref";

const executionRefreshDelay=1500;

const number=(n:Count)=>n===null?"—":n.toLocaleString();
const money=(micro:Count)=>micro===null?"—":"$"+(micro/1e6).toFixed(4);
const duration=(ms:Count)=>ms===null?"running":ms<1000?ms+"ms":(ms/1000).toFixed(ms%1000?1:0)+"s";
const fig=(f:Figure)=>formatFigure(f);
const inputTitle="Input excluding cache reads: uncached input plus cache creation";
const countAttr=(v:string|undefined):Count=>v!==undefined&&/^\d+$/.test(v)&&Number.isSafeInteger(Number(v))?Number(v):null;
const requestCoverage=(attempt:Attempt)=>{
 const turns=attempt.turns.map(t=>attempt.spans.find(s=>s.id===t.spanId)?.attributes??{});
 const peaks=turns.map(a=>countAttr(a.max_prompt_tokens)).filter((n):n is number=>n!==null);
 const sessionPeaks=turns.map(a=>countAttr(a.peak_context_tokens)).filter((n):n is number=>n!==null);
 return {peak:peaks.length?Math.max(...peaks):null,peakTurns:peaks.length,sessionPeak:sessionPeaks.length?Math.max(...sessionPeaks):null,sessionPeakTurns:sessionPeaks.length,observedTurns:turns.filter(a=>a.request_granularity==="REQUEST").length,turns:turns.length};
};
const ofTurns=(covered:number,turns:number)=>covered<turns?covered+" of "+turns+" turns":"";
const hitRate=(read:Count,input:Count)=>read!==null&&input!==null&&input>0&&read<=input?(100*read/input).toFixed(1)+"%":"—";
const aggregateHitRate=(t:Totals,partial:boolean)=>{
 const v=[t.uncachedInputTokens,t.cacheReadTokens,t.cacheCreationTokens];
 return partial||v.some(n=>n===null)?"—":hitRate(t.cacheReadTokens,v.reduce<number>((sum,n)=>sum+(n??0),0));
};
const tabs=["Trace","Requests & tools","Context","Usage","Compare"];
const inspectorTabs=["Overview","Context","Events","Raw"];
const reasons:Record<string,string>={
 STORAGE_UNAVAILABLE:"Observability storage is unavailable, so no telemetry can be shown.",
 NO_TELEMETRY:"This issue has no recorded execution telemetry yet. Start an execution to record a trace.",
 NO_SUCH_ATTEMPT:"The selected attempt has no recorded telemetry.",
};

export function Tracer({issueId:routed,initialAttempt=0,projectId="all"}:{issueId:string;initialAttempt?:number;projectId?:string}){
 const [picked,setPicked]=useState("");
 const issueId=routed||picked;
 const [view,setView]=useState<TraceView|null>(null);
 const [attempt,setAttempt]=useState(initialAttempt);
 const [loading,setLoading]=useState(true);
 const [error,setError]=useState("");
 const [reload,setReload]=useState(0);
 useEffect(()=>{
  if(!issueId||!view?.attempt||view.attempt.finalized)return;
  const timer=window.setInterval(()=>setReload(n=>n+1),3000);
  return()=>window.clearInterval(timer);
 },[issueId,view?.attempt?.finalized,view?.attempt?.traceId]);
 useEffect(()=>{
  if(!issueId){setLoading(false);setView(null);return;}
  let active=true;setLoading(true);setError("");
  void productionSource.load(issueId,attempt)
   .then(result=>{if(active)setView(result)})
   .catch(e=>{if(active){setView(null);setError(e instanceof Error?e.message:String(e))}})
   .finally(()=>{if(active)setLoading(false)});
  return()=>{active=false};
 },[issueId,attempt,reload]);
 const chat=view?.origin==="CHAT";
 const title=chat?"Direct chat · "+(view?.chat?.agent||"Agent")+" · "+(view?.issue.title||"Untitled conversation"):view?.issue.key?view.issue.key+" · "+view.issue.title:"";
 return <section className="tracer">
  {issueId&&<header className="tracer-heading"><div className="tracer-issue-title" title={title}>{!routed&&picked&&<button className="tracer-crumb" aria-label="Trace explorer" onClick={()=>{setPicked("");setView(null);setAttempt(0)}}>Tracer /</button>} {title}</div></header>}
  {error?<div className="tracer-empty" role="alert"><Activity size={28}/><h2>Trace could not be loaded</h2><p>{error}</p><button onClick={()=>setReload(n=>n+1)}>Retry</button></div>
  :loading&&!view?<p>Loading trace…</p>
  :!issueId?<TraceExplorer projectId={projectId} onPick={(id,n)=>{setAttempt(n);setPicked(id)}}/>
  :view&&view.available&&view.attempt?<TraceBody key={view.attempt.traceId} view={view} attempt={view.attempt} select={setAttempt} loading={loading}/>
  :<div className="tracer-empty"><Activity size={28}/><h2>{isChatTraceRef(issueId)?"No chat turns yet":"No execution telemetry"}</h2><p>{isChatTraceRef(issueId)?"This conversation has no agent reply yet. A trace appears after the first reply.":reasons[view?.reason??""]??"Telemetry is unavailable."}</p>{view&&view.attempts.length>1&&<AttemptPicker attempts={view.attempts} value={attempt} onChange={setAttempt}/>}</div>}
 </section>;
}

function TraceExplorer({onPick,projectId}:{onPick:(id:string,attempt:number)=>void;projectId:string}){
 const [data,setData]=useState<Awaited<ReturnType<typeof listTraceSummaries>>|null>(null);
 const [error,setError]=useState(""),[reload,setReload]=useState(0);
 const [query,setQuery]=useState(""),[status,setStatus]=useState("All statuses"),[hours,setHours]=useState(24),[metric,setMetric]=useState("Duration"),[origin,setOrigin]=useState("All origins");
 const [hover,setHover]=useState<ExplorerRow|null>(null);
 const [now,setNow]=useState(Date.now);
 useEffect(()=>{
  let active=true;setError("");setData(null);setNow(Date.now());
  listTraceSummaries(projectId).then(r=>{if(active)setData(r)}).catch(e=>{if(active)setError(String(e))});
  return()=>{active=false};
 },[reload,projectId]);
 const from=now-hours*3600000;
 const rows=(data?.rows??[]).filter(r=>Date.parse(r.startedAt)>=from&&Date.parse(r.startedAt)<=now&&(status==="All statuses"||r.status===status)&&originMatches(r,origin)&&(r.issueKey+" "+r.title).toLowerCase().includes(query.toLowerCase()));
 const value=(r:ExplorerRow)=>metric==="Duration"?r.durationMs===null?null:r.durationMs/1000:metric==="Cache read"?r.totals.cacheReadTokens:r.totals.costMicroUsd===null?null:r.totals.costMicroUsd/1e6;
 const points=rows.filter(r=>value(r)!==null);
 const latencies=rows.flatMap(r=>r.finalized&&r.durationMs!==null?[r.durationMs]:[]).sort((a,b)=>a-b);
 const percentile=(p:number)=>latencies.length?duration(latencies[Math.ceil(p*latencies.length)-1]):"—";
 const max=Math.max(metric==="Known cost"?0.01:1,...points.map(r=>value(r)??0));
 const color=(r:ExplorerRow)=>r.status==="FAILED"?"#d18b8b":r.status==="STOPPED"?"#9999a2":!r.finalized?"#c6ab79":"#83a5bf";
 const label=(n:number)=>metric==="Duration"?n.toFixed(1)+"s":metric==="Known cost"?"$"+n.toFixed(4):Math.round(n).toLocaleString();
 const failed=rows.filter(r=>r.status==="FAILED").length;
 return <div className="tracer-explorer">
  <div className="tracer-between"><h2>Trace explorer</h2></div>
  <div className="tracer-toolbar"><div className="tracer-search"><Search size={15}/><input placeholder="Search issue, agent or title…" value={query} onChange={e=>{setQuery(e.target.value);setHover(null)}}/></div><OriginPicker value={origin} onChange={v=>{setOrigin(v);setHover(null)}}/><select aria-label="Status" value={status} onChange={e=>{setStatus(e.target.value);setHover(null)}}>{["All statuses",...new Set((data?.rows??[]).map(r=>r.status))].map(s=><option key={s}>{s}</option>)}</select><select aria-label="Time range" value={hours} onChange={e=>{setHours(Number(e.target.value));setHover(null)}}>{[1,6,12,24,168].map(h=><option key={h} value={h}>{h===168?"Last 7 days":"Last "+h+"h"}</option>)}</select><button className="tracer-icon-button" title="Refresh traces" aria-label="Refresh traces" onClick={()=>{setHover(null);setReload(n=>n+1)}}><RefreshCw size={15}/></button></div>
  {error?<div className="tracer-empty" role="alert"><h3>Trace summaries could not be loaded</h3><p>{error}</p></div>:!data?<p>Loading trace summaries…</p>:<>
  {(data.limited||data.failed>0)&&<div className="tracer-notice">Partial overview: bounded history or unavailable summaries. {data.failed} trace queries failed.</div>}
  <div className="tracer-budget">{[["Traces",rows.length],["P50 latency",percentile(.5)],["P95 latency",percentile(.95)],["Failed",rows.length?(100*failed/rows.length).toFixed(1)+"%":"—"]].map(([k,v])=><div className="tracer-stat" key={k}><small>{k}</small><strong>{v}</strong></div>)}</div>
  <div className="tracer-chart"><div className="tracer-between"><h3>Trace distribution</h3><select aria-label="Metric" value={metric} onChange={e=>{setMetric(e.target.value);setHover(null)}}>{["Duration","Cache read","Known cost"].map(m=><option key={m}>{m}</option>)}</select></div>
  <svg viewBox="0 0 720 260" role="group" aria-label="Trace distribution by start time">
   {[0,1,2,3,4].map(i=><g key={i}><line x1="90" x2="700" y1={220-i*47} y2={220-i*47} stroke="currentColor" opacity=".12"/><text x="82" y={224-i*47} textAnchor="end">{label(max*i/4)}</text><text x={90+i*152.5} y="244" textAnchor={i===4?"end":i===0?"start":"middle"}>{new Date(from+(now-from)*i/4).toLocaleString(undefined,{hour:"2-digit",minute:"2-digit",...(hours>24?{month:"short",day:"numeric"}:{})})}</text></g>)}
   {points.map(r=><circle key={r.issueId+":"+r.attempt} cx={90+(Date.parse(r.startedAt)-from)/(now-from)*610} cy={220-(value(r)??0)/max*188} r="4.5" fill={color(r)} tabIndex={0} role="button" aria-label={r.origin==="CHAT"?"Direct chat with "+r.issueKey+": "+r.title:r.issueKey+" attempt "+r.attempt} onMouseEnter={()=>setHover(r)} onMouseLeave={()=>setHover(null)} onFocus={()=>setHover(r)} onBlur={()=>setHover(null)} onClick={()=>onPick(r.issueId,r.attempt)} onKeyDown={e=>{if(e.key==="Enter"||e.key===" "){e.preventDefault();onPick(r.issueId,r.attempt)}}}><title>{originLabel(r)+" · "+r.issueKey+" · "+r.title+" · "+r.status+" · "+label(value(r)??0)}</title></circle>)}
  </svg>
  <small>Completed · Failed · Open · Stopped — {points.length} plotted; {rows.length-points.length} without this metric. Latency percentiles use finalized attempts only.</small>
  </div>
  <div className="tracer-empty">{hover?<><h3>{hover.issueKey} · {hover.title}</h3><p>{hover.origin==="CHAT"?"Direct chat":"Attempt "+hover.attempt} · {hover.status} · {duration(hover.durationMs)} · {money(hover.totals.costMicroUsd)}{hover.totals.simulated?" · Simulated":""}</p></>:<><Activity size={28}/><h3>{points.length?"Select a trace":"No matching trace measurements"}</h3><p>{points.length?"Click a point to inspect its waterfall and spans.":"Change the filters or record an execution."}</p></>}</div>
  <small>Issue and direct chat traces · Chat traces come from stored replies, without per-request timing · Known cost is not subscription quota. Simulated usage is not provider billing.</small>
  </>}
 </div>;
}

function AttemptPicker({attempts,value,onChange}:{attempts:AttemptSummary[];value:number;onChange:(n:number)=>void}){
 return <select aria-label="Attempt" value={value||attempts[attempts.length-1].attempt} onChange={e=>onChange(Number(e.target.value))}>{attempts.map(a=><option key={a.attempt} value={a.attempt}>Attempt {a.attempt} · {a.status}</option>)}</select>;
}

function coverageLabel(t:Totals){
 const base=t.costCoverage==="COMPLETE"?"Complete cost coverage":t.costCoverage==="PARTIAL"?"Partial cost coverage":"Cost unavailable";
 return base+" · "+t.costedRecords+"/"+t.records+" usage records"+(t.simulated?" · Simulated (AgentMock), not provider billing":"")+" · Not subscription quota";
}

function TraceBody({view,attempt,select,loading}:{view:TraceView;attempt:Attempt;select:(n:number)=>void;loading:boolean}){
 const [tab,setTab]=useState("Trace"),[inspect,setInspect]=useState("Overview");
 const roots=useMemo(()=>attempt.spans.filter(s=>!s.parentId||!attempt.spans.some(p=>p.id===s.parentId)),[attempt]);
 const [selected,setSelected]=useState(roots[0]?.id??"");
 const [selectedEvent,setSelectedEvent]=useState<string|null>(null);
 const [collapsed,setCollapsed]=useState<Set<string>>(()=>new Set());
 const [query,setQuery]=useState(""),[panel,setPanel]=useState(false);
 const byId=useMemo(()=>new Map(attempt.spans.map(s=>[s.id,s])),[attempt]);
 const ordered=useMemo(()=>{
  const kids=new Map<string,Span[]>();
  for(const s of attempt.spans){const key=byId.has(s.parentId)?s.parentId:"";kids.set(key,[...(kids.get(key)??[]),s]);}
  const out:Span[]=[];
  const walk=(parent:string)=>{for(const s of (kids.get(parent)??[]).sort((a,b)=>a.startMs-b.startMs)){out.push(s);walk(s.id);}};
  walk("");
  return out;
 },[attempt,byId]);
 const nativeEvents=useMemo(()=>attempt.events.filter(e=>e.name==="model.request"||e.name==="tool.call").sort((a,b)=>a.atMs-b.atMs),[attempt.events]);
 const eventsBySpan=useMemo(()=>{
  const groups=new Map<string,typeof nativeEvents>();
  for(const e of nativeEvents){if(byId.has(e.spanId))groups.set(e.spanId,[...(groups.get(e.spanId)??[]),e]);}
  return groups;
 },[nativeEvents,byId]);
 const hasChildren=(id:string)=>attempt.spans.some(s=>s.parentId===id)||(eventsBySpan.get(id)?.length??0)>0;
 const depth=(s:Span):number=>byId.has(s.parentId)?1+depth(byId.get(s.parentId)!):0;
 const visible=(s:Span):boolean=>!byId.has(s.parentId)||(!collapsed.has(s.parentId)&&visible(byId.get(s.parentId)!));
 const current=byId.get(selected)??ordered[0];
 const span=Math.max(1,attempt.durationMs??0,...attempt.spans.map(s=>s.startMs+(s.durationMs??0)));
 const allExpanded=attempt.spans.every(s=>!hasChildren(s.id)||!collapsed.has(s.id));
 const toggle=(id:string)=>setCollapsed(old=>{const n=new Set(old);if(n.has(id))n.delete(id);else n.add(id);return n});
 const pick=(id:string)=>{setSelectedEvent(null);setSelected(id);setPanel(true);setInspect("Overview")};
 const move=(delta:number)=>{const i=ordered.findIndex(s=>s.id===current?.id);const next=ordered[Math.max(0,Math.min(ordered.length-1,i+delta))];if(next)pick(next.id)};
 const t=attempt.totals,limit=attempt.budget?.limitMicroUsd??null;
 const share=limit&&t.costMicroUsd!==null?t.costMicroUsd/limit*100:null;
 const turnsCount=attempt.turns.length;
 const partial=tokenCoverage(attempt).status!=="COMPLETE";
 const requestCount=nativeEvents.filter(e=>e.name==="model.request").length;
 const coverage=requestCoverage(attempt);
 const activeEvent=nativeEvents.find(e=>e.id===selectedEvent);
 const eventName=(e:Attempt["events"][number])=>e.name==="model.request"?"model.request #"+(e.attributes.ordinal??"?")+" · "+(e.attributes.model??"Unknown model"):(e.attributes.tool??"Unknown tool").replace(/^mcp__agentic_engineering__|^mcp:agentic_engineering\./,"");
 const matchesEvent=(e:Attempt["events"][number])=>(eventName(e)+" "+e.name+" "+(e.attributes.tool??"")).toLowerCase().includes(query.toLowerCase());
 const visibleSpans=ordered.filter(s=>query?s.name.toLowerCase().includes(query.toLowerCase())||(eventsBySpan.get(s.id)??[]).some(matchesEvent):visible(s));
 const orphanEvents=nativeEvents.filter(e=>!byId.has(e.spanId));
 const eventRow=(e:Attempt["events"][number],indent:number)=>{
  const a=e.attributes;
  const isRequest=e.name==="model.request";
  const latency=a.latency_ms!==undefined&&/^\d+$/.test(a.latency_ms)?Number(a.latency_ms):null;
  return <div key={"event:"+e.id} className={"tracer-row tracer-native-row"+(panel&&selectedEvent===e.id?" selected":"")}><div className="tracer-step" style={{paddingLeft:indent}}><span className="tracer-indent"/><button className="tracer-name tracer-native-name" title={a.tool??eventName(e)} onClick={()=>{setSelectedEvent(e.id);setPanel(true);setInspect("Overview")}}>{isRequest?<Brain size={12} className="native-model-icon"/>:<Terminal size={12} className="native-tool-icon"/>}<span>{eventName(e)}</span></button></div><div className="tracer-waterfall" title={"Recorded event at +"+e.atMs+"ms; not an interval"}><b className={"tracer-event-marker "+(isRequest?"model":"tool")} style={{left:Math.max(0,Math.min(99,e.atMs/span*100))+"%"}}/></div><span>{!isRequest&&latency!==null?duration(latency):"—"}</span><span>{isRequest?fig(requestInput(a)):"—"}</span><span>{isRequest?fig(requestOutput(a)):"—"}</span><span>—</span></div>;
 };
 const details=current?usageFor(attempt,current.id):null;
 const usageCells=(s:Span,u:Totals)=>{
  const show=rowUsage({records:u.records,hasChildren:hasChildren(s.id),expanded:!query&&!collapsed.has(s.id)});
  const props=show==="SUBTOTAL"?{className:"tracer-subtotal",title:"Total of the steps below"}:{};
  const cell=(text:string)=><span {...props}>{show==="NONE"?"—":text}</span>;
  return <>{cell(fig(inputExcludingCacheReads(u,partial)))}{cell(fig(output(u,partial)))}{cell(money(u.costMicroUsd))}</>;
 };
 return <>
 <div className="tracer-meta"><span className="pill">{attempt.status}</span>{!attempt.finalized&&<small>In progress or not finalized</small>}<small>{view.origin==="CHAT"?"Direct chat"+(view.chat?.agent?" · "+view.chat.agent:"")+(view.chat?.harness?" · "+view.chat.harness:""):view.issue.assignee&&view.issue.reviewer?view.issue.assignee+" → "+view.issue.reviewer:""}{view.issue.repositoryCount?" · "+view.issue.repositoryCount+(view.issue.repositoryCount===1?" repository":" repositories"):""}</small><AttemptPicker attempts={view.attempts} value={attempt.attempt} onChange={select}/>{loading&&<small>Loading…</small>}</div>
 {view.pipeline&&view.pipeline.state!=="ACTIVE"&&<div className="tracer-notice" role="status">Telemetry pipeline {view.pipeline.state.toLowerCase()}: {view.pipeline.reasons.join(", ")||"no reason reported"}. Executions are not affected; some telemetry may be missing.</div>}
 {attempt.completeness&&attempt.completeness.status!=="COMPLETE"&&<div className="tracer-notice" role="status">Trace {attempt.completeness.status.toLowerCase()}: {attempt.completeness.reasons.join(", ")||"no reason reported"}. Absent figures are unknown, not zero.</div>}
 {attempt.truncated.length>0&&<div className="tracer-notice">Partial view: {attempt.truncated.join(", ")} exceeded the display bound.</div>}
 <div className="tracer-budget"><div className="tracer-budget-main"><small>Known estimated cost{limit!==null?" / budget":""}</small><strong>{money(t.costMicroUsd)}{limit!==null&&<small> / {money(limit)}</small>}</strong>{share!==null&&<div className="tracer-meter"><i style={{width:Math.min(100,share)+"%"}}/></div>}<small>{limit===null?"No budget snapshot recorded · ":share!==null?share.toFixed(1)+"% of snapshot budget · "+(attempt.budget?.enforcement??"")+" · ":""}{coverageLabel(t)}</small></div><div className="tracer-stat" title={inputTitle+", plus output. Cumulative processed tokens are in the Usage tab."}><small>Non-cache-read tokens</small><strong>{fig(nonCacheRead(t,partial))}</strong><small>{tokenCoverageLabel(attempt)}</small></div>{view.origin==="CHAT"?<div className="tracer-stat" title="The largest context occupancy the agent reported during a turn of this conversation. It is what the session held, not a sum of tokens."><small>Peak session context</small><strong>{number(coverage.sessionPeak)}</strong><small>{coverage.sessionPeak===null?"Not reported":ofTurns(coverage.sessionPeakTurns,coverage.turns)||"Largest reported"}</small></div>:<div className="tracer-stat" title="The largest input context a single model request carried in this attempt."><small>Peak request context</small><strong>{number(coverage.peak)}</strong><small>{coverage.peak===null?"Not observed":ofTurns(coverage.peakTurns,coverage.turns)||"Largest single request"}</small></div>}<div className="tracer-stat"><small>Cache hit rate</small><strong>{aggregateHitRate(t,partial)}</strong><small>Cache read / input</small></div><div className="tracer-stat tracer-stat-secondary" title={cumulativeNote}><small>Cumulative tokens</small><strong>{fig(cumulative(t,partial))}</strong><small>Incl. repeated cache reads · not quota</small></div><div className="tracer-stat"><small>{attempt.finalized?"Elapsed":"Elapsed so far"}</small><strong>{duration(attempt.durationMs??span)}</strong></div><div className="tracer-stat"><small>Turns · requests</small><strong>{turnsCount} · {requestCount||"—"}</strong><small>{ofTurns(coverage.observedTurns,coverage.turns)?"Requests observed in "+ofTurns(coverage.observedTurns,coverage.turns):"Observed model requests"}</small></div></div>
 <div className="tracer-tabs">{tabs.map(n=><button key={n} className={tab===n?"active":""} onClick={()=>setTab(n)}>{n}</button>)}</div>
 {tab==="Trace"?<>
 <div className="tracer-toolbar"><div className="tracer-search"><Search size={15} aria-hidden="true"/><input aria-label="Filter steps" placeholder="Filter steps…" value={query} onChange={e=>setQuery(e.target.value)}/></div><button onClick={()=>setCollapsed(allExpanded?new Set(attempt.spans.filter(s=>hasChildren(s.id)).map(s=>s.id)):new Set())}>{allExpanded?"Collapse":"Expand"}</button><button aria-label="Toggle inspector" onClick={()=>setPanel(v=>!v)}><PanelRight size={16}/></button></div>
 <div className={"tracer-split"+(panel?"":" no-inspector")}>
 <div className="tracer-tree"><div className="tracer-row tracer-columns"><span>Step</span><span>Waterfall</span><span>Time</span><span title={inputTitle}>Input</span><span>Output</span><span>Cost</span></div>
 {visibleSpans.length===0&&<p style={{padding:10}}>No steps match.</p>}
 {visibleSpans.map(s=>{
  const u=usageFor(attempt,s.id);
  return <div key={s.id}><div data-status={s.status} className={"tracer-row"+(panel&&!activeEvent&&current?.id===s.id?" selected":"")}><div className="tracer-step" style={{paddingLeft:(query?0:depth(s))*13}}>{hasChildren(s.id)&&!query?<button aria-label={(!collapsed.has(s.id)?"Collapse ":"Expand ")+s.name} onClick={()=>toggle(s.id)}>{!collapsed.has(s.id)?<ChevronDown size={13}/>:<ChevronRight size={13}/>}</button>:<span className="tracer-indent"/>}<button className="tracer-name" title={s.name} onClick={()=>pick(s.id)}><span className="tracer-dot" data-kind={s.kind}/>{s.name}</button></div><div className="tracer-waterfall"><i data-kind={s.kind} style={{left:Math.min(99,s.startMs/span*100)+"%",width:Math.max(0.5,(s.durationMs??0)/span*100)+"%"}}/></div><span>{duration(s.durationMs)}</span>{usageCells(s,u)}</div>{(query||!collapsed.has(s.id))&&(eventsBySpan.get(s.id)??[]).filter(e=>!query||matchesEvent(e)||s.name.toLowerCase().includes(query.toLowerCase())).map(e=>eventRow(e,(query?1:depth(s)+1)*13))}</div>})}{orphanEvents.some(e=>!query||matchesEvent(e))&&<><div className="tracer-notice">Unresolved native events — no matching recorded span</div>{orphanEvents.filter(e=>!query||matchesEvent(e)).map(e=>eventRow(e,13))}</>}</div>
 {panel&&activeEvent?<aside className="tracer-inspector"><div className="tracer-between"><small>Native event · {activeEvent.id.slice(0,8)}</small><button aria-label="Close inspector" onClick={()=>setPanel(false)}>×</button></div><h3>{eventName(activeEvent)}</h3>{activeEvent.name==="model.request"&&<dl><dt title={inputTitle}>Input excl. cache reads</dt><dd>{fig(requestInput(activeEvent.attributes))}</dd><dt>Uncached input</dt><dd>{number(countAttr(activeEvent.attributes.input_tokens))}</dd><dt>Cache creation</dt><dd>{number(countAttr(activeEvent.attributes.cache_creation_tokens))}</dd><dt>Cache read</dt><dd>{number(countAttr(activeEvent.attributes.cache_read_tokens))}</dd><dt>Output</dt><dd>{fig(requestOutput(activeEvent.attributes))}</dd><dt>Request context</dt><dd>{number(countAttr(activeEvent.attributes.prompt_tokens))}</dd><dt title={cumulativeNote}>Cumulative processed</dt><dd>{fig(requestCumulative(activeEvent.attributes))}</dd><dt>Cache hit rate</dt><dd>{hitRate(countAttr(activeEvent.attributes.cache_read_tokens),countAttr(activeEvent.attributes.prompt_tokens))}</dd><dt>Context growth</dt><dd>{number(countAttr(activeEvent.attributes.prompt_growth_tokens))}</dd></dl>}<dl><dt>Source</dt><dd>{activeEvent.source}</dd><dt>Recorded at</dt><dd>+{activeEvent.atMs}ms</dd><dt>Span identity</dt><dd>{activeEvent.spanId||"Unresolved"}</dd></dl><details><summary>Raw metadata</summary><dl>{Object.entries(activeEvent.attributes).map(([k,v])=><div className="tracer-attribute" key={k}><dt>{k.replaceAll("_"," ")}</dt><dd>{v}</dd></div>)}</dl></details></aside>:panel&&current&&details&&<aside className="tracer-inspector"><div className="tracer-between"><small>{current.kind} · {current.id.slice(0,8)}</small><div className="tracer-inspector-actions"><button aria-label="Previous span" onClick={()=>move(-1)}>‹</button><button aria-label="Next span" onClick={()=>move(1)}>›</button><button aria-label="Close inspector" onClick={()=>setPanel(false)}>×</button></div></div><h3>{current.name}</h3><div className="tracer-tabs">{inspectorTabs.map(n=><button key={n} className={inspect===n?"active":""} onClick={()=>setInspect(n)}>{n}</button>)}</div>
 {inspect==="Overview"?<dl><dt>Duration</dt><dd>{duration(current.durationMs)}</dd><dt>Source</dt><dd>{current.source}</dd><dt>Status</dt><dd>{current.status}</dd><dt title={inputTitle}>Input excl. cache reads</dt><dd>{fig(inputExcludingCacheReads(details,partial))}</dd><dt>Uncached input</dt><dd>{number(details.uncachedInputTokens)}</dd><dt>Cache creation</dt><dd>{number(details.cacheCreationTokens)}</dd><dt>Cache read</dt><dd>{number(details.cacheReadTokens)}</dd><dt>Output</dt><dd>{number(details.outputTokens)}</dd><dt title={cumulativeNote}>Cumulative processed</dt><dd>{fig(cumulative(details,partial))}</dd><dt>Cache hit rate</dt><dd>{aggregateHitRate(details,partial)}</dd><dt>Known cost</dt><dd>{money(details.costMicroUsd)}</dd>{Object.entries(current.attributes).map(([k,v])=><div className="tracer-attribute" key={k}><dt>{k.replaceAll("_"," ")}</dt><dd>{v}</dd></div>)}</dl>
 :inspect==="Context"?<ContextList items={attempt.context.filter(c=>c.spanId===current.id)} spans={attempt.spans} empty="No context items recorded for this step."/>
 :inspect==="Events"?<dl>{attempt.events.filter(e=>e.spanId===current.id).map(e=><div className="tracer-attribute" key={e.id}><dt>+{duration(e.atMs-current.startMs)}</dt><dd>{e.name}</dd></div>)}{!attempt.events.some(e=>e.spanId===current.id)&&<dd>No events recorded.</dd>}</dl>
 :<pre>{JSON.stringify(current,null,2)}</pre>}
 </aside>}</div></>
 :tab==="Requests & tools"?<RequestToolTab attempt={attempt}/>
 :tab==="Context"?<div className="tracer-detail"><h3>Context composition</h3><p><small>Bytes are measured by the runtime; token figures marked ≈ are estimates. Available, discovered, selected, retrieved and injected are distinct states.{attempt.context.length>0&&!discoveryRecorded(attempt.spans)?" No context discovery was recorded for this attempt.":""}</small></p><ContextList items={attempt.context} spans={attempt.spans} empty="No context telemetry was recorded for this attempt."/></div>
 :tab==="Usage"?<UsageTab attempt={attempt}/>
 :<CompareTab attempts={view.attempts} current={attempt.attempt} select={select}/>}
 </>;
}

function RequestToolTab({attempt}:{attempt:Attempt}){
 const requests=attempt.events.filter(e=>e.name==="model.request").sort((a,b)=>a.atMs-b.atMs);
 const tools=attempt.events.filter(e=>e.name==="tool.call").sort((a,b)=>a.atMs-b.atMs);
 const parsed=(value:string|undefined):number|null=>value!==undefined&&/^\d+$/.test(value)?Number(value):null;
 const prompt=requests.map(e=>parsed(e.attributes.prompt_tokens));
 const reads=requests.map(e=>parsed(e.attributes.cache_read_tokens));
 const known=requests.length>0&&!attempt.truncated.some(v=>v.toLowerCase().includes("event"))&&requests.every((_,i)=>prompt[i]!==null&&reads[i]!==null);
 const totalPrompt=known?prompt.reduce<number>((sum,n)=>sum+(n??0),0):null;
 const totalRead=known?reads.reduce<number>((sum,n)=>sum+(n??0),0):null;
 const efficiency=totalPrompt!==null&&totalPrompt>0&&totalRead!==null?100*totalRead/totalPrompt:null;
 const agent=(spanId:string)=>{const turn=attempt.turns.find(t=>t.spanId===spanId);return attempt.agents.find(a=>a.id===turn?.agentId)};
 const unavailable=attempt.turns.filter(t=>attempt.spans.find(s=>s.id===t.spanId)?.attributes.request_granularity!=="REQUEST"&&attempt.spans.find(s=>s.id===t.spanId)?.attributes.request_granularity!==undefined);
 return <div className="tracer-detail tracer-request-detail"><h3>Native requests and tools</h3>
  <p><small>Recorded request events are observed from native evidence; cache states and efficiency are derived. Context is what one request carried. Turn usage totals are separate and are not added here. Commands and other actions carry no token usage of their own. This view replays stored events and refreshes while the attempt runs.</small></p>
  <div className="tracer-budget"><div className="tracer-stat"><small>Cache efficiency · read / prompt</small><strong>{efficiency===null?"UNAVAILABLE":efficiency.toFixed(1)+"%"}</strong></div><div className="tracer-stat"><small>Observed requests</small><strong>{requests.length}</strong></div><div className="tracer-stat"><small>Observed tool calls</small><strong>{tools.length}</strong></div></div>
  {unavailable.length>0&&<div className="tracer-notice">Per-request evidence UNAVAILABLE for {unavailable.map(t=>{const a=agent(t.spanId);return `turn #${t.ordinal} (${a?.harness||"unknown harness"})`}).join(", ")}. Native stream capability or evidence was unavailable.</div>}
  {attempt.truncated.some(v=>v.toLowerCase().includes("event"))&&<div className="tracer-notice">Event history is truncated. Cache efficiency is UNAVAILABLE for this view.</div>}
  {requests.some(e=>e.attributes.output_evidence===undefined&&/claude/i.test(agent(e.spanId)?.harness??""))&&<p><small>Requests recorded before final output evidence was kept show the output a stream event carried, which can be lower than the request's final output. The turn totals are complete.</small></p>}
  {requests.some(e=>e.attributes.output_evidence==="STREAM_LOWER_BOUND")&&<p><small>≥ marks an output count taken from the stream because the harness's final count was unavailable; it is a lower bound.</small></p>}
  <h3>Requests</h3>{requests.length===0?<p>Per-request evidence UNAVAILABLE.</p>:<div className="tracer-data-table"><table><thead><tr><th>Turn</th><th>Request</th><th>Model</th><th>Context</th><th title={inputTitle}>Input excl. cache reads</th><th>Cache read</th><th>Output</th><th>Cache state</th></tr></thead><tbody>{requests.map(e=>{const a=agent(e.spanId);const turn=attempt.turns.find(t=>t.spanId===e.spanId);return <tr key={e.id}><td>#{turn?.ordinal??"?"} {a?.harness??""}</td><td>{e.attributes.ordinal??"UNAVAILABLE"}</td><td>{e.attributes.model??"UNAVAILABLE"}</td><td>{number(parsed(e.attributes.prompt_tokens))}</td><td>{fig(requestInput(e.attributes))}</td><td>{number(parsed(e.attributes.cache_read_tokens))}</td><td>{fig(requestOutput(e.attributes))}</td><td>{e.attributes.cache_state??"UNAVAILABLE"}</td></tr>})}</tbody></table></div>}
  <h3>Tools</h3>{tools.length===0?<p>Tool call evidence UNAVAILABLE.</p>:<div className="tracer-data-table"><table><thead><tr><th>Turn</th><th>Tool</th><th>Request</th><th>Result bytes</th><th>Latency</th><th>Result</th></tr></thead><tbody>{tools.map(e=>{const turn=attempt.turns.find(t=>t.spanId===e.spanId);return <tr key={e.id}><td>#{turn?.ordinal??"?"}</td><td>{e.attributes.tool??"UNAVAILABLE"}</td><td>{e.attributes.request_ordinal&&e.attributes.request_ordinal!=="0"?e.attributes.request_ordinal:"UNAVAILABLE"}</td><td>{number(parsed(e.attributes.result_bytes))}</td><td>{e.attributes.latency_ms===undefined?"UNAVAILABLE":e.attributes.latency_ms+" ms"}</td><td>{e.attributes.completed==="false"?"Incomplete":e.attributes.completed!=="true"?"UNAVAILABLE":e.attributes.is_error==="true"?"Error":e.attributes.is_error==="false"?"Completed":"UNAVAILABLE"}{e.attributes.large_result==="true"?" · Large":""}</td></tr>})}</tbody></table></div>}
 </div>;
}

const latencyText=(ms:Count|undefined)=>ms===undefined?"":ms===null?" · time unknown":" · "+duration(ms);

function ContextList({items,spans,empty}:{items:Attempt["context"];spans:Span[];empty:string}){
 if(items.length===0)return <p>{empty}</p>;
 const max=Math.max(1,...items.map(i=>i.bytes??0));
 return <>{items.map(i=><div className="tracer-context" key={i.id}><div className="tracer-between"><span>{i.key||i.kind} <small>{componentLabel(i.kind)&&"· "+componentLabel(i.kind)+" "}· {i.action}{i.loadPolicy?" · "+i.loadPolicy:""}</small></span><small>{i.bytes===null?"size unknown":number(i.bytes)+" B"}{i.estimatedTokens!==null?" · ≈"+number(i.estimatedTokens)+" tok":""}{latencyText(callLatency(i,spans))}</small></div>{i.bytes!==null&&<div className="tracer-meter"><i style={{width:Math.min(100,i.bytes/max*100)+"%"}}/></div>}{i.reason&&<small>{i.reason}</small>}</div>)}</>;
}

function UsageTab({attempt}:{attempt:Attempt}){
 const t=attempt.totals;
 const partial=tokenCoverage(attempt).status!=="COMPLETE";
 const rows:[string,string][]=[["Input excl. cache reads",fig(inputExcludingCacheReads(t,partial))],["Uncached input",number(t.uncachedInputTokens)],["Cache creation",number(t.cacheCreationTokens)],
  ["Cache read",number(t.cacheReadTokens)],["Output",number(t.outputTokens)],["Reasoning (part of output)",number(t.reasoningTokens)],["Cumulative processed tokens",fig(cumulative(t,partial))]];
 const line=(u:Totals)=>fig(inputExcludingCacheReads(u,partial))+" input excl. cache reads · "+number(u.cacheReadTokens)+" cache read · "+fig(output(u,partial))+" out · "+money(u.costMicroUsd);
 const agent=(id:string)=>attempt.agents.find(a=>a.id===id);
 const byAgent=new Map<string,Totals>();
 for(const turn of attempt.turns){
  const u=usageFor(attempt,turn.spanId);
  if(u.records)byAgent.set(turn.agentId,mergeTotals(byAgent.get(turn.agentId),u));
 }
 return <div className="tracer-detail"><h3>Detailed usage</h3><p><small>Provider usage summed over the attempt's turns. {tokenCoverageLabel(attempt)} · {coverageLabel(t)}</small></p>
 <dl>{rows.map(([k,v])=><div className="tracer-attribute" key={k}><dt>{k}</dt><dd>{v}</dd></div>)}<dt>Cache hit rate</dt><dd>{aggregateHitRate(t,partial)}</dd><dt>Known cost</dt><dd>{money(t.costMicroUsd)}</dd></dl>
 <p><small>{cumulativeNote} Peak request context, not this sum, is what one request carried.</small></p>
 <h3>Per agent</h3>{byAgent.size===0?<p>No per-agent usage recorded.</p>:[...byAgent].map(([id,u])=><div className="tracer-between" key={id}><span>{agent(id)?.role||agent(id)?.agentId||id} <small>{agent(id)?.harness}</small></span><span>{line(u)}</span></div>)}
 <h3>Per turn</h3>{attempt.turns.length===0?<p>No agent turns recorded.</p>:attempt.turns.map(turn=>{const u=usageFor(attempt,turn.spanId);return <div className="tracer-between" key={turn.id}><span>#{turn.ordinal} {turn.phase} <small>{turn.status}</small></span><span>{u.records?line(u):"usage unavailable"}</span></div>})}
 </div>;
}
function mergeTotals(a:Totals|undefined,b:Totals):Totals{
 if(!a)return b;
 const add=(x:Count,y:Count):Count=>y===null?x:(x??0)+y;
 const records=a.records+b.records,costed=a.costedRecords+b.costedRecords;
 return {records,costedRecords:costed,uncachedInputTokens:add(a.uncachedInputTokens,b.uncachedInputTokens),cacheReadTokens:add(a.cacheReadTokens,b.cacheReadTokens),cacheCreationTokens:add(a.cacheCreationTokens,b.cacheCreationTokens),outputTokens:add(a.outputTokens,b.outputTokens),reasoningTokens:add(a.reasoningTokens,b.reasoningTokens),costMicroUsd:add(a.costMicroUsd,b.costMicroUsd),costCoverage:costed===0?"UNAVAILABLE":costed===records?"COMPLETE":"PARTIAL",simulated:a.simulated&&b.simulated};
}

function CompareTab({attempts,current,select}:{attempts:AttemptSummary[];current:number;select:(n:number)=>void}){
 if(attempts.length<2)return <div className="tracer-empty"><h3>Compare execution attempts</h3><p>A second recorded attempt is required. Attempts appear here after a revision or retry.</p></div>;
 return <div className="tracer-detail tracer-compare"><h3>Compare execution attempts</h3><p><small>Select an attempt to open its trace. Unknown values stay blank rather than zero.</small></p>
 <div className="tracer-tree"><div className="tracer-row tracer-columns" style={{gridTemplateColumns:"72px minmax(130px,1.6fr) repeat(6,minmax(64px,1fr))"}}><span>Attempt</span><span>Status</span><span>Time</span><span>Steps</span><span title={inputTitle}>Input excl. cache</span><span>Cache read</span><span>Output</span><span>Cost</span></div>
 {attempts.map(a=><div key={a.attempt} className={"tracer-row"+(a.attempt===current?" selected":"")} style={{gridTemplateColumns:"72px minmax(130px,1.6fr) repeat(6,minmax(64px,1fr))"}}><button className="tracer-attempt-link" aria-label={`Open attempt ${a.attempt}`} aria-current={a.attempt===current?"true":undefined} onClick={()=>select(a.attempt)}>#{a.attempt}</button><span>{a.status}</span><span>{a.durationMs===null?"open":duration(a.durationMs)}</span><span>{a.spanCount}</span><span>{fig(inputExcludingCacheReads(a.totals))}</span><span>{number(a.totals.cacheReadTokens)}</span><span>{number(a.totals.outputTokens)}</span><span>{money(a.totals.costMicroUsd)}{a.totals.costCoverage==="PARTIAL"?" (partial)":""}{a.totals.simulated?" (sim.)":""}</span></div>)}</div></div>;
}

export function Executions({projectId}:{projectId:string}){
 const [data,setData]=useState<Awaited<ReturnType<typeof listTraceSummaries>>|null>(null);
 const [error,setError]=useState(""),[reload,setReload]=useState(0);
 const [query,setQuery]=useState(""),[status,setStatus]=useState("All statuses"),[sort,setSort]=useState("Latest"),[origin,setOrigin]=useState("All origins");
 useEffect(()=>{setData(null)},[projectId]);
 useEffect(()=>{
  let active=true;setError("");
  listTraceSummaries(projectId).then(r=>{if(active)setData(r)}).catch(e=>{if(active)setError(String(e))});
  return()=>{active=false};
 },[projectId,reload]);
 // A running issue emits many execution events. Refresh the list once they
 // settle, in place, so the Owner's search, filter and sort stay as they are.
 useEffect(()=>{
  if(!(window as any).runtime?.EventsOnMultiple)return;
  let timer:ReturnType<typeof setTimeout>|undefined;
  const off=EventsOn("issue-execution",()=>{clearTimeout(timer);timer=setTimeout(()=>setReload(n=>n+1),executionRefreshDelay)});
  return()=>{clearTimeout(timer);off()};
 },[]);
 const rows=(data?.rows??[]).filter(r=>(status==="All statuses"||r.status===status)&&originMatches(r,origin)&&(r.issueKey+" "+r.title).toLowerCase().includes(query.toLowerCase())).sort((a,b)=>sort==="Duration"?(b.durationMs??-1)-(a.durationMs??-1):sort==="Known cost"?(b.totals.costMicroUsd??-1)-(a.totals.costMicroUsd??-1):Date.parse(b.startedAt)-Date.parse(a.startedAt));
 const tokens=(t:Totals)=>fig(nonCacheRead(t));
 const open=(r:ExplorerRow)=>window.dispatchEvent(new CustomEvent("ae:open-trace",{detail:{issueId:r.issueId,attempt:r.attempt}}));
 const all=data?.rows??[];
 const knownCosts=all.filter(r=>r.totals.costMicroUsd!==null&&!r.totals.simulated);
 const stats=[["Active",all.filter(r=>["RUNNING","IN_PROGRESS","ACTIVE"].includes(r.status.toUpperCase())).length,"Observed traces"],["Completed",all.filter(r=>["DONE","COMPLETED","SUCCEEDED","ACCEPTED"].includes(r.status.toUpperCase())).length,"Recorded traces"],["Failed",all.filter(r=>["FAILED","INTERRUPTED","CANCELLED","LOST","QUARANTINED"].includes(r.status.toUpperCase())).length,"Inspect evidence"],["Known cost",knownCosts.length?money(knownCosts.reduce((n,r)=>n+(r.totals.costMicroUsd??0),0)):"—","Reported only"]];
 return <section className="tracer tracer-executions desk-page">
  <div className="desk-page-head"><div><h1>Executions</h1><small>Execution attempts across issues and direct chat conversations</small></div><small>{data?rows.length+" traces":""}</small></div>
  {data&&<div className="desk-metrics">{stats.map(([label,value,detail])=><div className="desk-metric" key={label}><small>{label}</small><strong>{value}</strong><small>{detail}</small></div>)}</div>}
  <div className="tracer-toolbar"><div className="tracer-search"><Search size={15}/><input placeholder="Search execution or issue…" value={query} onChange={e=>setQuery(e.target.value)}/></div><OriginPicker value={origin} onChange={setOrigin}/><select aria-label="Status" value={status} onChange={e=>setStatus(e.target.value)}>{["All statuses",...new Set((data?.rows??[]).map(r=>r.status))].map(s=><option key={s}>{s}</option>)}</select><select aria-label="Sort" value={sort} onChange={e=>setSort(e.target.value)}>{["Latest","Duration","Known cost"].map(s=><option key={s}>{s}</option>)}</select><button className="tracer-icon-button" title="Refresh executions" aria-label="Refresh executions" onClick={()=>setReload(n=>n+1)}><RefreshCw size={15}/></button></div>
  {error?<div className="tracer-empty" role="alert"><h3>Executions could not be loaded</h3><p>{error}</p></div>:!data?<p>Loading executions…</p>:<>
  {(data.limited||data.failed>0)&&<div className="tracer-notice">Partial history · {data.failed} trace queries failed.</div>}
  {rows.length?<div className="desk-card"><header className="desk-card-header"><h2>Execution history</h2><small>{rows.length} traces</small></header><div className="tracer-execution-table"><table><thead><tr><th>Execution</th><th>Status</th><th>Duration</th><th title="Input excluding cache reads, plus output">Non-cache-read</th><th>Known cost</th><th aria-label="Open trace"/></tr></thead><tbody>{rows.map(r=><tr key={r.issueId+":"+r.attempt} onClick={()=>open(r)}><td><button className="tracer-execution-title" onClick={e=>{e.stopPropagation();open(r)}}>{r.title}</button><small>{r.origin==="CHAT"?r.issueKey+" · Direct chat":r.issueKey+" · Issue · #"+r.attempt}</small></td><td><span className="tracer-status-dot" data-status={r.status}/>{r.status.toLowerCase().replace(/_/g," ")}</td><td>{duration(r.durationMs)}</td><td>{tokens(r.totals)}</td><td>{money(r.totals.costMicroUsd)}{r.totals.simulated&&<small>Simulated</small>}{r.totals.costCoverage==="PARTIAL"&&<small>Partial</small>}</td><td><ArrowUpRight size={14}/></td></tr>)}</tbody></table></div></div>:<div className="tracer-empty"><Activity size={28}/><h3>No matching executions</h3><p>Change filters or start an issue execution.</p></div>}
  <small>Persisted issue traces and direct chat traces from stored replies · Known cost is not subscription quota. Simulated usage is not provider billing.</small></>}
 </section>;
}

const origins=["All origins","Issue","Direct chat"];
function OriginPicker({value,onChange}:{value:string;onChange:(v:string)=>void}){
 return <select aria-label="Origin" value={value} onChange={e=>onChange(e.target.value)}>{origins.map(o=><option key={o}>{o}</option>)}</select>;
}

