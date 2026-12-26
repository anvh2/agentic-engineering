// Project documents: the typed adapter over the ProjectDocuments binding,
// shared by the Documents view in Context and the plan cards in Chat. Both
// read the same stored revisions; the chat keeps no copy of a document.
import {ApproveDocument,ConversationDocuments,CreateDocument,DocumentTemplates,GetDocument,ListDocuments,OrchestratePlan,UpdateDocument} from "../wailsjs/go/cmd/ProjectDocuments";
import type {document} from "../wailsjs/go/models";
import {EventsOn} from "../wailsjs/runtime/runtime";

export type DocumentSummary=document.Summary;
export type ProjectDocument=document.Document;
export type DocumentRevision=document.Revision;
export type ShownRevision=document.Shown;
export type DocumentTemplate=document.Template;

export const documentTypes=["PLAN","DESIGN","DECISION","SPECIFICATION","GUIDELINE","RETROSPECTIVE","GENERAL"] as const;
export const typeLabel=(type:string)=>type?type[0]+type.slice(1).toLowerCase():"";

const hasBackend=()=>Boolean((window as unknown as {go?:{cmd?:{ProjectDocuments?:unknown}}}).go?.cmd?.ProjectDocuments);

export const listDocuments=(project:number,type:string,text:string)=>hasBackend()?ListDocuments(project,type==="ALL"?"":type,text).then(rows=>rows??[]):Promise.resolve([] as DocumentSummary[]);
export const getDocument=(id:number,revision=0)=>GetDocument(id,revision);
export const createDocument=(project:number,type:string,title:string,content:string)=>CreateDocument(project,type,title,content);
export const updateDocument=(id:number,base:number,title:string,content:string,note:string)=>UpdateDocument(id,base,title,content,note);
export const approveDocument=(id:number,revision:number)=>ApproveDocument(id,revision);
export const orchestratePlan=(id:number,state:"RUNNING"|"PAUSED"|"STOPPED")=>OrchestratePlan(id,state);
export const documentTemplates=()=>hasBackend()?DocumentTemplates().then(rows=>rows??[]):Promise.resolve([] as DocumentTemplate[]);

/** approval says where a document stands for the Owner. */
export function approval(d:{revision:number;approved_revision:number}):{label:string;status:string}{
 if(!d.approved_revision)return {label:"Awaiting approval",status:"PENDING"};
 if(d.approved_revision===d.revision)return {label:"Approved",status:"APPROVED"};
 return {label:"Revision "+d.revision+" awaits approval · "+d.approved_revision+" approved",status:"PENDING"};
}

export const orchestrationLabel=(state:string)=>({IDLE:"Not started",RUNNING:"Running",PAUSED:"Paused",STOPPED:"Stopped"} as Record<string,string>)[state]||state;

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
/** What changed: the cards of a conversation, a document, or an issue a
 * plan may track. */
export type DocumentChange="cards"|"documents"|"issues";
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

// Plans shown in Chat with their issues, cached by document id for the
// orchestration cards; read again when a document or an issue changes.
interface CachedPlan {doc?:ProjectDocument;loading?:Promise<void>;stale:boolean}
const plans=new Map<number,CachedPlan>();
/** planDocument returns the cached latest revision of a plan with its issues
 * and starts a read when there is none or it is stale. */
export function planDocument(id:number):ProjectDocument|undefined{
 let entry=plans.get(id);
 if(!entry){entry={stale:true};plans.set(id,entry);}
 if(entry.stale&&!entry.loading&&hasBackend())void loadPlan(id);
 return entry.doc;
}
function loadPlan(id:number):Promise<void>{
 const entry=plans.get(id)??{stale:true};
 plans.set(id,entry);entry.stale=false;
 entry.loading=GetDocument(id,0).then(doc=>{entry.doc=doc;}).catch(()=>{}).finally(()=>{entry.loading=undefined;if(entry.stale)void loadPlan(id);else changed("cards");});
 return entry.loading;
}
function stalePlans(){for(const [id,entry] of plans){entry.stale=true;if(!entry.loading)void loadPlan(id);}}

let subscribed=false;
/** watchDocuments refreshes the cached cards and plans when a document or
 * an issue changes. */
export function watchDocuments(){
 if(subscribed||!hasBackend())return;
 subscribed=true;
 EventsOn("project-documents",()=>{for(const id of cards.keys())void loadCards(id);stalePlans();changed("documents");});
 EventsOn("issue-execution",()=>{stalePlans();changed("issues");});
}

// A turn may write a plan; its cards are read again when the turn ends.
export function refreshCards(conversationId:string){if(cards.has(conversationId))void loadCards(conversationId);}

export function kickoffText(key:string,revision:number):string{
 return "I approved revision "+revision+" of "+key+". Break it into issues with `antra issue create --plan "+key+"` (dependencies with --depends-on) and "+
  "assign each a developer and a different reviewer from the team (`antra agent list`). Antra starts each issue when its dependencies are done and tells you here "+
  "when one is reviewed, accepted, fails or stops. Make routine, reversible decisions yourself and say what you chose; ask me only for what is mine to decide. "+
  "A change of scope needs a new revision first.";
}
