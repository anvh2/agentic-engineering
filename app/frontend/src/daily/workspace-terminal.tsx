import {useEffect,useRef,useState,useSyncExternalStore} from "react";
import {ChevronDown,Eraser,Plus,RotateCw,TerminalSquare,X} from "lucide-react";
import {Terminal} from "@xterm/xterm";
import {FitAddon} from "@xterm/addon-fit";
import {readWorkspaceTerminal,resizeWorkspaceTerminal,startWorkspaceTerminal,stopWorkspaceTerminal,writeWorkspaceTerminal,type TerminalTarget} from "../services/workspace-terminal";
import "@xterm/xterm/css/xterm.css";
import "./workspace-terminal.css";

const message=(e:unknown)=>e instanceof Error?e.message:String(e);
const dimension=(n:number,min:number,max:number)=>Math.min(max,Math.max(min,n));
const theme={background:"#141416",foreground:"#e3e3e7",cursor:"#d5d5dc",selectionBackground:"#3c424e",black:"#222226",red:"#e58b91",green:"#91c9a5",yellow:"#e4b568",blue:"#8eb6ee",magenta:"#c6a4dd",cyan:"#8bd0d3",white:"#ededf0"};

// Each session owns exactly one native PTY. Sessions live in this registry,
// not in a React component, so hiding the panel, switching files or leaving
// the Workspace page keeps the shell and its scrollback. A session ends only
// when the Owner closes it (or the shell exits); the backend closes any left
// at application shutdown. Only sessions started here are ever stopped here.
export interface TerminalSession {
 key:string;label:string;target:TerminalTarget;
 term:Terminal;fitter:FitAddon;element:HTMLDivElement;
 id:string;status:string;ended:boolean;error:string;
 started:boolean;stopped:boolean;timer?:ReturnType<typeof setTimeout>;
 lastSize:string;writes:Promise<void>;
}
const sessions:TerminalSession[]=[];
let active="";
let visible=false;
let version=0,sequence=0;
const listeners=new Set<()=>void>();
function changed(){version++;listeners.forEach(l=>l());}
const subscribe=(l:()=>void)=>{listeners.add(l);return()=>{listeners.delete(l)}};
export const terminalSessions=()=>sessions;
export const terminalVisible=()=>visible;
export function setTerminalVisible(next:boolean){if(visible!==next){visible=next;changed();}}
export function useTerminals(){useSyncExternalStore(subscribe,()=>version);return {sessions,active:sessions.find(s=>s.key===active),visible};}
const sameTarget=(a:TerminalTarget,b:TerminalTarget)=>a.project===b.project&&a.repo===b.repo&&a.issue===b.issue&&a.attempt===b.attempt;

function dimensions(s:TerminalSession){return {cols:dimension(s.term.cols||80,2,500),rows:dimension(s.term.rows||24,2,300)}}
function fit(s:TerminalSession){
 if(s.element.isConnected&&s.element.clientWidth>0&&s.element.clientHeight>0){try{s.fitter.fit()}catch{/* keep the last usable size */}}
 const {cols,rows}=dimensions(s),next=cols+":"+rows;
 if(s.id&&!s.stopped&&!s.ended&&s.lastSize!==next){s.lastSize=next;void resizeWorkspaceTerminal(s.id,cols,rows).catch(e=>{s.error=message(e);changed()})}
}
function fail(s:TerminalSession,e:unknown){s.error=message(e);s.status="Terminal unavailable";s.ended=true;void stopNative(s);changed();}
async function stopNative(s:TerminalSession){if(s.id&&!s.stopped){s.stopped=true;try{await stopWorkspaceTerminal(s.id)}catch{/* already gone */}}}
async function poll(s:TerminalSession){
 if(s.stopped||s.ended||!s.id)return;
 try{
  const chunk=await readWorkspaceTerminal(s.id);
  if(s.stopped)return;
  if(chunk.truncated)s.term.write("\r\n[Earlier terminal output was truncated.]\r\n");
  if(chunk.data)s.term.write(Uint8Array.from(atob(chunk.data),c=>c.charCodeAt(0)));
  if(chunk.ended){s.ended=true;s.term.write("\r\n[Shell exited: "+chunk.exit_code+"]\r\n");s.status="Exited ("+chunk.exit_code+")";changed();return}
  const foreground=visible&&active===s.key&&s.element.isConnected;
  s.timer=setTimeout(()=>void poll(s),foreground?90:700);
 }catch(e){fail(s,e)}
}
function start(s:TerminalSession){
 if(s.started)return;
 s.started=true;
 fit(s);
 const {cols,rows}=dimensions(s);
 void startWorkspaceTerminal(s.target,cols,rows).then(id=>{
  s.id=id;
  if(s.stopped){void stopWorkspaceTerminal(id).catch(()=>{});return}
  s.status="Shell";fit(s);if(visible&&active===s.key)s.term.focus();changed();void poll(s);
 },e=>fail(s,e));
}

