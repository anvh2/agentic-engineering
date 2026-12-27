import {Fragment,useState,type ReactNode} from "react";
import {ArrowRight,CheckCircle2,Circle,CircleDot,LayoutList,Columns3,Plus,Search,Inbox,CalendarDays} from "lucide-react";
import {enumLabel,statuses,type Issue} from "../services/work-board";
import type {ObjectiveSummary} from "../services/objectives";

type Props={
 rows:Issue[]; backlog:boolean; prefix:string;
 agentName:(id:string)=>string; avatar:(id:string)=>ReactNode;
 priority:(value:string)=>ReactNode; evidence:(issue:Issue)=>ReactNode;
 move:(id:string,status:Issue["status"])=>void;
 objectives:ObjectiveSummary[];
};
const Status=({value}:{value:Issue["status"]})=>{
 const Icon=value==="DONE"?CheckCircle2:value==="IN_PROGRESS"||value==="IN_REVIEW"?CircleDot:Circle;
 return <span className="desk-issue-status" data-status={value}><Icon size={13}/>{enumLabel(value)}</span>;
};
// No sprint entity exists in the current issue schema. History is an
// honest calendar-week filter by recorded creation date (Mon–Sun), not
// a reconstructed sprint membership or historical status snapshot.
export function issueWeek(value:string):string{
 const date=new Date(value);
 if(!Number.isFinite(date.getTime()))return "unknown";
 date.setDate(date.getDate()-(date.getDay()+6)%7);
 return [date.getFullYear(),String(date.getMonth()+1).padStart(2,"0"),String(date.getDate()).padStart(2,"0")].join("-");
}
function weekLabel(key:string):string{
 if(key==="unknown")return "Unknown creation date";
 const start=new Date(key+"T00:00:00"),end=new Date(start);
 end.setDate(end.getDate()+6);
 const format=(date:Date)=>date.toLocaleDateString(undefined,{month:"short",day:"numeric",year:"numeric"});
 return format(start)+" – "+format(end);
}
type Group={key:string;title:string;rows:Issue[]};
type BoardMode="List"|"Board"|"Backlog"|"History";
export function BoardView({rows,backlog,prefix,agentName,avatar,priority,evidence,move,objectives}:Props){
 const [query,setQuery]=useState(""),[filter,setFilter]=useState("All"),[view,setView]=useState<BoardMode>(backlog?"Backlog":"Board");
 // "All", "none" for standalone issues, or an objective's id.
 const [objective,setObjective]=useState("All"),[grouped,setGrouped]=useState(false);
 const weeks=[...new Set(rows.map(i=>issueWeek(i.createdAt)))].sort((a,b)=>a==="unknown"?1:b==="unknown"?-1:b.localeCompare(a));
 const [selectedWeek,setSelectedWeek]=useState("");
 const week=weeks.includes(selectedWeek)?selectedWeek:weeks[0]??"";
 const scope=rows.filter(x=>view==="Backlog"?x.status==="BACKLOG":view==="History"?issueWeek(x.createdAt)===week:x.status!=="BACKLOG");
 const columns=view==="Backlog"?["BACKLOG"] as const:view==="History"?statuses:statuses.filter(s=>s!=="BACKLOG");
 const choose=(next:BoardMode)=>{setView(next);setFilter("All")};
 const visible=scope.filter(x=>(filter==="All"||x.status===filter)&&(objective==="All"||(x.objective||"none")===objective)&&[x.issueKey,x.title,agentName(x.assignee),enumLabel(x.priority)].join(" ").toLowerCase().includes(query.trim().toLowerCase()));
 const named=objectives.filter(o=>visible.some(x=>x.objective===String(o.id)));
 const groups:Group[]=!grouped?[{key:"all",title:"",rows:visible}]:[
  ...named.map(o=>({key:String(o.id),title:o.key+" · "+o.title,rows:visible.filter(x=>x.objective===String(o.id))})),
  {key:"none",title:"No objective",rows:visible.filter(x=>!named.some(o=>String(o.id)===x.objective))},
 ].filter(g=>g.rows.length);
 const heading=(g:Group)=>g.title&&<h2 className="desk-group" data-board-group={g.key}>{g.title}<small>{g.rows.length}</small></h2>;
 const list=(visible:Issue[])=><div className="desk-table-scroll"><table><thead><tr><th>Key</th><th>Title</th><th>Status</th><th>Priority</th><th>Assignee</th><th>Created</th>{view==="Backlog"&&visible.some(x=>x.status==="BACKLOG")&&<th>Action</th>}</tr></thead><tbody>{visible.map(x=><tr key={x.id}><td><button className="desk-key" data-board-id={x.id}>{x.issueKey||x.id}</button></td><td><button className="desk-issue-title" data-board-id={x.id}>{x.title}</button><div className="desk-issue-evidence">{evidence(x)}</div></td><td><Status value={x.status}/></td><td><span className="desk-row-inline">{priority(x.priority)}{enumLabel(x.priority)}</span></td><td><span className="desk-row-inline">{avatar(x.assignee)}{agentName(x.assignee)}</span></td><td><small>{Number.isFinite(Date.parse(x.createdAt))?new Date(x.createdAt).toLocaleDateString():"—"}</small></td>{view==="Backlog"&&visible.some(x=>x.status==="BACKLOG")&&<td>{x.status==="BACKLOG"&&<button aria-label="Move to Working" onClick={()=>move(x.id,"TODO")}><ArrowRight size={15}/></button>}</td>}</tr>)}</tbody></table></div>;
 const board=(visible:Issue[])=><div className="wk-board desk-board">{columns.filter(s=>filter==="All"||s===filter).map(status=>{const records=visible.filter(x=>x.status===status);return <section className="wk-column" key={status} onDragOver={e=>e.preventDefault()} onDrop={e=>{e.preventDefault();move(e.dataTransfer.getData("text/plain"),status)}}><header><Status value={status}/><small>{records.length}</small><div className="wk-spacer"/><button data-board-new={status} aria-label={"Create issue in "+status}><Plus size={15}/></button></header>{records.map(x=><button className="wk-card" draggable onDragStart={e=>e.dataTransfer.setData("text/plain",x.id)} data-board-id={x.id} key={x.id}><div className="wk-card-top"><small>{x.issueKey||x.id}</small>{priority(x.priority)}</div><strong>{x.title}</strong><span className="wk-card-person">{avatar(x.assignee)}{agentName(x.assignee)}</span>{evidence(x)}</button>)}<button className="desk-add-issue" data-board-new={status}><Plus size={14}/> Add issue</button></section>})}</div>;
 return <div className="desk-work-page">
 <header className="desk-page-head"><div><h1>Working</h1><small>Issues across the engineering workflow</small></div><div className="desk-actions"><button data-board-prefix>{prefix}</button><button className="desk-primary" data-board-new={view==="Backlog"?"BACKLOG":"TODO"}><Plus size={15}/> New issue</button></div></header>
 <div className="desk-work-tools"><label className="desk-search"><Search size={14}/><input aria-label="Search issues" placeholder="Search issues…" value={query} onChange={e=>setQuery(e.target.value)}/></label>{view==="History"&&<select aria-label="Select issue week" value={week} onChange={e=>setSelectedWeek(e.target.value)}>{weeks.map(w=><option value={w} key={w}>{weekLabel(w)}</option>)}</select>}<select aria-label="Filter issue status" value={filter} onChange={e=>setFilter(e.target.value)}><option value="All">All statuses</option>{columns.map(s=><option value={s} key={s}>{enumLabel(s)}</option>)}</select><select aria-label="Filter by objective" value={objective} onChange={e=>setObjective(e.target.value)}><option value="All">All objectives</option>{objectives.map(o=><option value={o.id} key={o.id}>{o.key} · {o.title}</option>)}<option value="none">No objective</option></select><label className="desk-check"><input type="checkbox" checked={grouped} onChange={e=>setGrouped(e.target.checked)}/> Group by objective</label><small>{visible.length} of {scope.length} issues</small><div className="wk-spacer"/><div className="desk-segment" role="group" aria-label="Issue view"><button aria-pressed={view==="List"} onClick={()=>choose("List")}><LayoutList size={14}/> List</button><button aria-pressed={view==="Board"} onClick={()=>choose("Board")}><Columns3 size={14}/> Board</button><button aria-pressed={view==="Backlog"} onClick={()=>choose("Backlog")}><Inbox size={14}/> Backlog</button><button aria-pressed={view==="History"} onClick={()=>choose("History")}><CalendarDays size={14}/> History</button></div></div>
 {!scope.length?<section className="ae-empty"><span className="ae-empty-icon"><CircleDot size={25}/></span><h2>{view==="History"?"No issues in this week":view==="Backlog"?"No backlog issues":"No working issues yet"}</h2><p>{view==="History"?"Select another week to review past work.":"Create an issue to organize and start engineering work."}</p>{view!=="History"&&<button className="primary" data-board-new={view==="Backlog"?"BACKLOG":"TODO"}>+ New issue</button>}</section>:
 view!=="Board"?<section className="desk-issue-list"><div className="desk-card-header"><h2>{view==="Backlog"?"Backlog":view==="History"?"Created "+weekLabel(week):"Issues"}</h2><small>{visible.length} issues{view==="History"?" · current status":""}</small></div>{visible.length?groups.map(g=><Fragment key={g.key}>{heading(g)}{list(g.rows)}</Fragment>):<p className="desk-empty">No matching issues. Try a different search or status.</p>}</section>:
 groups.map(g=><Fragment key={g.key}>{heading(g)}{board(g.rows)}</Fragment>)}
 </div>;
}
