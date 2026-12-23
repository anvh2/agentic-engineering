import {useState} from "react";
import {ArrowUpRight,FolderGit2,GitCompare,Search,TerminalSquare,Workflow} from "lucide-react";
import type {Execution} from "../services/issue-runtime";
import type {RepositoryView} from "../services/views";
import {enumLabel} from "../services/work-board";
import {ReviewChanges} from "../work/ReviewChanges";
import {navigateProductivity} from "./navigation";

export type Capture={run:Execution;repo:RepositoryView};
export const captureKey=({run}:Capture)=>run.issueId+":"+run.attempt;
export const hasChanges=({repo}:Capture)=>repo.files.length>0;
export const checkoutLabel=(run:Execution)=>run.issueKey+" · "+(run.assignee.name||"Unassigned")+" · attempt "+run.attempt;
type Filter="All"|"Active"|"Changes"|"Worktrees";

export const openIssue=(run:Execution)=>navigateProductivity({kind:"issue",id:run.issueId,project:run.projectId});
export const openTrace=(run:Execution)=>navigateProductivity({kind:"trace",id:run.issueId,project:run.projectId});

// Executions that touched the selected repository. Selecting one opens its
// captured context and changes inside Workspace; Issue Detail opens only
// through the explicit Open issue action.
export function ActivityView({rows,selected,canBrowse,onSelect,onBrowse,onTerminal}:{
 rows:Capture[];selected:string;canBrowse:boolean;onSelect:(c:Capture)=>void;onBrowse:(c:Capture)=>void;onTerminal:(c:Capture)=>void;
}){
 const [search,setSearch]=useState(""),[filter,setFilter]=useState<Filter>("All");
 const matches=(c:Capture,name:Filter)=>name==="All"||(name==="Active"&&c.run.active)||(name==="Changes"&&hasChanges(c))||(name==="Worktrees"&&Boolean(c.repo.assigneeDir));
 const query=search.trim().toLowerCase();
 const visible=rows.filter(c=>matches(c,filter)&&[c.run.issueKey,c.run.title,c.run.assignee.name,c.run.phase,enumLabel(c.run.phase),c.repo.assigneeDir].join(" ").toLowerCase().includes(query));
 return <section className="ws-activity" aria-label="Repository activity">
  <div className="ws-pane-head"><strong>Activity</strong><small className="ws-count">{rows.length}</small></div>
  <div className="ws-activity-tools">
   <div className="ws-filters" role="group" aria-label="Filter activity">{(["All","Active","Changes","Worktrees"] as const).map(name=><button className="ws-quiet" key={name} aria-pressed={filter===name} onClick={()=>setFilter(name)}>{name}<small>{rows.filter(r=>matches(r,name)).length}</small></button>)}</div>
   <label className="ws-search"><Search size={13}/><input aria-label="Search activity" placeholder="Search issues or agents" value={search} onChange={e=>setSearch(e.currentTarget.value)}/></label>
  </div>
  {!visible.length?<div className="ws-empty compact"><strong>{rows.length?"No matching activity":"No captured activity"}</strong><small>{rows.length?"Try another filter or search.":"Agent attempts in this repository appear here with their checkout and captured changes."}</small></div>:
   <ul className="ws-activity-list">{visible.map(c=>{const {run,repo}=c;const key=captureKey(c);return <li key={key} className={"ws-activity-row"+(key===selected?" active":"")}>
    <button className="ws-activity-main" onClick={()=>onSelect(c)} title={run.title} aria-label={"Inspect "+run.issueKey+": "+run.title}>
     <span className="ws-activity-title"><i className="ws-state-dot" data-active={run.active} aria-hidden="true"/><small className="ws-mono">{run.issueKey}</small><span>{run.title}</span></span>
     <small className="ws-activity-meta">{run.assignee.name||"Unassigned"} · {enumLabel(run.phase)} · attempt {run.attempt}{hasChanges(c)?" · "+repo.files.length+" file"+(repo.files.length===1?"":"s"):""}{repo.snapshotCommit?" · "+repo.snapshotCommit.slice(0,10):""}</small>
    </button>
    <span className="ws-row-actions">
     {repo.assigneeDir&&canBrowse&&<button className="ws-icon-button" title="Browse this agent checkout" aria-label={"Browse checkout of "+run.issueKey} onClick={()=>onBrowse(c)}><FolderGit2 size={14}/></button>}
     {repo.assigneeDir&&<button className="ws-icon-button" title="Open terminal in this checkout" aria-label={"Open terminal for "+run.issueKey} onClick={()=>onTerminal(c)}><TerminalSquare size={14}/></button>}
     <button className="ws-icon-button" title="Open execution trace" aria-label={"Open trace for "+run.issueKey} onClick={()=>openTrace(run)}><Workflow size={14}/></button>
    </span>
   </li>})}</ul>}
  <footer className="ws-pane-foot"><small>{visible.length} of {rows.length} attempts · latest per issue · captured evidence</small></footer>
 </section>;
}

export function CaptureView({capture,canBrowse,onClose,onOpenFile,onBrowse,onTerminal}:{
 capture:Capture;canBrowse:boolean;onClose:()=>void;onOpenFile:(path:string)=>void;onBrowse:()=>void;onTerminal:()=>void;
}){
 const {run,repo}=capture;
 return <div className="ws-capture">
  <div className="ws-capture-head">
   <div className="ws-capture-title"><strong title={run.title}><span className="ws-mono">{run.issueKey}</span> {run.title}</strong>
    <small>{enumLabel(run.phase)} · attempt {run.attempt} · {run.assignee.name||"Unassigned"}{run.reviewer?.name?" → review by "+run.reviewer.name:""}{repo.assigneeDir?" · "+repo.assigneeDir:""}</small></div>
   {repo.assigneeDir&&canBrowse&&<button className="ws-quiet" onClick={onBrowse}><FolderGit2 size={14}/>Browse checkout</button>}
   {repo.assigneeDir&&<button className="ws-quiet" onClick={onTerminal}><TerminalSquare size={14}/>Terminal</button>}
   <button className="ws-quiet" onClick={()=>openTrace(run)}><Workflow size={14}/>Trace</button>
   <button className="ws-quiet" onClick={()=>openIssue(run)}>Open issue <ArrowUpRight size={13}/></button>
  </div>
  {repo.files.length?<ReviewChanges key={captureKey(capture)} run={{...run,repositories:[repo]}} onClose={onClose} onOpenFile={(_r,path)=>onOpenFile(path)}/>
   :<div className="ws-empty"><GitCompare size={20}/><strong>No captured changes</strong><small>This attempt has no recorded change for {repo.name}.</small></div>}
 </div>;
}
