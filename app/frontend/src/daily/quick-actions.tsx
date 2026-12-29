import {useEffect,useLayoutEffect,useMemo,useRef,useState} from "react";
import {createRoot,type Root} from "react-dom/client";
import {flushSync} from "react-dom";
import {ArrowRight,Search,Command} from "lucide-react";
import type {ViewContext} from "../view-context";
import {issues,enumLabel} from "../services/work-board";
import {profiles} from "../services/agent-chat";
import {objectivesOf,stageLabel} from "../services/objectives";
import {navigateProductivity,visibleProductivityPages,type ProductivityTarget} from "./navigation";
import "./productivity.css";

interface Action {key:string;label:string;detail:string;group:string;target:ProductivityTarget}
const labels:Record<string,string>={Sessions:"Executions","Engineering DNA":"Engineering DNA & skills",Team:"Agents"};
function actions(ctx:ViewContext):Action[]{
 const project=(id:string)=>ctx.getProject(id)?.name||"Unknown project";
 const preferred=["Overview","Workspace","Pull Requests"];
 const selected=ctx.getProject(ctx.nav.projectFilter);
 // The broad project scope has no implicit default: choose an explicitly
 // named project action. In a selected project, the single action inherits it.
 const createActions:Action[]=(selected?[selected]:ctx.state.projects).map(p=>({
  key:"create-issue:"+p.id,label:selected?"Create issue":"Create issue · "+p.name,
  detail:"New issue in "+p.name,group:"Actions",target:{kind:"new-issue",project:p.id,status:"TODO"},
 }));
 const pages=[...visibleProductivityPages].sort((a,b)=>(preferred.indexOf(a)<0?100:preferred.indexOf(a))-(preferred.indexOf(b)<0?100:preferred.indexOf(b)));
 return [
  ...createActions,
  ...pages.map(page=>({key:"page:"+page,label:labels[page]||page,detail:"Open page",group:"Pages",target:{kind:"page" as const,page}})),
  ...ctx.state.projects.map(p=>({key:"project:"+p.id,label:p.name,detail:p.issuePrefix||"Project settings",group:"Projects",target:{kind:"project" as const,id:p.id}})),
  ...ctx.state.projects.flatMap(p=>objectivesOf(p.id).map(o=>({key:"objective:"+o.id,label:o.key+" · "+o.title,detail:p.name+" · "+stageLabel(o.stage),group:"Objectives",target:{kind:"objective" as const,id:String(o.id),project:p.id}}))),
  ...issues().map(i=>({key:"issue:"+i.id,label:i.issueKey+" · "+i.title,detail:project(i.project)+" · "+enumLabel(i.status),group:"Issues",target:{kind:"issue" as const,id:i.id,project:i.project}})),
  ...profiles(ctx.state).map(a=>({key:"agent:"+a.id,label:a.name,detail:a.role+" · "+a.harness,group:"Agents",target:{kind:"agent" as const,id:a.id}})),
 ];
}
function Palette({ctx,onClose}:{ctx:ViewContext;onClose:(restore:boolean)=>void}){
 const [query,setQuery]=useState(""),[active,setActive]=useState(0);
 const input=useRef<HTMLInputElement>(null),list=useRef<HTMLDivElement>(null);
 const all=useMemo(()=>actions(ctx),[ctx]);
 const words=query.toLowerCase().trim().split(/\s+/).filter(Boolean);
 const matching=all.filter(a=>words.every(w=>(a.label+" "+a.detail+" "+a.group).toLowerCase().includes(w)));
 const shown=matching.slice(0,50),index=Math.min(active,Math.max(0,shown.length-1));
 const pick=(a?:Action)=>{if(!a)return;onClose(false);navigateProductivity(a.target)};
 useLayoutEffect(()=>{input.current?.focus()},[]);
 useEffect(()=>{list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({block:"nearest"})},[index]);
 return <div className="quick-backdrop" onMouseDown={e=>{if(e.target===e.currentTarget)onClose(true)}}>
  <section className="quick-palette" role="dialog" aria-modal="true" aria-label="Global quick actions"
    onKeyDown={e=>{
     if(e.key==="Escape"){e.preventDefault();e.stopPropagation();onClose(true)}
     else if(e.key==="ArrowDown"||e.key==="ArrowUp"){e.preventDefault();setActive(Math.max(0,Math.min(shown.length-1,index+(e.key==="ArrowDown"?1:-1))))}
     else if(e.key==="Enter"&&e.target===input.current&&!e.nativeEvent.isComposing){e.preventDefault();pick(shown[index])}
     else if(e.key==="Tab"){e.preventDefault();input.current?.focus()}
    }}>
   <div className="quick-search"><Search size={16}/><input ref={input} value={query} onChange={e=>{setQuery(e.currentTarget.value);setActive(0)}} placeholder="Search or create an issue…" aria-label="Search quick actions" role="combobox" aria-autocomplete="list" aria-expanded="true" aria-controls="quick-results" aria-activedescendant={shown.length?"quick-option-"+index:undefined}/><button onClick={()=>onClose(true)} aria-label="Close quick actions">Esc</button></div>
   <div ref={list} id="quick-results" role="listbox" aria-label="Matching actions" className="quick-results">
   {shown.length?shown.map((a,i)=><button key={a.key} id={"quick-option-"+i} role="option" aria-selected={index===i} tabIndex={-1} onMouseEnter={()=>setActive(i)} onClick={()=>pick(a)}>
    <span className="daily-grow"><span>{a.label}</span><small>{a.detail}</small></span><small>{a.group}</small><ArrowRight size={13}/>
   </button>):<div className="quick-empty">No matching actions</div>}
   </div>
   <footer><small>{matching.length>shown.length?"Showing first "+shown.length+" of "+matching.length+" results":matching.length+" results"} · ↑↓ Navigate · Enter Open</small><small><Command size={11}/> K</small></footer>
  </section>
 </div>
}
let overlay:Root|undefined,host:HTMLDivElement|undefined,previous:HTMLElement|undefined;
export function closeQuickActions(restore=true){
 const target=previous;previous=undefined;
 const current=overlay;overlay=undefined;
 // Unmount outside the React input event that requested closing.
 if(host){host.hidden=true;host.remove();host=undefined}
 if(current)queueMicrotask(()=>current.unmount());
 if(restore&&target?.isConnected)target.focus({preventScroll:true});
}
export function openQuickActions(ctx:ViewContext,root:HTMLElement){
 if(overlay){closeQuickActions();return}
 // Do not interrupt an existing confirmation, issue composer or dialog.
 if(ctx.nav.modal||root.querySelector('[role="dialog"][aria-modal="true"]'))return;
 previous=document.activeElement instanceof HTMLElement?document.activeElement:undefined;
 host=document.createElement("div");host.id="quick-actions-root";document.body.append(host);
 overlay=createRoot(host);
 flushSync(()=>overlay!.render(<Palette ctx={ctx} onClose={closeQuickActions}/>));
}
export function installQuickActions(ctx:ViewContext,root:HTMLElement){
 window.addEventListener("keydown",e=>{
  if(e.defaultPrevented||e.repeat||e.isComposing||e.altKey||e.shiftKey||!(e.metaKey||e.ctrlKey)||e.key.toLowerCase()!=="k")return;
  if(e.ctrlKey&&!e.metaKey&&e.target instanceof Element&&e.target.closest(".ws-terminal-panel"))return; // Ctrl+K is the shell's kill-line
  if(!overlay&&(ctx.nav.modal||root.querySelector('[role="dialog"][aria-modal="true"]')))return;
  e.preventDefault();openQuickActions(ctx,root);
 });
}

