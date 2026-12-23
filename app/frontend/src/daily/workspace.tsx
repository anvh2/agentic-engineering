import {lazy,Suspense,useEffect,useMemo,useRef,useState} from "react";
import {ArrowLeft,ArrowUpRight,ChevronDown,ChevronRight,ChevronUp,Clipboard,FileCode2,Folder,FolderGit2,GitCompare,GitFork,RefreshCw,Search,Settings2,TerminalSquare,Workflow} from "lucide-react";
import type {ViewContext} from "../view-context";
import type {Repository} from "../types";
import {allExecutions,type Execution} from "../services/issue-runtime";
import type {RepositoryView} from "../services/views";
import {enumLabel} from "../services/work-board";
import {listWorkspaceFiles,readWorkspaceFile,workspaceBrowserAvailable,type WorkspaceDirectory,type WorkspaceFile} from "../services/workspace-browser";
import {ReviewChanges} from "../work/ReviewChanges";
import {navigateProductivity} from "./navigation";
import {WorkspaceFileSearch} from "./workspace-file-search";
import type {TerminalTarget} from "../services/workspace-terminal";
import "./workspace.css";

const WorkspaceTerminal=lazy(()=>import("./workspace-terminal").then(module=>({default:module.WorkspaceTerminal})));

type Capture={run:Execution;repo:RepositoryView};
const message=(error:unknown)=>error instanceof Error?error.message:String(error);
function captures(project:string,repo:Repository):Capture[]{
 return allExecutions().filter(r=>r.projectId===project).flatMap(run=>run.repositories
  .filter(r=>r.id?r.id===repo.id:r.path===repo.path).map(repo=>({run,repo})))
  .sort((a,b)=>Number(b.run.active)-Number(a.run.active)||(b.run.updatedAt||"").localeCompare(a.run.updatedAt||""));
}
const captureKey=({run}:Capture)=>run.issueId+":"+run.attempt;
const hasChanges=({repo}:Capture)=>repo.files.length>0;
const sizeLabel=(size:number)=>size<1024?size+" B":size<1024*1024?(size/1024).toFixed(1)+" KB":(size/(1024*1024)).toFixed(1)+" MB";
function Empty({title,detail}:{title:string;detail:string}){
 return <div className="ws-empty"><strong>{title}</strong><small>{detail}</small></div>;
}
function Copy({value,label="Copy path",compact=false}:{value:string;label?:string;compact?:boolean}){
 const [feedback,setFeedback]=useState("");
 useEffect(()=>{if(!feedback)return;const timer=setTimeout(()=>setFeedback(""),1800);return()=>clearTimeout(timer)},[feedback]);
 return <button type="button" className={compact?"ws-icon-button":undefined} aria-label={label} title={feedback||label} onClick={async()=>{try{await navigator.clipboard.writeText(value);setFeedback("Copied")}catch{setFeedback("Copy failed")}}}><Clipboard size={14}/>{compact?<span className="ws-sr-only" role="status">{feedback}</span>:feedback||label}</button>;
}
function issueLink(run:Execution){navigateProductivity({kind:"issue",id:run.issueId,project:run.projectId})}
function traceLink(run:Execution){navigateProductivity({kind:"trace",id:run.issueId,project:run.projectId})}

