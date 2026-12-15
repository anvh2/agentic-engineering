import {ListProjects, SaveProject} from "../wailsjs/go/cmd/IssueRuntime";
import type {project as projectModel} from "../wailsjs/go/models";
import type {AppState, DeliveryPolicyValue, Project, Repository} from "../types";
import {nativeRuntime} from "./issue-runtime";
import {projectPrefix, setProjectPrefixes} from "./work-board";
import {dbId, viewId} from "./views";

const policies:DeliveryPolicyValue[]=["KEEP_ISOLATED","EXPORT_PATCHES","LOCAL_COMMITS","PULL_REQUESTS"];
const policyOf=(value:string):DeliveryPolicyValue=>policies.find(p=>p===value)??"KEEP_ISOLATED";

interface Metadata {
  profile?: Project["profile"];
  knowledge?: Record<string,string>;
  sources?: Record<string,string[]>;
  tools?: Project["tools"];
  environments?: Project["environments"];
}

function unusedKey(state: AppState, project: Project): string {
  const derived = projectPrefix(project.id, project.name);
  const base = /^[A-Z]/.test(derived) ? derived : "PRJ";
  const taken = new Set(state.projects.filter(other => other !== project).map(other => other.issuePrefix));
  let key = base;
  for (let n = 2; taken.has(key); n++) key = base.slice(0, 8 - String(n).length) + n;
  return key;
}

function record(state: AppState, project: Project): projectModel.Project {
  const known = new Map(state.repos.map(repo => [repo.id, repo]));
  const sources = Object.fromEntries(Object.entries(project.sources ?? {}).map(([folder, ids]) =>
    [folder, ids.flatMap(id => known.get(id)?.path ?? [])]));
  return {
    id: dbId(project.id),
    name: project.name,
    description: project.description,
    key: project.issuePrefix || unusedKey(state, project),
    delivery_policy: project.deliveryPolicy ?? "KEEP_ISOLATED",
    metadata: {profile: project.profile ?? {}, knowledge: project.knowledge ?? {}, sources, tools: project.tools ?? {}, environments: project.environments ?? []},
    repositories: project.repos.flatMap(id => {
      const repo = known.get(id);
      return repo ? [{id: dbId(repo.id), name: repo.name, local_path: repo.path}] : [];
    }),
  } as unknown as projectModel.Project;
}

function view(row: projectModel.Project): Project {
  const metadata = (row.metadata ?? {}) as Metadata;
  const byPath = new Map((row.repositories ?? []).map(repo => [repo.local_path, viewId(repo.id)]));
  return {
    id: viewId(row.id),
    name: row.name,
    description: row.description,
    issuePrefix: row.key,
    profile: metadata.profile,
    sources: Object.fromEntries(Object.entries(metadata.sources ?? {}).map(([folder, paths]) =>
      [folder, paths.flatMap(path => byPath.get(path) ?? [])])),
    tools: metadata.tools ?? {},
    environments: metadata.environments ?? [],
    repos: (row.repositories ?? []).map(repo => viewId(repo.id)),
    knowledge: metadata.knowledge ?? {},
    deliveryPolicy: policyOf(row.delivery_policy),
  };
}

export async function syncWorkingProjects(state: AppState, options: {save?: boolean}): Promise<Record<string,string>> {
  const assigned: Record<string,string> = {};
  if (!nativeRuntime()) return assigned;
  if (options.save) {
    for (const project of state.projects) {
      const saved = await SaveProject(record(state, project));
      assigned[project.id] = viewId(saved.id);
    }
  }
  const rows = (await ListProjects()) ?? [];
  state.projects = rows.map(view);
  setProjectPrefixes(state.projects.map(project => [project.id, project.issuePrefix ?? ""] as const));
  const linked: Repository[] = rows.flatMap(row => (row.repositories ?? []).map(repo => ({id: viewId(repo.id), name: repo.name, path: repo.local_path})));
  state.repos = [...new Map(linked.map(repo => [repo.id, repo])).values()];
  return assigned;
}
