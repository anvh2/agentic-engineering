import type { ViewContext } from "../view-context";
import { action, heading, panel, line } from "../components/primitives";
export function renderSettings(ctx: ViewContext): string {
  const {state} = ctx;
  return heading("Settings","Local-first desktop preferences")+panel("Architecture",line("Backend","Go + Wails")+line("Data","UI demo in localStorage")+line("Embedded MCP","Planned; not connected")+line("Claude / Codex CLI","Not connected"))+panel("Budget",`<label>Estimated budget per objective (USD)</label><input type="number" min="0" id="budget" value="${state.settings.budget}">${action("Save","data-save-budget",true)}`);
}
