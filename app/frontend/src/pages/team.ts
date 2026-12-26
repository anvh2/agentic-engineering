import { renderChatAvatar } from "../components/chat-view";
import { agentChatAvatar, harnessAvatar, roleAvatar } from "../services/chat-conversation";
import { releaseScope, comingSoon } from "../release-scope";
import { profiles } from "../services/agent-chat";
import type { ViewContext } from "../view-context";
import { escapeHTML, action, panel, line, emptyState } from "../components/primitives";
import { agentNames, agentProduct, stateLabel, agentStatus, configuredPath, harnessLabel, harnessReady, installErrors } from "../services/agent-connection";
import { modelCatalog } from "../services/agent-models";
import { mcpStateLabel, pluginStateLabel, inventoryNote } from "../services/capability-state";
import { antraSessionState } from "../services/native-harness";
import { nativeHarness, loadNativeHarness } from "../services/native-harness-bridge";
import { agentActivity, inactiveAgents } from "../services/team-registry";
import type { Agent } from "../types";
import { knowledgeForAgent, knowledgeDisplayName, knowledgeRoleName, knowledgeApplicable } from "../services/knowledge-source";
import { PreviewExecutionContext } from "../wailsjs/go/cmd/IssueRuntime";
import type { models } from "../wailsjs/go/models";
import { dbId } from "../services/views";
import { nativeRuntime } from "../services/issue-runtime";
import { roleReadOnly } from "../services/roles";
import { newAgentRoles } from "../services/first-run";
function runtimeLines(name:Agent):string {
 const rt=agentStatus(name).runtime;
 if(!rt)return "";
 const a=rt.adapter,label=`${a.state}${a.version?" · "+a.version:""}`;
 const pct=a.state==="Installing"&&a.total>0?` <progress max="${a.total}" value="${a.done}"></progress>`:"";
 const action=a.action==="install"?"Install adapter":a.action==="retry"?"Retry install":a.action==="confirm"?"Review and install":"";
 const notice=a.notice?`<p class="note">${escapeHTML(a.notice)}</p>`:"";
 const refused=installErrors[name]?`<p class="note" role="alert">${escapeHTML("Installation did not start: "+installErrors[name])}</p>`:"";
 const button=action?`<div class="right"><button data-install-adapter="${name}" ${a.action==="confirm"?'data-consent="1"':""}>${action}</button></div>`:"";
 return line("Adapter",escapeHTML(label)+pct)+`<p class="note">${escapeHTML(a.diagnostic)}</p>`+notice+refused+button+line("Protocol",escapeHTML(rt.protocol.state))+(rt.protocol.state==="Failed"||rt.protocol.state==="Incompatible"?`<p class="note">${escapeHTML(rt.protocol.diagnostic)}</p>`:"")+line("Execution",escapeHTML(rt.execution.state));
}
function harnessStatus(name:Agent):string {
 const label=harnessLabel(name);
 return '<span class="team-connection-status '+(harnessReady(name)?"connected":label==="Checking"?"checking":"unavailable")+'"><i aria-hidden="true"></i>'+escapeHTML(label)+'</span>';
}
type SkillCandidate = {name:string;source:string;scope:string;path:string};
type SkillInventory = {skills:SkillCandidate[];warnings:string[]};
type DoctorBridge = {go?:{cmd?:{AgentConnection?:{DiscoverUserSkills(name:Agent):Promise<SkillInventory>}}}};
type LaunchPreview={profile:string;fingerprint?:string;native:{skillOverrides?:Record<string,string>;alwaysLoadCollaborationTools?:boolean;codexConfig?:string[];isolation?:string;context?:Record<string,boolean|number>;disallowedTools?:string[]};unenforced?:string[]};
type StoredRole={id:number;name:string;metadata?:{skill_exclusions?:Record<string,string[]>}};
type PreferenceBridge={PreviewRoleLaunch(harness:string,names:string[]):Promise<LaunchPreview>;ListRoles():Promise<StoredRole[]>;SaveRoleSkillExclusions(roleID:number,harness:string,names:string[]):Promise<void>};
function preferenceBridge():PreferenceBridge|undefined{return (window as unknown as {go?:{cmd?:{IssueRuntime?:PreferenceBridge}}}).go?.cmd?.IssueRuntime;}
async function storedRole(api:PreferenceBridge,name:string):Promise<StoredRole>{
 const role=((await api.ListRoles())??[]).find(r=>r.name.toLowerCase()===name.toLowerCase());
 if(!role)throw new Error("Role not saved");
 return role;
}
async function storedExclusions(api:PreferenceBridge,name:string,harness:string):Promise<string[]>{
 return (await storedRole(api,name)).metadata?.skill_exclusions?.[harness]??[];
}
const previewRequests=new WeakMap<HTMLElement,object>();
const drafts=new WeakMap<HTMLElement,{role:string;harness:string;names:Set<string>;saved:Set<string>;busy:boolean}>();
document.addEventListener("click",event=>{
 if(!(event.target instanceof Element))return;
 const button=event.target.closest<HTMLButtonElement>("[data-exclusion-clear]");
 const root=button?.closest<HTMLElement>("[data-role-native-capabilities]");
 const draft=root&&drafts.get(root);
 if(!root||!draft||draft.busy||draft.harness!=="CODEX")return;
 event.preventDefault();
 draft.names.clear();
 syncSkillDraft(root);
});
function updatePreferencePreview(root:HTMLElement):void{
 const draft=drafts.get(root);
 const preview=root.querySelector<HTMLElement>("[data-preference-preview]");
 if(!draft||!preview)return;
 const names=[...draft.names].sort();
 const rows=Array.from(root.querySelectorAll<HTMLSelectElement>("[data-skill-preference]"));
 const discovered=rows.filter(row=>row.closest("tr")?.getAttribute("data-skill-discovered")==="true");
 const inherited=discovered.filter(row=>!draft.names.has(row.dataset.skillPreference||"")).length;
 for(const [key,value] of [["total",discovered.length],["inherited",inherited],["excluded",draft.names.size]] as const){
  const metric=root.querySelector<HTMLElement>('[data-cap-metric="'+key+'"]');if(metric)metric.textContent=String(value);
 }
 const warning=root.querySelector<HTMLElement>("[data-codex-exclusion-warning]");
 if(warning)warning.hidden=draft.harness!=="CODEX"||draft.saved.size===0;
 const clear=root.querySelector<HTMLButtonElement>("[data-exclusion-clear]");if(clear)clear.disabled=draft.busy||draft.names.size===0;
 const dirty=names.length!==draft.saved.size||names.some(name=>!draft.saved.has(name));
 const save=root.querySelector<HTMLButtonElement>("[data-preference-save]");if(save)save.disabled=!dirty||draft.busy;
 const status=root.querySelector<HTMLElement>("[data-preference-status]");if(status)status.textContent=dirty?"Unsaved changes":"No unsaved changes";
 for(const row of rows){row.dataset.preferenceState=row.value;}
 filterSkillRows(root);
 preview.textContent=JSON.stringify({role:draft.role,harness:draft.harness,excludedSkills:names},null,2);
 const native=root.querySelector<HTMLElement>("[data-native-settings-preview]");
 if(!native)return;
 const request={};
 previewRequests.set(root,request);
 const api=preferenceBridge();
 if(!api?.PreviewRoleLaunch){native.textContent="Launch preview unavailable in this desktop build.";return;}
 native.textContent="Resolving the effective launch…";
 void api.PreviewRoleLaunch(draft.harness,names).then(launch=>{
  if(previewRequests.get(root)===request&&drafts.get(root)===draft&&native.isConnected)native.textContent=(launch.unenforced?.length?"Not applied (this harness cannot enforce them): "+launch.unenforced.join(", ")+"\n\n":"")+JSON.stringify(launch,null,2);
 }).catch(()=>{
  if(previewRequests.get(root)===request&&native.isConnected)native.textContent="Native preview failed.";
 });
}
const skillRequests = new WeakMap<HTMLElement, object>();
async function refreshRoleSkills(root:HTMLElement,_force=false):Promise<void>{
 const request={};
 skillRequests.set(root,request);
 const harness=root.querySelector<HTMLSelectElement>("[data-skill-harness]")?.value;
 const output=root.querySelector<HTMLElement>("[data-skill-results]");
 if(!output||(harness!=="CLAUDE"&&harness!=="CODEX"))return;
 drafts.delete(root);
 output.textContent="Discovering global and workspace skills…";
 const native=(window as unknown as {go?:{cmd?:{IssueRuntime?:{DiscoverSelectedWorkspaceSkills(name:string):Promise<SkillInventory>}}}}).go?.cmd?.IssueRuntime;
 
 try{
  const api=preferenceBridge();
  const role=root.dataset.roleName||"";
  const [discovered,stored]=await Promise.all([Promise.resolve().then(()=>native?.DiscoverSelectedWorkspaceSkills(harness)??null).catch(()=>null),api?storedExclusions(api,role,harness.toUpperCase()):Promise.reject(new Error("Preferences unavailable"))]);
  const result:SkillInventory=discovered??{skills:[],warnings:["Skill discovery failed. Saved exclusions can still be removed; use Refresh to browse skills again."]};
  if(skillRequests.get(root)!==request||!root.isConnected)return;
  const esc=escapeHTML;
  const draft={role,harness:harness.toUpperCase(),names:new Set(stored??[]),saved:new Set(stored??[]),busy:false};
  drafts.set(root,draft);
  const enforceable=draft.harness==="CLAUDE";
  result.skills=result.skills??[];
  result.warnings=result.warnings??[];
  const discoveredNames=new Set(result.skills.map(skill=>skill.name));
  const skills=[...result.skills,...[...draft.saved].filter(name=>!discoveredNames.has(name)).map(name=>({name,source:"Unavailable",scope:"Unavailable",path:"Saved preference; not discovered"}))];
  output.innerHTML=`<div class="cap-metrics"><div>Discovered<strong data-cap-metric="total"></strong></div><div>Inherited<strong data-cap-metric="inherited"></strong></div><div>Requested exclusions<strong data-cap-metric="excluded"></strong></div></div>${enforceable?"":`<div class="cap-search" data-codex-exclusion-warning><p class="team-note cap-warning">Codex execution is blocked by saved unsupported exclusions until removals are saved.</p><button type="button" data-exclusion-clear>Clear all</button></div>`}<div class="cap-search"><input type="search" data-skill-search placeholder="Search skills" aria-label="Search skills"><select data-skill-scope aria-label="Skill scope"><option value="">All scopes</option><option>Global</option><option>Local</option></select>${enforceable?(releaseScope.skillSuggestions?'<button type="button" data-cap-review>Review suggestions</button>':comingSoon("Review suggestions")):""}</div><div class="cap-filters" role="group" aria-label="Configuration filter">${["All","Inherited","Excluded","Unused"].map(f=>`<button data-cap-filter="${f}" aria-pressed="${f==="All"}">${f}</button>`).join("")}<span class="cap-bulk" hidden><span data-cap-count></span><button data-cap-bulk="inherit">Inherit</button>${enforceable?'<button type="button" data-cap-bulk="exclude">Exclude</button>':""}<button data-cap-bulk="clear" aria-label="Clear selection">Clear</button></span></div><div class="cap-suggestions" hidden><div class="cap-search"><strong>Review suggestions</strong><button data-cap-review>Close</button></div><p class="team-note">Role relevance only. Historical usage and token overhead have not been measured.</p><div data-cap-recommendations></div><button data-cap-apply>Apply to draft</button></div>
   <div class="overflow cap-table"><table><thead><tr><th><label class="cap-skill-label"><input type="checkbox" data-cap-select-all aria-label="Select visible skills">Skill</label></th><th>Source / Scope</th><th>Usage</th><th>Configuration</th></tr></thead><tbody>${skills.map(skill=>`<tr data-skill-discovered="${discoveredNames.has(skill.name)}" data-skill-name="${esc(skill.name.toLowerCase())}" data-skill-scope-value="${esc(skill.scope)}"><td title="${esc(skill.path)}"><label class="cap-skill-label"><input type="checkbox" data-cap-selected aria-label="Select ${esc(skill.name)}">${esc(skill.name)}</label></td><td>${esc(skill.source)} / ${esc(skill.scope)}</td><td>Not measured</td><td><select data-skill-preference="${esc(skill.name)}" aria-label="Configuration for ${esc(skill.name)}"><option value="INHERIT" ${draft.names.has(skill.name)?"":"selected"}>Inherit</option>${enforceable||draft.saved.has(skill.name)?`<option value="EXCLUDE" ${draft.names.has(skill.name)?"selected":""}>${enforceable?"Exclude":"Legacy exclusion"}</option>`:""}</select></td></tr>`).join("")}</tbody></table><p data-cap-empty class="team-note" hidden>No matching skills.</p></div>
   ${result.skills.length?"":'<p class="team-note">No global or workspace skill files found.</p>'}
   <p class="team-note cap-warning">Filesystem inventory only; usage is not measured. ${enforceable?"Saved exclusions apply to this role's Working and Chat turns on Claude through skillOverrides. Every Claude session also runs under Antra's strict isolation (no auto-memory, claude.ai connectors or native subagents; short skill listing), shown in the preview; everything else inherits native defaults.":"Codex cannot enforce skill exclusions: this role\'s Codex turns still run and report any saved exclusion as not applied."}</p>${result.warnings.length?`<details class="cap-warnings"><summary>Discovery details</summary>${result.warnings.map(w=>`<p class="team-note">${esc(w)}</p>`).join("")}</details>`:""}<details><summary>Preview desired configuration</summary><pre data-preference-preview></pre><p class="team-note">Effective launch of this role's next Working turn under the current runtime profile, from the same resolver execution uses. Chat applies the same skill overrides.</p><pre data-native-settings-preview></pre></details><div class="cap-footer"><span data-preference-status aria-live="polite"></span><button type="button" data-preference-reset>Reset</button><button type="button" class="primary" data-preference-save>Save preferences</button></div>`;
  renderRoleSuggestions(root,result.skills);
  syncSkillDraft(root);
 }catch{
  if(skillRequests.get(root)===request&&root.isConnected)output.textContent="Skill discovery failed. Retry the scan.";
 }
}
document.addEventListener("click",event=>{
 if(!(event.target instanceof Element))return;
 const button=event.target.closest("[data-skill-rescan]");
 const root=button?.closest<HTMLElement>("[data-role-native-capabilities]");
 if(root)void refreshRoleSkills(root,true);
});
document.addEventListener("change",event=>{
 if(!(event.target instanceof HTMLSelectElement)||!event.target.matches("[data-skill-harness]"))return;
 const root=event.target.closest<HTMLElement>("[data-role-native-capabilities]");
 if(root)void refreshRoleSkills(root);
});

