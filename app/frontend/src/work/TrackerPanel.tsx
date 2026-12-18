import {useRef, useState} from "react";
import {ArrowDownToLine, ArrowUpFromLine, RefreshCw} from "lucide-react";
import {SyncIssue} from "../wailsjs/go/cmd/IssueRuntime";
import {work} from "../wailsjs/go/models";
import {confirmAction} from "../services/dialogs";
import {issues, loadBoard, enumLabel, type Issue} from "../services/work-board";
import {compareTracker} from "./sync-policy.mjs";
import "./tracker.css";

type Props = {
  provider: "GitHub" | "Jira";
  project: string;
  local?: Issue;
  backlog?: boolean;
  onChanged?: () => void;
  onDone?: () => void;
  onBack?: () => void;
  dirty?: boolean;
};

export function TrackerPanel({provider, project, local, backlog, onChanged, onDone, onBack, dirty}: Props) {
  const [reference, setReference] = useState(local?.source?.ref ?? "");
  const [remote, setRemote] = useState<work.RemoteIssue>();
  const [message, setMessage] = useState("");
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const [transition, setTransition] = useState("");
  const lock = useRef(false);
  const jira = provider === "Jira";
  const match = local && remote && compareTracker(local, remote, provider);
  const linked = remote?.issueId && issues().find(i => i.id === String(remote.issueId) && i.project === project);
  const previewVersion = useRef(0);
  const canOpen = !dirty;

  async function run(action: string) {
    if (lock.current || !reference.trim()) return;
    lock.current = true;
    setBusy(true);
    setMessage("");
    setProblem("");
    try {
      if (action !== "preview" && local && previewVersion.current !== local.revision) {
        throw new Error("Local issue changed. Preview again.");
      }
      if (action === "push" || action === "status" || action === "pull" || action === "reopen") {
        const change = action === "status" ? "Change the status of " + reference + " to " +
          (jira ? match.transitions.find(t => t.id === transition)?.target : match.target) :
          action === "push" ? "Replace the title and description on " + reference + " with the local text" :
          action === "reopen" ? "Move " + local.issueKey + " back to To Do" : "Replace the local title and description from " + reference;
        if (!await confirmAction(change + "?", "Apply")) return;
      }
      const value = await SyncIssue(work.SyncRequest.createFrom({
        action, projectId: Number(project), provider, reference: reference.trim(), issueId: Number(local?.id || 0),
        version: local?.revision ?? 0, revision: remote?.revision ?? "", transition, backlog: Boolean(backlog)
      }));
      if (action === "preview") {
        if (value.issueId) await loadBoard();
        previewVersion.current = local?.revision ?? 0;
        setRemote(value);
        setTransition("");
        return;
      }
      await loadBoard();
      if (!local) {
        setRemote(value);
        setMessage("Linked in this project. No execution started.");
      } else {
        setRemote(undefined);
        setMessage("Updated. Preview again to compare.");
      }
      onChanged?.();
    } catch (error) {
      setRemote(undefined);
      setProblem(String(error).replace(/^Error: /, ""));
      if (local) {
        try { await loadBoard(); onChanged?.(); } catch { /* retain the first operation error */ }
      }
    } finally {
      lock.current = false;
      setBusy(false);
    }
  }

  return <div className={"wk-sync" + (local ? " wk-sync-linked" : "")} aria-busy={busy}>
    {!local && <><h2>Import from {provider}</h2>
      <p>Preview the issue before adding it to this project. Review external instructions before assigning an agent.</p>
      <label>{jira ? "Jira Cloud issue key" : "GitHub issue reference"}
        <input value={reference} placeholder={jira ? "ENG-123" : "owner/repository#123"} disabled={busy}
          onKeyDown={e => {if (e.key === "Enter" && !e.nativeEvent.isComposing) void run("preview");}}
          onChange={e => {setReference(e.target.value); setRemote(undefined); setMessage(""); setProblem("");}}/>
      </label></>}
    <div className="wk-sync-actions">
      <button type="button" className={local ? "" : "wk-primary"} disabled={!reference.trim() || busy} onClick={() => void run("preview")}>
        <RefreshCw size={13}/>{busy ? "Working…" : local ? "Compare " + reference : "Preview issue"}
      </button>
      {onBack && <button type="button" onClick={onBack}>Create manually</button>}
    </div>
    {problem && <div role="alert">{problem}</div>}
    {message && <div role="status">{message}</div>}
    {remote && <div className="wk-sync-preview">
      <small>{remote.reference} · {remote.status} · {enumLabel(remote.priority)}</small>
      <strong>{remote.title}</strong>
      <pre>{remote.description || "No description"}</pre>
      {remote.richText && <p>Jira rich text is shown as plain text. Editing the formatted description is restricted to Jira.</p>}
      {!local && (remote.issueId ? <div>
        <p>Already linked to {linked?.issueKey ?? "a local issue"}.</p>
        {canOpen ? <button type="button" className="wk-primary" data-board-id={remote.issueId}>Open issue</button> :
          <p>Your manual draft is still here. Save or discard it before opening the linked issue.</p>}
      </div> : <div>
        <p>Import to {backlog || remote.category === "DONE" ? "Backlog" : "To Do"} · Unassigned · Isolated worktrees</p>
        <button type="button" className="wk-primary" disabled={busy} onClick={() => void run("import")}>Import issue</button>
      </div>)}
      {match && <>
        <p>Local · {enumLabel(local.status)}</p>
        {match.text && <><strong>{local.title}</strong><pre>{local.description || "No description"}</pre>
          <div className="wk-sync-actions">
            <button disabled={busy} onClick={() => void run("pull")}><ArrowDownToLine size={13}/>Pull text</button>
            <button disabled={busy || match.protectedBody} onClick={() => void run("push")}><ArrowUpFromLine size={13}/>Push text</button>
          </div></>}
        {!match.text && !match.status && <p>Text and status category match.</p>}
        {match.status && <div className="wk-sync-actions">
          {match.close && <button disabled={busy} onClick={onDone}>Review local completion</button>}
          {match.reopen && <button disabled={busy} onClick={() => void run("reopen")}>Reopen locally</button>}
          {jira && (match.transitions.length ? <select aria-label="Jira transition" value={transition} onChange={e => setTransition(e.target.value)}>
            <option value="">Choose transition</option>
            {match.transitions.map(t => <option key={t.id} value={t.id}>{t.name} → {t.target}</option>)}
          </select> : <p>No matching Jira transition is available.</p>)}
          <button disabled={busy || (jira && !transition)} onClick={() => void run("status")}>{jira ? "Apply transition" : "Set GitHub to " + match.target}</button>
        </div>}
      </>}
    </div>}
    {!local && <details><summary>Connection settings</summary>
      <p>Use <code>~/.config/antra/trackers.json</code> with file mode 600. {jira ? "Set jiraSite (team.atlassian.net), jiraEmail and jiraToken." : "Set githubToken for private repositories and updates. Public issues support anonymous preview."}</p>
    </details>}
  </div>;
}
