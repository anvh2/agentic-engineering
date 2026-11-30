import type { ViewContext } from "../view-context";
import { action, heading, panel, line } from "../components/primitives";
export function renderSettings(ctx: ViewContext): string {
  const {state} = ctx;
  const isNative = Boolean((window as unknown as {go?: {cmd?: {IssueRuntime?: unknown}}}).go?.cmd?.IssueRuntime);
  const dataSource = isNative ? "SQLite (authoritative)" : "Browser playground (localStorage)";
  return heading("Settings","Local-first desktop preferences")+panel("Architecture",line("Backend","Go + Wails")+line("Data",dataSource)+line("Embedded MCP","In-process HTTP MCP")+line("Policy mode","Persisted preferences (estimates only)"))+panel("Budget",`<label>Estimated budget per objective (USD)</label><input type="number" min="0" step="0.01" id="budget" value="${state.settings.budget}">${action("Save","data-save-budget",true)}`);
}
