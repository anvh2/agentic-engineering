import {useEffect,useLayoutEffect,useRef,useState} from "react";
import type {ViewContext} from "../view-context";
import {agentChatDrafts,agentDraftKey,conversation,dismissSide,liveIdOf,liveOf,loadThreads,profiles,restoreThread,selectedSummary,sendAgentChat,stopAgentChat,thread} from "../services/agent-chat";
import {agentChatAvatar} from "../services/chat-conversation";
import {renderChatView,updateChatStream} from "../components/chat-view";
import {renderChatComposer,resizeChatPrompt} from "../components/chat-composer";
import {renderPendingAttachments} from "../components/chat-attachments";
import {addAttachments,removeAttachment} from "../services/chat-attachments";
import {followDistance,syncJumpToLatest} from "../components/chat-actions";
import {markCommandReplies,renderSideQuestions} from "../pages/chat";
import {respondDecision,respondPermission} from "../services/harness-console";

const selection=new Map<string,string>();
const promptId="workspace-chat-prompt";
const notifyChat=()=>window.dispatchEvent(new Event("ae:daily-chat"));

/** A compact view onto the existing project conversation, not a second
 * runtime. Browsing another checkout does not move an existing agent session. */
export function WorkspaceChat({ctx,project}:{ctx:ViewContext;project:string}){
 const agents=profiles(ctx.state);
 const [chosen,setChosen]=useState(()=>selection.get(project)??"");
 const agent=agents.find(a=>a.id===chosen)??agents[0];
 const id=agent?.id??"";
 const [revision,setRevision]=useState(0),[problem,setProblem]=useState("");
 const [sending,setSending]=useState(false);
 const sendingKey=useRef("");
 const host=useRef<HTMLDivElement>(null);
 const shown=useRef("");
 const update=()=>setRevision(n=>n+1);
 const c=id?conversation(id,project):undefined;
 const summary=id?selectedSummary(id,project):undefined;
 const conversationId=id?thread(id,project).selected:"";
 const draft=id?agentDraftKey(id,project):"";
 const key=JSON.stringify([project,id,conversationId]);
 const loading=id&&(!thread(id,project).loaded||!c?.loaded)&&!c?.running;
 const repository=c?.repositoryDir??ctx.state.repos.find(r=>ctx.getProject(project)?.repos.includes(r.id))?.path??"";
 useEffect(()=>{if(id)void loadThreads(id,project,update)},[id,project]);
 useEffect(()=>{
  const listener=()=>{
   const node=host.current;
   if(!node||!id)return;
   const current=conversation(id,project),selected=thread(id,project).selected,liveId=liveIdOf(id,project,selected);
   if(current.active&&shown.current===JSON.stringify([project,id,selected])&&node.querySelector("[data-chat-live]")){
    const live=liveOf(id,project,selected);
    updateChatStream(node,liveId,live.output,live.activity,live.blocks,current.active.harness);
   }else update();
  };
  window.addEventListener("ae:daily-chat",listener);
  return()=>window.removeEventListener("ae:daily-chat",listener);
 },[id,project]);
 useLayoutEffect(()=>{
  const node=host.current;if(!node||!agent||!c)return;
  const same=shown.current===key;
  const old=node.querySelector<HTMLElement>(".chat-transcript"),scroll=old?.scrollTop??0;
  const follow=!same||!old||old.scrollHeight-scroll-old.clientHeight<followDistance;
  const field=node.querySelector<HTMLTextAreaElement>("#"+promptId);
  const caret=same&&field===document.activeElement&&field?[field.selectionStart,field.selectionEnd]:undefined;
  const live=c.active?liveOf(id,project,conversationId):undefined;
  node.innerHTML=renderChatView({
   messages:markCommandReplies(c.messages).map(m=>m.author==="You"||m.avatar?m:{...m,avatar:agentChatAvatar(m.author,agent.harness,undefined,agent.id)}),
   live:c.active&&live?[{agent:c.active.harness,id:liveIdOf(id,project,conversationId),author:c.active.name,command:c.active.command,avatar:agentChatAvatar(agent.name,agent.harness,undefined,agent.id),body:live.output,blocks:live.blocks,activity:live.activity||"Waiting for native CLI…"}]:[],
   aside:renderSideQuestions(c.side),error:c.error,
   welcome:loading?'<small class="ws-inline" role="status">Loading conversation…</small>':undefined,
   composer:summary?.archived?'<div class="chat-bottom"><button type="button" data-ws-restore>Restore conversation</button></div>':renderChatComposer({
    id:promptId,placeholder:"Message "+agent.name+"…",draft:agentChatDrafts.get(draft),running:c.running,steer:true,disabled:Boolean(loading)||(sending&&!c.running),send:"data-ws-send",stop:"data-ws-stop",attachments:renderPendingAttachments(draft)
   })
  });
  shown.current=key;
  if(summary?.archived)node.querySelector("[data-ws-restore]")?.setAttribute("title","Restore the selected project conversation: "+summary.title);
  const next=node.querySelector<HTMLTextAreaElement>("#"+promptId);
  if(next){resizeChatPrompt(next);if(caret){next.focus({preventScroll:true});next.setSelectionRange(caret[0],caret[1])}}
  const transcript=node.querySelector<HTMLElement>(".chat-transcript");
  if(transcript){transcript.scrollTop=follow?transcript.scrollHeight:scroll;syncJumpToLatest(transcript)}
 },[key,revision,sending,loading,summary?.archived,agent?.name]);
 const send=()=>{
  if(!id||loading||(sendingKey.current===key&&!c?.running)||summary?.archived)return;
  const field=host.current?.querySelector<HTMLTextAreaElement>("#"+promptId);
  const value=field?.value??"";
  sendingKey.current=key;setSending(true);setProblem("");
  const release=()=>{if(sendingKey.current===key){sendingKey.current="";setSending(false)}};
  void sendAgentChat(ctx.state,id,value,()=>{if(conversation(id,project).running)release();update();notifyChat()},project).catch(e=>setProblem(String(e))).finally(()=>{release();update();notifyChat()});
 };
 const attach=(files:File[])=>{if(files.length){void addAttachments(draft,files).then(setProblem).finally(update)}};
 if(!agent)return <small className="ws-inline">No agents available. Create an agent in Team.</small>;
 return <>
  <div className="ws-chat-scope">
   <select aria-label="Chat agent" value={id} onChange={e=>{selection.set(project,e.currentTarget.value);setChosen(e.currentTarget.value);setProblem("");setSending(false)}}>{agents.map(a=><option key={a.id} value={a.id}>{a.name}</option>)}</select>
   <small title={repository||"Default workspace"}>Project chat · {repository.split(/[/\\]/).filter(Boolean).pop()||"Default workspace"}</small>
   {summary?.title&&<small title={summary.title}>{summary.title}</small>}
  </div>
  {problem&&<small className="ws-inline daily-error" role="alert">{problem}</small>}
  <div className="ws-chat-host" ref={host}
   onInput={e=>{const field=e.target;if(field instanceof HTMLTextAreaElement&&field.id===promptId)agentChatDrafts.set(draft,field.value)}}
   onKeyDown={e=>{if(e.target instanceof HTMLTextAreaElement&&e.target.id===promptId&&e.key==="Enter"&&!e.shiftKey&&!e.nativeEvent.isComposing){e.preventDefault();send()}}}
   onChange={e=>{const field=e.target;if(field instanceof HTMLInputElement&&field.hasAttribute("data-chat-file")){attach(Array.from(field.files??[]));field.value=""}}}
   onPaste={e=>{if(e.target instanceof HTMLTextAreaElement&&e.target.id===promptId&&e.clipboardData.files.length){if(!e.clipboardData.getData("text/plain"))e.preventDefault();attach(Array.from(e.clipboardData.files))}}}
   onClick={e=>{
    const button=e.target instanceof Element?e.target.closest<HTMLButtonElement>("button"):null;if(!button)return;
    const d=button.dataset,liveId=button.closest<HTMLElement>("[data-chat-live]")?.dataset.chatLive;
    const run=(action:()=>void)=>{e.stopPropagation();action()};
    if("wsSend" in d)run(send);
    else if("wsStop" in d)run(()=>{void stopAgentChat(id,project).catch(e=>setProblem(String(e)))});
    else if("wsRestore" in d&&summary)run(()=>{void restoreThread(id,project,summary.id,update)});
    else if("chatAttach" in d)run(()=>host.current?.querySelector<HTMLInputElement>("input[data-chat-file]")?.click());
    else if(d.attachmentRemove)run(()=>{removeAttachment(draft,d.attachmentRemove!);update()});
    else if(d.sideDismiss)run(()=>{dismissSide(id,project,d.sideDismiss!);update()});
    else if(liveId&&d.permissionRequest&&d.permissionOption)run(()=>{void respondPermission(liveId,d.permissionRequest!,d.permissionOption!,()=>{update();notifyChat()})});
    else if(liveId&&(d.decisionSubmit||d.decisionSkip))run(()=>{void respondDecision(liveId,(d.decisionSubmit||d.decisionSkip)!,d.decisionSubmit?"accept":"decline",()=>{update();notifyChat()})});
   }}/>
 </>;
}
