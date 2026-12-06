import { emptyState, action as emptyAction } from "../components/primitives";
import {issues,enumLabel} from "../services/work-board";
import {execution,totals,tokens,money} from "../services/issue-runtime";
import {profiles,conversation} from "../services/agent-chat";
import {renderChatView,renderMessage} from "../components/chat-view";
import {renderChatComposer} from "../components/chat-composer";
import {escapeHTML} from "../components/primitives";
import {consoles} from "../services/harness-console";
import type { ViewContext } from "../view-context";
import { renderConsole } from "../components/harness-console";
export function renderSessionMonitor(ctx:ViewContext):string {
 const id=ctx.nav.detail.slice(6),c=conversation(id,ctx.nav.projectFilter);
 const a=profiles(ctx.state).find(a=>a.id===id);
 if(!a)return "";
 const live=c.active?consoles[c.active.harness]:undefined;
 const w=live?live.acpContext:c.lastResult?.acpContext;
 const u=live?undefined:c.lastResult?.acpUsage;
 const pct=w&&w.size>0?Math.max(0,Math.min(100,Math.round(w.used/w.size*100))):undefined;
 const status=c.running?"Running":c.lastResult?.sessionId?"Last session":"Not initialized";
 const line=(label:string,value:string)=>'<div style="display:flex;justify-content:space-between;gap:12px"><span>'+escapeHTML(label)+'</span><span>'+escapeHTML(value)+'</span></div>';
 return '<details id="agent-session-monitor" style="border:1px solid #80808044;border-radius:8px;padding:8px 12px;margin-bottom:8px;font-size:12px"><summary style="cursor:pointer">Session monitor · '+status+' · '+(pct===undefined?"Context unavailable":pct+"% context used")+'</summary><div style="display:grid;gap:6px;padding-top:8px">'+(pct===undefined?"":'<progress style="width:100%" max="100" value="'+pct+'"></progress>')+line("Provider",a.harness)+line("Model preference",a.model)+line("Context",w?w.used.toLocaleString()+" / "+w.size.toLocaleString():"Unavailable")+line("Input / output",u?u.inputTokens.toLocaleString()+" / "+u.outputTokens.toLocaleString():"Unavailable")+line("Reported cost",w?.cost?String(w.cost.amount)+" "+w.cost.currency:"Unavailable")+line("Last session ID",c.lastResult?.sessionId??"Unavailable")+'</div></details>';
}
export function renderChat(ctx:ViewContext):string {
 if(ctx.nav.detail.startsWith("issue:")){
 const id=ctx.nav.detail.slice(6),issue=issues().find(i=>i.id===id&&(ctx.nav.projectFilter==="all"||i.project===ctx.nav.projectFilter)),run=execution(id);
 if(!issue||!run)return emptyState("Conversation unavailable","Start the issue in Working to create its conversation.");
 const history=run.conversationMessages??[];
 const selected=ctx.nav.tab||"all";
 const filtered=history.filter(m=>selected==="all"||String(m.attempt||0)===selected);
 const label=(attempt:number)=>attempt?"Attempt "+attempt:"Unattributed messages";
 let previous=-1;
 const transcript=filtered.map(m=>{const attempt=m.attempt||0;const separator=previous!==attempt?'<div role="separator" style="text-align:center;padding:12px;color:var(--subtle)">'+label(attempt)+'</div>':"";previous=attempt;return separator+renderMessage({author:m.from==="human"?"You":m.from,body:m.body});}).join("")||'<p class="wk-unavailable">No messages for this attempt.</p>';
 const options=[["all","All attempts"],...Array.from({length:run.attempt},(_,i)=>[String(i+1),label(i+1)]),...(history.some(m=>!m.attempt)?[["0","Unattributed messages"]]:[])];
 const filter='<div style="padding:8px 20px"><label>History <select id="issue-chat-attempt">'+options.map(([value,name])=>'<option value="'+value+'" '+(selected===value?"selected":"")+'>'+name+'</option>').join("")+'</select></label></div>';
 const groups=new Map<string,typeof run.runs>();
 for(const r of run.runs??[]){const key=r.agentId||r.agentName;groups.set(key,[...(groups.get(key)??[]),r]);}
 const monitor=[...groups.values()].map(rs=>{const last=rs[rs.length-1],sum=totals(rs);return '<details style="margin:8px 0"><summary>'+escapeHTML(last.agentName)+' · '+escapeHTML(last.harness)+'</summary><small>Input '+tokens(sum.input)+' · Output '+tokens(sum.output)+' · Cost '+money(sum.cost)+'</small></details>';}).join("");
 return renderChatView({title:issue.issueKey+" · "+issue.title,subtitle:enumLabel(issue.status)+" · Attempt "+run.attempt,messages:[],transcript:filter+transcript,welcome:'<p class="wk-unavailable">No collaboration messages yet.</p>',composer:'<div class="chat-bottom"><button data-home-issue="'+escapeHTML(id)+'">Open issue ↗</button>'+(issue.status==="DONE"?'<button data-reopen-issue="'+escapeHTML(id)+'">Reopen issue</button>':"")+monitor+'<small>'+ (issue.status==="DONE"?"Archived · Read-only":"Read-only · Message routing is not enabled yet")+'</small><small>Conversation history across execution attempts.</small></div>'});
 }
 if(ctx.nav.detail.startsWith("agent:")){
 const id=ctx.nav.detail.slice(6),c=conversation(id,ctx.nav.projectFilter),a=profiles(ctx.state).find(a=>a.id===id);
 const title=id==="group"?"Group":a?.name||"Agent";
 return renderChatView({title,subtitle:id==="group"?profiles(ctx.state).map(a=>a.name).join(" · "):a?.role+" · "+a?.harness,messages:c.messages,live:c.active?[{agent:c.active.harness,author:c.active.name,body:consoles[c.active.harness].output,blocks:consoles[c.active.harness].blocks,activity:consoles[c.active.harness].activity||"Waiting for native CLI…"}]:[],error:c.error,composer:renderChatComposer({id:"agent-chat-prompt",placeholder:"Message "+title+"…",running:c.running,disabled:c.running,send:"data-agent-send",stop:"data-agent-stop",hint:"Enter to send · Shift+Enter for a new line"}).replace('<div class="chat-bottom">','<div class="chat-bottom">'+renderSessionMonitor(ctx))});
 }
 if(!profiles(ctx.state).length&&ctx.nav.detail!=="Claude"&&ctx.nav.detail!=="Codex")return emptyState("No agents to chat with", "Create an agent in Team to start a conversation.", emptyAction("Go to Team", 'data-page="Team"', true), "chat");
 return renderConsole(ctx.nav.detail==="Claude"?"Claude":"Codex");
}
