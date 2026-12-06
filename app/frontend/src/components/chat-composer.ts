import {escapeHTML} from "./primitives";
export function renderChatComposer(o:{id:string;placeholder:string;draft?:string;running:boolean;disabled?:boolean;send:string;stop:string;toolbar?:string;hint?:string}){
 return `<div class="chat-bottom"><div class="chat-composer">${o.toolbar?`<div class="chat-toolbar">${o.toolbar}</div>`:""}<div class="chat-input-row"><textarea id="${o.id}" rows="1" placeholder="${escapeHTML(o.placeholder)}" ${o.running?"disabled":""}>${escapeHTML(o.draft||"")}</textarea>${o.running?`<button type="button" ${o.stop}>Stop</button>`:`<button type="button" class="primary" ${o.send} ${o.disabled?"disabled":""} aria-label="Send">↑</button>`}</div></div>${o.hint?`<small>${escapeHTML(o.hint)}</small>`:""}</div>`;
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