/** Opens a new shell in target and shows it. */
export function openTerminal(target:TerminalTarget,label:string):TerminalSession{
 const term=new Terminal({fontFamily:"ui-monospace, SFMono-Regular, Menlo, monospace",fontSize:12,scrollback:3000,cursorBlink:true,convertEol:false,theme});
 const fitter=new FitAddon();
 const element=document.createElement("div");
 element.className="ws-terminal-surface";
 const s:TerminalSession={key:"t"+(++sequence),label,target,term,fitter,element,id:"",status:"Starting shell…",ended:false,error:"",started:false,stopped:false,lastSize:"",writes:Promise.resolve()};
 term.loadAddon(fitter);
 term.open(element);
 term.onData(data=>{
  if(s.stopped||s.ended||!s.id)return;
  // Preserve keystroke order and bound each write. Slice by code point so a
  // multi-byte character is never split.
  const chars=Array.from(data);
  for(let i=0;i<chars.length;i+=12000){
   const part=chars.slice(i,i+12000).join("");
   s.writes=s.writes.then(async()=>{if(!s.stopped&&!s.ended)await writeWorkspaceTerminal(s.id,part)}).catch(e=>{s.error=message(e);changed()});
  }
 });
 sessions.push(s);active=s.key;visible=true;changed();
 return s;
}
/** Shows the latest shell for target, opening one when none is running. */
export function showTerminal(target:TerminalTarget,label:string){
 const existing=[...sessions].reverse().find(s=>sameTarget(s.target,target)&&!s.ended);
 if(existing){active=existing.key;visible=true;changed();return existing}
 return openTerminal(target,label);
}
export function selectTerminal(key:string){if(sessions.some(s=>s.key===key)){active=key;visible=true;changed();}}
export async function closeTerminal(key:string){
 const index=sessions.findIndex(s=>s.key===key);
 if(index<0)return;
 const [s]=sessions.splice(index,1);
 if(s.timer!==undefined)clearTimeout(s.timer);
 if(active===key)active=sessions[Math.min(index,sessions.length-1)]?.key??"";
 if(!sessions.length)visible=false;
 changed();
 s.term.dispose();
 await stopNative(s);
}
async function restart(s:TerminalSession){await closeTerminal(s.key);openTerminal(s.target,s.label);}

/** Sessions of one project; shells of other projects stay running but hidden. */
export const projectTerminals=(project:string)=>sessions.filter(s=>s.target.project===project);

