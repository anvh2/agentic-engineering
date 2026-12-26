import {useEffect,useRef,useState} from "react";
import {ChevronDown,ChevronRight,ChevronsDownUp,GitCompare,RefreshCw} from "lucide-react";
import {listCheckoutFiles,targetKey,type WorkspaceTarget} from "../services/workspace-browser";
import {changed,type CheckoutState} from "../services/workspace-store";
import {ClipboardSetText} from "../wailsjs/runtime/runtime";
import {FileIcon,sizeLabel,statusLetter} from "./workspace-files";

const message=(e:unknown)=>e instanceof Error?e.message:String(e);
const loading=new Set<string>();
const byPath=(path:string)=>'[data-path="'+path.replace(/["\\]/g,"\\$&")+'"]';

/** Reads one folder into the checkout's listing cache, once at a time. */
export function loadFolder(target:WorkspaceTarget,state:CheckoutState,path:string,force=false){
 const key=targetKey(target)+"|"+path;
 if(loading.has(key)||(!force&&(state.listings.has(path)||state.listingErrors.has(path))))return;
 loading.add(key);
 listCheckoutFiles(target,path).then(listing=>{state.listings.set(path,listing);state.listingErrors.delete(path)},error=>state.listingErrors.set(path,message(error)))
  .finally(()=>{loading.delete(key);changed()});
}
export function refreshFolders(target:WorkspaceTarget,state:CheckoutState){
 const open=[...state.expanded];
 state.listings.clear();state.listingErrors.clear();changed();
 for(const path of open)loadFolder(target,state,path,true);
}

interface Row {path:string;name:string;directory:boolean;size:number;depth:number}
function visibleRows(state:CheckoutState):Row[]{
 const rows:Row[]=[];
 const walk=(path:string,depth:number)=>{
  for(const entry of state.listings.get(path)?.entries??[]){
   rows.push({path:entry.path,name:entry.name,directory:entry.directory,size:entry.size,depth});
   if(entry.directory&&state.expanded.has(entry.path))walk(entry.path,depth+1);
  }
 };
 walk("",0);
 return rows;
}

type Menu={x:number;y:number;row:Row};
export function Explorer({target,state,rootLabel,rootPath,activePath,decorations,expanded,selected,onOpen,onToggle,onReview,onRefresh}:{
 target:WorkspaceTarget;state:CheckoutState;rootLabel:string;rootPath:string;activePath:string;
 decorations:Map<string,string>;expanded:boolean;selected:boolean;onOpen:(path:string,pin?:boolean)=>void;onToggle:()=>void;onReview:()=>void;onRefresh:()=>void;
}){
 const tree=useRef<HTMLDivElement>(null);
 const [menu,setMenu]=useState<Menu|null>(null),[copied,setCopied]=useState("");
 useEffect(()=>{if(expanded)for(const path of state.expanded)loadFolder(target,state,path)},[targetKey(target),state,state.expanded.size,expanded]);
 useEffect(()=>{if(!copied)return;const t=setTimeout(()=>setCopied(""),1600);return()=>clearTimeout(t)},[copied]);
 useEffect(()=>{tree.current?.querySelector<HTMLElement>(byPath(state.focused))?.scrollIntoView?.({block:"nearest"})},[state.focused,rootPath,expanded,state.listings.size]);
 useEffect(()=>{
  if(!menu)return;
  const close=(e:Event)=>{if(!(e.target instanceof Element&&e.target.closest(".ws-context-menu")))setMenu(null)};
  const key=(e:KeyboardEvent)=>{if(e.key==="Escape")setMenu(null)};
  window.addEventListener("pointerdown",close,true);window.addEventListener("keydown",key,true);
  return()=>{window.removeEventListener("pointerdown",close,true);window.removeEventListener("keydown",key,true)};
 },[menu]);
 const rows=visibleRows(state);
 const toggle=(row:Row,open=!state.expanded.has(row.path))=>{
  if(open){state.expanded.add(row.path);loadFolder(target,state,row.path)}else state.expanded.delete(row.path);
  state.focused=row.path;changed();
 };
 const activate=(row:Row,pin=false)=>row.directory?toggle(row):(state.focused=row.path,onOpen(row.path,pin));
 const focusRow=(path:string)=>{state.focused=path;changed();requestAnimationFrame(()=>tree.current?.querySelector<HTMLElement>(byPath(path))?.focus())};
 const copy=async(value:string,label:string)=>{setMenu(null);try{if("runtime" in window&&typeof (window.runtime as {ClipboardSetText?:unknown})?.ClipboardSetText==="function"){if(!await ClipboardSetText(value))throw Error("Clipboard refused")}else await navigator.clipboard.writeText(value);setCopied(label+" copied")}catch{setCopied("Copy failed")}};
 const onKey=(e:React.KeyboardEvent)=>{
  const index=rows.findIndex(r=>r.path===state.focused),row=rows[index];
  if(!rows.length)return;
  const go=(i:number)=>{e.preventDefault();focusRow(rows[Math.max(0,Math.min(rows.length-1,i))].path)};
  switch(e.key){
   case "ArrowDown":return go(index+1);
   case "ArrowUp":return go(index<0?0:index-1);
   case "Home":return go(0);
   case "End":return go(rows.length-1);
   case "ArrowRight":if(row?.directory){e.preventDefault();if(!state.expanded.has(row.path))toggle(row,true);else go(index+1)}return;
   case "ArrowLeft":if(row){e.preventDefault();if(row.directory&&state.expanded.has(row.path))toggle(row,false);else{const parent=row.path.split("/").slice(0,-1).join("/");if(parent)focusRow(parent)}}return;
   case "Enter":case " ":if(row){e.preventDefault();activate(row,true)}return;
   case "ContextMenu":if(row){e.preventDefault();const box=(e.target as HTMLElement).getBoundingClientRect();setMenu({x:box.left+24,y:box.bottom,row})}return;
  }
 };
 const rootError=state.listingErrors.get("");
 const rootListing=state.listings.get("");
 const absolute=(path:string)=>rootPath?rootPath.replace(/\/$/,"")+"/"+path:"";
 return <section className="ws-explorer" aria-label={"Explorer: "+rootLabel} data-selected={selected}>
  <div className="ws-pane-head"><button className="ws-repo-toggle" title={rootPath||rootLabel} aria-expanded={expanded} onClick={onToggle}>{expanded?<ChevronDown size={13}/>:<ChevronRight size={13}/>}<strong>{rootLabel}</strong></button>
   <button className="ws-icon-button" title="Review diff" aria-label={"Review diff: "+rootLabel} onClick={onReview}><GitCompare size={14}/></button>
   <button className="ws-icon-button" title="Collapse folders" aria-label="Collapse all folders" disabled={!expanded} onClick={()=>{state.expanded=new Set([""]);changed()}}><ChevronsDownUp size={14}/></button>
   <button className="ws-icon-button" title="Refresh" aria-label="Refresh files" disabled={!expanded} onClick={()=>{refreshFolders(target,state);onRefresh()}}><RefreshCw size={14}/></button>
  </div>
  {copied&&<small className="ws-toast" role="status">{copied}</small>}
  {expanded&&<div className="ws-tree" ref={tree} role="tree" aria-label={"Files in "+rootLabel} onKeyDown={onKey}>
   {rootError?<div className="ws-inline"><p role="alert" className="daily-error">{rootError}</p><button onClick={()=>refreshFolders(target,state)}>Retry</button></div>
    :!rootListing?<small className="ws-inline" role="status">Reading folder…</small>
    :!rows.length?<small className="ws-inline">No browsable files in this checkout.</small>
    :rows.map(row=>{
     const open=row.directory&&state.expanded.has(row.path),error=state.listingErrors.get(row.path),pending=open&&!state.listings.has(row.path)&&!error;
     const mark=decorations.get(row.path);
     return [<div key={row.path} role="treeitem" data-path={row.path} aria-level={row.depth+1} aria-expanded={row.directory?open:undefined} aria-selected={row.path===activePath}
      aria-label={row.name} tabIndex={row.path===(state.focused||rows[0].path)?0:-1} title={row.path+(row.directory?"":" · "+sizeLabel(row.size))}
      className={"ws-tree-row"+(row.path===activePath?" active":"")+(row.path===state.focused?" focused":"")} style={{paddingLeft:6+row.depth*12}}
      onClick={()=>activate(row)} onDoubleClick={()=>{if(!row.directory)activate(row,true)}} onFocus={()=>{if(state.focused!==row.path){state.focused=row.path}}}
      onContextMenu={e=>{e.preventDefault();setMenu({x:e.clientX,y:e.clientY,row})}}>
      <span className="ws-twisty" aria-hidden="true">{row.directory?(open?<ChevronDown size={13}/>:<ChevronRight size={13}/>):null}</span>
      <FileIcon path={row.path} directory={row.directory} open={open}/>
      <span className="ws-tree-name">{row.name}</span>
      {mark&&<span className={"ws-git-mark s-"+mark} title={mark==="•"?"Contains changes":"Git status "+mark}>{mark}</span>}
     </div>,
     pending?<small key={row.path+"#loading"} className="ws-tree-note" style={{paddingLeft:30+row.depth*12}} role="status">Loading…</small>:null,
     error?<small key={row.path+"#error"} className="ws-tree-note daily-error" style={{paddingLeft:30+row.depth*12}} role="alert">{error}</small>:null,
     open&&state.listings.get(row.path)?.truncated?<small key={row.path+"#trunc"} className="ws-tree-note" style={{paddingLeft:30+row.depth*12}}>Showing the first 500 entries.</small>:null];
    })}
   {rootListing?.truncated&&<small className="ws-tree-note">Showing the first 500 entries.</small>}
  </div>}
  {expanded&&menu&&<div className="ws-context-menu" role="menu" style={{left:menu.x,top:menu.y}}>
   {!menu.row.directory&&<button role="menuitem" onClick={()=>{setMenu(null);onOpen(menu.row.path,true)}}>Open</button>}
   <button role="menuitem" onClick={()=>void copy(menu.row.path,"Relative path")}>Copy relative path</button>
   {rootPath&&<button role="menuitem" onClick={()=>void copy(absolute(menu.row.path),"Absolute path")}>Copy absolute path</button>}
  </div>}
 </section>;
}

/** Git letters per path, plus a dot on each folder that contains a change. */
export function gitDecorations(files:{path:string;status:string}[]|undefined):Map<string,string>{
 const marks=new Map<string,string>();
 for(const file of files??[]){
  marks.set(file.path,statusLetter(file.status));
  const parts=file.path.split("/");
  for(let i=1;i<parts.length;i++){const folder=parts.slice(0,i).join("/");if(!marks.has(folder))marks.set(folder,"•")}
 }
 return marks;
}
