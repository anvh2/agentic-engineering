import { emptyState, action as emptyAction } from "../components/primitives";
import {issues,enumLabel} from "../services/work-board";
import {execution,totals,tokens,money,notice,reportedContextWindow} from "../services/issue-runtime";
import {profiles,conversation,liveOf,liveIdOf,agentChatDrafts,agentDraftKey,selectedSummary,thread,antraCommands,type SideQuestion} from "../services/agent-chat";
import {renderMarkdown} from "../services/markdown";
import {chatTraceTarget} from "../observability/chat-ref";
import {conversationState} from "../services/issue-conversation";
import {monitoringCommands,type CommandResult} from "../services/issue-commands";
import {renderChatView,renderMessage} from "../components/chat-view";
import {interleave,planCardKey,renderPlanCard} from "../components/plan-card";
import {renderOrchestrationCard,renderObjectiveMonitor} from "../components/orchestration-card";
import {objectiveDetail} from "../services/objectives";
import {objectivesIn,orchestrationOf} from "../services/orchestration";
import {conversationCards} from "../services/documents";
import {agentChatAvatar,systemChatMessage,type ChatAvatar} from "../services/chat-conversation";
import {renderChatComposer} from "../components/chat-composer";
import {escapeHTML} from "../components/primitives";
import {agentProduct} from "../services/agent-connection";
import {contextLabel,costLabel,reportedModel,turnCacheLabel,turnInputOutputLabel} from "../services/acp-usage";
import type { ConversationMessage, Execution, Run } from "../services/views";
import type { ChatMessage } from "../services/chat-conversation";
import {renderPendingAttachments} from "../components/chat-attachments";
import type { ViewContext } from "../view-context";
import { renderConsole } from "../components/harness-console";
function sessionIDLine(label:string,value:string|undefined):string {
 if(!value||value==="Unavailable")return '<div style="display:flex;justify-content:space-between;gap:8px"><span>'+escapeHTML(label)+'</span><span>Unavailable</span></div>';
 return '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;min-width:0"><span>'+escapeHTML(label)+'</span><span style="display:flex;align-items:center;gap:4px;min-width:0"><code title="'+escapeHTML(value)+'" style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:110px">'+escapeHTML(value)+'</code><button type="button" data-copy-session-id="'+escapeHTML(value)+'" aria-label="Copy session ID" title="Copy session ID" style="padding:2px 4px;background:transparent;border-color:transparent"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></svg></button></span></div>';
}
export function renderSessionMonitor(ctx:ViewContext):string {
 const id=ctx.nav.detail.slice(6),c=conversation(id,ctx.nav.projectFilter);
 const a=profiles(ctx.state).find(a=>a.id===id);
 if(!a)return "";
 const live=c.active?liveOf(id,ctx.nav.projectFilter,thread(id,ctx.nav.projectFilter).selected):undefined;
 const w=live?live.acpContext:c.lastResult?.acpContext;
 const u=live?undefined:c.lastResult?.acpUsage;
 const pct=w&&w.size>0?Math.max(0,Math.min(100,Math.round(w.used/w.size*100))):undefined;
 const status=c.running?"Running":c.lastResult?.sessionId?"Last session":"Ready";
 const trace=chatTraceTarget(ctx.nav.projectFilter,id,thread(id,ctx.nav.projectFilter).selected,Boolean(c.lastResult)||c.messages.some(m=>m.author!=="You"));
 const traceButton=trace?'<button type="button" data-view-trace="'+escapeHTML(trace)+'" title="Open this conversation in the Execution Tracer">View trace</button>':"";
 const line=(label:string,value:string)=>'<div style="display:flex;justify-content:space-between;gap:12px"><span>'+escapeHTML(label)+'</span><span>'+escapeHTML(value)+'</span></div>';
 const conversationId=thread(id,ctx.nav.projectFilter).selected;
 const objectiveSection=objectivesIn(ctx.state,ctx.nav.projectFilter,conversationId).map(found=>{
  const o=orchestrationOf(ctx.state,found.id);
  return o?renderObjectiveMonitor(o.objective,o.issues):"";
 }).join("");
 return '<details open id="agent-session-monitor" style="border:1px solid #80808044;border-radius:8px;padding:8px 12px;margin-bottom:8px;font-size:12px"><summary style="cursor:pointer">Session monitor · '+status+(pct===undefined?"":" · "+pct+"% context used")+'</summary><div style="display:grid;gap:6px;padding-top:8px">'+(pct===undefined?"":'<progress style="width:100%" max="100" value="'+pct+'"></progress>')+line("Provider",agentProduct(a.harness))+line("Model preference",a.model)+(!c.running&&!c.lastResult?'<small class="chat-session-hint">Session metrics will appear after the first message.</small>':line("Reported model",reportedModel(w))+line("Context",contextLabel(w))+line("Last turn input / output",turnInputOutputLabel(u))+line("Last turn cache read / write",turnCacheLabel(u))+line("Session cost (API estimate)",costLabel(w?.cost))+sessionIDLine("Last session ID",c.lastResult?.sessionId))+traceButton+'</div></details>'+objectiveSection;
}
export function renderDeliveries(run:Execution,m:ConversationMessage,archived:boolean):string {
 const name=(username:string)=>escapeHTML([run.assignee,run.reviewer].find(p=>p?.username===username)?.name||username);
 const deliveries=m.deliveries??[],waiting=deliveries.filter(d=>!d.forwarded_to);
 const chips=deliveries.map(d=>{
  if(d.forwarded_to)return '<span class="delivery queued">→ Forwarded from '+name(d.recipient)+' to '+name(d.forwarded_to)+'</span>';
  if(d.status==="DELIVERED")return '<span class="delivery delivered">✓ Delivered to '+name(d.recipient)+'</span>';
  if(d.status==="FAILED")return '<span class="delivery failed" role="alert">× Not delivered to '+name(d.recipient)+(d.error?' — '+escapeHTML(d.error):"")+(run.active?" · retrying":"")+'</span>';
  return '<span class="delivery queued">◌ Queued for '+name(d.recipient)+' · delivered on its next turn</span>';
 });
 const retryable=!archived&&!run.active&&["FAILED","STOPPED","INTERRUPTED"].includes(run.phase);
 const retry=retryable&&waiting.some(d=>d.status==="FAILED"||d.status==="QUEUED")?'<button type="button" data-issue-delivery-retry>'+(waiting.some(d=>d.status==="FAILED")?"Retry delivery":"Resume to deliver")+'</button>':"";
 return chips.join("")+retry;
}
export function conversationNotice(kind:"loading"|"empty"|"error",text:string,action=""):string {
 return '<div class="conversation-state" data-state="'+kind+'" role="'+(kind==="error"?"alert":"status")+'">'+escapeHTML(text)+(action?" "+action:"")+'</div>';
}
export const issueChatDrafts=new Map<string,string>();
export const issueChatSending=new Set<string>();
export const issueChatRequests=new Map<string,{body:string;id:string}>();
export function issueMentionQuery(body:string,cursor:number){
 return /(?:^|[^\w@])@([a-z0-9_-]*)$/i.exec(body.slice(0,cursor));
}
export const issueCommandResults=new Map<string,CommandResult>();
export function renderCommandResult(result:CommandResult):string {
 const dismiss='<button type="button" data-issue-command-dismiss aria-label="Dismiss command result">×</button>';
 if(result.problem)return '<article class="command-result problem" role="status"><header><strong>'+escapeHTML(result.title)+'</strong>'+dismiss+'</header><p>'+escapeHTML(result.problem)+'</p></article>';
 const rows=result.rows.map(r=>'<div class="command-row '+r.source+'"><dt>'+escapeHTML(r.label)+'</dt><dd>'+escapeHTML(r.value)+'</dd><dd class="command-source">'+(r.source==="recorded"?"Recorded":"Unavailable")+'</dd></div>').join("");
 return '<article class="command-result" role="status"><header><strong>'+escapeHTML(result.title)+'</strong><span class="command-scope">Only visible to you · not sent to agents</span>'+dismiss+'</header><dl>'+rows+'</dl>'+result.notes.map(n=>'<p class="command-note">'+escapeHTML(n)+'</p>').join("")+'</article>';
}
export function issueSlashQuery(body:string,cursor:number){
 return /^\s*(?:@([a-z][a-z0-9_-]*)\s+)?\/([a-z0-9_-]*)$/i.exec(body.slice(0,cursor));
}
export function renderIssueMentions(id:string,body:string,cursor:number){
 const command=issueSlashQuery(body,cursor);
 const run=execution(id);
 const participants=[run?.assignee,run?.reviewer].filter(p=>p?.username);
 const option=(attrs:string,label:string,description:string,i:number)=>'<button type="button" role="option" id="issue-suggestion-'+i+'" aria-selected="'+(i===0)+'" '+attrs+'><strong>'+escapeHTML(label)+'</strong><small>'+escapeHTML(description)+'</small></button>';
 if(command)return monitoringCommands.filter(x=>x.name.startsWith(command[2].toLowerCase())).map((x,i)=>option('data-issue-command="'+x.name+'"','/'+x.name,x.description,i)).join("");
 const query=issueMentionQuery(body,cursor);
 if(!query)return "";
 const needle=query[1].toLowerCase();
 return participants.filter(p=>p.username.toLowerCase().startsWith(needle)||p.name.toLowerCase().includes(needle)).map((p,i)=>option('data-issue-mention="'+escapeHTML(p.username)+'"',p.name,'@'+p.username,i)).join("");
}
/** The slash commands the composer offers: its own, then every command the
 * agent's native session listed, filtered by what the Owner typed. */
