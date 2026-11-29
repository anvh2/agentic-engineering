import {renderRunUsage} from "./issue-insights";
import type { ViewContext } from "../view-context";
import { heading } from "../components/primitives";

// Only native execution records have authoritative per-agent usage.
// Historical demo sessions are intentionally excluded from this view.
export function renderUsageCost(_ctx: ViewContext): string {
  return heading("Usage & Cost", "Provider-reported usage from Working executions") +
    renderRunUsage() +
    `<p class="note">Unreported usage and subscription billing remain unavailable. Costs shown are estimates only when reported by the native harness.</p>`;
}
