import type { ViewContext } from "../view-context";
import { escapeHTML as e, emptyState } from "../components/primitives";
import { issues, enumLabel, statuses, priorities, type Issue } from "../services/work-board";
import { allExecutions } from "../services/issue-runtime";
import { agentNames, agentProduct, agentStatus } from "../services/agent-connection";
import { harnessReadiness, budgetGuidance } from "../services/readiness";
import { optionalHarnesses, setupSteps } from "../services/first-run";

const button = (label: string, attrs: string, primary = false) =>
  `<button ${primary ? 'class="primary"' : ""} ${attrs}>${e(label)}</button>`;
const section = (title: string, body: string, cta = "") =>
  `<section class="home-section"><div class="between"><h2>${e(title)}</h2>${cta}</div>${body}</section>`;

function connectAgents(): string {
  const rows = agentNames.map(name => harnessReadiness(agentStatus(name)));
  if (rows.every(row => row.ready)) return "";
  const optional = optionalHarnesses(rows);
  if (optional) {
    const missing = optional.map(name => agentProduct(name)).join(" and ");
    return '<p class="note" data-harness-optional>' + e(missing) +
      " is not connected. That is optional: add it under Team to have a second vendor review your Developer's work.</p>";
  }
  const list = rows.map(row =>
    `<div class="home-row" data-harness-readiness="${e(row.name)}"><span class="home-status ${row.ready ? "DONE" : ""}">${row.ready ? "✓" : ""}</span><div class="home-grow"><b>${e(agentProduct(row.name))}</b> <small>${e(row.headline)}</small>` +
    (row.guidance ? `<small>${e(row.guidance)}${row.command ? ` <code>${e(row.command)}</code>` : ""}</small>` : "") + "</div></div>").join("");
  const recheck = rows.some(row => row.canRecheck && !row.ready) ? button("Check again", "data-rescan") : "";
  return section("Connect your agents", `<div class="home-list">${list}</div>`, recheck) +
    '<p class="note">Each harness keeps its own sign-in and permissions. Antra checks them without running a model.</p>';
}

