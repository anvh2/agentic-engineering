import {useState} from "react";
import type {Execution} from "../services/issue-runtime";

const policies = [
 {value:"KEEP_ISOLATED",label:"Keep isolated",description:"Accept without publishing."},
 {value:"EXPORT_PATCHES",label:"Export patches",description:"Export reviewed changes."},
 {value:"LOCAL_COMMITS",label:"Local commits",description:"Commit on dedicated delivery branches."},
 {value:"PULL_REQUESTS",label:"Pull requests",description:"Push and create draft pull requests."},
] as const;

export function DeliveryEvidence({run}:{run?:Execution}){
 const repositories=(run?.repositories??[]).filter(r=>(r.files??[]).length>0);
 return <section className="wk-evidence"><h3>Delivery</h3><p className="wk-unavailable">Delivery management is not connected yet. Existing execution acceptance is unchanged.</p>
 {repositories.length?repositories.map(r=><details className="wk-evidence-group" key={r.path}><summary>{r.name} · {r.files.length} changed files</summary><small>Reviewed snapshot: {r.snapshotCommit||"Unavailable"}</small><small>Base: {r.baseCommit||"Unavailable"}</small><ul className="wk-files">{r.files.map(f=><li key={f.path}>{f.status} {f.path}</li>)}</ul><small>Delivery, PR, CI and dependency status unavailable.</small></details>):<small>No changed repository evidence.</small>}</section>;
}

export function DeliveryAccept({run,note,onClose,onAccept}:{run:Execution;note:string;onClose:()=>void;onAccept:()=>Promise<unknown>}){
 const [policy,setPolicy]=useState<string>("KEEP_ISOLATED");
 const [remote,setRemote]=useState(false);
 const [busy,setBusy]=useState(false);
 const repositories=(run.repositories??[]).filter(r=>(r.files??[]).length>0);
 return <div className="wk-overlay"><section className="wk-modal" role="dialog" aria-modal="true" aria-label="Accept execution"><header><strong>Accept execution</strong><button type="button" onClick={onClose} disabled={busy}>Close</button></header><div className="wk-modal-body"><small>Attempt {run.attempt} · Reviewed repository evidence</small><h3>Delivery policy</h3>{policies.map(p=><label key={p.value} style={{display:"flex",gap:8,alignItems:"flex-start"}}><input type="radio" name="delivery-policy" checked={policy===p.value} onChange={()=>{setPolicy(p.value);setRemote(false)}} disabled={busy}/><span>{p.label}<small style={{display:"block"}}>{p.description}</small></span></label>)}<h3>Changed repositories ({repositories.length})</h3>{repositories.map(r=><details key={r.path}><summary>{r.name} · {r.files.length} files</summary><small>Snapshot: {r.snapshotCommit||"Unavailable"}</small><small>Base: {r.baseCommit||"Unavailable"}</small><ul>{r.files.map(f=><li key={f.path}>{f.status} {f.path}</li>)}</ul></details>)}{!repositories.length&&<small>No changed repository evidence.</small>}{policy==="PULL_REQUESTS"&&<label><input type="checkbox" checked={remote} onChange={e=>setRemote(e.target.checked)}/> Authorize push and draft PR creation; merge requires separate approval.</label>}{note&&<p>Acceptance note: {note}</p>}<p className="wk-unavailable">Only existing manual acceptance is available. Other policies require the delivery backend. No remote operations will run.</p></div><footer><button type="button" onClick={onClose} disabled={busy}>Cancel</button><button type="button" className="wk-primary" disabled={busy||policy!=="KEEP_ISOLATED"} onClick={async()=>{setBusy(true);try{await onAccept();onClose()}finally{setBusy(false)}}}>Accept manually</button></footer></section></div>;
}
