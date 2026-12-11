import {ImportWorkingIssues, ListWorkingIssues, SaveWorkingIssue} from "../wailsjs/go/cmd/IssueRuntime";
import {working} from "../wailsjs/go/models";

export const statuses = ["BACKLOG", "TODO", "IN_PROGRESS", "IN_REVIEW", "DONE"] as const;
export const priorities = ["URGENT", "HIGH", "MEDIUM", "LOW", "LOWEST", "NO_PRIORITY"] as const;
export type Issue = Omit<working.Issue, "status" | "priority" | "comments" | "convertValues"> & {
  status: typeof statuses[number];
  priority: typeof priorities[number];
  comments: {id?: string; body: string; at: string}[];
};

/** Execution states the Director may complete by hand; "" is an issue that never ran. */
export const completablePhases: readonly string[] = ["", "FAILED", "STOPPED", "INTERRUPTED"];
/** The manual completion that put an issue in Done, when no accepted execution did. */
export const manualCompletion = (issue: Issue, phase = "") =>
  issue.status === "DONE" && completablePhases.includes(phase) ? issue.completions?.at(-1) : undefined;

export const enumLabel = (value: string) => value.toLowerCase().split("_").map(w => w.charAt(0).toUpperCase() + w.slice(1)).join(" ");
const legacyKey = "ae-work-board-v1";
let records: Issue[] = [];
let projectPrefixes = new Map<string,string>();

export function setProjectPrefixes(entries: Iterable<readonly [string,string]>): void {
  projectPrefixes = new Map(entries);
}

function isDesktop(): boolean {
  return Boolean((window as unknown as {go?: {cmd?: {IssueRuntime?: unknown}}}).go?.cmd?.IssueRuntime);
}
function asIssue(record: working.Issue): Issue {
  return {
    ...record,
    status: statuses.find(status => status === record.status) ?? "BACKLOG",
    priority: priorities.find(priority => priority === record.priority) ?? "NO_PRIORITY",
    comments: record.comments ?? [],
  };
}

export function issues(): readonly Issue[] { return records; }

export async function loadBoard(migrate = false): Promise<void> {
  if (!isDesktop()) return;
  let result: working.Issue[];
  if (migrate) {
    try {
      const source = JSON.parse(localStorage.getItem(legacyKey) || "[]");
      const old = Array.isArray(source) ? source : [];
      const normalize = (value: string) => value.trim().toUpperCase().replace(/\s+/g, "_");
      // Forward legacy fields to the Go import decoder before generated models discard them.
      result = await ImportWorkingIssues(old.map(issue => ({
        ...issue,
        status: normalize(issue.status || "BACKLOG"),
        priority: normalize(issue.priority || "NO_PRIORITY"),
      } as working.Issue)));
    } catch (error) {
      if (String(error).includes("desktop is not ready")) throw error;
      window.alert("Some Working issues could not be imported. The original issues are still on this desktop. " + String(error));
      result = await ListWorkingIssues();
    }
  } else {
    result = await ListWorkingIssues();
  }
  records = (result ?? []).map(asIssue);
}

export async function saveIssue(issue: Issue): Promise<Issue> {
  if (!isDesktop()) throw new Error("Open the desktop application to save Working issues.");
  const saved = asIssue(await SaveWorkingIssue(working.Issue.createFrom(issue)));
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
