import { WorkingDesktopSettings } from "../wailsjs/go/cmd/IssueRuntime";
import { team } from "../wailsjs/go/models";
import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

type Settings = AppState["settings"];

export async function syncDesktopSettings(
  state: AppState,
  importing = false,
  settings: Settings = state.settings,
  save = importing,
): Promise<void> {
  if (!Number.isFinite(settings.budget) || settings.budget < 0) {
    throw new Error("Budget must be a finite nonnegative number.");
  }
  if (!nativeRuntime()) {
    state.settings = settings;
    return;
  }
  const budgetCents = Math.round(settings.budget * 100);
  const payload = team.DesktopSettings.createFrom({
    approval: Boolean(settings.approval),
    budgetCents,
    budget: budgetCents / 100,
    currency: "USD",
  });
  const saved = await WorkingDesktopSettings(payload, importing, save);
  state.settings = {
    approval: Boolean(saved.approval),
    budget: typeof saved.budgetCents === "number" ? saved.budgetCents / 100 : saved.budget,
  };
}
