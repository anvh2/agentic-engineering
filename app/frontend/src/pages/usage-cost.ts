import {renderRunUsage} from "./issue-insights";
import type { ViewContext } from "../view-context";
import { allExecutions, totals, money, nonCacheReadTokens, tokens } from "../services/issue-runtime";
import { heading, emptyState, action, escapeHTML as e } from "../components/primitives";
import { agentProduct } from "../services/agent-connection";
import { hasChatUsage, renderChatUsage, chatUsageSummary } from "../services/chat-usage";

export function renderUsageCost(ctx: ViewContext): string {
  const runs=allExecutions().flatMap(run=>run.runs??[]);
  const executions=runs.length>0;
  if (!executions && !hasChatUsage()) return emptyState("No usage recorded yet", "Provider-reported token usage and cost estimates will appear after agent executions or chats.", action("Go to Working", 'data-page="Objectives"', true), "chart");
  const issueTotals=totals(runs);
  const chat=chatUsageSummary()?.providers??[];
  const providerRows=[...new Set([...runs.map(r=>r.harness),...chat.map(p=>p.provider)])].filter(Boolean).map(h=>{
    const sum=totals(runs.filter(r=>r.harness===h)),direct=chat.find(p=>p.provider===h);
    return {h,sum,direct};
  });
  const max=Math.max(1,...providerRows.map(p=>p.sum.nonCacheRead??0));
  const overview=`<div class="desk-metrics">${[["Reported issue cost",money(issueTotals.cost)],["Non-cache-read tokens",nonCacheReadTokens(issueTotals)],["Output tokens",tokens(issueTotals.output)],["Recorded issue turns",String(issueTotals.runs)]].map(([k,v])=>`<div class="desk-metric"><small>${e(k)}</small><strong>${e(v)}</strong></div>`).join("")}</div><div class="desk-grid-two"><section class="desk-card"><header class="desk-card-header"><h2>Reported usage by harness</h2><small>Issue turns only</small></header><div class="desk-card-body">${providerRows.map(({h,sum,direct})=>`<div class="desk-usage-row"><div class="between"><strong>${e(agentProduct(h))}</strong><small>${e(nonCacheReadTokens(sum))} non-cache-read</small></div>${sum.nonCacheRead!==null?`<div class="desk-progress" role="meter" aria-label="${e(h)} relative reported usage" aria-valuemin="0" aria-valuemax="${max}" aria-valuenow="${sum.nonCacheRead}"><span style="width:${100*sum.nonCacheRead/max}%"></span></div>`:"<small>No issue token measurement</small>"}<small>${sum.runs} issue turns · ${e(money(sum.cost))} known estimate${direct?" · "+direct.replies+" direct chat replies (separate)":""}</small></div>`).join("")}</div></section><section class="desk-card"><header class="desk-card-header"><h2>Budget</h2></header><div class="desk-card-body"><div class="desk-budget-value">${ctx.state.settings.budgetCents?e(money(ctx.state.settings.budgetCents/100)):"Not configured"}</div><small>Configured estimate per issue, not a subscription quota</small><div class="line between"><span>Enforcement</span><strong>${ctx.state.settings.budgetEnforcement==="HARD"?"Stop before next turn":"Warn only"}</strong></div><div class="line between"><span>Native quota</span><strong>Provider managed</strong></div>${action("Configure budget",'data-page="Settings"')}</div></section></div>`;
  return '<div class="desk-page desk-usage">'+heading("Usage & Cost", "Provider-reported usage from Working executions and Director Chat") +overview+
    (executions ? renderRunUsage() : "") +
    renderChatUsage() +
    `<p class="note">Unreported usage and subscription billing remain unavailable. Costs shown are estimates only when reported by the native harness.</p></div>`;
}
