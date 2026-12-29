import {IssueSourceTabs,JiraIcon,type IssueSource} from "./IssueSourceTabs";
import "./issue-composer.css";
import {type ReactNode,type ComponentType,useEffect,useRef,useState} from "react";
import {Github,PanelRight,X} from "lucide-react";
import {MarkdownEditor,type Agent,type MentionProps} from "./MarkdownEditor";
import {confirmAction} from "../../services/dialogs";


export function IssueComposer({projectName,properties,agents,MentionArea}:{projectName:string;properties:ReactNode;agents:Agent[];MentionArea:ComponentType<MentionProps>}){
 const [tab,setTab]=useState<IssueSource>("Manual");
 const [expanded,setExpanded]=useState(true);
 const [title,setTitle]=useState("");
 const [dirty,setDirty]=useState(false);
 const [description,setDescription]=useState("");
 const editor=useRef<HTMLElement>(null);
 const dialog=useRef<HTMLElement>(null);
 useEffect(()=>{const previous=document.activeElement;dialog.current?.querySelector<HTMLInputElement>("#issue-title")?.focus();return()=>{if(previous instanceof HTMLElement&&previous.isConnected)previous.focus()}},[]);
 const close=useRef<HTMLButtonElement>(null);
 const discard=useRef(false);
 // The question is asked through the native dialog (window.confirm is always
 // false in the macOS WebView). The click waits; a yes clicks the button again.
 const allowClose=(event:React.MouseEvent<HTMLButtonElement>)=>{
  if(!dirty||discard.current)return;
  event.preventDefault();event.stopPropagation();
  const button=event.currentTarget;
  void confirmAction("Discard unsaved issue draft?","Discard").then(yes=>{if(yes&&button.isConnected){discard.current=true;button.click();}});
 };
 const save=useRef<HTMLButtonElement>(null);
 const valid=Boolean(title.trim());
 return <div className="wk-overlay"><section className="wk-modal wk-issue-composer" ref={dialog} role="dialog" aria-modal="true" aria-label="Create issue" onKeyDown={e=>{
  if(e.key==="Tab"&&!e.defaultPrevented){
   const controls=Array.from(dialog.current?.querySelectorAll<HTMLElement>('button:not([disabled]),input:not([disabled]),textarea:not([disabled]),select:not([disabled]),a[href],[tabindex="0"]')??[]).filter(el=>el.tabIndex>=0&&!el.closest("[hidden]")&&el.getClientRects().length>0);
   const first=controls[0],last=controls[controls.length-1];
   if(first&&last&&((e.shiftKey&&document.activeElement===first)||(!e.shiftKey&&document.activeElement===last))){e.preventDefault();(e.shiftKey?last:first).focus()}
  }
  if(e.key==="Escape"&&!e.defaultPrevented){e.preventDefault();close.current?.click();return}
  if(tab==="Manual"&&valid&&!e.nativeEvent.isComposing&&(e.metaKey||e.ctrlKey)&&e.key==="Enter"){e.preventDefault();save.current?.click()}
 }}>
 <header><span>{projectName} › Create issue</span><div className="wk-issue-actions">{tab==="Manual"&&<button type="button" aria-label="Toggle properties" aria-expanded={expanded} onClick={()=>setExpanded(v=>!v)}><PanelRight size={16}/></button>}<button type="button" ref={close} data-board-close onClick={allowClose} aria-label="Close"><X size={17}/></button></div></header>
 <IssueSourceTabs tab={tab} setTab={setTab}/>
 {}
 <div hidden={tab!=="Manual"} className="wk-issue-manual" onInput={()=>setDirty(true)} onChange={()=>setDirty(true)}>
 <div className={"wk-issue-grid"+(expanded?"":" wk-issue-grid-collapsed")}>
 <article className="wk-issue-editor" ref={editor}>
 <input className="wk-title" id="issue-title" aria-label="Issue title" placeholder="Issue title" value={title} onChange={e=>setTitle(e.target.value)}/>
 <MarkdownEditor agents={agents} MentionArea={MentionArea} description={description} onChange={value=>{setDescription(value);setDirty(true)}}/>
 </article><aside className="wk-issue-properties" hidden={!expanded}><h3>Properties</h3>{properties}</aside>
 </div><footer><small className="wk-issue-draft">{dirty?"Unsaved draft":"Draft"}</small><span className="wk-spacer"/><button type="button" data-board-close onClick={allowClose}>Cancel</button><button type="button" ref={save} className="wk-primary" data-board-save disabled={!valid}>Create issue <small>⌘ ↵</small></button></footer></div>
 {tab!=="Manual"&&<><div className="wk-issue-upcoming">{tab==="GitHub"?<Github size={30}/>:<JiraIcon size={30}/>}<h3>Import from {tab}</h3><p>This integration is coming in a future release.</p><button type="button" className="wk-primary" onClick={()=>setTab("Manual")}>Create manually</button></div><footer><button type="button" onClick={()=>setTab("Manual")}>Back</button></footer></>}
 </section></div>
}

