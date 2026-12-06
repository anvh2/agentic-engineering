import {useEffect,useState} from "react";
import {BrowserOpenURL} from "../wailsjs/runtime/runtime";
import {ExternalLink} from "lucide-react";
import type {Execution} from "../services/issue-runtime";

export const policies = [
 {value:"KEEP_ISOLATED",label:"Keep isolated",description:"Accept without publishing."},
 {value:"EXPORT_PATCHES",label:"Export patches",description:"Export reviewed changes."},
 {value:"LOCAL_COMMITS",label:"Local commits",description:"Commit on dedicated delivery branches."},
 {value:"PULL_REQUESTS",label:"Pull requests",description:"Push and create draft pull requests."},
] as const;

export type DeliveryPolicy = typeof policies[number]["value"];
export type DeliveryGate = {label:string;status:string;upstreamPath?:string;kind?:string};
export type DeliveryPlan = {revision:string;blockers?:string[];stages?:string[][];repositories:{path:string;targetBranch:string;deliveryBranch:string;dependencies:DeliveryGate[]}[]};
export type DeliveryAcceptance = {policy:DeliveryPolicy;note:string;planRevision:string;remoteAuthorized:boolean;dependencyConfirmed:boolean};
export type DeliveryRepositoryView = {
 path:string; status:string; recovery?:{retryAllowed:boolean;reason:string;nextAction?:string;revision:string}; targetBranch?:string; blocker?:string; branch?:string; commit?:string; prUrl?:string; prHead?:string;
 ci?:string; approvals?:string; protection?:string; dependencies?:DeliveryGate[];
};
export type DeliveryGroupView = {stages?:string[][];status:string;policy:string;repositories:DeliveryRepositoryView[];events?:DeliveryEvent[]};

export function DeliveryStatus({status}:{status?:string}){
 const label=status?status.toLowerCase().replace(/_/g," ").replace(/^./,s=>s.toUpperCase()):"Unavailable";
 const tone=["COMPLETED","PASSED","SATISFIED","MERGED"].includes(status??"")?"success":["FAILED","ERROR"].includes(status??"")?"danger":["BLOCKED","PARTIAL_SUCCESS","PENDING"].includes(status??"")?"warning":["PREPARING","COMMITTING","PUSHING","PR_OPEN","VERIFYING","READY_TO_MERGE","MERGING","RUNNING"].includes(status??"")?"active":"neutral";
 return <span className="wk-delivery-status" data-tone={tone}><span aria-hidden="true"/>{label}</span>;
}

export function PullRequestLink({url}:{url?:string}){
 const [error,setError]=useState("");
 let safe:URL|undefined;
 try{if(url){const parsed=new URL(url);if(parsed.protocol==="https:"&&!parsed.username&&!parsed.password)safe=parsed}}catch{/* Invalid backend URL remains unavailable. */}
 return <div className="wk-delivery-pr"><small>Pull request: {safe?<button type="button" className="wk-delivery-pr-link" title={safe.href} onClick={()=>{try{BrowserOpenURL(safe!.href);setError("")}catch{setError("Unable to open browser.")}}}>Open PR <ExternalLink size={12}/></button>:url?"Invalid PR URL":"Unavailable"}</small>{error&&<small role="alert">{error}</small>}</div>;
}

export type DeliveryEvent = {id:string;text:string;at?:string;repository?:string;kind?:string;status?:string};

export function DeliveryTimeline({events,loading=false,error,onReload}:{events?:DeliveryEvent[];loading?:boolean;error?:string;onReload?:()=>void}){
 const [repository,setRepository]=useState("");
 const repositories=Array.from(new Set((events??[]).flatMap(e=>e.repository?[e.repository]:[])));
 const visible=(events??[]).filter(e=>!repository||e.repository===repository);
 return <section className="wk-delivery-timeline" aria-label="Delivery activity">
  <h3>Delivery activity</h3>
  {loading?<p role="status">Loading activity…</p>:error?<div role="alert"><p>{error}</p>{onReload&&<button type="button" onClick={onReload}>Retry loading</button>}</div>:events===undefined?<small>Delivery activity unavailable.</small>:<>
   {repositories.length>0&&<label>Repository <select value={repository} onChange={e=>setRepository(e.target.value)}><option value="">All repositories</option>{repositories.map(path=><option key={path} value={path}>{path}</option>)}</select></label>}
   {visible.length?<ol>{visible.map(event=><li key={event.id}><span className="wk-delivery-event-dot" data-status={event.status} aria-hidden="true"/><div><div className="wk-delivery-event-header"><strong>{event.kind?.replace(/_/g," ")||"Delivery event"}</strong>{event.status&&<DeliveryStatus status={event.status}/>}</div><small>{event.at||"Time unavailable"}{event.repository?" · "+event.repository:""}</small><p>{event.text}</p></div></li>)}</ol>:<small>No delivery events{repository?" for this repository":""}.</small>}
  </>}
 </section>;
}

