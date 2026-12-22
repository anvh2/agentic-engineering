import {useEffect,useState,type ReactNode} from "react";
import {ArrowUpRight,Clipboard,FolderGit2,GitCompare,CheckCircle2} from "lucide-react";
import type {ViewContext} from "../view-context";
import type {Issue} from "../services/work-board";
import {issues,enumLabel} from "../services/work-board";
import {execution} from "../services/issue-runtime";
import {ReviewChanges} from "../work/ReviewChanges";
import {navigateProductivity} from "./navigation";
import {buildHandoff,type HandoffNotes} from "./handoff";
import "./productivity.css";

function Panel({title,children,action}:{title:string;children:ReactNode;action?:ReactNode}){
 return <section className="daily-panel"><header><h2>{title}</h2>{action}</header>{children}</section>;
}
function ProjectSelect({ctx,value,onChange}:{ctx:ViewContext;value:string;onChange:(id:string)=>void}){
 return <label>Project<select aria-label="Select project" value={value} onChange={e=>onChange(e.currentTarget.value)}><option value="">Select project</option>{ctx.state.projects.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select></label>;
}
function IssueSelect({rows,value,onChange,optional=false}:{rows:readonly Issue[];value:string;onChange:(id:string)=>void;optional?:boolean}){
 return <label>Issue<select aria-label="Select issue" value={value} onChange={e=>onChange(e.currentTarget.value)}><option value="">{optional?"Project-level handoff":"Select issue"}</option>{rows.map(i=><option key={i.id} value={i.id}>{i.issueKey} · {i.title}</option>)}</select></label>;
}
const defaultProject=(ctx:ViewContext)=>ctx.getProject(ctx.nav.projectFilter)?.id??ctx.state.projects[0]?.id??"";
const copy=async(text:string,setFeedback:(s:string)=>void)=>{try{await navigator.clipboard.writeText(text);setFeedback("Copied.")}catch{setFeedback("Clipboard unavailable. Select and copy the text manually.")}};
function OpenIssue({issue,label="Open issue"}:{issue:Issue;label?:string}){
 return <button type="button" onClick={()=>navigateProductivity({kind:"issue",id:issue.id,project:issue.project})}>{label}<ArrowUpRight size={13}/></button>;
}
export function Workspace({ctx}:{ctx:ViewContext}){
 const [project,setProject]=useState(defaultProject(ctx)),[id,setId]=useState(""),[review,setReview]=useState(false),[feedback,setFeedback]=useState("");
 const p=ctx.getProject(project),repos=ctx.state.repos.filter(r=>p?.repos.includes(r.id));
 const rows=issues().filter(i=>i.project===project),issue=rows.find(i=>i.id===id);
 const candidate=issue?execution(issue.id):undefined,run=candidate?.projectId===project?candidate:undefined;
 // When an attempt changes, the editor explicitly returns to the current
 // attempt instead of mixing the selected diff with a newer execution.
 const attempt=run?.attempt;
 useEffect(()=>{setReview(false)},[id,project,attempt]);
 return <><Panel title="Workspace scope"><div className="daily-productivity-grid daily-productivity-form"><ProjectSelect ctx={ctx} value={project} onChange={p=>{setProject(p);setId("");setReview(false);setFeedback("")}}/><IssueSelect rows={rows} value={id} onChange={v=>{setId(v);setReview(false);setFeedback("")}}/></div></Panel>
 {review&&run?<div className="daily-snapshot"><ReviewChanges key={run.issueId+":"+run.attempt} run={run} onClose={()=>setReview(false)}/></div>:<div className="daily-productivity-grid">
 <Panel title="Linked repositories" action={<button disabled={!p} onClick={()=>p&&navigateProductivity({kind:"project",id:p.id,tab:"Repositories"})}>Manage</button>}>
  {repos.length?repos.map(r=><div className="daily-row" key={r.id}><FolderGit2 size={18}/><div className="daily-grow"><b>{r.name}</b><small>{r.path}</small></div><button onClick={()=>void copy(r.path,setFeedback)}>Copy path</button></div>):<small>No repositories linked to this project.</small>}
  {feedback&&<small role="status">{feedback}</small>}
 </Panel>
 <Panel title="Issue & execution" action={issue?<OpenIssue issue={issue}/>:undefined}>
  {issue?<><b>{issue.issueKey} · {issue.title}</b><small>{enumLabel(issue.status)}{run?" · Attempt "+run.attempt+" · "+enumLabel(run.phase):" · No execution captured"}</small>{issue.description&&<p className="daily-description">{issue.description}</p>}<div className="daily-actions">{run&&<><button onClick={()=>navigateProductivity({kind:"issue-chat",id:issue.id,project})}>Conversation</button><button onClick={()=>navigateProductivity({kind:"trace",id:issue.id,project})}>Execution trace</button></>}{run&&<button onClick={()=>setReview(true)}><GitCompare size={15}/> View changes</button>}</div></>:<small>Choose an issue above to review its execution, captured diff, conversation and trace.</small>}
 </Panel>
 <Panel title="Captured changes">
 {run?.repositories.length?run.repositories.map(r=><div className="daily-row" key={r.path}><GitCompare size={16}/><div className="daily-grow"><b>{r.name} · {r.files.length} changed files</b><small>Base: {r.baseCommit||"Unavailable"} · Snapshot: {r.snapshotCommit||"Unavailable"}</small>{r.patchTruncated&&<small className="daily-warn">Patch preview truncated</small>}{r.files.length>0&&!r.patch&&<small className="daily-warn">Patch unavailable; no diff inferred.</small>}</div></div>):<small>No repository snapshot captured.</small>}
 {run&&<button onClick={()=>setReview(true)}><GitCompare size={15}/> Open read-only diff & evidence</button>}
 </Panel>
 <Panel title="Workspace tools"><div className="daily-row"><div className="daily-grow"><b>Repository file explorer & editor</b><small>Requires a scoped native workspace file API. Live files are not inferred from execution snapshots.</small></div><button disabled>Browse files</button></div><div className="daily-row"><div className="daily-grow"><b>Terminal</b><small>Existing native terminal workflow is accessed from Chat. No command starts here.</small></div><button data-page="Chat">Open Chat</button></div></Panel>
 </div>}</>;
}
const emptyNotes: HandoffNotes={outcome:"",blockers:"",next:""};
// Retain drafts while navigating this app session, never silently persist or
// inject handoff notes. A stable project/issue key prevents scope crossover.
const handoffDrafts=new Map<string,HandoffNotes>();
export function ContextHandoff({ctx}:{ctx:ViewContext}){
 const [project,setProject]=useState(defaultProject(ctx)),[id,setId]=useState(""),[includeProfile,setIncludeProfile]=useState(false),[feedback,setFeedback]=useState("");
 const key=JSON.stringify([project,id]);
 const [notes,setNotes]=useState<HandoffNotes>(()=>handoffDrafts.get(key)??emptyNotes);
 const p=ctx.getProject(project),repos=ctx.state.repos.filter(r=>p?.repos.includes(r.id));
 const rows=issues().filter(i=>i.project===project),issue=rows.find(i=>i.id===id),run=issue?execution(issue.id):undefined;
 const select=(p:string,i:string)=>{setProject(p);setId(i);setNotes(handoffDrafts.get(JSON.stringify([p,i]))??emptyNotes);setIncludeProfile(false);setFeedback("")};
 const edit=(field:keyof HandoffNotes,value:string)=>{const next={...notes,[field]:value};handoffDrafts.set(key,next);setNotes(next);setFeedback("")};
 const preview=p?buildHandoff(p,repos,issue,run,notes,includeProfile):"Select a project.";
 return <div className="daily-productivity-grid"><Panel title="Project memory"><div className="daily-productivity-form"><ProjectSelect ctx={ctx} value={project} onChange={p=>select(p,"")}/><IssueSelect rows={rows} value={id} onChange={i=>select(project,i)} optional/>
 {p&&<><div className="daily-row"><div className="daily-grow"><b>Project profile</b><small>{p.profile?.architecture||"Architecture not recorded"}</small></div><button onClick={()=>navigateProductivity({kind:"project",id:p.id,tab:"Profile"})}>Open profile</button></div>
 <div className="daily-row"><div className="daily-grow"><b>Repositories</b><small>{repos.map(r=>r.name).join(", ")||"None linked"}</small></div></div>
 {Object.keys(p.knowledge??{}).length>0&&<div><h3>Recorded project knowledge</h3>{Object.keys(p.knowledge).map(name=><details key={name}><summary>{name}</summary><p className="daily-description">{p.knowledge[name]}</p></details>)}</div>}
 <label className="daily-inline-check"><input type="checkbox" checked={includeProfile} onChange={e=>setIncludeProfile(e.currentTarget.checked)}/> Include application and architecture profile in handoff</label></>}
 </div><div className="daily-actions"><button data-page="Engineering DNA">Knowledge library <ArrowUpRight size={13}/></button>{issue&&<OpenIssue issue={issue}/>}</div></Panel>
 <Panel title="Prepare context handoff"><div className="daily-productivity-form"><label>Progress / decisions<textarea value={notes.outcome} onChange={e=>edit("outcome",e.currentTarget.value)} rows={3} placeholder="What is complete? What decisions were made?"/></label><label>Blockers / risks<textarea value={notes.blockers} onChange={e=>edit("blockers",e.currentTarget.value)} rows={3} placeholder="What still needs verification?"/></label><label>Next steps<textarea value={notes.next} onChange={e=>edit("next",e.currentTarget.value)} rows={3} placeholder="What should the next session do?"/></label></div>
 <h3>Handoff preview</h3><pre className="daily-handoff-preview" aria-label="Handoff preview">{preview}</pre><div className="daily-actions"><button className="primary" disabled={!p} onClick={()=>void copy(preview,setFeedback)}><Clipboard size={14}/> Copy handoff</button><button onClick={()=>{handoffDrafts.delete(key);setNotes(emptyNotes);setFeedback("Draft cleared.")}}>Clear draft</button></div>{feedback&&<small role="status">{feedback}</small>}
 <p className="daily-note"><CheckCircle2 size={13}/> Preview before sharing. Draft notes remain in this app session only. Durable project memory, automatic context injection and session transfer require backend integration. No agent is started.</p></Panel></div>;
}
