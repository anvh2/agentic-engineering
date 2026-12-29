import {issues,enumLabel} from "../services/work-board";
import {execution} from "../services/issue-runtime";
import {profiles,thread,conversationOf,liveIdOf} from "../services/agent-chat";
import type {ConversationSummary} from "../services/chat-history";
import {agentChatAvatar} from "../services/chat-conversation";
import {runningTurns,liveState,pendingBlocks} from "../services/harness-console";
import type {ViewContext} from "../view-context";
import {renderConversationMenu} from "./conversation-actions";
import {renderChatAvatar} from "./chat-view";
import {escapeHTML} from "./primitives";

// A chat turn that waits on the Owner's permission or answer times out if
// nobody sees it, so it shows outside the open conversation too.
// With a live id it asks about that one turn, without it about every running turn.
export const waitsForOwner=(live?:string)=>(live?[liveState(live)]:runningTurns()).some(c=>c!==undefined&&pendingBlocks(c).length>0);

// The search text survives re-renders, which rebuild the sidebar.
let conversationQuery="";
// A search opens the Archived group to show its matches; clearing the search
// returns the group to how the Owner left it.
let archivedBeforeSearch:boolean|undefined;

const heading=(title:string,count?:number)=>'<div class="conversation-group-heading"><span>'+escapeHTML(title)+'</span>'+(count?'<small>'+count+'</small>':"")+'</div>';

// The conversation navigation of the Chat page: Direct messages with each
// agent's conversations, Working issue conversations and one Archived group.
// Rows carry no icon; a dot marks only a running or waiting conversation.
export function renderConversationSidebar(ctx:ViewContext,archivedOpen:boolean):string{
 const {nav,state}=ctx;
 const agentProfiles=profiles(state);
 const directAgent=nav.page==="Chat"&&nav.detail.startsWith("agent:")?nav.detail.slice(6):"";
 const conversations=issues().filter(i=>(nav.projectFilter==="all"||i.project===nav.projectFilter)&&execution(i.id));
 const issueLink=(i:typeof conversations[number])=>'<button class="nav chat-person conversation-issue '+(nav.detail==="issue:"+i.id?"active":"")+'" data-issue-chat="'+escapeHTML(i.id)+'" data-conversation-search-text="'+escapeHTML(i.title+" "+(i.issueKey||i.id))+'" title="'+escapeHTML(i.title)+'"><span class="conversation-label"><span class="issue-chat-title">'+escapeHTML(i.title)+'</span><small><span class="issue-chat-dot" data-status="'+escapeHTML(i.status)+'"></span>'+escapeHTML(i.issueKey||i.id)+' · '+escapeHTML(enumLabel(i.status))+'</small></span></button>';
 // An archived conversation names its agent, since the single Archived
 // group holds every agent's and the issues that are Done.
 const directRow=(agentId:string,c:ConversationSummary,named:boolean)=>{
  const t=thread(agentId,nav.projectFilter),running=conversationOf(agentId,nav.projectFilter,c.id).running,renaming=t.renaming===c.id&&!c.archived;
  const waiting=running&&waitsForOwner(liveIdOf(agentId,nav.projectFilter,c.id));
  const agent=named?agentProfiles.find(p=>p.id===agentId)?.name:"";
  const dot=waiting?'<span class="issue-chat-dot" data-status="WAITING" title="Waiting for your approval"></span>':running?'<span class="issue-chat-dot" data-status="IN_PROGRESS" title="Running"></span>':"";
  const label=renaming?'<input class="conversation-rename" data-conversation-rename="'+escapeHTML(c.id)+'" value="'+escapeHTML(c.title)+'" maxlength="80" aria-label="Conversation title">':'<button type="button" class="conversation-title" data-conversation-select="'+escapeHTML(c.id)+'" data-conversation-agent="'+escapeHTML(agentId)+'" title="'+escapeHTML((agent?agent+" · ":"")+c.title)+'">'+dot+'<span class="conversation-label"><span class="conversation-primary">'+escapeHTML(c.title)+'</span>'+(agent?'<small class="conversation-secondary">'+escapeHTML(agent)+'</small>':"")+'</span></button>';
  return '<div class="conversation-row'+(directAgent===agentId&&t.selected===c.id?" active":"")+'" data-conversation-search-text="'+escapeHTML((agent?agent+" ":"")+c.title)+'">'+label+renderConversationMenu(c.id,c.archived,!running,agentId)+'</div>';
 };
 // Every agent's list is in the page so a search can show its matches; only
 // the open agent's list shows otherwise.
 const nested=(agentId:string)=>'<div class="conversation-list" data-conversation-list-for="'+escapeHTML(agentId)+'"'+(directAgent===agentId?' data-expanded':' hidden')+'>'+(thread(agentId,nav.projectFilter).list.filter(c=>!c.archived).map(c=>directRow(agentId,c,false)).join("")||'<small class="conversation-empty">No conversations yet</small>')+'</div>';
 const agents=agentProfiles.map(a=>'<button class="nav chat-person '+(nav.detail==="agent:"+a.id&&!thread(a.id,nav.projectFilter).selected?"active":"")+'" data-agent-chat="'+escapeHTML(a.id)+'" data-conversation-search-text="'+escapeHTML(a.name)+'">'+renderChatAvatar(agentChatAvatar(a.name,a.harness,undefined,a.id),"chat-avatar")+'<span class="conversation-agent-name">'+escapeHTML(a.name)+'</span></button>'+nested(a.id)).join("");
 const working=conversations.filter(i=>i.status!=="DONE").map(issueLink);
 const archived=agentProfiles.flatMap(p=>thread(p.id,nav.projectFilter).list.filter(c=>c.archived).map(c=>directRow(p.id,c,true))).concat(conversations.filter(i=>i.status==="DONE").map(issueLink));
 const search='<div class="conversation-search"><input type="search" data-conversation-search placeholder="Search conversations" aria-label="Search conversations" autocomplete="off" spellcheck="false" value="'+escapeHTML(conversationQuery)+'"></div>';
 return search+
  '<section class="conversation-group" data-conversation-group="direct" aria-label="Direct messages">'+heading("Direct messages")+agents+'</section>'+
  '<section class="conversation-group" data-conversation-group="working" aria-label="Working conversations">'+heading("Working",working.length)+(working.join("")||'<small class="conversation-empty">No active conversations</small>')+'</section>'+
  '<details class="conversation-group chat-archived-section" data-conversation-group="archived"'+(archivedOpen?" open":"")+'><summary class="conversation-group-heading"><span>Archived</span>'+(archived.length?'<small>'+archived.length+'</small>':"")+'</summary>'+(archived.join("")||'<small class="conversation-empty">No archived conversations</small>')+'</details>'+
  '<small class="conversation-empty conversation-search-empty" role="status" hidden>No matching conversations</small>';
}

