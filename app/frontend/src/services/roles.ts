import {ListRoles, SaveRole} from "../wailsjs/go/cmd/IssueRuntime";
import {models} from "../wailsjs/go/models";
import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

export async function syncRoles(state: AppState, records: Record<string, string> = {}): Promise<void> {
  if (!nativeRuntime()) return;
  let stored = (await ListRoles()) ?? [];
  const changed = Object.entries(records);
  for (const [name, instructions] of changed) {
    const existing = stored.find(role => role.name.toLowerCase() === name.toLowerCase());
    await SaveRole(models.Role.createFrom({
      id: existing?.id ?? 0,
      name: existing?.name ?? name,
      instructions,
      status: existing?.status ?? "ACTIVE",
      metadata: existing?.metadata ?? {},
    }));
  }
  if (changed.length) stored = (await ListRoles()) ?? [];
  state.roles = Object.fromEntries(stored.map(role => [role.name, role.instructions]));
  state.roleOrigins = Object.fromEntries(stored.map(role =>
    [role.name, role.status === "INACTIVE" ? "RETIRED" : role.metadata?.import ? "IMPORTED" : "CUSTOM"]));
}

export const roleReadOnly = (state: AppState, name: string): boolean => {
  const origin = state.roleOrigins?.[name];
  return origin === "IMPORTED" || origin === "RETIRED";
};

export const roleNamed = (roles: Record<string, string>, name: string): string | undefined => {
  const key = name.toLowerCase();
  return Object.keys(roles).find(existing => existing.toLowerCase() === key);
};
