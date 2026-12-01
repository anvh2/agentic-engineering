import type { ViewContext } from "../view-context";
import { action, heading, panel, line } from "../components/primitives";
export function renderSettings(ctx: ViewContext): string {
  const {state} = ctx;
  const isNative = Boolean((window as unknown as {go?: {cmd?: {IssueRuntime?: unknown}}}).go?.cmd?.IssueRuntime);
  const dataSource = isNative ? "SQLite (authoritative)" : "Unavailable in a browser preview";
  return heading("Settings","Local-first desktop preferences")+panel("Architecture",line("Backend","Go + Wails")+line("Data",dataSource)+line("Embedded MCP","In-process HTTP MCP"))+panel("Approval",line("Director acceptance","Always required; agents cannot mark work Done")+line("Native permissions","Each harness keeps its own sandbox and permission rules"))+panel("Budget",`<label>Estimated budget per objective (USD)</label><input type="number" min="0" step="0.01" id="budget" value="${state.settings.budget}">${action("Save","data-save-budget",true)}<p class="note">Stored preference. Execution does not enforce it.</p>`);
}
