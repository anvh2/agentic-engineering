import type {ViewContext} from "../view-context";
import {escapeHTML as e} from "../components/primitives";
import {allExecutions,totals,nativeRuntime} from "../services/issue-runtime";
import {issues} from "../services/work-board";
import "./live-team.css";

const panel=(title:string,body:string)=>`<section class="lt-panel"><h2>${e(title)}</h2>${body}</section>`;
const empty=(s:string)=>`<p class="lt-empty">${e(s)}</p>`;
const link=(label:string,page:string)=>`<button data-page="${e(page)}">${e(label)}</button>`;
export function renderLiveTeam(ctx:ViewContext):string {
 const {nav,state}=ctx;
 const scoped=allExecutions().filter(x=>nav.projectFilter==="all"||x.projectId===nav.projectFilter);
 const work=issues().filter(x=>nav.projectFilter==="all"||x.project===nav.projectFilter);
 const runs=scoped.flatMap(x=>x.runs);
 const active=scoped.filter(x=>x.active);
 const usage=totals(runs);
 const tab=nav.tab||"Live team";
 const unavailable=(name:string)=>empty(name+" is not connected to an objective orchestration backend yet.");
 const cards=scoped.map(x=>`<article class="lt-execution"><div class="between"><b>${e(x.issueKey)} · ${e(x.title)}</b><span>${e(x.phase)}</span></div><p>${e(x.detail||x.cause||"")}</p><div class="lt-agents">${[x.assignee,x.reviewer].filter(a=>a.id).map(a=>`<div><b>${e(a.name)}</b><small>${e(a.duty)} · ${e(a.harness)}</small><small>${e(x.runs.filter(r=>r.agentId===a.id&&r.current).slice(-1)[0]?.state||"No recorded turn")}</small></div>`).join("")}</div><button data-home-issue="${e(x.issueId)}">Open issue</button> <button data-view-trace="${e(x.issueId)}">Open tracer</button></article>`).join("");
 let body="";
 switch(tab){
 case "Objectives": body=panel("Objective orchestration",unavailable("Create objective, dependency planning and pause/resume")+link("Open Working","Objectives"));break;
 case "Workflow":body=panel("Recorded execution workflow",scoped.map(x=>`<article class="lt-execution"><b>${e(x.title)}</b><p>Attempt ${x.attempt} · Review rounds ${x.reviewRounds}/${x.maxReviewRounds}</p><div class="lt-agents">${x.runs.filter(r=>r.current).map(r=>`<div><b>${e(r.agentName)}</b><small>${e(r.purpose)} · ${e(r.state)}</small></div>`).join("")}</div></article>`).join("")||empty("No execution recorded."))+panel("Lead delegation & recovery",unavailable("Autonomous classification and recovery"));break;
 case "Timeline":body=panel("Recorded collaboration",scoped.flatMap(x=>x.messages.map(m=>({x,m}))).sort((a,b)=>b.m.at.localeCompare(a.m.at)).slice(0,100).map(({x,m})=>`<article class="lt-execution"><small>${e(x.issueKey)} · ${e(m.at)}</small><b>${e(m.fromName||m.from)} → ${e(m.to||"Conversation")}</b><p>${e(m.body.slice(0,1000))}</p></article>`).join("")||empty("No collaboration messages recorded."));break;
 case "Context & Cost":body=panel("Measured usage",`<p>Reported cost: ${usage.cost==null?"Unknown":e("$"+usage.cost.toFixed(4))}</p><p>Cost coverage: ${usage.costRuns}/${usage.runs} turns</p>`+link("Usage & Cost","Usage & Cost"))+panel("Context per turn",runs.map(r=>`<article class="lt-execution"><b>${e(r.agentName)} · ${e(r.turnId)}</b><p>Role: ${r.context.roleBytes??"Unknown"} bytes · Knowledge: ${r.context.knowledgeBytes??"Unknown"} bytes · Index: ${r.context.indexBytes??"Unknown"} bytes</p></article>`).join("")||empty("No measured context."));break;
 case "Evidence":body=panel("Review evidence",scoped.flatMap(x=>x.reviews.map(r=>`<article class="lt-execution"><b>${e(x.issueKey)} · ${e(r.verdict)}</b><p>${e(r.summary)}</p><p>${e(r.verification)}</p></article>`)).join("")||empty("No review evidence recorded."))+panel("Adaptive verification",unavailable("Evidence reuse policy"));break;
 case "Owner decisions":body=panel("Owner decisions",link("Open Chat approvals","Chat")+scoped.filter(x=>x.error||x.escalatedAttempts.length).map(x=>`<article class="lt-execution"><b>${e(x.title)}</b><p>${e(x.error||x.cause||"Escalated attempt recorded")}</p><button data-home-issue="${e(x.issueId)}">Inspect issue</button></article>`).join("")+unavailable("Objective-level approvals"));break;
 case "Integrations":body=panel("GitHub & Jira",link("Open issue import","Objectives")+unavailable("Bulk repository and JQL synchronization"))+panel("Workspace intelligence",link("Engineering DNA","Engineering DNA")+link("Project repositories","Projects"))+panel("Harness advisor",link("Harness configuration","Team")+unavailable("Optimization recommendations"));break;
 default:body=panel("Active and recorded executions",cards||empty("No execution recorded for this project."));
 }
 return `<div class="lt-page"><div class="heading"><div><h1>Live Team</h1><small>Engineering collaboration · ${nativeRuntime()?"Desktop runtime":"Browser preview — no runtime"}</small></div>${link("Working","Objectives")}</div><div class="metrics">${[["Issues",work.length],["Active executions",active.length],["Running turns",runs.filter(r=>r.current&&r.state==="RUNNING").length],["Configured agents",Object.keys(state.agentProfiles??{}).length]].map(([label,n])=>`<div class="metric"><small>${label}</small><strong>${n}</strong></div>`).join("")}</div>${ctx.tabs(["Live team","Objectives","Workflow","Timeline","Context & Cost","Evidence","Owner decisions","Integrations"])}${body}</div>`;
}
