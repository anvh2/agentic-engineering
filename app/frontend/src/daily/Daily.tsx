import {cloneElement,useEffect,useState,useSyncExternalStore} from "react";
import {Activity,AlertCircle,ArrowUpRight,BookOpen,CheckCircle2,Clock3,GitPullRequest,Inbox,RefreshCw,ShieldCheck,Square,Workflow} from "lucide-react";
import type {ReactNode} from "react";
import type {ViewContext} from "../view-context";
import type {Agent} from "../types";
import {allExecutions,notice,revision,subscribe,stopIssue,totals,money,tokens,nativeRuntime} from "../services/issue-runtime";
import {issues,enumLabel,projectPrefix,saveIssue} from "../services/work-board";
import type {PermissionBlock,DecisionBlock} from "../services/chat-conversation";
import {conversationOf} from "../services/agent-chat";
import {consoles,stopPrompt} from "../services/harness-console";
import {confirmAction} from "../services/dialogs";
import {ProjectDeliveries} from "../wailsjs/go/cmd/DeliveryRuntime";
import {dbId,toDeliveryGroup,type DeliveryGroup,type DeliveryRepositoryView} from "../services/views";
import {checkPullRequest} from "../services/delivery";
import {pullRequestLines,type PullRequestStatusView} from "../services/pr-status";
import {playbooks,playbookDescription} from "./playbooks";
import "./daily.css";
import {ContextHandoff} from "./productivity";
import {Workspace} from "./workspace";

