import type { ViewContext } from "../view-context";
import { escapeHTML as e, emptyState } from "../components/primitives";
import { issues, enumLabel, type Issue } from "../services/work-board";
import { allExecutions } from "../services/issue-runtime";
import { messageTime, messageTimeTitle } from "../services/message-time";
import { activityStatus } from "../services/activity-status";
import { agentNames, agentProduct, agentStatus } from "../services/agent-connection";
import { harnessReadiness, budgetGuidance } from "../services/readiness";

const button = (label: string, attrs: string, primary = false) =>
  `<button ${primary ? 'class="primary"' : ""} ${attrs}>${e(label)}</button>`;
const empty = (title: string, description: string, cta = "") =>
  `<div class="home-empty"><span aria-hidden="true" class="home-empty-icon">◌</span><b>${e(title)}</b><small>${e(description)}</small>${cta}</div>`;
const section = (title: string, body: string, cta = "") =>
  `<section class="home-section"><div class="between"><h2>${e(title)}</h2>${cta}</div>${body}</section>`;

function connectAgents(): string {
  const rows = agentNames.map(name => harnessReadiness(agentStatus(name)));
  if (rows.every(row => row.ready)) return "";
  // One ready harness is enough to start: Claude can be both Developer and Reviewer.
  // Show the other one as an optional upgrade instead of a blocking checklist.
  if (rows.some(row => row.ready)) {
    const missing = rows.filter(row => !row.ready).map(row => agentProduct(row.name)).join(" and ");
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
  const current = records.filter(issue => ["TODO", "IN_PROGRESS", "IN_REVIEW"].includes(issue.status));
  const newIssue = button("+ New issue", 'data-home-issue="new"', true);
  const teamAction = button("Add agent", 'data-home-team="new"');
  const repoAction = button("Link repository", 'data-home-repositories');
  const knowledgeAction = button("Connect", 'data-page="Engineering DNA"');
  const steps = [
    { title: "Link a repository", description: "Connect your codebase", done: project.repos.some(id => state.repos.some(repo => repo.id === id)), cta: repoAction },
    // An issue cannot start without a knowledge source (start.go assignment), and the
    // Developer and Reviewer roles come from it, so this step comes before the team.
    { title: "Connect engineering knowledge", description: "Imports the Developer and Reviewer roles and the standards agents follow", done: Boolean(state.knowledgePack), cta: knowledgeAction },
    { title: "Set up your team", description: "Add a Developer and a Reviewer: two agents, both can be Claude", done: agents.length >= 2, cta: teamAction },
    { title: "Create an issue", description: "Start your first engineering task", done: records.length > 0, cta: newIssue },
  ];
  const completed = steps.filter(step => step.done).length;
  const budget = budgetGuidance(state.settings?.budgetCents ?? 0, state.settings?.budgetEnforcement ?? "WARN");
  const setup = completed === steps.length ? "" : section("Get started", `<div class="home-list">${steps.map(step =>
    `<div class="home-row"><span class="home-status ${step.done ? "DONE" : ""}">${step.done ? "✓" : ""}</span><div class="home-grow"><b>${step.title}</b><small>${step.description}</small></div>${step.done ? "<small>Completed</small>" : step.cta}</div>`
  ).join("")}</div>${budget.configured ? "" : `<div class="home-notice between"><span>${e(budget.text)}</span>${button("Review in Settings", 'data-page="Settings"')}</div>`}`, `<small>${completed} of ${steps.length} completed</small>`);
  const work = current.length ? `<div class="home-list">${current.slice(0, 5).map(issue =>
    `<button class="home-row home-click" data-home-issue="${e(issue.id)}"><span class="home-status ${issue.status}"></span><small>${e(issue.issueKey || issue.id)}</small><span class="home-grow">${e(issue.title)}</span><small>${e(enumLabel(issue.status))}</small></button>`
  ).join("")}</div>` : empty(records.length ? "No current work" : "No issues yet", records.length ? "Open Working to manage your issues." : "Create your first issue to get started.", records.length ? button("Open Working", 'data-page="Objectives"') : newIssue);
  const team = agents.length ? `<div class="home-list">${agents.map(([id, agent]) =>
    `<button class="home-row home-click" data-home-team="${e(id)}"><span class="home-avatar">${e((agent.name || id).slice(0, 1).toUpperCase())}</span><span class="home-grow">${e(agent.name || id)}<small>${e(agent.role)}</small></span><small>${activeNames.has(agent.name || id) ? "Working" : "Idle"}</small></button>`
  ).join("")}</div>` : empty("No agents yet", "Set up your engineering team.", teamAction);
  const recent = runs.filter(({ run }) => run.startedAt).sort((a, b) => String(b.run.startedAt).localeCompare(String(a.run.startedAt))).slice(0, 5);
  const activity = recent.length ? `<div class="home-list">${recent.map(({ execution, run }) =>
    `<button class="home-row home-click" data-home-issue="${e(execution.issueId)}"><span class="home-grow">${e(run.agentName)} · ${e(execution.issueKey || execution.issueId)}<small title="${e(messageTimeTitle(run.startedAt))}">${e(messageTime(run.startedAt))}</small></span><small>${e(activityStatus(execution, run))}</small></button>`
  ).join("")}</div>` : empty("No activity yet", "Execution activity will appear here.");
  return `<div class="home-overview"><div class="heading"><div><h1>Overview</h1><small>Work, team and recent activity.</small></div>${newIssue}</div>${connectAgents()}${setup}
    <div class="metrics home-metrics">${[["In progress", count("IN_PROGRESS")], ["In review", count("IN_REVIEW")], ["Done", count("DONE")], ["Working agents", activeNames.size]].map(([label, value]) => `<div class="metric"><small>${label}</small><strong>${value}</strong></div>`).join("")}</div>
    ${count("IN_REVIEW") ? `<div class="home-notice between"><span>${count("IN_REVIEW")} issue(s) in review</span>${button("View issues", 'data-page="Objectives"')}</div>` : ""}
    ${section("Current work", work, button("View all", 'data-page="Objectives"'))}
    <div class="columns">${section("Team", team, button("View team", 'data-page="Team"'))}${section("Recent activity", activity, button("Executions", 'data-page="Sessions"'))}</div></div>`;
}
