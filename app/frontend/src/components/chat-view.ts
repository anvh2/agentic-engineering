import {escapeHTML} from "./primitives";
import {agentChatAvatar,type ChatAvatar,type ChatMessage,type ChatBlock,type PermissionBlock} from "../services/chat-conversation";
import {renderDecision} from "./decision-card";
import {renderMarkdown} from "../services/markdown";
import {messageTime,messageTimeTitle} from "../services/message-time";
import {parseReviewMessage,verdictLabel,type ParsedReview} from "../work/reviewMessage";
import type {Agent} from "../types";
import {agentLabel} from "../services/agent-connection";
import {followDistance,syncJumpToLatest} from "./chat-actions";
import {renderAttachments} from "./chat-attachments";
const copyIcon='<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></svg>';
function renderReview(review:ParsedReview){
 return '<div class="group-body wk-review" data-review-evidence><p>'+escapeHTML(verdictLabel(review.verdict))+'</p><div class="markdown">'+renderMarkdown(review.findings)+'</div><small>Reviewer verification</small><pre>'+escapeHTML(review.verification)+'</pre></div>';
}
const activityMark='<svg class="chat-activity-mark" viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" focusable="false">'+[0,90,180,270].map((turn,i)=>'<g class="wing wing-'+i+'"><path transform="rotate('+turn+' 12 12)" d="M12 10.8Q5 6 12 1Q19 6 12 10.8Z"/></g>').join("")+'</svg>';
function activityLabel(agent:Agent,activity:string){
 const value=activity.toLowerCase();
 if(/permission|approval|answer|blocked|failed|error|cancelled|interrupt|stopp/.test(value))return activity;
 if(/connect|start|creat|resum|reus|session/.test(value))return "Thinking…";
 if(/edit|writ|patch/.test(value))return "Crafting…";
 if(/test|verif/.test(value))return "Verifying…";
 if(/read|search|explor/.test(value))return "Exploring…";
 return String(agent).toLowerCase().includes("claude")?"Clauding…":"Codexing…";
}
const permissionVerbs:Record<string,string>={allow_once:"Allow once",allow_always:"Always allow",reject_once:"Reject",reject_always:"Always reject"};
export function permissionOutcome(b:PermissionBlock){
 const chosen=b.options.find(o=>o.id===b.optionId);
 switch(b.status){
  case "pending":return "";
  case "answering":return "Sending your decision…";
  case "selected":return (b.optionKind?.startsWith("reject")?"Declined":"Approved")+(chosen?" · "+chosen.name:"");
  case "timed_out":return "No decision in time · the agent stopped this turn";
  case "disconnected":return "The agent disconnected before a decision";
  case "failed":return b.error||"Your decision could not be delivered";
  default:return "Stopped · nothing was approved";
 }
}
// Live permission request from the native agent. Buttons carry only the
// request id and an option id the adapter offered for that request.
export function renderPermission(b:PermissionBlock){
 const pending=b.status==="pending";
 const actions=pending?'<div class="chat-permission-actions">'+b.options.map(o=>'<button type="button" class="'+(o.kind==="allow_once"?"primary":"secondary")+'" data-permission-request="'+escapeHTML(b.id)+'" data-permission-option="'+escapeHTML(o.id)+'" title="'+escapeHTML(o.name||permissionVerbs[o.kind]||o.kind)+'">'+escapeHTML(o.kind==="allow_once"?"Allow once":o.kind==="reject_once"?"Reject":o.name==="Yes, and don\'t ask again for these files"?"Allow for these files":o.name||permissionVerbs[o.kind]||o.id)+'</button>').join("")+'</div>':"";
 const outcome=permissionOutcome(b);
 return '<section class="chat-permission'+(pending?" waiting":"")+'" data-permission-id="'+escapeHTML(b.id)+'" role="group" aria-label="Permission request"><header><span aria-hidden="true">◇</span> <strong>'+(pending?"Permission required":"Permission request")+'</strong>'+(b.toolKind?'<small>'+escapeHTML(b.toolKind)+'</small>':"")+'</header><p>'+escapeHTML(b.title)+'</p>'+(b.input?'<details><summary>Requested action</summary><pre>'+escapeHTML(b.input)+'</pre></details>':"")+actions+(outcome?'<small class="chat-permission-outcome" role="status">'+escapeHTML(outcome)+'</small>':"")+'</section>';
}
// review is separate from markdown: only messages marked as Markdown by their
// source may render as reviewer evidence, never plain agent chat text.
function renderBlocks(body:string,blocks:ChatBlock[]=[],markdown=false,review=markdown){
 const verdict=review&&!blocks.length?parseReviewMessage(body):undefined;
 if(verdict)return renderReview(verdict);
 // A tool call that waits on a card, or is the form itself, is shown once: by the card.
 const waiting=new Set(blocks.flatMap(b=>b.kind==="permission"&&b.toolCallId&&(b.status==="pending"||b.status==="answering")?[b.toolCallId]:[]));
 const asked=blocks.some(b=>b.kind==="decision");
 const shown=blocks.filter(b=>!(b.kind==="tool"&&(waiting.has(b.id)||(asked&&/^(ask ?user ?question|request_user_input)\b/i.test(b.label.trim())))));
 return shown.length?shown.map(b=>{
  if(b.kind==="text")return '<div class="group-body'+(markdown?' markdown':'')+'">'+(markdown?renderMarkdown(b.text):escapeHTML(b.text))+'</div>';
  if(b.kind==="permission")return renderPermission(b);
  if(b.kind==="decision")return renderDecision(b);
  const command=b.label||"Tool call";
  const label=command.length>72?command.slice(0,69)+"…":command;
  // A stored permission or Decision card (id "permission:…" or "decision:…")
  // says what the Owner chose, not Failed or Running.
  const approval=/^(permission|decision):/.test(b.id);
  const status=approval?(b.output||"No answer was recorded.").replace(/\.$/,""):b.status==="completed"?"Done":b.status==="failed"?"Failed":"Running";
  const mark=b.status==="completed"?"✓":approval?"–":b.status==="failed"?"×":"◌";
  return '<details data-tool-id="'+escapeHTML(b.id)+'" class="chat-tool"><summary title="'+escapeHTML(command)+'">'+mark+' '+escapeHTML(label)+' · '+escapeHTML(status)+'</summary><div class="chat-tool-detail"><small>Command / action</small><pre>'+escapeHTML(command)+'</pre><small>Output</small><pre>'+escapeHTML(b.output||"Output unavailable — no output was reported.")+'</pre></div></details>';
 }).join(""):blocks.length?"":'<div class="group-body'+(markdown?' markdown':'')+'">'+(markdown?renderMarkdown(body):escapeHTML(body))+'</div>';
}
export function renderChatAvatar(avatar:ChatAvatar,placement:"group-avatar"|"chat-avatar"|"team-avatar"|"group-header-avatar"|"home-avatar"):string{
 const personal=avatar.color!==undefined&&/^#[a-f0-9]{6}$/.test(avatar.color);
 const color=personal?' style="--avatar-fill:'+avatar.color+'"':"";
 return '<span class="'+placement+' '+avatar.tone+(personal?" personal-avatar":"")+'" title="'+escapeHTML(avatar.title)+'"'+color+'>'+escapeHTML(avatar.initial)+'</span>';
}
/** Command outputs start collapsed; these are the ones the Owner opened,
 * so a re-render keeps them open. */
