import {ListWorkingIssues, SaveWorkingIssue} from "../wailsjs/go/cmd/IssueRuntime";
import {models, type work} from "../wailsjs/go/models";
import {dbId,viewId} from "./views";
import type {StatusChange} from "./done-override";

export const statuses = ["BACKLOG", "TODO", "IN_PROGRESS", "IN_REVIEW", "DONE"] as const;
export const priorities = ["URGENT", "HIGH", "MEDIUM", "LOW", "LOWEST", "NO_PRIORITY"] as const;
export interface Issue {
  id: string;
  issueKey: string;
  project: string;
  title: string;
  description: string;
  assignee: string;
  reviewer: string;
  repository: string;
  // The objective the issue belongs to, as a view id; empty when standalone.
  objective?: string;
  // Whether it is part of the work the Owner approved with that objective.
  planned?: boolean;
  status: typeof statuses[number];
  priority: typeof priorities[number];
  createdAt: string;
  revision: number;
  workspacePolicy: string;
  commitPolicy: string;
  // Repositories the execution works in, as view ids; empty means every
  // repository linked to the project.
  repositories?: string[];
  // Branch each isolated worktree starts from; empty means the current HEAD.
  baseBranch?: string;
  comments: {id?: string; body: string; at: string}[];
  history?: StatusChange[];
}
const unassigned = "Unassigned";

export {manualDone as manualCompletion} from "./done-override";

export const enumLabel = (value: string) => value.toLowerCase().split("_").map(w => w.charAt(0).toUpperCase() + w.slice(1)).join(" ");
let records: Issue[] = [];
let projectPrefixes = new Map<string,string>();

export function setProjectPrefixes(entries: Iterable<readonly [string,string]>): void {
  projectPrefixes = new Map(entries);
}

function isDesktop(): boolean {
  return Boolean((window as unknown as {go?: {cmd?: {IssueRuntime?: unknown}}}).go?.cmd?.IssueRuntime);
}
function asIssue(record: work.Issue): Issue {
  const changes = (record.activities ?? []).filter(activity => activity.kind === "STATUS_CHANGED" || activity.kind === "COMPLETED_MANUALLY");
  return {
    id: viewId(record.id),
    issueKey: record.key,
    project: viewId(record.project_id),
    title: record.title,
    description: record.description,
    assignee: viewId(record.assignee_id) || unassigned,
    reviewer: viewId(record.reviewer_id) || unassigned,
    repository: "",
    objective: viewId(record.objective_id),
    planned: Boolean(record.approval_id),
    status: statuses.find(status => status === record.status) ?? "BACKLOG",
    priority: priorities.find(priority => priority === record.priority) ?? "NO_PRIORITY",
    createdAt: record.created_at ?? "",
    revision: record.version,
    workspacePolicy: record.workspace_policy,
    commitPolicy: record.commit_policy,
    repositories: (record.scope?.repository_ids ?? []).map(id => viewId(id)),
    baseBranch: record.scope?.base_branch ?? "",
    comments: (record.comments ?? []).map(comment => ({id: viewId(comment.id), body: comment.content, at: comment.created_at ?? ""})),
    history: changes.map(activity => ({
      from: activity.metadata?.from ?? "",
      to: activity.metadata?.to ?? (activity.kind === "COMPLETED_MANUALLY" ? "DONE" : ""),
      actor: activity.actor === "HUMAN" ? "Director" : "System",
      at: activity.created_at ?? "",
      override: activity.kind === "COMPLETED_MANUALLY" || Boolean(activity.metadata?.override),
      reason: activity.metadata?.reason,
    })),
  };
}

function asRecord(issue: Issue): models.Issue {
  return models.Issue.createFrom({
    id: dbId(issue.id),
    key: issue.issueKey,
    project_id: dbId(issue.project),
    assignee_id: dbId(issue.assignee) || null,
    reviewer_id: dbId(issue.reviewer) || null,
    objective_id: dbId(issue.objective ?? "") || undefined,
    title: issue.title,
    description: issue.description,
    priority: issue.priority,
    status: issue.status,
    workspace_policy: issue.workspacePolicy,
    commit_policy: issue.commitPolicy,
    scope: {repository_ids: (issue.repositories ?? []).map(id => dbId(id)).filter(id => id > 0), base_branch: (issue.baseBranch ?? "").trim()},
    version: issue.revision,
  });
}

export function issues(): readonly Issue[] { return records; }

export async function loadBoard(): Promise<void> {
  if (!isDesktop()) return;
  const result: work.Issue[] = await ListWorkingIssues();
  records = (result ?? []).map(asIssue);
}

export async function saveIssue(issue: Issue): Promise<Issue> {
  if (!isDesktop()) throw new Error("Open the desktop application to save Working issues.");
  const saved = asIssue(await SaveWorkingIssue(asRecord(issue)));
  const index = records.findIndex(existing => existing.id === saved.id);
  if (index < 0) records = [...records, saved];
  else records = records.map(existing => existing.id === saved.id ? saved : existing);
  return saved;
}

export function boardContext(project: string) {
  if (!project) return "";
  const all = records.filter(issue => issue.project === project);
  return JSON.stringify({
    total: all.length,
    counts: Object.fromEntries(statuses.map(status => [status, all.filter(issue => issue.status === status).length])),
    issues: all.slice(0, 20).map(issue => ({
      id: issue.issueKey || issue.id,
      title: issue.title.slice(0, 160),
      status: issue.status,
      assignee: issue.assignee,
      description: issue.description.slice(0, 240),
      repository: issue.repository,
    })),
    truncated: all.length > 20,
  });
}

export function projectPrefix(_project: string, name: string, persisted = ""): string {
  const normalized = name.toLowerCase().replace(/[^a-z0-9]/g, "");
  const defaults = normalized.startsWith("agenticengineering") ? "AEP" : normalized === "nexoraos" ? "NXR" :
    normalized === "cloudfarm" ? "CF" : name.split(/[^a-zA-Z0-9]+/).filter(Boolean).map(word => word[0]).join("").toUpperCase().slice(0, 6) || "PRJ";
  return persisted || projectPrefixes.get(_project) || defaults;
}
export function setProjectPrefix(prefix: string): string {
  const value = prefix.trim().toUpperCase();
  if (!/^[A-Z][A-Z0-9]{1,7}$/.test(value)) throw new Error("Use 2–8 letters or digits, starting with a letter.");
  return value;
}
