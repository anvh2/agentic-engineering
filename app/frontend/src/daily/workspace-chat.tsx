import {useEffect,useLayoutEffect,useRef,useState} from "react";
import type {ViewContext} from "../view-context";
import {agentChatDrafts,agentDraftKey,conversation,dismissSide,liveIdOf,liveOf,loadThreads,newConversation,profiles,restoreThread,selectedSummary,sendAgentChat,stopAgentChat,thread} from "../services/agent-chat";
import {updateChatStream} from "../components/chat-view";
import {resizeChatPrompt} from "../components/chat-composer";
import {addAttachments,removeAttachment} from "../services/chat-attachments";
import {followDistance,syncJumpToLatest} from "../components/chat-actions";
import {renderAgentConversation,renderDirectCommands} from "../pages/chat";
import {escapeHTML} from "../components/primitives";
import {subscribeDocuments} from "../services/documents";
import {respondDecision,respondPermission} from "../services/harness-console";

const selection=new Map<string,string>();
const promptId="workspace-chat-prompt";
const notifyChat=()=>window.dispatchEvent(new Event("ae:daily-chat"));

/** A compact view onto the existing project conversation, not a second
 * runtime. Browsing another checkout does not move an existing agent session. */
export function WorkspaceChat({ctx,project,onClose}:{ctx:ViewContext;project:string;onClose:()=>void}){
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
 useEffect(()=>{if(id)void loadThreads(id,project,update)},[id,project]);
 useEffect(()=>subscribeDocuments(()=>update()),[]);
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
  const agentPicker='<select aria-label="Chat agent" data-ws-agent>'+agents.map(a=>'<option value="'+escapeHTML(a.id)+'" '+(a.id===id?'selected':'')+'>'+escapeHTML(a.name)+'</option>').join("")+'</select>';
  node.innerHTML=renderAgentConversation(ctx,id,project,{agentPicker,closeAction:'<button type="button" data-ws-close aria-label="Close chat panel" title="Close chat">×</button>',loading:Boolean(loading),disabled:Boolean(loading)||(sending&&!c.running)});
  shown.current=key;
  if(summary?.archived)node.querySelector('[data-conversation-action="restore"]')?.setAttribute("title","Restore the selected project conversation: "+summary.title);
  const next=node.querySelector<HTMLTextAreaElement>("#"+promptId);
  if(next){resizeChatPrompt(next);if(caret){next.focus({preventScroll:true});next.setSelectionRange(caret[0],caret[1])}}
  const transcript=node.querySelector<HTMLElement>(".chat-transcript");
  if(transcript){transcript.scrollTop=follow?transcript.scrollHeight:scroll;syncJumpToLatest(transcript)}
 },[key,revision,sending,loading,summary?.archived,summary?.title,agent?.name]);
 const send=()=>{
  if(!id||loading||(sendingKey.current===key&&!c?.running)||summary?.archived)return;
  const field=host.current?.querySelector<HTMLTextAreaElement>("#"+promptId);
  const value=field?.value??"";
  sendingKey.current=key;setSending(true);setProblem("");
  const release=()=>{if(sendingKey.current===key){sendingKey.current="";setSending(false)}};
  void sendAgentChat(ctx.state,id,value,()=>{if(conversation(id,project).running)release();update();notifyChat()},project).catch(e=>setProblem(String(e))).finally(()=>{release();update();notifyChat()});
 };
 const attach=(files:File[])=>{if(files.length){void addAttachments(draft,files).then(setProblem).finally(update)}};
 // The shared HTML composer is inserted by the renderer, not React.
 // Native change delegation handles its selects and file input reliably.
 useEffect(()=>{
  const node=host.current;if(!node)return;
  const change=(e:Event)=>{
   const field=e.target;
   if(field instanceof HTMLSelectElement&&field.hasAttribute("data-ws-agent")){
    if(!agents.some(a=>a.id===field.value))return;
    selection.set(project,field.value);setChosen(field.value);setProblem("");setSending(false);return;
   }
   if(field instanceof HTMLInputElement&&field.hasAttribute("data-chat-file")){attach(Array.from(field.files??[]));field.value=""}
  };
  node.addEventListener("change",change);return()=>node.removeEventListener("change",change);
 },[project,id,draft,agents.map(a=>a.id).join(",")]);
 if(!agent)return <><div className="ws-pane-head"><strong>Chat</strong><button className="ws-icon-button" aria-label="Close chat panel" onClick={onClose}>×</button></div><small className="ws-inline">No agents available. Create an agent in Team.</small></>;
 return <>
  {problem&&<small className="ws-inline daily-error" role="alert">{problem}</small>}
  <div className="ws-chat-host" ref={host}
   onInput={e=>{const field=e.target;if(field instanceof HTMLTextAreaElement&&field.id===promptId){agentChatDrafts.set(draft,field.value);const options=host.current?.querySelector("#direct-command-options");if(options)options.innerHTML=renderDirectCommands(id,project,field.value)}}}
   onKeyDown={e=>{
    if(!(e.target instanceof HTMLTextAreaElement)||e.target.id!==promptId||e.shiftKey||e.nativeEvent.isComposing)return;
    const options=host.current?.querySelector("#direct-command-options"),buttons=Array.from(options?.querySelectorAll<HTMLButtonElement>("button")??[]);
    if(buttons.length){
     const selected=Math.max(0,buttons.findIndex(b=>b.getAttribute("aria-selected")==="true"));
     if(e.key==="ArrowDown"||e.key==="ArrowUp"){e.preventDefault();const next=(selected+(e.key==="ArrowDown"?1:-1)+buttons.length)%buttons.length;buttons.forEach((b,i)=>b.setAttribute("aria-selected",String(i===next)));buttons[next].scrollIntoView?.({block:"nearest"});return}
     if(e.key==="Escape"){e.preventDefault();if(options)options.innerHTML="";return}
     if(e.key==="Tab"||(e.key==="Enter"&&e.target.value.trim()!=="/"+buttons[selected].dataset.directCommand)){e.preventDefault();buttons[selected].click();return}
    }
    if(e.key==="Enter"){e.preventDefault();send()}
   }}

   onPaste={e=>{if(e.target instanceof HTMLTextAreaElement&&e.target.id===promptId&&e.clipboardData.files.length){if(!e.clipboardData.getData("text/plain"))e.preventDefault();attach(Array.from(e.clipboardData.files))}}}
   onDragOver={e=>{if(e.dataTransfer.types.includes("Files"))e.preventDefault()}}
   onDrop={e=>{if(e.dataTransfer.files.length){e.preventDefault();attach(Array.from(e.dataTransfer.files))}}}
   onClick={e=>{
    const button=e.target instanceof Element?e.target.closest<HTMLButtonElement>("button"):null;if(!button)return;
    const d=button.dataset,liveId=button.closest<HTMLElement>("[data-chat-live]")?.dataset.chatLive;
    const run=(action:()=>void)=>{e.stopPropagation();action()};
    if("wsSend" in d)run(send);
    else if("wsStop" in d)run(()=>{void stopAgentChat(id,project).catch(e=>setProblem(String(e)))});
    else if("wsClose" in d)run(onClose);
    else if("newConversation" in d)run(()=>{void newConversation(id,project,update)});
    else if(d.directCommand)run(()=>{const field=host.current?.querySelector<HTMLTextAreaElement>("#"+promptId);if(field){field.value="/"+d.directCommand+" ";field.focus();field.dispatchEvent(new Event("input",{bubbles:true}))}});
    else if(d.conversationAction==="restore"&&summary)run(()=>{void restoreThread(id,project,summary.id,update)});
    else if("chatAttach" in d)run(()=>host.current?.querySelector<HTMLInputElement>("input[data-chat-file]")?.click());
    else if(d.attachmentRemove)run(()=>{removeAttachment(draft,d.attachmentRemove!);update()});
    else if(d.sideDismiss)run(()=>{dismissSide(id,project,d.sideDismiss!);update()});
    else if(liveId&&d.permissionRequest&&d.permissionOption)run(()=>{void respondPermission(liveId,d.permissionRequest!,d.permissionOption!,()=>{update();notifyChat()})});
    else if(liveId&&(d.decisionSubmit||d.decisionSkip))run(()=>{void respondDecision(liveId,(d.decisionSubmit||d.decisionSkip)!,d.decisionSubmit?"accept":"decline",()=>{update();notifyChat()})});
   }}/>
 </>;
}
