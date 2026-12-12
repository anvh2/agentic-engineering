// Live execution sections of the issue detail. Everything shown comes from the
// native runtime; values a harness did not report are shown as unavailable.
import React,{useCallback,useState} from "react";
import {ChevronRight, Activity, RotateCw, Play, Check, Square, GitBranch, Terminal, FileText, AlertTriangle, LoaderCircle, CircleCheck, ArrowLeftRight} from "lucide-react";
import {commentIssue,acceptIssue,acceptIssueWithDelivery,nativeRuntime,budgetStatus,cacheShare,cumulativeNote,money,nonCacheReadTokens,startIssue,stopIssue,tokens,totals,type Execution} from "../services/issue-runtime";
import {manualCompletion,type Issue} from "../services/work-board";
import {historyLine} from "../services/done-override";
import type {AppState} from "../types";
import {DeliveryAccept,type DeliveryPolicy} from "./delivery";
import {previewDelivery} from "../services/delivery";

const phaseLabels:Record<string,string>={PREPARING:"Preparing",IMPLEMENTING:"Implementing",REVIEWING:"Reviewing",REVISING:"Revising",RESPONDING:"Responding",STOPPING:"Stopping",ACCEPTING:"Accepting",IN_REVIEW:"Ready for your review",ACCEPTED:"Accepted",STOPPED:"Stopped",FAILED:"Failed",INTERRUPTED:"Interrupted by restart",QUARANTINED:"Set aside: record unreadable"};
export const phaseLabel=(phase?:string)=>phase?phaseLabels[phase]??phase:"";
const time=(at?:string)=>at?new Date(at).toLocaleString():"";
const short=(commit?:string)=>commit?commit.slice(0,10):"";

const executionButton:React.CSSProperties={display:"inline-flex",flexDirection:"row",alignItems:"center",justifyContent:"center",gap:6,height:32,minHeight:32,padding:"0 10px",whiteSpace:"nowrap"};

