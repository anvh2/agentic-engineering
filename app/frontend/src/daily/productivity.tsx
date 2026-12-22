import {useEffect,useRef,useState,type ReactNode} from "react";
import {ArrowUpRight,Clipboard,FolderGit2,GitCompare,FileText,CheckCircle2} from "lucide-react";
import type {ViewContext} from "../view-context";
import type {Issue} from "../services/work-board";
import {issues,enumLabel,priorities,projectPrefix,saveIssue} from "../services/work-board";
import {execution,nativeRuntime} from "../services/issue-runtime";
import {confirmAction} from "../services/dialogs";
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
const err=(e:unknown)=>e instanceof Error?e.message:String(e);
const copy=async(text:string,setFeedback:(s:string)=>void)=>{try{await navigator.clipboard.writeText(text);setFeedback("Copied.")}catch{setFeedback("Clipboard unavailable. Select and copy the text manually.")}};
function OpenIssue({issue,label="Open issue"}:{issue:Issue;label?:string}){
 return <button type="button" onClick={()=>navigateProductivity({kind:"issue",id:issue.id,project:issue.project})}>{label}<ArrowUpRight size={13}/></button>;
}
export function QuickTask({ctx}:{ctx:ViewContext}){
 const [project,setProject]=useState(defaultProject(ctx)),[repo,setRepo]=useState("");
 const [title,setTitle]=useState(""),[description,setDescription]=useState("");
 const [priority,setPriority]=useState<typeof priorities[number]>("NO_PRIORITY"),[status,setStatus]=useState<"BACKLOG"|"TODO">("TODO");
 const [busy,setBusy]=useState(false),[feedback,setFeedback]=useState(""),[saved,setSaved]=useState<Issue|null>(null);
 const saving=useRef(false);
 const p=ctx.getProject(project),repos=ctx.state.repos.filter(r=>p?.repos.includes(r.id));
 const submit=async()=>{
  if(saving.current||!nativeRuntime()||!p||!title.trim())return;
  saving.current=true;setBusy(true);setFeedback("");setSaved(null);
  try{
   if(!await confirmAction("Create this task in "+(status==="TODO"?"Working / Todo":"Backlog")+"? No agent will start.","Create task"))return;
   const current=ctx.getProject(project);
   if(!current||(repo&&!current.repos.includes(repo)))throw Error("Project or repository scope changed. Review the task before saving.");
   const record=await saveIssue({
    id:crypto.randomUUID(),revision:0,issueKey:projectPrefix(current.id,current.name,current.issuePrefix),project:current.id,
    title:title.trim(),description:description.trim(),createdAt:new Date().toISOString(),comments:[],
    assignee:"Unassigned",reviewer:"Unassigned",repository:"",repositories:repo?[repo]:[],
    priority,status,workspacePolicy:"ISOLATED",commitPolicy:"NO_COMMITS",
   });
   setSaved(record);setTitle("");setDescription("");setFeedback("Created "+record.issueKey);
  }catch(e){setFeedback(err(e))}finally{saving.current=false;setBusy(false)}
 };
 return <div className="daily-productivity-grid"><Panel title="Create task">
 <form className="daily-productivity-form" onSubmit={e=>{e.preventDefault();void submit()}}>
  <ProjectSelect ctx={ctx} value={project} onChange={id=>{setProject(id);setRepo("");setSaved(null);setFeedback("")}}/>
  <label>Task title<input aria-label="Task title" required maxLength={200} value={title} onChange={e=>setTitle(e.currentTarget.value)} placeholder="What needs to be done?"/></label>
  <label>Description<textarea rows={5} value={description} onChange={e=>setDescription(e.currentTarget.value)} placeholder="Objective, constraints, acceptance criteria…"/></label>
  <label>Repository<select value={repo} onChange={e=>setRepo(e.currentTarget.value)}><option value="">All linked repositories</option>{repos.map(r=><option key={r.id} value={r.id}>{r.name}</option>)}</select></label>
  <div className="daily-productivity-grid"><label>Priority<select value={priority} onChange={e=>setPriority(e.currentTarget.value as typeof priority)}>{priorities.map(p=><option key={p} value={p}>{enumLabel(p)}</option>)}</select></label><label>Create in<select value={status} onChange={e=>setStatus(e.currentTarget.value==="BACKLOG"?"BACKLOG":"TODO")}><option value="TODO">Working / Todo</option><option value="BACKLOG">Backlog</option></select></label></div>
  <div className="daily-actions"><button type="submit" className="primary" disabled={!p||!title.trim()||busy||!nativeRuntime()}>{busy?"Creating…":"Create task"}</button><button type="button" disabled={!p||busy} onClick={async()=>{if((title.trim()||description.trim())&&!await confirmAction("Open the full composer and discard the unsaved quick task?","Open composer"))return;navigateProductivity({kind:"new-issue",project,status})}}>Full issue composer</button></div>
  {feedback&&<small role="status">{feedback}</small>}{saved&&<OpenIssue issue={saved}/>}
 </form>
 <p className="daily-note">Tasks are unassigned, use isolated workspaces and do not start execution. The full composer supports advanced properties; this form is not transferred to it.</p>
 </Panel><Panel title="Recent project work">{issues().filter(i=>i.project===project).slice(-8).reverse().map(i=><div key={i.id} className="daily-row"><FileText size={16}/><div className="daily-grow"><b>{i.issueKey} · {i.title}</b><small>{enumLabel(i.status)}</small></div><OpenIssue issue={i}/></div>)}{!issues().some(i=>i.project===project)&&<small>No issues recorded for this project.</small>}<div className="daily-actions"><button data-page="Playbooks">Use a playbook <ArrowUpRight size={13}/></button></div></Panel></div>;
}
export function DeveloperWorkspace({ctx}:{ctx:ViewContext}){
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
  {issue?<><b>{issue.issueKey} · {issue.title}</b><small>{enumLabel(issue.status)}{run?" · Attempt "+run.attempt+" · "+enumLabel(run.phase):" · No execution captured"}</small>{issue.description&&<p className="daily-description">{issue.description}</p>}<div className="daily-actions">{run&&<><button onClick={()=>navigateProductivity({kind:"issue-chat",id:issue.id,project})}>Conversation</button><button onClick={()=>navigateProductivity({kind:"trace",id:issue.id,project})}>Execution trace</button></>}{run&&<button onClick={()=>setReview(true)}><GitCompare size={15}/> View changes</button>}</div></>:<small>Select an issue to inspect its captured execution and repository changes.</small>}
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
