import {renderMarkdown} from "../services/markdown";
import {type ReactNode,useEffect,useRef,useState,useSyncExternalStore} from "react";
import * as Select from "@radix-ui/react-select";
import {Github,ArrowLeft,ArrowUp,ArrowRight,Check,ChevronDown,PanelRight,CircleCheck,CircleDot,BriefcaseBusiness,ChevronUp,ChevronsUp,ChevronsDown,Equal,Minus,Circle,Plus,X} from "lucide-react";
import type {ViewContext} from "../view-context";
import {issues,statuses,priorities,enumLabel,projectPrefix,type Issue,manualCompletion} from "../services/work-board";
import {ManualCompletionDialog} from "./completion";
import {commentIssue,completionCancellations,completionRequest,execution,moveIssue,notice,refresh as refreshExecution,revision,subscribe,totals,tokens,money,type Execution} from "../services/issue-runtime";
import {Evidence,ExecutionStatus,Timeline,phaseLabel} from "./execution";
import {profiles} from "../services/agent-chat";
import "./work.css";
import {DeliveryDetail,DeliveryIndicator} from "./delivery";
import {deliveryOf,deliveryRevision,deliveryState,loadDelivery,loadHistory,loadProjectDeliveries,mergeDelivery,refreshDelivery,retryDelivery,subscribeDelivery} from "../services/delivery";
const priorityColors=["#ef6269","#ed9555","#e4b84f","#62a1e9","#78b8ce","#777780"];
function Priority({value}:{value:string}){const i=priorities.indexOf(value as typeof priorities[number]);const Icon=[ChevronsUp,ChevronUp,Equal,ChevronDown,ChevronsDown,Minus][i<0?5:i];return <Icon size={15} color={priorityColors[i<0?5:i]} aria-label={value}/>}
function Avatar({name,harness}:{name:string;harness?:string}){return <span className={"wk-avatar "+(harness?.toLowerCase()||"unassigned")}>{name==="Unassigned"?"–":name[0]?.toUpperCase()}</span>}
function MentionArea({id,value="",placeholder,rows=1,agents,onDraftChange,controlledValue,textareaRef}:{id:string;value?:string;placeholder:string;rows?:number;onDraftChange?:(value:string)=>void;controlledValue?:string;textareaRef?:React.RefObject<HTMLTextAreaElement|null>;agents:{id:string;name:string;username:string;harness?:string}[]}){const [localDraft,setLocalDraft]=useState(value);const draft=controlledValue??localDraft;const setDraft=(next:string)=>{if(controlledValue===undefined)setLocalDraft(next);onDraftChange?.(next)};const ref=useRef<HTMLTextAreaElement>(null);const [query,setQuery]=useState<string|null>(null);const resize=(el:HTMLTextAreaElement|null)=>{if(el){el.style.height="auto";el.style.height=Math.max(rows*21,el.scrollHeight)+"px"}};return <div className="wk-mention-wrap"><textarea ref={el=>{ref.current=el;if(textareaRef)textareaRef.current=el;resize(el)}} id={id} aria-label={placeholder} placeholder={placeholder} rows={rows} value={draft} onBlur={e=>{setQuery(null);if(id==="issue-description")e.currentTarget.dispatchEvent(new Event("change",{bubbles:true}))}} onKeyDown={e=>{if(e.key==="Escape"&&query!==null){e.preventDefault();setQuery(null)}}} onChange={e=>{setDraft(e.target.value);setQuery(e.target.value.slice(0,e.target.selectionStart).match(/(?:^|\s)@([\w-]*)$/)?.[1]??null);resize(e.target)}}/>{query!==null&&<div className="wk-mentions">{agents.filter(p=>p.username.toLowerCase().startsWith(query.toLowerCase())||p.name.toLowerCase().includes(query.toLowerCase())).map(p=><button type="button" key={p.id} onMouseDown={e=>e.preventDefault()} onClick={()=>{const el=ref.current;if(!el)return;const end=el.selectionStart;const next=draft.slice(0,end-query.length-1)+"@"+p.username+" "+draft.slice(end);setDraft(next);setQuery(null);el.focus()}}><Avatar name={p.name} harness={p.harness}/>{p.name}<small>@{p.username}</small></button>)}</div>}</div>}


