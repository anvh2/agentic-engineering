// Project documents: the typed adapter over the ProjectDocuments binding,
// shared by the Documents view in Context and the plan cards in Chat. Both
// read the same stored revisions; the chat keeps no copy of a document.
import {ApproveDocument,ConversationDocuments,CreateDocument,DocumentTemplates,GetDocument,ListDocuments,UpdateDocument} from "../wailsjs/go/cmd/ProjectDocuments";
import type {document} from "../wailsjs/go/models";
import {EventsOn} from "../wailsjs/runtime/runtime";

export type DocumentSummary=document.Summary;
export type ProjectDocument=document.Document;
export type DocumentRevision=document.Revision;
export type ShownRevision=document.Shown;
export type DocumentTemplate=document.Template;

export const documentTypes=["PLAN","DESIGN","DECISION","SPECIFICATION","GUIDELINE","RETROSPECTIVE","GENERAL"] as const;
/** documentOrder is the order documents are read in: the plan, what it rests
 * on, then what came of it. */
export const documentOrder=["PLAN","DESIGN","DECISION","SPECIFICATION","GUIDELINE","GENERAL","REPORT","RETROSPECTIVE"] as const;
export function byReadingOrder(a:{id:number;type:string},b:{id:number;type:string}):number{
 const rank=(type:string)=>{const at=documentOrder.findIndex(t=>t===type);return at<0?documentOrder.indexOf("GENERAL"):at;};
 return rank(a.type)-rank(b.type)||a.id-b.id;
}
export const typeLabel=(type:string)=>type?type[0]+type.slice(1).toLowerCase():"";

const hasBackend=()=>Boolean((window as unknown as {go?:{cmd?:{ProjectDocuments?:unknown}}}).go?.cmd?.ProjectDocuments);

export const listDocuments=(project:number,type:string,text:string)=>hasBackend()?ListDocuments(project,type==="ALL"?"":type,text).then(rows=>rows??[]):Promise.resolve([] as DocumentSummary[]);
export const getDocument=(id:number,revision=0)=>GetDocument(id,revision);
export const createDocument=(project:number,objective:number,type:string,title:string,content:string)=>CreateDocument(project,objective,type,title,content);
export const updateDocument=(id:number,base:number,title:string,content:string,note:string)=>UpdateDocument(id,base,title,content,note);
export const approveDocument=(id:number,revision:number)=>ApproveDocument(id,revision);
export const documentTemplates=()=>hasBackend()?DocumentTemplates().then(rows=>rows??[]):Promise.resolve([] as DocumentTemplate[]);

/** approval says where a document stands for the Owner. A document of an
 * objective is approved with it; a report describes finished work. */
export function approval(d:{type?:string;revision:number;approved_revision:number;objective_key?:string}):{label:string;status:string}{
 if(d.type==="REPORT"||d.type==="RETROSPECTIVE")return {label:"Record",status:"RECORD"};
 const by=d.objective_key?" with "+d.objective_key:"";
 if(!d.approved_revision)return {label:"Awaiting approval"+by,status:"PENDING"};
 if(d.approved_revision===d.revision)return {label:"Approved"+by,status:"APPROVED"};
 return {label:"Revision "+d.revision+" is newer · "+d.approved_revision+" approved"+by,status:"PENDING"};
}

// A refused write comes back as a short public reason; a conflict means
// someone stored a newer revision first.
export function documentError(error:unknown,action:string):string{
 const text=String(error instanceof Error?error.message:error);
 if(/conflict|changed|not the latest/i.test(text))return "A newer revision was stored while you were editing. Reload the document and apply your change to the latest revision.";
 return "Could not "+action+". "+text;
}

// Plan cards of a direct conversation, cached by conversation id.
interface Cards {shown:ShownRevision[];loading?:Promise<void>;loaded:boolean;error:string}
const cards=new Map<string,Cards>();
/** What changed: the cards of a conversation, or a document. */
export type DocumentChange="cards"|"documents";
const listeners=new Set<(change:DocumentChange)=>void>();
const changed=(change:DocumentChange)=>listeners.forEach(listener=>listener(change));
export function subscribeDocuments(listener:(change:DocumentChange)=>void){listeners.add(listener);return()=>{listeners.delete(listener)};}

export function conversationCards(conversationId:string):Cards{
 let entry=cards.get(conversationId);
 if(!entry){entry={shown:[],loaded:false,error:""};cards.set(conversationId,entry);}
 if(!entry.loaded&&!entry.loading&&/^\d+$/.test(conversationId)&&hasBackend())void loadCards(conversationId);
 return entry;
}

export function loadCards(conversationId:string):Promise<void>{
 const entry=cards.get(conversationId)??{shown:[],loaded:false,error:""};
 cards.set(conversationId,entry);
 entry.loading=ConversationDocuments(Number(conversationId)).then(rows=>{entry.shown=rows??[];entry.error="";}).catch(error=>{entry.error=String(error);}).finally(()=>{entry.loaded=true;entry.loading=undefined;changed("cards");});
 return entry.loading;
}

let subscribed=false;
/** watchDocuments refreshes the cached cards when a document changes, or an
 * objective whose approval covers it. */
export function watchDocuments(){
 if(subscribed||!hasBackend())return;
 subscribed=true;
 const refresh=()=>{for(const id of cards.keys())void loadCards(id);changed("documents");};
 EventsOn("project-documents",refresh);
 EventsOn("project-objectives",refresh);
}

// A turn may write a plan; its cards are read again when the turn ends.
export function refreshCards(conversationId:string){if(cards.has(conversationId))void loadCards(conversationId);}
