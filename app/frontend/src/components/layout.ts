import {mountTracer,mountExecutions,unmountTracer} from "../observability/mount";
import {profiles} from "../services/agent-chat";
import {renderConversationSidebar,installConversationSearch,waitsForOwner} from "./conversation-sidebar";
import { mountWork, unmountWork } from "../work/mount";
import { isDailyPage, mountDaily, mountOverviewAttention, unmountDaily } from "../daily/mount";
import { renderWorkingHeader, workingView } from "./working-header";
import { renderObjectives } from "../pages/objectives";
import { issues } from "../services/work-board";
import { renderStatusBar } from "./status-bar";
import type { ViewContext } from "../view-context";
import { escapeHTML } from "./primitives";
import { renderPage } from "../pages";
import { renderDialog } from "./dialog";
import { workspace } from "../pages/knowledge-workspace";
import { knowledgeDisplayName } from "../services/knowledge-source";
import "./desktop-shell.css";
import "./desktop-pages.css";
import "./chat.css";
const groups = [
 {name:"Home", pages:["Overview","Projects"]},
 {name:"Work", pages:["Working","Workspace","Pull Requests"]},
 {name:"Team", pages:["Team"]},
 {name:"Chat", pages:["Chat"]},
 {name:"Knowledge", pages:["Engineering DNA"]},
 {name:"Documents", pages:["Documents"]},
 {name:"Insights", pages:["Sessions","Usage & Cost","Execution Tracer"]},
 {name:"Settings",pages:["Settings"]}
];
const pageLabels:Record<string,string> = {
 Team:"Agents",
 "Engineering DNA":"Engineering DNA & skills", Sessions:"Executions", "Execution Tracer":"Tracer"
};
function pageLabel(name:string){return pageLabels[name]||name;}
const settingsPath='<path d="M12 2h1l1 3 2 1 3-1 2 3-2 2v3l2 2-2 3-3-1-2 1-1 3h-3l-1-3-2-1-3 1-2-3 2-2v-3L2 8l2-3 3 1 2-1 1-3z"/><circle cx="12" cy="12" r="3"/>';
const paths:Record<string,string> = {
 "Workspace":'<path d="M3 6h7l2 3h9v11H3zM8 13l-2 2 2 2m8-4 2 2-2 2"/>',
 "Context Handoff":'<path d="M5 3h11l3 3v15H5zM15 3v4h4M8 11h8m-8 4h8"/>',
 Search:'<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 5 5"/>',
 Today:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9h18M8 2v4m8-4v4m-9 8h4m-4 3h10"/>',
 "Runtime Control":'<path d="M12 22s8-4 8-11V5l-8-3-8 3v6c0 7 8 11 8 11zM7 12h3l2-4 2 8 2-4h2"/>',
 "Pull Requests":'<circle cx="6" cy="5" r="2"/><circle cx="6" cy="19" r="2"/><circle cx="18" cy="19" r="2"/><path d="M6 7v10M18 17V9a4 4 0 0 0-4-4h-3m0 0 3-3m-3 3 3 3"/>',
 Playbooks:'<rect x="4" y="4" width="16" height="16" rx="2"/><path d="M9 4v16m4-11h3m-3 4h3m-3 4h3"/>',
 Harnesses:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 9 3 3-3 3m6 0h4"/>',
 Roles:'<path d="M12 22s8-4 8-11V5l-8-3-8 3v6c0 7 8 11 8 11zM9 12l2 2 4-4"/>',
 Agents:'<path d="M12 8V4H8M2 14h2m16 0h2M9 13v2m6-2v2"/><rect x="4" y="8" width="16" height="12" rx="2"/>',
 Backlog:'<path d="M4 4h16l2 10v6H2v-6zM2 14h6l2 3h4l2-3h6"/>',
 Home:'<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/>',
 Knowledge:'<path d="M12 5v16M3 4h5a4 4 0 0 1 4 3 4 4 0 0 1 4-3h5v15h-5a4 4 0 0 0-4 2 4 4 0 0 0-4-2H3Z"/>',
 Insights:'<path d="M3 12h4l3-8 4 16 3-8h4"/>',
 Work:'<rect x="3" y="5" width="18" height="15" rx="2"/><path d="M8 5V3h8v2M3 11h18"/>',
 Team:'<circle cx="9" cy="8" r="3"/><path d="M3 20v-2a6 6 0 0 1 12 0v2M16 5a3 3 0 0 1 0 6m3 9v-2a5 5 0 0 0-3-5"/>',
 Chat:'<path d="M21 11a8 8 0 0 1-8 8H8l-5 3 1-6a8 8 0 0 1 7-13h2a8 8 0 0 1 8 8Z"/>',
 Settings:settingsPath,
 Overview:'<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/>',
 Working:'<path d="m3 6 2 2 4-4M11 6h10M3 13l2 2 4-4M11 13h10M3 20l2 2 4-4M11 20h10"/>',
 Projects:'<path d="M3 5h7l2 3h9v12H3Z"/>',
 Sessions:'<rect x="9" y="2" width="6" height="6" rx="1"/><rect x="2" y="16" width="6" height="6" rx="1"/><rect x="16" y="16" width="6" height="6" rx="1"/><path d="M12 8v4H5v4m7-4h7v4"/>',
 "Engineering DNA":'<path d="M12 5v16M3 4h5a4 4 0 0 1 4 3 4 4 0 0 1 4-3h5v15h-5a4 4 0 0 0-4 2 4 4 0 0 0-4-2H3Z"/>',
 Documents:'<path d="M5 3h11l3 3v15H5zM15 3v4h4M8 11h8m-8 4h8"/>',
 "Execution Tracer":'<path d="M3 12h4l3-8 4 16 3-8h4"/>',
 "Usage & Cost":'<path d="M3 3v18h18M7 14l4-4 4 4 6-7M17 7h4v4"/>'
};
function icon(name:string){return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">'+(paths[name]||paths.Chat)+'</svg>'}
// Every top-level destination is accessible from one navigation surface.
const navigationSections = [
 {title:"Workspace", pages:["Overview","Working","Workspace","Pull Requests"]},
 {title:"People", pages:["Team","Chat"]},
 {title:"Context", pages:["Engineering DNA","Documents"]},
 {title:"Operations", pages:["Sessions","Execution Tracer","Usage & Cost"]},
 {title:"Manage", pages:["Projects","Settings"]}
];
const navigationLabel=(page:string)=>page==="Engineering DNA"?"Knowledge":pageLabel(page);
// The breadcrumb names the navigation section and page the Owner clicked,
// then any nested resource; a page named like its section is shown once.
export function breadcrumbTrail(page:string,nested:string[]=[]):string[]{
 const section=navigationSections.find(s=>s.pages.includes(page))?.title;
 const trail=[section,navigationLabel(page),...nested].filter((part):part is string=>Boolean(part));
 return trail.filter((part,i)=>part!==trail[i-1]);
}
// Working shows an issue on its own; otherwise one of its views under their
// shared header. A new issue is written over the view it was started from.
function renderWorking(ctx:ViewContext):string{
 const {nav}=ctx,root='<div id="work-root"></div>';
 if(issues().some(i=>i.id===nav.detail&&i.project===nav.projectFilter))return root;
 const view=workingView(nav.tab),header=renderWorkingHeader(view,view==="Objectives"?ctx.state.projects.length>0:Boolean(ctx.getProject(nav.projectFilter)));
 return header+(view==="Objectives"?renderObjectives(ctx)+(nav.detail?root:""):root);
}
function primaryNavigation(page:string):string {
 return navigationSections.map(section=>'<div class="primary-nav-group"><div class="primary-nav-heading">'+section.title+'</div>'+
  section.pages.map(name=>{
   const active=name===page;
   const action='data-page="'+escapeHTML(name)+'"';
   const label=navigationLabel(name);
   return '<button type="button" class="rail-item'+(active?' active':'')+'" '+action+' aria-label="'+escapeHTML(label)+'" data-tooltip="'+escapeHTML(label)+'" aria-current="'+(active?"page":"false")+'">'+icon(name)+'<span class="rail-label">'+escapeHTML(label)+'</span>'+(name==="Chat"&&waitsForOwner()?'<span class="rail-waiting" role="status">Needs your approval</span>':'')+'</button>';
  }).join("")+'</div>').join("");
}
function sidebarHeading(title:string,first=false){
 return '<small style="display:block;opacity:.65;margin:'+(first?14:20)+'px 10px 6px">'+escapeHTML(title)+'</small>';
}
let sidebarCollapsed = false;
let primaryCollapsed: boolean | undefined;
let sidebarWidth: number | undefined;
let primaryWidth: number | undefined;
let membersWidth: number | undefined;
// The Session Monitor beside a conversation can be widened to read long
// session IDs and usage rows; the width holds across conversations.
function installMembersResize(panel:HTMLElement){
 const layout=panel.closest<HTMLElement>(".chat-members-layout");
 if(!layout)return;
 const handle=document.createElement("div");
 handle.className="members-resize-handle";
 handle.tabIndex=0;
 handle.setAttribute("role","separator");
 handle.setAttribute("aria-label","Resize session monitor");
 handle.setAttribute("aria-orientation","vertical");
 handle.setAttribute("aria-controls",panel.id);
 const min=240,max=()=>Math.max(min,Math.min(640,layout.clientWidth-360));
 const setWidth=(width:number)=>{
  membersWidth=Math.round(Math.max(min,Math.min(max(),width)));
  layout.style.setProperty("--members-width",membersWidth+"px");
  handle.setAttribute("aria-valuenow",String(membersWidth));
 };
 handle.setAttribute("aria-valuemin",String(min));
 handle.setAttribute("aria-valuemax","640");
 // A render re-applies the chosen width as is; CSS bounds it on a narrow
 // window without overwriting the choice.
 if(membersWidth!==undefined){layout.style.setProperty("--members-width",membersWidth+"px");handle.setAttribute("aria-valuenow",String(membersWidth));}
 else handle.setAttribute("aria-valuenow","300");
 panel.before(handle);
 const sync=()=>{handle.hidden=panel.hidden;};
 new MutationObserver(sync).observe(panel,{attributes:true,attributeFilter:["hidden"]});
 sync();
 handle.addEventListener("pointerdown",event=>{
  if(event.button!==0)return;
  event.preventDefault();
  handle.setPointerCapture(event.pointerId);
  const startX=event.clientX,startWidth=panel.getBoundingClientRect().width;
  const move=(e:PointerEvent)=>setWidth(startWidth-(e.clientX-startX));
  const finish=()=>{handle.removeEventListener("pointermove",move);handle.removeEventListener("lostpointercapture",finish);};
  handle.addEventListener("pointermove",move);
  handle.addEventListener("lostpointercapture",finish);
 });
 handle.addEventListener("keydown",event=>{
  if(event.key!=="ArrowLeft"&&event.key!=="ArrowRight")return;
  event.preventDefault();
  setWidth((membersWidth??(panel.getBoundingClientRect().width||300))+(event.key==="ArrowLeft"?12:-12));
 });
 handle.addEventListener("dblclick",()=>{membersWidth=undefined;layout.style.removeProperty("--members-width");handle.setAttribute("aria-valuenow","300");});
}
// One floating label for icon-only navigation. It lives outside the
// re-rendered root so a render never leaves a stale tooltip behind.
let tooltipInstalled=false;
function installNavigationTooltips(root:HTMLElement){
 if(tooltipInstalled)return;
 tooltipInstalled=true;
 const tip=document.createElement("div");
 tip.className="shell-tooltip";
 tip.setAttribute("role","tooltip");
 tip.hidden=true;
 document.body.append(tip);
 const target=(node:EventTarget|null)=>node instanceof Element?node.closest<HTMLElement>(".primary-nav-collapsed [data-tooltip]"):null;
 const show=(el:HTMLElement)=>{
  const box=el.getBoundingClientRect();
  tip.textContent=el.dataset.tooltip||"";
  tip.style.top=Math.round(box.top+box.height/2)+"px";
  tip.style.left=Math.round(box.right+8)+"px";
  tip.hidden=false;
 };
 const hide=()=>{tip.hidden=true;};
 root.addEventListener("pointerover",e=>{const el=target(e.target);if(el)show(el);else hide();});
 root.addEventListener("pointerleave",hide);
 root.addEventListener("focusin",e=>{const el=target(e.target);if(el)show(el);else hide();});
 root.addEventListener("focusout",hide);
 root.addEventListener("click",hide);
}
export {waitsForOwner};
// A card that arrives while the Owner is on another page shows on the Chat
// rail item at once, without re-rendering the page they are working in.
export function syncOwnerAttention(root:ParentNode){
 const item=root.querySelector<HTMLElement>('.rail-item[aria-label="Chat"]');
 if(!item)return;
 const badge=item.querySelector(".rail-waiting"),waiting=waitsForOwner();
 if(waiting&&!badge)item.insertAdjacentHTML("beforeend",'<span class="rail-waiting" role="status">Needs your approval</span>');
 else if(!waiting&&badge)badge.remove();
}
export function renderLayout(root:HTMLElement,ctx:ViewContext){
 const {nav,state,getProject}=ctx;
 const project=nav.projectFilter==="all"?undefined:getProject(nav.projectFilter);
 const initial=project?Array.from(project.name.trim())[0]?.toUpperCase()||"?":"";
 const avatarTitle=escapeHTML(project?.name||"All projects");
 const projectAvatar='<details class="project-switcher"><summary class="rail-logo" aria-label="Switch project: '+avatarTitle+'" title="'+avatarTitle+'"><span class="project-switcher-icon">'+(project?escapeHTML(initial):icon("Projects"))+'</span><span class="project-switcher-name">'+avatarTitle+'</span><span class="project-switcher-chevron" aria-hidden="true">⌄</span></summary><div class="project-menu"><small>Projects</small>'+[{id:"all",name:"All projects"},...state.projects].map(p=>'<div style="display:flex;align-items:center"><button style="flex:1" class="project-option" data-switch-project="'+escapeHTML(p.id)+'"><span class="project-initial">'+(p.id==="all"?icon("Projects"):escapeHTML(Array.from(p.name.trim())[0]?.toUpperCase()||"?"))+'</span><span>'+escapeHTML(p.name)+'</span>'+(p.id===nav.projectFilter?'<span class="project-check">✓</span>':'')+'</button>'+(p.id==='all'?'':'<button title="Project settings" aria-label="Project settings" data-project-settings="'+escapeHTML(p.id)+'">…</button>')+'</div>').join("")+'<div class="project-menu-divider"></div><button class="project-option" data-open="project">+ Create project</button></div></details>';
 const group=groups.find(g=>g.pages.includes(nav.page))||groups[0];
 const selectedProject=nav.page==="Projects"?getProject(nav.detail):undefined;
 const settingsTab=nav.tab||"General";
 const settingLink=(name:string)=>'<button class="nav '+(settingsTab===name?'active':'')+'" data-project-setting-tab="'+name+'">'+name+'</button>';
 const projectSidebar=selectedProject?'<button class="nav" data-back>‹ All projects</button><div style="padding:16px 10px;font-weight:600">'+escapeHTML(selectedProject.name)+'</div><small style="margin:12px 10px 6px">Project</small>'+["General","Profile","Repositories"].map(settingLink).join("")+'<small style="margin:20px 10px 6px">Execution</small>'+["Tools","Environments","Context preview"].map(settingLink).join(""):"";
 const pack=state.knowledgePack;
 const knowledgeTab=nav.tab||"Overview";
 const knowledgeLink=(label:string,key=label,count="")=>'<button class="nav '+(knowledgeTab===key?'active':'')+'" data-tab="'+escapeHTML(key)+'"><span style="flex:1">'+escapeHTML(label)+'</span>'+(count?'<small>'+escapeHTML(count)+'</small>':'')+'</button>';
 const doc=pack?.entries.find(e=>e.id===workspace.active);
 const category=pack?.groups?.find(g=>knowledgeTab==="Group:"+g.id);
 const knowledgeBreadcrumb=doc?knowledgeDisplayName(doc):category?.title||knowledgeTab;
 const archivedOpen=Boolean(root.querySelector("details.chat-archived-section[open]"));
 const previousMembers=root.querySelector<HTMLElement>("[data-member-scope]");
 const previousScope=previousMembers?.dataset.memberScope;
 const monitorOpen=Boolean(previousMembers&&!previousMembers.hidden);
 const openMembers=new Set(Array.from(previousMembers?.querySelectorAll<HTMLDetailsElement>("details[open][data-member-key]")??[]).map(d=>d.dataset.memberKey));
 const openTurns=new Set(Array.from(previousMembers?.querySelectorAll<HTMLDetailsElement>("details[open][data-member-turn]")??[]).map(d=>d.dataset.memberTurn));
 const teamTab=nav.tab==="Roles"||nav.tab==="Harnesses"?nav.tab:"Agents";
 const knowledgeSidebar='<small style="display:block;opacity:.65;margin:14px 10px 6px">Library</small>'+
 knowledgeLink("Overview")+knowledgeLink("All documents","All documents",String(pack?.entries.length||""))+knowledgeLink("Global documents","Global documents",String(Object.keys(ctx.state.knowledge).length||""))+
 '<small style="display:block;opacity:.65;margin:20px 10px 6px">Groups</small>'+
 (pack?.groups||[]).map(g=>knowledgeLink(g.title,"Group:"+g.id,String(pack!.entries.filter(e=>e.group===g.id).length))).join("")+
 '<small style="display:block;opacity:.65;margin:20px 10px 6px">Management</small>'+
 knowledgeLink("Sources")+knowledgeLink("Import / Export");
 unmountDaily();
 unmountWork();
 unmountTracer();
 const nativeDesktop = Boolean((window as unknown as {go?: {cmd?: {IssueRuntime?: unknown}}}).go?.cmd?.IssueRuntime);
 // Context navigation is intentionally reserved for pages with nested resources.
 const contextTitle=selectedProject?"Project settings":group.name==="Chat"?"Conversations":group.name==="Team"?"Team":"Knowledge";
 const contextContent=selectedProject?projectSidebar:group.name==="Chat"?renderConversationSidebar(ctx,archivedOpen):group.name==="Knowledge"?knowledgeSidebar:"";
 const hasContext=Boolean(selectedProject)||["Chat","Knowledge"].includes(group.name);
 const primaryScroll=root.querySelector<HTMLElement>(".primary-nav-scroll")?.scrollTop??0;
 const shellClass=nav.page==="Chat"?"chat-page":nav.page==="Working"?"issues-page":nav.page==="Execution Tracer"||nav.page==="Sessions"?"tracer-page":"";
 const nested=nav.page==="Chat"?[nav.detail==="agent:group"?"Group":profiles(state).find(a=>"agent:"+a.id===nav.detail)?.name||""]:group.name==="Team"?[teamTab]:group.name==="Knowledge"?[knowledgeBreadcrumb]:selectedProject?[selectedProject.name,settingsTab]:[];
 const breadcrumb=breadcrumbTrail(nav.page,nested).map(escapeHTML).join('<span>/</span>');
 const pageContent=nav.page==="Working"?renderWorking(ctx):nav.page==="Execution Tracer"||nav.page==="Sessions"?'<div id="trace-root"></div>':isDailyPage(nav.page)?'<div id="daily-root"></div>':renderPage(ctx);
 const platformShortcut=/Mac|iPhone|iPad/i.test(navigator.platform)?"⌘ K":"Ctrl K";
 const collapseIcon='<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" aria-hidden="true"><rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/></svg>';

 const activeSearch=document.activeElement instanceof HTMLInputElement&&document.activeElement.matches("[data-conversation-search]")?[document.activeElement.selectionStart,document.activeElement.selectionEnd]:null;
 // Keep Wails' drag region and existing quick-action handler. Issue creation stays inside its page.
 root.innerHTML='<div class="native-dragbar antra-titlebar"><button class="native-top-action" type="button" data-quick-actions aria-label="Quick actions" aria-keyshortcuts="Meta+K Control+K" title="Search pages, projects, issues and agents (⌘K / Ctrl+K)">'+icon("Search")+'<span class="native-command-label">Search anything…</span><kbd class="native-command-shortcut">'+platformShortcut+'</kbd></button></div>'+
 '<div class="layout desktop-shell antra-shell"><nav id="primary-navigation" class="app-rail" aria-label="Primary navigation"><div class="primary-nav-header">'+projectAvatar+'<button type="button" class="primary-nav-toggle" aria-controls="primary-navigation" data-tooltip="Expand navigation">'+collapseIcon+'</button></div><div class="primary-nav-scroll">'+primaryNavigation(nav.page)+'</div></nav>'+
 (hasContext?'<aside id="context-sidebar" class="section-sidebar'+(group.name==="Chat"?" chat-context-sidebar":"")+'"><div class="section-heading">'+escapeHTML(contextTitle)+'</div><div class="context-nav-scroll">'+contextContent+'</div></aside>':"")+
 '<main class="'+shellClass+'"><div class="app-breadcrumb">'+breadcrumb+(nav.page==="Projects"&&!selectedProject?'<button class="primary" style="margin-left:auto" data-open="project">+ New project</button>':"")+(nativeDesktop?"":'<span class="preview-label">Browser preview · no data</span>')+'</div><div class="page-content">'+pageContent+'</div></main></div>'+renderStatusBar(ctx)+(nav.modal?renderDialog(ctx):"");
 const shell=root.querySelector<HTMLElement>(".desktop-shell")!;
 const rail=shell.querySelector<HTMLElement>(".app-rail")!;
 const primaryToggle=root.querySelector<HTMLButtonElement>(".primary-nav-toggle")!;
 const primaryScrollElement=rail.querySelector<HTMLElement>(".primary-nav-scroll")!;
 primaryScrollElement.scrollTop=primaryScroll;
 if(primaryCollapsed===undefined)primaryCollapsed=window.innerWidth<900;
 const applyPrimary=()=>{
  shell.classList.toggle("primary-nav-collapsed",Boolean(primaryCollapsed));
  primaryToggle.setAttribute("aria-expanded",String(!primaryCollapsed));
  const toggleLabel=primaryCollapsed?"Expand navigation":"Collapse navigation";
  primaryToggle.dataset.tooltip=toggleLabel;
  primaryToggle.title=primaryCollapsed?"":toggleLabel;
  primaryToggle.setAttribute("aria-label",toggleLabel);
 };
 primaryToggle.addEventListener("click",()=>{primaryCollapsed=!primaryCollapsed;applyPrimary();});
 applyPrimary();
 installNavigationTooltips(root);
 // The expanded primary navigation can be widened for long project names.
 const primaryHandle=document.createElement("div");
 primaryHandle.className="primary-resize-handle";
 primaryHandle.tabIndex=0;
 primaryHandle.setAttribute("role","separator");
 primaryHandle.setAttribute("aria-label","Resize navigation");
 primaryHandle.setAttribute("aria-orientation","vertical");
 primaryHandle.setAttribute("aria-valuemin","168");
 primaryHandle.setAttribute("aria-valuemax","300");
 const setPrimaryWidth=(width:number)=>{
  primaryWidth=Math.round(Math.max(168,Math.min(300,width)));
  shell.style.setProperty("--primary-nav-user-size",primaryWidth+"px");
  primaryHandle.setAttribute("aria-valuenow",String(primaryWidth));
 };
 if(primaryWidth!==undefined)setPrimaryWidth(primaryWidth);
 rail.append(primaryHandle);
 primaryHandle.addEventListener("pointerdown",event=>{
  if(event.button!==0||primaryCollapsed)return;
  event.preventDefault();
  primaryHandle.setPointerCapture(event.pointerId);
  const startX=event.clientX,startWidth=rail.getBoundingClientRect().width;
  const move=(e:PointerEvent)=>setPrimaryWidth(startWidth+e.clientX-startX);
  const finish=()=>{primaryHandle.removeEventListener("pointermove",move);primaryHandle.removeEventListener("lostpointercapture",finish);};
  primaryHandle.addEventListener("pointermove",move);
  primaryHandle.addEventListener("lostpointercapture",finish);
 });
 primaryHandle.addEventListener("keydown",event=>{
  if(primaryCollapsed||(event.key!=="ArrowLeft"&&event.key!=="ArrowRight"))return;
  event.preventDefault();
  setPrimaryWidth(rail.getBoundingClientRect().width+(event.key==="ArrowRight"?12:-12));
 });
 primaryHandle.addEventListener("dblclick",()=>{primaryWidth=undefined;shell.style.removeProperty("--primary-nav-user-size");});
 const sidebar=shell.querySelector<HTMLElement>(".section-sidebar");
 if(sidebar){
  const toggle=document.createElement("button");
  toggle.type="button";
  toggle.className="sidebar-toggle";
  toggle.setAttribute("aria-controls",sidebar.id);
  toggle.innerHTML=collapseIcon;
  const heading=sidebar.querySelector<HTMLElement>(".section-heading")!;
  const main=shell.querySelector<HTMLElement>("main")!;
  const applySidebar=()=>{
   shell.classList.toggle("sidebar-collapsed",sidebarCollapsed);
   sidebar.hidden=sidebarCollapsed;
   if(sidebarCollapsed)main.prepend(toggle);else heading.append(toggle);
   toggle.setAttribute("aria-expanded",String(!sidebarCollapsed));
   toggle.title=sidebarCollapsed?"Expand context sidebar":"Collapse context sidebar";
   toggle.setAttribute("aria-label",toggle.title);
  };
  toggle.addEventListener("click",()=>{sidebarCollapsed=!sidebarCollapsed;applySidebar();});
  applySidebar();
  const resizeHandle=document.createElement("div");
  resizeHandle.className="sidebar-resize-handle";
  resizeHandle.tabIndex=0;
  resizeHandle.setAttribute("role","separator");
  resizeHandle.setAttribute("aria-label","Resize context sidebar");
  resizeHandle.setAttribute("aria-orientation","vertical");
  const maxWidth=()=>Math.max(150,Math.min(360,shell.clientWidth-rail.clientWidth-420));
  const setWidth=(width:number)=>{
   sidebarWidth=Math.round(Math.max(150,Math.min(maxWidth(),width)));
   shell.style.setProperty("--sidebar-user-width",sidebarWidth+"px");
   resizeHandle.setAttribute("aria-valuenow",String(sidebarWidth));
   resizeHandle.setAttribute("aria-valuemin","150");
   resizeHandle.setAttribute("aria-valuemax",String(maxWidth()));
  };
  if(sidebarWidth!==undefined)setWidth(sidebarWidth);
  else {
   resizeHandle.setAttribute("aria-valuenow",String(Math.round(sidebar.getBoundingClientRect().width)||194));
   resizeHandle.setAttribute("aria-valuemin","150");
   resizeHandle.setAttribute("aria-valuemax",String(maxWidth()));
  }
  sidebar.append(resizeHandle);
  resizeHandle.addEventListener("pointerdown",event=>{
   if(event.button!==0)return;
   event.preventDefault();
   resizeHandle.setPointerCapture(event.pointerId);
   const startX=event.clientX,startWidth=sidebar.getBoundingClientRect().width;
   const move=(e:PointerEvent)=>setWidth(startWidth+e.clientX-startX);
   const finish=()=>{resizeHandle.removeEventListener("pointermove",move);resizeHandle.removeEventListener("lostpointercapture",finish);};
   resizeHandle.addEventListener("pointermove",move);
   resizeHandle.addEventListener("lostpointercapture",finish);
  });
  resizeHandle.addEventListener("keydown",event=>{
   if(event.key!=="ArrowLeft"&&event.key!=="ArrowRight")return;
   event.preventDefault();
   setWidth(sidebar.getBoundingClientRect().width+(event.key==="ArrowRight"?12:-12));
  });
  resizeHandle.addEventListener("dblclick",()=>{sidebarWidth=undefined;shell.style.removeProperty("--sidebar-user-width");resizeHandle.setAttribute("aria-valuenow",String(Math.round(sidebar.getBoundingClientRect().width)));});
 }
 const chatSidebar=shell.querySelector<HTMLElement>(".chat-context-sidebar");
 if(chatSidebar){
  installConversationSearch(chatSidebar);
  const search=chatSidebar.querySelector<HTMLInputElement>("[data-conversation-search]");
  if(search&&activeSearch){search.focus({preventScroll:true});search.setSelectionRange(activeSearch[0],activeSearch[1]);}
 }
 const memberPanel=root.querySelector<HTMLElement>("[data-member-scope]");
 const memberToggle=root.querySelector<HTMLButtonElement>("[data-toggle-chat-members]");
 if(memberPanel&&memberToggle){
  const toggleHome=memberToggle.parentElement!;
  const panelHeader=document.createElement("div");
  panelHeader.className="chat-members-heading";
  panelHeader.textContent="Members";
  const existingHeading=memberPanel.querySelector("h3");
  if(existingHeading){panelHeader.textContent=existingHeading.textContent;existingHeading.remove();}
  memberPanel.prepend(panelHeader);
  const setOpen=(open:boolean)=>{memberPanel.hidden=!open;memberToggle.setAttribute("aria-expanded",String(open));memberToggle.title=open?"Collapse members":"Expand members";memberToggle.setAttribute("aria-label",memberToggle.title);if(open){panelHeader.prepend(memberToggle);}else{toggleHome.append(memberToggle);}};
  const sameScope=previousScope===memberPanel.dataset.memberScope;
  setOpen(sameScope?monitorOpen:true);
  if(sameScope){memberPanel.querySelectorAll<HTMLDetailsElement>("details[data-member-key]").forEach(d=>{d.open=openMembers.has(d.dataset.memberKey)});memberPanel.querySelectorAll<HTMLDetailsElement>("details[data-member-turn]").forEach(d=>{d.open=openTurns.has(d.dataset.memberTurn)});}
  memberToggle.addEventListener("click",()=>setOpen(memberPanel.hidden));
  installMembersResize(memberPanel);
 }
 if(nav.page==="Execution Tracer") mountTracer(root.querySelector<HTMLElement>("#trace-root")!,nav.detail,Number(nav.tab)||0,nav.projectFilter);
 if(nav.page==="Sessions") mountExecutions(root.querySelector<HTMLElement>("#trace-root")!,nav.projectFilter);
 const attention=root.querySelector<HTMLElement>("#overview-attention-root");
 if(nav.page==="Overview"&&attention) mountOverviewAttention(attention,ctx);
 if(isDailyPage(nav.page)) mountDaily(root.querySelector<HTMLElement>("#daily-root")!,ctx);
 const work=root.querySelector<HTMLElement>("#work-root");
 if(work) mountWork(work,ctx);
}


