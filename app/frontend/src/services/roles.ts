import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

type Bridge = {go?: {cmd?: {IssueRuntime?: {
  WorkingRoles(records: Record<string, string>, importing: boolean): Promise<Record<string, string>>;
}}}};

export async function syncRoles(state: AppState, importing = false, records: Record<string, string> = {}): Promise<void> {
  if (!nativeRuntime()) return;
  const runtime = (window as unknown as Bridge).go?.cmd?.IssueRuntime;
  if (!runtime?.WorkingRoles) throw new Error("Native role registry is unavailable.");
  state.roles = await runtime.WorkingRoles(importing ? state.roles : records, importing);
}
