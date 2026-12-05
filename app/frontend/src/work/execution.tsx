// Live execution sections of the issue detail. Everything shown comes from the
// native runtime; values a harness did not report are shown as unavailable.
import React,{useState} from "react";
import {ChevronRight, Activity, RotateCw, Play, Check, Square, MoreHorizontal, GitBranch, Terminal, FileText, ShieldCheck} from "lucide-react";
import {acceptIssue,budgetStatus,money,startIssue,stopIssue,tokens,totals,type Execution} from "../services/issue-runtime";
import type {Issue} from "../services/work-board";
import type {AppState} from "../types";

const phaseLabels:Record<string,string>={PREPARING:"Preparing",IMPLEMENTING:"Implementing",REVIEWING:"Reviewing",REVISING:"Revising",RESPONDING:"Responding",STOPPING:"Stopping",ACCEPTING:"Accepting",IN_REVIEW:"Ready for your review",ACCEPTED:"Accepted",STOPPED:"Stopped",FAILED:"Failed",INTERRUPTED:"Interrupted by restart"};
export const phaseLabel=(phase?:string)=>phase?phaseLabels[phase]??phase:"";
const time=(at?:string)=>at?new Date(at).toLocaleString():"";
const short=(commit?:string)=>commit?commit.slice(0,10):"";

const executionButton:React.CSSProperties={display:"inline-flex",flexDirection:"row",alignItems:"center",justifyContent:"center",gap:6,height:32,minHeight:32,padding:"0 10px",whiteSpace:"nowrap"};

export function ExecutionStatus({issue,run,state,notice,onViewReport}:{issue:Issue;run?:Execution;state:AppState;notice:string;onViewReport?:()=>void}){
 const [note,setNote]=useState("");
 const [showMore,setShowMore]=useState(false);
 // The webview has no reliable confirm dialog, so the choice is confirmed here.
 const [confirmFresh,setConfirmFresh]=useState("");
 const budget=budgetStatus(run?.runs??[],state.settings.budgetCents);
 const phase=run?.phase??"";
 const retry=phase==="FAILED"||phase==="STOPPED"||phase==="INTERRUPTED";
 const idle=!run&&!retry&&issue.status==="IN_PROGRESS";
 return <div className="wk-run-status" data-phase={phase||"none"}>
  {phase?<div className="wk-status-line"><strong className="wk-run-state" data-state={phase==="FAILED"?"failed":phase==="ACCEPTED"?"succeeded":"unknown"}>{phaseLabel(phase)}</strong>{run&&<small>Attempt {run.attempt}</small>}</div>:<p className="wk-unavailable">Move the issue to In Progress to run the assignee and reviewer.</p>}
  {run&&<small>{(run.runs??[]).length} turns · {run.reviewRounds}/{run.maxReviewRounds} review rounds</small>}
  {run?.active&&<small>{run.detail}</small>}
  {run?.error&&<p className="wk-error">{run.error}</p>}
  {phase==="INTERRUPTED"&&<p className="wk-unavailable">The previous app session ended while this execution was active.</p>}
  {Boolean(run?.pendingComments)&&<small>{run!.pendingComments} comment(s) waiting for delivery</small>}
  {budget&&<small className={budget.exceeded?"wk-error":undefined}>{budget.exceeded?"Over budget: ":"Budget: "}{money(budget.spent)} of {money(budget.limit)} estimated{budget.costRuns<budget.runs?` (cost reported by ${budget.costRuns} of ${budget.runs} runs)`:""}</small>}
  {phase==="IN_REVIEW"&&<input aria-label="Acceptance note" placeholder="Acceptance note (optional)" value={note} onChange={e=>setNote(e.target.value)}/>}
  <div className="wk-run-actions" style={{display:"flex",gap:6,alignItems:"center"}}>
   {phase==="IN_REVIEW"&&<button type="button" className="wk-primary" style={executionButton} onClick={()=>void acceptIssue(issue.id,note)}><Check size={14}/>Accept</button>}
   {(run?.active||phase==="IN_REVIEW")&&<button type="button" style={executionButton} disabled={phase==="STOPPING"||phase==="ACCEPTING"} onClick={()=>void stopIssue(issue.id)}><Square size={14}/>Stop</button>}
   {(retry||idle)&&<button type="button" className="wk-primary" style={{...executionButton,flex:1}} onClick={()=>void startIssue(issue.id,state)}>{retry?<RotateCw size={14}/>:<Play size={14}/>} {retry?"Retry":"Run"}</button>}
   {retry&&confirmFresh!==issue.id&&<button type="button" aria-label="More execution actions" aria-expanded={showMore} style={{...executionButton,width:32,flex:"0 0 32px",padding:0}} onClick={()=>setShowMore(v=>!v)}><MoreHorizontal size={16}/></button>}
  </div>
  {retry&&showMore&&confirmFresh!==issue.id&&<div className="wk-run-actions"><button type="button" style={executionButton} onClick={()=>{setShowMore(false);setConfirmFresh(issue.id)}}>Start fresh…</button></div>}
  <div className="wk-run-actions" style={{display:"flex",gap:6}}>{onViewReport&&<button type="button" style={{...executionButton,flex:"1 1 0",minWidth:0,padding:"0 4px"}} onClick={onViewReport}><FileText size={14}/>View report</button>}<button type="button" style={{...executionButton,flex:"1 1 0",minWidth:0,padding:"0 4px"}} data-view-trace={issue.id}><Activity size={14}/>View trace</button></div>
  {retry&&confirmFresh===issue.id&&<div className="wk-run-actions">
   <small>New worktrees and native sessions. Earlier worktrees, runs and evidence are kept; earlier messages and reviews leave this view.</small>
   <button type="button" onClick={()=>{setConfirmFresh("");void startIssue(issue.id,state,true)}}>Start fresh</button>
   <button type="button" onClick={()=>setConfirmFresh("")}>Cancel</button>
  </div>}
  {notice&&<p className="wk-notice" role="status">{notice}</p>}
 </div>;
}