document.addEventListener("change",event=>{
 if(!(event.target instanceof HTMLSelectElement)||!event.target.matches("[data-skill-preference]"))return;
 const root=event.target.closest<HTMLElement>("[data-role-native-capabilities]");
 if(!root)return;
 const draft=drafts.get(root),name=event.target.dataset.skillPreference;
 if(!draft||!name||draft.busy)return;
 if(event.target.value==="EXCLUDE"){
  if(draft.harness==="CLAUDE"||draft.saved.has(name))draft.names.add(name);
 }else draft.names.delete(name);
 syncSkillDraft(root);
});
document.addEventListener("click",async event=>{
 if(!(event.target instanceof Element))return;
 const button=event.target.closest<HTMLButtonElement>("[data-preference-save],[data-preference-reset]");
 const root=button?.closest<HTMLElement>("[data-role-native-capabilities]");
 if(!root||!button)return;
 const draft=drafts.get(root);
 if(!draft||draft.busy)return;
 if(button.hasAttribute("data-preference-reset")){
  draft.names=new Set(draft.saved);
  syncSkillDraft(root);return;
 }
 const status=root.querySelector<HTMLElement>("[data-preference-status]");
 const api=preferenceBridge();
 if(!status)return;
 if(!api?.SaveRoleSkillExclusions){status.textContent="Save unavailable. Restart the updated desktop build.";return;}
 event.preventDefault();
 draft.busy=true;
 const controls=Array.from(root.querySelectorAll<HTMLButtonElement|HTMLSelectElement>("[data-preference-save],[data-preference-reset],[data-skill-preference],[data-skill-harness],[data-skill-rescan],[data-cap-bulk],[data-exclusion-remove],[data-exclusion-clear]"));
 for(const control of controls)control.disabled=true;
 const submitted=[...draft.names].sort();
 status.textContent="Saving preferences…";
 try{await api.SaveRoleSkillExclusions((await storedRole(api,draft.role)).id,draft.harness,submitted);const persisted=await storedExclusions(api,draft.role,draft.harness);draft.saved=new Set(persisted??[]);if(submitted.length!==draft.saved.size||submitted.some(name=>!draft.saved.has(name)))throw new Error("Persistence mismatch");status.textContent="Preferences saved. They apply from the role's next turn, which starts a new native session.";}
 catch{status.textContent="Save failed. Retry without leaving this role.";}
 finally{draft.busy=false;for(const control of controls)if(control.isConnected)control.disabled=false;const message=status.textContent;syncSkillDraft(root);status.textContent=message;}
});
document.addEventListener("click",event=>{
 if(!(event.target instanceof Element))return;
 const button=event.target.closest<HTMLElement>("[data-cap-filter],[data-cap-review]");
 const root=button?.closest<HTMLElement>("[data-role-native-capabilities]");
 if(!button||!root)return;
 if(button.hasAttribute("data-cap-review")){const panel=root.querySelector<HTMLElement>(".cap-suggestions");if(panel)panel.hidden=!panel.hidden;return;}
 for(const filter of Array.from(root.querySelectorAll("[data-cap-filter]")))filter.setAttribute("aria-pressed",String(filter===button));
 filterSkillRows(root);
});
document.addEventListener("click",event=>{
 if(!(event.target instanceof Element))return;
 const button=event.target.closest<HTMLButtonElement>("[data-cap-bulk]");
 const root=button?.closest<HTMLElement>("[data-role-native-capabilities]");
 if(!button||!root)return;
 const draft=drafts.get(root);
 if(!draft||draft.busy)return;
 const mode=button.dataset.capBulk;
 for(const row of Array.from(root.querySelectorAll<HTMLElement>("[data-skill-name]"))){
  const select=row.querySelector<HTMLSelectElement>("[data-skill-preference]");
  const checked=row.querySelector<HTMLInputElement>("[data-cap-selected]");
  if(!select||!checked?.checked)continue;
  const name=select.dataset.skillPreference;
  if(name&&mode==="exclude"&&draft.harness==="CLAUDE")draft.names.add(name);
  if(name&&mode==="inherit")draft.names.delete(name);
  checked.checked=false;
 }
 syncSkillDraft(root);

});
function syncSkillDraft(root:HTMLElement):void{
 const draft=drafts.get(root);
 if(!draft)return;
 for(const select of Array.from(root.querySelectorAll<HTMLSelectElement>("[data-skill-preference]"))){
  const name=select.dataset.skillPreference||"";
  select.value=draft.names.has(name)?"EXCLUDE":"INHERIT";
  const exclude=select.querySelector<HTMLOptionElement>('option[value="EXCLUDE"]');
  if(exclude){if(draft.harness==="CODEX"&&!draft.saved.has(name))exclude.remove();else exclude.disabled=false;}
  select.disabled=draft.busy||(draft.harness==="CODEX"&&!draft.saved.has(name));
  if(draft.harness==="CODEX")select.title=draft.saved.has(name)?"Remove the legacy exclusion by selecting Inherit.":"Codex skill exclusions are not supported by this integration.";
 }
 updatePreferencePreview(root);
}
function updateBulkSelection(root:HTMLElement):void{
 const rows=Array.from(root.querySelectorAll<HTMLElement>("[data-skill-name]")).filter(row=>!row.hidden);
 const checked=rows.filter(row=>row.querySelector<HTMLInputElement>("[data-cap-selected]")?.checked).length;
 const bulk=root.querySelector<HTMLElement>(".cap-bulk");
 const count=root.querySelector<HTMLElement>("[data-cap-count]");
 const all=root.querySelector<HTMLInputElement>("[data-cap-select-all]");
 if(bulk)bulk.hidden=checked===0;
 if(count)count.textContent=checked+" selected";
 if(all){all.checked=rows.length>0&&checked===rows.length;all.indeterminate=checked>0&&checked<rows.length;all.disabled=rows.length===0;}
}
document.addEventListener("change",event=>{
 if(!(event.target instanceof HTMLInputElement)||!event.target.matches("[data-cap-selected],[data-cap-select-all]"))return;
 const root=event.target.closest<HTMLElement>("[data-role-native-capabilities]");
 if(!root)return;
 if(event.target.hasAttribute("data-cap-select-all")){
  for(const row of Array.from(root.querySelectorAll<HTMLElement>("[data-skill-name]"))){
   const checkbox=row.querySelector<HTMLInputElement>("[data-cap-selected]");
   if(checkbox&&!row.hidden)checkbox.checked=event.target.checked;
  }
 }
 updateBulkSelection(root);
});
function renderRoleSuggestions(root:HTMLElement,skills:SkillCandidate[]):void{
 const output=root.querySelector<HTMLElement>("[data-cap-recommendations]");
 const apply=root.querySelector<HTMLButtonElement>("[data-cap-apply]");
 const draft=drafts.get(root);
 if(!output||!apply||!draft)return;
 const backend=/backend/i.test(draft.role);
 const candidates=backend?skills.filter(skill=>/^comfy(?:-|$)/i.test(skill.name)||skill.name==="ui-ux-pro-max"): [];
 const unique=Array.from(new Set(candidates.map(skill=>skill.name)));
 output.innerHTML=unique.length?unique.map(name=>`<label class="cap-suggestion-row"><input type="checkbox" data-cap-suggestion="${escapeHTML(name)}"><span><strong>${escapeHTML(name)}</strong><small>Potentially unrelated to backend work; inferred from skill name. Review before excluding.</small></span><span>Exclude</span></label>`).join(""):'<p class="team-note">No reliable role-specific suggestions. A generic role name does not establish its responsibilities.</p>';
 apply.disabled=true;
}
document.addEventListener("change",event=>{
 if(!(event.target instanceof HTMLInputElement)||!event.target.matches("[data-cap-suggestion]"))return;
 const root=event.target.closest<HTMLElement>("[data-role-native-capabilities]");
 const apply=root?.querySelector<HTMLButtonElement>("[data-cap-apply]");
 if(apply)apply.disabled=!root?.querySelector("[data-cap-suggestion]:checked");
});
document.addEventListener("click",event=>{
 if(!(event.target instanceof Element))return;
 const button=event.target.closest<HTMLButtonElement>("[data-cap-apply]");
 const root=button?.closest<HTMLElement>("[data-role-native-capabilities]");
 if(!button||!root)return;
 const draft=drafts.get(root);
 if(!draft||draft.busy)return;
 for(const input of Array.from(root.querySelectorAll<HTMLInputElement>("[data-cap-suggestion]:checked"))){
  if(input.dataset.capSuggestion&&draft.harness==="CLAUDE")draft.names.add(input.dataset.capSuggestion);
  input.checked=false;
 }
 button.disabled=true;
 syncSkillDraft(root);
});
function filterSkillRows(root:HTMLElement):void{
 const query=root.querySelector<HTMLInputElement>("[data-skill-search]")?.value.trim().toLowerCase()||"";
 const scope=root.querySelector<HTMLSelectElement>("[data-skill-scope]")?.value||"";
 const filter=root.querySelector<HTMLElement>('[data-cap-filter][aria-pressed="true"]')?.dataset.capFilter||"All";
 let visible=0;
 for(const row of Array.from(root.querySelectorAll<HTMLElement>("[data-skill-name]"))){
  const excluded=row.querySelector<HTMLSelectElement>("[data-skill-preference]")?.value==="EXCLUDE";
  row.hidden=!(row.dataset.skillName||"").includes(query)||!!scope&&row.dataset.skillScopeValue!==scope||filter==="Unused"||filter==="Inherited"&&excluded||filter==="Excluded"&&!excluded;
  if(!row.hidden)visible++;else {const checkbox=row.querySelector<HTMLInputElement>("[data-cap-selected]");if(checkbox)checkbox.checked=false;}
 }
 const empty=root.querySelector<HTMLElement>("[data-cap-empty]");if(empty){empty.hidden=visible!==0;empty.textContent=filter==="Unused"?"Usage has not been measured.":"No matching skills.";}
 updateBulkSelection(root);
}
document.addEventListener("input",event=>{
 if(!(event.target instanceof HTMLInputElement)||!event.target.matches("[data-skill-search]"))return;
 const root=event.target.closest<HTMLElement>("[data-role-native-capabilities]");
 if(root)filterSkillRows(root);
});
document.addEventListener("change",event=>{
 if(!(event.target instanceof HTMLSelectElement)||!event.target.matches("[data-skill-scope]"))return;
 const root=event.target.closest<HTMLElement>("[data-role-native-capabilities]");
 if(root)filterSkillRows(root);
});
document.addEventListener("click",event=>{
 if(!(event.target instanceof Element))return;
 const tab=event.target.closest<HTMLElement>("[data-capability-tab]");
 const root=tab?.closest<HTMLElement>("[data-role-native-capabilities]");
 if(!root||!tab)return;
 for(const panel of Array.from(root.querySelectorAll<HTMLElement>("[data-capability-panel]")))panel.hidden=panel.dataset.capabilityPanel!==tab.dataset.capabilityTab;
 for(const button of Array.from(root.querySelectorAll<HTMLElement>("[data-capability-tab]")))button.setAttribute("aria-pressed",String(button===tab));
});

