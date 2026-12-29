// What Antra changes in a native Claude or Codex launch, shown to the Owner.
// Everything here is pure: the backend resolves the launch, this module only
// draws it and tracks the Owner's unsaved choice.

export interface LeverView {
 id:string;label:string;native:string;antra:string;mechanism:string;reason:string;impact:string;limitation:string;
 applied:boolean;
}
export interface FixedView {label:string;detail:string;reason:string;scope:string}
export interface HarnessView {
 kind:string;label:string;mode:string;selectable:boolean;levers:LeverView[];fixed:FixedView[];
 effective:Record<string,unknown>;fingerprint:string;note?:string;requireExclusions?:boolean;inlineChatKnowledge?:boolean;
}
export interface IsolationDraft {mode:string;levers:string[]}

export const isolationModes:{value:string;label:string;help:string}[]=[
 {value:"NATIVE_DEFAULTS",label:"Native defaults",help:"Antra narrows nothing. Claude loads memory, connectors, subagents and every tool as it does in your terminal."},
 {value:"OPTIMIZED",label:"Optimized (default)",help:"Every lever below is applied. This is the set Claude sessions have always run under in this build (STRICT/1)."},
 {value:"CUSTOM",label:"Custom",help:"Apply only the levers you tick."},
];

const esc=(value:unknown)=>String(value??"").replace(/[&<>"']/g,char=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[char] as string));

/** The draft a saved view starts from: Custom keeps its applied levers. */
export function draftFrom(view:HarnessView|undefined):IsolationDraft{
 if(!view)return {mode:"OPTIMIZED",levers:[]};
 return {mode:view.mode,levers:view.levers.filter(lever=>lever.applied).map(lever=>lever.id)};
}

/** Whether the draft differs from what is saved. */
export function draftChanged(view:HarnessView|undefined,draft:IsolationDraft):boolean{
 const saved=draftFrom(view);
 if(saved.mode!==draft.mode)return true;
 if(draft.mode!=="CUSTOM")return false;
 return [...saved.levers].sort().join()!==[...draft.levers].sort().join();
}

/** The levers a mode applies, so the table can show them before saving. */
export function leversFor(mode:string,all:LeverView[],chosen:string[]):string[]{
 if(mode==="OPTIMIZED")return all.map(lever=>lever.id);
 if(mode==="CUSTOM")return chosen;
 return [];
}

function fixedList(view:HarnessView):string{
 if(!view.fixed.length)return "";
 return `<details><summary>${esc(view.label)}: always applied (${view.fixed.length})</summary><p class="note">These are not options. They start the session in Antra's worktree and give the agent Antra's own tools; none of them relaxes your permissions, sandbox or sign-in.</p><div class="overflow"><table><thead><tr><th>Change</th><th>What Antra does</th><th>Why</th><th>Applies to</th></tr></thead><tbody>${view.fixed.map(item=>`<tr><td>${esc(item.label)}</td><td>${esc(item.detail)}</td><td>${esc(item.reason)}</td><td>${esc(item.scope)}</td></tr>`).join("")}</tbody></table></div></details>`;
}

function effective(view:HarnessView,draftMode:string):string{
 const text=JSON.stringify(view.effective,null,1);
 const note=view.kind==="CLAUDE"?`Session identity: <code>${esc(view.fingerprint)}</code>. A session started under another identity is never resumed. Role skill exclusions from Team are added to this for each role.`:`Session identity: <code>${esc(view.fingerprint)}</code>.`;
 const unsaved=draftMode!==view.mode&&view.kind==="CLAUDE"?'<p class="note" data-unsaved-effective>This is the saved configuration. Save to see the effective launch of your new choice.</p>':"";
 return `<details data-effective-launch><summary>Effective launch of the next ${esc(view.label)} session</summary>${unsaved}<p class="note">${note}</p><pre>${esc(text)}</pre></details>`;
}

function claudePanel(view:HarnessView,draft:IsolationDraft):string{
 const active=new Set(leversFor(draft.mode,view.levers,draft.levers));
 const custom=draft.mode==="CUSTOM";
 const modes=isolationModes.map(mode=>`<label class="inline-choice"><input type="radio" name="isolation-mode" data-isolation-mode value="${esc(mode.value)}"${draft.mode===mode.value?" checked":""}> <strong>${esc(mode.label)}</strong><br><small>${esc(mode.help)}</small></label>`).join("");
 const rows=view.levers.map(lever=>`<tr data-lever="${esc(lever.id)}"><td><label><input type="checkbox" data-isolation-lever value="${esc(lever.id)}"${active.has(lever.id)?" checked":""}${custom?"":" disabled"}> ${esc(lever.label)}</label></td><td>${esc(lever.native)}</td><td>${esc(lever.antra)}<br><small>${esc(lever.mechanism)}</small></td><td>${esc(lever.reason)}</td><td>${esc(lever.impact)}<br><small>${esc(lever.limitation)}</small></td><td>New session</td></tr>`).join("");
 return `<h3>Claude Code</h3><fieldset class="choices"><legend>How much of the native context Antra narrows</legend>${modes}</fieldset><div class="overflow"><table class="cap-table"><thead><tr><th>Lever</th><th>Native Claude Code</th><th>When applied</th><th>Why</th><th>Impact and limits</th><th>Takes effect</th></tr></thead><tbody>${rows}</tbody></table></div>`;
}

function launchPolicies(claude:HarnessView):string{
 const required=claude.requireExclusions===true,inline=claude.inlineChatKnowledge===true;
 return `<h3>Policies</h3>
<label class="inline-choice"><input type="checkbox" data-exclusion-policy${required?" checked":""}> <strong>Treat saved skill exclusions as required</strong></label><p class="note" data-exclusion-policy-note>${required
  ?"On: a turn on a harness that cannot enforce a role's saved skill exclusion is refused until you remove the exclusion or turn this off. Claude enforces exclusions, so it is not affected."
  :"Off (default): Claude applies a role's saved exclusions. A harness that cannot enforce them (Codex) runs the turn, and the issue's preflight notice, the chat and the launch preview say the exclusions were not applied."}</p>
<label class="inline-choice"><input type="checkbox" data-inline-knowledge${inline?" checked":""}> <strong>Put the mandatory knowledge in the first message of a Direct Chat session</strong></label><p class="note" data-inline-knowledge-note>${inline
  ?"On: Engineering DNA, the role and the approved standards Working injects are in the session's first message, so Direct Chat follows them whether or not the agent reads them. This costs input tokens in every new chat session (the security and autonomy standards alone were about 1,250 tokens)."
  :"Off (default): a chat session lists the knowledge and tells the agent to read the required documents with antra knowledge show --required. Working always injects them. Which documents the agent actually read is recorded in the chat trace as observed reads."} This never changes permissions, the sandbox or the mandatory knowledge rules themselves.</p>`;
}

/** Renders the whole Native harness panel body. */
export function renderNativeHarness(views:{CLAUDE?:HarnessView;CODEX?:HarnessView}|null,draft:IsolationDraft,status:string,error:string):string{
 const intro='<p class="note">Antra orchestrates your own Claude Code and Codex CLI; it does not replace them. This lists everything Antra changes in a session it starts. Permissions, the sandbox, sign-in and approvals are never options here, and your own Claude and Codex configuration files are not read or changed by these settings.</p>';
 if(!views)return intro+'<p class="note" data-native-harness-loading aria-live="polite">Reading the effective launch configuration…</p>';
 const claude=views.CLAUDE,codex=views.CODEX;
 const parts=[intro];
 if(claude){
  parts.push(claudePanel(claude,draft));
  parts.push(`<div class="cap-footer"><span data-isolation-status aria-live="polite">${esc(status)}</span>${error?`<p class="note" role="alert" data-isolation-error>${esc(error)}</p>`:""}<button type="button" data-reset-isolation${draftChanged(claude,draft)?"":" disabled"}>Reset</button><button type="button" class="primary" data-save-isolation${draftChanged(claude,draft)?"":" disabled"}>Save native harness settings</button></div>`);
  parts.push(`<p class="note" data-isolation-timing>Applies to sessions started after you save. A running session keeps the settings it started under, and nothing is stopped. A chat conversation starts a new native session on its next message, with its earlier messages restored as a short recap; an issue's native session is not resumed under a different configuration.</p>`);
  parts.push(effective(claude,draft.mode));
  parts.push(fixedList(claude));
  parts.push(launchPolicies(claude));
 }
 if(codex){
  parts.push(`<h3>Codex CLI</h3><p class="note" data-codex-note>${esc(codex.note??"")}</p>`);
  parts.push(effective(codex,codex.mode));
  parts.push(fixedList(codex));
 }
 return parts.join("");
}

/**
 * Whether a discovered MCP server is part of the sessions Antra starts. A
 * server is "discovered" and "enabled" by the native CLI; whether it is
 * effective in an Antra session depends on the launch Antra resolves. Only
 * the claude.ai account connectors are narrowed, by one lever; everything else
 * loads as the native harness loads it.
 */
export function antraSessionState(server:{source:string},harness:string,views:{CLAUDE?:HarnessView}|null):string{
 if(harness!=="CLAUDE"||server.source!=="Account connector")return "Inherited from the native harness";
 const lever=views?.CLAUDE?.levers.find(item=>item.id==="claude-ai-connectors");
 if(!lever)return "Not checked";
 return lever.applied?"Excluded in Antra sessions (Account connectors lever)":"Available in Antra sessions";
}
