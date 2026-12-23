import {useState,type ReactNode} from "react";
import {ArrowRight,CheckCircle2,Circle,CircleDot,LayoutList,Columns3,Plus,Search} from "lucide-react";
import {enumLabel,statuses,type Issue} from "../services/work-board";

type Props={
 rows:Issue[]; backlog:boolean; prefix:string;
 agentName:(id:string)=>string; avatar:(id:string)=>ReactNode;
 priority:(value:string)=>ReactNode; evidence:(issue:Issue)=>ReactNode;
 move:(id:string,status:Issue["status"])=>void;
};
const Status=({value}:{value:Issue["status"]})=>{
 const Icon=value==="DONE"?CheckCircle2:value==="IN_PROGRESS"||value==="IN_REVIEW"?CircleDot:Circle;
 return <span className="desk-issue-status" data-status={value}><Icon size={13}/>{enumLabel(value)}</span>;
};
export function BoardView({rows,backlog,prefix,agentName,avatar,priority,evidence,move}:Props){
 const [query,setQuery]=useState(""),[filter,setFilter]=useState("All"),[view,setView]=useState<"List"|"Board">(backlog?"List":"Board");
 const scope=rows.filter(x=>backlog?x.status==="BACKLOG":x.status!=="BACKLOG");
 const columns=backlog?["BACKLOG"] as const:statuses.filter(s=>s!=="BACKLOG");
 const visible=scope.filter(x=>(filter==="All"||x.status===filter)&&[x.issueKey,x.title,agentName(x.assignee),enumLabel(x.priority)].join(" ").toLowerCase().includes(query.trim().toLowerCase()));
 return <div className="desk-work-page">
 <header className="desk-page-head"><div><h1>{backlog?"Backlog":"Working"}</h1><small>{backlog?"Plan and prioritize upcoming work":"Issues across the engineering workflow"}</small></div><div className="desk-actions"><button data-board-prefix>{prefix}</button><button className="desk-primary" data-board-new={backlog?"BACKLOG":"TODO"}><Plus size={15}/> New issue</button></div></header>
 <div className="desk-work-tools"><label className="desk-search"><Search size={14}/><input aria-label="Search issues" placeholder="Search issues…" value={query} onChange={e=>setQuery(e.target.value)}/></label><select aria-label="Filter issue status" value={filter} onChange={e=>setFilter(e.target.value)}><option value="All">All statuses</option>{columns.map(s=><option value={s} key={s}>{enumLabel(s)}</option>)}</select><small>{visible.length} of {scope.length} issues</small><div className="wk-spacer"/><div className="desk-segment" role="group" aria-label="Issue view"><button aria-pressed={view==="List"} onClick={()=>setView("List")}><LayoutList size={14}/> List</button><button aria-pressed={view==="Board"} onClick={()=>setView("Board")}><Columns3 size={14}/> Board</button></div></div>
 {!scope.length?<section className="ae-empty"><span className="ae-empty-icon"><CircleDot size={25}/></span><h2>{backlog?"No backlog issues":"No working issues yet"}</h2><p>Create an issue to organize and start engineering work.</p><button className="primary" data-board-new={backlog?"BACKLOG":"TODO"}>+ New issue</button></section>:
 view==="List"?<section className="desk-issue-list"><div className="desk-card-header"><h2>Issues</h2><small>{visible.length} issues</small></div>{visible.length?<div className="desk-table-scroll"><table><thead><tr><th>Key</th><th>Title</th><th>Status</th><th>Priority</th><th>Assignee</th><th>Created</th>{backlog&&<th>Action</th>}</tr></thead><tbody>{visible.map(x=><tr key={x.id}><td><button className="desk-key" data-board-id={x.id}>{x.issueKey||x.id}</button></td><td><button className="desk-issue-title" data-board-id={x.id}>{x.title}</button><div className="desk-issue-evidence">{evidence(x)}</div></td><td><Status value={x.status}/></td><td><span className="desk-row-inline">{priority(x.priority)}{enumLabel(x.priority)}</span></td><td><span className="desk-row-inline">{avatar(x.assignee)}{agentName(x.assignee)}</span></td><td><small>{Number.isFinite(Date.parse(x.createdAt))?new Date(x.createdAt).toLocaleDateString():"—"}</small></td>{backlog&&<td><button aria-label="Move to Working" onClick={()=>move(x.id,"TODO")}><ArrowRight size={15}/></button></td>}</tr>)}</tbody></table></div>:<p className="desk-empty">No matching issues. Try a different search or status.</p>}</section>:
 <div className="wk-board desk-board">{columns.filter(s=>filter==="All"||s===filter).map(status=>{const records=visible.filter(x=>x.status===status);return <section className="wk-column" key={status} onDragOver={e=>e.preventDefault()} onDrop={e=>{e.preventDefault();move(e.dataTransfer.getData("text/plain"),status)}}><header><Status value={status}/><small>{records.length}</small><div className="wk-spacer"/><button data-board-new={status} aria-label={"Create issue in "+status}><Plus size={15}/></button></header>{records.map(x=><button className="wk-card" draggable onDragStart={e=>e.dataTransfer.setData("text/plain",x.id)} data-board-id={x.id} key={x.id}><div className="wk-card-top"><small>{x.issueKey||x.id}</small>{priority(x.priority)}</div><strong>{x.title}</strong><span className="wk-card-person">{avatar(x.assignee)}{agentName(x.assignee)}</span>{evidence(x)}</button>)}<button className="desk-add-issue" data-board-new={status}><Plus size={14}/> Add issue</button></section>})}</div>}
 </div>;
}