type MCPInventory={servers:{name:string;source:string;scope:string;enabled:string;connection:string;origin:string}[];warnings:string[]};
const mcpRequests=new WeakMap<HTMLElement,object>();

async function refreshRoleMCP(root:HTMLElement,_force=false):Promise<void>{
 const output=root.querySelector<HTMLElement>("[data-mcp-results]");
 const harness=root.querySelector<HTMLSelectElement>("[data-skill-harness]")?.value;
 if(!output||!harness)return;
 const request={};
 mcpRequests.set(root,request);
 const api=(window as unknown as {go?:{cmd?:{IssueRuntime?:{DiscoverSelectedWorkspaceMCP(name:string):Promise<MCPInventory>}}}}).go?.cmd?.IssueRuntime;
 if(!api?.DiscoverSelectedWorkspaceMCP){output.textContent="MCP discovery requires an updated desktop build.";return;}
 output.textContent="Discovering MCP declarations…";
 try{
  const [result]=await Promise.all([api.DiscoverSelectedWorkspaceMCP(harness),loadNativeHarness()]);
  if(mcpRequests.get(root)!==request||!root.isConnected)return;
  const esc=escapeHTML;
  output.innerHTML=`<p class="team-note">${inventoryNote(result.servers.length,"servers",result.servers)}</p><div class="overflow cap-table"><table><thead><tr><th>Server</th><th>Source / Scope</th><th>Connection (native)</th><th>In Antra sessions</th><th>Configuration</th></tr></thead><tbody>${result.servers.map(server=>`<tr><td>${esc(server.name)}</td><td>${esc(server.source)} / ${esc(server.scope)}</td><td>${esc(mcpStateLabel(server))}</td><td data-antra-session>${esc(antraSessionState(server,harness,nativeHarness.views))}</td><td>Native managed</td></tr>`).join("")}</tbody></table></div><p class="team-note">Connection is what the native CLI reported. Usage is not measured here; the Tracer shows tools a session actually called.</p>${result.servers.length?"":'<p class="team-note">No server declarations discovered.</p>'}${result.warnings.map(w=>`<p class="team-note">${esc(w)}</p>`).join("")}`;
 }catch{
  if(mcpRequests.get(root)===request&&root.isConnected)output.textContent="MCP discovery failed. Retry Refresh.";
 }
}
document.addEventListener("click",event=>{
 if(!(event.target instanceof Element))return;
 const button=event.target.closest<HTMLElement>('[data-capability-tab="mcp"],[data-skill-rescan]');
 const root=button?.closest<HTMLElement>("[data-role-native-capabilities]");
 if(!root||!button)return;
 if(button.dataset.capabilityTab==="mcp"||root.querySelector('[data-capability-tab="mcp"][aria-pressed="true"]'))void refreshRoleMCP(root,button.hasAttribute("data-skill-rescan"));
});
document.addEventListener("change",event=>{
 if(!(event.target instanceof HTMLSelectElement)||!event.target.matches("[data-skill-harness]"))return;
 const root=event.target.closest<HTMLElement>("[data-role-native-capabilities]");
 if(root&&root.querySelector('[data-capability-tab="mcp"][aria-pressed="true"]'))void refreshRoleMCP(root);
});

type PluginInventory={plugins:{name:string;scope:string;version?:string;enabled:string;origin:string}[];warnings:string[]};
const pluginRequests=new WeakMap<HTMLElement,object>();
// A tab revisit within this window reuses the last listing; Refresh always asks again.
const pluginCacheMs=30_000;
const pluginCache=new Map<string,{at:number;pending:Promise<PluginInventory>}>();
async function refreshRolePlugins(root:HTMLElement,force=false):Promise<void>{
 const output=root.querySelector<HTMLElement>("[data-plugin-results]");
 const harness=root.querySelector<HTMLSelectElement>("[data-skill-harness]")?.value;
 if(!output||!harness)return;
 const request={};
 pluginRequests.set(root,request);
 const api=(window as unknown as {go?:{cmd?:{AgentConnection?:{DiscoverUserPlugins(name:string):Promise<PluginInventory>}}}}).go?.cmd?.AgentConnection;
 if(!api?.DiscoverUserPlugins){output.textContent="Plugin discovery requires an updated desktop build.";return;}
 output.textContent="Discovering installed plugins…";
 try{
  let cached=force?undefined:pluginCache.get(harness);
  if(cached&&Date.now()-cached.at>pluginCacheMs)cached=undefined;
  if(!cached){cached={at:Date.now(),pending:Promise.resolve().then(()=>api.DiscoverUserPlugins(harness))};pluginCache.set(harness,cached);}
  const result=await cached.pending;
  if(pluginRequests.get(root)!==request||!root.isConnected)return;
  const esc=escapeHTML;
  output.innerHTML=`<p class="team-note">${inventoryNote(result.plugins.length,"plugins",result.plugins)}</p><div class="overflow cap-table"><table><thead><tr><th>Plugin</th><th>Scope</th><th>Enabled state</th><th>Configuration</th></tr></thead><tbody>${result.plugins.map(plugin=>`<tr><td>${esc(plugin.name)}${plugin.version&&plugin.version!=="unknown"?" <small>"+esc(plugin.version)+"</small>":""}</td><td>${esc(plugin.scope)}</td><td>${esc(pluginStateLabel(plugin))}</td><td>Native managed</td></tr>`).join("")}</tbody></table></div>${result.plugins.length?"":'<p class="team-note">No installed plugin declarations discovered.</p>'}${result.warnings.map(w=>`<p class="team-note">${esc(w)}</p>`).join("")}`;
 }catch{
  pluginCache.delete(harness);
  if(pluginRequests.get(root)===request&&root.isConnected)output.textContent="Plugin discovery failed. Retry Refresh.";
 }
}
document.addEventListener("click",event=>{
 if(!(event.target instanceof Element))return;
 const button=event.target.closest<HTMLElement>('[data-capability-tab="plugins"],[data-skill-rescan]');
 const root=button?.closest<HTMLElement>("[data-role-native-capabilities]");
 if(!root||!button)return;
 if(button.dataset.capabilityTab==="plugins"||root.querySelector('[data-capability-tab="plugins"][aria-pressed="true"]'))void refreshRolePlugins(root,button.hasAttribute("data-skill-rescan"));
});
document.addEventListener("change",event=>{
 if(!(event.target instanceof HTMLSelectElement)||!event.target.matches("[data-skill-harness]"))return;
 const root=event.target.closest<HTMLElement>("[data-role-native-capabilities]");
 if(root&&root.querySelector('[data-capability-tab="plugins"][aria-pressed="true"]'))void refreshRolePlugins(root);
});

const scannedRoleSections=new WeakSet<HTMLElement>();
const roleDiscoveryObserver=new MutationObserver(()=>{
 for(const root of Array.from(document.querySelectorAll<HTMLElement>("[data-role-native-capabilities]"))){
  if(scannedRoleSections.has(root))continue;
  scannedRoleSections.add(root);
  void refreshRoleSkills(root);
 }
});
roleDiscoveryObserver.observe(document.documentElement,{childList:true,subtree:true});

