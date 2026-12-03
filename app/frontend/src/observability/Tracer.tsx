import {useEffect,useMemo,useState} from "react";
import {Activity,ChevronDown,ChevronRight,PanelRight,Search} from "lucide-react";
import {fixtureSource,listExecutions,productionSource,previewEnabled,usageFor,type Attempt,type ExecutionRow,type AttemptSummary,type Count,type Span,type Totals,type TraceView} from "./source";
import "./tracer.css";

// Unknown stays unknown: null renders as an em dash, never as zero.
const number=(n:Count)=>n===null?"—":n.toLocaleString();
const money=(micro:Count)=>micro===null?"—":"$"+(micro/1e6).toFixed(4);
const duration=(ms:Count)=>ms===null?"running":ms<1000?ms+"ms":(ms/1000).toFixed(ms%1000?1:0)+"s";
const tabs=["Trace","Context","Usage","Compare"];
const inspectorTabs=["Overview","Context","Events","Raw"];
const reasons:Record<string,string>={
 STORAGE_UNAVAILABLE:"Observability storage is unavailable, so no telemetry can be shown.",
 NO_TELEMETRY:"This issue has no recorded execution telemetry yet. Start an execution to record a trace.",
 NO_SUCH_ATTEMPT:"The selected attempt has no recorded telemetry.",
};

export function Tracer({issueId:routed}:{issueId:string}){
 const [picked,setPicked]=useState("");
 const issueId=routed||picked;
 const [view,setView]=useState<TraceView|null>(null);
 const [preview,setPreview]=useState(false);
 const [attempt,setAttempt]=useState(0);
 const [loading,setLoading]=useState(true);
 const [error,setError]=useState("");
 const [reload,setReload]=useState(0);
 useEffect(()=>{setAttempt(0)},[issueId,preview]);
 useEffect(()=>{
  if(!issueId&&!preview){setLoading(false);setView(null);return;}
  let active=true;setLoading(true);setError("");
  void (preview?fixtureSource:productionSource).load(issueId,attempt)
   .then(result=>{if(active)setView(result)})
   .catch(e=>{if(active){setView(null);setError(e instanceof Error?e.message:String(e))}})
   .finally(()=>{if(active)setLoading(false)});
  return()=>{active=false};
 },[issueId,preview,attempt,reload]);
 const title=view?.issue.key?view.issue.key+" · "+view.issue.title:"";
 return <section className="tracer">
  <header className="tracer-heading"><div className="tracer-issue-title" title={title}>{!routed&&picked&&<button aria-label="Back to executions" onClick={()=>{setPicked("");setView(null)}}>← Executions</button>} {title}</div>{previewEnabled&&<button onClick={()=>setPreview(v=>!v)}>{preview?"Exit fixture preview":"Open fixture preview"}</button>}</header>
  {preview&&<small className="tracer-fixture-label">Development fixture · Synthetic telemetry</small>}
  {error?<div className="tracer-empty" role="alert"><Activity size={28}/><h2>Trace could not be loaded</h2><p>{error}</p><button onClick={()=>setReload(n=>n+1)}>Retry</button></div>
  :loading&&!view?<p>Loading trace…</p>
  :!issueId&&!preview?<ExecutionList onPick={setPicked}/>
  :view&&view.available&&view.attempt?<TraceBody key={view.attempt.traceId} view={view} attempt={view.attempt} select={setAttempt} loading={loading}/>
  :<div className="tracer-empty"><Activity size={28}/><h2>No execution telemetry</h2><p>{reasons[view?.reason??""]??"Telemetry is unavailable."}</p>{view&&view.attempts.length>1&&<AttemptPicker attempts={view.attempts} value={attempt} onChange={setAttempt}/>}</div>}
 </section>;
}

