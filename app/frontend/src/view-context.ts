import type { AppState } from "./types";
import { escapeHTML, action, line, pill } from "./components/primitives";
export interface Navigation { page:string; projectFilter:string; detail:string; tab:string; modal:string; roleSelected:string }
export function createNavigation(): Navigation { return {page:"Overview",projectFilter:"all",detail:"",tab:"",modal:"",roleSelected:"Developer"}; }
export function createViewContext(state: AppState, nav: Navigation) {
  const getProject=(id)=>state.projects.find((p)=>p.id===id);
  const tabs=(list)=>`<div class="tabs">${list.map((t)=>`<button data-tab="${escapeHTML(t)}" class="${(nav.tab||list[0])===t?"active":""}">${escapeHTML(t)}</button>`).join("")}</div>`;
  const projectOptions=(value,all=false)=>(all?`<option value="all" ${value==="all"?"selected":""}>All projects</option>`:"")+state.projects.map((p)=>`<option value="${escapeHTML(p.id)}" ${p.id===value?"selected":""}>${escapeHTML(p.name)}</option>`).join("");
  const options=(values,current)=>values.map((v)=>`<option ${v===current?"selected":""}>${escapeHTML(v)}</option>`).join("");
  const repos=(ids,allowUnlink=false)=>ids.length?ids.map((id)=>{const r=state.repos.find((r)=>r.id===id);if(!r)return "";return line(`<div><b>${escapeHTML(r.name)}</b><small>${escapeHTML(r.path)}</small></div>`,`${state.projects.filter((p)=>p.repos.includes(id)).length>1?pill("Shared"):""} ${allowUnlink?action("Unlink",`data-unlink="${escapeHTML(id)}"`):""}`)}).join(""):'<p class="muted">No repositories linked.</p>';

  return {state,nav,getProject,tabs,projectOptions,options,repos};
}
export type ViewContext = ReturnType<typeof createViewContext>;
