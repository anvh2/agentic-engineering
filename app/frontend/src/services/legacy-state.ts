// Earlier builds kept business records in browser storage. They are read here
// only as input for the one-time SQLite import; nothing writes that storage.
// SQLite is the single source of truth.
import type { AppState, Agent } from "../types";

const snapshotKey = "agentic-v2-app-demo";

// Sample records that earlier builds seeded into the snapshot. Unedited copies
// are not user data and are never imported.
const sampleProjects: Record<string, string> = { p1: "Agentic Engineering", p2: "Nexora OS", p3: "CloudFarm" };
const sampleRepositories: Record<string, string> = {
  r1: "~/dev/agentic-engineering", r2: "~/dev/nexora-os", r3: "~/dev/cloudfarm", r4: "~/dev/shared-go-kit",
};
const sampleRoles: Record<string, string> = {
  Developer: "# Developer\n\nUnderstand requirements before implementation.\nPrefer simple, idiomatic, maintainable code.\nVerify correctness, regressions and acceptance criteria.\nPreserve native agent tools, skills and permissions.",
  Reviewer: "# Reviewer\n\nPrioritize correctness, security, maintainability and actionable findings.\nDistinguish defects from preferences.",
  Architect: "# Architect\n\nEvaluate constraints, alternatives, trade-offs and evidence.\nPrefer the simplest viable architecture.",
  Researcher: "# Researcher\n\nPrefer primary sources. Separate verified facts from assumptions.",
};
const sampleDocuments: Record<string, string> = {
  "Engineering principles": "# Engineering Principles\n\nSimplicity first. Evidence over assumptions. Preserve native harnesses.",
  "Working methodology": "# Working Methodology\n\nDiscover → design → implement → verify.",
  "Feedback & lessons": "# Feedback & Lessons\n\nHuman-approved calibration only.",
};

export function emptyState(): AppState {
  return { projects: [], repos: [], roles: {}, knowledge: {}, settings: { budgetCents: 0 } };
}

const record = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const edited = (values: unknown, samples: Record<string, string>): Record<string, string> =>
  Object.fromEntries(Object.entries(record(values) ? values : {})
    .filter((entry): entry is [string, string] => typeof entry[1] === "string" && samples[entry[0]] !== entry[1]));

/** The historical snapshot without sample data, or undefined when there is none. */
export function readLegacyState(): AppState | undefined {
  let value: unknown;
  try { value = JSON.parse(localStorage.getItem(snapshotKey) || "null"); }
  catch { return undefined; }
  if (!record(value) || !Array.isArray(value.projects) || !Array.isArray(value.repos)) return undefined;
  const old = value as unknown as AppState;
  const repos = old.repos.filter(repo => sampleRepositories[repo.id] !== repo.path);
  const projects = old.projects
    .map(project => ({ ...project, knowledge: project.knowledge ?? {}, repos: (project.repos ?? []).filter(id => repos.some(repo => repo.id === id)) }))
    .filter(project => sampleProjects[project.id] !== project.name || project.repos.length > 0 || Object.keys(project.knowledge).length > 0);
  // Earlier builds kept a dollar amount; 10 with approval on was sample data.
  const previous = (value.settings ?? {}) as { budget?: unknown; approval?: unknown };
  const dollars = previous.budget === 10 && previous.approval === true ? 0 : Number(previous.budget);
  const budgetCents = Number.isFinite(dollars) && dollars > 0 ? Math.round(dollars * 100) : 0;
  return {
    ...emptyState(),
    projects,
    repos,
    roles: edited(old.roles, sampleRoles),
    knowledge: edited(old.knowledge, sampleDocuments),
    settings: { budgetCents },
    agentProfiles: old.agentProfiles,
    agentKnowledge: old.agentKnowledge,
    agentKnowledgeGroups: old.agentKnowledgeGroups,
    agentLanguages: old.agentLanguages,
    knowledgeDrafts: old.knowledgeDrafts,
    knowledgePack: old.knowledgePack,
  };
}

/** Executable overrides earlier builds kept per harness. */
export function readLegacyHarnessPaths(): Partial<Record<Agent, string>> {
  const paths: Partial<Record<Agent, string>> = {};
  for (const name of ["Claude", "Codex"] as const) {
    try {
      const path = localStorage.getItem("agent-path:" + name);
      if (path) paths[name] = path;
    } catch { /* storage is unavailable */ }
  }
  return paths;
}
