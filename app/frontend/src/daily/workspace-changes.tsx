import {ArrowDown,ArrowUp,FileCode2,GitBranch,History,RefreshCw} from "lucide-react";
import type {ChangedFile,WorkspaceGitStatus} from "../services/workspace-browser";
import {FileIcon,statusLabel,statusLetter} from "./workspace-files";

// Live working-tree changes of the selected checkout, read with Git (never
// written). Captured review evidence of agent attempts stays in Activity.
export function ChangesView({status,loading,error,available,activePath,captured,onOpenDiff,onOpenFile,onRefresh,onShowCaptured}:{
 status?:WorkspaceGitStatus;loading:boolean;error:string;available:boolean;activePath:string;captured:number;
 onOpenDiff:(file:ChangedFile)=>void;onOpenFile:(path:string)=>void;onRefresh:()=>void;onShowCaptured:()=>void;
}){
 const time=status?.inspected_at?new Date(status.inspected_at).toLocaleTimeString():"";
 const files=status?.files??[];
 return <section className="ws-changes" aria-label="Git changes">
  <div className="ws-pane-head"><strong>Changes</strong>{files.length>0&&<small className="ws-count">{files.length}</small>}
   <button className="ws-icon-button" title="Refresh Git status" aria-label="Refresh Git status" disabled={!available||loading} onClick={onRefresh}><RefreshCw size={14} className={loading?"ws-spin":undefined}/></button>
  </div>
  {!available?<div className="ws-inline"><small>Live Git status requires the updated desktop build. Captured agent changes remain in Activity.</small></div>
   :error?<div className="ws-inline"><p role="alert" className="daily-error">{error}</p><button onClick={onRefresh}>Retry</button></div>
   :!status?<small className="ws-inline" role="status">Reading Git status…</small>
   :<>
    <div className="ws-branch" title={status.upstream?"Tracking "+status.upstream:"No upstream branch"}>
     <GitBranch size={13}/><span className="ws-mono">{status.detached?"detached at "+status.head.slice(0,8):status.branch||"no branch"}</span>
     {status.ahead>0&&<small title="Commits ahead of upstream"><ArrowUp size={11}/>{status.ahead}</small>}
     {status.behind>0&&<small title="Commits behind upstream"><ArrowDown size={11}/>{status.behind}</small>}
    </div>
    {!files.length?<div className="ws-empty compact"><strong>Working tree clean</strong><small>No uncommitted changes{status.hidden?"; "+status.hidden+" excluded path"+(status.hidden===1?"":"s")+" changed":""}.</small></div>:
     <ul className="ws-change-list" aria-label="Changed files">{files.map(file=>{
      const name=file.path.slice(file.path.lastIndexOf("/")+1),dir=file.path.slice(0,file.path.lastIndexOf("/")+1);
      return <li key={file.path}><button className={"ws-change-row"+(file.path===activePath?" active":"")} title={(file.original?file.original+" → ":"")+file.path+" · "+statusLabel(file.status)+(file.staged&&file.unstaged?" (staged and unstaged)":file.staged?" (staged)":"")}
       onClick={()=>onOpenDiff(file)} aria-label={"Show changes in "+file.path}>
       <FileIcon path={file.path}/><span className="ws-change-name">{name}</span><small className="ws-change-dir"><bdi>{dir}</bdi></small>
       <span className={"ws-git-mark s-"+statusLetter(file.status)} aria-label={statusLabel(file.status)}>{statusLetter(file.status)}</span>
      </button>{file.status!=="DELETED"&&<button className="ws-icon-button ws-row-action" title="Open file" aria-label={"Open "+file.path} onClick={()=>onOpenFile(file.path)}><FileCode2 size={13}/></button>}</li>;
     })}</ul>}
    {status.truncated&&<small className="ws-tree-note">Only the first 2,000 changed files are listed.</small>}
    {files.length>0&&status.hidden>0&&<small className="ws-tree-note">{status.hidden} excluded path{status.hidden===1?"":"s"} (credentials, dependencies or dot-files) also changed.</small>}
   </>}
  <footer className="ws-pane-foot">
   <small title="Status is read with GIT_OPTIONAL_LOCKS=0 and never writes to the checkout.">{time?"Read-only Git status · "+time:"Read-only Git status"}</small>
   {captured>0&&<button className="ws-quiet" onClick={onShowCaptured}><History size={13}/>{captured} captured</button>}
  </footer>
 </section>;
}