// A sum over some runs only is a lower bound; say which share it covers.
const partialRuns=(covered:number,runs:number)=>covered>0&&covered<runs?` (${covered}/${runs} runs)`:"";

export function AgentLog({run,duty,children}:{run?:Execution;duty:"assignee"|"reviewer";children:React.ReactNode}){
 const runs=(run?.runs??[]).filter(r=>r.duty?.toLowerCase()===duty);
 const sum=totals(runs);
 const cost=sum.cost==null?"Unavailable":money(sum.cost)+(sum.costRuns<sum.runs?` (${sum.costRuns}/${sum.runs} runs)`:"");
 const latest=runs[runs.length-1];
 return <details className="wk-execution">
  <summary className="wk-execution-head">{children}<small className="wk-run-state" data-state={latest?stateKey(latest.state):"unknown"} title={latest?`Latest turn: ${latest.purpose}`:"No matching native run for this member"}>{latest?stateLabel(latest.state):(run?.runs??[]).length?"No matching turns":"Not started"}</small><ChevronRight className="wk-disclosure" size={14}/></summary>
  <div className="wk-execution-body">
   <div className="wk-execution-metrics">{([["Input tokens",tokens(sum.input)+partialRuns(sum.inputRuns,sum.runs)],["Output tokens",tokens(sum.output)+partialRuns(sum.outputRuns,sum.runs)],["Est. cost",cost],["Runs",String(runs.length)]] as const).map(([label,value])=><div key={label}><small>{label}</small><div>{runs.length?value:"—"}</div></div>)}</div>
   {!runs.length&&<p className="wk-unavailable">{(run?.runs??[]).length?"No matching turns for this member.":"No native run yet."}</p>}
   {runs.map((r,i)=><details className="wk-run" key={r.turnId}>
    <summary><span>#{i+1} {r.purpose}</span><small className="wk-run-state" data-state={stateKey(r.state)}>{stateLabel(r.state)}</small></summary>
    <small>{r.harness} · started {time(r.startedAt)}{r.endedAt?` · ${Math.max(0,Math.round((+new Date(r.endedAt)-+new Date(r.startedAt))/1000))}s`:""} · {r.events} events</small>
    <small>Context: {r.context?.injectedBootstrapBytes ?? "Unknown"} bootstrap bytes injected · {r.context?.phasePromptBytes ?? "Unknown"} prompt bytes · {r.context?.nativeRequests ?? "Unknown"} observed requests · {r.context?.nativeToolCalls ?? "Unknown"} tool calls · {r.context?.mcpResponseBytes ?? "Unknown"} MCP response bytes · {r.context?.knowledgeReads ?? "Unknown"} observed knowledge reads</small>
    {(r.usage??[]).length?r.usage.map((u,k)=><small key={k}>{u.model||"Model unavailable"}: {tokens(u.uncachedInput)} uncached · {tokens(u.cacheRead)} cache read · {tokens(u.cacheWrite)} cache creation · {tokens(u.outputTokens)} out · {tokens(u.reasoning)} reasoning · {money(u.costUsd)} API estimate</small>):<small>Token usage and cost: Unavailable</small>}
    <small>Knowledge {r.knowledgeVersion||"Unavailable"} · Turn {r.turnId}</small>
    {r.nativeSessionId&&<small>Native session {r.nativeSessionId}</small>}
    {r.evidencePath&&<small>Events: {r.evidencePath} · SHA-256 {short(r.evidenceSha256)}</small>}
    {r.error&&<p className="wk-error">{r.error}</p>}
    {r.finalText&&<pre>{r.finalText}</pre>}
   </details>)}
  </div>
 </details>;
}