function ExecutionList({onPick}:{onPick:(id:string)=>void}){
 const [rows,setRows]=useState<ExecutionRow[]|null>(null);
 const [error,setError]=useState("");
 useEffect(()=>{let active=true;listExecutions().then(r=>{if(active)setRows(r)}).catch(e=>{if(active)setError(e instanceof Error?e.message:String(e))});return()=>{active=false}},[]);
 if(error)return <div className="tracer-empty" role="alert"><Activity size={28}/><h2>Executions could not be loaded</h2><p>{error}</p></div>;
 if(!rows)return <p>Loading executions…</p>;
 if(!rows.length)return <div className="tracer-empty"><Activity size={28}/><h2>No executions yet</h2><p>Start an issue from Work to record a trace.</p></div>;
 return <div className="tracer-tree" role="list" aria-label="Executions">
  <div className="tracer-row tracer-columns" style={{gridTemplateColumns:"90px minmax(180px,2fr) 150px 70px"}}><span>Issue</span><span style={{textAlign:"left"}}>Title</span><span>Phase</span><span>Attempt</span></div>
  {rows.map(r=><button key={r.issueId} role="listitem" className="tracer-row" style={{gridTemplateColumns:"90px minmax(180px,2fr) 150px 70px",width:"100%",textAlign:"left",background:"transparent",border:0,color:"inherit"}} onClick={()=>onPick(r.issueId)}><span>{r.issueKey}</span><span className="tracer-name" style={{textAlign:"left"}} title={r.title}>{r.title}</span><span>{r.phase}</span><span>{r.attempt}</span></button>)}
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
 const [expanded,setExpanded]=useState(()=>new Set(attempt.spans.filter(s=>s.kind==="EXECUTION"||s.kind==="RUN").map(s=>s.id)));
 const [query,setQuery]=useState(""),[panel,setPanel]=useState(true);
 const byId=useMemo(()=>new Map(attempt.spans.map(s=>[s.id,s])),[attempt]);
 const ordered=useMemo(()=>{
  const kids=new Map<string,Span[]>();
  for(const s of attempt.spans){const key=byId.has(s.parentId)?s.parentId:"";kids.set(key,[...(kids.get(key)??[]),s]);}
  const out:Span[]=[];
  const walk=(parent:string)=>{for(const s of (kids.get(parent)??[]).sort((a,b)=>a.startMs-b.startMs)){out.push(s);walk(s.id);}};
  walk("");
  return out;
 },[attempt,byId]);
 const hasChildren=(id:string)=>attempt.spans.some(s=>s.parentId===id);
 const depth=(s:Span):number=>byId.has(s.parentId)?1+depth(byId.get(s.parentId)!):0;
 const visible=(s:Span):boolean=>!byId.has(s.parentId)||(expanded.has(s.parentId)&&visible(byId.get(s.parentId)!));
 const current=byId.get(selected)??ordered[0];
 const span=Math.max(1,attempt.durationMs??0,...attempt.spans.map(s=>s.startMs+(s.durationMs??0)));
 const toggle=(id:string)=>setExpanded(old=>{const n=new Set(old);if(n.has(id))n.delete(id);else n.add(id);return n});
 const pick=(id:string)=>{setSelected(id);setPanel(true);setInspect("Overview")};
 const move=(delta:number)=>{const i=ordered.findIndex(s=>s.id===current?.id);const next=ordered[Math.max(0,Math.min(ordered.length-1,i+delta))];if(next)pick(next.id)};
 const t=attempt.totals,limit=attempt.budget?.limitMicroUsd??null;
 const share=limit&&t.costMicroUsd!==null?t.costMicroUsd/limit*100:null;
 const turnsCount=attempt.turns.length;
 const visibleSpans=ordered.filter(s=>query?s.name.toLowerCase().includes(query.toLowerCase()):visible(s));
 const details=current?usageFor(attempt,current.id):null;
 return <>
 <div className="tracer-meta"><span className="pill">{attempt.status}</span>{!attempt.finalized&&<small>In progress or not finalized</small>}<small>{view.issue.assignee&&view.issue.reviewer?view.issue.assignee+" → "+view.issue.reviewer:""}{view.issue.repositoryCount?" · "+view.issue.repositoryCount+(view.issue.repositoryCount===1?" repository":" repositories"):""}</small><AttemptPicker attempts={view.attempts} value={attempt.attempt} onChange={select}/>{loading&&<small>Loading…</small>}</div>
 {view.pipeline&&view.pipeline.state!=="ACTIVE"&&<div className="tracer-notice" role="status">Telemetry pipeline {view.pipeline.state.toLowerCase()}: {view.pipeline.reasons.join(", ")||"no reason reported"}. Executions are not affected; some telemetry may be missing.</div>}
 {attempt.completeness&&attempt.completeness.status!=="COMPLETE"&&<div className="tracer-notice" role="status">Trace {attempt.completeness.status.toLowerCase()}: {attempt.completeness.reasons.join(", ")||"no reason reported"}. Absent figures are unknown, not zero.</div>}
 {attempt.truncated.length>0&&<div className="tracer-notice">Partial view: {attempt.truncated.join(", ")} exceeded the display bound.</div>}
 <div className="tracer-budget"><div className="tracer-budget-main"><small>Known estimated cost{limit!==null?" / budget":""}</small><strong>{money(t.costMicroUsd)}{limit!==null&&<small> / {money(limit)}</small>}</strong>{share!==null&&<div className="tracer-meter"><i style={{width:Math.min(100,share)+"%"}}/></div>}<small>{limit===null?"No budget snapshot recorded · ":share!==null?share.toFixed(1)+"% of snapshot budget · "+(attempt.budget?.enforcement??"")+" · ":""}{coverageLabel(t)}</small></div><div className="tracer-stat"><small>Cache read</small><strong>{number(t.cacheReadTokens)}</strong></div><div className="tracer-stat"><small>{attempt.finalized?"Elapsed":"Elapsed so far"}</small><strong>{duration(attempt.durationMs??span)}</strong></div><div className="tracer-stat"><small>Agent turns</small><strong>{turnsCount}</strong></div></div>
 <div className="tracer-tabs">{tabs.map(n=><button key={n} className={tab===n?"active":""} onClick={()=>setTab(n)}>{n}</button>)}</div>
 {tab==="Trace"?<>
 <div className="tracer-toolbar"><div className="tracer-search"><Search size={15} aria-hidden="true"/><input aria-label="Filter steps" placeholder="Filter steps…" value={query} onChange={e=>setQuery(e.target.value)}/></div><button onClick={()=>setExpanded(expanded.size>=attempt.spans.filter(s=>hasChildren(s.id)).length?new Set():new Set(attempt.spans.map(s=>s.id)))}>{expanded.size>=attempt.spans.filter(s=>hasChildren(s.id)).length?"Collapse":"Expand"}</button><button aria-label="Toggle inspector" onClick={()=>setPanel(v=>!v)}><PanelRight size={16}/></button></div>
 <div className={"tracer-split"+(panel?"":" no-inspector")}>
 <div className="tracer-tree"><div className="tracer-row tracer-columns"><span>Step</span><span>Waterfall</span><span>Time</span><span>Cache</span><span>Cost</span></div>
 {visibleSpans.length===0&&<p style={{padding:10}}>No steps match.</p>}
 {visibleSpans.map(s=>{
  const u=usageFor(attempt,s.id);
  return <div key={s.id} className={"tracer-row"+(current?.id===s.id?" selected":"")}><div className="tracer-step" style={{paddingLeft:(query?0:depth(s))*13}}>{hasChildren(s.id)&&!query?<button aria-label={(expanded.has(s.id)?"Collapse ":"Expand ")+s.name} onClick={()=>toggle(s.id)}>{expanded.has(s.id)?<ChevronDown size={13}/>:<ChevronRight size={13}/>}</button>:<span className="tracer-indent"/>}<button className="tracer-name" title={s.name} onClick={()=>pick(s.id)}><span className="tracer-dot" data-kind={s.kind}/>{s.name}</button></div><div className="tracer-waterfall"><i data-kind={s.kind} style={{left:Math.min(99,s.startMs/span*100)+"%",width:Math.max(0.5,(s.durationMs??0)/span*100)+"%"}}/></div><span>{duration(s.durationMs)}</span><span>{u.records?number(u.cacheReadTokens):"—"}</span><span>{money(u.costMicroUsd)}</span></div>})}</div>
 {panel&&current&&details&&<aside className="tracer-inspector"><div className="tracer-between"><small>{current.kind} · {current.id.slice(0,8)}</small><div className="tracer-inspector-actions"><button aria-label="Previous span" onClick={()=>move(-1)}>‹</button><button aria-label="Next span" onClick={()=>move(1)}>›</button><button aria-label="Close inspector" onClick={()=>setPanel(false)}>×</button></div></div><h3>{current.name}</h3><div className="tracer-tabs">{inspectorTabs.map(n=><button key={n} className={inspect===n?"active":""} onClick={()=>setInspect(n)}>{n}</button>)}</div>
 {inspect==="Overview"?<dl><dt>Duration</dt><dd>{duration(current.durationMs)}</dd><dt>Source</dt><dd>{current.source}</dd><dt>Status</dt><dd>{current.status}</dd><dt>Cache read</dt><dd>{details.records?number(details.cacheReadTokens):"Unavailable"}</dd><dt>Known cost</dt><dd>{money(details.costMicroUsd)}</dd>{Object.entries(current.attributes).map(([k,v])=><div className="tracer-attribute" key={k}><dt>{k.replaceAll("_"," ")}</dt><dd>{v}</dd></div>)}</dl>
 :inspect==="Context"?<ContextList items={attempt.context.filter(c=>c.spanId===current.id)} empty="No context items recorded for this step."/>
 :inspect==="Events"?<dl>{attempt.events.filter(e=>e.spanId===current.id).map(e=><div className="tracer-attribute" key={e.id}><dt>+{duration(e.atMs-current.startMs)}</dt><dd>{e.name}</dd></div>)}{!attempt.events.some(e=>e.spanId===current.id)&&<dd>No events recorded.</dd>}</dl>
 :<pre>{JSON.stringify(current,null,2)}</pre>}
 </aside>}</div></>
 :tab==="Context"?<div className="tracer-detail"><h3>Context composition</h3><p><small>Bytes are measured by the runtime; token figures marked ≈ are estimates. Available, selected and injected are distinct states.</small></p><ContextList items={attempt.context} empty="No context telemetry was recorded for this attempt."/></div>
 :tab==="Usage"?<UsageTab attempt={attempt}/>
 :<CompareTab attempts={view.attempts} current={attempt.attempt} select={select}/>}
 </>;
}

