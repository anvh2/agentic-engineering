/** A file the Owner added to the composer and has not sent yet. data is its
 * base64 content; preview is a data URL for images shown in the chat. */
export interface PendingAttachment {id:string;name:string;mime:string;size:number;data:string;preview?:string}
/** A file shown with a sent message. */
export interface AttachmentView {name:string;mime:string;size:number;preview?:string}

// The same bounds the desktop applies to one message.
export const maxAttachments=10;
export const maxAttachmentBytes=20<<20;
export const maxAttachmentsBytes=40<<20;
const previewLimit=5<<20;

/** Files waiting in each composer, keyed like its draft. */
export const pendingAttachments=new Map<string,PendingAttachment[]>();
// Image previews of files sent in this session, so a sent message keeps its
// thumbnail after the conversation is read again from history.
const previews=new Map<string,string>();
const previewKey=(name:string,size:number)=>name+"\u0000"+size;

let counter=0;
function read(file:File):Promise<PendingAttachment>{
 return new Promise((resolve,reject)=>{
  const reader=new FileReader();
  reader.onerror=()=>reject(reader.error??new Error("Could not read "+file.name));
  reader.onload=()=>{
   const url=String(reader.result??"");
   const comma=url.indexOf(",");
   const mime=file.type||"application/octet-stream";
   const image=mime.startsWith("image/")&&file.size<=previewLimit;
   resolve({id:"a"+(++counter),name:file.name||"pasted-"+counter+extension(mime),mime,size:file.size,data:comma>=0?url.slice(comma+1):"",preview:image?url:undefined});
  };
  reader.readAsDataURL(file);
 });
}
function extension(mime:string){const sub=mime.split("/")[1]?.split(/[+;]/)[0];return sub?"."+sub.replace("jpeg","jpg"):""}

/** Adds files to a composer. It returns a problem to show when some were not
 * added because they break a limit; the others are kept. */
export async function addAttachments(key:string,files:Iterable<File>):Promise<string>{
 const list=pendingAttachments.get(key)??[];
 const problems:string[]=[];
 for(const file of files){
  const total=list.reduce((sum,a)=>sum+a.size,0);
  if(list.length>=maxAttachments){problems.push("Attach at most "+maxAttachments+" files to one message.");break}
  if(file.size>maxAttachmentBytes){problems.push(file.name+" is larger than "+(maxAttachmentBytes>>20)+" MB.");continue}
  if(total+file.size>maxAttachmentsBytes){problems.push("The attachments together would be larger than "+(maxAttachmentsBytes>>20)+" MB.");break}
  try{list.push(await read(file))}catch(error){problems.push(String(error))}
 }
 if(list.length)pendingAttachments.set(key,list);
 return problems.join(" ");
}
export function removeAttachment(key:string,id:string){
 const list=(pendingAttachments.get(key)??[]).filter(a=>a.id!==id);
 if(list.length)pendingAttachments.set(key,list);else pendingAttachments.delete(key);
}
/** Takes the files out of a composer for sending. */
export function takeAttachments(key:string):PendingAttachment[]{
 const list=pendingAttachments.get(key)??[];
 pendingAttachments.delete(key);
 for(const a of list)if(a.preview)previews.set(previewKey(a.name,a.size),a.preview);
 return list;
}
/** Puts files back into a composer, ahead of any added since. */
export function restoreAttachments(key:string,list:PendingAttachment[]){
 if(list.length)pendingAttachments.set(key,[...list,...(pendingAttachments.get(key)??[])]);
}
export const asView=(a:PendingAttachment):AttachmentView=>({name:a.name,mime:a.mime,size:a.size,preview:a.preview});
/** The view of a stored attachment, with its preview if it was sent here. */
export const storedView=(name:string,mime:string,size:number):AttachmentView=>({name,mime,size,preview:previews.get(previewKey(name,size))});
/** What the desktop takes for one file. */
export const asPayload=(a:PendingAttachment)=>({name:a.name,mime_type:a.mime,data:a.data});