export type HistoricalDeliveryGroup = DeliveryGroupView & {id:string;attempt:number;acceptedAt?:string};

export function DeliveryHistory({history,loading=false,error,onReload,more=false,onMore}:{history?:HistoricalDeliveryGroup[];loading?:boolean;error?:string;onReload?:()=>void;more?:boolean;onMore?:()=>void}){
 return <section className="wk-delivery-history" aria-label="Delivery history">
  <h3>Delivery history</h3>
  {loading?<p role="status">Loading delivery history…</p>:error?<div role="alert"><p>{error}</p>{onReload&&<button type="button" onClick={onReload}>Retry loading</button>}</div>:history===undefined?<small>Delivery history unavailable.</small>:history.length===0?<small>No previous deliveries.</small>:<>
   <small>Previous deliveries are read-only.</small>
   {history.map(group=><details className="wk-delivery-history-group" key={group.id}>
    <summary><strong>Attempt {group.attempt}</strong><DeliveryStatus status={group.status}/></summary>
    <div className="wk-delivery-history-body">
     {group.acceptedAt&&<small>Accepted: {group.acceptedAt}</small>}
     <small>Policy: {group.policy.replace(/_/g," ")}</small>
     <DeliveryIndicator group={group} accepted={true}/>
     {group.repositories.map(repo=><details key={repo.path} className="wk-delivery-history-repo">
      <summary><span>{repo.path}</span><DeliveryStatus status={repo.status}/></summary>
      <div className="wk-delivery-history-body">
       <small>Branch: {repo.branch??"Unavailable"}</small>
       <small>Commit: {repo.commit??"Unavailable"}</small>
       <PullRequestLink url={repo.prUrl}/>
       <small>PR head: {repo.prHead??"Unavailable"}</small>
       <small>CI: {repo.ci??"Unavailable"}</small>
       {repo.blocker&&<small>{repo.blocker}</small>}
      </div>
     </details>)}
     <DependencyGraph repositories={group.repositories} stages={group.stages}/>
     <DeliveryTimeline events={group.events}/>
    </div>
   </details>)}
   {more&&onMore&&<button type="button" disabled={loading} onClick={onMore}>Show earlier attempts</button>}
  </>}
 </section>;
}

export function DependencyGraph({repositories,stages}:{repositories:{path:string;dependencies?:DeliveryGate[]}[];stages?:string[][]}){
 const name=(path:string)=>path.split("/").filter(Boolean).pop()||path;
 const edges=repositories.flatMap(r=>(r.dependencies??[]).map((gate,i)=>({target:r.path,gate,key:r.path+":"+i})));
 return <section className="wk-delivery-graph" aria-label="Delivery dependency plan">
  <h3>Delivery order</h3>
  {stages?.length?<ol className="wk-delivery-stages">{stages.map((stage,i)=><li key={i}><small>Stage {i+1}{stage.length>1?" · Parallel":""}</small><div>{stage.map(path=><span title={path} key={path}>{name(path)}</span>)}</div></li>)}</ol>:<small>Delivery order unavailable.</small>}
  <h3>Dependency gates</h3>
  {edges.length?edges.map(({target,gate,key})=><div className="wk-delivery-edge" key={key}>
   <span title={gate.upstreamPath}>{gate.upstreamPath?name(gate.upstreamPath):"Upstream unavailable"}</span>
   <div className="wk-delivery-edge-gate"><small>{gate.kind?.replace(/_/g," ")||gate.label}</small>{gate.kind&&<small>{gate.label}</small>}<DeliveryStatus status={gate.status}/><span aria-hidden="true">→</span></div>
   <span title={target}>{name(target)}</span>
  </div>):<small>{repositories.length>0&&repositories.every(r=>Array.isArray(r.dependencies))?"No dependency gates":"Dependency plan unavailable"}</small>}
 </section>;
}

