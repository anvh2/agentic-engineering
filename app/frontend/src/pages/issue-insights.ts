import {escapeHTML as e} from "../components/primitives";
import {allExecutions,cacheShare,money,tokens,totals} from "../services/issue-runtime";

const safe=(x:unknown)=>e(String(x??""));
const rows=()=>allExecutions().flatMap(x=>(x.runs??[]).map(run=>({issue:x.issueKey||x.issueId,run})));

export function renderRunTimeline():string {
 const runs=rows();
 const body=runs.map(({issue,run})=>`<tr><td>${safe(issue)}</td><td>${safe(run.agentName)}<small>${safe(run.harness)} · ${safe(run.duty)}</small></td>
   <td>${safe(run.purpose)}</td><td>${safe(String(run.state).toLowerCase().replace(/_/g," "))}</td><td>${safe(run.startedAt)}</td><td>${safe(run.toolFailures)}</td>
   <td><small style="overflow-wrap:anywhere">${safe(run.evidencePath||"Unavailable")}</small></td></tr>`).join("");
 return `<section class="panel"><h3>Native issue runs <small>${runs.length}</small></h3>
   ${runs.length?`<div class="overflow"><table><thead><tr><th>Issue</th><th>Agent</th><th>Purpose</th><th>State</th><th>Started</th><th>MCP failures</th><th>Evidence</th></tr></thead><tbody>${body}</tbody></table></div>`:'<p>No native runs yet. Move a Working issue to In Progress.</p>'}
   </section>`;
}

// Per-group sums keep the count of runs each total covers, so a partial total is
// never presented as complete.
function summary(title:string,groups:Map<string,ReturnType<typeof rows>>):string {
 const body=[...groups].map(([name,group])=>{
  const sum=totals(group.map(r=>r.run));
  const cover=(value:string,count:number)=>safe(value)+(count<sum.runs?` <small>${count}/${sum.runs} runs</small>`:"");
  return `<tr><td>${safe(name)}</td><td>${safe(sum.runs)}</td><td>${cover(tokens(sum.input),sum.inputRuns)}</td><td>${cover(tokens(sum.output),sum.outputRuns)}</td><td>${cover(money(sum.cost),sum.costRuns)}</td></tr>`;
 }).join("");
 return body?`<div class="overflow"><table><thead><tr><th>${title}</th><th>Runs</th><th>Input</th><th>Output</th><th>Estimated USD</th></tr></thead><tbody>${body}</tbody></table></div>`:"";
}
function groupBy(runs:ReturnType<typeof rows>,key:(r:ReturnType<typeof rows>[number])=>string){
 const groups=new Map<string,ReturnType<typeof rows>>();
 for(const r of runs){const name=key(r);groups.set(name,[...(groups.get(name)??[]),r]);}
 return groups;
}

export function renderRunUsage():string {
 const runs=rows();
 const sum=totals(runs.map(r=>r.run));
 const body=runs.flatMap(({issue,run})=>(run.usage??[]).map(u=>`<tr><td>${safe(issue)}</td><td>${safe(run.agentName)}</td><td>${safe(run.harness)}</td>
   <td>${safe(u.model||"Unavailable")}</td><td>${safe(tokens(u.uncachedInput))}</td><td>${safe(tokens(u.cacheRead))}</td><td>${safe(tokens(u.cacheWrite))}</td>
   <td>${safe(tokens(u.peakContext))}</td><td>${safe(tokens(u.outputTokens))}</td><td>${safe(tokens(u.reasoning))}</td><td>${safe(money(u.costUsd))}<small>${safe(u.costKind || "UNKNOWN")}</td></tr>`)).join("");
 return `<section class="panel"><h3>Native issue usage</h3>
   <div class="metrics"><div class="metric"><small>Processed input (summed over requests)</small><strong>${safe(tokens(sum.input))}</strong></div>
   <div class="metric"><small>Uncached input</small><strong>${safe(tokens(sum.uncached))}</strong></div>
   <div class="metric"><small>Cache read (share of processed input)</small><strong>${safe(tokens(sum.cacheRead))} · ${safe(cacheShare(sum))}</strong></div>
   <div class="metric"><small>Cache write</small><strong>${safe(tokens(sum.cacheWrite))}</strong></div>
   <div class="metric"><small>Peak request context</small><strong>${safe(tokens(sum.peakContext))}</strong></div>
   <div class="metric"><small>Reported output</small><strong>${safe(tokens(sum.output))}</strong></div>
   <div class="metric"><small>Reported cost estimate</small><strong>${safe(money(sum.cost))}</strong></div></div>
   ${summary("Agent",groupBy(runs,r=>r.run.agentName))}
   ${summary("Execution",groupBy(runs,r=>r.issue))}
   ${body?`<div class="overflow"><table><thead><tr><th>Issue</th><th>Agent</th><th>Harness</th><th>Model</th><th>Uncached input</th><th>Cache read</th><th>Cache creation</th><th>Peak request context</th><th>Output</th><th>Reasoning (may overlap output)</th><th>Provider API-equivalent estimate USD</th></tr></thead><tbody>${body}</tbody></table></div>`:'<p>No provider-reported usage yet.</p>'}
   <p class="note">Processed input counts the context again on every request of a turn, so it is not context window size; peak request context is the most one request carried. API-equivalent estimates are not subscription quota or billed cost. Unreported cost remains unknown.</p><p class="note">Reported measurements cover ${sum.inputRuns}/${sum.runs} runs for input, ${sum.outputRuns}/${sum.runs} for output, ${sum.peakRuns}/${sum.runs} for peak request context and ${sum.costRuns}/${sum.runs} for estimated cost.</p>
   </section>`;
}