export function renderDirectCommands(id:string,project:string,body:string):string {
 const query=body.trimStart();
 if(!/^\/[^\s]*$/.test(query))return "";
 const native=conversation(id,project).lastResult?.commands??[];
 const own=antraCommands.map(x=>({...x,source:"Antra"}));
 const commands=[...own,...native.filter(x=>!own.some(o=>o.name===x.name)).map(x=>({name:x.name,description:x.description,hint:x.hint??"",source:"Native"}))];
 const shown=commands.filter(x=>("/"+x.name).toLowerCase().startsWith(query.toLowerCase()));
 const note=native.length?"":'<small class="chat-command-note">The agent lists its native commands once its session starts.</small>';
 return shown.map((x,i)=>'<button type="button" role="option" aria-selected="'+(i===0)+'" class="chat-command-option" data-direct-command="'+escapeHTML(x.name)+'" title="'+escapeHTML(x.description)+'"><code>/'+escapeHTML(x.name)+'</code>'+(x.hint?'<span class="chat-command-hint">'+escapeHTML(x.hint)+'</span>':"")+'<small>'+escapeHTML(x.description)+'</small><span class="chat-command-source">'+x.source+'</span></button>').join("")+(shown.length?note:"");
}
/** A side question (/btw) and its answer, shown only to the Owner. */
export function renderSideQuestions(list:SideQuestion[]=[]):string {
 return list.map(s=>'<section class="chat-side" role="status" aria-label="Side question"><header><code>/btw</code><span class="chat-side-question">'+escapeHTML(s.question)+'</span><small>Only visible to you · not added to the conversation</small><button type="button" data-side-dismiss="'+escapeHTML(s.id)+'" aria-label="Dismiss side question" title="Dismiss">×</button></header><div class="chat-side-answer">'+(s.pending?'<small class="chat-side-pending">Answering in a separate session…</small>':s.error?'<div class="chat-error" role="alert">'+escapeHTML(s.error)+'</div>':'<div class="group-body markdown">'+renderMarkdown(s.answer??"")+'</div>')+'</div></section>').join("");
}
/** Marks each reply to a slash command, so commands share one style. */
export function markCommandReplies(messages:ChatMessage[]):ChatMessage[]{
 let command="";
 return messages.map(m=>{
  if(m.author==="You"){command=/^\/\S+/.exec(m.body.trim())?.[0]??"";return m}
  const marked=command?{...m,commandReply:command}:m;
  command="";
  return marked;
 });
}
const membersToggle='<button type="button" data-toggle-chat-members aria-controls="chat-members-panel" aria-expanded="false" aria-label="Toggle members" title="Toggle members"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><rect x="3" y="4" width="18" height="16" rx="2"/><path d="M15 4v16"/></svg></button>';
function withMembers(chat:string,scope:string,content:string):string {
 return '<div class="chat-members-layout">'+chat+'<aside id="chat-members-panel" class="chat-members-panel" data-member-scope="'+escapeHTML(scope)+'" aria-label="Conversation members" hidden>'+content+'</aside></div>';
}
export function renderChat(ctx:ViewContext):string {
 if(ctx.nav.detail.startsWith("issue:")){
 const id=ctx.nav.detail.slice(6),issue=issues().find(i=>i.id===id&&(ctx.nav.projectFilter==="all"||i.project===ctx.nav.projectFilter)),run=execution(id);
 if(!issue||!run)return emptyState("Conversation unavailable","Start the issue in Working to create its conversation.");
 const selected=ctx.nav.tab||"all";
 const conv=conversationState(id,selected==="all"?0:Number(selected));
 const history=conv?.messages??[];
 const label=(attempt:number)=>attempt?"Attempt "+attempt:"Unattributed messages";
 const profileIdsByUsername=new Map(profiles(ctx.state).map(profile=>[profile.username,profile.id]));
 const author=(m:ConversationMessage)=>m.from==="human"?"You":m.fromName||[run.assignee,run.reviewer].find(p=>p?.username===m.from)?.name||m.from;
 const avatar=(m:ConversationMessage):ChatAvatar=>{
  if(m.from==="human")return {initial:"Y",tone:"human",title:"You · Director"};
  const known=[run.assignee,run.reviewer].find(p=>p?.username===m.from),name=author(m),harness=m.fromHarness||known?.harness||"";
  return agentChatAvatar(name,harness,m.fromDuty||known?.duty,known?.id||profileIdsByUsername.get(m.from)||m.from);
 };
 let previous=-1;
 const messages=history.map(m=>{const attempt=m.attempt||0;const separator=previous!==attempt?'<div role="separator" class="issue-attempt-divider">'+label(attempt)+'</div>':"";previous=attempt;return separator+renderMessage(m.from==="system"?systemChatMessage(m.body,m.at):{author:author(m),body:m.body,markdown:true,at:m.at,avatar:avatar(m),footer:m.from==="human"?renderDeliveries(run,m,issue.status==="DONE"):undefined});}).join("");
 const earlier=conv?.hasMore?'<button type="button" class="chat-load-earlier" data-issue-load-earlier '+(conv.loadingEarlier?"disabled":"")+'>'+(conv.loadingEarlier?"Loading earlier messages…":"Load earlier messages")+'</button>':"";
 const retry='<button type="button" data-issue-conversation-retry>Retry</button>';
 const failure=conv?.status==="error"?conversationNotice("error","Could not load the conversation. "+conv.error,history.length?"":retry):conv?.error?conversationNotice("error","Could not load earlier messages. "+conv.error):"";
 const placeholder=!conv||(conv.status==="loading"&&!history.length)?conversationNotice("loading","Loading conversation…"):conv.status==="error"&&!history.length?"":conversationNotice("empty",selected==="all"?"No messages yet. What you send to a participant, and its replies, appear here.":"No messages for this attempt.");
 const transcript=earlier+(messages||placeholder)+failure+(issueCommandResults.get(id)?renderCommandResult(issueCommandResults.get(id)!):"");
 const known=(conversationState(id,0)??conv)?.attempts??[];
 const options=[["all","All attempts"],...Array.from({length:run.attempt},(_,i)=>[String(i+1),label(i+1)]),...(known.some(a=>!a.attempt&&a.messages>0)?[["0","Unattributed messages"]]:[])];
 const filter='<div class="issue-history-filter"><label aria-label="History"><select id="issue-chat-attempt">'+options.map(([value,name])=>'<option value="'+value+'" '+(selected===value?"selected":"")+'>'+name+'</option>').join("")+'</select></label></div>';
 const archived=issue.status==="DONE";
 const blocked=run.phase==="ACCEPTED"||run.phase==="ACCEPTING";
 const headerActions=filter+'<button data-home-issue="'+escapeHTML(id)+'">Open issue ↗</button>'+membersToggle;
 const controls=(archived?'<button data-reopen-issue="'+escapeHTML(id)+'">Reopen issue</button>':"");
 const draft=issueChatDrafts.get(id)??"";
 const mentions='<div id="issue-mention-options" role="listbox" aria-label="Mention and command suggestions">'+renderIssueMentions(id,draft,draft.length)+'</div>';
 const historical=selected!=="all"&&selected!==String(run.attempt);
 const composer=archived||blocked||historical?'<div class="chat-bottom">'+controls+'<small>'+(archived?"Archived · Read-only":historical?"Historical attempt · Read-only":"Start a new execution before messaging.")+'</small></div>':renderChatComposer({id:"issue-chat-prompt",placeholder:"Message the issue participants…",draft:issueChatDrafts.get(id),running:false,disabled:issueChatSending.has(id),send:"data-issue-send",stop:"",toolbar:mentions,hint:"@mention a participant to request a response · Enter to send"}).replace('<div class="chat-bottom">','<div class="chat-bottom">'+controls+'<small class="issue-command-result" role="status">'+escapeHTML(issueChatSending.has(id)?"Sending…":notice(id))+'</small>');
 return withMembers(renderChatView({title:issue.issueKey+" · "+issue.title,subtitle:enumLabel(issue.status)+" · Attempt "+run.attempt,messages:[],headerActions,transcript,composer}),"issue:"+id,renderIssueSessionMonitor(run,selected));

 }
 if(ctx.nav.detail.startsWith("agent:"))return renderAgentConversation(ctx,ctx.nav.detail.slice(6),ctx.nav.projectFilter);

 if(!profiles(ctx.state).length&&ctx.nav.detail!=="CLAUDE"&&ctx.nav.detail!=="CODEX")return emptyState("No agents to chat with", "Create an agent in Team to start a conversation.", emptyAction("Go to Team", 'data-page="Team"', true), "chat");
 return renderConsole(ctx.nav.detail==="CLAUDE"?"CLAUDE":"CODEX");
}