function nativeCapabilitiesSection(name:string):string {
 return `<style>
[data-role-native-capabilities] .cap-heading,[data-role-native-capabilities] .cap-search,[data-role-native-capabilities] .cap-footer{display:flex;align-items:center;gap:8px;flex-wrap:wrap}
[data-role-native-capabilities] .cap-heading>div:first-child,[data-role-native-capabilities] .cap-search input,[data-role-native-capabilities] .cap-footer span{flex:1;min-width:160px;white-space:normal;overflow-wrap:anywhere}
[data-role-native-capabilities] .cap-heading h3{margin:0}
[data-role-native-capabilities] .cap-heading p{margin:5px 0}
[data-role-native-capabilities] .cap-tabs,[data-role-native-capabilities] .cap-filters{display:flex;gap:4px;flex-wrap:wrap;margin:12px 0}
[data-role-native-capabilities] .cap-tabs{border-bottom:1px solid var(--border,#303036)}
[data-role-native-capabilities] .cap-tabs button{border:0;border-radius:0;background:transparent;padding:9px 12px}
[data-role-native-capabilities] .cap-tabs button[aria-pressed=true]{border-bottom:2px solid currentColor}
[data-role-native-capabilities] .cap-filters button[aria-pressed=true]{background:var(--surface-hover,#303036)}
[data-role-native-capabilities] .cap-metrics{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px;margin:12px 0}
[data-role-native-capabilities] .cap-metrics>div,[data-role-native-capabilities] .cap-suggestions,[data-role-native-capabilities] details{border:1px solid var(--border,#303036);border-radius:6px;padding:8px 10px;margin-bottom:6px}
[data-role-native-capabilities] .cap-metrics strong{display:block;font-size:18px;font-weight:500;margin-top:3px}
[data-role-native-capabilities] .cap-table td,[data-role-native-capabilities] .cap-table th{padding:8px 10px}
[data-role-native-capabilities] .cap-footer{position:relative;margin-top:8px;padding:8px 0;background:var(--surface,#161618);border-top:1px solid var(--border,#303036)}
[data-role-native-capabilities] .team-assignment{border-top:0;margin-top:0;padding-top:0}
[data-role-native-capabilities] .cap-bulk{margin-left:auto;display:flex;align-items:center;gap:6px}.cap-suggestion-row{display:flex;align-items:center;gap:12px;padding:10px 0;border-bottom:1px solid var(--edge)}.cap-suggestion-row input{width:14px;height:14px;flex:none}.cap-suggestion-row>span:nth-child(2){flex:1}.cap-suggestion-row small{display:block;margin-top:4px;color:var(--muted)}
[data-role-native-capabilities] .cap-skill-label{display:flex;align-items:center;gap:10px;margin:0;min-height:28px}
[data-role-native-capabilities] .cap-skill-label input{width:14px;height:14px;min-width:14px;margin:0;flex:none}
[data-role-native-capabilities] select[data-skill-preference]{appearance:none;min-height:30px;height:30px;padding:5px 28px 5px 10px;min-width:108px;background-image:url("data:image/svg+xml,%3Csvg xmlns=%27http://www.w3.org/2000/svg%27 width=%2712%27 height=%2712%27 viewBox=%270 0 12 12%27%3E%3Cpath d=%27m3 4 3 3 3-3%27 fill=%27none%27 stroke=%27%23999%27 stroke-width=%271.3%27/%3E%3C/svg%3E");background-repeat:no-repeat;background-position:right 9px center;box-sizing:border-box;font:inherit}
[data-role-native-capabilities] select[data-preference-state="EXCLUDE"]{color:#e0ad79}
.team-profile.role-detail-profile{padding-top:10px}.team-profile .role-base-knowledge.team-section{margin:0;border:0;padding:0}
.role-base-knowledge>summary{cursor:pointer;font-weight:600;padding:10px 0;display:flex;align-items:center;gap:8px;list-style:none}.role-base-knowledge>summary::before{content:"›";font-size:16px}.role-base-knowledge[open]>summary::before{transform:rotate(90deg)}.role-base-knowledge>summary small{margin-left:auto;font-weight:400;color:var(--muted)}.role-detail-profile>[data-role-native-capabilities]{margin-top:8px;padding-top:12px}
.role-base-knowledge textarea.editor{min-height:100px;height:150px}
[data-role-native-capabilities] [hidden]{display:none!important}
</style><div class="team-section" data-role-native-capabilities data-role-name="${escapeHTML(name)}">
  <div class="cap-heading"><div><h3>Native capabilities</h3><p class="team-note">Role-scoped preferences. Native defaults are preserved.</p></div><label class="cap-harness-label" for="role-capability-harness">Harness</label><select id="role-capability-harness" data-skill-harness><option value="CLAUDE">Claude Code</option><option value="CODEX">Codex CLI</option></select><button data-skill-rescan>Refresh</button></div>
  <div class="cap-tabs" role="group" aria-label="Capability category"><button data-capability-tab="skills" aria-pressed="true">Skills</button><button data-capability-tab="mcp" aria-pressed="false">MCP servers</button><button data-capability-tab="plugins" aria-pressed="false">Plugins</button></div><div class="team-assignment" data-capability-panel="skills"><div data-skill-results aria-live="polite"><p class="team-note">Discovering user skill files…</p></div></div>
  <div class="team-assignment" data-capability-panel="mcp" hidden><div data-mcp-results aria-live="polite"><p class="team-note">Discovering MCP declarations…</p></div>${releaseScope.mcpPluginControls?"":'<p class="team-note">'+comingSoon("Inheritance and exclusion")+" Manage MCP servers in your harness's own settings.</p>"}</div>
  <div class="team-assignment" data-capability-panel="plugins" hidden><div data-plugin-results aria-live="polite"><p class="team-note">Discovering installed plugins…</p></div>${releaseScope.mcpPluginControls?"":'<p class="team-note">'+comingSoon("Inheritance and exclusion")+" Manage plugins in your harness's own settings.</p>"}</div>
  <p class="note">Required tools, authentication, sandbox, permissions and telemetry are preserved. Personal harness settings are not modified.</p>
  
 </div>`;
}

const harnessOptions=(current:string)=>agentNames.map(n=>`<option value="${n}"${n===current?" selected":""}>${agentProduct(n)}</option>`).join("");

function renderRoles(ctx:ViewContext):string {
 const {state,nav}=ctx;
 const names=Object.keys(state.roles);
 if(!names.length)return emptyState("No roles yet","Create reusable role instructions for your agents.",action("+ New role",'data-open="role"',true),"book");
 const name=nav.roleSelected;
 if(nav.detail==="role-detail"&&Object.hasOwn(state.roles,name)){
  const readOnly=roleReadOnly(state,name);
  const notice=readOnly?'<p class="team-note">'+(state.roleOrigins?.[name]==="RETIRED"?"Retired: the knowledge source no longer lists this role, but an agent still uses it.":"Imported from the knowledge source; sync a new revision to change it.")+'</p>':"";
  return '<div class="team-toolbar"><button data-team-resource-back>← All roles</button><h2>'+escapeHTML(name)+'</h2></div><div class="team-profile role-detail-profile"><h2 class="team-identity">'+renderChatAvatar(roleAvatar(name),"team-avatar")+escapeHTML(name)+'</h2><details class="team-section role-base-knowledge"><summary>Base knowledge<small>'+(readOnly?"Inherited":"Local")+'</small></summary>'+notice+'<textarea id="role-knowledge" class="editor" '+(readOnly?"readonly":"")+'>'+escapeHTML(state.roles[name])+'</textarea>'+(readOnly?"":'<div class="right">'+action("Save role","data-save-role",true)+'</div>')+'</details>'+nativeCapabilitiesSection(name)+'</div>';
 }
 return '<div class="team-toolbar"><h2>All roles</h2><button data-open="role">+ New role</button></div><div class="overflow"><table><thead><tr><th>Role</th><th>Source</th><th>Agents</th></tr></thead><tbody>'+names.map(name=>'<tr><td><button class="team-link" data-team-role="'+escapeHTML(name)+'">'+renderChatAvatar(roleAvatar(name),"team-avatar")+''+escapeHTML(name)+'</button></td><td>'+escapeHTML(state.roleOrigins?.[name]||"Local")+'</td><td>'+profiles(state).filter(a=>a.role===name).length+'</td></tr>').join("")+'</tbody></table></div><p class="team-note">'+names.length+' roles</p>';
}
type EnvironmentCheck = {name:string;state:string;detail:string;action:string};
const environmentRequests=new WeakMap<HTMLElement,object>();
async function refreshEnvironment(root:HTMLElement):Promise<void>{
 const request={};
 environmentRequests.set(root,request);
 const output=root.querySelector<HTMLElement>("[data-environment-results]");
 if(!output)return;
 output.textContent="Checking environment…";
 const native=(window as unknown as {go?:{cmd?:{AgentConnection?:{CheckEnvironment():Promise<EnvironmentCheck[]>}}}}).go?.cmd?.AgentConnection;
 if(!native?.CheckEnvironment){output.textContent="Environment diagnostics require an updated native desktop build.";return;}
 try{
  const checks=await native.CheckEnvironment();
  if(environmentRequests.get(root)!==request||!root.isConnected)return;
  const esc=escapeHTML;
  output.innerHTML=`<div class="overflow"><table><thead><tr><th>Check</th><th>Status</th><th>Details</th></tr></thead><tbody>${checks.map(c=>`<tr><td>${esc(c.name)}</td><td>${esc(stateLabel(c.state))}</td><td style="white-space:normal">${esc(c.detail)}${c.action?`<p class="team-note">${esc(c.action)}</p>`:""}</td></tr>`).join("")}</tbody></table></div>`;
 }catch{
  if(environmentRequests.get(root)===request&&root.isConnected)output.textContent="Environment diagnostics failed. Retry the scan.";
 }
}
document.addEventListener("click",event=>{
 if(!(event.target instanceof Element))return;
 const root=event.target.closest("[data-environment-scan]")?.closest<HTMLElement>("[data-environment-doctor]");
 if(root)void refreshEnvironment(root);
});
function environmentDoctorSection():string{
 return '<section class="team-section" data-environment-doctor><div class="between"><h3>Environment Doctor</h3><button data-environment-scan>Scan environment</button></div><p class="team-note">Read-only checks. No model calls or configuration changes.</p><div data-environment-results aria-live="polite"><p class="team-note">Run a scan to inspect the desktop process environment.</p></div></section>';
}

function renderHarnesses(ctx:ViewContext):string {
 const {nav}=ctx;
 const name=agentNames.find(name=>name===nav.detail);
 if(name){
  const s=agentStatus(name);
  return '<div class="team-toolbar"><button data-team-resource-back>← All harnesses</button><h2>'+ agentProduct(name)+'</h2></div><div class="team-profile"><h2 class="team-identity">'+renderChatAvatar(harnessAvatar(name,agentProduct(name)),"team-avatar")+agentProduct(name)+'</h2><div class="team-section">'+line("Status",harnessStatus(name))+line("Version",escapeHTML(s.version||"Not detected"))+line("Executable",escapeHTML(s.path||"Not detected"))+line("Authentication",escapeHTML(s.authentication))+line("MCP","Not verified")+runtimeLines(name)+ '<label for="agent-path-'+name+'">Executable override (optional)</label><input id="agent-path-'+name+'" value="'+escapeHTML(configuredPath(name))+'" placeholder="Automatic discovery"><div class="right"><button data-check-agent="'+name+'" '+(s.state==="Checking"?"disabled":"")+'>Test connection</button></div><p class="note">'+escapeHTML(s.diagnostic)+'</p></div></div>';
 }
 return '<div class="team-toolbar"><h2>All harnesses</h2><button data-rescan>Rescan all</button></div><div class="overflow"><table><thead><tr><th>Harness</th><th>Status</th><th>CLI version</th><th>Adapter version</th></tr></thead><tbody>'+agentNames.map(name=>{const s=agentStatus(name);return '<tr><td><button class="team-link" data-harness="'+name+'">'+renderChatAvatar(harnessAvatar(name,agentProduct(name)),"team-avatar")+''+agentProduct(name)+'</button></td><td>'+harnessStatus(name)+'</td><td>'+escapeHTML(s.version||"—")+'</td><td>'+escapeHTML(s.runtime?.adapter.version||"—")+'</td></tr>';}).join("")+'</tbody></table></div><p class="team-note">'+agentNames.length+' harnesses</p>'+environmentDoctorSection();
}


const expandedKnowledgeGroups=new Set<string>();

const knowledgePhase={bootstrap:1,projectMemory:2,repositoryIntelligence:3,manifest:4,planning:5,implementation:6,debugging:7,verification:8} as const;
const knowledgePlaybackPhases=["Waiting","Engineering Knowledge · Bootstrap","Project Memory","Repository Intelligence","Context Manifest","Planning","Implementation","Debugging","Verification"];
let knowledgePlaybackRoot:Element|null=null;
let knowledgePlaybackStart=0;
let knowledgePlaybackStep=-1;
function updateKnowledgePlayback(root:Element,step:number){
 const entries=JSON.parse(root.getAttribute("data-knowledge-entries")||"[]") as {phase:number;tokens:number;kind:string}[];
 const loaded=entries.filter(e=>e.phase<=step);
 const total=loaded.reduce((sum,e)=>sum+e.tokens,0);
 const set=(selector:string,value:string)=>root.querySelectorAll(selector).forEach(el=>el.textContent=value);
 set("[data-knowledge-phase]",knowledgePlaybackPhases[step]);
 set("[data-knowledge-count]",loaded.length+" / "+entries.length);
 set("[data-knowledge-total]",total.toLocaleString());
 set("[data-knowledge-total-svg]","Engineering Knowledge · "+total.toLocaleString()+" est. tokens");
 root.querySelectorAll("[data-knowledge-node],[data-knowledge-edge]").forEach(el=>{
  const node=el.hasAttribute("data-knowledge-node");
  const phase=Number(el.getAttribute(node?"data-knowledge-node":"data-knowledge-edge"));
  el.setAttribute("stroke",phase<=step?"#79a98e":"var(--edge)");
  if(node)el.setAttribute("fill",phase<=step?"#25332d":"var(--raised)");
  else el.setAttribute("stroke-dasharray",phase<=step?"none":"4 4");
  el.classList.toggle(node?"knowledge-node-active":"knowledge-flow-active",phase===step);
 });
 root.querySelectorAll("[data-context-phase]").forEach(el=>{
  el.setAttribute("stroke-width",Number(el.getAttribute("data-context-phase"))===step?"2":"1");
 });
 root.querySelectorAll("[data-knowledge-label]").forEach(el=>el.textContent=Number(el.getAttribute("data-knowledge-label"))<=step?"Preview loaded · "+el.getAttribute("data-tokens")+" est. tokens":"Available");
 root.querySelectorAll("[data-knowledge-status]").forEach(el=>el.textContent=Number(el.getAttribute("data-knowledge-status"))<=step?"Preview loaded":"Available");
 for(const kind of ["DNA","Role","Standard","Skill","Reference"]){
  const n=loaded.filter(e=>e.kind===kind).reduce((sum,e)=>sum+e.tokens,0);
  set('[data-knowledge-category="'+kind+'"]',n.toLocaleString()+" tokens");
  root.querySelectorAll<HTMLElement>('[data-knowledge-bar="'+kind+'"]').forEach(el=>el.style.width=(total?100*n/total:0)+"%");
 }
}
let knowledgePlaybackTimer=0;
function startKnowledgePlayback(){
 if(!knowledgePlaybackTimer)knowledgePlaybackTimer=window.setInterval(tickKnowledgePlayback,100);
}
function tickKnowledgePlayback(){
 const root=document.querySelector("[data-knowledge-preview][data-knowledge-entries]");
 if(root!==knowledgePlaybackRoot){knowledgePlaybackRoot=root;knowledgePlaybackStart=performance.now();knowledgePlaybackStep=-1;}
 if(!root){window.clearInterval(knowledgePlaybackTimer);knowledgePlaybackTimer=0;return;}
 const elapsed=(performance.now()-knowledgePlaybackStart)%(knowledgePlaybackPhases.length*1300+8000);
 const step=Math.min(knowledgePlaybackPhases.length-1,Math.floor(elapsed/1300));
 if(step!==knowledgePlaybackStep){knowledgePlaybackStep=step;updateKnowledgePlayback(root,step);}
}
document.addEventListener("click",event=>{
 if(event.target instanceof Element&&event.target.closest("[data-knowledge-replay]")){
  knowledgePlaybackStart=performance.now();knowledgePlaybackStep=-1;tickKnowledgePlayback();
 }
});