// Filters the rendered rows in place; it never loads or changes a
// conversation, and a cleared search restores the normal view.
export function applyConversationSearch(sidebar:ParentNode){
 const query=conversationQuery.trim().toLowerCase();
 const archived=sidebar.querySelector<HTMLDetailsElement>('details[data-conversation-group="archived"]');
 if(archived&&query&&archivedBeforeSearch===undefined)archivedBeforeSearch=archived.open;
 if(archived&&!query&&archivedBeforeSearch!==undefined){archived.open=archivedBeforeSearch;archivedBeforeSearch=undefined;}
 const matches=(el:Element)=>!query||(el.getAttribute("data-conversation-search-text")||"").toLowerCase().includes(query);
 let shown=0;
 sidebar.querySelectorAll<HTMLElement>(".conversation-row,[data-issue-chat]").forEach(row=>{const ok=matches(row);row.hidden=!ok;if(ok)shown++;});
 sidebar.querySelectorAll<HTMLElement>("[data-conversation-list-for]").forEach(list=>{
  const agent=list.previousElementSibling as HTMLElement|null;
  const rows=list.querySelectorAll(".conversation-row:not([hidden])").length;
  const named=agent?matches(agent):false;
  if(agent)agent.hidden=Boolean(query)&&!named&&!rows;
  if(agent&&!agent.hidden&&query)shown++;
  list.hidden=query?!rows:!list.hasAttribute("data-expanded");
  list.querySelectorAll<HTMLElement>(".conversation-empty").forEach(e=>{e.hidden=Boolean(query);});
 });
 sidebar.querySelectorAll<HTMLElement>(".conversation-group>.conversation-empty").forEach(e=>{e.hidden=Boolean(query);});
 sidebar.querySelectorAll<HTMLElement>("[data-conversation-group]").forEach(group=>{
  const visible=group.querySelectorAll(".conversation-row:not([hidden]),[data-issue-chat]:not([hidden]),[data-agent-chat]:not([hidden])").length;
  group.hidden=Boolean(query)&&!visible;
  if(query&&visible&&group instanceof HTMLDetailsElement)group.open=true;
 });
 const empty=sidebar.querySelector<HTMLElement>(".conversation-search-empty");
 if(empty)empty.hidden=!query||shown>0;
}

export function installConversationSearch(sidebar:HTMLElement){
 const input=sidebar.querySelector<HTMLInputElement>("[data-conversation-search]");
 if(!input)return;
 input.addEventListener("input",()=>{conversationQuery=input.value;applyConversationSearch(sidebar);});
 input.addEventListener("keydown",event=>{if(event.key==="Escape"&&input.value){event.preventDefault();event.stopPropagation();input.value="";conversationQuery="";applyConversationSearch(sidebar);}});
 applyConversationSearch(sidebar);
}
