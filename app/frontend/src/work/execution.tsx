import { WorkAvatar } from "./avatar";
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

const failureLabels:Record<string,string>={ESCALATION:"Waiting for your decision",PROVIDER_LIMIT:"Provider limit reached",PROVIDER_ERROR:"Provider unavailable"};
// The Owner, the application or the provider ended these attempts, not the agents.
const interruptedBy=["OWNER_STOP","APPLICATION_SHUTDOWN","PROVIDER_LIMIT","PROVIDER_ERROR"];
const testLabels:Record<string,string>={
 PASSED:"The last test runs the runtime observed passed.",
 FAILED:"The last test run the runtime observed failed.",
 STALE:"Files changed after the last observed test run, so its result is out of date.",
 MISSING:"The runtime observed no test run for this change.",
 UNKNOWN:"A test ran, but its result was not observed.",
};
/** What the runtime saw of the tests, for the Owner's decision; the handoff's claims are not part of it. */
export function ObservedTests({run}:{run:Execution}){
 const seen=run.verification;
 if(!seen)return null;
 const tests=seen.checks.filter(c=>c.test),label=(c:{result:string;stale:boolean})=>c.result.toLowerCase()+(c.stale?", stale":"");
 return <div data-observed-tests={seen.tests} role={seen.tests==="PASSED"?undefined:"note"} style={{display:"grid",gap:4}}>
  <small className={seen.tests==="FAILED"?"wk-error":undefined}>{testLabels[seen.tests]??seen.tests}{seen.incomplete?" The harness's record is incomplete.":""}</small>
  {tests.length>0&&<details><summary><small>{tests.length} test command{tests.length===1?"":"s"} observed</small></summary>{tests.map(c=><small key={c.command} style={{display:"block",overflowWrap:"anywhere"}}><code>{c.command}</code> · {label(c)} · {c.duty.toLowerCase()}</small>)}</details>}
  {seen.unobserved.length>0&&<small>Named in the handoff but not observed: {seen.unobserved.join("; ")}</small>}
 </div>;
}
const executionButton:React.CSSProperties={display:"inline-flex",flexDirection:"row",alignItems:"center",justifyContent:"center",gap:6,height:32,minHeight:32,padding:"0 10px",whiteSpace:"nowrap"};

