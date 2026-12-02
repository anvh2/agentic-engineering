import {useEffect,useState} from "react";
import {Activity,ChevronDown,ChevronRight,PanelRight,Search} from "lucide-react";
import {fixtureSource,productionSource,previewEnabled,usageFor,type Trace,type Span} from "./source";
import "./tracer.css";

const number=(n:number)=>n.toLocaleString();
const money=(n:number|null)=>n===null?"—":"$"+n.toFixed(4);
const duration=(ms:number)=>ms<1000?ms+"ms":(ms/1000).toFixed(ms%1000?1:0)+"s";
const tabs=["Trace","Context","Usage","Compare"];
const inspectorTabs=["Overview","Context","Events","Raw"];
export function Tracer({issueId}:{issueId:string}){
 const [data,setData]=useState<Trace|null>(null);
 const [preview,setPreview]=useState(false);
 const [loading,setLoading]=useState(true);
 const [error,setError]=useState("");
 useEffect(()=>{
  let active=true;setLoading(true);setData(null);setError("");
  void (preview?fixtureSource:productionSource).load(issueId).then(result=>{if(active)setData(result)}).catch(e=>{if(active)setError(String(e))}).finally(()=>{if(active)setLoading(false)});
  return()=>{active=false};
 },[issueId,preview]);
 return <section className="tracer">
  <header className="tracer-heading"><div className="tracer-issue-title" title={data?data.trace.issue_key+" · "+data.trace.issue_title:undefined}>{data?data.trace.issue_key+" · "+data.trace.issue_title:""}</div>{previewEnabled&&<button onClick={()=>setPreview(v=>!v)}>{preview?"Exit fixture preview":"Open fixture preview"}</button>}</header>
  {preview&&<small className="tracer-fixture-label">Development fixture · Synthetic telemetry</small>}
  {loading?<p>Loading trace…</p>:error?<p role="alert">{error}</p>:data?<TraceView key={data.trace.issue_key} data={data}/>:<div className="tracer-empty"><Activity size={28}/><h2>No execution telemetry yet</h2><p>{issueId?"Selected issue: "+issueId:"Select an issue from Executions or Working."}</p><small>Production telemetry storage is not connected yet.</small></div>}
 </section>;
}
function TraceView({data}:{data:Trace}){
 const [view,setView]=useState("Trace"),[inspect,setInspect]=useState("Overview");
 const [selected,setSelected]=useState("guide"),[expanded,setExpanded]=useState(new Set(["root","prepare","dev","context","investigate","review"]));
 const [query,setQuery]=useState(""),[panel,setPanel]=useState(true),[attempt,setAttempt]=useState("1"),[budget,setBudget]=useState(data.budget_snapshot.limit_usd);
 const root=data.spans.find(s=>s.parent_span_id===null)!;
 const current=data.spans.find(s=>s.span_id===selected)??root;
 const total=usageFor(data,root.span_id);
 const byId=new Map(data.spans.map(s=>[s.span_id,s]));
 const depth=(s:Span):number=>s.parent_span_id?1+depth(byId.get(s.parent_span_id)!):0;
 const visible=(s:Span):boolean=>!s.parent_span_id||(expanded.has(s.parent_span_id)&&visible(byId.get(s.parent_span_id)!));
 const toggle=(id:string)=>setExpanded(old=>{const next=new Set(old);if(next.has(id))next.delete(id);else next.add(id);return next});
 const sum=(key:"uncached_input_tokens"|"cache_read_tokens"|"cache_creation_tokens"|"output_tokens")=>data.usage_records.reduce((n,u)=>n+u[key],0);
 const details=usageFor(data,current.span_id);
 const select=(id:string)=>{setSelected(id);setPanel(true);setInspect("Overview")};
 const move=(delta:number)=>select(data.spans[Math.max(0,Math.min(data.spans.length-1,data.spans.indexOf(current)+delta))].span_id);
 return <>
 <div className="tracer-meta"><span className="pill">{data.trace.status}</span><small>Claude → Codex · 2 repositories</small><select aria-label="Attempt" value={attempt} onChange={e=>setAttempt(e.target.value)}><option value="1">Attempt 1</option><option value="2">Attempt 2 · Not started</option></select></div>
 {attempt==="1"&&<div className="tracer-budget"><div className="tracer-budget-main"><div className="tracer-between"><small>Known estimated cost / budget</small><select aria-label="Illustrative budget" value={budget} onChange={e=>setBudget(Number(e.target.value))}>{[2,5,10].map(n=><option key={n} value={n}>${n.toFixed(2)}</option>)}</select></div><strong>{money(total.cost)} <small>/ ${budget.toFixed(2)}</small></strong><div className="tracer-meter"><i style={{width:Math.min(100,(total.cost??0)/budget*100)+"%"}}/></div><div className="tracer-between"><small>{((total.cost??0)/budget*100).toFixed(1)}% known spend</small><small>${(budget-(total.cost??0)).toFixed(2)} nominal remaining</small></div><small>Partial cost coverage · {total.covered}/{total.records.length} records · Not subscription quota</small></div><div className="tracer-stat"><small>Cache read</small><strong>{number(total.cache)}</strong></div><div className="tracer-stat"><small>Elapsed</small><strong>{duration(data.trace.duration_ms)}</strong></div><div className="tracer-stat"><small>Agent turns</small><strong>{data.spans.filter(s=>s.kind==="AGENT").length}</strong></div></div>}
 <div className="tracer-tabs">{tabs.map(t=><button key={t} className={view===t?"active":""} onClick={()=>setView(t)}>{t}</button>)}</div>
 {attempt!=="1"?<div className="tracer-empty">No execution telemetry yet.</div>:view==="Trace"?<>
 <div className="tracer-toolbar"><div className="tracer-search"><Search size={15} aria-hidden="true"/><input aria-label="Filter steps" placeholder="Filter steps…" value={query} onChange={e=>setQuery(e.target.value)}/></div><button onClick={()=>setExpanded(expanded.size===data.spans.length?new Set(["root"]):new Set(data.spans.map(s=>s.span_id)))}>{expanded.size===data.spans.length?"Collapse":"Expand"}</button><button aria-label="Toggle inspector" onClick={()=>setPanel(v=>!v)}><PanelRight size={16}/></button></div>
 <div className={"tracer-split"+(panel?"":" no-inspector")}>
 <div className="tracer-tree"><div className="tracer-row tracer-columns"><span>Step</span><span>Waterfall</span><span>Time</span><span>Cache</span><span>Cost</span></div>
 {data.spans.filter(s=>query?s.name.toLowerCase().includes(query.toLowerCase()):visible(s)).map(s=>{
 const children=data.spans.some(x=>x.parent_span_id===s.span_id),u=usageFor(data,s.span_id);
 return <div key={s.span_id} className={"tracer-row"+(selected===s.span_id?" selected":"")}><div className="tracer-step" style={{paddingLeft:depth(s)*13}}>{children?<button aria-label={(expanded.has(s.span_id)?"Collapse ":"Expand ")+s.name} onClick={()=>toggle(s.span_id)}>{expanded.has(s.span_id)?<ChevronDown size={13}/>:<ChevronRight size={13}/>}</button>:<span className="tracer-indent"/>}<button className="tracer-name" title={s.name} onClick={()=>select(s.span_id)}><span className="tracer-dot" data-kind={s.kind}/>{s.name}</button></div><div className="tracer-waterfall"><i data-kind={s.kind} style={{left:s.start_ms/data.trace.duration_ms*100+"%",width:s.duration_ms/data.trace.duration_ms*100+"%"}}/></div><span>{duration(s.duration_ms)}</span><span>{u.records.length?number(u.cache):"—"}</span><span>{money(u.cost)}</span></div>})}</div>
 {panel&&<aside className="tracer-inspector"><div className="tracer-between"><small>{current.kind} · {current.span_id}</small><div className="tracer-inspector-actions"><button aria-label="Previous span" onClick={()=>move(-1)}>‹</button><button aria-label="Next span" onClick={()=>move(1)}>›</button><button aria-label="Close inspector" onClick={()=>setPanel(false)}>×</button></div></div><h3>{current.name}</h3><div className="tracer-tabs">{inspectorTabs.map(t=><button key={t} className={inspect===t?"active":""} onClick={()=>setInspect(t)}>{t}</button>)}</div>
 {inspect==="Overview"?<><dl><dt>Duration</dt><dd>{duration(current.duration_ms)}</dd><dt>Source</dt><dd>{current.source}</dd><dt>Status</dt><dd>{current.status}</dd><dt>Cache read</dt><dd>{details.records.length?number(details.cache):"Unavailable"}</dd><dt>Known cost</dt><dd>{money(details.cost)}</dd>{Object.entries(current.attributes).map(([k,v])=><div className="tracer-attribute" key={k}><dt>{k.replaceAll("_"," ")}</dt><dd>{String(v)}</dd></div>)}</dl>{current.kind==="KNOWLEDGE"&&<div className="tracer-notice">Inspect retrieval size and selection policy before tuning knowledge assignments.</div>}</>:inspect==="Context"?<pre>{JSON.stringify(current.attributes,null,2)}</pre>:inspect==="Events"?<dl>{data.span_events.filter(e=>e.span_id===current.span_id).map((e,i)=><div className="tracer-attribute" key={i}><dt>+{duration(e.at_ms)}</dt><dd>{e.name}</dd></div>)}</dl>:<pre>{JSON.stringify(current,null,2)}</pre>}
 </aside>}</div></>:view==="Context"?<div className="tracer-detail"><h3>Context composition</h3>{data.spans.filter(s=>typeof s.attributes.content_bytes==="number").map(s=><div className="tracer-context" key={s.span_id}><div className="tracer-between"><span>{s.name}</span><small>{number(Number(s.attributes.content_bytes))} B</small></div><div className="tracer-meter"><i style={{width:Math.min(100,Number(s.attributes.content_bytes)/13000*100)+"%"}}/></div></div>)}</div>:view==="Usage"?<div className="tracer-detail"><h3>Usage breakdown</h3><dl>{(["uncached_input_tokens","cache_read_tokens","cache_creation_tokens","output_tokens"] as const).map(k=><div className="tracer-attribute" key={k}><dt>{k.replaceAll("_"," ")}</dt><dd>{number(sum(k))}</dd></div>)}</dl><h3>Agent turns</h3>{data.spans.filter(s=>s.kind==="AGENT").map(s=><div className="tracer-between" key={s.span_id}><span>{s.name}</span><span>{number(usageFor(data,s.span_id).cache)} cached · {money(usageFor(data,s.span_id).cost)}</span></div>)}</div>:<div className="tracer-empty"><h3>Compare execution attempts</h3><p>A second completed attempt is required.</p><button onClick={()=>{setAttempt("2");setView("Trace")}}>View next attempt</button></div>}
 </>;
}