function ContextList({items,empty}:{items:Attempt["context"];empty:string}){
 if(items.length===0)return <p>{empty}</p>;
 const max=Math.max(1,...items.map(i=>i.bytes??0));
 return <>{items.map(i=><div className="tracer-context" key={i.id}><div className="tracer-between"><span>{i.key||i.kind} <small>· {i.action}{i.loadPolicy?" · "+i.loadPolicy:""}</small></span><small>{i.bytes===null?"size unknown":number(i.bytes)+" B"}{i.estimatedTokens!==null?" · ≈"+number(i.estimatedTokens)+" tok":""}</small></div>{i.bytes!==null&&<div className="tracer-meter"><i style={{width:Math.min(100,i.bytes/max*100)+"%"}}/></div>}{i.reason&&<small>{i.reason}</small>}</div>)}</>;
}

function UsageTab({attempt}:{attempt:Attempt}){
 const t=attempt.totals;
 const rows:[string,Count][]=[["Uncached input",t.uncachedInputTokens],["Cache read",t.cacheReadTokens],["Cache creation",t.cacheCreationTokens],["Output",t.outputTokens],["Reasoning",t.reasoningTokens]];
 const agent=(id:string)=>attempt.agents.find(a=>a.id===id);
 const byAgent=new Map<string,Totals>();
 for(const turn of attempt.turns){
  const u=usageFor(attempt,turn.spanId);
  if(u.records)byAgent.set(turn.agentId,mergeTotals(byAgent.get(turn.agentId),u));
 }
 return <div className="tracer-detail"><h3>Usage breakdown</h3><p><small>Aggregate provider usage across turns, not a context-window size. {coverageLabel(t)}</small></p>
 <dl>{rows.map(([k,v])=><div className="tracer-attribute" key={k}><dt>{k}</dt><dd>{number(v)}</dd></div>)}<div className="tracer-attribute"><dt>Known cost</dt><dd>{money(t.costMicroUsd)}</dd></div></dl>
 <h3>Per agent</h3>{byAgent.size===0?<p>No per-agent usage recorded.</p>:[...byAgent].map(([id,u])=><div className="tracer-between" key={id}><span>{agent(id)?.role||agent(id)?.agentId||id} <small>{agent(id)?.harness}</small></span><span>{number(u.cacheReadTokens)} cached · {number(u.outputTokens)} out · {money(u.costMicroUsd)}</span></div>)}
 <h3>Per turn</h3>{attempt.turns.length===0?<p>No agent turns recorded.</p>:attempt.turns.map(turn=>{const u=usageFor(attempt,turn.spanId);return <div className="tracer-between" key={turn.id}><span>#{turn.ordinal} {turn.phase} <small>{turn.status}</small></span><span>{u.records?number(u.cacheReadTokens)+" cached · "+number(u.outputTokens)+" out · "+money(u.costMicroUsd):"usage unavailable"}</span></div>})}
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
 return <div className="tracer-detail"><h3>Compare execution attempts</h3><p><small>Select an attempt to open its trace. Unknown values stay blank rather than zero.</small></p>
 <div className="tracer-tree"><div className="tracer-row tracer-columns" style={{gridTemplateColumns:"72px minmax(130px,1.6fr) repeat(6,minmax(64px,1fr))"}}><span>Attempt</span><span>Status</span><span>Time</span><span>Steps</span><span>Uncached</span><span>Cache read</span><span>Output</span><span>Cost</span></div>
 {attempts.map(a=><div key={a.attempt} className={"tracer-row"+(a.attempt===current?" selected":"")} style={{gridTemplateColumns:"72px minmax(130px,1.6fr) repeat(6,minmax(64px,1fr))"}}><button onClick={()=>select(a.attempt)}>#{a.attempt}</button><span>{a.status}</span><span>{a.durationMs===null?"open":duration(a.durationMs)}</span><span>{a.spanCount}</span><span>{number(a.totals.uncachedInputTokens)}</span><span>{number(a.totals.cacheReadTokens)}</span><span>{number(a.totals.outputTokens)}</span><span>{money(a.totals.costMicroUsd)}{a.totals.costCoverage==="PARTIAL"?" (partial)":""}{a.totals.simulated?" (sim.)":""}</span></div>)}</div></div>;
}
