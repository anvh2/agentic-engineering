import {useEffect,useMemo,useRef,useState} from "react";
import {Search,X} from "lucide-react";
import {indexCheckoutFiles,targetKey,type WorkspaceFileIndex,type WorkspaceTarget} from "../services/workspace-browser";
import {FileIcon} from "./workspace-files";

function score(path:string,query:string){
 const lower=path.toLowerCase(),file=lower.slice(lower.lastIndexOf("/")+1);
 if(!query)return 1;
 if(file===query)return 0;
 if(file.startsWith(query))return 1;
 if(file.includes(query))return 2;
 if(lower.includes(query))return 3;
 // Short fuzzy path queries (e.g. "wsterm" for workspace-terminal.ts).
 let offset=0;
 for(const c of lower){if(c===query[offset])offset++;if(offset===query.length)return 4}
 return Infinity;
}
export function rankWorkspaceFiles(paths:string[],query:string){
 const q=query.trim().toLowerCase();
 return paths.map(path=>({path,score:score(path,q)})).filter(r=>Number.isFinite(r.score)).sort((a,b)=>a.score-b.score||a.path.length-b.path.length||a.path.localeCompare(b.path)).slice(0,40).map(r=>r.path);
}
export function WorkspaceFileSearch({target,label,onSelect,onClose}:{target:WorkspaceTarget;label:string;onSelect:(path:string)=>void;onClose:()=>void}){
 const input=useRef<HTMLInputElement>(null),results=useRef<HTMLDivElement>(null);
 const [query,setQuery]=useState(""),[index,setIndex]=useState<WorkspaceFileIndex|null>(null),[error,setError]=useState(""),[selected,setSelected]=useState(0),[retry,setRetry]=useState(0);
 useEffect(()=>{const previous=document.activeElement;input.current?.focus();return()=>{if(previous instanceof HTMLElement&&previous.isConnected)previous.focus()}},[]);
 useEffect(()=>{
  let current=true;setIndex(null);setError("");
  indexCheckoutFiles(target).then(value=>{if(current)setIndex(value)},e=>{if(current)setError(e instanceof Error?e.message:String(e))});
  return()=>{current=false};
 },[targetKey(target),retry]);
 const matches=useMemo(()=>rankWorkspaceFiles(index?.paths??[],query),[index,query]);
 const active=Math.min(selected,Math.max(0,matches.length-1));
 useEffect(()=>{results.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({block:"nearest"})},[active,query]);
 return <div className="quick-backdrop ws-file-search-backdrop" onMouseDown={e=>{if(e.target===e.currentTarget)onClose()}}>
  <section className="quick-palette" role="dialog" aria-modal="true" aria-label="Search workspace files" onKeyDown={e=>{
   if(e.key==="Escape"){e.preventDefault();e.stopPropagation();onClose()}
   else if(e.key==="ArrowDown"||e.key==="ArrowUp"){e.preventDefault();if(matches.length)setSelected((active+(e.key==="ArrowDown"?1:matches.length-1))%matches.length)}
   else if(e.key==="Enter"&&matches[active]){e.preventDefault();onSelect(matches[active])}
  }}>
   <div className="quick-search"><Search size={17}/><input ref={input} aria-label="Search file by name or path" aria-controls="ws-file-results" aria-activedescendant={matches[active]?"ws-file-option-"+active:undefined} placeholder={"Search files in "+label+"…"} value={query} onChange={e=>{setQuery(e.currentTarget.value);setSelected(0)}}/><button className="ws-icon-button" aria-label="Close file search" onClick={onClose}><X size={15}/></button></div>
   <div className="quick-results" role="listbox" id="ws-file-results" ref={results}>
    {error?<div className="quick-empty"><p role="alert">{error}</p><button onClick={()=>setRetry(v=>v+1)}>Retry</button></div>:!index?<div className="quick-empty" role="status">Indexing repository files…</div>:!matches.length?<div className="quick-empty">No matching files.</div>:matches.map((path,i)=><button id={"ws-file-option-"+i} role="option" aria-selected={active===i} key={path} onMouseEnter={()=>setSelected(i)} onClick={()=>onSelect(path)}><FileIcon path={path} size={15}/><span className="ws-search-result"><strong>{path.split("/").at(-1)}</strong><small title={path}>{path}</small></span></button>)}
   </div>
   <footer><small>{index?index.paths.length.toLocaleString()+" indexed files"+(index.truncated?" · Partial index":""):"Local repository"}</small><small>↑ ↓ navigate · Enter open · Esc close</small></footer>
  </section>
 </div>;
}
