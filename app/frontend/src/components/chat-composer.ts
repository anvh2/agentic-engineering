import {escapeHTML} from "./primitives";
const attachIcon='<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m21 11-8.6 8.6a5 5 0 0 1-7-7l8.5-8.6a3.3 3.3 0 0 1 4.7 4.7l-8.6 8.6a1.7 1.7 0 0 1-2.4-2.4l7.9-7.9"/></svg>';
/** The message composer. With steer, the Owner keeps typing while the agent
 * works: Send stays next to Stop and goes into the running turn. attachments
 * shows the files waiting to be sent and adds an attach button. */
export function renderChatComposer(o:{id:string;placeholder:string;draft?:string;running:boolean;disabled?:boolean;send:string;stop:string;toolbar?:string;hint?:string;steer?:boolean;attachments?:string}){
 const typing=!o.running||o.steer;
 const attach=o.attachments!==undefined?`<button type="button" class="chat-attach" data-chat-attach aria-label="Attach files" title="Attach images or files">${attachIcon}</button><input type="file" multiple hidden data-chat-file aria-hidden="true" tabindex="-1">`:"";
 const send=`<button type="button" class="primary" ${o.send} ${o.disabled?"disabled":""} aria-label="${o.running?"Send to the running turn":"Send"}" title="${o.running?"Send now · the agent takes it while it works":"Send"}">↑</button>`;
 const stop=`<button type="button" ${o.stop}>Stop</button>`;
 const actions=o.running?(o.steer?stop+send:stop):send;
 return `<div class="chat-bottom"><div class="chat-composer">${o.toolbar?`<div class="chat-toolbar">${o.toolbar}</div>`:""}${o.attachments??""}<div class="chat-input-row">${attach}<textarea id="${o.id}" rows="1" placeholder="${escapeHTML(o.placeholder)}" ${typing?"":"disabled"}>${escapeHTML(o.draft||"")}</textarea>${actions}</div></div>${o.hint?`<small>${escapeHTML(o.hint)}</small>`:""}</div>`;
}

export function resizeChatPrompt(field:HTMLTextAreaElement){
 const style=getComputedStyle(field);
 const lineHeight=parseFloat(style.lineHeight)||20;
 const padding=parseFloat(style.paddingTop)+parseFloat(style.paddingBottom);
 const border=parseFloat(style.borderTopWidth)+parseFloat(style.borderBottomWidth);
 const maxHeight=lineHeight*10+padding+border;
 field.style.height="auto";
 const height=field.scrollHeight+border;
 field.style.height=Math.min(height,maxHeight)+"px";
 field.style.overflowY=height>maxHeight?"auto":"hidden";
}
