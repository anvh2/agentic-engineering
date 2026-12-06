import type { ViewContext } from "../view-context";
import { escapeHTML, action } from "./primitives";
import { agentStatus } from "../services/agent-connection";
import type { Agent } from "../types";
/** Prefix of the modal that asks consent before a managed adapter with an open licence review is downloaded. */
export const adapterConsentModal="adapter-consent:";
function renderAdapterConsent(ctx: ViewContext, name: string) {
  const adapter=agentStatus(name as Agent).runtime?.adapter;
  return `<div class="overlay"><div class="dialog" role="dialog" aria-modal="true" aria-labelledby="adapter-consent-title"><h2 id="adapter-consent-title">Install ${escapeHTML(name==="Claude"?"Claude Code":name)} ACP adapter?</h2><p>The adapter is a third-party binary downloaded from its upstream release into the application data directory. Nothing is installed globally. Its licence review is still open.</p><p class="note">${escapeHTML(adapter?.notice||"")}</p><p class="note">Confirming only lets this machine download it. It does not settle the licence.</p><div class="right space">${action("Cancel","data-cancel")}<button class="primary" data-adapter-confirm="${escapeHTML(name)}">Download and install</button></div></div></div>`;
}
export function renderDialog(ctx: ViewContext) {
  const {state,nav}=ctx;
  const {modal}=nav;
  if(modal.startsWith(adapterConsentModal))return renderAdapterConsent(ctx,modal.slice(adapterConsentModal.length));
    let body="";
    if(modal==="project")body='<label>Name</label><input id="new-name"><label>Description</label><textarea id="new-description"></textarea>';
    else if(modal==="repo")body=`<label>Existing repository</label><select id="new-repo"><option value="">Add local repository path</option>${state.repos.map((r)=>`<option value="${escapeHTML(r.id)}">${escapeHTML(r.name)}</option>`).join("")}</select><label>Local path</label><input id="new-name"><button data-project-browse-repo>Browse…</button>`;
    else body='<label>Name</label><input id="new-name">'+(modal==="role"?'<label>Base knowledge</label><textarea id="new-description"></textarea>':"");
    return `<div class="overlay"><div class="dialog"><h2>${escapeHTML("New "+modal)}</h2>${body}<div class="right space">${action("Cancel","data-cancel")}${action("Save","data-create",true)}</div></div></div>`;
  }