// Keep the native path read-only. Preview is opened only on explicit file
// selection beside the explorer, preserving folder/filter state.
function SourcePreview({file,content,error,onBack,onRetry}:{file:string;content:WorkspaceFile|null;error:string;onBack:()=>void;onRetry:()=>void}){
 const [search,setSearch]=useState(""),[match,setMatch]=useState(0);
 const codeRef=useRef<HTMLDivElement>(null);
 const allLines=useMemo(()=>content?.content.split("\n")??[],[content]);
 const lines=useMemo(()=>allLines.slice(0,5000),[allLines]);
 const query=search.toLowerCase();
 const matches=useMemo(()=>query?lines.flatMap((line,i)=>line.toLowerCase().includes(query)?[i]:[]):[],[lines,query]);
 const selected=matches.length?matches[Math.min(match,matches.length-1)]:-1;
 useEffect(()=>{if(selected>=0)codeRef.current?.querySelector('[data-line="'+selected+'"]')?.scrollIntoView?.({block:"center",inline:"nearest"})},[selected]);
 const renderLine=(line:string)=>{
  if(!query)return line;
  const lower=line.toLowerCase(),parts:(string|React.ReactNode)[]=[];let from=0,index=lower.indexOf(query);
  while(index!==-1){parts.push(line.slice(from,index),<mark key={index}>{line.slice(index,index+query.length)}</mark>);from=index+query.length;index=lower.indexOf(query,from)}
  parts.push(line.slice(from));return parts;
 };
 return <section className="ws-source" aria-label="Source preview" onKeyDown={e=>{if(e.key==="Escape"){e.stopPropagation();onBack()}}}>
  <div className="ws-toolbar ws-preview-toolbar"><button className="ws-quiet" onClick={onBack}><ArrowLeft size={15}/> Files</button><div className="ws-file-title"><FileCode2 size={15}/><span title={file}>{file}</span></div>
   {content&&<small>{sizeLabel(content.size)} · {allLines.length.toLocaleString()} lines</small>}
   {content&&<><Copy value={file} label="Copy relative path" compact/><Copy value={content.content} label="Copy contents"/></>}
  </div>
  {error?<div className="ws-inline"><p className="daily-error" role="alert">{error}</p><button onClick={onRetry}>Retry</button></div>:!content?<small className="ws-inline" role="status">Reading file…</small>:<>
   <div className="ws-toolbar ws-find-bar">
    <small>Read-only preview{allLines.length>lines.length?" · First 5,000 lines shown":""}</small>
    <label className="ws-search"><Search size={14}/><input aria-label="Find in displayed lines" placeholder="Find in file" value={search} onChange={e=>{setSearch(e.currentTarget.value);setMatch(0)}} onKeyDown={e=>{if(e.key==="Enter"&&matches.length){e.preventDefault();setMatch(v=>(v+(e.shiftKey?matches.length-1:1))%matches.length)}}}/></label>
    {query&&<><small role="status">{matches.length?Math.min(match,matches.length-1)+1:0}/{matches.length} lines</small><button className="ws-icon-button" aria-label="Previous match" disabled={!matches.length} onClick={()=>setMatch(v=>(v+matches.length-1)%matches.length)}><ChevronUp size={15}/></button><button className="ws-icon-button" aria-label="Next match" disabled={!matches.length} onClick={()=>setMatch(v=>(v+1)%matches.length)}><ChevronDown size={15}/></button></>}
   </div>
   <div className="ws-code" ref={codeRef} aria-label="File content">{lines.map((line,i)=><div className={"ws-code-line"+(i===selected?" current":"")} data-line={i} key={i}><span className="ws-line-number" aria-hidden="true">{i+1}</span><code>{renderLine(line)||" "}</code></div>)}</div>
  </>}
 </section>;
}
function FileBrowser({project,repo,initialFile=""}:{project:string;repo:Repository;initialFile?:string}){
 const [directory,setDirectory]=useState(initialFile.split("/").slice(0,-1).join("/")),[file,setFile]=useState(initialFile),[filter,setFilter]=useState(""),[version,reload]=useState(0);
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
 const closePreview=()=>{setFile("");setPreview(null);setFileError("")};
 const parts=directory?directory.split("/"):[];
 const current=listing?.path===directory?listing:null;
 const content=preview?.path===file?preview:null;
 const visible=current?.entries.filter(e=>e.name.toLowerCase().includes(filter.toLowerCase()))??[];
 if(!available)return <Empty title="File browser requires the updated desktop build" detail="Captured execution activity is still available."/>;
 return <div className={"desk-workspace-explorer"+(file?" has-file":"")}><aside className="ws-browser" aria-label="Explorer">
  <div className="desk-explorer-heading"><strong>Explorer</strong><button className="ws-icon-button" title="Refresh files" aria-label="Refresh files" onClick={refresh}><RefreshCw size={14}/></button></div>
  <div className="ws-toolbar ws-folder-toolbar"><nav aria-label="Directory path" className="ws-crumbs"><button onClick={()=>goto("")} title={repo.path}><FolderGit2 size={14}/>{repo.name}</button>{parts.map((part,i)=><span key={i}><ChevronRight size={13}/><button onClick={()=>goto(parts.slice(0,i+1).join("/"))}>{part}</button></span>)}</nav>
   <label className="ws-search"><Search size={14}/><input aria-label="Filter files" placeholder="Filter this folder" value={filter} onChange={e=>setFilter(e.currentTarget.value)}/></label>
  </div>
  <div className="ws-file-list">
   <div className="ws-file-list-header"><span>Name</span><span>Size</span><span/></div>
   {directory&&<button className="ws-file-row" onClick={()=>goto(parts.slice(0,-1).join("/"))}><span><Folder size={15}/> ..</span><small>—</small><ArrowUpRight size={14}/></button>}
   {listError?<div className="ws-inline"><p role="alert" className="daily-error">{listError}</p><button onClick={refresh}>Retry</button></div>:!current?<small className="ws-inline" role="status">Reading folder…</small>:<>
    {visible.map(e=><button className="ws-file-row" key={e.path} aria-current={e.path===file?"true":undefined} aria-label={e.name} title={e.path} onClick={()=>e.directory?goto(e.path):select(e.path)}><span>{e.directory?<Folder size={15}/>:<FileCode2 size={15}/>}<span>{e.name}</span></span><small>{e.directory?"—":sizeLabel(e.size)}</small><ChevronRight size={14}/></button>)}
    {!visible.length&&<small className="ws-inline">{filter?"No matching files.":"No browsable files in this folder."}</small>}
    {current.truncated&&<small className="ws-inline">Listing limited to 500 directory entries.</small>}
   </>}
  </div>
 </aside>{file?<SourcePreview key={file} file={file} content={content} error={fileError} onBack={closePreview} onRetry={refresh}/>:<div className="desk-workspace-empty"><Empty title="Select a file" detail="Open a file from Explorer, or press ⌘P to find a file."/></div>}</div>;
}
type ActivityFilter="All"|"Active"|"Changes"|"Worktrees";
function Activity({rows,onOpenCheckout}:{rows:Capture[];onOpenCheckout:(run:Execution,repo:RepositoryView)=>void}){
 const [selected,setSelected]=useState(""),[search,setSearch]=useState(""),[filter,setFilter]=useState<ActivityFilter>("All");
 const row=rows.find(r=>captureKey(r)===selected);
 const matchesFilter=(item:Capture,name:ActivityFilter)=>name==="All"||(name==="Active"&&item.run.active)||(name==="Changes"&&hasChanges(item))||(name==="Worktrees"&&Boolean(item.repo.assigneeDir));
 const visible=rows.filter(item=>matchesFilter(item,filter)&&[item.run.issueKey,item.run.title,item.run.assignee.name,item.run.phase,enumLabel(item.run.phase),item.repo.assigneeDir].join(" ").toLowerCase().includes(search.trim().toLowerCase()));
 if(row)return <div className="ws-review"><div className="ws-toolbar"><div className="ws-record-main"><strong>{row.run.issueKey} · {row.run.title}</strong><small>Attempt {row.run.attempt} · Repository snapshot; review evidence is issue-wide</small></div><button onClick={()=>issueLink(row.run)}>Open issue <ArrowUpRight size={13}/></button></div><ReviewChanges key={selected} run={{...row.run,repositories:[row.repo]}} onClose={()=>setSelected("")}/></div>;
 return <section className="ws-activity" aria-label="Repository activity">
  <div className="ws-toolbar ws-activity-toolbar"><div className="ws-filters" role="group" aria-label="Filter activity">{(["All","Active","Changes","Worktrees"] as const).map(name=><button className="ws-quiet" key={name} aria-pressed={filter===name} onClick={()=>setFilter(name)}>{name}<small>{rows.filter(r=>matchesFilter(r,name)).length}</small></button>)}</div><label className="ws-search"><Search size={14}/><input aria-label="Search activity" placeholder="Search issues or agents" value={search} onChange={e=>setSearch(e.currentTarget.value)}/></label></div>
  {!visible.length?<Empty title={rows.length?"No matching activity":"No captured activity"} detail={rows.length?"Try another filter or search.":"Agent attempts for this repository will appear here with their recorded checkout and changes."}/>:<div className="ws-activity-scroll">
   <table className="ws-activity-table"><thead><tr><th>Issue</th><th>Agent / attempt</th><th>Status</th><th>Changes</th><th>Checkout</th><th>Trace</th></tr></thead><tbody>
    {visible.map(item=>{const {run,repo}=item;const checkout=repo.assigneeDir?.split(/[\\/]/).filter(Boolean).at(-1);return <tr key={captureKey(item)}>
     <td><button className="ws-issue-link" onClick={()=>issueLink(run)} title={run.title}><small>{run.issueKey}</small><span>{run.title}</span></button></td>
     <td><div className="ws-cell"><span>{run.assignee.name||"Unassigned"}</span><small>Attempt {run.attempt}</small></div></td>
     <td><div className="ws-cell"><span className="ws-state" data-active={run.active}><i/>{enumLabel(run.phase)}</span><small>{run.active?"Active attempt":"Inactive attempt"}</small></div></td>
     <td>{hasChanges(item)?<button className="ws-quiet ws-change-link" title={repo.patchTruncated?"Patch preview truncated":"View captured changes"} onClick={()=>setSelected(captureKey(item))}><GitCompare size={14}/>{repo.files.length} {repo.files.length===1?"file":"files"}</button>:<small>—</small>}{repo.snapshotCommit&&<small className="ws-commit" title={repo.snapshotCommit}>{repo.snapshotCommit.slice(0,10)}</small>}</td>
     <td>{checkout?<div className="ws-checkout"><GitFork size={14}/><small title={repo.assigneeDir}>{checkout}</small><Copy key={repo.assigneeDir} compact value={repo.assigneeDir} label="Copy checkout path"/><button className="ws-icon-button" title="Open checkout terminal" aria-label={"Open terminal for "+run.issueKey} onClick={()=>onOpenCheckout(run,repo)}><TerminalSquare size={14}/></button></div>:<small>—</small>}</td>
     <td><div className="ws-row-actions"><button className="ws-icon-button" title="Open execution trace" aria-label={"Open trace for "+run.issueKey} onClick={()=>traceLink(run)}><Workflow size={15}/></button></div></td>
    </tr>})}
   </tbody></table>
  </div>}
  <div className="ws-statusbar"><small>{visible.length} of {rows.length} recorded attempts · Latest observed attempt per issue</small><small>Captured evidence · not live Git status</small></div>
 </section>;
}
export function Workspace({ctx}:{ctx:ViewContext}){
 const [project,setProject]=useState(ctx.getProject(ctx.nav.projectFilter)?.id??ctx.state.projects[0]?.id??"");
 const [repository,setRepository]=useState("");
 const [tab,setTab]=useState<"Activity"|"Files">("Activity");
 const p=ctx.getProject(project),repos=ctx.state.repos.filter(r=>p?.repos.includes(r.id));
 const repo=repos.find(r=>r.id===repository)??repos[0];
 const rows=repo?captures(project,repo):[];
 const [terminalTarget,setTerminalTarget]=useState<TerminalTarget|null>(null),[terminalVisible,setTerminalVisible]=useState(false),[terminalNotice,setTerminalNotice]=useState("");
 const [quickOpen,setQuickOpen]=useState(false),[fileRequest,setFileRequest]=useState<{path:string;key:number}|null>(null);
 const scope=project+":"+repo?.id+":"+repo?.path;
 const scopeRef=useRef(scope);
 // Never reuse a terminal, file search or preview across repository scopes.
 useEffect(()=>{if(scopeRef.current!==scope){scopeRef.current=scope;setTerminalTarget(null);setTerminalVisible(false);setTerminalNotice("");setQuickOpen(false);setFileRequest(null)}},[scope]);
 const openTerminal=(run?:Execution,checkout?:RepositoryView)=>{
  if(!repo)return;
  const next:TerminalTarget={project,repo:repo.id,issue:run?.issueId??"",attempt:run?.attempt??0,path:checkout?.assigneeDir||repo.path};
  if(terminalTarget&&(terminalTarget.project!==next.project||terminalTarget.repo!==next.repo||terminalTarget.issue!==next.issue||terminalTarget.attempt!==next.attempt)){
   setTerminalNotice("Close the current terminal before opening another checkout.");setTerminalVisible(true);return;
  }
  setTerminalNotice("");if(!terminalTarget)setTerminalTarget(next);setTerminalVisible(true);
 };
 const toggleTerminal=()=>{if(terminalTarget)setTerminalVisible(v=>!v);else openTerminal()};
 const closeTerminal=()=>{setTerminalTarget(null);setTerminalVisible(false);setTerminalNotice("")};
 useEffect(()=>{
  const shortcut=(e:KeyboardEvent)=>{
   if(!(e.metaKey||e.ctrlKey)||e.altKey||e.shiftKey||e.repeat||!repo)return;
   // Ctrl+J, Ctrl+P and Ctrl+K are shell editing keys. Inside the terminal only the Command key is an app shortcut.
   if(e.ctrlKey&&!e.metaKey&&e.target instanceof Element&&e.target.closest(".ws-terminal-panel"))return;
   const key=e.key.toLowerCase();
   if(key==="j"){e.preventDefault();e.stopPropagation();toggleTerminal()}
   if(key==="p"){e.preventDefault();e.stopPropagation();setQuickOpen(value=>!value)}
  };
  window.addEventListener("keydown",shortcut,true);
  return()=>window.removeEventListener("keydown",shortcut,true);
 },[repo,terminalTarget,project]);
 const chooseFile=(path:string)=>{setQuickOpen(false);setFileRequest(prev=>({path,key:(prev?.key??0)+1}));setTab("Files")};
 return <div className="daily-view workspace-view">
  <header className="ws-scope-bar">
   <h1 className="ws-sr-only">Workspace</h1>
   <div className="ws-scope"><FolderGit2 size={17}/><select aria-label="Select project" value={project} onChange={e=>{closeTerminal();setQuickOpen(false);setFileRequest(null);setProject(e.currentTarget.value);setRepository("")}}><option value="">Select project</option>{ctx.state.projects.map(p=><option value={p.id} key={p.id}>{p.name}</option>)}</select><ChevronRight size={14}/><select aria-label="Select repository" title={repo?.path} value={repo?.id??""} onChange={e=>{closeTerminal();setQuickOpen(false);setFileRequest(null);setRepository(e.currentTarget.value)}}>{!repo&&<option value="">No repository</option>}{repos.map(r=><option key={r.id} value={r.id}>{r.name}</option>)}</select></div>
   <div className="ws-scope-actions">{repo&&<><button className="ws-icon-button" title="Search files (⌘P)" aria-label="Search workspace files" aria-keyshortcuts="Meta+P Control+P" onClick={()=>setQuickOpen(true)}><Search size={15}/></button><button className="ws-terminal-toggle" title="Toggle terminal (⌘J)" aria-label="Toggle integrated terminal" aria-keyshortcuts="Meta+J Control+J" aria-pressed={terminalVisible} onClick={toggleTerminal}><TerminalSquare size={16}/><span>Terminal</span><kbd>⌘J</kbd></button></>}{repo&&<Copy key={project+":"+repo.id+":"+repo.path} compact value={repo.path} label="Copy repository path"/>}{p&&<button className="ws-icon-button" title="Manage repositories" aria-label="Manage repositories" onClick={()=>navigateProductivity({kind:"project",id:p.id,tab:"Repositories"})}><Settings2 size={16}/></button>}</div>
  </header>
  {!repo?<Empty title="No linked repositories" detail="Select a project with a linked repository, or link one in project settings."/>:
   <section className="ws-main" key={project+":"+repo.id+":"+repo.path}>
    <div className="ws-tabs" role="group" aria-label="Workspace views">{(["Activity","Files"] as const).map(name=><button key={name} aria-pressed={tab===name} onClick={()=>{setTab(name);setFileRequest(null)}}>{name==="Activity"?<Workflow size={15}/>:<Folder size={15}/>}{name}{name==="Activity"&&<small>{rows.length}</small>}</button>)}<small className="ws-local-path" title={repo.path}>{repo.path}</small></div>
    {tab==="Files"?<FileBrowser key={fileRequest?.key??0} project={project} repo={repo} initialFile={fileRequest?.path}/>:<Activity rows={rows} onOpenCheckout={openTerminal}/>}
    {terminalNotice&&<p role="status" className="ws-terminal-notice">{terminalNotice}</p>}
    {scopeRef.current===scope&&terminalTarget&&terminalTarget.project===project&&terminalTarget.repo===repo.id&&<Suspense fallback={terminalVisible?<div className="ws-inline" role="status">Loading terminal…</div>:null}><WorkspaceTerminal target={terminalTarget} visible={terminalVisible} onHide={()=>setTerminalVisible(false)} onClose={closeTerminal}/></Suspense>}
    {scopeRef.current===scope&&quickOpen&&<WorkspaceFileSearch project={project} repo={repo.id} onSelect={chooseFile} onClose={()=>setQuickOpen(false)}/>}
   </section>}
 </div>;
}

