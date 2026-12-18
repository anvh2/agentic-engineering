import {useState} from "react";
import {assess, leadDraft, costSummary} from "./decision.mjs";
import type {Issue} from "../services/work-board";
import type {Execution} from "../services/views";
import {profiles, newConversation, thread, conversation, agentChatDrafts, agentDraftKey} from "../services/agent-chat";
import {notify} from "../services/dialogs";
import type {AppState} from "../types";
import "./handoff.css";

export function Handoff({issue, run, state, board}: {issue:Issue; run?:Execution; state:AppState; board:Issue[]}) {
  const agents = profiles(state);
  const [lead, select] = useState("");
  const [request, setRequest] = useState("");
  const [busy, setBusy] = useState(false);
  const project = state.projects.find(p => p.id === issue.project);
  const scope = assess(issue, run, project?.repos.length ?? 0);
  const cost = costSummary(run?.runs ?? []);
  const draft = leadDraft(issue, run, scope, agents.map(a => ({...a,languages:state.agentLanguages?.[a.id]})), board, request);
  async function prepare(button: HTMLButtonElement) {
    if (!lead || busy) return;
    setBusy(true);
    try {
      await newConversation(lead, issue.project, () => {});
      const active = thread(lead, issue.project);
      const key = agentDraftKey(lead, issue.project);
      const chat = conversation(lead, issue.project);
      if (!button.isConnected) return;
      if (!active.selected || chat.error || chat.running || chat.messages.length || agentChatDrafts.get(key)?.trim()) {
        notify("Could not open an empty conversation. Check existing drafts in Chat.");
        return;
      }
      agentChatDrafts.set(key, draft);
      button.dispatchEvent(new CustomEvent("antra:lead-draft", {bubbles:true,detail:{lead,project:issue.project}}));
    } catch (error) {
      notify(String(error));
    } finally { setBusy(false); }
  }
  return <details className="wk-handoff">
    <summary>Plan &amp; handoff · {scope.risk}</summary>
    <div>
      <strong>{scope.reason}</strong>
      <p>{scope.complexity} · {scope.scope || "Unknown"} repos · {scope.confidence} confidence</p>
      <p>{scope.plan}</p>
      <p>{scope.evidence} · {scope.tests} tests this attempt</p>
      <p>{scope.next}</p>
      <small>{cost.turns} recorded turns including retries · {cost.unknown} unmeasured or partial</small>
      {cost.observed > 0 && <small>Reported {cost.reported == null ? "—" : "$"+cost.reported.toFixed(4)} · estimated {cost.estimated == null ? "—" : "$"+cost.estimated.toFixed(4)}</small>}
      <label>Consult an agent as Lead
        <select disabled={busy} value={lead} onChange={e=>select(e.target.value)}>
          <option value="">Choose a team member</option>
          {agents.map(a=><option key={a.id} value={a.id}>{a.name} · {a.role}</option>)}
        </select>
      </label>
      <textarea aria-label="Requested decision" rows={3} maxLength={600} placeholder="What decision do you need?" value={request} onChange={e=>setRequest(e.target.value)}/>
      <details><summary>Preview context</summary><pre>{draft}</pre></details>
      <button disabled={!lead || busy} onClick={e=>void prepare(e.currentTarget)}>Open draft in Chat</button>
      <small>Only Send starts a turn. Direct assignment stays available.</small>
    </div>
  </details>;
}