type Option={value:string;label:string;harness?:string};
function Property({id,label,initial,options}:{id:string;label:string;initial:string;options:Option[]}){
 const [value,setValue]=useState(initial||"__none");
 const field=useRef<HTMLInputElement>(null);
 // A hidden input's defaultValue is its value: it must follow the selection, or
 // a re-render would discard it before the create dialog reads it.
 return <div className="wk-property"><span>{label}</span><input ref={field} type="hidden" id={id} defaultValue={value==="__none"?"":value}/>
 <Select.Root value={value} onValueChange={v=>{setValue(v);if(field.current){field.current.value=v==="__none"?"":v;field.current.dispatchEvent(new Event("change",{bubbles:true}));}}}>
 <Select.Trigger className="wk-select" aria-label={label}>{(id==="issue-assignee"||id==="issue-reviewer")&&<Avatar name={options.find(o=>o.value===value)?.label||"Unavailable"} harness={options.find(o=>o.value===value)?.harness}/>}{id==="issue-priority"&&<Priority value={value}/>}{id==="issue-status"&&(value==="DONE"?<CircleCheck size={15}/>:value==="IN_PROGRESS"||value==="IN_REVIEW"?<CircleDot size={15}/>:<Circle size={15}/>)}<Select.Value/><Select.Icon><ChevronDown size={13}/></Select.Icon></Select.Trigger>
 <Select.Portal><Select.Content className="wk-menu" position="popper" sideOffset={5}><Select.Viewport>{options.map(o=><Select.Item key={o.value||"__none"} value={o.value||"__none"} className="wk-option">{(id==="issue-assignee"||id==="issue-reviewer")&&<Avatar name={o.label} harness={o.harness}/>}{id==="issue-priority"&&<Priority value={o.value}/>}<Select.ItemText>{o.label}</Select.ItemText><Select.ItemIndicator><Check size={14}/></Select.ItemIndicator></Select.Item>)}</Select.Viewport></Select.Content></Select.Portal>
 </Select.Root></div>
}
const options=(xs:readonly string[])=>xs.map(x=>({value:x,label:enumLabel(x)}));
function TextArea({id,value,placeholder,rows=1}:{id:string;value:string;placeholder:string;rows?:number}){
 const resize=(el:HTMLTextAreaElement|null)=>{if(el){el.style.height="auto";el.style.height=el.scrollHeight+"px"}};
 return <textarea id={id} aria-label={placeholder} placeholder={placeholder} defaultValue={value} rows={rows} ref={resize} onInput={e=>resize(e.currentTarget)}/>;
}
export function Work({ctx}:{ctx:ViewContext}){
 useSyncExternalStore(subscribe,revision);
 useSyncExternalStore(subscribeDelivery,deliveryRevision);
 const [composer,setComposer]=useState(0);
 const openIssue=ctx.nav.detail;
 useEffect(()=>{if(openIssue&&!openIssue.startsWith("new-issue:"))void refreshExecution(openIssue)},[openIssue]);
 const projectFilter=ctx.nav.projectFilter;
 useEffect(()=>{if(projectFilter)void loadProjectDeliveries(projectFilter)},[projectFilter]);
 useEffect(()=>{if(openIssue&&projectFilter&&!openIssue.startsWith("new-issue:"))void loadDelivery(projectFilter,openIssue)},[openIssue,projectFilter]);
 const [activityTab,setActivityTab]=useState("All");
 const [reportIssue,setReportIssue]=useState("");
 const showReport=Boolean(openIssue)&&reportIssue===openIssue;
 useEffect(()=>{setReportIssue("")},[openIssue]);
 const [showProperties,setShowProperties]=useState(true);
 const [detailTab,setDetailTab]=useState("Properties");
 useEffect(()=>{if(detailTab==="Delivery"&&showProperties&&openIssue&&projectFilter&&!openIssue.startsWith("new-issue:"))void loadHistory(projectFilter,openIssue)},[detailTab,showProperties,openIssue,projectFilter]);
 const routeIssue=issues().find(x=>x.id===openIssue&&x.project===ctx.nav.projectFilter);
 const routeRun=routeIssue?execution(routeIssue.id):undefined;
 const defaultDetailTab=routeIssue&&manualCompletion(routeIssue,routeRun?.phase)?"Execution":routeIssue?.status==="DONE"||(routeRun?.phase==="ACCEPTED"&&routeIssue?.status!=="TODO")?"Delivery":routeIssue?.status==="IN_PROGRESS"||routeIssue?.status==="IN_REVIEW"?"Execution":"Properties";
 useEffect(()=>setDetailTab(defaultDetailTab),[openIssue,defaultDetailTab]);
 const agents=profiles(ctx.state).filter(a=>ctx.state.agentProfiles?.[a.id]);
 const agentOptions:Option[]=[{value:"Unassigned",label:"Unassigned"},...agents.map(a=>({value:a.id,label:a.name+" · "+a.role,harness:a.harness}))];
 const harnessOf=(id:string)=>agents.find(a=>a.id===id)?.harness;
 const agentName=(id:string)=>agents.find(a=>a.id===id)?.name|| (id==="Unassigned"?"Unassigned":"Unavailable");
 const project=ctx.state.projects.find(p=>p.id===ctx.nav.projectFilter);
 if(!project)return <section className="ae-empty"><span className="ae-empty-icon" aria-hidden="true">{ctx.nav.tab==="Backlog"?<BriefcaseBusiness strokeWidth={1.6}/>:<CircleCheck strokeWidth={1.6}/>}</span><h2>No project selected</h2><p>Select a project in Project Management to view its issues.</p><button className="primary" data-page="Projects">Manage projects</button></section>;
 const all=issues().filter(x=>x.project===project.id),issue=all.find(x=>x.id===ctx.nav.detail),creating=ctx.nav.detail.startsWith("new-issue:");
 const backlog=ctx.nav.tab==="Backlog";
 const move=(id:string,status:Issue["status"])=>{if(all.some(x=>x.id===id))moveIssue(id,status,ctx.state)};
 const run=issue?execution(issue.id):undefined;
 const completing=all.find(x=>x.id===completionRequest()&&x.status!=="DONE");
 const send=()=>{const field=document.getElementById("issue-comment") as HTMLTextAreaElement|null;if(issue&&field?.value.trim()){void commentIssue(issue.id,field.value).then(saved=>{if(saved)setComposer(n=>n+1)})}};
 const properties=(i?:Issue)=><><Property key={"issue-status:"+(i?.status||ctx.nav.detail.split(":")[1]||"TODO")+":"+completionCancellations()} id="issue-status" label="Status" initial={i?.status||ctx.nav.detail.split(":")[1]||"TODO"} options={options(statuses)}/><Property key={"issue-assignee:"+(i?.assignee||"Unassigned")} id="issue-assignee" label="Assignee" initial={i?.assignee||"Unassigned"} options={agentOptions}/><Property key={"issue-reviewer:"+(i?.reviewer||"Unassigned")} id="issue-reviewer" label="Reviewer" initial={i?.reviewer||"Unassigned"} options={agentOptions}/><Property key={"issue-priority:"+(i?.priority||"NO_PRIORITY")} id="issue-priority" label="Priority" initial={i?.priority||"NO_PRIORITY"} options={options(priorities)}/><Property key={"workspace:"+(i?.workspacePolicy||"ISOLATED")} id="issue-workspace-policy" label="Workspace" initial={i?.workspacePolicy||"ISOLATED"} options={[{value:"ISOLATED",label:"Isolated worktrees"},{value:"CURRENT",label:"Current checkouts (no commits)"}]}/></>;
 const fields=(i?:Issue)=><><input className="wk-title" id="issue-title" aria-label="Issue title" placeholder="Issue title" defaultValue={i?.title||""}/><MentionArea agents={agents} id="issue-description" value={i?.description||""} placeholder="Add description..." rows={i?1:4}/><details className="wk-criteria" open={!!i?.criteria}><summary>{i?.criteria?"Acceptance criteria":"+ Add acceptance criteria"}</summary><TextArea id="issue-criteria" value={i?.criteria||""} placeholder="Acceptance criteria"/></details></>;
 return <section className="wk-shell">{issue?<><header className="wk-toolbar mc-detail-toolbar"><button data-board-close={showReport?undefined:""} onClick={showReport?()=>{setReportIssue("")}:undefined} aria-label={showReport?"Back to issue":"Back to issues"}><ArrowLeft size={16}/></button><span>Working</span><span className="wk-breadcrumb-separator">/</span><span>{issue.issueKey||issue.id}</span>{showReport&&<><span className="wk-breadcrumb-separator">/</span><span>Execution report</span></>}<div className="wk-spacer"/>{run&&<button data-issue-chat={issue.id}>Open conversation</button>}<button aria-label="Toggle properties" aria-expanded={showProperties} onClick={()=>setShowProperties(v=>!v)}><PanelRight size={16}/></button></header><div className={"wk-detail"+(showProperties?"":" wk-detail-collapsed")}><article className="wk-document"><div className="wk-document-inner">{showReport?<ExecutionReport key={issue.id} issue={issue} run={run} budgetCents={ctx.state.settings.budgetCents}/>:<>{fields(issue)}<hr/><h3>Activity</h3><div className="wk-activity-tabs" role="tablist">{["All","Activity","Comments","Collaboration"].map(tab=><button key={tab} role="tab" aria-selected={activityTab===tab} onClick={()=>setActivityTab(tab)}>{tab}</button>)}</div><Timeline issue={issue} run={run} tab={activityTab}/><div className="wk-composer"><MentionArea key={composer} agents={agents} id="issue-comment" rows={1} placeholder="Leave a comment or @mention an agent..."/><div className="wk-composer-actions"><span className="wk-spacer"/><button type="button" onClick={send} aria-label="Send comment"><ArrowUp size={16}/></button></div></div></>}</div></article><aside className="wk-properties"><div className="wk-activity-tabs wk-detail-tabs" role="tablist" aria-label="Issue details">{["Properties","Execution","Evidence","Delivery"].map(tab=><button type="button" key={tab} role="tab" aria-selected={detailTab===tab} onClick={()=>setDetailTab(tab)}>{tab}{tab==="Execution"&&(run?.active||run?.phase==="FAILED")&&<span className="wk-detail-dot" data-phase={run.phase}/>}</button>)}</div><div className="wk-properties-panel" hidden={detailTab!=="Properties"}><h3>Properties</h3>{properties(issue)}<small className="mc-save-status" role="status"/><div className="wk-property"><span>Budget</span><span>{money(totals(run?.runs??[]).cost)} / {money(ctx.state.settings.budgetCents/100)}</span></div><hr/><section className="wk-static-criteria"><h3>Acceptance criteria</h3>{(()=>{const lines=(issue.criteria||"").split("\n").map(line=>line.trim().replace(/^[-*]\s*/,"")).filter(Boolean);return lines.length?lines.map((line,n)=><p key={n}><Circle size={14}/> {line}</p>):<p>No acceptance criteria yet.</p>})()}<small>Edit the criteria below the issue description.</small></section>{issue.status==="TODO"&&<div className="wk-execute-footer"><button type="button" className="wk-primary" onClick={()=>setDetailTab("Execution")}>Execute <ArrowRight size={15}/></button></div>}</div><div hidden={detailTab!=="Execution"}><ExecutionStatus key={issue.id} issue={issue} run={run} state={ctx.state} notice={notice(issue.id)} onViewReport={()=>{setReportIssue(issue.id)}} onInspectEvidence={()=>setDetailTab("Evidence")}/></div><div hidden={detailTab!=="Evidence"}><Evidence run={run}/></div><div className="wk-delivery-sidebar" hidden={detailTab!=="Delivery"}><DeliveryDetail key={issue.id} run={run} group={deliveryOf(issue.id)} loading={Boolean(deliveryState(issue.id)?.loading)} loadError={deliveryState(issue.id)?.error||undefined} onReload={()=>void loadDelivery(project.id,issue.id)} history={deliveryState(issue.id)?.history} historyLoading={deliveryState(issue.id)?.historyLoading} historyError={deliveryState(issue.id)?.historyError||undefined} onReloadHistory={()=>void loadHistory(project.id,issue.id)} historyMore={deliveryState(issue.id)?.historyMore} onMoreHistory={()=>void loadHistory(project.id,issue.id,true)} onMerge={(path,head)=>mergeDelivery(project.id,issue.id,path,head)} onRetry={(path,revision)=>retryDelivery(project.id,issue.id,path,revision)} onRefresh={()=>refreshDelivery(project.id,issue.id)}/></div></aside></div></>:<><header className="wk-toolbar"><strong>{backlog?"Backlog":"Working"}</strong><span>{all.filter(x=>backlog?x.status==="BACKLOG":x.status!=="BACKLOG").length}</span><div className="wk-spacer"/><button data-board-prefix>{projectPrefix(project.id,project.name)}</button><button data-board-new={backlog?"BACKLOG":"TODO"}><Plus size={15}/> New issue</button></header>{!all.some(x=>backlog?x.status==="BACKLOG":x.status!=="BACKLOG")?<section className="ae-empty"><span className="ae-empty-icon"><CircleDot size={25}/></span><h2>{backlog?"No backlog issues":"No working issues yet"}</h2><p>Create an issue to organize and start engineering work.</p><button className="primary" data-board-new={backlog?"BACKLOG":"TODO"}>+ New issue</button></section>:backlog?<div className="wk-list">{all.filter(x=>x.status==="BACKLOG").map(x=><div className="wk-row" key={x.id}><button data-board-id={x.id}><small>{x.issueKey||x.id}</small><span>{x.title}</span></button><Priority value={x.priority||"NO_PRIORITY"}/><Avatar name={agentName(x.assignee)} harness={harnessOf(x.assignee)}/><button aria-label="Move to Working" onClick={()=>move(x.id,"TODO")}><ArrowRight size={16}/></button></div>)}</div>:<div className="wk-board">{statuses.filter(s=>s!=="BACKLOG").map(status=>{const rows=all.filter(x=>x.status===status);return <section className="wk-column" key={status} onDragOver={e=>e.preventDefault()} onDrop={e=>{e.preventDefault();move(e.dataTransfer.getData("text/plain"),status)}}><header><Circle size={13}/><strong>{enumLabel(status)}</strong><span>{rows.length}</span><div className="wk-spacer"/><button data-board-new={status} aria-label={"Create issue in "+status}><Plus size={15}/></button></header>{rows.length?rows.map(x=><button className="wk-card" draggable onDragStart={e=>e.dataTransfer.setData("text/plain",x.id)} data-board-id={x.id} key={x.id}><div className="wk-card-top"><small>{x.issueKey||x.id}</small><Priority value={x.priority||"NO_PRIORITY"}/></div><strong>{x.title}</strong><span className="wk-card-person"><Avatar name={agentName(x.assignee)} harness={harnessOf(x.assignee)}/>{agentName(x.assignee)}</span>{execution(x.id)?.phase&&<span className="wk-card-phase" data-phase={execution(x.id)?.phase}>{phaseLabel(execution(x.id)!.phase)}</span>}{manualCompletion(x,execution(x.id)?.phase)&&<span className="wk-card-phase" data-manual-completion>Completed manually</span>}<DeliveryIndicator group={deliveryOf(x.id)} accepted={String(execution(x.id)?.phase??"").toUpperCase()==="ACCEPTED"}/>{notice(x.id)&&<span className="wk-notice">{notice(x.id)}</span>}</button>):<p>No issues</p>}</section>})}</div>}</>}{completing&&<ManualCompletionDialog key={completing.id} issue={completing} phase={execution(completing.id)?.phase??""}/>}{creating&&<IssueComposer key={project.id+ctx.nav.detail} projectName={project.name} properties={properties()} agents={agents}/>}</section>;
}


