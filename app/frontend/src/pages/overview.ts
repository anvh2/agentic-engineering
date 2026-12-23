import { renderChatAvatar } from "../components/chat-view";
import { agentChatAvatar } from "../services/chat-conversation";
import type { ViewContext } from "../view-context";
import { escapeHTML as e, emptyState } from "../components/primitives";
import { issues, enumLabel, type Issue } from "../services/work-board";
import { allExecutions } from "../services/issue-runtime";
import { messageTime, messageTimeTitle } from "../services/message-time";
import { activityStatus } from "../services/activity-status";
import { agentNames, agentProduct, agentStatus } from "../services/agent-connection";
import { harnessReadiness, budgetGuidance } from "../services/readiness";
import { optionalHarnesses, setupSteps } from "../services/first-run";

const button = (label: string, attrs: string, primary = false) =>
  `<button ${primary ? 'class="primary"' : ""} ${attrs}>${e(label)}</button>`;
const empty = (title: string, description: string, cta = "") =>
  `<div class="home-empty"><span aria-hidden="true" class="home-empty-icon">◌</span><b>${e(title)}</b><small>${e(description)}</small>${cta}</div>`;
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
  if (!project) {
    const hasProjects = state.projects.length > 0;
    return connectAgents() + emptyState(
      hasProjects ? "Select a project" : "Welcome to Engineering",
      hasProjects ? "Choose a project in Project Management to see its work." : "Create a project to connect repositories and start working with agents.",
      button(hasProjects ? "Manage projects" : "+ Create project", hasProjects ? 'data-page="Projects"' : 'data-open="project"', true)
    );
  }

  const records = issues().filter(issue => issue.project === project.id);
  const executions = allExecutions().filter(run => records.some(issue => issue.id === run.issueId));
  const agents = Object.entries(state.agentProfiles ?? {});
  const runs = executions.flatMap(execution => (execution.runs ?? []).map(run => ({ execution, run })));
  const activeNames = new Set(runs.filter(({ execution, run }) => execution.active && run.state === "RUNNING").map(({ run }) => run.agentName));
  const count = (status: Issue["status"]) => records.filter(issue => issue.status === status).length;
  const current = records.filter(issue => ["TODO", "IN_PROGRESS", "IN_REVIEW"].includes(issue.status)).sort((a,b)=>Number(b.status!=="TODO")-Number(a.status!=="TODO"));
  const newIssue = button("+ New issue", 'data-home-issue="new"', true);
  const teamAction = button("Add agent", 'data-home-team="new"');
  const repoAction = button("Link repository", 'data-home-repositories');
  const actions = { repository: repoAction, knowledge: button("Connect", 'data-page="Engineering DNA"'), team: teamAction, issue: newIssue };
  const steps = setupSteps({
    repositoryLinked: project.repos.some(id => state.repos.some(repo => repo.id === id)),
    knowledgeConnected: Boolean(state.knowledgePack),
    agentCount: agents.length,
    issueCount: records.length,
  }).map(step => ({ ...step, cta: actions[step.id] }));
  const completed = steps.filter(step => step.done).length;
  const budget = budgetGuidance(state.settings?.budgetCents ?? 0, state.settings?.budgetEnforcement ?? "WARN");
  const setup = completed === steps.length ? "" : section("Get started", `<div class="home-list">${steps.map(step =>
    `<div class="home-row"><span class="home-status ${step.done ? "DONE" : ""}">${step.done ? "✓" : ""}</span><div class="home-grow"><b>${step.title}</b><small>${step.description}</small></div>${step.done ? "<small>Completed</small>" : step.cta}</div>`
  ).join("")}</div>${budget.configured ? "" : `<div class="home-notice between"><span>${e(budget.text)}</span>${button("Review in Settings", 'data-page="Settings"')}</div>`}`, `<small>${completed} of ${steps.length} completed</small>`);
  const work = current.length ? `<div class="desk-table-scroll"><table class="desk-data-table"><thead><tr><th>Issue</th><th>Title</th><th>Status</th><th>Agent</th></tr></thead><tbody>${current.slice(0, 8).map(issue=>{
    const agent=state.agentProfiles?.[issue.assignee];
    return `<tr><td><button class="desk-link desk-key" data-home-issue="${e(issue.id)}">${e(issue.issueKey||issue.id)}</button></td><td><button class="desk-link" data-home-issue="${e(issue.id)}">${e(issue.title)}</button></td><td><span class="desk-status" data-status="${issue.status}">${e(enumLabel(issue.status))}</span></td><td>${agent?renderChatAvatar(agentChatAvatar(agent.name||issue.assignee,agent.harness,undefined,issue.assignee),"home-avatar"):"<small>Unassigned</small>"}</td></tr>`;
  }).join("")}</tbody></table></div>` : empty(records.length ? "No current work" : "No issues yet", records.length ? "Open Working to manage your issues." : "Create your first issue to get started.", records.length ? button("Open Working", 'data-page="Objectives"') : newIssue);
  const team = agents.length ? `<div class="home-list">${agents.map(([id, agent]) =>
    `<button class="home-row home-click" data-home-team="${e(id)}">${renderChatAvatar(agentChatAvatar(agent.name||id,agent.harness,undefined,id),"home-avatar")}<span class="home-grow">${e(agent.name || id)}<small>${e(agent.role)}</small></span><span class="desk-status" data-status="${activeNames.has(agent.name||id)?"IN_PROGRESS":"IDLE"}">${activeNames.has(agent.name || id) ? "Working" : "Idle"}</span></button>`
  ).join("")}</div>` : empty("No agents yet", "Set up your engineering team.", teamAction);
  const recent = runs.filter(({ run }) => run.startedAt).sort((a, b) => String(b.run.startedAt).localeCompare(String(a.run.startedAt))).slice(0, 5);
  const activity = recent.length ? `<div class="home-list">${recent.map(({ execution, run }) =>
    `<button class="home-row home-click" data-home-issue="${e(execution.issueId)}"><span class="home-grow">${e(run.agentName)} · ${e(execution.issueKey || execution.issueId)}<small title="${e(messageTimeTitle(run.startedAt))}">${e(messageTime(run.startedAt))}</small></span><small>${e(activityStatus(execution, run))}</small></button>`
  ).join("")}</div>` : empty("No activity yet", "Execution activity will appear here.");
  const linked=project.repos.filter(id=>state.repos.some(r=>r.id===id)).length;
  const context=`<div class="home-list">${[
    ["Pull requests","Review linked repository deliveries","Pull Requests",linked+" linked repos"],
    ["Engineering knowledge",state.knowledgePack?"Connected knowledge pack":"Connect a knowledge source","Engineering DNA",state.knowledgePack?state.knowledgePack.entries.length+" documents":"Not connected"],
    ["Context handoff","Prepare context for the next agent","Context Handoff",Object.keys(project.knowledge??{}).length+" recorded notes"],
    ["Runtime control","Inspect native activity and safety","Runtime Control",executions.filter(x=>x.active).length+" active"]
  ].map(([title,detail,page,status])=>`<button class="home-row home-click" data-page="${page}"><span class="home-grow"><b>${e(title)}</b><small>${e(detail)}</small></span><small>${e(status)}</small><span aria-hidden="true">›</span></button>`).join("")}</div>`;
  return `<div class="home-overview desk-page"><div class="heading"><div><h1>Overview</h1><small>${e(project.name)} · ${e([linked+" linked "+(linked===1?"repository":"repositories"),agents.length+" agents"].join(" · "))}</small></div><div class="desk-actions">${button("Open Working",'data-page="Objectives"')}${newIssue}</div></div>${records.length?"":connectAgents()+setup}
    <div class="metrics home-metrics">${[["In progress", count("IN_PROGRESS"),"Active work items"], ["In review", count("IN_REVIEW"),"Awaiting review"], ["Completed", count("DONE"),"Completed issues"], ["Working agents", activeNames.size,"Observed issue activity"]].map(([label, value, detail]) => `<div class="metric"><small>${label}</small><strong>${value}</strong><small>${detail}</small></div>`).join("")}</div>
    ${count("IN_REVIEW") ? `<div class="home-notice between"><span>${count("IN_REVIEW")} issue(s) in review</span>${button("View issues", 'data-page="Objectives"')}</div>` : ""}
    <div class="desk-overview-grid">${section("Active work", work, button("View all", 'data-page="Objectives"'))}${section("Agent availability", team, button("Team", 'data-page="Team"'))}</div>
    <div class="desk-grid-two">${section("Recent activity", activity, button("Executions", 'data-page="Sessions"'))}${section("Delivery & context", context)}</div>${records.length?connectAgents()+setup:""}</div>`;
}
