import { SaveDesktopSettings, Settings as ReadSettings } from "../wailsjs/go/cmd/IssueRuntime";
import { models } from "../wailsjs/go/models";
import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

type Settings = AppState["settings"];

export function budgetCentsFrom(dollars: string): number {
  const cents = Math.round(Number(dollars || "0") * 100);
  if (!Number.isSafeInteger(cents) || cents < 0) {
    throw new Error("Budget must be a nonnegative dollar amount.");
  }
  return cents;
}

export async function syncDesktopSettings(
  state: AppState,
  settings: Settings = state.settings,
  save = false,
): Promise<void> {
  if (!nativeRuntime()) {
    state.settings = settings;
    return;
  }
  const payload = models.DesktopSettings.createFrom({ budget_cents: settings.budgetCents, currency: "USD", budget_enforcement: settings.budgetEnforcement ?? "WARN", native_profile: settings.nativeProfile ?? "NATIVE", knowledge_loading: settings.knowledgeLoading ?? "MANIFEST_FIRST" });
  const stored = save ? await SaveDesktopSettings(payload) : await ReadSettings();
  const saved = stored.metadata.desktop;
  state.settings = { budgetCents: saved.budget_cents, budgetEnforcement: saved.budget_enforcement === "HARD" ? "HARD" : "WARN", nativeProfile: saved.native_profile === "LEAN" ? "LEAN" : "NATIVE", knowledgeLoading: saved.knowledge_loading === "FULL_BOOTSTRAP" ? "FULL_BOOTSTRAP" : "MANIFEST_FIRST" };
}