const ownsInstructions=(ctx:ViewContext,role:string):boolean=>ctx.state.roleOrigins?.[role]==="CUSTOM"&&!!ctx.state.roles[role];

function knowledgePreview(agent:{id:string;name:string;role:string;harness:string},ctx:ViewContext):string{
 startKnowledgePlayback();
 const esc=escapeHTML;
 const pack=ctx.state.knowledgePack;
 const eligible=knowledgeForAgent(pack,agent.role,ctx.state.agentKnowledge?.[agent.id]??[],ctx.state.agentLanguages?.[agent.id]??[],ctx.state.agentKnowledgeGroups?.[agent.id]??[],ownsInstructions(ctx,agent.role));
 const entries=eligible.map(e=>({
  id:e.id,name:knowledgeDisplayName(e),kind:e.kind==="engineering"?"DNA":e.kind==="roles"?"Role":e.kind==="skills"?"Skill":e.kind==="standards"?"Standard":"Reference",
  phase:e.load==="bootstrap"?knowledgePhase.bootstrap:e.id.includes("testing")||e.id.includes("code-review")?knowledgePhase.verification:e.id.includes("debugging")?knowledgePhase.debugging:e.kind==="references"||e.kind==="guides"?knowledgePhase.implementation:knowledgePhase.planning,tokens:e.tokens,reason:e.kind==="engineering"?"Workspace":e.kind==="roles"?"Role":"Direct assignment"
 }));
 const phases=knowledgePlaybackPhases;
 const match=/^Knowledge (Graph|Timeline|Documents|Context)(?: ([0-8]))?$/.exec(ctx.nav.tab);
 const view=match?.[1]==="Documents"?"Timeline":match?.[1]||"Graph",step=Number(match?.[2]||0);
 const loaded=entries.filter(e=>e.phase<=step);
 const total=loaded.reduce((sum,e)=>sum+e.tokens,0);
 const motion='<style>@keyframes knowledge-flow{from{stroke-dasharray:5 7;stroke-dashoffset:24}to{stroke-dasharray:5 7;stroke-dashoffset:0}}@keyframes knowledge-node{from{opacity:.45}to{opacity:1}}.knowledge-flow-active{animation:knowledge-flow .65s linear 2}.knowledge-node-active{animation:knowledge-node .65s ease-out}[data-knowledge-node],[data-knowledge-edge]{transition:stroke .35s ease,fill .35s ease}[data-knowledge-bar]{transition:width .4s ease}@media(prefers-reduced-motion:reduce){.knowledge-flow-active,.knowledge-node-active{animation:none}}</style>';
 const groupEntries=(items:typeof entries)=>{
  const groups=new Map<string,{title:string;docs:typeof entries}>();
  for(const e of items){
   const id=eligible.find(doc=>doc.id===e.id)?.group;
   const metadata=pack?.groups?.find(g=>g.id===id);
   const key=metadata?.id??"";
   const group=groups.get(key)??{title:metadata?.title||"Ungrouped",docs:[]};
   group.docs.push(e);groups.set(key,group);
  }
  return [...groups.values()];
 };
 const foundation=groupEntries(entries.filter(e=>e.phase===knowledgePhase.bootstrap));
 const local=groupEntries(entries.filter(e=>e.phase!==knowledgePhase.bootstrap));
 const groupKey=(g:typeof foundation[number],section:string)=>JSON.stringify([agent.id,section,g.docs[0].id]);
 const groupHeight=(g:typeof foundation[number],section:string)=>expandedKnowledgeGroups.has(groupKey(g,section))?62+g.docs.length*62:52;
 const groupOffset=(groups:typeof foundation,section:string,i:number)=>groups.slice(0,i).reduce((sum,g)=>sum+groupHeight(g,section)+10,0);
 const stageHeight=84,stageGap=14;
 const bootstrapY=88;
 const harnessY=bootstrapY+stageHeight+stageGap;
 const discoveryY=harnessY+stageHeight+stageGap;
 const pillarsY=discoveryY+48;
 const groupsY=pillarsY+169;
 const discoveryBottom=groupsY+Math.max(52,groupOffset(foundation,"bootstrap",foundation.length),groupOffset(local,"local",local.length))+14;
 const manifestY=discoveryBottom+stageGap;
 const executionY=manifestY+stageHeight+stageGap;
 const evidenceY=executionY+stageHeight+stageGap;
 const height=evidenceY+stageHeight+40;
 const label=(x:number,y:number,t:string)=>'<text x="'+x+'" y="'+y+'" fill="var(--subtle)" font-size="10">'+esc(t)+'</text>';
 const stageGroup=(key:string,y:number,h:number,title:string,content:string)=>'<g data-graph-stage="'+key+'" aria-label="'+esc(title)+'"><rect x="24" y="'+y+'" width="612" height="'+h+'" rx="8" fill="none" stroke="var(--edge)"/>'+label(40,y+21,title)+content+'</g>';
 const palette={agent:["#29263b","#a99ad9"],claude:["#352821","#d97757"],codex:["#27272a","#d4d4d8"],execution:["#242e3b","#79a7d7"],evidence:["#332e23","#c5ac72"],knowledge:["#25332d","#79a98e"],memory:["#332b24","#b69a75"],repository:["#233330","#6ba6a2"],manifest:["#2c2d33","#8a909c"]};
 const box=(x:number,y:number,w:number,h:number,t:string,sub:string,colors:string[])=>'<rect x="'+x+'" y="'+y+'" width="'+w+'" height="'+h+'" rx="7" fill="'+colors[0]+'" stroke="'+colors[1]+'"/><text x="'+(x+12)+'" y="'+(y+22)+'" fill="var(--ink)" font-size="13">'+esc(t)+'</text>'+label(x+12,y+40,sub);
 const node=(e:typeof entries[number],x:number,y:number,w:number)=>{
  const active=e.phase<=step;
  return '<rect data-knowledge-node="'+e.phase+'" class="'+(active&&e.phase===step?'knowledge-node-active':'')+'" x="'+x+'" y="'+y+'" width="'+w+'" height="52" rx="6" fill="'+(active?'#25332d':'var(--raised)')+'" stroke="'+(active?'#79a98e':'var(--edge)')+'"/><text x="'+(x+10)+'" y="'+(y+19)+'" fill="var(--ink)" font-size="12">'+esc(e.name.length>34?e.name.slice(0,31)+"…":e.name)+'</text><text data-knowledge-label="'+e.phase+'" data-tokens="'+e.tokens+'" x="'+(x+10)+'" y="'+(y+37)+'" fill="var(--subtle)" font-size="10">'+(active?'Preview loaded · '+e.tokens+' est. tokens':'Available')+'</text>';
 };
 const groupNode=(g:typeof foundation[number],x:number,y:number,w:number,section:string)=>{
  const phase=Math.min(...g.docs.map(e=>e.phase));
  const active=phase<=step;
  const tokens=g.docs.reduce((sum,e)=>sum+e.tokens,0);
  const key=groupKey(g,section),open=expandedKnowledgeGroups.has(key);
  return '<rect data-knowledge-node="'+phase+'" class="'+(active&&phase===step?'knowledge-node-active':'')+'" x="'+x+'" y="'+y+'" width="'+w+'" height="'+groupHeight(g,section)+'" rx="6" fill="'+(active?'#25332d':'var(--raised)')+'" stroke="'+(active?'#79a98e':'var(--edge)')+'"/>'+
   '<g data-knowledge-group-toggle="'+esc(key)+'" role="button" tabindex="0" aria-expanded="'+open+'" aria-label="'+esc(g.title)+'" style="cursor:pointer"><rect x="'+x+'" y="'+y+'" width="'+w+'" height="52" fill="transparent"/><text x="'+(x+10)+'" y="'+(y+19)+'" fill="var(--ink)" font-size="12">'+esc(g.title)+'</text>'+label(x+10,y+37,g.docs.length+' documents · '+tokens.toLocaleString()+' est. tokens')+'<text x="'+(x+w-18)+'" y="'+(y+19)+'" fill="var(--subtle)" font-size="12">'+(open?'⌃':'⌄')+'</text></g>'+
   (open?g.docs.map((e,i)=>node(e,x+8,y+54+i*62,w-16)).join(""):"");
 };
 const edge=(phase:number,d:string)=>'<path data-knowledge-edge="'+phase+'" class="'+(phase===step?'knowledge-flow-active':'')+'" d="'+d+'" fill="none" stroke="'+(phase<=step?'#79a98e':'var(--edge)')+'" stroke-dasharray="'+(phase<=step?'none':'4 4')+'"/>';
 const contextCard=(x:number,phase:number,key:string,title:string[],lines:string[],colors:string[])=>{
  const y=pillarsY,w=188,h=112;
  return '<g data-context-stage="'+key+'" aria-label="'+esc(title.join(" "))+'"><rect data-context-phase="'+phase+'" x="'+x+'" y="'+y+'" width="'+w+'" height="'+h+'" rx="7" fill="'+colors[0]+'" stroke="'+colors[1]+'" stroke-width="'+(phase===step?2:1)+'"/>'+
   title.map((t,i)=>'<text x="'+(x+12)+'" y="'+(y+20+i*16)+'" fill="var(--ink)" font-size="13" font-weight="600">'+esc(t)+'</text>').join("")+
   lines.map((t,i)=>label(x+12,y+60+i*16,t)).join("")+'</g>';
 };
 const graph='<div class="overflow"><svg role="img" aria-label="Agent context discovery and execution flow, simulated preview" viewBox="0 0 660 '+height+'" style="width:100%;max-width:580px;min-width:460px;display:block;margin:0 auto;border:1px solid var(--edge);border-radius:7px">'+
  box(220,18,220,58,agent.name,agent.role+" · "+agentProduct(agent.harness),palette.agent)+
  edge(knowledgePhase.bootstrap,"M330 76V"+bootstrapY)+
  stageGroup("bootstrap",bootstrapY,stageHeight,"01 · BOOTSTRAP CONTEXT",box(188,bootstrapY+24,284,50,"Bootstrap context","Task objective · Compact knowledge index (target)",palette.knowledge))+
  edge(knowledgePhase.bootstrap,"M330 "+(bootstrapY+stageHeight)+"V"+harnessY)+
  stageGroup("native-harness",harnessY,stageHeight,"02 · NATIVE HARNESS",box(188,harnessY+24,284,50,agentProduct(agent.harness),"Native read / search tools",agent.harness==="CLAUDE"?palette.claude:palette.codex))+
  edge(knowledgePhase.bootstrap,"M330 "+(harnessY+stageHeight)+"V"+discoveryY)+
  stageGroup("context-discovery",discoveryY,discoveryBottom-discoveryY,"03 · CONTEXT DISCOVERY",
  edge(knowledgePhase.bootstrap,"M330 "+discoveryY+"V"+(pillarsY-13)+"H134V"+pillarsY)+
  edge(knowledgePhase.projectMemory,"M330 "+(pillarsY-13)+"V"+pillarsY)+
  edge(knowledgePhase.repositoryIntelligence,"M330 "+(pillarsY-13)+"H526V"+pillarsY)+
  contextCard(40,knowledgePhase.bootstrap,"engineering-knowledge",["Engineering","Knowledge"],["Standards · Patterns · Practices","Bootstrap · On demand",entries.length+" configured documents"],palette.knowledge)+
  contextCard(236,knowledgePhase.projectMemory,"project-memory",["Project","Memory"],["Approved designs / ADRs","Issue outcomes · Lessons","Target · not measured"],palette.memory)+
  contextCard(432,knowledgePhase.repositoryIntelligence,"repository-intelligence",["Repository","Intelligence"],["Worktree map · Native search","LSP / symbols (optional)","Target · not measured"],palette.repository)+
  edge(knowledgePhase.bootstrap,"M134 "+(pillarsY+112)+"V"+(groupsY-42))+
  '<path d="M40 '+(groupsY-42)+'H620" stroke="var(--edge)" fill="none"/>'+
  label(40,groupsY-25,"Engineering Knowledge · configured documents")+
  label(40,groupsY-8,"BOOTSTRAP")+label(334,groupsY-8,"ON DEMAND")+
  foundation.map((g,i)=>groupNode(g,40,groupsY+groupOffset(foundation,"bootstrap",i),286,"bootstrap")).join("")+
  local.map((g,i)=>groupNode(g,334,groupsY+groupOffset(local,"local",i),286,"local")).join("")+
  (!foundation.length?label(40,groupsY+24,"No bootstrap documents"):"")+
  (!local.length?label(334,groupsY+24,"No assigned documents"):""))+
  edge(knowledgePhase.manifest,"M330 "+discoveryBottom+"V"+manifestY)+
  stageGroup("context-manifest",manifestY,stageHeight,"04 · CONTEXT MANIFEST",'<g data-context-stage="context-manifest" data-context-phase="'+knowledgePhase.manifest+'" aria-label="Issue Context Manifest">'+box(142,manifestY+24,376,50,"Issue Context Manifest","References · Revisions · Reasons · Budget (target)",palette.manifest)+'</g>')+
  edge(knowledgePhase.planning,"M330 "+(manifestY+stageHeight)+"V"+executionY)+
  stageGroup("execution",executionY,stageHeight,"05 · EXECUTION",box(142,executionY+24,376,50,"Task execution","Planning · Implementation · Load on demand",palette.execution))+
  edge(knowledgePhase.verification,"M330 "+(executionY+stageHeight)+"V"+evidenceY)+
  stageGroup("verification",evidenceY,stageHeight,"06 · VERIFICATION",box(142,evidenceY+24,376,50,"Response & evidence","Verification · Record outcomes (target)",palette.evidence))+
  '<text x="24" y="'+(height-26)+'" fill="var(--subtle)" font-size="11" data-knowledge-total-svg>Engineering Knowledge · '+total.toLocaleString()+' est. tokens</text>'+
  label(24,height-12,"Configuration preview · Simulated execution")+'</svg></div>';
 const timeline='<div class="overflow"><table><thead><tr><th>Phase</th><th>Knowledge</th><th>Source</th><th>Status</th></tr></thead><tbody>'+entries.map(e=>'<tr><td>'+esc(phases[e.phase])+'</td><td>'+esc(e.name)+'</td><td>'+esc(e.reason)+'</td><td data-knowledge-status="'+e.phase+'">'+(e.phase<=step?'Preview loaded':'Available')+'</td></tr>').join("")+'</tbody></table></div>';
 const usage=["DNA","Role","Standard","Skill","Reference"].map(k=>{const n=loaded.filter(e=>e.kind===k).reduce((sum,e)=>sum+e.tokens,0);return line(esc(k),'<span data-knowledge-category="'+k+'">'+n.toLocaleString()+' tokens</span>')+'<div class="progress"><i data-knowledge-bar="'+k+'" style="width:'+(total?100*n/total:0)+'%"></i></div>';}).join("");
 return '<div data-knowledge-preview data-knowledge-entries="'+esc(JSON.stringify(entries))+'">'+motion+'<section class="panel"><div class="between"><h3>Agent context preview</h3><small class="muted" title="Engineering Knowledge: '+esc(pack?.id??"No connected pack")+' '+esc(pack?.version??"")+'; playback is illustrative, not native read telemetry">Preview</small></div>'+(!pack?'<p class="team-note">No engineering knowledge source connected. <button data-page="Engineering DNA">Connect knowledge source</button></p>':"")+'<div class="chips" role="group" aria-label="Knowledge view">'+["Graph","Timeline","Context"].map(v=>'<button data-tab="Knowledge '+v+'" aria-pressed="'+(v===view)+'" style="padding:5px 10px;'+(v===view?'background:var(--raised);':'')+'">'+v+'</button>').join("")+'</div><div class="between space" style="flex-wrap:wrap;gap:8px"><span data-knowledge-phase>'+esc(phases[step])+'</span><span class="muted"><span data-knowledge-count>'+loaded.length+" / "+entries.length+'</span> knowledge docs preview loaded · <span title="Size-derived estimate (bytes / 4); not actual model token usage"><span data-knowledge-total>'+total.toLocaleString()+'</span> est. tokens</span></span></div>'+(view==="Graph"?graph:view==="Timeline"?timeline:usage)+'<div class="between space"><small class="muted">Simulated playback · No model calls</small><button data-knowledge-replay>↻ Replay</button></div></section></div>';
}

