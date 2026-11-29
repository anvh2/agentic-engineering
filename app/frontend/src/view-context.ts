import type { AppState } from "./types";
import { escapeHTML, cash, pill, action, panel, line } from "./components/primitives";
export interface Navigation { page:string; projectFilter:string; detail:string; tab:string; modal:string; roleSelected:string; docSelected:string; usageAgent:string }
export function createNavigation(): Navigation { return {page:"Overview",projectFilter:"all",detail:"",tab:"",modal:"",roleSelected:"Developer",docSelected:"Engineering principles",usageAgent:"All"}; }
export function createViewContext(state: AppState, nav: Navigation) {
  const getObjective=(id)=>state.objectives.find((o)=>o.id===id);
  const getProject=(id)=>state.projects.find((p)=>p.id===id);
  const visibleObjectives=()=>state.objectives.filter((o)=>nav.projectFilter==="all"||o.project===nav.projectFilter);
  const visibleSessions=()=>state.sessions.filter((s)=>visibleObjectives().some((o)=>o.id===s.objective));
  const tabs=(list)=>`<div class="tabs">${list.map((t)=>`<button data-tab="${escapeHTML(t)}" class="${(nav.tab||list[0])===t?"active":""}">${escapeHTML(t)}</button>`).join("")}</div>`;
  const projectOptions=(value,all=false)=>(all?`<option value="all" ${value==="all"?"selected":""}>All projects</option>`:"")+state.projects.map((p)=>`<option value="${escapeHTML(p.id)}" ${p.id===value?"selected":""}>${escapeHTML(p.name)}</option>`).join("");
  const roleOptions=(value)=>["Not assigned",...Object.keys(state.roles)].map((r)=>`<option ${r===value?"selected":""}>${escapeHTML(r)}</option>`).join("");
  const options=(values,current)=>values.map((v)=>`<option ${v===current?"selected":""}>${escapeHTML(v)}</option>`).join("");
  const table=(records)=>`<div class="overflow"><table><thead><tr><th>Session</th><th>Agent / Role</th><th>Tokens</th><th>Cost</th><th>Status</th></tr></thead><tbody>${records.map((s)=>`<tr data-session="${escapeHTML(s.id)}"><td>${escapeHTML(s.task)}<small>${escapeHTML(s.id)}</small></td><td>${escapeHTML(s.agent)}<small>${escapeHTML(s.role)}</small></td><td>${Number(s.tokens).toLocaleString()}</td><td>${cash(s.cost)}</td><td>${pill(s.status)}</td></tr>`).join("")}</tbody></table></div>`;
  const objectiveList=(list)=>list.length?list.map((o)=>`<div class="objective line" data-objective="${escapeHTML(o.id)}"><div class="between"><span><small class="mono">${escapeHTML(o.id)}</small> &nbsp; ${escapeHTML(o.title)}</span>${pill(o.status)}</div><small>${o.tasks.length} tasks · ${state.sessions.filter((s)=>s.objective===o.id).length} sessions</small><div class="progress"><i style="width:${o.tasks.length?100*o.tasks.filter((t)=>t.done).length/o.tasks.length:0}%"></i></div></div>`).join(""):'<p class="muted">No objectives yet.</p>';
  const repos=(ids,allowUnlink=false)=>ids.length?ids.map((id)=>{const r=state.repos.find((r)=>r.id===id);if(!r)return "";return line(`<div><b>${escapeHTML(r.name)}</b><small>${escapeHTML(r.path)}</small></div>`,`${state.projects.filter((p)=>p.repos.includes(id)).length>1?pill("Shared"):""} ${allowUnlink?action("Unlink",`data-unlink="${escapeHTML(id)}"`):""}`)}).join(""):'<p class="muted">No repositories linked.</p>';
  const decisionList=(id?: string)=>state.decisions.filter((d)=>id?d.objective===id:visibleObjectives().some((o)=>o.id===d.objective)).map((d)=>panel(d.name,line(`<small>${escapeHTML(d.id)}</small>`,pill(d.status))+`<p>${escapeHTML(d.reason)}</p>`+(d.status==="Proposed"?`${action("Accept",`data-decision="${d.id}" data-result="Accepted"`)} ${action("Reject",`data-decision="${d.id}" data-result="Rejected"`)}`:""))).join("");
  const projectKnowledge=(p)=>({"Governance":"Human owns direction and knowledge.","Requirements":"Flexible roles, shared repositories, native harness preservation.","Architecture":"Go application, embedded MCP, SQLite.",...p.knowledge});
  const editor=(documents,kind)=>{if(!(nav.docSelected in documents))nav.docSelected=Object.keys(documents)[0];return panel("Knowledge",`<div class="chips">${Object.keys(documents).map((name)=>action(name,`data-doc="${escapeHTML(name)}"`)).join("")}</div><h3>${escapeHTML(nav.docSelected)}</h3><textarea id="knowledge-editor" class="editor">${escapeHTML(documents[nav.docSelected])}</textarea><div class="right">${action("Save knowledge",`data-save-knowledge="${escapeHTML(kind)}"`,true)}</div>`)};

  return {state,nav,getObjective,getProject,visibleObjectives,visibleSessions,tabs,projectOptions,roleOptions,options,table,objectiveList,repos,decisionList,projectKnowledge,editor};
}
export type ViewContext = ReturnType<typeof createViewContext>;
