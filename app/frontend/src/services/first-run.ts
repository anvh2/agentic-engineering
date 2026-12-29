// First-run guidance for a new engineer (consolidated from PR #211).
//
// An issue cannot start without engineering knowledge (IssueKnowledgeRequired in
// the execution workflow) and the Developer and Reviewer roles come from it, so
// the Overview checklist asks for knowledge before the team, and the team step is
// done only at two agents, which a start requires (assignee and reviewer differ).

export interface SetupFacts {
  repositoryLinked: boolean;
  knowledgeConnected: boolean;
  agentCount: number;
  issueCount: number;
}

export interface SetupStep {
  id: "repository" | "knowledge" | "team" | "issue";
  title: string;
  description: string;
  done: boolean;
}

export function setupSteps(facts: SetupFacts): SetupStep[] {
  return [
    { id: "repository", title: "Link a repository", description: "Connect your codebase", done: facts.repositoryLinked },
    { id: "knowledge", title: "Connect engineering knowledge", description: "Imports the Developer and Reviewer roles and the standards agents follow", done: facts.knowledgeConnected },
    { id: "team", title: "Set up your team", description: "Add a Developer and a Reviewer: two agents, both can use the same harness", done: facts.agentCount >= 2 },
    { id: "issue", title: "Create an issue", description: "Start your first engineering task", done: facts.issueCount > 0 },
  ];
}

// One ready harness is enough to start: the same harness can be Developer and
// Reviewer. Returns the names of the harnesses to show as optional, or null when
// the full "Connect your agents" checklist is needed (none ready) or nothing is
// missing (all ready).
export function optionalHarnesses(rows: { name: string; ready: boolean }[]): string[] | null {
  if (rows.every(row => row.ready) || !rows.some(row => row.ready)) return null;
  return rows.filter(row => !row.ready).map(row => row.name);
}

// Roles the New agent form can offer: local roles plus the roles a connected
// knowledge pack imports, deduplicated in that order.
export function newAgentRoles(localRoles: string[], packRoles: string[]): string[] {
  return [...new Set([...localRoles, ...packRoles])];
}
