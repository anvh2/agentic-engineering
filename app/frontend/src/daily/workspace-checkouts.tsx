import {ChevronDown,ChevronRight,GitBranch,GitCompare,GitFork} from "lucide-react";
import {changed,ui} from "../services/workspace-store";
import type {Repository} from "../types";
import type {WorkspaceGitStatus} from "../services/workspace-browser";
import {enumLabel} from "../services/work-board";
import {captureKey,type Capture} from "./workspace-activity";

/** The selected checkout, not an issue-detail navigation list. All paths and
 * worktrees come from linked repositories and recorded execution targets. */
export function CheckoutList({repository,worktrees,selected,rootGit,rootBusy,canBrowse,onSelect,onReview}:{
 repository:Repository;worktrees:Capture[];selected:string;rootGit?:WorkspaceGitStatus;rootBusy:boolean;canBrowse:boolean;
 onSelect:(key:string)=>void;onReview:(capture?:Capture)=>void;
}){
 const expanded=ui.worktreesExpanded,rootExpanded=ui.currentCheckoutExpanded;
 const rootBranch=rootGit?(rootGit.detached?"detached at "+rootGit.head.slice(0,8):rootGit.branch):"";
 return <section className="ws-checkouts" aria-label="Checkouts">
  <button className="ws-checkout-group-label ws-checkout-disclosure" aria-expanded={rootExpanded} onClick={()=>{ui.currentCheckoutExpanded=!rootExpanded;changed()}}>{rootExpanded?<ChevronDown size={13}/>:<ChevronRight size={13}/>}<span>Current checkout</span>{!rootExpanded&&!selected&&<small>Selected</small>}</button>
  {rootExpanded&&<div className={"ws-checkout-row"+(!selected?" active":"")}>
   <button className="ws-checkout-select" aria-label="Select current checkout" aria-current={!selected?"true":undefined} title={repository.path} onClick={()=>onSelect("")}>
    <GitBranch size={15}/><span className="ws-checkout-info"><strong>{repository.name}</strong><small>{rootBranch||"Linked repository"}{rootBusy?" · agent active":""}</small></span>
   </button>
   <button className="ws-icon-button" title="Review current checkout changes" aria-label="Review current checkout changes" onClick={()=>onReview()}><GitCompare size={14}/></button>
  </div>}
  <button className="ws-checkout-group-label ws-checkout-disclosure" aria-expanded={expanded} onClick={()=>{ui.worktreesExpanded=!expanded;changed()}}>
   {expanded?<ChevronDown size={13}/>:<ChevronRight size={13}/>}<span>Issue worktrees</span><small>{worktrees.length}</small>
  </button>
  {expanded&&<div className="ws-checkout-list">
   {worktrees.map(c=>{
    const key=captureKey(c),current=key===selected,{run,repo}=c;
    return <div className={"ws-checkout-row"+(current?" active":"")} key={key}>
     <button className="ws-checkout-select" aria-label={"Select worktree "+run.issueKey} aria-current={current?"true":undefined} title={run.issueKey+" · "+run.title+"\n"+repo.assigneeDir} onClick={()=>onSelect(key)}>
      <GitFork size={15}/><span className="ws-checkout-info"><strong><span className="ws-mono">{run.issueKey}</span> {run.title}</strong><small>{run.active?"Running":enumLabel(run.phase)} · {run.assignee.name||"Unassigned"}</small></span>
      {run.active&&<i className="ws-state-dot" data-active="true" aria-label="Agent running"/>}
     </button>
     <button className="ws-icon-button" title={"Review changes for "+run.issueKey} aria-label={"Review worktree "+run.issueKey} onClick={()=>onReview(c)}><GitCompare size={14}/></button>
    </div>;
   })}
   {!worktrees.length&&<small className="ws-checkout-empty">{canBrowse?"No recorded issue worktrees":"Worktree browsing requires the updated desktop build"}</small>}
  </div>}
 </section>;
}