/** The same direct-chat view on the Chat page and in Workspace. Only the
 * header and composer controls differ in the compact host. */
export function renderAgentConversation(ctx:ViewContext,id:string,project:string,compact?:{agentPicker:string;closeAction:string;loading:boolean;disabled:boolean}):string {
 const c=conversation(id,project),a=profiles(ctx.state).find(a=>a.id===id);
 const title=id==="group"?"Group":a?.name||"Agent",summary=selectedSummary(id,project),archived=Boolean(summary?.archived);
 const messages=markCommandReplies(c.messages).map(m=>m.author==="You"||m.avatar?m:{...m,avatar:agentChatAvatar(m.author,a?.harness,undefined,a?.id)});
 // Documents written or shown in this conversation appear as cards that read
 // the stored revision, placed after the reply of the turn that wrote them.
 const conversationId=thread(id,project).selected;
 const shown=conversationId?conversationCards(conversationId).shown:[];
 // In an objective's primary conversation, the latest card of its documents
 // carries the orchestration: issues, progress and the Owner's controls.
 // Elsewhere a card only links to the objective.
 const lastCard=new Map(objectivesIn(ctx.state,project,conversationId).flatMap(o=>{const last=shown.filter(c=>c.objective_id===o.id).at(-1);return last?[[planCardKey(last),o.id] as const]:[];}));
 const orchestration=(card:string)=>{const id=lastCard.get(card),o=id?orchestrationOf(ctx.state,id):undefined;return o?renderOrchestrationCard(o.objective,o.issues):"";};
 const transcript=shown.length?interleave(messages,messages.map(m=>renderMessage(m)),shown,s=>renderPlanCard(s,{conversation:conversationId},s.objective_id?objectiveDetail(s.objective_id).value:undefined)+orchestration(planCardKey(s))):undefined;
 const chat=renderChatView({title:compact?(summary?.title||"New conversation"):title,headerAvatar:a?agentChatAvatar(a.name,a.harness,undefined,a.id):undefined,headerActions:'<button type="button" data-new-conversation aria-label="New conversation" title="New conversation" style="display:inline-flex;align-items:center;justify-content:center;width:32px;height:32px;padding:0;background:transparent;border-color:transparent"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="m16 3 5 5M10 14l1-5 8-8 4 4-8 8-5 1Z"/></svg></button>'+(compact?compact.closeAction:membersToggle),subtitle:compact?undefined:id==="group"?profiles(ctx.state).map(a=>a.name).join(" · "):a?.role+" · "+agentProduct(a?.harness??"")+(summary?" · "+summary.title:""),messages,transcript,live:c.active?[{agent:c.active.harness,id:liveIdOf(id,project,conversationId),author:c.active.name,command:c.active.command,avatar:agentChatAvatar(c.active.name,c.active.harness,undefined,a?.id),body:liveOf(id,project,conversationId).output,blocks:liveOf(id,project,conversationId).blocks,activity:liveOf(id,project,conversationId).activity||"Waiting for native CLI…"}]:[],aside:renderSideQuestions(c.side),error:c.error,welcome:compact?.loading?conversationNotice("loading","Loading conversation…"):c.loaded&&!c.running&&!c.error&&!c.side?.length?'<div class="conversation-state chat-welcome" data-state="empty" role="status"><svg class="chat-welcome-mark" width="40" height="40" viewBox="0 0 24 24" aria-hidden="true"><path fill="#d34c4e" d="M12 10.8Q5 6 12 1Q19 6 12 10.8Z"/><path fill="#b34144" transform="rotate(90 12 12)" d="M12 10.8Q5 6 12 1Q19 6 12 10.8Z"/><path fill="#742d30" transform="rotate(180 12 12)" d="M12 10.8Q5 6 12 1Q19 6 12 10.8Z"/><path fill="#a83b3e" transform="rotate(270 12 12)" d="M12 10.8Q5 6 12 1Q19 6 12 10.8Z"/></svg><strong>What are we working on today?</strong><p>Explore ideas, investigate problems, or plan your next task.</p></div>':undefined,composer:archived&&summary?'<div class="chat-bottom">'+(compact?.agentPicker??'')+'<button type="button" data-conversation-action="restore" data-conversation-id="'+escapeHTML(summary.id)+'">Restore conversation</button><small>Archived · Read-only</small></div>':renderChatComposer({id:compact?"workspace-chat-prompt":"agent-chat-prompt",placeholder:c.running?"Message "+title+" while it works…":"Message "+title+"…",draft:agentChatDrafts.get(agentDraftKey(id,project)),running:c.running,steer:true,disabled:compact?.disabled,send:compact?"data-ws-send":"data-agent-send",stop:compact?"data-ws-stop":"data-agent-stop",attachments:renderPendingAttachments(agentDraftKey(id,project)),toolbar:(compact?.agentPicker??'')+'<div id="direct-command-options" class="chat-command-menu" role="listbox" aria-label="Available commands"></div>',hint:compact?undefined:c.running?"Enter sends now · the agent takes it while it works · Stop ends the turn":"Enter to send · Shift+Enter for a new line · / for commands · paste or drop files to attach"})});
 if(compact)return chat;
 return withMembers(chat,"agent:"+id, '<h3>Members</h3>'+ (a?'<strong>'+escapeHTML(a.name)+'</strong>'+renderSessionMonitor(ctx):profiles(ctx.state).map(p=>'<p>'+escapeHTML(p.name)+'</p>').join("")));
}