export const expandedCommandOutputs=new Set<string>();
// A slash command the Owner typed, in the one style every command shares.
function renderCommandPrompt(body:string){
 const text=body.trim(),name=/^\/\S+/.exec(text)?.[0]??text,args=text.slice(name.length).trim();
 return '<div class="chat-command-prompt"><code>'+escapeHTML(name)+'</code>'+(args?'<span>'+escapeHTML(args)+'</span>':"")+'</div>';
}
const isCommand=(m:ChatMessage)=>m.author==="You"&&/^\/\S+/.test(m.body.trim());
export function renderMessage(m:ChatMessage,live?:{agent:Agent;id?:string;activity:string;blocks?:ChatBlock[];command?:string}){
 const cls=m.avatar?.tone??(m.author==="You"?"human":m.author==="Claude"?"claude":"codex");
 const time=messageTime(m.at);
 const avatar=m.avatar?renderChatAvatar(m.avatar,"group-avatar"):'<span class="group-avatar">'+escapeHTML(m.author[0]||"?")+'</span>';
 const command=live?.command??m.commandReply;
 // An agent's reply has a Copy action under it; the Owner's own message
 // keeps the copy button in its header.
 const human=m.author==="You";
 const state=m.waiting?'<small class="chat-message-state queued" title="'+escapeHTML(m.waiting)+'">Waiting · '+escapeHTML(m.waiting)+'</small>':m.queued?'<small class="chat-message-state queued" title="The agent could not take it while working; it is sent when this turn ends">Held · sent when the turn ends</small>':m.steered?'<small class="chat-message-state steered" title="Sent while the agent was working, into its running turn">Sent during the turn</small>':"";
 const content='<div '+(live?'data-chat-live="'+escapeHTML(live.id??live.agent)+'"':'')+'>'+(isCommand(m)?renderCommandPrompt(m.body):renderBlocks(m.body,live?.blocks??m.blocks,m.markdown??m.author!=="You",m.markdown===true))+'</div>';
 const key=live?"live|"+(live.id??live.agent):(m.at??"")+"|"+command;
 // A reply still streaming stays open so its progress shows.
 const open=Boolean(live)||expandedCommandOutputs.has(key);
 const body=command?'<details class="chat-command-output" data-command-key="'+escapeHTML(key)+'"'+(open?" open":"")+'><summary title="Show or hide the output"><code>'+escapeHTML(command)+'</code><small>Command output</small><span class="chat-command-toggle" aria-hidden="true"><span class="when-closed">Show output</span><span class="when-open">Hide output</span></span></summary>'+content+'</details>':content;
 return '<article class="group-message '+cls+(m.queued||m.waiting?" queued":"")+'">'+avatar+'<div class="group-message-content"><header>'+escapeHTML(m.author)+(time?' <time class="message-time" datetime="'+escapeHTML(m.at||"")+'" title="'+escapeHTML(messageTimeTitle(m.at))+'">'+escapeHTML(time)+'</time>':'')+state+(live||!human?'':'<button type="button" class="message-copy" data-copy-message aria-label="Copy message" title="Copy message">'+copyIcon+'</button>')+'</header>'+body+renderAttachments(m.attachments)+(m.error?'<div class="chat-error" role="alert">'+escapeHTML(m.error)+'</div>':'')+(m.footer?'<div class="message-status">'+m.footer+'</div>':'')+(live||human?'':'<div class="message-actions"><button type="button" class="message-copy-response" data-copy-message aria-label="Copy response" title="Copy response">'+copyIcon+'<span>Copy</span></button></div>')+(live?'<small data-chat-activity="'+escapeHTML(live.id??live.agent)+'" role="status" class="chat-native-activity'+(/approval|answer/i.test(live.activity)?" waiting":"")+'">'+activityMark+'<span data-activity-label>'+escapeHTML(activityLabel(live.agent,live.activity))+'</span></small>':'')+'</div></article>';
}
export function renderChatView(o:{title?:string;subtitle?:string;headerAvatar?:ChatAvatar;headerActions?:string;messages:ChatMessage[];transcript?:string;live?:{agent:Agent;id?:string;author?:string;body:string;activity:string;blocks?:ChatBlock[];avatar?:ChatAvatar;command?:string}[];error?:string;errorActions?:string;welcome?:string;composer:string;aside?:string}){
 const header=o.title?`<div class="group-header chat-header">${o.headerAvatar?renderChatAvatar(o.headerAvatar,"group-header-avatar"):`<span class="group-header-avatar">${escapeHTML(o.title[0]||"?")}</span>`}<div class="chat-header-title"><strong title="${escapeHTML(o.title)}">${escapeHTML(o.title)}</strong>${o.subtitle?`<small title="${escapeHTML(o.subtitle)}">${escapeHTML(o.subtitle)}</small>`:""}</div>${o.headerActions?`<div class="chat-header-actions">${o.headerActions}</div>`:""}</div>`:"";
 const body=o.transcript??(o.messages.length?o.messages.map(m=>renderMessage(m)).join(""):o.welcome||"");
 const live=(o.live||[]).map(l=>renderMessage({author:l.author??agentLabel(l.agent),body:l.body,avatar:l.avatar??agentChatAvatar(l.author??agentLabel(l.agent),l.agent)},l)).join("");
 const error=o.error?`<div class="chat-error" role="alert">${escapeHTML(o.error)}${o.errorActions||""}</div>`:"";
 return `<section class="direct-chat group-chat">${header}<div class="chat-timeline"><div class="chat-transcript" aria-live="polite">${body}${live}${o.aside??""}${error}</div><button type="button" class="chat-jump-latest" data-chat-jump hidden>Jump to latest <span aria-hidden="true">↓</span></button></div>${o.composer}</section>`;
}
export function updateChatStream(root:HTMLElement,id:string,body:string,activity:string,blocks:ChatBlock[]=[],agent:Agent=id as Agent){
 const t=root.querySelector<HTMLElement>('[data-chat-live="'+id+'"]'),a=root.querySelector('[data-chat-activity="'+id+'"]');
 const transcript=t?.closest(".chat-transcript");
 const follow=transcript?transcript.scrollHeight-transcript.scrollTop-transcript.clientHeight<followDistance:false;
 if(t){const open=new Set(Array.from(t.querySelectorAll<HTMLDetailsElement>("details[open]")).map(d=>d.dataset.toolId));const typing=document.activeElement instanceof HTMLInputElement&&t.contains(document.activeElement)&&document.activeElement.type==="text"?{key:document.activeElement.dataset.decisionField,at:document.activeElement.selectionStart}:undefined;t.innerHTML=renderBlocks(body,blocks,true,false);t.querySelectorAll<HTMLDetailsElement>("details").forEach(d=>{d.open=open.has(d.dataset.toolId);});if(typing?.key){const field=Array.from(t.querySelectorAll<HTMLInputElement>("input[data-decision-field]")).find(i=>i.dataset.decisionField===typing.key&&i.type==="text");if(field){field.focus();if(typing.at!==null)field.setSelectionRange(typing.at,typing.at);}}}
 if(a){const label=a.querySelector("[data-activity-label]");if(label)label.textContent=activityLabel(agent,activity);a.classList.toggle("waiting",/approval|answer/i.test(activity));}
 if(transcript&&follow)transcript.scrollTop=transcript.scrollHeight;
 if(transcript)syncJumpToLatest(transcript);
}
