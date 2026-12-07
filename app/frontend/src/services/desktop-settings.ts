import { WorkingDesktopSettings } from "../wailsjs/go/cmd/IssueRuntime";
import { team } from "../wailsjs/go/models";
import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

type Settings = AppState["settings"];

/** Parses the Director's dollar amount into the stored integer cents. */
export function budgetCentsFrom(dollars: string): number {
  const cents = Math.round(Number(dollars || "0") * 100);
  if (!Number.isSafeInteger(cents) || cents < 0) {
    throw new Error("Budget must be a nonnegative dollar amount.");
  }
  return cents;
}

export async function syncDesktopSettings(
  state: AppState,
  importing = false,
  settings: Settings = state.settings,
  save = importing,
): Promise<void> {
  if (!nativeRuntime()) {
    state.settings = settings;
    return;
  }
  const payload = team.DesktopSettings.createFrom({ budgetCents: settings.budgetCents, currency: "USD", budgetEnforcement: settings.budgetEnforcement ?? "WARN", nativeProfile: settings.nativeProfile ?? "NATIVE", knowledgeLoading: settings.knowledgeLoading ?? "MANIFEST_FIRST", persistentSessions: settings.persistentSessions ?? "OFF" });
  const saved = await WorkingDesktopSettings(payload, importing, save);
  state.settings = { budgetCents: saved.budgetCents, budgetEnforcement: saved.budgetEnforcement === "HARD" ? "HARD" : "WARN", nativeProfile: saved.nativeProfile === "LEAN" ? "LEAN" : "NATIVE", knowledgeLoading: saved.knowledgeLoading === "FULL_BOOTSTRAP" ? "FULL_BOOTSTRAP" : "MANIFEST_FIRST", persistentSessions: saved.persistentSessions === "ON" ? "ON" : "OFF" };
}
