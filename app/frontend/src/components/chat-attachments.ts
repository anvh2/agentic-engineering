import {escapeHTML} from "./primitives";
import {asView,pendingAttachments,type AttachmentView} from "../services/chat-attachments";

export function sizeLabel(bytes:number){
 if(bytes<1024)return bytes+" B";
 if(bytes<1<<20)return Math.round(bytes/1024)+" KB";
 return (bytes/(1<<20)).toFixed(bytes<10<<20?1:0)+" MB";
}
const fileIcon='<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/></svg>';
function chip(a:AttachmentView,remove=""){
 const thumb=a.preview?'<img src="'+escapeHTML(a.preview)+'" alt="" loading="lazy">':'<span class="chat-attachment-icon">'+fileIcon+'</span>';
 return '<span class="chat-attachment'+(a.preview?" image":"")+'" title="'+escapeHTML(a.name+" · "+(a.mime||"file")+" · "+sizeLabel(a.size))+'">'+thumb+'<span class="chat-attachment-name">'+escapeHTML(a.name)+'</span><small>'+escapeHTML(sizeLabel(a.size))+'</small>'+remove+'</span>';
}
/** The files waiting in a composer, each with a remove button. */
export function renderPendingAttachments(key:string){
 const list=pendingAttachments.get(key)??[];
 if(!list.length)return "";
 return '<div class="chat-attachments pending" aria-label="Attached files">'+list.map(a=>chip(asView(a),'<button type="button" data-attachment-remove="'+escapeHTML(a.id)+'" aria-label="Remove '+escapeHTML(a.name)+'" title="Remove">×</button>')).join("")+'</div>';
}
/** The files sent with a message. */
export function renderAttachments(list:AttachmentView[]=[]){
 return list.length?'<div class="chat-attachments" aria-label="Attached files">'+list.map(a=>chip(a)).join("")+'</div>':"";
}
