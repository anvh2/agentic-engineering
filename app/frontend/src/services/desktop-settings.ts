import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

type Settings = AppState["settings"];
type Bridge = {go?: {cmd?: {IssueRuntime?: {
  WorkingDesktopSettings(settings: Record<string, number>, importing: boolean): Promise<Record<string, number>>;
}}}};

export async function syncDesktopSettings(state: AppState, importing = false, settings: Settings = state.settings): Promise<void> {
  if (!Number.isFinite(settings.budget) || settings.budget < 0) throw new Error("Budget must be a finite nonnegative number.");
  if (!nativeRuntime()) { state.settings = settings; return; }
  const runtime = (window as unknown as Bridge).go?.cmd?.IssueRuntime;
  if (!runtime?.WorkingDesktopSettings) throw new Error("Native desktop settings storage is unavailable.");
  const saved = await runtime.WorkingDesktopSettings({approval:settings.approval ? 1 : 0, budget:settings.budget}, importing);
  state.settings = {approval:saved.approval === 1, budget:saved.budget};
}
