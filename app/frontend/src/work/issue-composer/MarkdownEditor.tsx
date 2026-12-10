import {type ComponentType,type RefObject,useEffect,useRef,useState} from "react";
import {renderMarkdown} from "../../services/markdown";
export type Agent={id:string;name:string;username:string;harness?:string};
export type MentionProps={id:string;placeholder:string;rows?:number;agents:Agent[];controlledValue?:string;textareaRef?:RefObject<HTMLTextAreaElement|null>;onDraftChange?:(value:string)=>void};
export function MarkdownEditor({agents,MentionArea,description,onChange}:{agents:Agent[];MentionArea:ComponentType<MentionProps>;description:string;onChange:(value:string)=>void}){
 const [preview,setPreview]=useState(false);
 const textarea=useRef<HTMLTextAreaElement>(null);
 const selection=useRef<[number,number]|null>(null);
 useEffect(()=>{if(selection.current&&textarea.current){textarea.current.focus();textarea.current.setSelectionRange(...selection.current);selection.current=null}},[description]);
 const format=(before:string,after="")=>{
  const el=textarea.current;
  if(!el)return;
  const start=el.selectionStart,end=el.selectionEnd;
  selection.current=[start+before.length,end+before.length];
  onChange(description.slice(0,start)+before+description.slice(start,end)+after+description.slice(end));
 };

 return <> <div className="wk-issue-markdown"><button type="button" disabled={preview} onClick={()=>format("**","**")} aria-label="Bold"><b>B</b></button><button type="button" disabled={preview} onClick={()=>format("*","*")} aria-label="Italic"><i>I</i></button><button type="button" disabled={preview} onClick={()=>format("## ")} aria-label="Heading">H</button><button type="button" disabled={preview} onClick={()=>format("- ")} aria-label="List">☷</button><button type="button" disabled={preview} onClick={()=>format("`","`")} aria-label="Code">&lt;/&gt;</button><span className="wk-spacer"/><button type="button" aria-pressed={!preview} onClick={()=>setPreview(false)}>Write</button><button type="button" aria-pressed={preview} onClick={()=>setPreview(true)}>Preview</button></div><div hidden={preview}><MentionArea agents={agents} id="issue-description" placeholder="Describe the task, context and expected outcome..." rows={3} controlledValue={description} textareaRef={textarea} onDraftChange={onChange}/></div>{preview&&<div className="wk-issue-preview markdown" dangerouslySetInnerHTML={{__html:renderMarkdown(description||"Nothing to preview yet.")}}/>}</>;
}