export function TerminalDock({project,height,onResize,onNew}:{project:string;height:number;onResize:(h:number)=>void;onNew:()=>void}){
 const {active:selected,visible:shown}=useTerminals();
 const list=projectTerminals(project);
 const current=selected&&selected.target.project===project?selected:list.at(-1);
 useEffect(()=>{if(current&&current.key!==active){active=current.key;changed()}},[current?.key]);
 const host=useRef<HTMLDivElement>(null),panel=useRef<HTMLElement>(null);
 const [,force]=useState(0);
 // Attach the active session's surface; detaching never disposes it.
 useEffect(()=>{
  const node=host.current;
  if(!node||!current)return;
  if(current.element.parentElement!==node){node.replaceChildren(current.element)}
  if(shown){start(current);fit(current);current.term.focus()}
  return()=>{if(current.element.parentElement===node)node.removeChild(current.element)};
 },[current?.key,shown]);
 useEffect(()=>{
  const node=host.current;
  if(!node||typeof ResizeObserver==="undefined")return;
  const observer=new ResizeObserver(()=>{const s=sessions.find(x=>x.key===active);if(s&&visible)fit(s)});
  observer.observe(node);
  return()=>observer.disconnect();
 },[]);
 useEffect(()=>{const t=setInterval(()=>force(v=>v+1),1000);return()=>clearInterval(t)},[]);
 if(!list.length)return null;
 const resize=(next:number)=>onResize(dimension(next,120,Math.max(180,window.innerHeight*.7)));
 return <section ref={panel} className="ws-terminal-panel" hidden={!shown} style={{height}} aria-label="Integrated terminal">
  <div className="ws-terminal-resizer" role="separator" aria-label="Resize terminal" aria-orientation="horizontal" tabIndex={0}
   onKeyDown={e=>{if(e.key==="ArrowUp"||e.key==="ArrowDown"){e.preventDefault();resize((panel.current?.offsetHeight||height)+(e.key==="ArrowUp"?24:-24))}}}
   onPointerDown={e=>{const startY=e.clientY,startHeight=panel.current?.offsetHeight||height;const el=e.currentTarget;el.setPointerCapture(e.pointerId);el.onpointermove=event=>resize(startHeight+startY-event.clientY);el.onpointerup=el.onpointercancel=()=>{el.onpointermove=null;el.onpointerup=null;el.onpointercancel=null}}}/>
  <header className="ws-terminal-header">
   <div className="ws-terminal-tabs" role="tablist" aria-label="Terminal sessions">
    {list.map(s=><div key={s.key} className="ws-terminal-tab" data-active={s.key===current?.key}>
     <button role="tab" aria-selected={s.key===current?.key} title={s.target.path} onClick={()=>selectTerminal(s.key)}><TerminalSquare size={13}/><span>{s.label}</span>{s.ended&&<small>exited</small>}</button>
     <button className="ws-icon-button" aria-label={"Close terminal "+s.label} title="Close shell" onClick={()=>void closeTerminal(s.key)}><X size={12}/></button>
    </div>)}
   </div>
   <button className="ws-icon-button" title="New terminal in the selected checkout" aria-label="New terminal" onClick={onNew}><Plus size={14}/></button>
   {current&&<small className="ws-terminal-path" title={current.target.path}><bdi>{current.target.path}</bdi></small>}
   {current&&<small role="status">{current.status}</small>}
   {current?.ended&&<button className="ws-icon-button" title="Start a new shell" aria-label="Start a new shell" onClick={()=>void restart(current)}><RotateCw size={14}/></button>}
   {current&&<button className="ws-icon-button" title="Clear terminal" aria-label="Clear terminal" onClick={()=>{current.term.clear?.();current.term.focus()}}><Eraser size={14}/></button>}
   <button className="ws-icon-button" title="Hide terminal (⌘J)" aria-label="Hide terminal" onClick={()=>setTerminalVisible(false)}><ChevronDown size={15}/></button>
   {current&&<button className="ws-icon-button" title="Close shell" aria-label="Close terminal" onClick={()=>void closeTerminal(current.key)}><X size={15}/></button>}
  </header>
  {current?.error&&<p className="ws-terminal-error daily-error" role="alert">{current.error}</p>}
  <div className="ws-terminal-host" ref={host}/>
 </section>;
}

/** Test hook: end every session started here. */
export async function closeAllTerminals(){for(const s of [...sessions])await closeTerminal(s.key);}