function assignmentPanel(ctx:ViewContext,id:string,role:string):string{
 const esc=escapeHTML;
 const pack=ctx.state.knowledgePack;
 if(!pack)return '<section class="team-assignment"><strong>Knowledge</strong><p class="team-note">No source connected.</p><button data-page="Engineering DNA">Connect source</button></section>';
 const saved=ctx.state.agentKnowledge?.[id]??[];
 const languages=ctx.state.agentLanguages?.[id]??[];
 const availableLanguages=[...new Set(pack.entries.flatMap(e=>e.languages??[]).map(x=>x.toLowerCase()))].sort();
 const inherited=knowledgeForAgent(pack,role,[],languages,[],ownsInstructions(ctx,role)).filter(e=>e.load==="bootstrap");

 const assignedGroups=ctx.state.agentKnowledgeGroups?.[id]??[];
 const groupPanel='<section class="team-assignment"><strong>Knowledge groups</strong><p class="team-note">Assign groups to make applicable on-demand knowledge available. Files are loaded only when relevant.</p>'+
  (pack.groups??[]).map(g=>{
   const matching=pack.entries.filter(e=>e.group===g.id&&e.load==="on-demand"&&knowledgeApplicable(e,role,languages));
   return matching.length?'<label class="team-assignment-choice"><input type="checkbox" data-agent-knowledge-group="'+esc(g.id)+'" '+(assignedGroups.includes(g.id)?"checked":"")+'><span>'+esc(g.title)+' <small>· '+matching.length+' applicable documents</small></span></label>':"";
  }).join("")+'</section>';
 const individual=pack.entries.filter(e=>e.load==="on-demand"&&saved.includes(e.id)&&knowledgeApplicable(e,role,languages));
 const legacyPanel=individual.length?'<section class="team-assignment"><strong>Existing file assignments · '+individual.length+'</strong>'+individual.map(e=>'<div class="team-assignment-row"><span>'+esc(knowledgeDisplayName(e))+'</span></div>').join("")+'</section>':"";
 const languagePanel='<section class="team-assignment"><strong>Project languages</strong><p class="team-note">Select languages for this agent. Language-specific standards only apply to matching projects.</p>'+
  (availableLanguages.length?availableLanguages.map(lang=>'<label class="team-assignment-choice"><input type="checkbox" data-agent-language="'+esc(lang)+'" '+(languages.includes(lang)?'checked':'')+'><span>'+esc(lang)+'</span></label>').join(""):'<p class="team-note">No language-specific documents.</p>')+'</section>';
 return languagePanel+
 '<section class="team-assignment"><strong>Automatic bootstrap · '+inherited.length+'</strong><p class="team-note">Engineering DNA, matching role and applicable standards. Draft entries remain provisional.</p>'+
 inherited.map(e=>'<div class="team-assignment-row"><span title="'+esc(e.path)+'">'+esc(knowledgeDisplayName(e))+'</span><small>'+esc(e.status||"unknown")+'</small></div>').join("")+'</section>'+
 groupPanel+legacyPanel+
 '<section class="team-assignment"><strong>Source</strong><p class="team-note">'+esc(pack.id)+' · '+esc(pack.version)+' · '+esc(pack.status)+'</p><p class="team-note">Role and language applicability from manifest.json</p><button data-page="Engineering DNA">Open knowledge library</button></section>';
}

export function toggleKnowledgeGroup(target:Element,ctx:ViewContext):boolean {
 const toggle=target.closest("[data-knowledge-group-toggle]");
 if(!toggle)return false;
 const key=toggle.getAttribute("data-knowledge-group-toggle");
 const preview=toggle.closest("[data-knowledge-preview]");
 const agent=profiles(ctx.state).find(a=>a.id===ctx.nav.detail);
 if(!key||!preview||!agent)return false;
 if(expandedKnowledgeGroups.has(key))expandedKnowledgeGroups.delete(key);else expandedKnowledgeGroups.add(key);
 const template=document.createElement("template");
 template.innerHTML=knowledgePreview(agent,ctx);
 const next=template.content.querySelector("svg");
 const current=preview.querySelector("svg");
 if(next&&current){current.replaceWith(next);if(knowledgePlaybackStep>=0)updateKnowledgePlayback(preview,knowledgePlaybackStep);Array.from(next.querySelectorAll("[data-knowledge-group-toggle]")).find(el=>el.getAttribute("data-knowledge-group-toggle")===key)?.dispatchEvent(new Event("focus"));}
 return true;
}

const contextPreviewCache = new Map<string, {loading?: boolean; error?: string; data?: models.ContextPreview}>();

export function invalidateExecutionContextPreview(): void {
 contextPreviewCache.clear();
}

export function refreshExecutionContextPreview(agentId: string, projectId: string): void {
 const key = `${agentId}:${projectId}`;
 contextPreviewCache.delete(key);
 void fetchExecutionContextPreview(agentId, projectId);
}

async function fetchExecutionContextPreview(agentId: string, projectId: string): Promise<void> {
 if (!nativeRuntime()) return;
 const key = `${agentId}:${projectId}`;
 const current = contextPreviewCache.get(key);
 if (current?.loading) return;
 const pending = {loading: true};
 contextPreviewCache.set(key, pending);
 try {
  const data = await PreviewExecutionContext(dbId(agentId), dbId(projectId));
  if (!data) throw new Error("Execution context preview unavailable.");
  if (contextPreviewCache.get(key) !== pending) return;
  contextPreviewCache.set(key, {data});
 } catch (error) {
  if (contextPreviewCache.get(key) !== pending) return;
  contextPreviewCache.set(key, {error: String(error)});
 }
 window.dispatchEvent(new CustomEvent("ae:context-preview-updated"));
}