export function DeliveryIndicator({group,accepted}:{group?:DeliveryGroupView;accepted:boolean}){
 if(!group&&!accepted)return null;
 const total=group?.repositories.length??0;
 const completed=group?.repositories.filter(r=>r.status==="COMPLETED").length??0;
 const blocked=group?.repositories.filter(r=>r.status==="BLOCKED").length??0;
 const failed=group?.repositories.filter(r=>r.status==="FAILED").length??0;
 return <div className="wk-delivery-indicator">
  {accepted&&<small className="wk-delivery-accepted">Execution accepted</small>}
  <div className="wk-delivery-card-line"><span>Delivery</span><DeliveryStatus status={group?.status}/></div>
  {group&&total>0&&<><progress aria-label="Repository delivery progress" max={total} value={completed}/><small>{completed}/{total} repositories completed</small></>}
  {group&&total===0&&<small>No repository deliveries</small>}
  {(blocked>0||failed>0)&&<small className="wk-delivery-blockers">{[blocked?blocked+" blocked":"",failed?failed+" failed":""].filter(Boolean).join(" · ")}</small>}
 </div>;
}

export function DeliveryEvidence({run,group,onOpen}:{run?:Execution;group?:DeliveryGroupView;onOpen?:()=>void}){
 const repositories=(run?.repositories??[]).filter(r=>(r.files??[]).length>0);
 return <section className="wk-evidence"><h3>Delivery</h3><small>{group?.status??"Not available"} · {repositories.length} changed repositories</small>{onOpen&&<button type="button" onClick={onOpen}>View delivery</button>}</section>;
}

export function RepositoryRecovery({repository,busy,onRetry}:{repository:DeliveryRepositoryView;busy:boolean;onRetry?:()=>void}){
 if(!["FAILED","BLOCKED"].includes(repository.status))return null;
 const recovery=repository.recovery;
 return <section className="wk-delivery-recovery" aria-label="Repository recovery">
  <strong data-status={repository.status}>{repository.status==="FAILED"?"Delivery failed":"Delivery blocked"}</strong>
  <p>{recovery?.reason||repository.blocker||"Failure details unavailable."}</p>
  {recovery?.nextAction&&<small>Next action: {recovery.nextAction}</small>}
  <small>Retry only this repository. Preserve completed deliveries and reviewed snapshots.</small>
  {!recovery?.retryAllowed&&<small>{recovery?"Retry is not permitted until the blocker is resolved.":"Retry eligibility unavailable."}</small>}
  <button type="button" disabled={busy||!onRetry||!recovery?.retryAllowed||!recovery.revision} onClick={onRetry}>Review retry</button>
 </section>;
}

