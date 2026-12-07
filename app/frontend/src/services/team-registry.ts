import {DeleteTeamAgent, ImportTeam, ListInactiveTeamAgents, ListTeamAgents, SaveTeamAgents, SetTeamAgentActive, TeamAgentActivity} from "../wailsjs/go/cmd/IssueRuntime";
import {team} from "../wailsjs/go/models";
import type {AppState} from "../types";
import {nativeRuntime} from "./issue-runtime";

/** Deactivated agents: out of the Team and assignment lists, history kept. */
let inactive: team.Profile[] = [];
export const inactiveAgents = (): team.Profile[] => inactive;

/** Recorded native runs per agent; undefined until they have been read. */
let activity: Map<string, team.AgentActivity> | undefined;
let activityKey = "";
export const agentActivity = (id: string) => activity && {runs: activity.get(id)?.runs ?? 0, lastActive: activity.get(id)?.lastActive ?? ""};

/** Reads the run summary again. Resolves true when what is shown has changed. */
export async function loadAgentActivity(): Promise<boolean> {
  if (!nativeRuntime()) return false;
  let next: Map<string, team.AgentActivity> | undefined;
  try {
    next = new Map(((await TeamAgentActivity()) ?? []).map(entry => [entry.agentId, entry]));
  } catch (error) {
    console.error("Read Team agent activity", error);
  }
  const key = next ? JSON.stringify([...next.values()]) : "";
  if (key === activityKey) return false;
  activity = next;
  activityKey = key;
  return true;
}

function teamProfiles(state: AppState, ids: string[]): team.Profile[] {
  return ids.flatMap(id => {
    const entry = state.agentProfiles?.[id];
    if (!entry) return [];
    return [team.Profile.createFrom({
      ...entry,
      id,
      username: entry.username || (entry as {handle?: string}).handle || id,
      name: entry.name || id,
      knowledgeRoot: state.knowledgePack?.root ?? entry.knowledgeRoot ?? "",
      languages: state.agentLanguages?.[id] ?? [],
      assigned: state.agentKnowledge?.[id] ?? [],
      assignedGroups: state.agentKnowledgeGroups?.[id] ?? [],
    })];
  });
}

export async function loadTeam(state: AppState, migrate = false): Promise<void> {
  if (!nativeRuntime()) return;
  let registered: team.Profile[];
  if (migrate) {
    try {
      registered = await ImportTeam(teamProfiles(state, Object.keys(state.agentProfiles ?? {})));
    } catch (error) {
      if (String(error).includes("desktop is not ready")) throw error;
      window.alert("Some saved Team profiles could not be imported. The original records are still on this desktop. " + String(error));
      registered = await ListTeamAgents();
    }
  } else {
    registered = await ListTeamAgents();
  }
  try {
    inactive = (await ListInactiveTeamAgents()) ?? [];
  } catch (error) {
    console.error("Read inactive Team agents", error);
    inactive = [];
  }
  state.agentProfiles = Object.fromEntries((registered ?? []).map(agent => [agent.id, {
    name: agent.name,
    username: agent.username,
    role: agent.role,
    harness: agent.harness === "Claude" ? "Claude" : "Codex",
    model: agent.model,
    effort: agent.effort,
    knowledgeRoot: agent.knowledgeRoot,
  }]));
  state.agentLanguages = Object.fromEntries((registered ?? []).map(agent => [agent.id, agent.languages ?? []]));
  state.agentKnowledge = Object.fromEntries((registered ?? []).map(agent => [agent.id, agent.assigned ?? []]));
  state.agentKnowledgeGroups = Object.fromEntries((registered ?? []).map(agent => [agent.id, agent.assignedGroups ?? []]));
}

export async function saveTeam(state: AppState, ids = Object.keys(state.agentProfiles ?? {})): Promise<void> {
  if (!nativeRuntime()) return;
  await SaveTeamAgents(teamProfiles(state, ids));
}

export async function setAgentActive(id: string, active: boolean): Promise<void> {
  if (!nativeRuntime()) return;
  await SetTeamAgentActive(id, active);
}

/** Deletes an agent with no issues, runs or chats on record; others must be deactivated. */
export async function deleteAgent(id: string): Promise<void> {
  if (!nativeRuntime()) return;
  await DeleteTeamAgent(id);
}
