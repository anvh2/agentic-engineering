import type { ViewContext } from "../view-context";
import { escapeHTML as e, emptyState } from "../components/primitives";
import { issues, enumLabel, statuses, type Issue } from "../services/work-board";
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
  const linked=new Set((project?[project]:state.projects).flatMap(p=>p.repos).filter(id=>state.repos.some(r=>r.id===id))).size;
  return `<div class="home-overview desk-page"><div class="desk-page-head"><div><h1>Overview</h1><small>${e(project?.name??"All projects")} · ${e([linked+" linked "+(linked===1?"repository":"repositories"),agents.length+" agents"].join(" · "))}</small></div><div class="desk-actions">${workingAction("Open Working")}${newIssue}</div></div>
    <div class="metrics home-metrics">${[["In progress", count("IN_PROGRESS"),"Active work items"], ["In review", count("IN_REVIEW"),"Awaiting review"], ["Completed", count("DONE"),"Completed issues"], ["Active executions", executions.filter(x=>x.active).length,activeNames.size+" working agents"]].map(([label, value, detail]) => `<div class="metric"><small>${label}</small><strong>${value}</strong><small>${detail}</small></div>`).join("")}</div>
    <div id="overview-attention-root"></div>
    <div class="desk-overview-grid">${section("Work distribution", work, workingAction("Working"))}${section("Agents", team, button("Agents", 'data-page="Team"'))}</div>
    ${records.length?"":connectAgents()+setup}</div>`;
}
