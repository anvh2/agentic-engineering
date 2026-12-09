import "./issue-composer.css";
import {type ReactNode,type ComponentType,type RefObject,useEffect,useRef,useState} from "react";
import {Github,PanelRight,Circle,Plus,X} from "lucide-react";
import {renderMarkdown} from "../../services/markdown";
type Agent={id:string;name:string;username:string;harness?:string};
type MentionProps={id:string;placeholder:string;rows?:number;agents:Agent[];controlledValue?:string;textareaRef?:RefObject<HTMLTextAreaElement|null>;onDraftChange?:(value:string)=>void};
function JiraIcon({size=15}:{size?:number}){return <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M11.53 2H2.5a4.5 4.5 0 0 0 4.5 4.5h1.66v1.6a4.5 4.5 0 0 0 4.5 4.5V3.63A1.63 1.63 0 0 0 11.53 2Z" transform="translate(8 0)"/><path d="M9.5 7.2H.5A4.5 4.5 0 0 0 5 11.7h1.65v1.6a4.5 4.5 0 0 0 4.5 4.5V8.83A1.63 1.63 0 0 0 9.5 7.2Z" transform="translate(5 0)"/><path d="M9.5 12.4H.5A4.5 4.5 0 0 0 5 16.9h1.65v1.6a4.5 4.5 0 0 0 4.5 4.5v-8.97A1.63 1.63 0 0 0 9.5 12.4Z"/></svg>}
export function IssueComposer({projectName,properties,agents,MentionArea}:{projectName:string;properties:ReactNode;agents:Agent[];MentionArea:ComponentType<MentionProps>}){
 const [tab,setTab]=useState<"Manual"|"Jira"|"GitHub">("Manual");
 const [expanded,setExpanded]=useState(true);
 const [title,setTitle]=useState("");
 const [dirty,setDirty]=useState(false);
 const [preview,setPreview]=useState(false);
 const [description,setDescription]=useState("");
 const editor=useRef<HTMLDivElement>(null);
 const textarea=useRef<HTMLTextAreaElement>(null);
 const selection=useRef<[number,number]|null>(null);
 useEffect(()=>{if(selection.current&&textarea.current){textarea.current.focus();textarea.current.setSelectionRange(...selection.current);selection.current=null}},[description]);
 const close=useRef<HTMLButtonElement>(null);
 const focusCriterion=useRef(false);
 const dismiss=()=>{if(!dirty||window.confirm("Discard unsaved issue draft?"))close.current?.click()};
 const format=(before:string,after="")=>{
  const el=textarea.current;
  if(!el)return;
  const start=el.selectionStart,end=el.selectionEnd;
  selection.current=[start+before.length,end+before.length];
  setDescription(description.slice(0,start)+before+description.slice(start,end)+after+description.slice(end));
  setDirty(true);
 };
 const [criteria,setCriteria]=useState<{id:number;text:string}[]>([]);
 const nextId=useRef(0);
 const save=useRef<HTMLButtonElement>(null);
 const valid=Boolean(title.trim())&&criteria.every(c=>c.text.trim());
 const add=()=>{focusCriterion.current=true;setDirty(true);const id=nextId.current++;setCriteria(items=>[...items,{id,text:""}])};
 useEffect(()=>{if(focusCriterion.current){focusCriterion.current=false;const inputs=editor.current?.querySelectorAll<HTMLInputElement>(".wk-issue-criterion input");inputs?.[inputs.length-1]?.focus()}},[criteria]);
 return <div className="wk-overlay"><section className="wk-modal wk-issue-composer" role="dialog" aria-modal="true" aria-label="Create issue" onKeyDown={e=>{
  if(e.key==="Escape"&&!e.defaultPrevented){e.preventDefault();dismiss();return}
  if(tab==="Manual"&&valid&&!e.nativeEvent.isComposing&&(e.metaKey||e.ctrlKey)&&e.key==="Enter"){e.preventDefault();save.current?.click()}
 }}>
 <header><span>{projectName} › Create issue</span><div className="wk-issue-actions">{tab==="Manual"&&<button type="button" aria-label="Toggle properties" aria-expanded={expanded} onClick={()=>setExpanded(v=>!v)}><PanelRight size={16}/></button>}<button type="button" onClick={dismiss} aria-label="Close"><X size={17}/></button></div></header>
 <nav className="wk-issue-sources" aria-label="Issue source">{(["Manual","Jira","GitHub"] as const).map(source=><button type="button" key={source} aria-pressed={tab===source} onClick={()=>setTab(source)}>{source==="Manual"?<Plus size={15}/>:source==="GitHub"?<Github size={15}/>:<JiraIcon size={15}/>} {source}{source!=="Manual"&&<small>Coming soon</small>}</button>)}</nav>
 <div hidden={tab!=="Manual"} className="wk-issue-manual" onInputCapture={()=>setDirty(true)} onChangeCapture={()=>setDirty(true)}>
 <div className={"wk-issue-grid"+(expanded?"":" wk-issue-grid-collapsed")}>
 <article className="wk-issue-editor" ref={editor}>
 <input className="wk-title" id="issue-title" aria-label="Issue title" placeholder="Issue title" autoFocus value={title} onChange={e=>setTitle(e.target.value)}/>
 <div className="wk-issue-markdown"><button type="button" disabled={preview} onClick={()=>format("**","**")} aria-label="Bold"><b>B</b></button><button type="button" disabled={preview} onClick={()=>format("*","*")} aria-label="Italic"><i>I</i></button><button type="button" disabled={preview} onClick={()=>format("## ")} aria-label="Heading">H</button><button type="button" disabled={preview} onClick={()=>format("- ")} aria-label="List">☷</button><button type="button" disabled={preview} onClick={()=>format("`","`")} aria-label="Code">&lt;/&gt;</button><span className="wk-spacer"/><button type="button" aria-pressed={!preview} onClick={()=>setPreview(false)}>Write</button><button type="button" aria-pressed={preview} onClick={()=>setPreview(true)}>Preview</button></div><div hidden={preview}><MentionArea agents={agents} id="issue-description" placeholder="Describe the task, context and expected outcome..." rows={3} controlledValue={description} textareaRef={textarea} onDraftChange={value=>{setDescription(value);setDirty(true)}}/></div>{preview&&<div className="wk-issue-preview markdown" dangerouslySetInnerHTML={{__html:renderMarkdown(description||"Nothing to preview yet.")}}/>}
 <section className="wk-issue-criteria"><div className="wk-issue-actions"><strong>Acceptance criteria</strong><span className="wk-spacer"/><small>{criteria.length} criteria</small></div>
 {criteria.map(c=><div className="wk-issue-criterion" key={c.id}><Circle size={14}/><input aria-label="Acceptance criterion" placeholder="Define a verifiable outcome..." value={c.text} onKeyDown={e=>{if(e.key==="Enter"&&!e.nativeEvent.isComposing&&!e.metaKey&&!e.ctrlKey&&c.text.trim()){e.preventDefault();add()}}} onChange={e=>setCriteria(items=>items.map(item=>item.id===c.id?{...item,text:e.target.value}:item))}/><button type="button" aria-label="Remove criterion" onClick={()=>{setDirty(true);setCriteria(items=>items.filter(item=>item.id!==c.id))}}><X size={14}/></button></div>)}
 <textarea id="issue-criteria" hidden readOnly value={criteria.map(c=>c.text.trim()).filter(Boolean).join("\n")}/>
 <button type="button" onClick={add}><Plus size={14}/> Add criterion</button></section>
 </article><aside className="wk-issue-properties" hidden={!expanded}><h3>Properties</h3>{properties}</aside>
 </div><footer><small className="wk-issue-draft">{dirty?"Unsaved draft":"Draft"}</small><span className="wk-spacer"/><button type="button" ref={close} data-board-close hidden aria-hidden="true"/><button type="button" onClick={dismiss}>Cancel</button><button type="button" ref={save} className="wk-primary" data-board-save disabled={!valid}>Create issue <small>⌘ ↵</small></button></footer></div>
 {tab!=="Manual"&&<><div className="wk-issue-upcoming">{tab==="GitHub"?<Github size={30}/>:<JiraIcon size={30}/>}<h3>Import from {tab}</h3><p>This integration is coming in a future release.</p><button type="button" className="wk-primary" onClick={()=>setTab("Manual")}>Create manually</button></div><footer><button type="button" onClick={()=>setTab("Manual")}>Back</button></footer></>}
 </section></div>
}

