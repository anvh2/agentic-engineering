import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

type RoleRecord = {name: string; origin: "CUSTOM" | "IMPORTED"; version: string; retired: boolean};
type Bridge = {go?: {cmd?: {IssueRuntime?: {
  WorkingRoles(records: Record<string, string>, importing: boolean): Promise<Record<string, string>>;
  WorkingRoleRecords?(): Promise<RoleRecord[]>;
}}}};

// SQLite is the source of truth for roles. Imported roles come from the
// knowledge source and are read-only; roleOrigins tells the UI which is which.
export async function syncRoles(state: AppState, importing = false, records: Record<string, string> = {}): Promise<void> {
  if (!nativeRuntime()) return;
  const runtime = (window as unknown as Bridge).go?.cmd?.IssueRuntime;
  if (!runtime?.WorkingRoles) throw new Error("Native role registry is unavailable.");
  state.roles = await runtime.WorkingRoles(importing ? state.roles : records, importing);
  if (runtime.WorkingRoleRecords) {
    const stored = await runtime.WorkingRoleRecords();
    state.roleOrigins = Object.fromEntries((stored ?? []).map(r => [r.name, r.retired ? "RETIRED" : r.origin]));
  }
}

export const roleReadOnly = (state: AppState, name: string): boolean => {
  const origin = state.roleOrigins?.[name];
  return origin === "IMPORTED" || origin === "RETIRED";
};