export function renderOverview(ctx: ViewContext): string {
  const { state, nav, getProject } = ctx;
  const project = getProject(nav.projectFilter);
  if (!project && !state.projects.length) {
    return '<div class="home-overview desk-page"><div class="desk-page-head"><h1>Overview</h1></div><div id="overview-attention-root"></div>'+connectAgents() + emptyState(
      "Welcome to Engineering",
      "Create a project to connect repositories and start working with agents.",
      button("+ Create project", 'data-open="project"', true)
    )+"</div>";
  }

  const records = issues().filter(issue => project ? issue.project === project.id : state.projects.some(p=>p.id===issue.project));
  const executions = allExecutions().filter(run => records.some(issue => issue.id === run.issueId));
  const agents = Object.entries(state.agentProfiles ?? {});
  const runs = executions.flatMap(execution => (execution.runs ?? []).map(run => ({ execution, run })));
  const activeNames = new Set(runs.filter(({ execution, run }) => execution.active && run.state === "RUNNING").map(({ run }) => run.agentName));
  const count = (status: Issue["status"]) => records.filter(issue => issue.status === status).length;
  const newIssue = project ? button("+ New issue", 'data-home-issue="new"', true) : "";
  const workingAction = (label:string)=>project?button(label,'data-page="Objectives"'):button("Choose project",'data-page="Projects"');
  const teamAction = button("Add agent", 'data-home-team="new"');
  const repoAction = button("Link repository", 'data-home-repositories');
  const actions = { repository: repoAction, knowledge: button("Connect", 'data-page="Engineering DNA"'), team: teamAction, issue: newIssue };
  const steps = setupSteps({
    repositoryLinked: Boolean(project?.repos.some(id => state.repos.some(repo => repo.id === id))),
    knowledgeConnected: Boolean(state.knowledgePack),
    agentCount: agents.length,
    issueCount: records.length,
  }).map(step => ({ ...step, cta: actions[step.id] }));
  const completed = steps.filter(step => step.done).length;
  const budget = budgetGuidance(state.settings?.budgetCents ?? 0, state.settings?.budgetEnforcement ?? "WARN");
  const setup = !project || completed === steps.length ? "" : section("Get started", `<div class="home-list">${steps.map(step =>
    `<div class="home-row"><span class="home-status ${step.done ? "DONE" : ""}">${step.done ? "✓" : ""}</span><div class="home-grow"><b>${step.title}</b><small>${step.description}</small></div>${step.done ? "<small>Completed</small>" : step.cta}</div>`
  ).join("")}</div>${budget.configured ? "" : `<div class="home-notice between"><span>${e(budget.text)}</span>${button("Review in Settings", 'data-page="Settings"')}</div>`}`, `<small>${completed} of ${steps.length} completed</small>`);
  const work= `<div class="overview-work-body"><div class="overview-progress" role="img" aria-label="${e(statuses.map(status=>enumLabel(status)+": "+count(status)).join(", "))}">${statuses.map(status=>count(status)>0?`<span data-status="${status}" style="flex:${count(status)}"></span>`:"").join("")}</div><div class="overview-distribution">${statuses.map(status=>`<div><span class="overview-dot" data-status="${status}"></span><small>${enumLabel(status)}</small><strong>${count(status)}</strong></div>`).join("")}</div></div>`;
  const team= `<div class="overview-team-stats"><div><strong>${activeNames.size}</strong><small>Working</small></div><div><strong>${Math.max(0,agents.length-activeNames.size)}</strong><small>Not working</small></div><div><strong>${agents.length}</strong><small>Registered</small></div></div>`;
  // Today surfaces only the next few actions, not the entire backlog.
  const activeExecutions=executions.filter(x=>x.active);
  const newest=<T extends {updatedAt:string}>(items:T[])=>[...items].sort((a,b)=>(b.updatedAt||"").localeCompare(a.updatedAt||""));
  const queue=records.filter(i=>["TODO","IN_PROGRESS","IN_REVIEW"].includes(i.status)).sort((a,b)=>
    (["IN_REVIEW","IN_PROGRESS","TODO"].indexOf(a.status)-["IN_REVIEW","IN_PROGRESS","TODO"].indexOf(b.status))||
    (priorities.indexOf(a.priority)-priorities.indexOf(b.priority))||b.createdAt.localeCompare(a.createdAt));
  const issueLink=(id:string,title:string,sub:string,status:string)=>
    `<button class="overview-item" data-home-issue="${e(id)}"><span class="overview-dot" data-status="${e(status)}"></span><span class="overview-item-label"><strong>${e(title)}</strong><small>${e(sub)}</small></span><span class="overview-arrow" aria-hidden="true">↗</span></button>`;
  const queueBody=queue.length?queue.slice(0,3).map(i=>issueLink(i.id,i.title,i.issueKey+" · "+enumLabel(i.status),i.status)).join(""):'<p class="overview-empty">No issues in your active queue.</p>';
  const activeBody=activeExecutions.length?newest(activeExecutions).slice(0,3).map(x=>issueLink(x.issueId,x.title,x.issueKey+" · "+(x.runs.find(r=>r.current&&r.state==="RUNNING")?.agentName||x.assignee.name||"Unassigned")+" · "+enumLabel(x.phase),"IN_PROGRESS")).join(""):'<p class="overview-empty">No active issue executions.</p>';
  const recent=newest(executions).slice(0,3);
  const recentBody=recent.length?recent.map(x=>issueLink(x.issueId,x.title,x.issueKey+" · "+enumLabel(x.phase)+(x.updatedAt&&Number.isFinite(Date.parse(x.updatedAt))?" · "+new Date(x.updatedAt).toLocaleDateString():""),x.active?"IN_PROGRESS":x.phase==="FAILED"?"FAILED":"TODO")).join(""):'<p class="overview-empty">No recent execution activity.</p>';
  const shortcuts=[["Working","Objectives"],["Workspace","Workspace"],["Chat","Chat"],["Pull requests","Pull Requests"],["Agents","Team"],["Executions","Sessions"],["Knowledge","Engineering DNA"],["Tracer","Execution Tracer"]];
  const quick=`<nav class="overview-quick" aria-label="Quick navigation">${shortcuts.map(([label,page])=>`<button data-page="${page}"><span>${label}</span><span aria-hidden="true">↗</span></button>`).join("")}</nav>`;
  const availability=agents.slice().sort(([,a],[,b])=>Number(activeNames.has(b.name||b.username))-Number(activeNames.has(a.name||a.username))).slice(0,3).map(([id,a])=>`<button class="overview-item" data-home-team="${e(id)}"><span class="overview-agent-avatar">${e((a.name||a.username).slice(0,1).toUpperCase())}</span><span class="overview-item-label"><strong>${e(a.name||a.username)}</strong><small>${e(a.role+" · "+agentProduct(a.harness))}</small></span><small>${activeNames.has(a.name||a.username)?"Working":"No active issue"}</small></button>`).join("");
  const linked=new Set((project?[project]:state.projects).flatMap(p=>p.repos).filter(id=>state.repos.some(r=>r.id===id))).size;
  return `<div class="home-overview desk-page"><div class="desk-page-head"><div><h1>Overview</h1><small>${e(project?.name??"All projects")} · ${e([linked+" linked "+(linked===1?"repository":"repositories"),agents.length+" agents"].join(" · "))}</small></div><div class="desk-actions">${workingAction("Open Working")}${newIssue}</div></div>
    <div class="metrics home-metrics">${[["In progress", count("IN_PROGRESS"),"Active work items"], ["In review", count("IN_REVIEW"),"Awaiting review"], ["Completed", count("DONE"),"Completed issues"], ["Active executions", executions.filter(x=>x.active).length,activeNames.size+" working agents"]].map(([label, value, detail]) => `<div class="metric"><small>${label}</small><strong>${value}</strong><small>${detail}</small></div>`).join("")}</div>
    ${quick}
    <div class="overview-today-heading"><h2>Today</h2></div>
    <div id="overview-attention-root"></div>
    <div class="desk-overview-grid">${section("My queue",queueBody,workingAction("View all"))}${section("Active agent runs",activeBody,button("Executions",'data-page="Sessions"'))}</div>
    <div class="desk-overview-grid">${section("Recent activity",recentBody,button("All activity",'data-page="Sessions"'))}${section("Agent availability",team+(availability||'<p class="overview-empty">No agents registered.</p>'),button("Agents",'data-page="Team"'))}</div>
    ${section("Work distribution", work, workingAction("Working"))}
    ${records.length?"":connectAgents()+setup}</div>`;
}
