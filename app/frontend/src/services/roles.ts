import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

type RoleRecord = {name: string; origin: "CUSTOM" | "IMPORTED"; version: string; retired: boolean};
type Bridge = {go?: {cmd?: {IssueRuntime?: {
  WorkingRoles(records: Record<string, string>): Promise<Record<string, string>>;
  WorkingRoleRecords?(): Promise<RoleRecord[]>;
}}}};

export async function syncRoles(state: AppState, records: Record<string, string> = {}): Promise<void> {
  if (!nativeRuntime()) return;
  const runtime = (window as unknown as Bridge).go?.cmd?.IssueRuntime;
  if (!runtime?.WorkingRoles) throw new Error("Native role registry is unavailable.");
  state.roles = await runtime.WorkingRoles(records);
  if (runtime.WorkingRoleRecords) {
    const stored = await runtime.WorkingRoleRecords();
    state.roleOrigins = Object.fromEntries((stored ?? []).map(r => [r.name, r.retired ? "RETIRED" : r.origin]));
  }
}

export const roleReadOnly = (state: AppState, name: string): boolean => {
  const origin = state.roleOrigins?.[name];
  return origin === "IMPORTED" || origin === "RETIRED";
};

export const roleNamed = (roles: Record<string, string>, name: string): string | undefined => {
  const key = name.toLowerCase();
  return Object.keys(roles).find(existing => existing.toLowerCase() === key);
};