export function ExecutionStatus({issue,run,state,notice,onInspectEvidence,onReviewChanges}:{issue:Issue;run?:Execution;state:AppState;notice:string;onInspectEvidence?:()=>void;onReviewChanges?:()=>void}){
 const [note,setNote]=useState("");
 const [showDeliveryAccept,setShowDeliveryAccept]=useState(false);
 const loadPlan=useCallback((policy:DeliveryPolicy)=>previewDelivery(issue.id,policy),[issue.id]);
 const [guidance,setGuidance]=useState("");
 const [submitting,setSubmitting]=useState(false);
 const [confirmFresh,setConfirmFresh]=useState("");
 const budget=budgetStatus(run?.runs??[],state.settings.budgetCents);
 const attempt=totals((run?.runs??[]).filter(r=>r.current));
 const summary=(run?.messages??[]).filter(m=>m.from==="system").at(-1);
 const phase=run?.phase??"";
 const manual=manualCompletion(issue);
 const retry=issue.status!=="DONE"&&(phase==="FAILED"||phase==="STOPPED"||phase==="INTERRUPTED");
 const reopened=phase==="ACCEPTED"&&issue.status==="TODO";
 const replaced=retry&&!!run?[{was:run.assignee,now:issue.assignee},{was:run.reviewer,now:issue.reviewer}].filter(a=>a.was.id!==a.now||(state.agentProfiles?.[a.now]?.harness??a.was.harness)!==a.was.harness):[];
 const continues=retry&&!!run&&run.repositories.some(r=>r.assigneeDir)&&(replaced.length>0||run.attemptsLeft===0);
 const agentName=(id:string)=>state.agentProfiles?.[id]?.name||state.agentProfiles?.[id]?.username||"The new agent";
 const idle=(!run&&!retry&&(issue.status==="IN_PROGRESS"||issue.status==="TODO"))||reopened;
 const failed=phase==="FAILED"||phase==="QUARANTINED",running=!!run?.active,success=phase==="ACCEPTED"||phase==="IN_REVIEW";
 const exhausted=failed&&!!run&&run.maxReviewRounds>0&&run.reviewRounds>=run.maxReviewRounds;
 const tone=failed?"#ef8589":running?"#78b8de":success?"#72c5a1":"#9999a3";
 const Icon=failed?AlertTriangle:running?LoaderCircle:success?CircleCheck:phase==="STOPPED"?Square:phase==="INTERRUPTED"?AlertTriangle:Activity;
 const retryExecution=async()=>{if(submitting)return;setSubmitting(true);try{if(retry&&guidance.trim()){if(!await commentIssue(issue.id,guidance.trim()))return;setGuidance("")}await startIssue(issue.id,state,reopened?"fresh":continues?"continue":"retry")}finally{setSubmitting(false)}};
 const requestChanges=async()=>{if(submitting||!run||!note.trim())return;setSubmitting(true);try{if(await commentIssue(issue.id,"@"+run.assignee.username+" Changes requested by the Director:\n"+note.trim()))setNote("")}finally{setSubmitting(false)}};
 const fieldStyle:React.CSSProperties={width:"100%",boxSizing:"border-box",resize:"vertical",minHeight:58,padding:9,border:"1px solid #ffffff20",borderRadius:6,background:"var(--surface, #19191c)"};
 return <div className="wk-run-status" data-phase={phase||"none"}>
  <div className="wk-run-heading" style={{minHeight:26}}><h3 style={{margin:0}}>Execution</h3>{run&&<small>#{run.attempt}</small>}<span className="wk-phase-badge" style={{marginLeft:"auto",color:tone,border:"1px solid "+tone,borderRadius:20,padding:"2px 8px",display:"inline-flex",alignItems:"center",gap:5,fontSize:11,whiteSpace:"nowrap"}}><Icon size={12} style={{flexShrink:0}}/>{running?"Running":phase==="ACCEPTED"?"Accepted":phase==="IN_REVIEW"?(issue.planned?"Reviewed":"Ready for review"):phaseLabel(phase)||"Not started"}</span></div>
  {run?<><div className="wk-run-metrics"><small style={{display:"flex",alignItems:"center",gap:5}}><ArrowLeftRight size={14}/>{run.metrics?.current.turns??0} turns{(run.metrics?.historical.turns??0)>0&&<span title="Historical turns are kept and not counted in this attempt"> (+{run.metrics.historical.turns} {run.runs?.some(r=>r.attempt===0)?"historical or unattributed":"earlier"})</span>}</small><small style={{color:exhausted?"#d9b95f":"var(--text-secondary, #a0a0a6)"}}>{run.reviewRounds}/{run.maxReviewRounds} review rounds</small></div>
  <div style={{border:"1px solid "+tone+"55",background:tone.startsWith("#")?tone+"0d":"transparent",borderRadius:7,padding:11,minHeight:67,display:"grid",gap:8}}>
   <div style={{display:"flex",alignItems:"flex-start",gap:8}}><Icon size={15} style={{color:tone,flexShrink:0}}/><div style={{minWidth:0}}><strong>{exhausted?"Review rounds exhausted ("+run.reviewRounds+"/"+run.maxReviewRounds+")":phase==="FAILED"?failureLabels[run.cause]??"Execution failed":phase==="IN_REVIEW"?"Independent review complete":phase==="ACCEPTED"?"Execution accepted":phaseLabel(phase)}</strong>{(run.error||run.detail)&&<p style={{margin:"6px 0 0",overflowWrap:"anywhere",lineHeight:1.5}}>{run.error||run.detail}</p>}</div></div>
  </div></>:<p className="wk-unavailable">{issue.status==="DONE"?"No execution is recorded for this issue.":"Start execution to run the assigned agents."}</p>}
  {manual&&<div role="note" data-manual-completion><strong>Moved to Done by your override</strong>{manual.reason&&<p style={{margin:"4px 0",overflowWrap:"anywhere"}}>{manual.reason}</p>}<small>{time(manual.at)} · {phase?"The execution stays "+phaseLabel(phase).toLowerCase():"No execution ran"}; the override accepted, delivered and merged nothing.</small></div>}
  {phase==="INTERRUPTED"&&<p className="wk-unavailable">The previous app session ended while this execution was active.</p>}
  {retry&&run&&(phase==="INTERRUPTED"||interruptedBy.includes(run.cause))&&<small data-interrupted>The partial work, worktree and session are kept. This attempt does not count towards the retry limit.</small>}
  {continues&&<small data-continues>{replaced.length>0?replaced.map(a=>agentName(a.now)+(a.was.id===a.now?" continues on another harness":" takes over from "+a.was.name)).join("; ")+". ":"This execution used up its attempts. "}Continue keeps the worktrees, the change so far, the open findings and the evidence.</small>}
  {run?.settlementPending&&<p className="wk-error">Objective settlement is incomplete. {run.phase==="ACCEPTED"?"Retry Accept or restart the application":"Restart the application"} to reconcile its sessions.</p>}
  {Boolean(run?.pendingComments)&&<small>{run!.pendingComments} comment(s) waiting for delivery</small>}
  {budget&&<small className={budget.exceeded?"wk-error":undefined}>{budget.exceeded?"Over budget: ":"Budget: "}{money(budget.spent)} of {money(budget.limit)} estimated{budget.costRuns<budget.runs?` (cost reported by ${budget.costRuns} of ${budget.runs} runs)`:""}</small>}
  {!budget&&state.settings.budgetCents>0&&Boolean(run?.runs?.length)&&<small>Budget: {money(state.settings.budgetCents/100)} limit; no run reported a cost</small>}
  {attempt.runs>0&&<small data-attempt-usage title={usageNote}>This attempt · Non-cache-read tokens: {nonCacheReadTokens(attempt)}{partialRuns(attempt.nonCacheReadRuns,attempt.runs)} · Peak request context: {tokens(attempt.peakContext)}{partialRuns(attempt.peakRuns,attempt.runs)} · Cache hit rate: {cacheShare(attempt)} · Est. cost: {money(attempt.cost)}{partialRuns(attempt.costRuns,attempt.runs)}</small>}
  {summary&&<details data-execution-summary><summary>Execution summary</summary><p style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{summary.body}</p></details>}
  {retry&&<label style={{display:"grid",gap:6}}><small>Retry guidance (optional)</small><textarea aria-label="Retry guidance" placeholder="Add guidance for the next attempt…" rows={2} value={guidance} onChange={event=>setGuidance(event.target.value)} style={fieldStyle}/></label>}
  {phase==="IN_REVIEW"&&issue.planned&&<small data-accepted-with-objective>You accept this issue with its objective; nothing waits for you here.</small>}
  {phase==="IN_REVIEW"&&run&&<ObservedTests run={run}/>}
  {phase==="IN_REVIEW"&&(onReviewChanges||onInspectEvidence)&&<button type="button" style={{...executionButton,width:"100%",background:"#28282c",border:"1px solid #39393f",justifyContent:"center"}} onClick={onReviewChanges??onInspectEvidence}><GitBranch size={15}/>{onReviewChanges?"Review changes":"Inspect Evidence first"}{onReviewChanges&&<span aria-hidden="true">↗</span>}</button>}
  {phase==="IN_REVIEW"&&<label style={{display:"grid",gap:6}}><small>Note to the assignee or for acceptance</small><textarea aria-label="Acceptance note" placeholder="Required to request changes; optional when accepting…" rows={2} value={note} onChange={e=>setNote(e.target.value)} style={fieldStyle}/></label>}
  <div className="wk-run-actions" style={{display:"flex",gap:6,alignItems:"center"}}>
   {phase==="IN_REVIEW"&&<button type="button" className={issue.planned?undefined:"wk-primary"} data-review-accept style={{...executionButton,flex:1}} onClick={()=>setShowDeliveryAccept(true)}><Check size={14}/>Accept &amp; Deliver</button>}
   {phase==="IN_REVIEW"&&run&&<button type="button" data-request-changes={issue.id} style={executionButton} disabled={submitting||!note.trim()} title={note.trim()?"Send your note to the assignee as a change request":"Write what must change in the note first"} onClick={()=>void requestChanges()}>Request changes</button>}
   {(run?.active||phase==="IN_REVIEW")&&<button type="button" style={{...executionButton,flex:phase==="IN_REVIEW"?undefined:1}} disabled={phase==="STOPPING"||phase==="ACCEPTING"} onClick={()=>void stopIssue(issue.id)}><Square size={14}/>{phase==="IN_REVIEW"?"Stop":"Stop execution"}</button>}
   {issue.status==="DONE"&&<button type="button" data-reopen-issue={issue.id}>Reopen issue</button>}
   {(retry||idle)&&<button type="button" style={{...executionButton,flex:1}} disabled={submitting} onClick={()=>void retryExecution()}>{retry?<RotateCw size={14}/>:<Play size={14}/>} {continues?"Continue execution":retry?(guidance.trim()?"Retry with guidance":"Retry execution"):"Start execution"}</button>}
   {retry&&confirmFresh!==issue.id&&<button type="button" style={executionButton} title="Replace the worktrees and native sessions, and apply changes to the agents, scope or description" onClick={()=>setConfirmFresh(issue.id)}>Start fresh…</button>}
  </div>


  {retry&&confirmFresh===issue.id&&<div style={{display:"grid",gap:8,padding:11,border:"1px solid #ffffff20",borderRadius:7,background:"var(--surface, #1c1c20)"}}>
   <strong>Start a fresh execution?</strong>
   <small style={{lineHeight:1.6}}>New worktrees and native sessions. Earlier worktrees, runs and evidence are kept; earlier reviews leave this view. Director comments on the issue are carried over to the new Developer with a note that they predate the fresh start.</small>
   <div className="wk-run-actions" style={{display:"flex",justifyContent:"flex-end",alignItems:"center",gap:6}}>
    <button type="button" style={executionButton} onClick={()=>setConfirmFresh("")}>Cancel</button>
    <button type="button" className="wk-primary" style={executionButton} onClick={()=>{setConfirmFresh("");void startIssue(issue.id,state,"fresh")}}>Start fresh</button>
   </div>
  </div>}
  <div className="wk-run-actions" style={{display:"flex",gap:6}}><button type="button" style={{...executionButton,flex:"1 1 0",minWidth:0,padding:"0 4px",background:"transparent",border:"none"}} data-view-trace={issue.id}><Activity size={14}/>View trace</button></div>
  {showDeliveryAccept&&run&&phase==="IN_REVIEW"&&<DeliveryAccept run={run} note={note} onClose={()=>setShowDeliveryAccept(false)} onAccept={()=>acceptIssue(issue.id,note)} defaultPolicy={state.projects.find(p=>p.id===issue.project)?.deliveryPolicy??"KEEP_ISOLATED"} loadPlan={nativeRuntime()?loadPlan:undefined} onDeliveryAccept={nativeRuntime()?d=>acceptIssueWithDelivery(issue.id,note,d):undefined}/>}
  {notice&&<p className="wk-notice" role="status">{notice}</p>}
 </div>;
}

const usageNote="Non-cache-read tokens are uncached input, cache creation and output. Peak request context is the most one request carried. "+cumulativeNote;
const partialRuns=(covered:number,runs:number)=>covered>0&&covered<runs?` (${covered}/${runs} runs)`:"";

export function AgentLog({run,duty,children}:{run?:Execution;duty:"assignee"|"reviewer";children:React.ReactNode}){
 const history=(run?.runs??[]).filter(r=>r.duty?.toLowerCase()===duty);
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
    <small>{r.harness} · started {time(r.startedAt)}{r.endedAt?` · ${Math.max(0,Math.round((+new Date(r.endedAt)-+new Date(r.startedAt))/1000))}s`:""}</small>
    <small>Context: {r.context?.knowledgeBytes ?? "Unknown"} knowledge bytes · {r.context?.injectedDocuments ?? "Unknown"} documents injected · {r.context?.availableDocuments ?? "Unknown"} available</small>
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

export function Evidence({run,onReviewChanges}:{run?:Execution;onReviewChanges?:()=>void}){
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
     {onReviewChanges?<button type="button" onClick={onReviewChanges}>Review changes ↗</button>:<details><summary>Diff</summary><pre>{r.patch||"Patch evidence unavailable"}</pre></details>}{r.patchTruncated&&<small>Preview truncated. Full patch: {r.patchPath}</small>}
     <DeliveryNote repository={r} accepted={run.phase==="ACCEPTED"}/>
    </>:<small>No change captured.</small>}
    <small>Worktree: {r.assigneeDir||"not created"}</small>
   </section>)}
   </details>
   <details className="wk-evidence-group"><summary style={{display:"flex",alignItems:"center",gap:10,minHeight:36,cursor:"pointer",listStyle:"none"}}><Terminal size={15} style={{flexShrink:0,opacity:.65}}/><span style={{flex:1,minWidth:0}}>Observed commands</span><small>{commands.length}</small><ChevronRight className="wk-disclosure" size={14}/></summary>
   <small>From native harness events. Exit status is that of the whole shell command.</small>
   {!commands.length&&<small>No observed commands for this selection.</small>}
   {selected&&<section><strong>Native turn evidence</strong><small>Turn {selected.turnId}</small>{selected.nativeSessionId&&<small>Native session {selected.nativeSessionId}</small>}{selected.evidencePath?<small>Events: {selected.evidencePath} · SHA-256 {short(selected.evidenceSha256)}</small>:<small>No native evidence path reported.</small>}</section>}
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
   {reviews.length?reviews.map(r=><section key={r.id}><strong>{r.verdict.toUpperCase()==="APPROVED"?"Approved":"Changes requested"} · @{r.reviewer}</strong><small>{time(r.createdAt)}</small><pre>{r.summary}</pre><small>Reviewer verification</small><pre>{r.verification}</pre></section>):<small>No verdict yet.</small>}
   </details>
  </div>}
 </section>;
}

