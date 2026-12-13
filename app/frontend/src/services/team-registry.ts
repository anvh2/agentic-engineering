import {DeleteTeamAgent, ListInactiveTeamAgents, ListRoles, ListTeamAgents, SaveTeamAgent, SetTeamAgentActive, TeamAgentActivity} from "../wailsjs/go/cmd/IssueRuntime";
import {models, type team} from "../wailsjs/go/models";
import type {AppState} from "../types";
import {nativeRuntime} from "./issue-runtime";
import {dbId, viewId} from "./views";

export interface Profile {
  id:string; name:string; username:string; role:string; harness:"CLAUDE"|"CODEX"; model:string; effort?:string;
  knowledgeRoot:string; languages:string[]; assigned:string[]; assignedGroups:string[];
}

const profile=(agent:team.Agent):Profile=>({
  id:viewId(agent.id), name:agent.name, username:agent.username, role:agent.role?.name??"",
  harness:agent.harness==="CLAUDE"?"CLAUDE":"CODEX", model:agent.model, effort:agent.effort,
  knowledgeRoot:agent.metadata?.knowledge_root??"", languages:agent.metadata?.languages??[],
  assigned:agent.metadata?.assigned??[], assignedGroups:agent.metadata?.assigned_groups??[],
});

let inactive: Profile[] = [];
export const inactiveAgents = (): Profile[] => inactive;

let activity: Map<string, {runs:number; lastActive:string}> | undefined;
let activityKey = "";
export const agentActivity = (id: string) => activity && (activity.get(id) ?? {runs: 0, lastActive: ""});

export async function loadAgentActivity(): Promise<boolean> {
  if (!nativeRuntime()) return false;
  let next: typeof activity;
  try {
    next = new Map(((await TeamAgentActivity()) ?? []).map(entry => [viewId(entry.agent_id), {runs: entry.runs, lastActive: entry.last_active ?? ""}]));
  } catch (error) {
    console.error("Read Team agent activity", error);
  }
  const key = next ? JSON.stringify([...next]) : "";
  if (key === activityKey) return false;
  activity = next;
  activityKey = key;
  return true;
}

export async function loadTeam(state: AppState): Promise<void> {
  if (!nativeRuntime()) return;
  const registered = ((await ListTeamAgents()) ?? []).map(profile);
  try {
    inactive = ((await ListInactiveTeamAgents()) ?? []).map(profile);
  } catch (error) {
    console.error("Read inactive Team agents", error);
    inactive = [];
  }
  state.agentProfiles = Object.fromEntries(registered.map(agent => [agent.id, {
    name: agent.name,
    username: agent.username,
    role: agent.role,
    harness: agent.harness,
    model: agent.model,
    effort: agent.effort,
    knowledgeRoot: agent.knowledgeRoot,
  }]));
  state.agentLanguages = Object.fromEntries(registered.map(agent => [agent.id, agent.languages]));
  state.agentKnowledge = Object.fromEntries(registered.map(agent => [agent.id, agent.assigned]));
  state.agentKnowledgeGroups = Object.fromEntries(registered.map(agent => [agent.id, agent.assignedGroups]));
}

export async function saveTeam(state: AppState, ids = Object.keys(state.agentProfiles ?? {})): Promise<Record<string,string>> {
  const assignedIds: Record<string,string> = {};
  if (!nativeRuntime()) return assignedIds;
  const roles = new Map(((await ListRoles()) ?? []).map(role => [role.name.toLowerCase(), role.id]));
  for (const id of ids) {
    const entry = state.agentProfiles?.[id];
    if (!entry) continue;
    const saved = await SaveTeamAgent(models.Agent.createFrom({
      id: dbId(id),
      username: entry.username || id,
      name: entry.name || id,
      role_id: roles.get(entry.role.toLowerCase()) ?? 0,
      harness: entry.harness,
      model: entry.model,
      effort: entry.effort ?? "",
      metadata: {
        knowledge_root: state.knowledgePack?.root ?? entry.knowledgeRoot ?? "",
        languages: state.agentLanguages?.[id] ?? [],
        assigned: state.agentKnowledge?.[id] ?? [],
        assigned_groups: state.agentKnowledgeGroups?.[id] ?? [],
      },
    }));
    assignedIds[id] = viewId(saved.id);
  }
  return assignedIds;
}

export async function setAgentActive(id: string, active: boolean): Promise<void> {
  if (!nativeRuntime()) return;
  await SetTeamAgentActive(dbId(id), active);
}

export async function deleteAgent(id: string): Promise<void> {
  if (!nativeRuntime()) return;
  await DeleteTeamAgent(dbId(id));
}
