// The Director's confirmation for moving an issue to Done by override.
import {useState} from "react";
import {AlertTriangle,X} from "lucide-react";
import {cancelCompletion,completeManually,type Execution} from "../services/issue-runtime";
import type {DeliveryGroup} from "../services/delivery";
import {doneWarnings,overrideStop} from "../services/done-override";
import type {Issue} from "../services/work-board";

export function ManualCompletionDialog({issue,run,group}:{issue:Issue;run?:Execution;group?:DeliveryGroup}){
 const state={phase:run?.phase??"",active:Boolean(run?.active),approvedReview:run?.approvedReview,delivery:group};
 const stop=overrideStop(state);
 const warnings=doneWarnings(state);
 const [reason,setReason]=useState("");
 const [error,setError]=useState("");
 const [progress,setProgress]=useState("");
 const saving=Boolean(progress);
 const key=issue.issueKey||issue.id;
 const confirm=async()=>{
  if(saving||stop==="WAIT")return;
  setProgress("Moving to Done…");setError("");
  const refused=await completeManually(issue.id,reason.trim(),setProgress);
  if(refused){setError(refused);setProgress("")}
 };
 return <div className="wk-overlay" onKeyDown={event=>{if(event.key==="Escape"&&!saving)cancelCompletion()}}>
  <section className="wk-modal wk-completion-modal" role="dialog" aria-modal="true" aria-label="Move issue to Done" data-completion-dialog={issue.id}>
   <header><strong>Move {key} to Done?</strong><button type="button" aria-label="Close" disabled={saving} onClick={cancelCompletion}><X size={17}/></button></header>
   <div className="wk-modal-body">
    <p>{state.phase?"Moving the issue to Done records your decision only.":"This issue has never been executed. Moving it to Done records your decision only."}</p>
    {stop==="STOP"&&<p className="wk-completion-stop" role="note"><strong>The execution is running.</strong> It is stopped safely first; its partial work, reviews and usage are kept.</p>}
    {stop==="WAIT"&&<p className="wk-completion-stop" role="note"><strong>Your acceptance is being verified.</strong> Wait until it finishes, then move the issue to Done.</p>}
    {warnings.length>0&&<ul className="wk-completion-warnings" aria-label="Not finished">{warnings.map(w=><li key={w}><AlertTriangle size={13} aria-hidden="true"/>{w}</li>)}</ul>}
    <ul>
     <li>Execution, review and delivery results stay as recorded.</li>
     <li>Nothing is marked as accepted, completed or merged.</li>
     <li>No commit, pull request or merge is started.</li>
    </ul>
    <label>Reason (optional)<textarea autoFocus aria-label="Reason" rows={3} maxLength={2000} value={reason} onChange={event=>setReason(event.target.value)}/></label>
    {error&&<p className="wk-error" role="alert">{error}</p>}
   </div>
   <footer>{progress&&<small role="status">{progress}</small>}<button type="button" disabled={saving} onClick={cancelCompletion}>Cancel</button><button type="button" className="wk-primary" disabled={saving||stop==="WAIT"} onClick={()=>void confirm()}>{stop==="STOP"?"Stop and move to Done":"Move to Done"}</button></footer>
  </section>
 </div>;
}