function executionContextSection(agent: {id: string; name: string; role: string; harness: string}, ctx: ViewContext): string {
 const esc = escapeHTML;
 const projectId = ctx.nav.projectFilter === "all" ? "" : ctx.nav.projectFilter;
 const projectName = projectId ? (ctx.getProject(projectId)?.name || projectId) : "None selected globally";
 if (!nativeRuntime()) {
  return `<div class="team-section"><h3>Execution Context Preview</h3><p class="team-note">Backend Execution Context Preview requires the native desktop runtime.</p></div>`;
 }
 const key = `${agent.id}:${projectId}`;
 const entry = contextPreviewCache.get(key);
 if (!entry) {
  void fetchExecutionContextPreview(agent.id, projectId);
 }
 if (!entry || entry.loading) {
  return `<div class="team-section" data-execution-context-preview><div class="between"><h3>Execution Context Preview</h3><small class="muted">Loading from SQLite…</small></div></div>`;
 }
 if (entry.error) {
  return `<div class="team-section" data-execution-context-preview><div class="between"><h3>Execution Context Preview</h3><button data-refresh-context-preview="${esc(agent.id)}">↻ Retry</button></div><p class="team-note">${esc(entry.error)}</p></div>`;
 }
 const p = entry.data!;
 const globalDocs = Object.entries(p.global_documents ?? {});
 const projectKnowledge = Object.entries(p.project_knowledge ?? {});
 const projectTools = Object.entries(p.project_tools ?? {}).filter(([, t]) => t.enabled);
 const projectEnvs = p.project_environments ?? [];
 const assigned = p.assigned ?? [];
 const assignedGroups = p.assigned_groups ?? [];
 const loaded = p.loaded_documents ?? [];
 const available = p.available_documents ?? [];
 return `<div class="team-section" data-execution-context-preview>
  <div class="between"><h3>Execution Context Preview</h3><div><small class="muted" style="margin-right:8px">Read-only · No agent run</small></div></div>
  <p class="team-note">${esc(p.issue_specific_note || "Configuration context only; issue-specific instructions are added when execution starts.")}</p>
  <div class="team-library-row"><b>Global project</b>: ${esc(p.project_name || projectName)}</div>
  <div class="team-library-row"><b>Knowledge source</b>: ${esc(p.knowledge_root || "Not configured")} · <b>Version</b>: ${esc(p.knowledge_version || "—")} (${esc(p.knowledge_status || "—")}) · <b>Revision</b>: <code>${esc(p.knowledge_revision ? p.knowledge_revision.slice(0, 12) : "—")}</code></div>
  <div class="team-library-row"><b>Estimated token usage</b>: ${Number(p.estimated_tokens || 0).toLocaleString()} est. tokens <small class="muted">(size-derived bytes / 4; not actual provider usage)</small></div>
  <div class="team-library-row"><b>Bootstrap documents (${loaded.length})</b>: ${loaded.length ? loaded.map(id => `<code>${esc(id)}</code>`).join(", ") : '<span class="team-note">None</span>'}</div>
  <div class="team-library-row"><b>Assigned knowledge</b>: ${assigned.length ? assigned.map(id => `<code>${esc(id)}</code>`).join(", ") : '<span class="team-note">None</span>'} · <b>Groups</b>: ${assignedGroups.length ? assignedGroups.map(id => `<code>${esc(id)}</code>`).join(", ") : '<span class="team-note">None</span>'} · <b>Available on-demand</b>: ${available.length}</div>
  <details style="margin-top:10px"><summary>Role instructions (${esc(p.role || "None")})</summary><pre style="white-space:pre-wrap;font-size:12px;background:var(--raised);padding:10px;border-radius:6px">${esc(p.role_instructions || "No role instructions recorded in SQLite.")}</pre></details>
  <details style="margin-top:8px"><summary>Global Knowledge (${globalDocs.length} approved documents; drafts excluded)</summary>${globalDocs.length ? globalDocs.map(([name, content]) => `<div style="margin:6px 0"><b>${esc(name)}</b><pre style="white-space:pre-wrap;font-size:12px;background:var(--raised);padding:8px;border-radius:6px">${esc(content)}</pre></div>`).join("") : '<p class="team-note">No global knowledge documents.</p>'}</details>
  <details style="margin-top:8px"><summary>Project Configuration (${esc(p.project_name || "None")})</summary>${p.project_id ? `
    <p class="team-note">Profile: ${esc(p.project_profile?.application || "—")} · Languages: ${esc(p.project_profile?.languages || "—")} · Frameworks: ${esc(p.project_profile?.frameworks || "—")}</p>
    ${p.project_profile?.instructions ? `<pre style="white-space:pre-wrap;font-size:12px;background:var(--raised);padding:8px;border-radius:6px">${esc(p.project_profile.instructions)}</pre>` : ""}
    <p class="team-note">Enabled tools: ${projectTools.length ? projectTools.map(([n]) => esc(n)).join(", ") : "None"} · Environments: ${projectEnvs.length ? projectEnvs.map(e => esc(e.name)).join(", ") : "None"} · Project knowledge: ${projectKnowledge.length}</p>
  ` : '<p class="team-note">No project selected globally.</p>'}</details>
  <details open style="margin-top:10px"><summary>Effective instructions (digest: <code>${esc((p.context_digest || "").slice(0, 12))}</code>)</summary><pre style="white-space:pre-wrap;font-size:12px;background:var(--raised);padding:10px;border-radius:6px;max-height:320px;overflow:auto">${esc(p.effective_instructions || "No instructions composed.")}</pre></details>
 </div>`;
}

function modelLabel(harness:string,value:string):string{
 const catalog=harness==="CLAUDE"||harness==="CODEX"?modelCatalog(harness as Agent):undefined;
 const label=catalog?.options?.find(o=>o.value===value)?.label;
 return label||({haiku:"Haiku",sonnet:"Sonnet",opus:"Opus"} as Record<string,string>)[value]||value;
}
function modelRefresh(harness:string):string{
 return `<button type="button" class="team-model-refresh" data-model-refresh="${escapeHTML(harness)}" aria-label="Refresh models" title="Refresh models"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M20 7v5h-5M4 17v-5h5M5.5 8a7 7 0 0 1 12-2L20 12M4 12l2.5 6a7 7 0 0 0 12-2"/></svg></button>`;
}
function agentActions(id:string,inactive=false):string{
 const key=escapeHTML(id);
 return `<details class="team-actions"><summary aria-label="Agent actions" title="Agent actions">···</summary><div class="team-action-menu"><button data-agent-${inactive?"activate":"deactivate"}="${key}">${inactive?"Activate":"Deactivate"}</button><button class="team-danger" data-agent-delete="${key}">Delete</button></div></details>`;
}
function modelControl(id:string,harness:string,current:string):string{
 const esc=escapeHTML,value=current||"Default";
 const catalog=harness==="CLAUDE"||harness==="CODEX"?modelCatalog(harness as Agent):undefined;
 if(!catalog)return `<div class="team-model-row"><select aria-label="Model" id="${id}" data-model-input disabled><option>${esc(value)}</option></select></div><small class="team-note">Loading models from the ${esc(harness)} CLI…</small>`;
 if(catalog.state==="error")return `<div class="team-model-row"><input aria-label="Model (Default or custom model identifier)" id="${id}" data-model-input value="${esc(value)}">${modelRefresh(harness)}</div><small class="team-note">${esc(harness)} models are unavailable (${esc(catalog.error)}). Enter Default or a model identifier.</small>`;
 const known=catalog.options.some(o=>o.value===value);
 const options=(known?catalog.options:[...catalog.options,{value,label:value+" (not offered by the CLI)",description:""}])
  .map(o=>`<option value="${esc(o.value)}" title="${esc(o.description)}"${o.value===value?" selected":""}>${esc((o.value===value&&!known?o.label:modelLabel(harness,o.value)))}</option>`).join("");
 const picked=catalog.options.find(o=>o.value===value);
 return `<div class="team-model-row"><select aria-label="Model" id="${id}" data-model-input>${options}</select>${modelRefresh(harness)}</div><small class="team-note">${esc(picked?.description||"From the "+harness+" CLI /model list.")}</small>`;
}
function modelField(id:string,harnessField:string,harness:string,current:string):string{
 return `<div class="team-prop" data-model-field data-harness-field="${harnessField}"><span>Model</span><div class="model-control">${modelControl(id,harness,current)}</div></div>`;
}
export function syncModelFields(root:HTMLElement,reset:boolean):void{
 for(const field of Array.from(root.querySelectorAll<HTMLElement>("[data-model-field]"))){
  const harness=root.querySelector<HTMLSelectElement>("#"+field.dataset.harnessField)?.value;
  const control=field.querySelector<HTMLElement>(".model-control");
  const input=control?.querySelector<HTMLInputElement|HTMLSelectElement>("[data-model-input]");
  if(!control||!input||!harness)continue;
  const id=input.id,current=reset?"Default":(input as HTMLSelectElement).disabled?(input as HTMLSelectElement).options[0]?.text||"Default":input.value;
  control.innerHTML=modelControl(id,harness,current);
 }
}
export function missingModelHarnesses(root:HTMLElement):Agent[]{
 const found=new Set<Agent>();
 for(const field of Array.from(root.querySelectorAll<HTMLElement>("[data-model-field]"))){
  const harness=root.querySelector<HTMLSelectElement>("#"+field.dataset.harnessField)?.value;
  if((harness==="CLAUDE"||harness==="CODEX")&&!modelCatalog(harness))found.add(harness);
 }
 return [...found];
}

function inactiveSection():string{
 const esc=escapeHTML,list=inactiveAgents();
 if(!list.length)return "";
 return `<details class="team-section team-inactive" data-inactive-agents><summary>Inactive agents (${list.length})</summary><p class="team-note">Kept with their history; not offered for assignment.</p><div class="overflow"><table><thead><tr>${["Agent","Role","Harness","Model",""].map(h=>`<th>${h}</th>`).join("")}</tr></thead><tbody>${list.map(a=>`<tr><td>${renderChatAvatar(agentChatAvatar(a.name,a.harness,undefined,a.id),"team-avatar")}${esc(a.name)} <small class="muted">@${esc(a.username)}</small></td><td>${esc(a.role)}</td><td>${agentProduct(a.harness)}</td><td>${esc(modelLabel(a.harness,a.model))}</td><td>${agentActions(a.id,true)}</td></tr>`).join("")}</tbody></table></div></details>`;
}

function agentActivitySummary(id:string):{last:string;runs:string} {
 const activity=agentActivity(id);
 return {last:activity?.lastActive?new Date(activity.lastActive).toLocaleString():activity?"Never":"—",runs:activity?String(activity.runs):"—"};
}

