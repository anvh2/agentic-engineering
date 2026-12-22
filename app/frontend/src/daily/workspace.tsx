import {useEffect,useState} from "react";
import {ArrowUpRight,ChevronRight,Clipboard,FileCode2,Folder,FolderGit2,GitCompare,GitFork,RefreshCw,Search} from "lucide-react";
import type {ViewContext} from "../view-context";
import type {Repository} from "../types";
import {allExecutions,type Execution} from "../services/issue-runtime";
import type {RepositoryView} from "../services/views";
import {enumLabel} from "../services/work-board";
import {listWorkspaceFiles,readWorkspaceFile,workspaceBrowserAvailable,type WorkspaceDirectory,type WorkspaceFile} from "../services/workspace-browser";
import {ReviewChanges} from "../work/ReviewChanges";
import {navigateProductivity} from "./navigation";
import "./workspace.css";

type Capture={run:Execution;repo:RepositoryView};
const message=(error:unknown)=>error instanceof Error?error.message:String(error);
function captures(project:string,repo:Repository):Capture[]{
 return allExecutions().filter(r=>r.projectId===project).flatMap(run=>run.repositories
  .filter(r=>r.id?r.id===repo.id:r.path===repo.path).map(repo=>({run,repo})))
  .sort((a,b)=>Number(b.run.active)-Number(a.run.active)||b.run.updatedAt.localeCompare(a.run.updatedAt));
}
const captureKey=({run}:Capture)=>run.issueId+":"+run.attempt;
function Empty({title,detail}:{title:string;detail:string}){
 return <div className="ws-empty"><strong>{title}</strong><small>{detail}</small></div>;
}
function Copy({value,label="Copy path"}:{value:string;label?:string}){
 const [feedback,setFeedback]=useState("");
 return <button type="button" title={value} onClick={async()=>{try{await navigator.clipboard.writeText(value);setFeedback("Copied")}catch{setFeedback("Copy failed")}}}><Clipboard size={13}/>{feedback||label}</button>;
}
function issueLink(run:Execution){navigateProductivity({kind:"issue",id:run.issueId,project:run.projectId})}
function FileBrowser({project,repo}:{project:string;repo:Repository}){
 const [directory,setDirectory]=useState(""),[file,setFile]=useState(""),[filter,setFilter]=useState(""),[version,reload]=useState(0);
 const [listing,setListing]=useState<WorkspaceDirectory|null>(null),[preview,setPreview]=useState<WorkspaceFile|null>(null);
 const [listError,setListError]=useState(""),[fileError,setFileError]=useState("");
 const available=workspaceBrowserAvailable();
 useEffect(()=>{
  if(!available)return;
  let current=true;setListing(null);setListError("");
  listWorkspaceFiles(project,repo.id,directory).then(d=>{if(current)setListing(d)},e=>{if(current)setListError(message(e))});
  return()=>{current=false};
 },[project,repo.id,directory,version,available]);
 useEffect(()=>{
  setPreview(null);setFileError("");
  if(!file||!available)return;
  let current=true;
  readWorkspaceFile(project,repo.id,file).then(f=>{if(current)setPreview(f)},e=>{if(current)setFileError(message(e))});
  return()=>{current=false};
 },[project,repo.id,file,version,available]);
 const goto=(path:string)=>{if(path===directory)return;setDirectory(path);setFile("");setFilter("");setListing(null);setPreview(null);setListError("");setFileError("")};
 const select=(path:string)=>{if(file===path)return;setFile(path);setPreview(null);setFileError("")};
 const refresh=()=>{setListing(null);setPreview(null);setListError("");setFileError("");reload(v=>v+1)};
 const parts=directory?directory.split("/"):[];
 const current=listing?.path===directory?listing:null;
 const content=preview?.path===file?preview:null;
 const visible=current?.entries.filter(e=>e.name.toLowerCase().includes(filter.toLowerCase()))??[];
 if(!available)return <Empty title="File browser requires the updated desktop build" detail="Captured changes and recorded agent checkouts are still available in the other tabs."/>;
 return <div className="ws-browser">
  <div className="ws-file-nav">
   <div className="ws-toolbar"><nav aria-label="Directory path" className="ws-crumbs"><button onClick={()=>goto("")} title={repo.path}><FolderGit2 size={14}/>{repo.name}</button>{parts.map((part,i)=><span key={i}><ChevronRight size={13}/><button onClick={()=>goto(parts.slice(0,i+1).join("/"))}>{part}</button></span>)}</nav><button className="ws-icon-button" title="Refresh files" aria-label="Refresh files" onClick={refresh}><RefreshCw size={14}/></button></div>
   <label className="ws-filter"><Search size={14}/><input aria-label="Filter files" placeholder="Filter this folder" value={filter} onChange={e=>setFilter(e.currentTarget.value)}/></label>
   <div className="ws-file-list">
   {directory&&<button className="ws-file-row" onClick={()=>goto(parts.slice(0,-1).join("/"))}><Folder size={15}/><span>..</span></button>}
   {listError?<div className="ws-inline"><p role="alert" className="daily-error">{listError}</p><button onClick={refresh}>Retry</button></div>:!current?<small className="ws-inline" role="status">Reading folder…</small>:<>
    {visible.map(e=><button className="ws-file-row" key={e.path} title={e.path} aria-pressed={!e.directory&&file===e.path} onClick={()=>e.directory?goto(e.path):select(e.path)}>{e.directory?<Folder size={15}/>:<FileCode2 size={15}/>}<span>{e.name}</span>{e.directory&&<ChevronRight size={13}/>}</button>)}
    {!visible.length&&<small className="ws-inline">{filter?"No matching files.":"No browsable files in this folder."}</small>}
    {current.truncated&&<small className="ws-inline">Listing limited to 500 directory entries.</small>}
   </>}
   </div>
  </div>
  <section className="ws-source" aria-label="Source preview">
   <div className="ws-toolbar"><div className="ws-file-title">{file?<><FileCode2 size={15}/><span title={file}>{file}</span></>:<span>Preview</span>}</div>{content&&<><small>{content.size.toLocaleString()} B</small><Copy key={file} value={file} label="Copy relative path"/></>}<small>Read-only</small></div>
   {!file?<Empty title="Select a file to preview" detail="Browse the linked local repository without opening an issue or starting an agent."/>:fileError?<div className="ws-inline"><p className="daily-error" role="alert">{fileError}</p><button onClick={refresh}>Retry</button></div>:!content?<small className="ws-inline" role="status">Reading file…</small>:<pre className="ws-code"><code>{content.content}</code></pre>}
  </section>
 </div>;
}
function Changes({rows}:{rows:Capture[]}){
 const [selected,setSelected]=useState("");
 const row=rows.find(r=>captureKey(r)===selected);
 if(row)return <div className="ws-review"><div className="ws-toolbar"><small>{row.run.issueKey} · Attempt {row.run.attempt} · Repository snapshot; review evidence is issue-wide</small><button onClick={()=>issueLink(row.run)}>Open issue <ArrowUpRight size={13}/></button></div><ReviewChanges key={selected} run={{...row.run,repositories:[row.repo]}} onClose={()=>setSelected("")}/></div>;
 if(!rows.length)return <Empty title="No captured changes" detail="Repository snapshots appear here when an agent execution captures changes for this repository."/>;
 return <div className="ws-records"><div className="ws-toolbar"><strong>Captured snapshots</strong><small>Latest observed attempt per issue · not live Git status</small></div>{rows.map(({run,repo})=><div className="ws-record" key={captureKey({run,repo})}><GitCompare size={18}/><div className="ws-record-main"><strong>{run.issueKey} · {run.title}</strong><small>Attempt {run.attempt} · {enumLabel(run.phase)} · {repo.files.length} changed files</small><small>Base {repo.baseCommit||"Unavailable"} → {repo.snapshotCommit||"Unavailable"}</small>{repo.patchTruncated&&<small className="daily-warn">Patch preview truncated</small>}</div><button onClick={()=>setSelected(captureKey({run,repo}))}>View changes</button></div>)}</div>;
}
function Worktrees({rows}:{rows:Capture[]}){
 const checkouts=rows.filter(({repo})=>Boolean(repo.assigneeDir));
 if(!checkouts.length)return <Empty title="No recorded agent checkouts" detail="When an issue execution allocates a checkout for this repository, its recorded path appears here."/>;
 return <div className="ws-records"><div className="ws-toolbar"><strong>Agent checkouts</strong><small>Recorded by execution · existence not verified</small></div>{checkouts.map(({run,repo})=><div className="ws-record" key={captureKey({run,repo})}><GitFork size={18}/><div className="ws-record-main"><strong>{run.issueKey} · {run.title}</strong><small>{run.active?"Active attempt":"Inactive attempt"} · Attempt {run.attempt} · {run.assignee.name||"Unassigned"}</small><small className="ws-path" title={repo.assigneeDir}>{repo.assigneeDir}</small></div><Copy value={repo.assigneeDir}/><button onClick={()=>issueLink(run)}>Open issue <ArrowUpRight size={13}/></button></div>)}</div>;
}
export function Workspace({ctx}:{ctx:ViewContext}){
 const [project,setProject]=useState(ctx.getProject(ctx.nav.projectFilter)?.id??ctx.state.projects[0]?.id??"");
 const [repository,setRepository]=useState("");
 const [tab,setTab]=useState<"Files"|"Changes"|"Worktrees">("Files");
 const p=ctx.getProject(project),repos=ctx.state.repos.filter(r=>p?.repos.includes(r.id));
 const repo=repos.find(r=>r.id===repository)??repos[0];
 const rows=repo?captures(project,repo):[];
 return <div className="daily-view workspace-view">
  <header className="daily-header"><h1>Workspace</h1><div className="daily-actions"><label className="ws-project">Project <select aria-label="Select project" value={project} onChange={e=>{setProject(e.currentTarget.value);setRepository("");setTab("Files")}}><option value="">Select project</option>{ctx.state.projects.map(p=><option value={p.id} key={p.id}>{p.name}</option>)}</select></label>{p&&<button onClick={()=>navigateProductivity({kind:"project",id:p.id,tab:"Repositories"})}>Manage repositories</button>}</div></header>
  {!repo?<div className="ws-shell"><Empty title="No linked repositories" detail="Choose a project with a linked local repository, or link one in project settings."/></div>:<>
  <div className="ws-shell"><div className="ws-repositories"><div className="ws-toolbar"><strong>Repositories</strong><small>{repos.length}</small></div>{repos.map(r=><button key={r.id} className="ws-repo-row" aria-pressed={repo.id===r.id} title={r.path} onClick={()=>{setRepository(r.id);setTab("Files")}}><FolderGit2 size={16}/><span>{r.name}</span><ChevronRight size={13}/></button>)}</div>
   <section className="ws-main" key={project+":"+repo.id+":"+repo.path}><div className="ws-repo-header"><div className="ws-record-main"><strong><FolderGit2 size={17}/> {repo.name}</strong><small className="ws-path" title={repo.path}>{repo.path}</small></div><Copy value={repo.path}/></div>
    <div className="ws-tabs" role="group" aria-label="Workspace views">{(["Files","Changes","Worktrees"] as const).map(name=><button key={name} aria-pressed={tab===name} onClick={()=>setTab(name)}>{name==="Files"?<Folder size={15}/>:name==="Changes"?<GitCompare size={15}/>:<GitFork size={15}/>} {name}{name==="Changes"?<small>{rows.length}</small>:name==="Worktrees"?<small>{rows.filter(r=>Boolean(r.repo.assigneeDir)).length}</small>:null}</button>)}</div>
    {tab==="Files"?<FileBrowser project={project} repo={repo}/>:tab==="Changes"?<Changes rows={rows}/>:<Worktrees rows={rows}/>}
   </section>
  </div>
  </>}
 </div>;
}
