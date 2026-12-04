import {renderRunUsage} from "./issue-insights";
import type { ViewContext } from "../view-context";
import { allExecutions } from "../services/issue-runtime";
import { heading, emptyState, action } from "../components/primitives";

// Only native execution records have authoritative per-agent usage.
// Historical demo sessions are intentionally excluded from this view.
export function renderUsageCost(_ctx: ViewContext): string {
  if (!allExecutions().some(run => (run.runs ?? []).length)) return emptyState("No usage recorded yet", "Provider-reported token usage and cost estimates will appear after agent executions.", action("Go to Working", 'data-page="Objectives"', true), "chart");
  return heading("Usage & Cost", "Provider-reported usage from Working executions") +
    renderRunUsage() +
    `<p class="note">Unreported usage and subscription billing remain unavailable. Costs shown are estimates only when reported by the native harness.</p>`;
}
