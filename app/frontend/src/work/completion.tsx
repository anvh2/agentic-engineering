// The Director's confirmation for completing an issue by hand.
import {useState} from "react";
import {X} from "lucide-react";
import {cancelCompletion,completeManually} from "../services/issue-runtime";
import type {Issue} from "../services/work-board";

const situations:Record<string,[string,string]>={
 "":["This issue has never been executed.","No execution, review or usage record is created."],
 FAILED:["The execution failed.","The execution stays Failed, with its reviews, evidence and usage."],
 STOPPED:["The execution was stopped.","The execution stays Stopped, with its reviews, evidence and usage."],
 INTERRUPTED:["The execution was interrupted.","The execution stays Interrupted, with its reviews, evidence and usage."],
};

export function ManualCompletionDialog({issue,phase}:{issue:Issue;phase:string}){
 const [happened,kept]=situations[phase]??situations[""];
 const [reason,setReason]=useState("");
 const [error,setError]=useState("");
 const [saving,setSaving]=useState(false);
 const key=issue.issueKey||issue.id;
 const confirm=async()=>{
  if(saving||!reason.trim())return;
  setSaving(true);setError("");
  const refused=await completeManually(issue.id,reason.trim());
  if(refused){setError(refused);setSaving(false)}
 };
 return <div className="wk-overlay" onKeyDown={event=>{if(event.key==="Escape"&&!saving)cancelCompletion()}}>
  <section className="wk-modal wk-completion-modal" role="dialog" aria-modal="true" aria-label="Complete issue manually" data-completion-dialog={issue.id}>
   <header><strong>Complete {key} manually?</strong><button type="button" aria-label="Close" disabled={saving} onClick={cancelCompletion}><X size={17}/></button></header>
   <div className="wk-modal-body">
    <p>{happened} Moving the issue to Done records your decision only.</p>
    <ul>
     <li>{kept}</li>
     <li>The result is not marked as reviewed or accepted.</li>
     <li>No commit, pull request or merge is started.</li>
    </ul>
    <label>Completion reason (required)<textarea autoFocus aria-label="Completion reason" rows={3} maxLength={2000} value={reason} onChange={event=>setReason(event.target.value)}/></label>
    {error&&<p className="wk-error" role="alert">{error}</p>}
   </div>
   <footer><button type="button" disabled={saving} onClick={cancelCompletion}>Cancel</button><button type="button" className="wk-primary" disabled={saving||!reason.trim()} onClick={()=>void confirm()}>Move to Done</button></footer>
  </section>
 </div>;
}
