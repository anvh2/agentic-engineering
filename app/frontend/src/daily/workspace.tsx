import {useEffect,useRef,useState} from "react";
import {ChevronRight,Clipboard,Columns2,Copy,FileCode2,Folder,FolderGit2,GitCompare,History,ListOrdered,LocateFixed,ListX,PanelRight,RefreshCw,Rows2,Search,Settings2,TerminalSquare,Upload,WrapText,X} from "lucide-react";
import type {ViewContext} from "../view-context";
import type {Repository} from "../types";
import {allExecutions,subscribe as subscribeExecutions} from "../services/issue-runtime";
import {checkoutBrowserAvailable,checkoutGitStatus,gitStatusAvailable,headFileAvailable,imagePreviewURL,readCheckoutFile,readCheckoutFileAtHead,rootTarget,targetKey,workspaceBrowserAvailable,type ChangedFile,type WorkspaceFile,type WorkspaceTarget} from "../services/workspace-browser";
import {changed,checkoutState,closeTab,openTab,pinTab,reveal,tabId,ui,useWorkspaceStore,type CheckoutState,type EditorTab,type SideView} from "../services/workspace-store";
import {setWorkspaceContext} from "../services/workspace-context";
import type {TerminalTarget} from "../services/workspace-terminal";
import {navigateProductivity} from "./navigation";
import {WorkspaceFileSearch} from "./workspace-file-search";
import {Explorer,gitDecorations,loadFolder} from "./workspace-explorer";
import {ChangesView} from "./workspace-changes";
import {CheckoutList} from "./workspace-checkouts";
import {ActivityView,CaptureView,captureKey,checkoutLabel,openIssue,openTrace,type Capture} from "./workspace-activity";
import {CodeEditor,DiffViewer,disposeModel,type Cursor,type EditorApi} from "./code-editor";
import {FileIcon,languageLabel,languageOf,sizeLabel,statusLabel} from "./workspace-files";
import {TerminalDock,openTerminal,projectTerminals,setTerminalVisible,showTerminal,terminalVisible,useTerminals} from "./workspace-terminal";
import "./workspace.css";

const message=(error:unknown)=>error instanceof Error?error.message:String(error);
const gitPollMs=15000;
const gitRequests=new WeakMap<CheckoutState,number>();

function captures(project:string,repo:Repository):Capture[]{
 return allExecutions().filter(r=>r.projectId===project).flatMap(run=>run.repositories
  .filter(r=>r.id?r.id===repo.id:r.path===repo.path).map(repo=>({run,repo})))
  .sort((a,b)=>Number(b.run.active)-Number(a.run.active)||(b.run.updatedAt||"").localeCompare(a.run.updatedAt||""));
}

// File and diff contents per checkout. Results are keyed by checkout, so a
// late answer can never show in another repository or worktree.
type Loaded<T>={value?:T;error?:string};
const files=new Map<string,Loaded<WorkspaceFile>>();
const diffs=new Map<string,Loaded<{original:string;modified:string;originalExists:boolean}>>();
const inflight=new Set<string>();
function loadFile(target:WorkspaceTarget,path:string,force=false){
 const key=targetKey(target)+"|"+path;
 if(inflight.has(key)||(!force&&files.has(key)))return;
 inflight.add(key);
 readCheckoutFile(target,path).then(value=>{if(checkoutState(targetKey(target)).tabs.some(t=>t.kind==="file"&&t.path===path))files.set(key,{value})},error=>{if(checkoutState(targetKey(target)).tabs.some(t=>t.kind==="file"&&t.path===path))files.set(key,{error:message(error)})}).finally(()=>{inflight.delete(key);changed()});
}
function loadDiff(target:WorkspaceTarget,tab:Extract<EditorTab,{kind:"diff"}>,force=false){
 const key="diff|"+targetKey(target)+"|"+tab.path;
 if(inflight.has(key)||(!force&&diffs.has(key)))return;
 inflight.add(key);
 Promise.all([
  readCheckoutFileAtHead(target,tab.original||tab.path),
  tab.status==="DELETED"?Promise.resolve({content:""} as Pick<WorkspaceFile,"content"|"image_base64">):readCheckoutFile(target,tab.path),
 ]).then(([head,work])=>{if(work.image_base64&&!work.content)throw Error("Binary image diff is unavailable. Open the file to preview it.");diffs.set(key,{value:{original:head.exists?head.content:"",modified:work.content,originalExists:head.exists}})},error=>diffs.set(key,{error:message(error)})).catch(error=>diffs.set(key,{error:message(error)}))
  .finally(()=>{inflight.delete(key);changed()});
}

