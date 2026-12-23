import {mountTracer,mountExecutions,unmountTracer} from "../observability/mount";
import {issues,enumLabel} from "../services/work-board";
import {execution} from "../services/issue-runtime";
import {profiles,thread,conversationOf} from "../services/agent-chat";
import type {ConversationSummary} from "../services/chat-history";
import {renderConversationMenu} from "./conversation-actions";
import { mountWork, unmountWork } from "../work/mount";
import { isDailyPage, mountDaily, unmountDaily } from "../daily/mount";
import { renderStatusBar } from "./status-bar";
import type { ViewContext } from "../view-context";
import { escapeHTML } from "./primitives";
import { renderPage } from "../pages";
import { renderDialog } from "./dialog";
import { workspace } from "../pages/knowledge-workspace";
import { knowledgeDisplayName } from "../services/knowledge-source";
import { agentChatAvatar } from "../services/chat-conversation";
import { renderChatAvatar } from "./chat-view";
import { consoles } from "../services/harness-console";
import "./desktop-shell.css";
import "./desktop-pages.css";
const groups = [
 {name:"Home", pages:["Overview","Today","Projects","Context Handoff"]},
 {name:"Work", pages:["Objectives","Workspace","Pull Requests","Playbooks"]},
 {name:"Team", pages:["Team"]},
 {name:"Chat", pages:["Chat"]},
 {name:"Knowledge", pages:["Engineering DNA"]},
 {name:"Insights", pages:["Sessions","Usage & Cost","Execution Tracer","Runtime Control"]},
 {name:"Settings",pages:["Settings"]}
];
const pageLabels:Record<string,string> = {
 Objectives:"Working", Team:"Agents",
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
 Objectives:'<path d="m3 6 2 2 4-4M11 6h10M3 13l2 2 4-4M11 13h10M3 20l2 2 4-4M11 20h10"/>',
 Projects:'<path d="M3 5h7l2 3h9v12H3Z"/>',
 Sessions:'<rect x="9" y="2" width="6" height="6" rx="1"/><rect x="2" y="16" width="6" height="6" rx="1"/><rect x="16" y="16" width="6" height="6" rx="1"/><path d="M12 8v4H5v4m7-4h7v4"/>',
 "Engineering DNA":'<path d="M5 3c0 9 14 9 14 18M19 3c0 9-14 9-14 18M7 6h10M7 18h10"/>',
 "Execution Tracer":'<path d="M3 12h4l3-8 4 16 3-8h4"/>',
 "Usage & Cost":'<path d="M3 3v18h18M7 14l4-4 4 4 6-7M17 7h4v4"/>'
};
function icon(name:string){return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">'+(paths[name]||paths.Chat)+'</svg>'}
// Every top-level destination is accessible from one navigation surface.
const navigationSections = [
 {title:"Workspace", pages:["Overview","Today","Objectives","Backlog","Workspace","Pull Requests"]},
 {title:"People", pages:["Team","Chat"]},
 {title:"Context", pages:["Engineering DNA","Context Handoff","Playbooks"]},
 {title:"Operations", pages:["Sessions","Execution Tracer","Usage & Cost","Runtime Control"]},
 {title:"Manage", pages:["Projects","Settings"]}
];
const navigationLabel=(page:string)=>page==="Engineering DNA"?"Knowledge":pageLabel(page);
function primaryNavigation(page:string,tab:string):string {
 return navigationSections.map(section=>'<div class="primary-nav-group"><div class="primary-nav-heading">'+section.title+'</div>'+
  section.pages.map(name=>{
   const active=name==="Backlog"?page==="Objectives"&&tab==="Backlog":name===page&&!(name==="Objectives"&&tab==="Backlog");
   const action=name==="Backlog"?'data-board-view="Backlog"':'data-page="'+escapeHTML(name)+'"';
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
// A chat turn that waits on the Owner's permission or answer times out if
// nobody sees it, so it shows outside the open conversation too.
export const waitsForOwner=(harness?:string)=>(["CLAUDE","CODEX"] as const).some(n=>(!harness||harness===n)&&consoles[n].running&&consoles[n].blocks.some(b=>(b.kind==="permission"||b.kind==="decision")&&b.status==="pending"));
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
 const conversations=issues().filter(i=>(nav.projectFilter==="all"||i.project===nav.projectFilter)&&execution(i.id));
 const issueLink=(i:typeof conversations[number])=>'<button class="nav chat-person '+(nav.detail==="issue:"+i.id?"active":"")+'" data-issue-chat="'+escapeHTML(i.id)+'" title="'+escapeHTML(i.title)+'">'+'<span style="min-width:0;flex:1;text-align:left;overflow:hidden"><span class="issue-chat-title">'+escapeHTML(i.title)+'</span><small><span class="issue-chat-dot" data-status="'+escapeHTML(i.status)+'"></span>'+escapeHTML(i.issueKey||i.id)+' · '+escapeHTML(enumLabel(i.status))+'</small></span></button>';
 const archivedOpen=Boolean(root.querySelector("details.chat-archived-section[open]"));
 const directAgent=nav.page==="Chat"&&nav.detail.startsWith("agent:")?nav.detail.slice(6):"";
 const agentProfiles=profiles(state);
 // One conversation of an agent. An archived one names its agent, since the
 // single Archived list holds every agent's and the issues that are Done.
 const directRow=(agentId:string,c:ConversationSummary,named:boolean)=>{
  const t=thread(agentId,nav.projectFilter),running=conversationOf(agentId,nav.projectFilter,c.id).running,renaming=t.renaming===c.id&&!c.archived;
  const waiting=running&&waitsForOwner(agentProfiles.find(p=>p.id===agentId)?.harness);
  const agent=named?agentProfiles.find(p=>p.id===agentId)?.name:"";
  const label=renaming?'<input class="conversation-rename" data-conversation-rename="'+escapeHTML(c.id)+'" value="'+escapeHTML(c.title)+'" maxlength="80" aria-label="Conversation title">':'<button type="button" class="conversation-title" data-conversation-select="'+escapeHTML(c.id)+'" data-conversation-agent="'+escapeHTML(agentId)+'" title="'+escapeHTML((agent?agent+" · ":"")+c.title)+'">'+(waiting?'<span class="issue-chat-dot" data-status="WAITING" title="Waiting for your approval"></span>':running?'<span class="issue-chat-dot" data-status="IN_PROGRESS"></span>':"")+'<span class="conversation-label"><span class="conversation-primary">'+escapeHTML(c.title)+'</span>'+(agent?'<small class="conversation-secondary">'+escapeHTML(agent)+'</small>':"")+'</span></button>';
  return '<div class="conversation-row'+(directAgent===agentId&&t.selected===c.id?" active":"")+'">'+label+renderConversationMenu(c.id,c.archived,!running,agentId)+'</div>';
 };
 const nested=(agentId:string)=>'<div class="conversation-list">'+(thread(agentId,nav.projectFilter).list.filter(c=>!c.archived).map(c=>directRow(agentId,c,false)).join("")||'<small class="conversation-empty">No conversations yet</small>')+'</div>';
 const archivedDirect=agentProfiles.flatMap(p=>thread(p.id,nav.projectFilter).list.filter(c=>c.archived).map(c=>directRow(p.id,c,true)));
 const archivedIssues=conversations.filter(i=>i.status==="DONE").map(issueLink);
 const issueSidebar=sidebarHeading("Working conversations")+(conversations.filter(i=>i.status!=="DONE").map(issueLink).join("")||'<small style="margin:8px 10px">No active conversations</small>')+'<details class="chat-archived-section"'+(archivedOpen?" open":"")+'><summary style="cursor:pointer;padding:8px 10px;font-size:12px">Archived'+(archivedDirect.length+archivedIssues.length?" · "+(archivedDirect.length+archivedIssues.length):"")+'</summary>'+(archivedDirect.concat(archivedIssues).join("")||'<small style="margin:8px 10px">No archived conversations</small>')+'</details>';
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
 const contextContent=selectedProject?projectSidebar:group.name==="Chat"?
  sidebarHeading("Direct messages",true)+agentProfiles.map(a=>'<button class="nav chat-person '+(nav.detail==="agent:"+a.id&&!thread(a.id,nav.projectFilter).selected?"active":"")+'" data-agent-chat="'+escapeHTML(a.id)+'">'+renderChatAvatar(agentChatAvatar(a.name,a.harness,undefined,a.id),"chat-avatar")+escapeHTML(a.name)+'</button>'+(directAgent===a.id?nested(a.id):"")).join("")+issueSidebar:
  group.name==="Knowledge"?knowledgeSidebar:"";
 const hasContext=Boolean(selectedProject)||["Chat","Knowledge"].includes(group.name);
 const primaryScroll=root.querySelector<HTMLElement>(".primary-nav-scroll")?.scrollTop??0;
 const shellClass=nav.page==="Chat"?"chat-page":nav.page==="Objectives"?"issues-page":nav.page==="Execution Tracer"||nav.page==="Sessions"?"tracer-page":"";
 const breadcrumb=nav.page==="Chat"?(nav.detail==="agent:group"?"Group":agentProfiles.find(a=>"agent:"+a.id===nav.detail)?.name||"Chat"):group.name==="Team"?teamTab:group.name==="Knowledge"?knowledgeBreadcrumb:pageLabel(nav.page);
 const pageContent=nav.page==="Objectives"?'<div id="work-root"></div>':nav.page==="Execution Tracer"||nav.page==="Sessions"?'<div id="trace-root"></div>':isDailyPage(nav.page)?'<div id="daily-root"></div>':renderPage(ctx);
 const platformShortcut=/Mac|iPhone|iPad/i.test(navigator.platform)?"⌘ K":"Ctrl K";
 const collapseIcon='<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" aria-hidden="true"><rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/></svg>';

 // Keep Wails' drag region and existing quick-action handler. Issue creation stays inside its page.
 root.innerHTML='<div class="native-dragbar antra-titlebar"><button class="native-top-action" type="button" data-quick-actions aria-label="Quick actions" aria-keyshortcuts="Meta+K Control+K" title="Search pages, projects, issues and agents (⌘K / Ctrl+K)">'+icon("Search")+'<span class="native-command-label">Search anything…</span><kbd class="native-command-shortcut">'+platformShortcut+'</kbd></button></div>'+
 '<div class="layout desktop-shell antra-shell"><nav id="primary-navigation" class="app-rail" aria-label="Primary navigation"><div class="primary-nav-header">'+projectAvatar+'<button type="button" class="primary-nav-toggle" aria-controls="primary-navigation" data-tooltip="Expand navigation">'+collapseIcon+'</button></div><div class="primary-nav-scroll">'+primaryNavigation(nav.page,nav.tab)+'</div></nav>'+
 (hasContext?'<aside id="context-sidebar" class="section-sidebar'+(group.name==="Chat"?" chat-context-sidebar":"")+'"><div class="section-heading">'+escapeHTML(contextTitle)+'</div><div class="context-nav-scroll">'+contextContent+'</div></aside>':"")+
 '<main class="'+shellClass+'"><div class="app-breadcrumb">'+escapeHTML(group.name)+'<span>/</span>'+escapeHTML(breadcrumb)+(selectedProject?'<span>/</span>'+escapeHTML(selectedProject.name)+'<span>/</span>'+escapeHTML(settingsTab):"")+(nav.page==="Projects"&&!selectedProject?'<button class="primary" style="margin-left:auto" data-open="project">+ New project</button>':"")+(nativeDesktop?"":'<span class="preview-label">Browser preview · no data</span>')+'</div><div class="page-content">'+pageContent+'</div></main></div>'+renderStatusBar(ctx)+(nav.modal?renderDialog(ctx):"");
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
 }
 if(nav.page==="Execution Tracer") mountTracer(root.querySelector<HTMLElement>("#trace-root")!,nav.detail,Number(nav.tab)||0,nav.projectFilter);
 if(nav.page==="Sessions") mountExecutions(root.querySelector<HTMLElement>("#trace-root")!,nav.projectFilter);
 if(isDailyPage(nav.page)) mountDaily(root.querySelector<HTMLElement>("#daily-root")!,ctx);
 if(nav.page==="Objectives") mountWork(root.querySelector<HTMLElement>("#work-root")!,ctx);
}


