import {escapeHTML} from "./primitives";
import {agentChatAvatar,type ChatAvatar,type ChatMessage,type ChatBlock,type PermissionBlock} from "../services/chat-conversation";
import {renderMarkdown} from "../services/markdown";
import {messageTime,messageTimeTitle} from "../services/message-time";
import {parseReviewMessage,verdictLabel,type ParsedReview} from "../work/reviewMessage";
import type {Agent} from "../types";
import {agentLabel} from "../services/agent-connection";
function renderReview(review:ParsedReview){
 return '<div class="group-body wk-review" data-review-evidence><p>'+escapeHTML(verdictLabel(review.verdict))+'</p><div class="markdown">'+renderMarkdown(review.findings)+'</div><small>Reviewer verification</small><pre>'+escapeHTML(review.verification)+'</pre></div>';
}
const activityMark='<svg class="chat-activity-mark" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true" focusable="false">'+[0,90,180,270].map((turn,i)=>'<path class="wing wing-'+i+'" transform="rotate('+turn+' 12 12)" d="M12 11.2C10.4 8.6 10.6 4.6 12 2c1.4 2.6 1.6 6.6 0 9.2Z"/>').join("")+'</svg>';
function activityLabel(agent:Agent,activity:string){
 const value=activity.toLowerCase();
 if(/permission|approval|blocked|failed|error|cancelled|interrupt|stopp/.test(value))return activity;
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
 const actions=pending?'<div class="chat-permission-actions">'+b.options.map(o=>'<button type="button" class="'+(o.kind.startsWith("reject")?"secondary":"primary")+'" data-permission-request="'+escapeHTML(b.id)+'" data-permission-option="'+escapeHTML(o.id)+'" title="'+escapeHTML(permissionVerbs[o.kind]||o.kind)+'">'+escapeHTML(o.name||permissionVerbs[o.kind]||o.id)+'</button>').join("")+'</div>':"";
 const outcome=permissionOutcome(b);
 return '<section class="chat-permission'+(pending?" waiting":"")+'" data-permission-id="'+escapeHTML(b.id)+'" role="group" aria-label="Permission request"><header><span aria-hidden="true">◆</span> <strong>'+(pending?"Waiting for your approval":"Permission request")+'</strong>'+(b.toolKind?'<small>'+escapeHTML(b.toolKind)+'</small>':"")+'</header><p>'+escapeHTML(b.title)+'</p>'+(b.input?'<details><summary>Requested action</summary><pre>'+escapeHTML(b.input)+'</pre></details>':"")+actions+(outcome?'<small class="chat-permission-outcome" role="status">'+escapeHTML(outcome)+'</small>':"")+'</section>';
}
function renderBlocks(body:string,blocks:ChatBlock[]=[],markdown=false){
 const review=markdown&&!blocks.length?parseReviewMessage(body):undefined;
 if(review)return renderReview(review);
 return blocks.length?blocks.map(b=>{
  if(b.kind==="text")return '<div class="group-body">'+escapeHTML(b.text)+'</div>';
  if(b.kind==="permission")return renderPermission(b);
  const command=b.label||"Tool call";
  const label=command.length>72?command.slice(0,69)+"…":command;
  const status=b.status==="completed"?"Done":b.status==="failed"?"Failed":"Running";
  return '<details data-tool-id="'+escapeHTML(b.id)+'" class="chat-tool"><summary title="'+escapeHTML(command)+'">'+(b.status==="completed"?"✓":b.status==="failed"?"×":"◌")+' '+escapeHTML(label)+' · '+status+'</summary><div class="chat-tool-detail"><small>Command / action</small><pre>'+escapeHTML(command)+'</pre><small>Output</small><pre>'+escapeHTML(b.output||"Output unavailable — no output was reported.")+'</pre></div></details>';
 }).join(""):'<div class="group-body'+(markdown?' markdown':'')+'">'+(markdown?renderMarkdown(body):escapeHTML(body))+'</div>';
}
export function renderChatAvatar(avatar:ChatAvatar,placement:"group-avatar"|"chat-avatar"|"team-avatar"|"group-header-avatar"|"home-avatar"):string{
 const personal=avatar.color!==undefined&&/^#[a-f0-9]{6}$/.test(avatar.color);
 const color=personal?' style="--avatar-fill:'+avatar.color+'"':"";
 return '<span class="'+placement+' '+avatar.tone+(personal?" personal-avatar":"")+'" title="'+escapeHTML(avatar.title)+'"'+color+'>'+escapeHTML(avatar.initial)+'</span>';
}
export function renderMessage(m:ChatMessage,live?:{agent:Agent;activity:string;blocks?:ChatBlock[]}){
 const cls=m.avatar?.tone??(m.author==="You"?"human":m.author==="Claude"?"claude":"codex");
 const time=messageTime(m.at);
 const avatar=m.avatar?renderChatAvatar(m.avatar,"group-avatar"):'<span class="group-avatar">'+escapeHTML(m.author[0]||"?")+'</span>';
 return '<article class="group-message '+cls+'">'+avatar+'<div class="group-message-content"><header>'+escapeHTML(m.author)+(time?' <time class="message-time" datetime="'+escapeHTML(m.at||"")+'" title="'+escapeHTML(messageTimeTitle(m.at))+'">'+escapeHTML(time)+'</time>':'')+'</header><div '+(live?'data-chat-live="'+live.agent+'"':'')+'>'+renderBlocks(m.body,live?.blocks??m.blocks,m.markdown)+'</div>'+(m.error?'<div class="chat-error" role="alert">'+escapeHTML(m.error)+'</div>':'')+(m.footer?'<div class="message-status">'+m.footer+'</div>':'')+(live?'<small data-chat-activity="'+live.agent+'" role="status" class="chat-native-activity'+(/approval/i.test(live.activity)?" waiting":"")+'">'+activityMark+'<span data-activity-label>'+escapeHTML(activityLabel(live.agent,live.activity))+'</span></small>':'')+'</div></article>';
}
// Temporary visual acceptance fixture. Never dispatches native permission decisions.
function renderPermissionPreview(){
 return '<section class="chat-permission-preview" aria-label="Permission approval preview"><header><span aria-hidden="true">◇</span> <strong>Permission required</strong><small>UI preview · not a live request</small></header><p>The agent requests permission to modify a file in the workspace.</p><details open><summary>Requested action</summary><pre>apply_patch — README.md</pre></details><div class="chat-permission-actions"><button type="button" disabled>Allow once</button><button type="button" disabled>Allow for session</button><button type="button" disabled>Reject</button></div><small>Live requests appear inside the agent message, with the choices the agent offers.</small></section>';
}
export function renderChatView(o:{title?:string;subtitle?:string;headerAvatar?:ChatAvatar;headerActions?:string;messages:ChatMessage[];transcript?:string;live?:{agent:Agent;author?:string;body:string;activity:string;blocks?:ChatBlock[];avatar?:ChatAvatar}[];error?:string;errorActions?:string;welcome?:string;composer:string}){
 return `<section class="direct-chat group-chat">${o.title?`<div class="group-header" style="display:flex;align-items:center;gap:12px;padding:12px 20px">${o.headerAvatar?renderChatAvatar(o.headerAvatar,"group-header-avatar"):`<span class="group-header-avatar">${escapeHTML(o.title[0]||"?")}</span>`}<div style="display:flex;flex-direction:column;gap:3px"><strong>${escapeHTML(o.title)}</strong><small>${escapeHTML(o.subtitle||"")}</small></div>${o.headerActions?`<div class="chat-header-actions">${o.headerActions}</div>`:""}</div>`:""}<div class="chat-transcript" aria-live="polite">${o.transcript??(o.messages.length?o.messages.map(m=>renderMessage(m)).join(""):o.welcome||"")}${(o.live||[]).map(l=>renderMessage({author:l.author??agentLabel(l.agent),body:l.body,avatar:l.avatar??agentChatAvatar(l.author??agentLabel(l.agent),l.agent)},l)).join("")}${renderPermissionPreview()}${o.error?`<div class="chat-error" role="alert">${escapeHTML(o.error)}${o.errorActions||""}</div>`:""}</div>${o.composer}</section>`;
}
export function updateChatStream(root:HTMLElement,agent:Agent,body:string,activity:string,blocks:ChatBlock[]=[]){
 const t=root.querySelector<HTMLElement>('[data-chat-live="'+agent+'"]'),a=root.querySelector('[data-chat-activity="'+agent+'"]');
 const transcript=t?.closest(".chat-transcript");
 const follow=transcript?transcript.scrollHeight-transcript.scrollTop-transcript.clientHeight<80:false;
 if(t){const open=new Set(Array.from(t.querySelectorAll<HTMLDetailsElement>("details[open]")).map(d=>d.dataset.toolId));t.innerHTML=renderBlocks(body,blocks);t.querySelectorAll<HTMLDetailsElement>("details").forEach(d=>{d.open=open.has(d.dataset.toolId);});}
 if(a){const label=a.querySelector("[data-activity-label]");if(label)label.textContent=activityLabel(agent,activity);a.classList.toggle("waiting",/approval/i.test(activity));}
 if(transcript&&follow)transcript.scrollTop=transcript.scrollHeight;
}
