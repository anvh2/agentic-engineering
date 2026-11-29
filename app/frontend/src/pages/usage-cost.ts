import {renderRunUsage} from "./issue-insights";
import type { ViewContext } from "../view-context";
import { escapeHTML, cash, sum, heading, panel, line } from "../components/primitives";
export function renderUsageCost(ctx: ViewContext): string {
  const {nav,visibleObjectives,visibleSessions,options,table} = ctx;
  const {usageAgent} = nav;
  const objectives=visibleObjectives(),sessions=visibleSessions();
  {const selected=sessions.filter((s)=>usageAgent==="All"||s.agent===usageAgent);return heading("Usage & Cost","Native issue runs and illustrative estimates",`<select id="agent-filter">${options(["All","Claude","Codex"],usageAgent)}</select>`)+`<div class="metrics"><div class="metric"><small>Tokens</small><strong>${sum(selected,"tokens").toLocaleString()}</strong></div><div class="metric"><small>Estimated cost</small><strong>${cash(sum(selected,"cost"))}</strong></div></div>`+panel("By objective",objectives.map((o)=>line(escapeHTML(o.title),cash(sum(selected.filter((s)=>s.objective===o.id),"cost")))).join(""))+panel("Illustrative sessions",table(selected))+renderRunUsage()+`<p class="note">Actual subscription billing is unavailable. Shared repositories do not duplicate cost.</p>`}
}