export function renderTeam(ctx:ViewContext):string {
 const {state,nav}=ctx;
 const agents=profiles(state);

 const esc=escapeHTML;
 const selected=agents.find(a=>a.id===nav.detail);
 const css=`<style>.team-view{font-size:13px;min-width:0}.team-view .team-toolbar{display:flex;align-items:center;gap:10px;border-bottom:1px solid var(--edge);padding:0 18px;height:49px}.team-view .team-toolbar h2{margin:0;flex:1;font-size:14px;font-weight:500}.team-view .team-avatar{display:inline-grid;place-items:center;width:32px;height:32px;border-radius:8px;background:#50545d;color:#eee;margin-right:10px}.team-view .team-split{display:grid;grid-template-columns:minmax(0,1fr) minmax(220px,26%);gap:0}.team-view .team-profile{padding:24px 28px;min-width:0}.team-view .team-properties{position:sticky;top:0;align-self:start;max-height:calc(100vh - 120px);overflow-y:auto;width:auto;max-width:none;min-width:0;height:auto;display:block;background:transparent;border:0;border-left:1px solid var(--edge);padding:18px 16px}.team-view .team-section{margin:22px 0 0;padding-top:18px;border-top:1px solid var(--edge)}.team-view .team-section h3{font-size:13px;margin:0 0 10px;font-weight:600}.team-view .team-link,.team-view .team-toolbar button,.team-view .team-section>button,.team-view .team-properties button{border:0;background:transparent;color:inherit;text-align:left;padding:5px 8px;border-radius:6px}.team-view button:hover{background:var(--raised)}.team-view .team-prop{display:grid;grid-template-columns:76px minmax(0,1fr);gap:8px;padding:4px 0;align-items:center}.team-view .team-prop input,.team-view .team-prop select{width:100%;min-width:0;box-sizing:border-box;font:inherit;height:28px;padding:0 8px;background:var(--raised);border:1px solid var(--edge);border-radius:5px;color:inherit;box-shadow:none;-webkit-appearance:none;appearance:none}.team-view .team-prop input:hover,.team-view .team-prop select:hover,.team-view .team-prop input:focus,.team-view .team-prop select:focus{border-color:var(--edge);background:var(--raised)}.team-view .team-prop select{-webkit-appearance:none;appearance:none;cursor:pointer;padding-right:24px;background-image:url("data:image/svg+xml,%3Csvg xmlns=%27http://www.w3.org/2000/svg%27 width=%2712%27 height=%2712%27 viewBox=%270 0 12 12%27%3E%3Cpath d=%27m3 4.5 3 3 3-3%27 fill=%27none%27 stroke=%27%239b9ba3%27 stroke-width=%271.3%27 stroke-linecap=%27round%27 stroke-linejoin=%27round%27/%3E%3C/svg%3E");background-repeat:no-repeat;background-position:right 7px center}.team-view .team-properties .team-save-properties{width:auto;display:block;margin:8px 0 0 auto;height:28px;text-align:center;background:var(--raised);color:inherit;border:1px solid var(--edge);padding:0 10px;font-size:12px;font-weight:500;box-shadow:none}.team-view .team-properties .team-save-properties:hover{opacity:.85}.team-connection-status{display:flex;align-items:center;gap:6px}.team-connection-status i{width:6px;height:6px;border-radius:50%;background:var(--subtle);flex:none}.team-connection-status.connected i{background:#69a88e}.team-connection-status.unavailable i{background:#d18b8b}.team-connection-status.checking i{background:#c5ac72}.team-view .team-prop span:first-child{color:var(--subtle)}.team-view td{white-space:nowrap}.team-view .team-note{color:var(--subtle);font-size:12px}.team-view .team-identity{display:flex;align-items:center;margin:0 0 8px;font-size:24px;font-weight:600}.team-view .team-identity .team-avatar{width:42px;height:42px;font-size:20px}.team-view .team-profile>p{margin:0}.team-view .team-section details summary{cursor:pointer;color:var(--subtle)}.team-view .team-section details p{white-space:pre-wrap;line-height:1.6}.team-view .team-section .team-library-row{padding:7px 0;border-bottom:1px solid var(--edge)}.team-view .team-assignment{border-top:1px solid var(--edge);margin-top:16px;padding-top:14px}.team-view .team-assignment-row,.team-view .team-assignment-choice{display:flex;gap:8px;align-items:start;padding:4px 0;overflow-wrap:anywhere}.team-view .team-assignment-row span,.team-view .team-assignment-choice span{flex:1;min-width:0}.team-view .team-assignment small{color:var(--subtle);font-size:11px}.team-view .team-assignment details{margin-top:8px}.team-view .team-assignment details[hidden]{display:none}@media(max-width:850px){.team-view .team-split{grid-template-columns:minmax(0,1fr)}.team-view .team-properties{position:static;max-height:none;border-left:0;border-top:1px solid var(--edge)}.team-view .team-profile{padding:18px}}.team-view [data-model-field]{align-items:start}.team-view [data-model-field]>span:first-child{padding-top:6px}.team-view .model-control{min-width:0;display:grid;gap:5px}.team-view .team-model-row{display:flex;align-items:center;gap:5px;min-width:0}.team-view .team-model-row select,.team-view .team-model-row input{flex:1;width:0}.team-view .model-control small{display:block;font-size:11px;line-height:1.4;overflow-wrap:anywhere}.team-view button.team-model-refresh{display:inline-grid;place-items:center;flex:0 0 28px;height:28px;padding:0;border:1px solid var(--edge);border-radius:5px;background:transparent;color:var(--subtle)}.team-view .team-actions{position:relative;display:inline-block}.team-view .team-actions summary{list-style:none;cursor:pointer;display:grid;place-items:center;width:28px;height:28px;border-radius:5px;color:var(--subtle);font-size:19px;line-height:1}.team-view .team-actions summary::-webkit-details-marker{display:none}.team-view .team-actions summary:hover,.team-view .team-actions[open] summary{background:var(--raised)}.team-view .team-action-menu{position:absolute;right:0;top:100%;z-index:20;min-width:124px;padding:4px;border:1px solid var(--edge);border-radius:6px;background:var(--raised);box-shadow:0 4px 12px #0003}.team-view .team-action-menu button{display:block;width:100%;border:0;background:transparent;text-align:left;font:inherit;padding:6px 9px;border-radius:4px}.team-view .team-action-menu button:hover{background:var(--edge)}.team-view .team-action-menu .team-danger{color:#d18b8b}.team-view .team-inactive>summary{cursor:pointer;font-weight:500;color:inherit}.team-view .team-inactive .team-note{margin:10px 0}.team-view .team-properties .team-save-properties{margin-top:12px}.team-view .overflow:has(.team-actions[open]){padding-bottom:76px}</style>`;
 const currentTab=nav.tab==="Roles"||nav.tab==="Harnesses"?nav.tab:"Agents";
 const tabs=nav.detail?"":`<nav class="desk-team-tabs desk-segment" aria-label="Team views">${["Agents","Roles","Harnesses"].map(t=>`<button data-tab="${t}" aria-pressed="${currentTab===t}">${t}</button>`).join("")}</nav>`;
 if(nav.tab!=="Roles" && nav.tab!=="Harnesses" && !agents.length && !inactiveAgents().length && nav.detail!=="new-agent")return css+'<div class="team-view">'+tabs+emptyState("No agents yet", "Create your first agent and configure its role and native harness.", action("+ New agent", "data-agent-new", true), "team")+'</div>';
 if(nav.tab==="Roles"||nav.tab==="Harnesses")return css+`<div class="team-view">${tabs}${nav.tab==="Roles"?renderRoles(ctx):renderHarnesses(ctx)}</div>`;
 const avatar=(a:typeof agents[number])=>renderChatAvatar(agentChatAvatar(a.name,a.harness,undefined,a.id),"team-avatar");
 const prop=(k:string,v:string)=>`<div class="team-prop"><span>${esc(k)}</span><span>${esc(v)}</span></div>`;
 const createRoles=newAgentRoles(Object.keys(state.roles),state.knowledgePack?.entries.filter(e=>e.kind==="roles").map(knowledgeRoleName)??[]);
 const body=nav.detail==="new-agent"?`<div class="team-toolbar"><button data-back>← All agents</button><h2>New agent</h2></div><div class="team-profile"><div class="team-prop"><span>Name</span><input id="new-agent-name" maxlength="80"></div><div class="team-prop"><span>Username</span><input id="new-agent-username" maxlength="40"></div><div class="team-prop"><span>Role</span><select id="new-agent-role">${ctx.options(createRoles,"")}</select></div>${createRoles.length?"":'<p class="team-note" data-no-roles>No roles yet. Connect engineering knowledge to import the Developer and Reviewer roles, or create a role under Roles. <button data-page="Engineering DNA">Connect knowledge</button></p>'}<div class="team-prop"><span>Harness</span><select id="new-agent-harness">${harnessOptions("CLAUDE")}</select></div>${modelField("new-agent-model","new-agent-harness","CLAUDE","Default")}<div class="team-prop"><span>Reasoning effort</span><input id="new-agent-effort" aria-label="Reasoning effort" maxlength="32" list="team-effort-options" placeholder="Native default"></div><button data-agent-create>Create agent</button><p data-profile-status class="team-note"></p></div>`:selected? `<div class="team-toolbar"><button data-back>← All agents</button><h2>${esc(selected.name)}</h2><button data-profile-chat="${selected.id}">Chat</button>${agentActions(selected.id)}</div><div class="team-split"><div class="team-profile"><h2 class="team-identity">${avatar(selected)}${esc(selected.name)}</h2><p class="team-note">${esc(selected.role)} · @${esc(selected.username)}</p><div class="team-section">${knowledgePreview(selected,ctx)}</div>${executionContextSection(selected,ctx)}<div class="team-section"><h3>Recent work</h3><p class="team-note">Agent-specific run history is not connected.</p></div><div class="team-section"><h3>Instructions</h3><details><summary>View role instructions</summary><p>${esc(state.roles[selected.role]||"No role knowledge configured.")}</p></details></div></div><aside class="team-properties"><h3>Properties</h3><div class="team-prop"><span>Status</span>${harnessStatus(selected.harness)}</div><div class="team-prop"><span>Name</span><input aria-label="Name" id="profile-name" maxlength="80" value="${esc(selected.name)}"></div><div class="team-prop"><span>Username</span><input aria-label="Username" id="profile-username" value="${esc(selected.username)}"></div><div class="team-prop"><span>Role</span><select aria-label="Role" id="profile-role">${ctx.options([...new Set([selected.role,...(state.knowledgePack?.entries.filter(e=>e.kind==="roles").map(knowledgeRoleName)??Object.keys(state.roles))])],selected.role)}</select></div><div class="team-prop"><span>Harness</span><select aria-label="Harness" id="profile-harness">${harnessOptions(selected.harness)}</select></div>${modelField("profile-model","profile-harness",selected.harness,selected.model)}<div class="team-prop"><span>Reasoning effort</span><input id="profile-effort" aria-label="Reasoning effort" maxlength="32" list="team-effort-options" value="${esc(selected.effort??"")}" placeholder="Native default"></div><button class="primary team-save-properties" data-profile-save="${selected.id}">Save changes</button><p data-profile-status class="team-note"></p>${assignmentPanel(ctx,selected.id,selected.role)}</aside></div>`:`<div class="desk-page team-directory"><header class="desk-page-head"><div><h1>Agents</h1><small>Configure your engineering team and native harnesses · ${agents.length} active agents</small></div><button class="primary" data-agent-new>+ Add agent</button></header><div class="desk-agent-grid">${agents.map(a=>{
 const activity=agentActivitySummary(a.id);
 return `<article class="desk-agent-card"><div class="desk-agent-top">${avatar(a)}<div class="desk-agent-identity"><button class="team-link" data-harness="${esc(a.id)}">${esc(a.name)}</button><small>${esc(a.role)} · @${esc(a.username)}</small></div>${agentActions(a.id)}</div><div class="desk-agent-status">${harnessStatus(a.harness)}</div><div class="desk-agent-meta">${prop("Harness",agentProduct(a.harness))}${prop("Model",modelLabel(a.harness,a.model))}${a.effort?prop("Effort",a.effort):""}<div class="team-prop"><span>Last active</span><span data-last-active>${esc(activity.last)}</span></div><div class="team-prop"><span>Runs</span><span data-runs>${esc(activity.runs)}</span></div></div><div class="desk-actions desk-agent-actions"><button data-harness="${esc(a.id)}">Configure</button><button data-profile-chat="${esc(a.id)}">Chat</button></div></article>`;
 }).join("")}</div>${inactiveSection()}</div>`;
 const effortOptions=`<datalist id="team-effort-options">${["low","medium","high","xhigh"].map(v=>`<option value="${v}"></option>`).join("")}</datalist>`;
 return css+`<div class="team-view">${tabs}${body}${effortOptions}</div>`;
}