export function DeliveryDetail({run,group,onMerge,onRetry,onRefresh,history,historyLoading,historyError,onReloadHistory,historyMore,onMoreHistory,loading=false,loadError,onReload}:{run?:Execution;group?:DeliveryGroupView;history?:HistoricalDeliveryGroup[];historyLoading?:boolean;historyError?:string;onReloadHistory?:()=>void;historyMore?:boolean;onMoreHistory?:()=>void;loading?:boolean;loadError?:string;onReload?:()=>void;onMerge?:(path:string,head:string)=>Promise<void>;onRetry?:(path:string,revision:string)=>Promise<void>;onRefresh?:()=>Promise<void>}){
 const [selected,setSelected]=useState<DeliveryRepositoryView>();
 const [authorized,setAuthorized]=useState(false);
 const [retryTarget,setRetryTarget]=useState<{path:string;revision:string}>();
 const [busy,setBusy]=useState(false);
 const [error,setError]=useState("");
 const repositories=(run?.repositories??[]).filter(r=>(r.files??[]).length>0);
 const completed=group?.repositories.filter(r=>r.status==="COMPLETED").length;
 const blocked=group?.repositories.filter(r=>r.status==="BLOCKED").length??0;
 const failed=group?.repositories.filter(r=>r.status==="FAILED").length??0;
 const current=group?.repositories.find(r=>r.path===selected?.path);
 const retryCurrent=group?.repositories.find(r=>r.path===retryTarget?.path);
 const canRetry=!!retryTarget&&!!retryCurrent&&["FAILED","BLOCKED"].includes(retryCurrent.status)&&retryCurrent.recovery?.retryAllowed===true&&retryCurrent.recovery.revision===retryTarget.revision;
 const canMerge=!!current&&current.status==="READY_TO_MERGE"&&!!current.prHead&&current.prHead===selected?.prHead&&current.ci==="PASSED"&&current.approvals==="SATISFIED"&&current.protection==="SATISFIED"&&Array.isArray(current.dependencies)&&current.dependencies.every(g=>g.status==="PASSED");
 const action=async(fn:()=>Promise<void>)=>{setBusy(true);setError("");try{await fn();setSelected(undefined);setRetryTarget(undefined)}catch(e){setError(e instanceof Error?e.message:"Delivery operation failed.")}finally{setBusy(false)}};
 if(loading)return <section aria-busy="true" className="wk-delivery-detail"><h2>Delivery</h2><p role="status">Loading delivery…</p></section>;
 if(loadError)return <section className="wk-delivery-detail"><h2>Delivery</h2><p role="alert" className="wk-error">{loadError}</p>{onReload&&<button type="button" onClick={onReload}>Retry loading</button>}</section>;
 return <section className="wk-evidence wk-delivery-detail" aria-label="Delivery detail"><h2>Delivery</h2><div className="wk-execution-body"><DeliveryStatus status={group?.status}/><small>Execution: {run?.phase??"Not started"}{run?" · Attempt "+run.attempt:""}</small><small>Policy: {group?.policy??"Unavailable"}</small>{group?<><progress max={Math.max(1,group.repositories.length)} value={completed??0}/><small>{completed}/{group.repositories.length} repositories completed</small>{(blocked>0||failed>0)&&<p className="wk-notice">{blocked} blocked · {failed} failed. Completed deliveries are preserved.</p>}</>:<p className="wk-unavailable">{run?.phase==="ACCEPTED"?"This execution was accepted without a delivery plan. Repository evidence below is from the execution.":"No delivery yet. Accepting the execution creates one."}</p>}{group&&onRefresh&&group.repositories.some(r=>["PR_OPEN","VERIFYING","READY_TO_MERGE"].includes(r.status))&&<button type="button" disabled={busy} onClick={()=>void action(async()=>{await onRefresh()})}>Check now</button>}</div>
 {group&&<DependencyGraph repositories={group.repositories} stages={group.stages}/>}
 {repositories.map(r=>{const item=group?.repositories.find(x=>x.path===r.path);return <details className="wk-evidence-group" key={r.path}><summary><span>{r.name}</span><DeliveryStatus status={item?.status}/></summary><div className="wk-execution-body"><small>Reviewed snapshot: {r.snapshotCommit||"Unavailable"}</small><small>Base: {r.baseCommit||"Unavailable"}</small><small>Target branch: {item?.targetBranch??"Unavailable"}</small><small>Delivery branch: {item?.branch??"Unavailable"}</small><small>Commit: {item?.commit??"Unavailable"}</small><PullRequestLink url={item?.prUrl}/><small>PR head: {item?.prHead??"Unavailable"}</small><small>CI: {item?.ci??"Unavailable"}</small><small>Approvals: {item?.approvals??"Unavailable"}</small><small>Branch protection: {item?.protection??"Unavailable"}</small><strong>Dependency gates</strong>{item?.dependencies?.length?item.dependencies.map((g,i)=><small key={i}>{g.label}: {g.status}</small>):<small>{item?.dependencies?"No dependencies":"Dependency plan unavailable"}</small>}<ul className="wk-files">{r.files.map(f=><li key={f.path}>{f.status} {f.path}</li>)}</ul>{item?.status==="READY_TO_MERGE"&&<button type="button" disabled={!onMerge||busy} onClick={()=>{setSelected(item);setAuthorized(false)}}>Review merge</button>}{item&&<RepositoryRecovery repository={item} busy={busy} onRetry={onRetry?()=>{if(item.recovery?.retryAllowed&&item.recovery.revision){setError("");setRetryTarget({path:item.path,revision:item.recovery.revision})}}:undefined}/>}</div></details>})}
 {!repositories.length&&<p className="wk-unavailable">No changed repository evidence.</p>}<DeliveryTimeline events={group?.events}/><DeliveryHistory history={history} loading={historyLoading} error={historyError} onReload={onReloadHistory} more={historyMore} onMore={onMoreHistory}/>{error&&<p className="wk-error" role="alert">{error}</p>}
 {retryTarget&&<div className="wk-overlay"><section className="wk-modal wk-delivery-modal" role="dialog" aria-modal="true" aria-label="Confirm repository retry"><header><strong>Retry repository delivery</strong></header><div className="wk-modal-body"><p>{retryTarget.path}</p><small>Retry the existing reviewed delivery. No agent execution will be restarted.</small>{!canRetry&&<p role="alert">Recovery eligibility changed. Close and review the latest delivery state.</p>}{error&&<p role="alert" className="wk-error">{error}</p>}</div><footer><button type="button" disabled={busy} onClick={()=>setRetryTarget(undefined)}>Cancel</button><button type="button" className="wk-primary" disabled={busy||!canRetry||!onRetry} onClick={()=>{if(onRetry&&canRetry)void action(()=>onRetry(retryTarget.path,retryTarget.revision))}}>{busy?"Retrying…":"Retry delivery"}</button></footer></section></div>}
 {selected&&<div className="wk-overlay"><section className="wk-modal wk-delivery-modal" role="dialog" aria-modal="true" aria-label="Authorize merge"><header><strong>Authorize merge</strong></header><div className="wk-modal-body"><p>{selected.path}</p><small>Exact PR head: {selected.prHead??"Unavailable"}</small><small>{canMerge?"Required gates satisfied":"Merge gates not satisfied"}</small><label><input type="checkbox" checked={authorized} onChange={e=>setAuthorized(e.target.checked)}/> Authorize merge of this exact PR head.</label></div><footer><button type="button" disabled={busy} onClick={()=>setSelected(undefined)}>Cancel</button><button type="button" className="wk-primary" disabled={busy||!authorized||!canMerge||!onMerge} onClick={()=>{if(onMerge&&current?.prHead&&canMerge&&authorized)void action(()=>onMerge(current.path,current.prHead!))}}>Merge repository</button></footer></section></div>}</section>;
}