export function ExecutionStatus({issue,run,state,notice,onInspectEvidence}:{issue:Issue;run?:Execution;state:AppState;notice:string;onInspectEvidence?:()=>void}){
 const [note,setNote]=useState("");
 const [showDeliveryAccept,setShowDeliveryAccept]=useState(false);
 const loadPlan=useCallback((policy:DeliveryPolicy)=>previewDelivery(issue.id,policy),[issue.id]);
 const [guidance,setGuidance]=useState("");
 const [submitting,setSubmitting]=useState(false);
 // The webview has no reliable confirm dialog, so the choice is confirmed here.
 const [confirmFresh,setConfirmFresh]=useState("");
 const budget=budgetStatus(run?.runs??[],state.settings.budgetCents);
 const attempt=totals((run?.runs??[]).filter(r=>r.current));
 const summary=(run?.activity??[]).filter(a=>a.kind==="summary").at(-1);
 const phase=run?.phase??"";
 // Done by the Director's override; the execution keeps its own phase and nothing retries until the issue is reopened.
 const manual=manualCompletion(issue);
 const retry=issue.status!=="DONE"&&(phase==="FAILED"||phase==="STOPPED"||phase==="INTERRUPTED");
 const reopened=phase==="ACCEPTED"&&issue.status==="TODO";
 const idle=(!run&&!retry&&(issue.status==="IN_PROGRESS"||issue.status==="TODO"))||reopened;
 const failed=phase==="FAILED"||phase==="QUARANTINED",running=!!run?.active,success=phase==="ACCEPTED"||phase==="IN_REVIEW";
 const exhausted=failed&&!!run&&run.maxReviewRounds>0&&run.reviewRounds>=run.maxReviewRounds;
 const tone=failed?"#ef8589":running?"#78b8de":success?"#72c5a1":"#9999a3";
 const Icon=failed?AlertTriangle:running?LoaderCircle:success?CircleCheck:phase==="STOPPED"?Square:phase==="INTERRUPTED"?AlertTriangle:Activity;
 const retryExecution=async()=>{if(submitting)return;setSubmitting(true);try{if(retry&&guidance.trim()){if(!await commentIssue(issue.id,guidance.trim()))return;setGuidance("")}await startIssue(issue.id,state,reopened)}finally{setSubmitting(false)}};
 // The assignee answers a mention while the result is in review; a change to the code withdraws the approval and sends it back through independent review.
 const requestChanges=async()=>{if(submitting||!run||!note.trim())return;setSubmitting(true);try{if(await commentIssue(issue.id,"@"+run.assignee.username+" Changes requested by the Director:\n"+note.trim()))setNote("")}finally{setSubmitting(false)}};
 const fieldStyle:React.CSSProperties={width:"100%",boxSizing:"border-box",resize:"vertical",minHeight:58,padding:9,border:"1px solid #ffffff20",borderRadius:6,background:"var(--surface, #19191c)"};
 return <div className="wk-run-status" data-phase={phase||"none"}>
  <div className="wk-run-heading" style={{minHeight:26}}><h3 style={{margin:0}}>Execution</h3>{run&&<small>#{run.attempt}</small>}<span className="wk-phase-badge" style={{marginLeft:"auto",color:tone,border:"1px solid "+tone,borderRadius:20,padding:"2px 8px",display:"inline-flex",alignItems:"center",gap:5,fontSize:11,whiteSpace:"nowrap"}}><Icon size={12} style={{flexShrink:0}}/>{running?"Running":phase==="ACCEPTED"?"Accepted":phase==="IN_REVIEW"?"Ready for review":phaseLabel(phase)||"Not started"}</span></div>
  {run?<><div className="wk-run-metrics"><small style={{display:"flex",alignItems:"center",gap:5}}><ArrowLeftRight size={14}/>{run.metrics?.current.turns??0} turns{(run.metrics?.historical.turns??0)>0&&<span title="Historical turns are kept and not counted in this attempt"> (+{run.metrics.historical.turns} {run.runs?.some(r=>r.attempt===0)?"historical or unattributed":"earlier"})</span>}</small><small style={{color:exhausted?"#d9b95f":"var(--text-secondary, #a0a0a6)"}}>{run.reviewRounds}/{run.maxReviewRounds} review rounds</small></div>
  <div style={{border:"1px solid "+tone+"55",background:tone.startsWith("#")?tone+"0d":"transparent",borderRadius:7,padding:11,minHeight:67,display:"grid",gap:8}}>
   <div style={{display:"flex",alignItems:"flex-start",gap:8}}><Icon size={15} style={{color:tone,flexShrink:0}}/><div style={{minWidth:0}}><strong>{exhausted?"Review rounds exhausted ("+run.reviewRounds+"/"+run.maxReviewRounds+")":phase==="FAILED"?(run.cause==="ESCALATION"?"Waiting for your decision":"Execution failed"):phase==="IN_REVIEW"?"Independent review complete":phase==="ACCEPTED"?"Execution accepted":phaseLabel(phase)}</strong>{(run.error||run.detail)&&<p style={{margin:"6px 0 0",overflowWrap:"anywhere",lineHeight:1.5}}>{run.error||run.detail}</p>}</div></div>
  </div></>:<p className="wk-unavailable">{issue.status==="DONE"?"No execution is recorded for this issue.":"Start execution to run the assigned agents."}</p>}
  {manual&&<div role="note" data-manual-completion><strong>Moved to Done by your override</strong>{manual.reason&&<p style={{margin:"4px 0",overflowWrap:"anywhere"}}>{manual.reason}</p>}<small>{time(manual.at)} · {phase?"The execution stays "+phaseLabel(phase).toLowerCase():"No execution ran"}; the override accepted, delivered and merged nothing.</small></div>}
  {phase==="INTERRUPTED"&&<p className="wk-unavailable">The previous app session ended while this execution was active.</p>}
  {run?.settlementPending&&<p className="wk-error">Objective settlement is incomplete. {run.phase==="ACCEPTED"?"Retry Accept or restart the application":"Restart the application"} to reconcile its sessions.</p>}
  {Boolean(run?.pendingComments)&&<small>{run!.pendingComments} comment(s) waiting for delivery</small>}
  {budget&&<small className={budget.exceeded?"wk-error":undefined}>{budget.exceeded?"Over budget: ":"Budget: "}{money(budget.spent)} of {money(budget.limit)} estimated{budget.costRuns<budget.runs?` (cost reported by ${budget.costRuns} of ${budget.runs} runs)`:""}</small>}
  {!budget&&state.settings.budgetCents>0&&Boolean(run?.runs?.length)&&<small>Budget: {money(state.settings.budgetCents/100)} limit; no run reported a cost</small>}
  {attempt.runs>0&&<small data-attempt-usage title={usageNote}>This attempt · Non-cache-read tokens: {nonCacheReadTokens(attempt)}{partialRuns(attempt.nonCacheReadRuns,attempt.runs)} · Peak request context: {tokens(attempt.peakContext)}{partialRuns(attempt.peakRuns,attempt.runs)} · Cache hit rate: {cacheShare(attempt)} · Est. cost: {money(attempt.cost)}{partialRuns(attempt.costRuns,attempt.runs)}</small>}
  {summary&&<details data-execution-summary><summary>Execution summary</summary><p style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{summary.text}</p></details>}
  {retry&&<label style={{display:"grid",gap:6}}><small>Retry guidance (optional)</small><textarea aria-label="Retry guidance" placeholder="Add guidance for the next attempt…" rows={2} value={guidance} onChange={event=>setGuidance(event.target.value)} style={fieldStyle}/></label>}
  {phase==="IN_REVIEW"&&<label style={{display:"grid",gap:6}}><small>Note to the assignee or for acceptance</small><textarea aria-label="Acceptance note" placeholder="Required to request changes; optional when accepting…" rows={2} value={note} onChange={e=>setNote(e.target.value)} style={fieldStyle}/></label>}
  <div className="wk-run-actions" style={{display:"flex",gap:6,alignItems:"center"}}>
   {phase==="IN_REVIEW"&&<button type="button" className="wk-primary" style={{...executionButton,flex:1}} onClick={()=>setShowDeliveryAccept(true)}><Check size={14}/>Accept &amp; Deliver</button>}
   {phase==="IN_REVIEW"&&run&&<button type="button" data-request-changes={issue.id} style={executionButton} disabled={submitting||!note.trim()} title={note.trim()?"Send your note to the assignee as a change request":"Write what must change in the note first"} onClick={()=>void requestChanges()}>Request changes</button>}
   {(run?.active||phase==="IN_REVIEW")&&<button type="button" style={{...executionButton,flex:phase==="IN_REVIEW"?undefined:1}} disabled={phase==="STOPPING"||phase==="ACCEPTING"} onClick={()=>void stopIssue(issue.id)}><Square size={14}/>{phase==="IN_REVIEW"?"Stop":"Stop execution"}</button>}
   {issue.status==="DONE"&&<button type="button" data-reopen-issue={issue.id}>Reopen issue</button>}
   {(retry||idle)&&<button type="button" style={{...executionButton,flex:1}} disabled={submitting} onClick={()=>void retryExecution()}>{retry?<RotateCw size={14}/>:<Play size={14}/>} {retry?(guidance.trim()?"Retry with guidance":"Retry execution"):"Start execution"}</button>}
   {retry&&confirmFresh!==issue.id&&<button type="button" style={executionButton} title="Replace the worktrees and native sessions, and apply changes to the agents, scope or description" onClick={()=>setConfirmFresh(issue.id)}>Start fresh…</button>}
  </div>

  {phase==="IN_REVIEW"&&onInspectEvidence&&<button type="button" onClick={onInspectEvidence}>Inspect Evidence first</button>}
  {retry&&confirmFresh===issue.id&&<div style={{display:"grid",gap:8,padding:11,border:"1px solid #ffffff20",borderRadius:7,background:"var(--surface, #1c1c20)"}}>
   <strong>Start a fresh execution?</strong>
   <small style={{lineHeight:1.6}}>New worktrees and native sessions. Earlier worktrees, runs and evidence are kept; earlier reviews leave this view. Director comments on the issue are carried over to the new Developer with a note that they predate the fresh start.</small>
   <div className="wk-run-actions" style={{display:"flex",justifyContent:"flex-end",alignItems:"center",gap:6}}>
    <button type="button" style={executionButton} onClick={()=>setConfirmFresh("")}>Cancel</button>
    <button type="button" className="wk-primary" style={executionButton} onClick={()=>{setConfirmFresh("");void startIssue(issue.id,state,true)}}>Start fresh</button>
   </div>
  </div>}
  <div className="wk-run-actions" style={{display:"flex",gap:6}}><button type="button" style={{...executionButton,flex:"1 1 0",minWidth:0,padding:"0 4px",background:"transparent",border:"none"}} data-view-trace={issue.id}><Activity size={14}/>View trace</button></div>
  {showDeliveryAccept&&run&&phase==="IN_REVIEW"&&<DeliveryAccept run={run} note={note} onClose={()=>setShowDeliveryAccept(false)} onAccept={()=>acceptIssue(issue.id,note)} defaultPolicy={state.projects.find(p=>p.id===issue.project)?.deliveryPolicy??"KEEP_ISOLATED"} loadPlan={nativeRuntime()?loadPlan:undefined} onDeliveryAccept={nativeRuntime()?d=>acceptIssueWithDelivery(issue.id,note,d):undefined}/>}
  {notice&&<p className="wk-notice" role="status">{notice}</p>}
 </div>;
}

// Processed input counts the context again on every request, so it is never
// shown as, or next to, a context size without saying so.
const usageNote="Non-cache-read tokens are uncached input, cache creation and output. Peak request context is the most one request carried. "+cumulativeNote;
// A sum over some runs only is a lower bound; say which share it covers.
const partialRuns=(covered:number,runs:number)=>covered>0&&covered<runs?` (${covered}/${runs} runs)`:"";

export function AgentLog({run,duty,children}:{run?:Execution;duty:"assignee"|"reviewer";children:React.ReactNode}){
 const history=(run?.runs??[]).filter(r=>r.duty?.toLowerCase()===duty);
 // The totals cover the current attempt; earlier attempts stay listed as history.
 const runs=history.filter(r=>r.current);
 const sum=totals(runs);
 const cost=sum.cost==null?"Unavailable":money(sum.cost)+(sum.costRuns<sum.runs?` (${sum.costRuns}/${sum.runs} runs)`:"");
 const latest=runs[runs.length-1];
 return <details className="wk-execution">
  <summary className="wk-execution-head">{children}<small className="wk-run-state" data-state={latest?stateKey(latest.state):"unknown"} title={latest?`Latest turn: ${latest.purpose}`:"No matching native run for this member"}>{latest?turnLabel(run!,latest):(run?.runs??[]).length?"No matching turns":"Not started"}</small><ChevronRight className="wk-disclosure" size={14}/></summary>
  <div className="wk-execution-body">
   <div className="wk-execution-metrics">{([["Non-cache-read tokens",nonCacheReadTokens(sum)+partialRuns(sum.nonCacheReadRuns,sum.runs)],["Peak request context",tokens(sum.peakContext)+partialRuns(sum.peakRuns,sum.runs)],["Cache hit rate",cacheShare(sum)],["Est. cost",cost]] as const).map(([label,value])=><div key={label}><small title={usageNote}>{label}</small><div>{runs.length?value:"—"}</div></div>)}</div>
   {!runs.length&&<p className="wk-unavailable">{(run?.runs??[]).length?"No matching turns for this member.":"No native run yet."}</p>}
   {history.map((r,i)=><details className="wk-run" key={r.turnId}>
    <summary><span>#{i+1} {r.purpose}{!r.current&&<small> · {r.attempt>0?`attempt ${r.attempt}`:"attempt unknown"}</small>}</span><small className="wk-run-state" data-state={stateKey(r.state)}>{turnLabel(run!,r)}</small></summary>
    <small>{r.harness} · started {time(r.startedAt)}{r.endedAt?` · ${Math.max(0,Math.round((+new Date(r.endedAt)-+new Date(r.startedAt))/1000))}s`:""} · {r.events} events</small>
    <small>Context: {r.context?.injectedBootstrapBytes ?? "Unknown"} bootstrap bytes injected · {r.context?.phasePromptBytes ?? "Unknown"} prompt bytes · {r.context?.nativeRequests ?? "Unknown"} observed requests · {r.context?.nativeToolCalls ?? "Unknown"} tool calls · {r.context?.mcpResponseBytes ?? "Unknown"} MCP response bytes · {r.context?.knowledgeReads ?? "Unknown"} observed knowledge reads</small>
    {(r.usage??[]).length?r.usage.map((u,k)=><small key={k}>{u.model||"Model unavailable"}: {tokens(u.uncachedInput)} uncached · {tokens(u.cacheRead)} cache read · {tokens(u.cacheWrite)} cache creation · {tokens(u.outputTokens)} out · {tokens(u.reasoning)} reasoning · {tokens(u.peakContext)} peak request context · <span title={cumulativeNote}>{u.inputTokens!=null&&u.outputTokens!=null?tokens(u.inputTokens+u.outputTokens):"Unavailable"} cumulative processed</span> · {money(u.costUsd)} API estimate</small>):<small>Token usage and cost: Unavailable</small>}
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

function commandTelemetryLabel(state:string,recovered?:number,reason?:string){
 switch(state){
  case "STREAM_COMPLETE":return "complete: the native stream and the Codex session record agree";
  case "RECONCILED":return `${recovered??0} command(s) the native stream omitted were recovered from the Codex session record`;
  case "PARTIAL":return `partial: ${reason||"a batched call could not be matched to its results"}`;
  case "UNAVAILABLE":return `not verifiable: ${reason||"no Codex session record"}; commands inside batched calls cannot be ruled out`;
  default:return state;
 }
}
export function Evidence({run}:{run?:Execution}){
 const [selection,setSelection]=useState({issueId:"",turnId:""});
 const turns=run?.runs??[];
 const selected=selection.issueId===run?.issueId?turns.find(t=>t.turnId===selection.turnId):undefined;
 const repositories=run?.repositories??[],reviews=run?.reviews??[];
 const commands=(run?.commands??[]).filter(c=>!selected||c.turnId===selected.turnId);
 const summary=run?.submission;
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
    <small>Worktree: {r.assigneeDir||"not created"}</small>
   </section>)}
   </details>
   <details className="wk-evidence-group"><summary style={{display:"flex",alignItems:"center",gap:10,minHeight:36,cursor:"pointer",listStyle:"none"}}><Terminal size={15} style={{flexShrink:0,opacity:.65}}/><span style={{flex:1,minWidth:0}}>Observed commands</span><small>{commands.length}</small><ChevronRight className="wk-disclosure" size={14}/></summary>
   <small>From native harness events. Exit status is that of the whole shell command.</small>
   {!commands.length&&<small>No observed commands for this selection.</small>}
   {selected&&<section><strong>Native turn evidence</strong><small>Turn {selected.turnId}</small>{selected.nativeSessionId&&<small>Native session {selected.nativeSessionId}</small>}{selected.commandTelemetry&&<small>Command evidence: {commandTelemetryLabel(selected.commandTelemetry,selected.commandsReconciled,selected.commandTelemetryReason)}</small>}{selected.evidencePath?<small>Events: {selected.evidencePath} · SHA-256 {short(selected.evidenceSha256)}</small>:<small>No native evidence path reported.</small>}</section>}
   {!commands.some(c=>c.test)&&<p className="wk-unavailable">No test command observed.</p>}
   {commands.map((c,i)=><details className="wk-command" key={i}>
    <summary><span>{c.test&&<b>Test </b>}{c.agentName}: <code>{c.command}</code>{c.source==="codex-rollout"&&<small title="The native stream did not report this command; it was recovered from Codex's own session record."> · recovered from the Codex session record{c.batchSize?` (command ${(c.batchIndex??0)+1} of ${c.batchSize} in one batched call)`:""}</small>}</span><small className="wk-run-state" data-state={c.failed?"failed":c.succeeded?"succeeded":"unknown"}>{c.background?"background":c.exitCode!=null?"exit "+c.exitCode:c.failed?"failed":c.succeeded?"succeeded":"not observed"}</small></summary>
    <pre>{c.output||"No output reported."}</pre>
   </details>)}
   </details>
   <details className="wk-evidence-group"><summary style={{display:"flex",alignItems:"center",gap:10,minHeight:36,cursor:"pointer",listStyle:"none"}}><FileText size={15} style={{flexShrink:0,opacity:.65}}/><span style={{flex:1,minWidth:0}}>Assignee submission</span><ChevronRight className="wk-disclosure" size={14}/></summary>
   {summary?<pre>{summary}</pre>:<small>No submission yet.</small>}
   </details>
   <details className="wk-evidence-group"><summary style={{display:"flex",alignItems:"center",gap:10,minHeight:36,cursor:"pointer",listStyle:"none"}}><FileText size={15} style={{flexShrink:0,opacity:.65}}/><span style={{flex:1,minWidth:0}}>Independent review</span><small>{reviews.length}</small><ChevronRight className="wk-disclosure" size={14}/></summary>
   {reviews.length?reviews.map(r=><section key={r.id}><strong>{r.verdict.toUpperCase()==="APPROVED"?"Approved":"Changes requested"} · @{r.reviewer}</strong><small>{time(r.created_at)}</small><pre>{r.summary}</pre><small>Reviewer verification</small><pre>{r.verification}</pre></section>):<small>No verdict yet.</small>}
   </details>
  </div>}
 </section>;
}

import {parseReviewMessage,verdictLabel,stateKey,type ParsedReview} from "./reviewMessage";
import {turnLabel} from "../services/activity-status";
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
 // The status history: who moved the issue, from what, and any override reason.
 const history:Item[]=(issue.history??[]).map((change,i)=>({at:change.at,key:"status"+i,...historyLine(change),block:false}));
 activity.push(...history);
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
 return <div className="wk-review" data-review-evidence>
  <p><span className="pill" data-status={review.verdict.toUpperCase()==="APPROVED"?"Accepted":"Failed"}>{verdictLabel(review.verdict)}</span></p>
  {review.findings&&<p>{review.findings}</p>}
  <small>Reviewer verification</small><pre>{review.verification}</pre>
 </div>;
}