export const dailyPages=["Runtime Control","Pull Requests","Playbooks","Workspace","Context Handoff"] as const;
export const isDailyPage=(page:string)=>dailyPages.some(p=>p===page);
const harnesses:Agent[]=["CLAUDE","CODEX"];
const provider=(h:string)=>h==="CLAUDE"?"Claude Code":h==="CODEX"?"Codex":h||"Unavailable";
const time=(s?:string)=>s&&Number.isFinite(Date.parse(s))?new Date(s).toLocaleString():"Unavailable";
const titleFor=(ctx:ViewContext,id:string)=>ctx.getProject(id)?.name??(id?"Unknown project":"No project");
const message=(error:unknown)=>error instanceof Error?error.message:String(error);
const isDesktopDelivery=()=>Boolean((window as any).go?.cmd?.DeliveryRuntime);
const pending=(h:Agent)=>consoles[h].running?consoles[h].blocks.filter((b):b is PermissionBlock|DecisionBlock=>(b.kind==="permission"||b.kind==="decision")&&b.status==="pending"):[];
function Tag({children,tone="neutral"}:{children:ReactNode;tone?:string}){return <span className="daily-tag" data-tone={tone}><i/>{children}</span>}
function Empty({title,detail}:{title:string;detail:string}){return <div className="daily-empty"><Inbox size={23}/><strong>{title}</strong><small>{detail}</small></div>}
function Section({title,action,children}:{title:string;action?:ReactNode;children:ReactNode}){return <section className="daily-panel"><header><h2>{title}</h2>{action}</header>{children}</section>}
function Metric({label,value,detail}:{label:string;value:ReactNode;detail?:string}){return <div className="daily-metric"><small>{label}</small><strong data-numeric={typeof value==="number"}>{value}</strong>{detail&&<small>{detail}</small>}</div>}
function IssueLink({id,project,children}:{id:string;project:string;children:ReactNode}){return <button data-daily-issue={id} data-daily-project={project}>{children}<ArrowUpRight size={13}/></button>}
function ChatLink({h}:{h:Agent}){const k=consoles[h].chatKey;return <button data-daily-chat={h} data-daily-project={k?.project_id?String(k.project_id):"all"} data-daily-agent={k?.agent_id?String(k.agent_id):""} data-daily-conversation={k?.conversation_id?String(k.conversation_id):""}>Open chat <ArrowUpRight size={13}/></button>}
function useChatState(){const [,setVersion]=useState(0);useEffect(()=>{const update=()=>setVersion(v=>v+1);window.addEventListener("ae:daily-chat",update);return()=>window.removeEventListener("ae:daily-chat",update)},[])}
function ProjectFilter({ctx,value,onChange}:{ctx:ViewContext;value:string;onChange:(v:string)=>void}){return <label className="daily-filter">Project <select aria-label="Filter by project" value={value} onChange={e=>onChange(e.currentTarget.value)}><option value="all">All projects</option>{ctx.state.projects.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select></label>}
type PRRow={project:string;issueId:string;group:DeliveryGroup;repo:DeliveryRepositoryView};
const prKey=(r:PRRow)=>[r.project,r.issueId,r.group.id,r.repo.id,r.repo.prHead??"",r.repo.prUrl??""].join(":");
const checkedPRs=new Map<string,PullRequestStatusView>();
function usePRRows(ctx:ViewContext,enabled:boolean){
 const [rows,setRows]=useState<PRRow[]>([]),[loading,setLoading]=useState(false),[error,setError]=useState(""),[version,setVersion]=useState(0);
 const projectKey=JSON.stringify(ctx.state.projects.map(p=>p.id));
 useEffect(()=>{if(!enabled)return;let alive=true;if(!isDesktopDelivery()){setError("Delivery backend unavailable.");return}setLoading(true);setError("");
  void (async()=>{const next:PRRow[]=[];const failures:string[]=[];for(const project of ctx.state.projects){try{const groups=(await ProjectDeliveries(dbId(project.id))??[]).map(toDeliveryGroup);for(const group of groups)for(const repo of group.repositories)if(repo.prUrl)next.push({project:project.id,issueId:group.issueId,group,repo})}catch(e){failures.push(project.name+": "+message(e))}}
   if(alive){setRows(next);setError(failures.join(" · "));setLoading(false)}
  })();return()=>{alive=false}
 },[enabled,projectKey,version]);
 return {rows,loading,error,reload:()=>setVersion(v=>v+1)};
}
function AttentionInbox({ctx,filter,rows,loading,error}:{ctx:ViewContext;filter:string;rows:PRRow[];loading:boolean;error:string}){
 const scoped=issues().filter(i=>filter==="all"||i.project===filter);
 const executions=allExecutions().filter(x=>filter==="all"||x.projectId===filter);
 const chats=harnesses.filter(h=>consoles[h].running&&(filter==="all"||String(consoles[h].chatKey?.project_id??0)===filter));
 const reviews=scoped.filter(i=>i.status==="IN_REVIEW"),failed=executions.filter(x=>["FAILED","INTERRUPTED","QUARANTINED"].includes(x.phase)&&!x.active&&scoped.some(i=>i.id===x.issueId&&i.status!=="DONE"));
 const prFailures=rows.filter(r=>(filter==="all"||r.project===filter)&&checkedPRs.get(prKey(r))?.ci==="FAILED");
 const approvals=chats.flatMap(h=>pending(h).map(b=>({h,b})));
 const groups=[
  {key:"approvals",label:"Approvals",count:approvals.length,items:approvals.map(({h,b})=><div className="daily-row" key={h+":"+b.id}><AlertCircle className="daily-warn" size={16}/><div className="daily-grow"><b>{b.title||"Agent decision"}</b><small>{provider(h)} · {b.kind==="permission"?"Permission required":"Decision required"}</small></div><ChatLink h={h}/></div>)},
  {key:"reviews",label:"Owner review",count:reviews.length,items:reviews.map(i=><div className="daily-row" key={i.id}><div className="daily-grow"><b>{i.issueKey} · {i.title}</b><small>{titleFor(ctx,i.project)}</small></div><IssueLink id={i.id} project={i.project}>Review issue</IssueLink></div>)},
  {key:"failures",label:"Blocked / failed",count:failed.length,items:failed.map(x=><div className="daily-row" key={x.issueId}><div className="daily-grow"><b>{x.issueKey} · {x.title}</b><small>{titleFor(ctx,x.projectId)} · {x.error||x.detail||enumLabel(x.phase)}</small></div><IssueLink id={x.issueId} project={x.projectId}>Inspect</IssueLink></div>)},
  {key:"pr",label:"PR checks failed",count:prFailures.length,items:prFailures.map(r=><div className="daily-row" key={prKey(r)}><div className="daily-grow"><b>{r.repo.name}</b><small>{titleFor(ctx,r.project)} · Last checked {time(checkedPRs.get(prKey(r))?.checkedAt)}</small></div><button data-page="Pull Requests">View pull requests</button></div>)},
 ];
 const [selected,setSelected]=useState("");
 const [limit,setLimit]=useState(5);
 const active=groups.find(g=>g.key===selected&&g.count>0);
 const next=groups.find(g=>g.count>0);
 return <Section title="Needs attention" action={<small>{groups.reduce((n,g)=>n+g.count,0)} pending{loading?" · checking delivery records":error?" · delivery records unavailable":""}</small>}>
  <div className="overview-attention-grid">{groups.map(g=><button key={g.key} type="button" className="overview-attention-stat" data-attention={g.key} aria-expanded={active?.key===g.key} disabled={!g.count} onClick={()=>{setSelected(selected===g.key?"":g.key);setLimit(5)}}><strong data-pending={g.count>0}>{g.count}</strong><small>{g.label}</small>{g.count>0&&<ArrowUpRight size={13}/>}</button>)}</div>
  {!active&&next&&<div className="overview-attention-focus"><small>Next · {next.label}</small>{cloneElement(next.items[0],{className:"overview-focus-item"})}</div>}
  {active&&<div className="overview-attention-detail" aria-label={active.label}><div className="daily-list">{active.items.slice(0,limit)}</div>{active.items.length>limit&&<button onClick={()=>setLimit(v=>v+5)}>Show {Math.min(5,active.items.length-limit)} more</button>}</div>}
 </Section>;
}
export function OverviewAttention({ctx}:{ctx:ViewContext}){
 useSyncExternalStore(subscribe,revision);useChatState();
 const filter=ctx.nav.projectFilter||"all";
 const pr=usePRRows(ctx,true);
 return <div className="overview-attention daily-view"><AttentionInbox ctx={ctx} filter={filter} {...pr}/></div>;
}
function Runtime({ctx,filter}:{ctx:ViewContext;filter:string}){
 const active=allExecutions().filter(x=>x.active&&(filter==="all"||x.projectId===filter));
 const chats=harnesses.filter(h=>consoles[h].running&&(filter==="all"||String(consoles[h].chatKey?.project_id??0)===filter));
 const [busy,setBusy]=useState<string[]>([]),[feedback,setFeedback]=useState("");
 const stop=async(key:string,action:()=>Promise<void>)=>{if(busy.includes(key))return;setBusy(v=>[...v,key]);setFeedback("");try{if(!await confirmAction("Request stop for this Antra activity?","Stop"))return;await action();setFeedback("Stop requested. Check the runtime state for confirmation.")}catch(e){setFeedback(message(e))}finally{setBusy(v=>v.filter(k=>k!==key))}};
 return <><div className="daily-metrics"><Metric label="Active issue executions" value={active.length}/><Metric label="Active chat harnesses" value={chats.length}/><Metric label="Waiting on Owner" value={chats.reduce((n,h)=>n+pending(h).length,0)} /><Metric label="Process registry" value="Unavailable" detail="Backend integration pending"/></div>
 <div className="desk-runtime-top"><Section title="Native runtime status" action={<button data-page="Team">Harnesses</button>}><div className="daily-list">{harnesses.map(h=><div className="daily-row" key={h}><Activity size={17}/><div className="daily-grow"><b>{provider(h)}</b><small>{consoles[h].running?"Chat activity observed":"No active chat observed"}</small></div><Tag tone={consoles[h].running?"warning":"neutral"}>{consoles[h].running?"Active":"No active chat"}</Tag></div>)}</div><p className="daily-note">Only observed Antra activity is shown; provider process state requires backend evidence.</p></Section><Section title="Pending owner decisions">{chats.some(h=>pending(h).length)?chats.flatMap(h=>pending(h).map(b=><div className="daily-row" key={h+":"+b.id}><AlertCircle className="daily-warn" size={17}/><div className="daily-grow"><b>{b.title||"Agent decision"}</b><small>{provider(h)} · {b.kind==="permission"?"Permission requested":"Decision required"}</small></div><Tag tone="warning">Waiting</Tag><ChatLink h={h}/></div>)):<Empty title="No pending requests" detail="Observed chat permission and decision requests will appear here."/>}</Section></div>
 <Section title="Subscription quota" action={<button data-page="Usage & Cost">Usage & cost</button>}><div className="daily-provider-grid">{harnesses.map(h=><div className="daily-provider" key={h}><div><strong>{provider(h)}</strong><Tag tone={consoles[h].running?"warning":"neutral"}>{consoles[h].running?"Chat active":"No active chat observed"}</Tag></div><small>Session quota</small><strong>Unavailable</strong><small>Weekly quota</small><strong>Unavailable</strong></div>)}</div><p className="daily-note">Subscription quota is not inferred from tokens or reported cost. Configured application budget: {ctx.state.settings.budgetCents>0?"$"+(ctx.state.settings.budgetCents/100).toFixed(2)+" · "+(ctx.state.settings.budgetEnforcement??"WARN"):"Not configured"}. <button data-page="Settings">Budget settings</button></p></Section>
 <Section title="Active issue executions" action={<small>Current attempt</small>}>{active.length?<div className="daily-table-wrap"><table className="daily-table"><thead><tr><th>Issue / project</th><th>Agent / provider</th><th>Status</th><th>Reported usage</th><th>Actions</th></tr></thead><tbody>{active.map(x=>{const current=x.runs.filter(r=>r.current),run=[...current].reverse().find(r=>r.state==="RUNNING")??current.at(-1),sum=totals(current);return <tr key={x.issueId}><td><b>{x.issueKey} · {x.title}</b><small>{titleFor(ctx,x.projectId)} · Attempt {x.attempt}</small></td><td>{run?.agentName||x.assignee.name||"Unavailable"}<small>{provider(run?.harness||x.assignee.harness)} · {run?.requestedModel||"Model unavailable"}</small></td><td><Tag tone="warning">{enumLabel(x.phase)}</Tag><small>{time(x.updatedAt)}</small>{notice(x.issueId)&&<small role="alert">{notice(x.issueId)}</small>}</td><td>{money(sum.cost)}<small>{tokens(sum.input)} input · {tokens(sum.output)} output</small><small>{sum.costRuns}/{sum.runs} turns with cost</small></td><td><div className="daily-actions"><IssueLink id={x.issueId} project={x.projectId}>Details</IssueLink><button className="daily-stop" disabled={busy.includes(x.issueId)||["STOPPING","ACCEPTING"].includes(x.phase)} onClick={()=>void stop(x.issueId,async()=>{if(!allExecutions().some(v=>v.issueId===x.issueId&&v.active&&v.attempt===x.attempt&&!["STOPPING","ACCEPTING"].includes(v.phase)))throw Error("Execution attempt changed; refresh before stopping.");await stopIssue(x.issueId);if(notice(x.issueId))throw Error(notice(x.issueId))})}><Square size={12}/> Stop</button></div></td></tr>})}</tbody></table></div>:<Empty title="No active issue executions observed" detail="This view uses the existing issue runtime snapshot."/>}</Section>
 <Section title="Active chat activity">{chats.length?chats.map(h=><div className="daily-row" key={h}><Activity size={18}/><div className="daily-grow"><b>{ctx.state.agentProfiles?.[String(consoles[h].chatKey?.agent_id)]?.name||provider(h)}</b><small>{titleFor(ctx,String(consoles[h].chatKey?.project_id||""))} · {consoles[h].activity||"Active chat"} · Session {consoles[h].liveSessionId||"Unavailable"}</small></div><Tag tone="warning">{pending(h).length?"Waiting for Owner":"Active"}</Tag><ChatLink h={h}/><button className="daily-stop" disabled={busy.includes(h)} onClick={()=>{const key=consoles[h].chatKey;void stop(h,async()=>{if(!consoles[h].running||consoles[h].chatKey!==key)throw Error("Chat activity changed; refresh before stopping.");if(key?.agent_id&&key.conversation_id)conversationOf(String(key.agent_id),key.project_id?String(key.project_id):"all",String(key.conversation_id)).cancelled=true;await stopPrompt(h);window.dispatchEvent(new Event("ae:daily-chat"))})}}>Stop</button></div>):<Empty title="No active chat observed" detail="Antra chat activity appears here while a turn is active."/>}</Section>
 {feedback&&<p role="status" className="daily-note">{feedback}</p>}
 <Section title="Runtime safety"><div className="daily-row"><ShieldCheck size={20}/><div className="daily-grow"><b>Global emergency stop</b><small>Requires an authoritative backend process registry and retry cancellation. Individual stop actions above use existing runtime APIs.</small></div><button disabled title="Backend integration required"><Square size={13}/> Stop all</button></div><div className="daily-row"><div className="daily-grow"><b>Orphan processes, heartbeat and pending retries</b><small>Not available from the current frontend runtime contract.</small></div><Tag>Unavailable</Tag></div></Section></>
}
function PullRequests({ctx,filter,rows,loading,error,reload}:{ctx:ViewContext;filter:string;rows:PRRow[];loading:boolean;error:string;reload:()=>void}){
 const [checking,setChecking]=useState<string[]>([]),[errors,setErrors]=useState<Record<string,string>>({}),[,render]=useState(0),[search,setSearch]=useState(""),[prFilter,setPRFilter]=useState("All");
 const visible=rows.filter(r=>(filter==="all"||r.project===filter)&&[r.repo.name,r.repo.prUrl,r.repo.branch,r.issueId,titleFor(ctx,r.project)].join(" ").toLowerCase().includes(search.toLowerCase()));
 const shown=visible.filter(r=>{
 const state=checkedPRs.get(prKey(r))?.state?.toUpperCase();
 return prFilter==="All"||prFilter==="Not checked"&&!state||prFilter==="Open"&&state==="OPEN"||prFilter==="Closed"&&["CLOSED","MERGED"].includes(state||"");
 });
 const check=async(r:PRRow)=>{const key=prKey(r);setChecking(v=>[...v,key]);setErrors(v=>({...v,[key]:""}));try{checkedPRs.set(key,await checkPullRequest(r.project,r.issueId,r.repo.id));render(v=>v+1)}catch(e){checkedPRs.delete(key);setErrors(v=>({...v,[key]:message(e)}))}finally{setChecking(v=>v.filter(k=>k!==key))}};
 const safeURL=(s?:string)=>{try{const u=new URL(s??"");return u.protocol==="https:"&&!u.username&&!u.password?u.href:""}catch{return ""}};
 return <><div className="daily-metrics"><Metric label="Linked pull requests" value={visible.length} detail="Latest delivery records"/><Metric label="Failed checks" value={visible.filter(r=>checkedPRs.get(prKey(r))?.ci==="FAILED").length}/><Metric label="Not checked" value={visible.filter(r=>!checkedPRs.has(prKey(r))).length}/><Metric label="Changes requested" value={visible.filter(r=>checkedPRs.get(prKey(r))?.approvals==="CHANGES_REQUESTED").length}/></div>
 <div className="desk-segment" role="group" aria-label="Pull request status">{["All","Open","Closed","Not checked"].map(s=><button key={s} aria-pressed={prFilter===s} onClick={()=>setPRFilter(s)}>{s}</button>)}</div><Section title="Pull request inbox" action={<div className="daily-actions"><input aria-label="Search pull requests" placeholder="Search PRs…" value={search} onChange={e=>setSearch(e.currentTarget.value)}/><button disabled={loading} onClick={reload}><RefreshCw size={14}/> {loading?"Loading…":"Reload deliveries"}</button></div>}>
 {error&&<p role="alert" className="daily-error">{error}</p>}{loading&&<p role="status" className="daily-note">Reading linked delivery records…</p>}
 {!shown.length&&!loading?<Empty title={visible.length?"No matching pull requests":"No linked pull requests"} detail={visible.length?"Change the status filter or check GitHub to update results.":"Draft pull requests created through delivery appear here. External PR discovery is pending."}/>:shown.map(r=>{const key=prKey(r),s=checkedPRs.get(key),url=safeURL(r.repo.prUrl),i=issues().find(i=>i.id===r.issueId);return <article className="daily-pr" key={key}><div className="daily-row"><GitPullRequest size={21}/><div className="daily-grow"><b>{r.repo.name||r.repo.path} {s?.number?"#"+s.number:""}</b><small>{titleFor(ctx,r.project)} · {i?.issueKey||"Issue "+r.issueId} · {r.repo.branch||"Unavailable"} → {r.repo.targetBranch||"Unavailable"}</small><small>Delivered HEAD: {r.repo.prHead||r.repo.commit||"Unavailable"}</small></div><Tag>{s?enumLabel(s.state||"UNKNOWN"):"Not checked"}</Tag><button disabled={checking.includes(key)} onClick={()=>void check(r)}><RefreshCw size={13}/> {checking.includes(key)?"Checking…":"Check GitHub"}</button>{url&&<a data-external-link href={url}>Open PR <ArrowUpRight size={13}/></a>}</div>
 {errors[key]&&<p role="alert" className="daily-error">{errors[key]}</p>}
 {s&&<><div className="daily-pr-status">{pullRequestLines(s).map(line=><div key={line.label}><small>{line.label}</small><Tag tone={line.tone}>{line.value}</Tag></div>)}</div><small className="daily-note">Last checked {time(s.checkedAt)}. Status is a snapshot, not a new acceptance verdict.</small></>}
 <div className="daily-actions daily-pr-footer"><IssueLink id={r.issueId} project={r.project}>View issue / delivery</IssueLink><button disabled title="Requires CI logs and authorized execution integration">Fix CI with agent</button><button disabled title="Requires review comment integration">Address review comments</button></div></article>})}
 <p className="daily-note">Checks are read-only and manual. Delivery remains complete after draft PR creation; merging and automated remediation are not performed here.</p></Section></>
}
function Playbooks({ctx}:{ctx:ViewContext}){
 const [selected,setSelected]=useState(playbooks[0].id),[project,setProject]=useState(ctx.getProject(ctx.nav.projectFilter)?.id||ctx.state.projects[0]?.id||""),[repo,setRepo]=useState(""),[scope,setScope]=useState(""),[feedback,setFeedback]=useState(""),[busy,setBusy]=useState(false);
 const p=playbooks.find(p=>p.id===selected)!,prj=ctx.getProject(project),repos=ctx.state.repos.filter(r=>prj?.repos.includes(r.id)),repository=repos.find(r=>r.id===repo);
 const description=playbookDescription(p,scope,repository?repository.name:"All linked repositories");
 const create=async()=>{if(busy||!prj||!scope.trim()||!nativeRuntime())return;setBusy(true);setFeedback("");try{if(!await confirmAction("Create a backlog issue from this playbook? No agent will be started.","Create issue"))return;const saved=await saveIssue({id:crypto.randomUUID(),revision:0,issueKey:projectPrefix(prj.id,prj.name,prj.issuePrefix),project:prj.id,createdAt:new Date().toISOString(),comments:[],title:p.title+": "+scope.trim().split("\n")[0].slice(0,100),description,assignee:"Unassigned",reviewer:"Unassigned",repository:"",repositories:repository?[repository.id]:[],status:"BACKLOG",priority:"NO_PRIORITY",workspacePolicy:"ISOLATED",commitPolicy:"NO_COMMITS"});setFeedback("Created "+saved.issueKey+". Assign agents and start from Working.")}catch(e){setFeedback(message(e))}finally{setBusy(false)}};
 return <div className="daily-playbook-layout desk-playbook-layout"><Section title="Library" action={<small>8 built-in templates</small>}><div className="daily-playbooks">{playbooks.map(item=><button className={"daily-playbook"+(selected===item.id?" selected":"")} key={item.id} onClick={()=>{setSelected(item.id);setFeedback("")}} aria-pressed={selected===item.id}><BookOpen size={18}/><span><strong>{item.title}</strong><small>{item.summary}</small></span></button>)}</div></Section>
 <Section title={p.title} action={<Tag>v1</Tag>}><p>{p.summary}</p><h3>Workflow preview</h3><ol className="daily-steps">{p.steps.map(s=><li key={s}>{s}</li>)}</ol><h3>Expected output</h3><p>{p.output}</p><div className="daily-form"><label>Project<select value={project} onChange={e=>{setProject(e.currentTarget.value);setRepo("");setFeedback("")}}><option value="">Select project</option>{ctx.state.projects.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select></label><label>Repository<select value={repo} onChange={e=>setRepo(e.currentTarget.value)}><option value="">All linked repositories</option>{repos.map(r=><option key={r.id} value={r.id}>{r.name}</option>)}</select></label><label>Task scope<textarea rows={4} value={scope} onChange={e=>setScope(e.currentTarget.value)} placeholder="Describe the objective, constraints and acceptance criteria…"/></label><details><summary>Preview generated issue description</summary><pre>{description}</pre></details><div className="daily-actions"><button onClick={async()=>{try{await navigator.clipboard.writeText(description);setFeedback("Copied playbook description.")}catch{setFeedback("Clipboard unavailable. Select the preview text to copy.")}}}>Copy description</button><button className="primary" disabled={!prj||!scope.trim()||busy||!nativeRuntime()} onClick={()=>void create()}>{busy?"Creating…":"Create backlog issue"}</button></div>{feedback&&<small role="status">{feedback}</small>}<p className="daily-note">A template creates an ordinary backlog issue with no assignee and does not start inference. Custom playbook storage and automated workflow execution are pending backend integration.</p></div></Section></div>
}
const labels:Record<string,string>={"Runtime Control":"Observe current activity and request a stop without launching inference.","Pull Requests":"Track delivered pull requests and check their GitHub status.","Playbooks":"Start repeatable engineering work from a reusable template.","Context Handoff":"Prepare a scoped, reviewable handoff for the next session."};
export function Daily({ctx}:{ctx:ViewContext}){
 useSyncExternalStore(subscribe,revision);useChatState();
 const [filter,setFilter]=useState("all");
 const page=ctx.nav.page;
 const pr=usePRRows(ctx,page==="Pull Requests");
 if(page==="Workspace")return <Workspace ctx={ctx}/>;
 return <div className="daily-view"><header className="daily-header"><div><h1>{page}</h1><small>{labels[page]}</small></div>{["Runtime Control","Pull Requests"].includes(page)&&<ProjectFilter ctx={ctx} value={filter} onChange={setFilter}/>}</header>
 {page==="Runtime Control"?<Runtime ctx={ctx} filter={filter}/>:page==="Pull Requests"?<PullRequests ctx={ctx} filter={filter} {...pr}/>:page==="Context Handoff"?<ContextHandoff ctx={ctx}/>:<Playbooks ctx={ctx}/>}</div>
}