function JiraIcon({size=15}:{size?:number}){return <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M11.53 2H2.5a4.5 4.5 0 0 0 4.5 4.5h1.66v1.6a4.5 4.5 0 0 0 4.5 4.5V3.63A1.63 1.63 0 0 0 11.53 2Z" transform="translate(8 0)"/><path d="M9.5 7.2H.5A4.5 4.5 0 0 0 5 11.7h1.65v1.6a4.5 4.5 0 0 0 4.5 4.5V8.83A1.63 1.63 0 0 0 9.5 7.2Z" transform="translate(5 0)"/><path d="M9.5 12.4H.5A4.5 4.5 0 0 0 5 16.9h1.65v1.6a4.5 4.5 0 0 0 4.5 4.5v-8.97A1.63 1.63 0 0 0 9.5 12.4Z"/></svg>}
function IssueComposer({projectName,properties,agents}:{projectName:string;properties:ReactNode;agents:Parameters<typeof MentionArea>[0]["agents"]}){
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

function ExecutionReport({issue,run,budgetCents}:{issue:Issue;run?:Execution;budgetCents:number}){
 const [tab,setTab]=useState("Overview");
 const summary=run?.activity?.filter(item=>item.kind.toLowerCase()==="summary").slice(-1)[0];
 const usage=totals((run?.runs??[]).filter(r=>r.current));
 const criteria=run?.verification??[];
 const latest=run?.reviews?.slice(-1)[0];
 const repositories=run?.repositories??[];
 const changed=repositories.filter(r=>(r.files??[]).length>0);
 const passed=criteria.filter(item=>item.status.toUpperCase()==="PASSED").length;
 const budget=budgetCents/100;
 const metrics=<div className="wk-report-metrics">{[["Input tokens",tokens(usage.input),usage.inputRuns],["Output tokens",tokens(usage.output),usage.outputRuns],["Est. cost",money(usage.cost),usage.costRuns]].map(([label,value,coverage])=><div className="wk-report-metric" key={label}><small>{label}</small><strong>{value}</strong><small>{coverage}/{usage.runs} runs reported</small></div>)}</div>;
 return <section aria-label="Execution report" className="wk-report">
  <header className="wk-report-header"><div><h2>Execution report</h2><small>{issue.issueKey||issue.id} · {issue.title}</small></div>{run&&<strong className="wk-run-state" data-state={run.phase==="FAILED"?"failed":run.phase==="ACCEPTED"?"succeeded":"unknown"}>{phaseLabel(run.phase)}</strong>}</header>
  {!run?<p className="wk-unavailable">No execution report available yet.</p>:<>
   <small>Attempt {run.attempt} · {run.metrics?.current.turns??0} turns{(run.metrics?.historical.turns??0)>0? " (+"+run.metrics.historical.turns+" in earlier attempts)":""} · {run.reviewRounds}/{run.maxReviewRounds} review rounds</small>
   <div className="wk-activity-tabs" role="tablist" aria-label="Report sections">{["Overview","Verification","Usage"].map(name=><button type="button" key={name} role="tab" id={"report-tab-"+name} aria-controls="report-panel" aria-selected={tab===name} className={tab===name?"active":""} onClick={()=>setTab(name)}>{name}</button>)}</div>
   <div id="report-panel" role="tabpanel" aria-labelledby={"report-tab-"+tab} className="wk-report-panel">
   {tab==="Overview"?<>
    <section className={"wk-report-card"+(run.phase==="FAILED"?" wk-report-failure":"")}><h3>Outcome</h3><strong>{phaseLabel(run.phase)}</strong>{run.error&&<p className="wk-error">{run.error}</p>}</section>
    {metrics}
    <section className="wk-report-card"><h3>Execution evidence</h3><div className="wk-report-line"><span>Agent turns</span><strong>{run.metrics?.current.turns??"Unavailable"}</strong></div><div className="wk-report-line"><span>Repository changes</span><strong>{repositories.length?changed.length+"/"+repositories.length+" repositories":"Unavailable"}</strong></div><div className="wk-report-line"><span>Independent review</span><strong>{latest?.verdict??"No review available"}</strong></div><div className="wk-report-line"><span>Acceptance</span><strong>{run.phase==="ACCEPTED"?"Accepted":"Not accepted"}</strong></div></section>
    <section className="wk-report-card"><h3>Execution summary</h3>{summary?<details><summary>View persisted summary</summary><p className="wk-report-summary">{summary.text}</p></details>:<small>No persisted summary available.</small>}</section>
   </>:tab==="Verification"?<>
    <section className="wk-report-card"><h3>Repository changes</h3>{repositories.length?<><small>{changed.length}/{repositories.length} repositories changed</small>{repositories.map(repo=><details key={repo.path}><summary>{repo.name} · {(repo.files??[]).length} files</summary><ul className="wk-files">{(repo.files??[]).map(file=><li key={file.path}>{file.status} {file.path}</li>)}</ul></details>)}</>:<small>No repository evidence available.</small>}</section>
    <section className="wk-report-card"><h3>Acceptance criteria</h3>{criteria.length?<><p>{passed}/{criteria.length} passed</p><progress aria-label="Acceptance criteria passed" max={criteria.length} value={passed}/>{criteria.map(item=><details key={item.id}><summary>{item.id} · {item.status}</summary><p className="wk-report-summary">{item.evidence}</p></details>)}</>:<small>No criterion evidence available.</small>}</section>
    <section className="wk-report-card"><h3>Independent review</h3>{latest?<><strong>{latest.verdict} · @{latest.reviewer}</strong><details><summary>View reviewer findings</summary><p className="wk-report-summary">{latest.summary}</p></details></>:<small>No review available.</small>}</section>
   </>:<>
    {metrics}
    <section className="wk-report-card"><h3>Budget usage</h3><small>Current attempt · Current configured budget</small>{budget>0&&usage.cost!=null?<><div className="wk-report-line"><span>Reported estimated cost</span><strong>{money(usage.cost)} / {money(budget)}</strong></div><progress aria-label="Current attempt estimated cost relative to configured budget" max={budget} value={Math.min(usage.cost,budget)}/><small>{(usage.cost/budget*100).toFixed(2)}% of configured budget · {usage.costRuns}/{usage.runs} runs reported</small></>:<small>Budget comparison unavailable.</small>}</section>
    <section className="wk-report-card"><h3>Usage coverage</h3><small>Only provider-reported values are included. Missing usage is not treated as zero.</small><div className="wk-report-line"><span>Input tokens</span><strong>{usage.inputRuns}/{usage.runs}</strong></div><div className="wk-report-line"><span>Output tokens</span><strong>{usage.outputRuns}/{usage.runs}</strong></div><div className="wk-report-line"><span>Estimated cost</span><strong>{usage.costRuns}/{usage.runs}</strong></div></section>
   </>}
   </div>
  </>}
 </section>;
}