function Empty({title,detail,children}:{title:string;detail:string;children?:React.ReactNode}){
 return <div className="ws-empty"><strong>{title}</strong><small>{detail}</small>{children}</div>;
}
function CopyButton({value,label,text}:{value:string;label:string;text?:string}){
 const [feedback,setFeedback]=useState("");
 useEffect(()=>{if(!feedback)return;const t=setTimeout(()=>setFeedback(""),1600);return()=>clearTimeout(t)},[feedback]);
 return <button type="button" className={text?"ws-quiet":"ws-icon-button"} aria-label={label} title={feedback||label} onClick={async()=>{try{await navigator.clipboard.writeText(value);setFeedback("Copied")}catch{setFeedback("Copy failed")}}}><Clipboard size={14}/>{text&&<span>{feedback||text}</span>}{!text&&<span className="ws-sr-only" role="status">{feedback}</span>}</button>;
}
function Splitter({label,value,min,max,invert=false,onChange}:{label:string;value:number;min:number;max:number;invert?:boolean;onChange:(v:number)=>void}){
 const clamp=(v:number)=>Math.round(Math.max(min,Math.min(max,v)));
 return <div className="ws-splitter" role="separator" aria-orientation="vertical" aria-label={label} aria-valuenow={value} aria-valuemin={min} aria-valuemax={max} tabIndex={0}
  onKeyDown={e=>{if(e.key==="ArrowLeft"||e.key==="ArrowRight"){e.preventDefault();onChange(clamp(value+((e.key==="ArrowRight")!==invert?16:-16)))}}}
  onPointerDown={e=>{if(e.button!==0)return;const start=e.clientX,base=value,el=e.currentTarget;el.setPointerCapture(e.pointerId);el.onpointermove=ev=>onChange(clamp(base+(invert?start-ev.clientX:ev.clientX-start)));el.onpointerup=el.onpointercancel=()=>{el.onpointermove=null;el.onpointerup=null;el.onpointercancel=null}}}/>;
}

