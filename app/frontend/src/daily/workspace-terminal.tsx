import {useEffect,useRef,useState} from "react";
import {ChevronDown,RotateCw,TerminalSquare,X} from "lucide-react";
import {Terminal} from "@xterm/xterm";
import {FitAddon} from "@xterm/addon-fit";
import {readWorkspaceTerminal,resizeWorkspaceTerminal,startWorkspaceTerminal,stopWorkspaceTerminal,writeWorkspaceTerminal,type TerminalTarget} from "../services/workspace-terminal";
import "@xterm/xterm/css/xterm.css";
import "./workspace-terminal.css";

const message=(e:unknown)=>e instanceof Error?e.message:String(e);
const dimension=(n:number,min:number,max:number)=>Math.min(max,Math.max(min,n));

// The terminal has exactly one PTY owner. Closing the panel or navigating
// away disposes the emulator and stops the native session (including a start
// that resolves after unmount). Hiding it keeps the current session.
export function WorkspaceTerminal({target,visible,onHide,onClose}:{target:TerminalTarget;visible:boolean;onHide:()=>void;onClose:()=>void}){
 const host=useRef<HTMLDivElement>(null),panel=useRef<HTMLElement>(null);
 const api=useRef<{id:string;fit:()=>void;focus:()=>void}|null>(null);
 const visibleRef=useRef(visible);visibleRef.current=visible;
 const [height,setHeight]=useState<number|undefined>(),[generation,restart]=useState(0);
 const [status,setStatus]=useState("Starting shell…"),[ended,setEnded]=useState(false),[error,setError]=useState("");
 useEffect(()=>{
  if(!host.current)return;
  let disposed=false,id="",timer:ReturnType<typeof setTimeout>|undefined,observer:ResizeObserver|undefined;
  let input:{dispose():void}|undefined,stopped=false,shellExited=false,writeQueue=Promise.resolve();
  setStatus("Starting shell…");setEnded(false);setError("");
  const term=new Terminal({fontFamily:"ui-monospace, SFMono-Regular, Menlo, monospace",fontSize:12,scrollback:3000,cursorBlink:true,convertEol:false,
   theme:{background:"#171719",foreground:"#e3e3e7",cursor:"#d5d5dc",selectionBackground:"#3c424e",black:"#222226",red:"#e58b91",green:"#91c9a5",yellow:"#e4b568",blue:"#8eb6ee",magenta:"#c6a4dd",cyan:"#8bd0d3",white:"#ededf0"}});
  const fitter=new FitAddon();
  const dimensions=()=>({cols:dimension(term.cols||80,2,500),rows:dimension(term.rows||24,2,300)});
  let lastSize="";
  const fit=()=>{
   if(disposed||!visibleRef.current||!host.current)return;
   if(host.current.clientWidth>0&&host.current.clientHeight>0){
    try{fitter.fit()}catch{/* Keep the last usable size. */}
   }
   const {cols,rows}=dimensions(),next=cols+":"+rows;
   if(id&&!stopped&&!shellExited&&lastSize!==next){lastSize=next;void resizeWorkspaceTerminal(id,cols,rows).catch(e=>{if(!disposed)setError(message(e))})}
  };
  const stop=async()=>{if(id&&!stopped){stopped=true;await stopWorkspaceTerminal(id)}};
  const fail=(e:unknown)=>{if(disposed)return;setError(message(e));setStatus("Terminal unavailable");setEnded(true);void stop().catch(()=>{})};
  const poll=async()=>{
   if(disposed||stopped||!id)return;
   try{
    const chunk=await readWorkspaceTerminal(id);
    if(disposed||stopped)return;
    if(chunk.truncated)term.write("\r\n[Earlier terminal output was truncated.]\r\n");
    if(chunk.data)term.write(Uint8Array.from(atob(chunk.data),c=>c.charCodeAt(0)));
    if(chunk.ended){shellExited=true;term.write("\r\n[Shell exited: "+chunk.exit_code+"]\r\n");setStatus("Exited ("+chunk.exit_code+")");setEnded(true);return}
    timer=setTimeout(()=>void poll(),visibleRef.current?90:700);
   }catch(e){fail(e)}
  };
  try{
   term.loadAddon(fitter);
   term.open(host.current);
   fit();
   input=term.onData(data=>{
    if(disposed||stopped||shellExited||!id)return;
    // Preserve keystroke ordering and bound the per-call paste size. Slice
    // Unicode by code point so a multi-byte character isn't split.
    const chars=Array.from(data);
    for(let i=0;i<chars.length;i+=12000){
     const part=chars.slice(i,i+12000).join("");
     writeQueue=writeQueue.then(async()=>{if(!disposed&&!stopped&&!shellExited)await writeWorkspaceTerminal(id,part)}).catch(e=>{if(!disposed)setError(message(e))});
    }
   });
   if(typeof ResizeObserver!=="undefined"){observer=new ResizeObserver(fit);observer.observe(host.current)}
   const {cols,rows}=dimensions();
   void startWorkspaceTerminal(target,cols,rows).then(session=>{
    id=session;
    if(disposed){void stop().catch(()=>{});return}
    api.current={id,fit,focus:()=>term.focus()};
    setStatus("Shell");fit();if(visibleRef.current)term.focus();void poll();
   },fail);
  }catch(e){fail(e)}
  return ()=>{
   disposed=true;api.current=null;if(timer!==undefined)clearTimeout(timer);
   observer?.disconnect();input?.dispose();term.dispose();void stop().catch(()=>{});
  };
 },[target.project,target.repo,target.issue,target.attempt,target.path,generation]);
 useEffect(()=>{if(visible){api.current?.fit();api.current?.focus()}},[visible]);
 const newShell=async()=>{const id=api.current?.id;if(id)try{await stopWorkspaceTerminal(id)}catch(e){setError(message(e));return}restart(v=>v+1)};
 return <section ref={panel} className="ws-terminal-panel" hidden={!visible} style={height?{height}:undefined} aria-label="Integrated terminal">
  <div className="ws-terminal-resizer" role="separator" aria-label="Resize terminal" aria-orientation="horizontal" tabIndex={0}
   onKeyDown={e=>{if(e.key==="ArrowUp"||e.key==="ArrowDown"){e.preventDefault();setHeight(dimension((panel.current?.offsetHeight||240)+(e.key==="ArrowUp"?24:-24),140,Math.max(180,window.innerHeight*.68)))} }}
   onPointerDown={e=>{const start=e.clientY,startHeight=panel.current?.offsetHeight||240;const el=e.currentTarget;el.setPointerCapture(e.pointerId);el.onpointermove=event=>setHeight(dimension(startHeight+start-event.clientY,140,Math.max(180,window.innerHeight*.68)));el.onpointerup=el.onpointercancel=()=>{el.onpointermove=null;el.onpointerup=null;el.onpointercancel=null}}}/>
  <header className="ws-terminal-header"><TerminalSquare size={15}/><strong>Terminal</strong><small className="ws-terminal-path" title={target.path}>{target.path}</small><small role="status">{status}</small>
   {ended&&<button className="ws-icon-button" title="Start a new shell" aria-label="Start a new shell" onClick={()=>void newShell()}><RotateCw size={14}/></button>}
   <button className="ws-icon-button" title="Hide terminal (⌘J)" aria-label="Hide terminal" onClick={onHide}><ChevronDown size={15}/></button>
   <button className="ws-icon-button" title="Close shell" aria-label="Close terminal" onClick={onClose}><X size={15}/></button>
  </header>
  {error&&<p className="ws-terminal-error daily-error" role="alert">{error}</p>}
  <div className="ws-terminal-host" ref={host}/>
 </section>;
}
