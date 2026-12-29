import {useEffect,useMemo,useRef,useState} from "react";
import type {Execution} from "../services/issue-runtime";
import type {RepositoryView} from "../services/views";
import "./review-changes.css";

type Line={kind:string;old?:number;next?:number;text:string};
export function parsePatch(patch:string):{header:string;lines:Line[]}[]{
 const files:{header:string;lines:Line[]}[]=[];let current:Line[]|undefined;let old=0,next=0,inHunk=false;
 for(const text of patch.split("\n")){
  if(text.startsWith("diff --git ")){current=[];files.push({header:text,lines:current});inHunk=false;continue}
  if(!current)continue;
  const h=text.match(/^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/);
  if(h){old=Number(h[1]);next=Number(h[2]);inHunk=true;current.push({kind:"hunk",text});continue}
  if(inHunk&&text.startsWith("+"))current.push({kind:"add",next:next++,text});
  else if(inHunk&&text.startsWith("-"))current.push({kind:"del",old:old++,text});
  else if(inHunk&&text.startsWith(" "))current.push({kind:"context",old:old++,next:next++,text});
  else if(text)current.push({kind:"meta",text});
 }
 return files;
}
export function ReviewChanges({run,onClose,onOpenFile}:{run:Execution;onClose:(focusAccept:boolean)=>void;onOpenFile?:(repo:RepositoryView,path:string)=>void}){
 const [filter,setFilter]=useState(""),[tree,setTree]=useState(true),[details,setDetails]=useState(false);
 const [collapsed,setCollapsed]=useState<Record<string,boolean>>({});
 const [copied,setCopied]=useState("");
 const root=useRef<HTMLDivElement>(null);
 useEffect(()=>{root.current?.focus()},[]);
 const repos=useMemo(()=>run.repositories.map(r=>({r,patches:parsePatch(r.patch)})),[run.repositories]);
 const approved=(run.phase==="IN_REVIEW"||run.phase==="ACCEPTED")&&!!run.approvedReview;
 const review=approved?run.reviews.at(-1):undefined;
 const turn=review?.turnId?run.runs.find(t=>t.turnId===review.turnId&&t.current&&t.duty.toLowerCase()==="reviewer"):undefined;
 const tests=turn?run.commands.filter(c=>c.turnId===turn.turnId&&c.test):[];
 const failed=tests.some(c=>c.failed||(c.exitCode!=null&&c.exitCode!==0));
 const passed=tests.length>0&&tests.every(c=>!c.background&&!c.failed&&c.exitCode===0);
 const status=!turn?"Test attribution unavailable":failed?"Tests failed":passed?"Tests passed on this snapshot":tests.length?"Test result incomplete":"No tests observed";
 const copy=async(path:string)=>{try{await navigator.clipboard.writeText(path);setCopied(path)}catch{setCopied("Copy unavailable")}};
 const count=run.repositories.reduce((n,r)=>n+r.files.length,0);
 return <div className="wk-changes" ref={root} tabIndex={-1} onKeyDown={e=>{if(e.key==="Escape"){e.preventDefault();e.stopPropagation();onClose(true)}}}>
 <div className="wk-changes-bar"><button onClick={()=>onClose(false)} aria-label="Back to issue">←</button><strong>Changes</strong><span className="wk-spacer"/><small>{count} files changed</small><button onClick={()=>setDetails(v=>!v)} aria-expanded={details}>Evidence {details?"⌃":"⌄"}</button></div>
 {details&&<div className="wk-changes-evidence"><div>{approved?"Agent review approved":"No current approval"}{turn?" · "+turn.agentName+" · "+turn.harness+" · "+([...new Set(turn.usage.map(u=>u.model).filter(Boolean))].join(", ")||"Model unavailable"):""}</div><div>{status}</div>{tests.map((c,i)=><div key={i}><code>{c.command}</code> · {c.exitCode==null?"exit unknown":"exit "+c.exitCode} · turn {c.turnId}</div>)}<small>{run.phase==="ACCEPTED"?"Director accepted":"Director acceptance pending"}</small></div>}
 <div className="wk-changes-bar"><button onClick={()=>setTree(v=>!v)} aria-expanded={tree}>☰ Files</button><span className="wk-spacer"/><small>{approved?"Agent review approved":"Review pending"} · {status}</small></div>
 <div className="wk-changes-main">
 {tree&&<nav className="wk-changes-tree"><input aria-label="Filter changed files" placeholder="Filter changed files" value={filter} onChange={e=>setFilter(e.target.value)}/>{repos.map(({r},ri)=><section key={r.path}><strong>{r.name}</strong>{r.files.map((f,fi)=>f.path.toLowerCase().includes(filter.toLowerCase())&&<button key={f.path} title={f.path} onClick={()=>{setCollapsed(v=>({...v,[ri+":"+fi]:false}));document.getElementById("wk-change-"+ri+"-"+fi)?.scrollIntoView({block:"start"})}}><span>{f.path}</span><small>{f.status}</small></button>)}</section>)}</nav>}
 <div className="wk-changes-content">{!count&&<p>No changes captured.</p>}{repos.map(({r,patches},ri)=><section key={r.path}><div className="wk-changes-repo">{r.name} <small>{r.baseCommit.slice(0,10)} → {r.snapshotCommit.slice(0,10)}</small></div>
 {r.files.length>0&&!r.patch&&<p role="alert" className="wk-changes-error">Patch evidence unavailable. The patch could not be read or failed its checksum check. Diff content is not displayed.</p>}
 {r.patchTruncated&&<p role="alert" className="wk-changes-warning">Patch preview truncated. Some changes are not visible. <button onClick={()=>void copy(r.patchPath)}>Copy full patch path</button></p>}
 {r.files.map((f,fi)=>{const key=ri+":"+fi;const lines=patches.find(p=>p.header==="diff --git a/"+f.path+" b/"+f.path)?.lines;return <article className="wk-changes-file" id={"wk-change-"+ri+"-"+fi} key={f.path}><header><button aria-label="Toggle diff" aria-expanded={!collapsed[key]} onClick={()=>setCollapsed(v=>({...v,[key]:!v[key]}))}>{collapsed[key]?"›":"⌄"}</button><span title={f.path}>{f.path}</span><small>{f.added<0?"Binary":<><b className="wk-changes-plus">+{f.added}</b> <b className="wk-changes-minus">−{f.deleted}</b></>}</small><button onClick={()=>void copy(f.path)} aria-label="Copy file path">{copied===f.path?"✓":"⧉"}</button>{onOpenFile&&f.status!=="D"&&<button onClick={()=>onOpenFile(r,f.path)} aria-label={"Open "+f.path+" in editor"} title="Open in editor">↗</button>}</header>
 {!collapsed[key]&&<div className="wk-changes-diff">{!r.patch?<p>Patch evidence unavailable.</p>:f.added<0?<p>Binary file changed.</p>:!lines?<p>File not included in patch preview.</p>:<>{lines.slice(0,5000).map((l,i)=><div key={i} className={"wk-changes-line "+l.kind}>{l.kind==="hunk"||l.kind==="meta"?<span>{l.text}</span>:<><span className="num">{l.old}</span><span className="num">{l.next}</span><span>{l.text}</span></>}</div>)}{lines.length>5000&&<p>Display limited to 5,000 lines. <button onClick={()=>void copy(r.patchPath)}>Copy full patch path</button></p>}</>}</div>}</article>})}</section>)}</div></div>
 <div className="wk-changes-bar"><small>Read-only snapshot</small><span className="wk-spacer"/><small>Esc to return</small></div></div>
}