export function DeliveryAccept({run,note,onClose,onAccept,defaultPolicy="KEEP_ISOLATED",loadPlan,onDeliveryAccept}:{run:Execution;note:string;onClose:()=>void;onAccept:()=>Promise<unknown>;defaultPolicy?:DeliveryPolicy;loadPlan?:(policy:DeliveryPolicy)=>Promise<DeliveryPlan>;onDeliveryAccept?:(input:DeliveryAcceptance)=>Promise<unknown>}){
 const [policy,setPolicy]=useState<DeliveryPolicy>(defaultPolicy);
 const [remote,setRemote]=useState(false);
 const [dependencyConfirmed,setDependencyConfirmed]=useState(false);
 const [busy,setBusy]=useState(false);
 const [acceptError,setAcceptError]=useState("");
 const [plan,setPlan]=useState<DeliveryPlan>();
 const [planLoading,setPlanLoading]=useState(false);
 const [planError,setPlanError]=useState("");
 const [reloads,setReloads]=useState(0);
 const repositories=(run.repositories??[]).filter(r=>(r.files??[]).length>0);
 // The plan depends on the policy and is read from the runtime, never assumed.
 useEffect(()=>{
  if(!loadPlan||!onDeliveryAccept){setPlan(undefined);return}
  let current=true;
  setPlan(undefined);setPlanError("");setPlanLoading(true);
  loadPlan(policy).then(next=>{if(current)setPlan(next)}).catch(e=>{if(current)setPlanError(e instanceof Error?e.message:String(e))}).finally(()=>{if(current)setPlanLoading(false)});
  return()=>{current=false};
 },[policy,loadPlan,onDeliveryAccept,reloads]);
 const blockers=plan?.blockers??[];
 const hasGates=!!plan?.repositories.some(p=>p.dependencies.length>0);
 const planReady=!!plan?.revision&&repositories.every(r=>plan.repositories.some(p=>p.path===r.path));
 const remoteReady=policy!=="PULL_REQUESTS"||(remote&&(!hasGates||dependencyConfirmed));
 const enabled=!onDeliveryAccept?policy==="KEEP_ISOLATED":planReady&&blockers.length===0&&remoteReady&&!planLoading;
 return <div className="wk-overlay"><section className="wk-modal wk-delivery-modal" role="dialog" aria-modal="true" aria-label="Accept execution"><header><strong>Accept execution</strong><button type="button" onClick={onClose} disabled={busy}>Close</button></header><div className="wk-modal-body"><small>Attempt {run.attempt} · Reviewed repository evidence</small><h3>Delivery policy</h3>{policies.map(p=><label key={p.value} className="wk-delivery-choice"><input type="radio" name="delivery-policy" checked={policy===p.value} onChange={()=>{setPolicy(p.value);setRemote(false);setDependencyConfirmed(false)}} disabled={busy}/><span>{p.label}<small style={{display:"block"}}>{p.description}</small></span></label>)}<h3>Changed repositories ({repositories.length})</h3>{repositories.map(r=>{const item=plan?.repositories.find(p=>p.path===r.path);return <details key={r.path}><summary>{r.name} · {r.files.length} files</summary><small>Snapshot: {r.snapshotCommit||"Unavailable"}</small><small>Base: {r.baseCommit||"Unavailable"}</small><small>Target branch: {planLoading?"Loading…":item?.targetBranch||"Unavailable"}</small><small>Delivery branch: {planLoading?"Loading…":item?.deliveryBranch||"Unavailable"}</small>{item?.dependencies.map((g,i)=><small key={i}>{g.label}: {g.status}</small>)}<ul>{r.files.map(f=><li key={f.path}>{f.status} {f.path}</li>)}</ul></details>})}{!repositories.length&&<small>No changed repository evidence.</small>}{planLoading&&<p role="status">Loading delivery plan…</p>}{planError&&<div role="alert"><p className="wk-error">{planError}</p><button type="button" onClick={()=>setReloads(n=>n+1)}>Retry loading</button></div>}{blockers.length>0&&<div role="alert" className="wk-unavailable"><strong>This delivery cannot start</strong><ul>{blockers.map((b,i)=><li key={i}>{b}</li>)}</ul></div>}{plan&&policy!=="KEEP_ISOLATED"&&<DependencyGraph repositories={plan.repositories} stages={plan.stages}/>}{policy==="PULL_REQUESTS"&&<>{hasGates&&<label><input type="checkbox" disabled={!planReady||busy} checked={dependencyConfirmed} onChange={e=>setDependencyConfirmed(e.target.checked)}/> Confirm dependency plan</label>}<label><input type="checkbox" checked={remote} onChange={e=>setRemote(e.target.checked)} disabled={busy}/> Authorize push and draft PR creation; merge requires separate approval.</label></>}{note&&<p>Acceptance note: {note}</p>}{!onDeliveryAccept&&<p className="wk-unavailable">Only manual acceptance is available here. Other policies need the desktop delivery runtime. No remote operations will run.</p>}{acceptError&&<p className="wk-error" role="alert">{acceptError}</p>}</div><footer><button type="button" onClick={onClose} disabled={busy}>Cancel</button><button type="button" className="wk-primary" disabled={busy||!enabled} onClick={async()=>{setBusy(true);setAcceptError("");try{const result=onDeliveryAccept?await onDeliveryAccept({policy,note,planRevision:plan?.revision??"",remoteAuthorized:policy==="PULL_REQUESTS"&&remote,dependencyConfirmed:policy==="PULL_REQUESTS"&&dependencyConfirmed}):await onAccept();if(result!==false)onClose();else setAcceptError("Acceptance failed. Review the execution notice and retry.")}catch(e){setAcceptError(e instanceof Error?e.message:"Acceptance failed.")}finally{setBusy(false)}}}>{busy?"Accepting…":policy==="KEEP_ISOLATED"?"Accept manually":"Accept and deliver"}</button></footer></section></div>;
}