let lastFilter="";
export function Workspace({ctx}:{ctx:ViewContext}){
 useWorkspaceStore();
 useTerminals();
 const [, setRevision]=useState(0);
 useEffect(()=>subscribeExecutions(()=>setRevision(v=>v+1)),[]);
 // Follow the global project selection when it names one project.
 if(ctx.nav.projectFilter!==lastFilter){
  lastFilter=ctx.nav.projectFilter;
  if(ctx.getProject(ctx.nav.projectFilter)&&ui.project!==ctx.nav.projectFilter)Object.assign(ui,{project:ctx.nav.projectFilter,repo:"",checkout:""});
 }
 if(!ctx.getProject(ui.project))Object.assign(ui,{project:ctx.state.projects[0]?.id??"",repo:"",checkout:""});
 const project=ui.project,p=ctx.getProject(project);
 const repos=ctx.state.repos.filter(r=>p?.repos.includes(r.id));
 const repo=repos.find(r=>r.id===ui.repo)??repos[0];
 if(ui.repo&&repo?.id!==ui.repo)Object.assign(ui,{repo:repo?.id??"",checkout:""});
 const rows=repo?captures(project,repo):[];
 const browseCheckouts=checkoutBrowserAvailable();
 const checkouts=browseCheckouts?rows.filter(c=>c.repo.assigneeDir&&c.repo.assigneeDir!==repo?.path):[];
 const checkout=checkouts.find(c=>captureKey(c)===ui.checkout);
 // Never silently fall back to the canonical checkout when a selected
 // attempt is replaced or removed. The Owner must choose a target again.
 const missingCheckout=Boolean(ui.checkout&&!checkout);
 const rootBusy=rows.some(c=>c.run.active&&(!c.repo.assigneeDir||c.repo.assigneeDir===repo?.path));
 const rootGit=repo?checkoutState(targetKey(rootTarget(project,repo.id))).git:undefined;
 const target:WorkspaceTarget={project,repo:repo?.id??"",issue:checkout?.run.issueId??"",attempt:checkout?.run.attempt??0};
 const scope=missingCheckout?"unavailable:"+project+":"+repo?.id+":"+ui.checkout:targetKey(target);
 const state=checkoutState(scope);
 const rootPath=missingCheckout?"":checkout?.repo.assigneeDir||repo?.path||"";
 const rootLabel=missingCheckout?"Unavailable checkout":checkout?checkout.run.issueKey+" checkout":repo?.name??"";
 const active=state.tabs.find(t=>tabId(t)===state.active);
 const [quickOpen,setQuickOpen]=useState(false);
 const [cursor,setCursor]=useState<Cursor|null>(null);
 const editor=useRef<EditorApi>(null);
 const currentScope=useRef(scope);
 currentScope.current=scope;
 useEffect(()=>()=>{currentScope.current=""},[]);

 const refreshGit=(quiet=false)=>{
  if(!repo||missingCheckout||!gitStatusAvailable())return;
  const forScope=scope,s=state,label=checkout?checkoutLabel(checkout.run):"",path=rootPath,repoName=repo.name,repoId=repo.id;
  const request=(gitRequests.get(s)??0)+1;
  gitRequests.set(s,request);
  const latest=()=>gitRequests.get(s)===request;
  if(!quiet){s.gitLoading=true;changed()}
  checkoutGitStatus(target).then(git=>{
   if(!latest())return;
   s.git=git;s.gitError="";
   if(currentScope.current===forScope)setWorkspaceContext({project,repo:repoId,repoName,path,checkout:label,branch:git.branch,detached:git.detached,head:git.head,changes:git.files.length,inspectedAt:git.inspected_at,error:""});
  },error=>{
   if(!latest())return;
   s.git=undefined;s.gitError=message(error);
   if(currentScope.current===forScope)setWorkspaceContext({project,repo:repoId,repoName,path,checkout:label,branch:"",detached:false,head:"",changes:0,inspectedAt:"",error:s.gitError});
  }).finally(()=>{if(latest()){s.gitLoading=false;changed()}});
 };
 useEffect(()=>{
  setWorkspaceContext(null);
  if(!repo||missingCheckout)return;
  refreshGit();
  const poll=setInterval(()=>{if(document.visibilityState!=="hidden")refreshGit(true)},gitPollMs);
  const focus=()=>refreshGit(true);
  window.addEventListener("focus",focus);
  return()=>{clearInterval(poll);window.removeEventListener("focus",focus)};
 },[scope]);
 useEffect(()=>{
  if(missingCheckout)return;
  if(active?.kind==="file")loadFile(target,active.path);
  else if(active?.kind==="diff"&&headFileAvailable())loadDiff(target,active);
 },[scope,state.active]);

 const select=(patch:Partial<typeof ui>)=>{Object.assign(ui,patch);setQuickOpen(false);changed()};
 const releaseFile=(tab:EditorTab)=>{if(tab.kind==="file"){files.delete(scope+"|"+tab.path);disposeModel(scope,tab.path)}};
 const openFile=(path:string,revealIt=false,preview=false)=>{const replaced=openTab(state,{kind:"file",path},preview);if(replaced)releaseFile(replaced);if(revealIt){reveal(state,path);for(const folder of state.expanded)loadFolder(target,state,folder)}};
 const openDiff=(file:ChangedFile)=>openTab(state,{kind:"diff",path:file.path,original:file.original,status:file.status});
 const openCapture=(c:Capture)=>openTab(state,{kind:"capture",issue:c.run.issueId,attempt:c.run.attempt,title:c.run.issueKey});
 const close=(id:string)=>{const tab=state.tabs.find(t=>tabId(t)===id);if(tab)releaseFile(tab);closeTab(state,id)};
 const closeAll=()=>{for(const tab of [...state.tabs])close(tabId(tab))};
 const revealActive=()=>{if(active&&active.kind!=="capture"){ui.side="Files";reveal(state,active.path);for(const folder of state.expanded)loadFolder(target,state,folder)}};
 const terminalTarget=(c?:Capture):TerminalTarget=>({project,repo:repo!.id,issue:c?.run.issueId??"",attempt:c?.run.attempt??0,path:c?.repo.assigneeDir||repo!.path});
 const terminalLabel=(c?:Capture)=>c?c.run.issueKey:repo!.name;
 const toggleTerminal=()=>{
  if(!repo||missingCheckout)return;
  if(terminalVisible()&&projectTerminals(project).length){setTerminalVisible(false);return}
  showTerminal(terminalTarget(checkout),terminalLabel(checkout));
 };
 const browse=(c:Capture)=>select({checkout:captureKey(c),side:"Files"});
 const reviewCheckout=(c?:Capture)=>{
  if(!repo)return;
  select({checkout:c?captureKey(c):"",side:"Changes"});
  if(c?.repo.files.length){
   const review=checkoutState(targetKey({project,repo:repo.id,issue:c.run.issueId,attempt:c.run.attempt}));
   openTab(review,{kind:"capture",issue:c.run.issueId,attempt:c.run.attempt,title:c.run.issueKey});
  }
 };
 // A fresh shell is used for manual Git work: a previous shell may have
 // changed directories. No Git command is written to the PTY automatically.
 const openGitTerminal=()=>{
  if(!repo||missingCheckout||checkout||rootBusy)return;
  openTerminal(terminalTarget(),"Git · "+repo.name);
 };

 // Workspace shortcuts. Ctrl+J/P/K typed in the shell belong to the shell;
 // inside the terminal only Command is an application shortcut.
 useEffect(()=>{
  const shortcut=(e:KeyboardEvent)=>{
   if(!(e.metaKey||e.ctrlKey)||e.altKey||e.shiftKey||e.repeat||!repo||missingCheckout)return;
   const inTerminal=e.target instanceof Element&&Boolean(e.target.closest(".ws-terminal-panel"));
   if(e.ctrlKey&&!e.metaKey&&inTerminal)return;
   if(document.querySelector('.quick-backdrop:not(.ws-file-search-backdrop),[role="dialog"][aria-label="Create issue"]'))return;
   const key=e.key.toLowerCase();
   const take=()=>{e.preventDefault();e.stopPropagation()};
   if(key==="j"){take();toggleTerminal()}
   else if(key==="p"){take();setQuickOpen(v=>!v)}
   else if(inTerminal||quickOpen)return;
   else if(key==="f"&&active?.kind==="file"&&editor.current){take();editor.current.find()}
   else if(key==="g"&&active?.kind==="file"&&editor.current){take();editor.current.gotoLine()}
   else if(key==="w"&&active){take();close(tabId(active))}
  };
  window.addEventListener("keydown",shortcut,true);
  return()=>window.removeEventListener("keydown",shortcut,true);
 });

 const git=state.git;
 const decorations=gitDecorations(git?.files);
 const changedFile=active&&active.kind!=="capture"?git?.files.find(f=>f.path===active.path):undefined;
 const capture=active?.kind==="capture"?rows.find(c=>c.run.issueId===active.issue&&c.run.attempt===active.attempt):undefined;
 const fileKey=active&&active.kind!=="capture"?scope+"|"+active.path:"";
 const file=active?.kind==="file"?files.get(fileKey):undefined;
 const imageURL=imagePreviewURL(file?.value);
 const diff=active?.kind==="diff"?diffs.get("diff|"+fileKey):undefined;
 const capturedChanges=checkout?Number(checkout.repo.files.length>0):rows.filter(c=>c.repo.files.length>0).length;
 const sideCounts:Record<SideView,number>={Files:0,Changes:git?.files.length??0,Activity:rows.length};

 const breadcrumbs=active&&active.kind!=="capture"?<nav className="ws-breadcrumbs" aria-label="File path">
  <button onClick={()=>{ui.side="Files";changed()}} title={rootPath}><FolderGit2 size={13}/>{rootLabel}</button>
  {active.path.split("/").map((part,i,all)=><span key={i}><ChevronRight size={12}/>{i===all.length-1?<span className="ws-crumb-file"><FileIcon path={active.path} size={13}/>{part}</span>:<button onClick={()=>{ui.side="Files";reveal(state,all.slice(0,i+1).join("/"));for(const f of state.expanded)loadFolder(target,state,f)}}>{part}</button>}</span>)}
  {active.kind==="diff"&&<small className="ws-diff-badge">{statusLabel(active.status)} · HEAD ↔ working tree</small>}
 </nav>:null;

 const toolbar=active?.kind==="file"?<div className="ws-editor-tools">
  {!imageURL&&<>
  <button className="ws-icon-button" aria-pressed={ui.wordWrap} title="Toggle word wrap" aria-label="Toggle word wrap" onClick={()=>{ui.wordWrap=!ui.wordWrap;changed()}}><WrapText size={14}/></button>
  <button className="ws-icon-button" title="Find in file (⌘F)" aria-label="Find in file" aria-keyshortcuts="Meta+F" disabled={!file?.value} onClick={()=>editor.current?.find()}><Search size={14}/></button>
  <button className="ws-icon-button" title="Go to line (⌘G)" aria-label="Go to line" aria-keyshortcuts="Meta+G" disabled={!file?.value} onClick={()=>editor.current?.gotoLine()}><ListOrdered size={14}/></button>
  <button className="ws-icon-button" title="Copy selection, or the whole file" aria-label="Copy code" disabled={!file?.value} onClick={()=>void editor.current?.copy()}><Copy size={14}/></button>
  </>}
  <button className="ws-icon-button" title="Reveal in Explorer" aria-label="Reveal in Explorer" onClick={revealActive}><LocateFixed size={14}/></button>
  <button className="ws-icon-button" title="Reload from disk" aria-label="Reload file" onClick={()=>loadFile(target,active.path,true)}><RefreshCw size={14}/></button>
  {changedFile&&(!imageURL||!!file?.value?.content)&&<button className="ws-icon-button" title="Compare with HEAD" aria-label="Compare with HEAD" onClick={()=>openDiff(changedFile)}><GitCompare size={14}/></button>}
 </div>:active?.kind==="diff"?<div className="ws-editor-tools">
  <button className="ws-icon-button" aria-pressed={!ui.diffInline} title="Side by side" aria-label="Side-by-side diff" onClick={()=>{ui.diffInline=false;changed()}}><Columns2 size={14}/></button>
  <button className="ws-icon-button" aria-pressed={ui.diffInline} title="Inline" aria-label="Inline diff" onClick={()=>{ui.diffInline=true;changed()}}><Rows2 size={14}/></button>
  <button className="ws-icon-button" title="Reload" aria-label="Reload diff" onClick={()=>loadDiff(target,active,true)}><RefreshCw size={14}/></button>
  {active.status!=="DELETED"&&<button className="ws-icon-button" title="Open file" aria-label="Open file" onClick={()=>openFile(active.path,true)}><FileCode2 size={14}/></button>}
 </div>:null;

 const content=!active?<Empty title="No file open" detail="Open a file from Explorer, or press ⌘P to find one. Changes and Activity open diffs and captured agent work here."/>
  :active.kind==="capture"?(capture?<CaptureView capture={capture} canBrowse={browseCheckouts} onClose={()=>close(state.active)} onOpenFile={path=>{if(capture.repo.assigneeDir&&browseCheckouts&&capture.repo.assigneeDir!==repo?.path){const next=targetKey({...target,issue:capture.run.issueId,attempt:capture.run.attempt});ui.checkout=captureKey(capture);const s=checkoutState(next);openTab(s,{kind:"file",path});reveal(s,path)}else openFile(path,true)}} onBrowse={()=>browse(capture)} onTerminal={()=>showTerminal(terminalTarget(capture),terminalLabel(capture))}/>
   :<Empty title="Attempt no longer recorded" detail="This execution is not in the current runtime list."/>)
  :active.kind==="diff"?(!headFileAvailable()?<Empty title="Diff requires the updated desktop build" detail="Open the file to inspect its current content."/>
   :diff?.error?<div className="ws-inline"><p className="daily-error" role="alert">{diff.error}</p><button onClick={()=>loadDiff(target,active,true)}>Retry</button></div>
   :!diff?.value?<small className="ws-inline" role="status">Reading HEAD and working copy…</small>
   :<DiffViewer scope={scope} path={active.path} original={diff.value.original} modified={diff.value.modified} inline={ui.diffInline}/>)
  :file?.error?<div className="ws-inline"><p className="daily-error" role="alert">{file.error}</p><button onClick={()=>loadFile(target,active.path,true)}>Retry</button></div>
  :!file?.value?<small className="ws-inline" role="status">Reading file…</small>
  :imageURL?<div className="ws-image-preview"><img key={imageURL} src={imageURL} alt={active.path} onError={e=>{e.currentTarget.hidden=true;e.currentTarget.parentElement?.querySelector("small")?.removeAttribute("hidden")}}/><small hidden>Image could not be decoded.</small></div>
  :<CodeEditor ref={editor} scope={scope} tabKey={state.active} path={active.path} content={file.value.content} views={state.views} wordWrap={ui.wordWrap} onCursor={setCursor}/>;

 const details=!active?<Empty title="No selection" detail="Details of the open file or captured attempt appear here."/>
  :active.kind==="capture"?(capture?<dl className="ws-details">
   <dt>Issue</dt><dd>{capture.run.issueKey} · {capture.run.title}</dd>
   <dt>Phase</dt><dd>{statusLabel(capture.run.phase||"UNKNOWN")}{capture.run.active?" · active":""}</dd>
   <dt>Attempt</dt><dd>{capture.run.attempt}</dd>
   <dt>Assignee</dt><dd>{capture.run.assignee.name||"Unassigned"}{capture.run.assignee.harness?" · "+capture.run.assignee.harness:""}</dd>
   <dt>Reviewer</dt><dd>{capture.run.reviewer?.name||"—"}</dd>
   <dt>Checkout</dt><dd className="ws-mono">{capture.repo.assigneeDir||"Repository root"}</dd>
   <dt>Snapshot</dt><dd className="ws-mono">{capture.repo.baseCommit.slice(0,10)||"—"} → {capture.repo.snapshotCommit.slice(0,10)||"—"}</dd>
   <dt>Captured files</dt><dd>{capture.repo.files.length}</dd>
   <dd className="ws-details-actions"><button className="ws-quiet" onClick={()=>openTrace(capture.run)}>Trace</button><button className="ws-quiet" onClick={()=>openIssue(capture.run)}>Open issue</button></dd>
  </dl>:null)
  :<dl className="ws-details">
   <dt>Path</dt><dd className="ws-mono">{active.path}</dd>
   <dt>Location</dt><dd className="ws-mono">{rootPath}</dd>
   <dt>Checkout</dt><dd>{checkout?checkoutLabel(checkout.run):"Repository root"}{git?.branch?" · "+git.branch:""}</dd>
   <dt>Type</dt><dd>{imageURL?file?.value?.image_mime:languageLabel(languageOf(active.path))}</dd>
   {file?.value&&<><dt>Size</dt><dd>{sizeLabel(file.value.size)}{!imageURL?" · "+file.value.content.split("\n").length.toLocaleString()+" lines":""}</dd></>}
   <dt>Git</dt><dd>{changedFile?statusLabel(changedFile.status)+(changedFile.staged?" · staged":"")+(changedFile.unstaged?" · unstaged":""):git?"Unchanged":"Not read"}</dd>
   <dd className="ws-details-actions"><CopyButton value={active.path} label="Copy relative path" text="Relative path"/>{rootPath&&<CopyButton value={rootPath.replace(/\/$/,"")+"/"+active.path} label="Copy absolute path" text="Absolute path"/>}</dd>
  </dl>;

 const side=ui.side;
 return <div className="daily-view workspace-view ws-ide" style={{"--ws-left":ui.leftWidth+"px","--ws-right":ui.rightWidth+"px"} as React.CSSProperties}>
  <h1 className="ws-sr-only">Workspace</h1>
  <header className="ws-scope-bar" aria-label="Workspace controls">
   <div className="ws-scope">
    <FolderGit2 size={15}/>
    <select aria-label="Select project" value={project} onChange={e=>select({project:e.currentTarget.value,repo:"",checkout:""})}><option value="">Select project</option>{ctx.state.projects.map(p=><option value={p.id} key={p.id}>{p.name}</option>)}</select>
    <ChevronRight size={13}/>
    <select aria-label="Select repository" title={repo?.path} value={repo?.id??""} onChange={e=>select({repo:e.currentTarget.value,checkout:""})}>{!repo&&<option value="">No repository</option>}{repos.map(r=><option key={r.id} value={r.id}>{r.name}</option>)}</select>
    {repo&&<><ChevronRight size={13}/><span className="ws-selected-checkout" title={rootPath}>{missingCheckout?"Checkout unavailable":checkout?checkout.run.issueKey:"Current checkout"}</span></>}
    {repo&&<small className="ws-root-path" title={rootPath}><bdi>{rootPath}</bdi></small>}
   </div>
   <div className="ws-scope-actions">{repo&&!missingCheckout&&<>
    {!checkout?<button className="ws-quiet ws-push-action" aria-label="Push from current checkout terminal" disabled={rootBusy} title={rootBusy?"An agent is working in the current checkout":"Open a fresh shell in the current checkout to review, commit and push manually"} onClick={openGitTerminal}><Upload size={14}/><span>Push via terminal</span></button>
     :<button className="ws-quiet ws-push-action" aria-label={"Open delivery for "+checkout.run.issueKey} disabled={checkout.run.active||!["IN_REVIEW","ACCEPTED"].includes(checkout.run.phase)} title={checkout.run.active?"Agent is running; delivery is unavailable":!["IN_REVIEW","ACCEPTED"].includes(checkout.run.phase)?"Delivery is available after independent review":"Open issue for Owner acceptance and delivery; no push is automatic"} onClick={()=>openIssue(checkout.run)}><Upload size={14}/><span>Delivery</span></button>}
    <button className="ws-icon-button" title="Quick open (⌘P)" aria-label="Search workspace files" aria-keyshortcuts="Meta+P Control+P" onClick={()=>setQuickOpen(true)}><Search size={15}/></button>
    <button className="ws-icon-button" title="Toggle terminal (⌘J)" aria-label="Toggle integrated terminal" aria-keyshortcuts="Meta+J Control+J" aria-pressed={terminalVisible()&&projectTerminals(project).length>0} onClick={toggleTerminal}><TerminalSquare size={15}/></button>
    <button className="ws-icon-button" title="Toggle details panel" aria-label="Toggle details panel" aria-pressed={ui.details} onClick={()=>{ui.details=!ui.details;changed()}}><PanelRight size={15}/></button>
    <CopyButton value={rootPath} label="Copy checkout path"/>
   </>}{p&&<button className="ws-icon-button" title="Manage repositories" aria-label="Manage repositories" onClick={()=>navigateProductivity({kind:"project",id:p.id,tab:"Repositories"})}><Settings2 size={15}/></button>}</div>
  </header>
  {!workspaceBrowserAvailable()&&!browseCheckouts?<Empty title="Workspace requires the desktop app" detail="File browsing, Git status and terminals are provided by the native backend."/>
  :!repo?<Empty title="No linked repositories" detail="Select a project with a linked repository, or link one in project settings."/>
  :<div className="ws-body">
   <aside className="ws-left" aria-label="Workspace sidebar">
    {!missingCheckout&&<>
    {side==="Files"?<Explorer target={target} state={state} rootLabel={rootLabel} rootPath={rootPath} activePath={active&&active.kind!=="capture"?active.path:""} decorations={decorations} onOpen={(path,pin)=>openFile(path,false,!pin)} onReveal={revealActive}/>
     :side==="Changes"?<ChangesView status={git} loading={state.gitLoading} error={state.gitError} available={gitStatusAvailable()} activePath={active&&active.kind!=="capture"?active.path:""} captured={capturedChanges} onOpenDiff={openDiff} onOpenFile={path=>openFile(path,true)} onRefresh={()=>refreshGit()} onShowCaptured={()=>{if(checkout?.repo.files.length)openCapture(checkout);else{ui.side="Activity";changed()}}}/>
     :<ActivityView rows={rows} selected={active?.kind==="capture"?active.issue+":"+active.attempt:""} canBrowse={browseCheckouts} onSelect={openCapture} onBrowse={browse} onTerminal={c=>showTerminal(terminalTarget(c),terminalLabel(c))}/>}
    </>}
    <CheckoutList repository={repo} worktrees={checkouts} selected={ui.checkout} rootGit={rootGit} rootBusy={rootBusy} canBrowse={browseCheckouts} onSelect={key=>select({checkout:key})} onReview={reviewCheckout}/>
    {!missingCheckout&&<nav className="ws-side-tabs" role="tablist" aria-label="Workspace views">{(["Files","Changes","Activity"] as const).map(name=><button key={name} role="tab" title={name} aria-label={name} aria-selected={side===name} onClick={()=>{ui.side=name;changed()}}>
     {name==="Files"?<Folder size={14}/>:name==="Changes"?<GitCompare size={14}/>:<History size={14}/>}<span>{name}</span>{sideCounts[name]>0&&<small>{sideCounts[name]}</small>}</button>)}</nav>}
   </aside>
   <Splitter label="Resize sidebar" value={ui.leftWidth} min={180} max={480} onChange={v=>{ui.leftWidth=v;changed()}}/>
   <section className="ws-center" aria-label="Editor">
    {missingCheckout?<Empty title="Checkout no longer available" detail="Select Current checkout or an available issue worktree to continue."/>:<><div className="ws-editor-area">
     {state.tabs.length>0&&<div className="ws-editor-tabs"><div className="ws-tabbar" role="tablist" aria-label="Open editors">{state.tabs.map(tab=>{const id=tabId(tab);const name=tab.kind==="capture"?tab.title:tab.path.slice(tab.path.lastIndexOf("/")+1);return <div key={id} className="ws-tab" data-active={id===state.active} data-kind={tab.kind} data-preview={state.preview===id}>
      <button role="tab" aria-selected={id===state.active} title={tab.kind==="capture"?"Captured changes · "+tab.title:tab.path+(state.preview===id?" · Preview (double-click to keep)":"")} onClick={()=>{state.active=id;changed()}} onDoubleClick={()=>pinTab(state,id)}
       onAuxClick={e=>{if(e.button===1)close(id)}}>{tab.kind==="capture"?<History size={13}/>:tab.kind==="diff"?<GitCompare size={13}/>:<FileIcon path={tab.path} size={13}/>}<span>{name}</span>{tab.kind==="diff"&&<small>diff</small>}</button>
      <button className="ws-tab-close" aria-label={"Close "+name} title="Close (⌘W)" onClick={()=>close(id)}><X size={12}/></button></div>})}</div><button className="ws-icon-button ws-close-all" title="Close all editor tabs" aria-label="Close all editor tabs" onClick={closeAll}><ListX size={15}/></button></div>}
     {(breadcrumbs||toolbar)&&<div className="ws-editor-bar">{breadcrumbs}{toolbar}</div>}
     <div className="ws-editor-content">{content}</div>
     {active?.kind==="file"&&file?.value&&<div className="ws-editor-foot"><small>{!imageURL&&cursor?"Ln "+cursor.line+", Col "+cursor.column+(cursor.selected?" ("+cursor.selected+" selected)":""):""}</small><small>{imageURL?file.value.image_mime:languageLabel(languageOf(active.path))}</small><small>{sizeLabel(file.value.size)}</small><small>Read-only</small></div>}
    </div>
    <TerminalDock project={project} height={ui.terminalHeight} onResize={h=>{ui.terminalHeight=h;changed()}} onNew={()=>openTerminal(terminalTarget(checkout),terminalLabel(checkout))}/></>}
   </section>
   {ui.details&&!missingCheckout&&<><Splitter label="Resize details panel" value={ui.rightWidth} min={200} max={480} invert onChange={v=>{ui.rightWidth=v;changed()}}/>
    <aside className="ws-right" aria-label="Details"><div className="ws-pane-head"><strong>Details</strong><button className="ws-icon-button" aria-label="Close details panel" title="Close" onClick={()=>{ui.details=false;changed()}}><X size={14}/></button></div>{details}</aside></>}
  </div>}
  {repo&&!missingCheckout&&quickOpen&&<WorkspaceFileSearch target={target} label={rootLabel} onSelect={path=>{setQuickOpen(false);openFile(path,true)}} onClose={()=>setQuickOpen(false)}/>}
 </div>;
}
