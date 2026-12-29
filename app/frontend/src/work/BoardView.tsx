import {Fragment,useReducer,type ReactNode} from "react";
import {ArrowRight,CheckCircle2,Circle,CircleDot,Plus,Search} from "lucide-react";
import {enumLabel,statuses,type Issue} from "../services/work-board";
import type {ObjectiveSummary} from "../services/objectives";
import type {WorkingView} from "../components/working-header";

type Props={
 project:string; view:Exclude<WorkingView,"Objectives">; rows:Issue[];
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
// What the Owner looks for in a project's issues. It is kept while an issue is
// open or another page is shown, so coming back finds the same list.
interface Filters {query:string;status:string;objective:string;week:string}
const kept=new Map<string,Filters>();
function filtersOf(project:string):Filters{
 let filters=kept.get(project);
 if(!filters){filters={query:"",status:"All",objective:"All",week:""};kept.set(project,filters);}
 return filters;
}
export function BoardView({project,view,rows,agentName,avatar,priority,evidence,move,objectives}:Props){
 const [,redraw]=useReducer((n:number)=>n+1,0);
 const filters=filtersOf(project),set=(change:Partial<Filters>)=>{Object.assign(filters,change);redraw();};
 // "All", "grouped" by objective, "none" for standalone issues, or an objective's id.
 const {query,objective}=filters,grouped=objective==="grouped";
 const weeks=[...new Set(rows.map(i=>issueWeek(i.createdAt)))].sort((a,b)=>a==="unknown"?1:b==="unknown"?-1:b.localeCompare(a));
 const week=weeks.includes(filters.week)?filters.week:weeks[0]??"";
 const scope=rows.filter(x=>view==="Backlog"?x.status==="BACKLOG":view==="History"?issueWeek(x.createdAt)===week:x.status!=="BACKLOG");
 const columns=view==="History"?statuses:statuses.filter(s=>s!=="BACKLOG");
 // The board's columns and the backlog already say the status; only the
 // views that mix them in one table filter by it.
 const mixed=view==="List"||view==="History",status=mixed?columns.find(s=>s===filters.status)??"All":"All";
 const visible=scope.filter(x=>(status==="All"||x.status===status)&&(objective==="All"||grouped||(x.objective||"none")===objective)&&[x.issueKey,x.title,agentName(x.assignee),enumLabel(x.priority)].join(" ").toLowerCase().includes(query.trim().toLowerCase()));
 const filtered=Boolean(query.trim())||status!=="All"||objective!=="All"&&!grouped;
 const named=objectives.filter(o=>visible.some(x=>x.objective===String(o.id)));
 const groups:Group[]=!grouped?[{key:"all",title:"",rows:visible}]:[
  ...named.map(o=>({key:String(o.id),title:o.key+" · "+o.title,rows:visible.filter(x=>x.objective===String(o.id))})),
  {key:"none",title:"No objective",rows:visible.filter(x=>!named.some(o=>String(o.id)===x.objective))},
 ].filter(g=>g.rows.length);
 const heading=(g:Group)=>g.title&&<h2 className="desk-group" data-board-group={g.key}>{g.title}<small>{g.rows.length}</small></h2>;
 const list=(visible:Issue[])=><div className="desk-table-scroll"><table><thead><tr><th>Key</th><th>Title</th><th>Status</th><th>Priority</th><th>Assignee</th><th>Created</th>{view==="Backlog"&&<th>Action</th>}</tr></thead><tbody>{visible.map(x=><tr key={x.id}><td><button className="desk-key" data-board-id={x.id}>{x.issueKey||x.id}</button></td><td><button className="desk-issue-title" data-board-id={x.id}>{x.title}</button><div className="desk-issue-evidence">{evidence(x)}</div></td><td><Status value={x.status}/></td><td><span className="desk-row-inline">{priority(x.priority)}{enumLabel(x.priority)}</span></td><td><span className="desk-row-inline">{avatar(x.assignee)}{agentName(x.assignee)}</span></td><td><small>{Number.isFinite(Date.parse(x.createdAt))?new Date(x.createdAt).toLocaleDateString():"—"}</small></td>{view==="Backlog"&&<td><button aria-label="Move to Working" onClick={()=>move(x.id,"TODO")}><ArrowRight size={15}/></button></td>}</tr>)}</tbody></table></div>;
 // A new issue in the column of an open objective belongs to that objective.
 const joins=(key:string)=>objectives.find(o=>String(o.id)===key&&o.stage!=="ACCEPTED")?.id;
 const board=({key,rows:visible}:Group)=><div className="wk-board desk-board">{columns.map(status=>{const records=visible.filter(x=>x.status===status);return <section className="wk-column" key={status} onDragOver={e=>e.preventDefault()} onDrop={e=>{e.preventDefault();move(e.dataTransfer.getData("text/plain"),status)}}><header><Status value={status}/><small>{records.length}</small><div className="wk-spacer"/><button data-board-new={status} data-board-objective={joins(grouped?key:objective)} aria-label={"Create issue in "+status}><Plus size={15}/></button></header>{records.map(x=><button className="wk-card" draggable onDragStart={e=>e.dataTransfer.setData("text/plain",x.id)} data-board-id={x.id} key={x.id}><div className="wk-card-top"><small>{x.issueKey||x.id}</small>{priority(x.priority)}</div><strong>{x.title}</strong><span className="wk-card-person">{avatar(x.assignee)}{agentName(x.assignee)}</span>{evidence(x)}</button>)}</section>})}</div>;
 return <div className={"desk-work-page"+(grouped?" desk-grouped":"")}>
 <div className="desk-work-tools">
  <label className="desk-search"><Search size={14}/><input aria-label="Search issues" placeholder="Search issues…" value={query} onChange={e=>set({query:e.target.value})}/></label>
  {view==="History"&&<select aria-label="Select issue week" title="Issues by the week they were created, with their current status" value={week} onChange={e=>set({week:e.target.value})}>{weeks.map(w=><option value={w} key={w}>{w==="unknown"?weekLabel(w):"Created "+weekLabel(w)}</option>)}</select>}
  {mixed&&<select aria-label="Filter issue status" value={status} onChange={e=>set({status:e.target.value})}><option value="All">All statuses</option>{columns.map(s=><option value={s} key={s}>{enumLabel(s)}</option>)}</select>}
  {objectives.length>0&&<select aria-label="Filter by objective" value={objective} onChange={e=>set({objective:e.target.value})}><option value="All">All objectives</option><option value="grouped">Group by objective</option>{objectives.map(o=><option value={o.id} key={o.id}>{o.key} · {o.title}</option>)}<option value="none">No objective</option></select>}
  {filtered&&<><small>{visible.length} of {scope.length} issues</small><button type="button" data-board-clear onClick={()=>set({query:"",status:"All",objective:"All"})}>Clear</button></>}
 </div>
 {!scope.length?<section className="ae-empty"><span className="ae-empty-icon"><CircleDot size={25}/></span><h2>{view==="History"?"No issues in this week":view==="Backlog"?"No backlog issues":"No working issues yet"}</h2><p>{view==="History"?"Select another week to review past work.":"Create an issue to organize and start engineering work."}</p>{view!=="History"&&<button className="primary" data-board-new={view==="Backlog"?"BACKLOG":"TODO"}>+ New issue</button>}</section>:
 !visible.length?<p className="desk-empty">No matching issues. Try a different search or filter.</p>:
 view!=="Board"?<section className="desk-issue-list">{groups.map(g=><Fragment key={g.key}>{heading(g)}{list(g.rows)}</Fragment>)}</section>:
 groups.map(g=><Fragment key={g.key}>{heading(g)}{board(g)}</Fragment>)}
 </div>;
}