import {parseReviewMessage,verdictLabel,stateKey,type ParsedReview} from "./reviewMessage";
import {turnLabel} from "../services/activity-status";
type Item={at:string;key:string;actor:string;text:string;block:boolean;review?:ParsedReview;agentId?:string;harness?:string;avatarName?:string};

export function Timeline({issue,run,tab}:{issue:Issue;run?:Execution;tab:string}){
 const names:Record<string,string>={human:"You"};
 for(const a of run?[run.assignee,run.reviewer]:[])names[a.username]=a.name;
 const name=(handle:string)=>names[handle]??handle;
 const created:Item={at:issue.createdAt??"",key:"created",actor:"You",text:"created this issue",block:false};
 const comments:Item[]=(issue.comments??[]).map((c,i)=>({at:c.at,key:"c"+i,actor:"You",text:c.body,block:true}));
 const activity:Item[]=(run?.messages??[]).filter(m=>m.from==="system").map(m=>({at:m.at,key:"a"+m.seq,actor:"System",text:m.body,block:false}));
 const message=(m:Execution["messages"][number]):Item=>{
  const sender=[run?.assignee,run?.reviewer].find(agent=>agent?.username===m.from);
  return {agentId:sender?.id||m.from,harness:m.fromHarness||sender?.harness,avatarName:name(m.from),at:m.at,key:"m"+m.seq,actor:`${name(m.from)} → ${m.to?name(m.to):"everyone"}`,text:m.body,block:true,review:parseReviewMessage(m.body)};
 };
 const messages=(run?.messages??[]).filter(m=>m.from!=="system");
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
  <div className="wk-message" key={item.key}><WorkAvatar name={item.avatarName??item.actor} id={item.agentId} harness={item.harness}/><div><small>{item.actor} · {time(item.at)}</small>{item.review?<ReviewEvidence review={item.review}/>:<p>{item.text}</p>}</div></div>:
  <div className="wk-activity" key={item.key}><WorkAvatar name={item.avatarName??item.actor} id={item.agentId} harness={item.harness}/><span><b>{item.actor}</b> {item.text}</span><time>{time(item.at)}</time></div>)}</div>;
}

function ReviewEvidence({review}:{review:ParsedReview}){
 return <div className="wk-review" data-review-evidence>
  <p><span className="pill" data-status={review.verdict.toUpperCase()==="APPROVED"?"Accepted":"Failed"}>{verdictLabel(review.verdict)}</span></p>
  {review.findings&&<p>{review.findings}</p>}
  <small>Reviewer verification</small><pre>{review.verification}</pre>
 </div>;
}
