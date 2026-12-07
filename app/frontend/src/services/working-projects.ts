import { WorkingProjects } from "../wailsjs/go/cmd/IssueRuntime";
import { working } from "../wailsjs/go/models";
import type { AppState, DeliveryPolicyValue } from "../types";
import { nativeRuntime } from "./issue-runtime";
import { setProjectPrefixes } from "./work-board";

const policies:DeliveryPolicyValue[]=["KEEP_ISOLATED","EXPORT_PATCHES","LOCAL_COMMITS","PULL_REQUESTS"];
const policyOf=(value:string):DeliveryPolicyValue=>policies.find(p=>p===value)??"KEEP_ISOLATED";

export async function syncWorkingProjects(state: AppState, options: {migrate?: boolean; save?: boolean}): Promise<void> {
  if (!nativeRuntime()) return;
  const input = options.save || options.migrate ? state.projects.map(project => working.Project.createFrom({
    id: project.id,
    name: project.name,
    description: project.description,
    issuePrefix: project.issuePrefix ?? "",
    profile: project.profile ?? {},
    sources: project.sources ?? {},
    tools: project.tools ?? {},
    environments: project.environments ?? [],
    repositories: state.repos.filter(repo => project.repos.includes(repo.id)),
    defaultRepository: project.defaultRepo ?? "",
    knowledge: project.knowledge ?? {},
    deliveryPolicy: project.deliveryPolicy ?? "KEEP_ISOLATED",
    deliveryDependencies: project.deliveryDependencies ?? [],
  })) : [];
  let rows: working.Project[];
  try {
    rows = await WorkingProjects(input, Boolean(options.migrate));
  } catch (error) {
    if (!options.migrate || String(error).includes("desktop is not ready")) throw error;
    window.alert("Some projects could not be imported. The original projects are still on this desktop. " + String(error));
    rows = await WorkingProjects([], false);
  }
  state.projects = (rows ?? []).map(project => ({
    id: project.id,
    name: project.name,
    description: project.description,
    issuePrefix: project.issuePrefix,
    profile: project.profile,
    sources: project.sources ?? {},
    tools: project.tools ?? {},
    environments: project.environments ?? [],
    repos: (project.repositories ?? []).map(repo => repo.id),
    defaultRepo: project.defaultRepository,
    knowledge: project.knowledge ?? {},
    deliveryPolicy: policyOf(project.deliveryPolicy),
    deliveryDependencies: project.deliveryDependencies ?? [],
  }));
  setProjectPrefixes(state.projects.map(project => [project.id, project.issuePrefix ?? ""] as const));
  const linked = (rows ?? []).flatMap(project => project.repositories ?? []);
  state.repos = [...new Map(linked.map(repo => [repo.id, repo])).values()];
}