export function renderIssueSessionMonitor(run:Execution,selected:string):string {
 const groups=new Map<string,{name:string;harness:string;duty:string;runs:Run[]}>();
 if(selected==="all"||selected===String(run.attempt)){
  for(const p of [run.assignee,run.reviewer]){
   if(p?.id)groups.set(p.id,{name:p.name,harness:p.harness,duty:p.duty,runs:[]});
  }
 }
 for(const r of run.runs??[]){
  if(selected!=="all"&&String(r.attempt||0)!==selected)continue;
  const key=r.agentId||r.turnId;
  const group=groups.get(key)??{name:r.agentName,harness:r.harness,duty:r.duty,runs:[]};
  group.runs.push(r);
  groups.set(key,group);
 }
 const line=(label:string,value:string)=>'<div style="display:flex;justify-content:space-between;gap:12px"><span>'+escapeHTML(label)+'</span><span style="overflow-wrap:anywhere;text-align:right">'+escapeHTML(value)+'</span></div>';
 const cards=[...groups.entries()].map(([key,group])=>{
  const rs=group.runs.slice().sort((a,b)=>Date.parse(a.startedAt)-Date.parse(b.startedAt));
  const last=rs[rs.length-1],sum=totals(rs);
  const sessions=[...new Set(rs.map(r=>r.nativeSessionId).filter(Boolean))];
  const coverage=(n:number)=>n+" / "+sum.runs+" turns";
  const context=last?.context;
  const details=line("Duty",last?.duty||group.duty||"Unavailable")+
   line("Provider",agentProduct(last?.harness||group.harness||"")||"Unavailable")+
   line("Latest recorded turn",last?.state||"Not initialized")+
   line("Requested model",last?.requestedModel||"Harness default / unavailable")+
   line("Requested effort",last?.requestedEffort||"Harness default / unavailable")+
   sessionIDLine("Latest native session",last?.nativeSessionId)+
   line("Recorded session IDs",sessions.join(", ")||"Unavailable")+
   line("Input tokens",tokens(sum.input)+" ("+coverage(sum.inputRuns)+")")+
   line("Output tokens",tokens(sum.output)+" ("+coverage(sum.outputRuns)+")")+
   line("Estimated cost",money(sum.cost)+" ("+coverage(sum.costRuns)+")")+
   line("Context window",tokens(reportedContextWindow(rs)))+
   line("Latest knowledge bytes",context?.knowledgeBytes==null?"Unavailable":context.knowledgeBytes.toLocaleString());
  const history=rs.map(r=>'<details data-member-turn="'+escapeHTML(r.turnId)+'"><summary>'+escapeHTML(r.purpose||"Turn")+' · '+escapeHTML(r.state)+' · Attempt '+(r.attempt||0)+'</summary>'+line("Started",r.startedAt||"Unavailable")+line("Ended",r.endedAt||"Unavailable")+line("Documents injected",String(r.context?.injectedDocuments??"Unavailable"))+line("Documents available",String(r.context?.availableDocuments??"Unavailable"))+line("Knowledge version",r.knowledgeVersion||"Unavailable")+line("Turn ID",r.turnId)+sessionIDLine("Native session",r.nativeSessionId)+line("Evidence",r.evidencePath||"Unavailable")+line("Evidence SHA-256",r.evidenceSha256||"Unavailable")+(r.usage??[]).map(u=>line(u.model||"Model unavailable",tokens(u.uncachedInput)+" uncached · "+tokens(u.cacheRead)+" cache read · "+tokens(u.cacheWrite)+" cache creation · "+tokens(u.outputTokens)+" out · "+tokens(u.reasoning)+" reasoning · "+money(u.costUsd)+" API estimate")).join("")+(r.error?'<p>'+escapeHTML(r.error)+'</p>':"")+(r.finalText?'<pre style="white-space:pre-wrap;overflow-wrap:anywhere">'+escapeHTML(r.finalText)+'</pre>':"")+'</details>').join("");
  return '<details open data-member-key="'+escapeHTML(key)+'" style="border:1px solid #80808044;border-radius:8px;padding:8px 12px;margin:6px 0;font-size:12px"><summary style="cursor:pointer">'+escapeHTML(group.name||"Unknown participant")+' · '+escapeHTML(agentProduct(last?.harness||group.harness||""))+' · '+rs.length+' turns</summary><div style="display:grid;gap:6px;padding-top:8px">'+details+history+'</div></details>';
 }).join("");
 return '<section class="issue-session-monitor"><h3>Members · '+groups.size+'</h3><div style="min-width:0;overflow-wrap:anywhere">'+(cards||'<small>No recorded participants for this attempt.</small>')+'</div></section>';
}