const deliveryNotes:Record<string,string>={
 IN_PLACE:"Delivered in the selected checkout.",
 APPLIES:"Applies cleanly to your checkout.",
 CONFLICTS:"Conflicts with commits in your checkout; resolve the conflict when applying.",
 LOCAL_CHANGES:"Your checkout has uncommitted changes in these files; commit or stash them before applying.",
};
function DeliveryNote({repository,accepted}:{repository:Execution["repositories"][number];accepted:boolean}){
 const note=deliveryNotes[repository.delivery]??"";
 const apply=accepted&&repository.delivery!=="IN_PLACE"&&repository.assigneeDir!==repository.path;
 if(!note&&!apply)return null;
 return <small>{note}{apply&&<> Apply: <code>git -C {repository.path} cherry-pick {repository.snapshotCommit}</code></>}</small>;
}

export function Evidence({run}:{run?:Execution}){
 const [selection,setSelection]=useState({issueId:"",turnId:""});
 const turns=run?.runs??[];
 const selected=selection.issueId===run?.issueId?turns.find(t=>t.turnId===selection.turnId):undefined;
 const repositories=run?.repositories??[],reviews=run?.reviews??[];
 const commands=(run?.commands??[]).filter(c=>!selected||c.turnId===selected.turnId);
 const summary=run?.tasks?.[0]?.summary;
 return <section className="wk-evidence"><h3>Evidence</h3>
  {!run?<p className="wk-unavailable">Git diff and test evidence appear after the first run.</p>:<div className="wk-evidence-body">
   <select aria-label="Filter evidence by turn" style={{width:"100%",minWidth:0}} value={selected?.turnId??""} onChange={event=>setSelection({issueId:run.issueId,turnId:event.target.value})}>
    <option value="">All turns</option>
    {turns.map((turn,index)=><option key={turn.turnId} value={turn.turnId}>#{index+1} · {turn.agentName} · {turn.purpose}</option>)}
   </select>
   {selected&&<small>Commands and native evidence are filtered by turn. Other groups show execution-level evidence.</small>}
   <details className="wk-evidence-group"><summary style={{display:"flex",alignItems:"center",gap:10,minHeight:36,cursor:"pointer",listStyle:"none"}}><GitBranch size={15} style={{flexShrink:0,opacity:.65}}/><span style={{flex:1,minWidth:0}}>Git changes</span><small>{repositories.reduce((count,r)=>count+(r.files??[]).length,0)} files</small><ChevronRight className="wk-disclosure" size={14}/></summary>
   {!repositories.length&&<small>No repository evidence yet.</small>}
   {repositories.map(r=><section key={r.path}>
    <strong>{r.name}</strong>
    {(r.files??[]).length?<>
     <small>Snapshot {short(r.snapshotCommit)} on base {short(r.baseCommit)}</small>
     <ul className="wk-files">{r.files.map(f=><li key={f.path}><span>{f.status} {f.path}</span><small>{f.added<0?"binary":`+${f.added} −${f.deleted}`}</small></li>)}</ul>
     <details><summary>Diff</summary><pre>{r.patch}</pre>{r.patchTruncated&&<small>Preview truncated. Full patch: {r.patchPath}</small>}</details>
     <DeliveryNote repository={r} accepted={run.phase==="ACCEPTED"}/>
    </>:<small>No change captured.</small>}
    <small>Assignee worktree: {r.assigneeDir||"not created"}</small>
   </section>)}
   </details>
   <details className="wk-evidence-group"><summary style={{display:"flex",alignItems:"center",gap:10,minHeight:36,cursor:"pointer",listStyle:"none"}}><Terminal size={15} style={{flexShrink:0,opacity:.65}}/><span style={{flex:1,minWidth:0}}>Observed commands</span><small>{commands.length}</small><ChevronRight className="wk-disclosure" size={14}/></summary>
   <small>From native harness events. Exit status is that of the whole shell command.</small>
   {!commands.length&&<small>No observed commands for this selection.</small>}
   {selected&&<section><strong>Native turn evidence</strong><small>Turn {selected.turnId}</small>{selected.nativeSessionId&&<small>Native session {selected.nativeSessionId}</small>}{selected.evidencePath?<small>Events: {selected.evidencePath} · SHA-256 {short(selected.evidenceSha256)}</small>:<small>No native evidence path reported.</small>}</section>}
   {!commands.some(c=>c.test)&&<p className="wk-unavailable">No test command observed.</p>}
   {commands.map((c,i)=><details className="wk-command" key={i}>
    <summary><span>{c.test&&<b>Test </b>}{c.agentName}: <code>{c.command}</code></span><small className="wk-run-state" data-state={c.failed?"failed":c.succeeded?"succeeded":"unknown"}>{c.background?"background":c.exitCode!=null?"exit "+c.exitCode:c.failed?"failed":c.succeeded?"succeeded":"not observed"}</small></summary>
    <pre>{c.output||"No output reported."}</pre>
   </details>)}
   </details>
   <details className="wk-evidence-group"><summary style={{display:"flex",alignItems:"center",gap:10,minHeight:36,cursor:"pointer",listStyle:"none"}}><FileText size={15} style={{flexShrink:0,opacity:.65}}/><span style={{flex:1,minWidth:0}}>Assignee submission</span><ChevronRight className="wk-disclosure" size={14}/></summary>
   {summary?<pre>{summary}</pre>:<small>No submission yet.</small>}
   </details>
   <details className="wk-evidence-group"><summary style={{display:"flex",alignItems:"center",gap:10,minHeight:36,cursor:"pointer",listStyle:"none"}}><ShieldCheck size={15} style={{flexShrink:0,opacity:.65}}/><span style={{flex:1,minWidth:0}}>Acceptance criteria</span><small>{(run.verification??[]).filter(item=>item.status.toUpperCase()==="PASSED").length}/{(run.verification??[]).length}</small><ChevronRight className="wk-disclosure" size={14}/></summary>
   {(run.verification??[]).length>0?<ul>{run.verification.map(item=><li key={item.id}><strong>{item.id} · {item.status}</strong><p>{item.evidence}</p>{item.command&&<code>{item.command}</code>}</li>)}</ul>:<small>No criterion evidence yet.</small>}
   </details>
   <details className="wk-evidence-group"><summary style={{display:"flex",alignItems:"center",gap:10,minHeight:36,cursor:"pointer",listStyle:"none"}}><FileText size={15} style={{flexShrink:0,opacity:.65}}/><span style={{flex:1,minWidth:0}}>Independent review</span><small>{reviews.length}</small><ChevronRight className="wk-disclosure" size={14}/></summary>
   {reviews.length?reviews.map(r=><section key={r.id}><strong>{r.verdict.toUpperCase()==="APPROVED"?"Approved":"Changes requested"} · @{r.reviewer}</strong><small>{time(r.created_at)}</small><pre>{r.summary}</pre><small>Reviewer verification</small><pre>{r.verification}</pre></section>):<small>No verdict yet.</small>}
   </details>
  </div>}
 </section>;
}

import {parseReviewMessage,verdictLabel,stateLabel,stateKey,type ParsedReview} from "./reviewMessage";
type Item={at:string;key:string;actor:string;text:string;block:boolean;review?:ParsedReview};

export function Timeline({issue,run,tab}:{issue:Issue;run?:Execution;tab:string}){
 const names:Record<string,string>={human:"You",system:"System"};
 for(const a of run?[run.assignee,run.reviewer]:[])names[a.username]=a.name;
 const name=(handle:string)=>names[handle]??handle;
 const created:Item={at:issue.createdAt??"",key:"created",actor:"You",text:"created this issue",block:false};
 const comments:Item[]=(issue.comments??[]).map((c,i)=>({at:c.at,key:"c"+i,actor:"You",text:c.body,block:true}));
 const activity:Item[]=(run?.activity??[]).filter(a=>a.kind!=="comment").map(a=>({at:a.at,key:"a"+a.seq,actor:a.actor,text:a.text,block:false}));
 const message=(m:Execution["messages"][number]):Item=>({at:m.at,key:"m"+m.seq,actor:`${name(m.from)} → ${m.to?name(m.to):"everyone"}`,text:m.body,block:true,review:parseReviewMessage(m.body)});
 const messages=run?.messages??[];
 let items:Item[];
 if(tab==="Activity")items=[created,...activity];
 else if(tab==="Comments")items=[...comments,...messages.filter(m=>m.to==="human").map(message)];
 else if(tab==="Collaboration")items=messages.map(message);
 else items=[created,...comments,...activity,...messages.filter(m=>m.from!=="human").map(message)];
 items.sort((a,b)=>(Date.parse(a.at)||0)-(Date.parse(b.at)||0));
 if(!items.length)return <p className="wk-unavailable">{tab==="Collaboration"?"No agent messages yet.":"No comments yet."}</p>;
 return <div className="wk-timeline">{items.map(item=>item.block?
  <div className="wk-message" key={item.key}><span className="wk-avatar">{item.actor[0]}</span><div><small>{item.actor} · {time(item.at)}</small>{item.review?<ReviewEvidence review={item.review}/>:<p>{item.text}</p>}</div></div>:
  <div className="wk-activity" key={item.key}><span className="wk-avatar">{item.actor[0]}</span><span><b>{item.actor}</b> {item.text}</span><time>{time(item.at)}</time></div>)}</div>;
}

function ReviewEvidence({review}:{review:ParsedReview}){
 const outcome=(status:string)=>status.toUpperCase()==="PASSED"?"Accepted":status.toUpperCase()==="FAILED"?"Failed":"Running";
 return <div className="wk-review" data-review-evidence>
  <p><span className="pill" data-status={review.verdict.toUpperCase()==="APPROVED"?"Accepted":"Failed"}>{verdictLabel(review.verdict)}</span></p>
  {review.findings&&<p>{review.findings}</p>}
  <table className="wk-review-table"><thead><tr><th>Criterion</th><th>Result</th><th>Evidence</th></tr></thead><tbody>
   {review.criteria.map(c=><tr key={c.id}><td>{c.id}</td><td><span className="pill" data-status={outcome(c.status)}>{c.status}</span></td><td>{c.evidence}{c.command&&<> <code>{c.command}</code></>}</td></tr>)}
  </tbody></table>
 </div>;
}
