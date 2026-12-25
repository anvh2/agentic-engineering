// The Documents view in Context: the project's plans, designs, decisions and
// other Markdown documents, their revisions, approval and the issues and
// conversations that refer to them. Documents are stored by Antra, never in
// the repository.
import "../components/documents.css";
import {escapeHTML as esc} from "../components/primitives";
import {renderMarkdown} from "../services/markdown";
import {dbId} from "../services/views";
import {approval,approveDocument,refreshCards,createDocument,documentError,documentTemplates,documentTypes,getDocument,kickoffText,listDocuments,orchestratePlan,orchestrationLabel,typeLabel,updateDocument,type DocumentSummary,type DocumentTemplate,type ProjectDocument} from "../services/documents";
import {expandedPlanCards} from "../components/plan-card";
import type {ViewContext} from "../view-context";

type Mode="view"|"edit"|"create";
interface Draft {title:string;content:string;note:string;base:number;type:string;template:string}

/** The view's state, kept across renders like the other Context pages. */
export const documentsView={
 type:"ALL",query:"",project:"",
 list:[] as DocumentSummary[],listKey:"",loading:false,error:"",
 selected:0,revision:0,doc:undefined as ProjectDocument|undefined,docKey:"",docError:"",
 mode:"view" as Mode,draft:{title:"",content:"",note:"",base:0,type:"PLAN",template:""} as Draft,
 templates:[] as DocumentTemplate[],templatesLoaded:false,
 busy:false,notice:"",kickoff:undefined as {agent:string;project:string;conversation:string;key:string;revision:number}|undefined,
};
const view=documentsView;

/** Where the Owner goes from a document: back to its chat, or into a plan. */
export type DocumentsTarget=
 | {kind:"documents";project:string;id:number;revision?:number;edit?:boolean}
 | {kind:"chat";agent:string;project:string;conversation:string;send?:string};
export const navigateDocuments=(target:DocumentsTarget)=>window.dispatchEvent(new CustomEvent("ae:documents-navigate",{detail:target}));

/** documentsProject is the project the view shows: the selected one, or the
 * Owner's choice while all projects are selected. */
export function documentsProject(ctx:ViewContext):string{
 if(ctx.nav.projectFilter!=="all")return ctx.nav.projectFilter;
 if(view.project&&ctx.state.projects.some(p=>p.id===view.project))return view.project;
 return ctx.state.projects[0]?.id??"";
}

let rerender=()=>{};
const fail=(error:unknown,action:string)=>{view.busy=false;view.notice=documentError(error,action);rerender();};

function loadList(project:string){
 const key=JSON.stringify([project,view.type,view.query]);
 if(view.listKey===key||!dbId(project))return;
 view.listKey=key;view.loading=true;
 listDocuments(dbId(project),view.type,view.query).then(rows=>{
  if(view.listKey!==key)return;
  view.list=rows;view.error="";
  if(!view.selected&&rows.length&&view.mode==="view")view.selected=rows[0].id;
 }).catch(error=>{if(view.listKey===key)view.error=documentError(error,"load the documents")}).finally(()=>{if(view.listKey===key){view.loading=false;rerender();}});
}

function loadDocument(){
 const key=view.selected+":"+view.revision;
 if(!view.selected||view.docKey===key)return;
 view.docKey=key;
 getDocument(view.selected,view.revision).then(doc=>{if(view.docKey===key){view.doc=doc;view.docError="";}}).catch(error=>{if(view.docKey===key){view.doc=undefined;view.docError=documentError(error,"open the document")}}).finally(()=>{if(view.docKey===key)rerender();});
}

function loadTemplates(){
 if(view.templatesLoaded)return;
 view.templatesLoaded=true;
 documentTemplates().then(rows=>{view.templates=rows;rerender();}).catch(()=>{view.templatesLoaded=false;});
}

/** reloadDocuments reads the list and the open document again. */
export function reloadDocuments(){view.listKey="";view.docKey="";}

const when=(value:unknown)=>{const at=Date.parse(String(value??""));return Number.isFinite(at)?new Date(at).toLocaleString():"";};
const chip=(label:string,state:string)=>'<span class="docs-chip" data-state="'+esc(state)+'">'+esc(label)+'</span>';

function renderList(project:string,ctx:ViewContext):string{
 const projects=ctx.nav.projectFilter==="all"&&ctx.state.projects.length>1?'<label class="docs-field"><span>Project</span><select data-doc-project>'+ctx.state.projects.map(p=>'<option value="'+esc(p.id)+'"'+(p.id===project?" selected":"")+'>'+esc(p.name)+'</option>').join("")+'</select></label>':"";
 const filters='<div class="docs-filters">'+projects+'<input type="search" placeholder="Search documents" aria-label="Search documents" data-doc-search value="'+esc(view.query)+'">'+
  '<select aria-label="Document type" data-doc-type>'+["ALL",...documentTypes].map(t=>'<option value="'+t+'"'+(t===view.type?" selected":"")+'>'+(t==="ALL"?"All types":typeLabel(t))+'</option>').join("")+'</select></div>';
 const rows=view.list.map(d=>{
  const state=approval(d);
  return '<button type="button" class="docs-row" data-doc-select="'+d.id+'" aria-current="'+(d.id===view.selected&&view.mode!=="create")+'">'+
   '<span class="docs-row-head"><strong>'+esc(d.title)+'</strong>'+chip(state.status==="APPROVED"?"Approved":"Pending",state.status)+'</span>'+
   '<small>'+esc(d.key)+' · '+esc(typeLabel(d.type))+' · Revision '+d.revision+(d.updated_at?' · '+esc(when(d.updated_at)):"")+'</small>'+
   (d.snippet?'<small class="docs-snippet">'+esc(d.snippet)+'</small>':"")+'</button>';
 }).join("");
 const empty=view.loading&&!view.list.length?'<small class="docs-empty">Loading documents…</small>':view.error?'<div class="docs-error" role="alert">'+esc(view.error)+'</div>':!view.list.length?'<small class="docs-empty">'+(view.query||view.type!=="ALL"?"No documents match.":"No documents yet. Ask the Lead for a plan in Chat, or create one from a template.")+'</small>':"";
 return '<aside class="docs-list" aria-label="Documents">'+filters+'<div class="docs-rows">'+rows+empty+'</div></aside>';
}

function renderCreate():string{
 const d=view.draft;
 const templates=view.templates.filter(t=>t.type===d.type||t.custom&&t.type==="GENERAL");
 return '<section class="docs-detail docs-editor" aria-label="New document"><header class="docs-detail-head"><div><h2>New document</h2><small>Stored in Antra for this project, not in the repository</small></div></header>'+
  '<div class="docs-form"><label class="docs-field"><span>Type</span><select data-doc-draft-type>'+documentTypes.map(t=>'<option value="'+t+'"'+(t===d.type?" selected":"")+'>'+typeLabel(t)+'</option>').join("")+'</select></label>'+
  '<label class="docs-field"><span>Template</span><select data-doc-template>'+'<option value="">Blank</option>'+templates.map(t=>'<option value="'+esc(t.name)+'"'+(t.name===d.template?" selected":"")+'>'+esc(t.name)+(t.custom?" (custom)":"")+'</option>').join("")+'</select></label>'+
  '<label class="docs-field docs-wide"><span>Title</span><input data-doc-draft="title" value="'+esc(d.title)+'" maxlength="200" placeholder="What this document is about"></label></div>'+
  '<textarea class="docs-markdown" spellcheck="false" aria-label="Markdown" data-doc-draft="content">'+esc(d.content)+'</textarea>'+
  notice()+'<footer class="docs-actions"><button type="button" data-doc-cancel>Cancel</button><button type="button" class="primary" data-doc-create'+(view.busy?" disabled":"")+'>Create document</button></footer></section>';
}

function renderEdit(doc:ProjectDocument):string{
 const d=view.draft;
 return '<section class="docs-detail docs-editor" aria-label="Edit '+esc(doc.key)+'"><header class="docs-detail-head"><div><h2>'+esc(doc.key)+' · New revision</h2><small>Based on revision '+d.base+'. Saving keeps every earlier revision'+(doc.approved_revision?"; the new revision needs your approval again.":".")+'</small></div></header>'+
  '<label class="docs-field docs-wide"><span>Title</span><input data-doc-draft="title" value="'+esc(d.title)+'" maxlength="200"></label>'+
  '<textarea class="docs-markdown" spellcheck="false" aria-label="Markdown" data-doc-draft="content">'+esc(d.content)+'</textarea>'+
  '<label class="docs-field docs-wide"><span>What changed</span><input data-doc-draft="note" value="'+esc(d.note)+'" maxlength="2000" placeholder="Optional note for the revision history"></label>'+
  notice()+'<footer class="docs-actions"><button type="button" data-doc-cancel>Cancel</button><button type="button" class="primary" data-doc-save'+(view.busy?" disabled":"")+'>Save revision</button></footer></section>';
}

function notice():string{
 if(!view.notice)return "";
 const kickoff=view.kickoff?'<button type="button" data-doc-kickoff>Ask the Lead to start</button>':"";
 return '<div class="docs-notice" role="status">'+esc(view.notice)+kickoff+'</div>';
}

function renderDetail(doc:ProjectDocument):string{
 const shown=doc.shown,latest=shown.number===doc.revision,state=approval(doc);
 const plan=doc.type==="PLAN";
 const status=shown.approved_at?chip("Approved by "+(shown.approved_by||"Owner"),"APPROVED"):latest?chip("Awaiting your approval","PENDING"):chip("Superseded by revision "+doc.revision,"SUPERSEDED");
 const actions=[
  latest?'<button type="button" data-doc-edit>Edit Markdown</button>':'<button type="button" data-doc-revision="0">View latest</button>',
  latest&&!shown.approved_at?'<button type="button" class="primary" data-doc-approve="'+shown.number+'"'+(view.busy?" disabled":"")+'>Approve revision '+shown.number+'</button>':"",
  plan&&doc.approved_revision&&doc.orchestration==="RUNNING"?'<button type="button" data-doc-orchestrate="PAUSED">Pause</button><button type="button" data-doc-orchestrate="STOPPED">Stop</button>':"",
  plan&&doc.approved_revision&&(doc.orchestration==="PAUSED"||doc.orchestration==="STOPPED")?'<button type="button" data-doc-orchestrate="RUNNING">Resume</button>':"",
 ].join("");
 const origin=doc.conversations.find(c=>c.id===doc.conversation_id)??doc.conversations[0];
 const facts=[
  ["Type",typeLabel(doc.type)],["Revision",shown.number+" of "+doc.revision],["Approval",state.label],
  ...(plan?[["Orchestration",orchestrationLabel(doc.orchestration)]]:[]),
  ["Author",doc.author],["Updated",when(doc.updated_at)],["Sync",doc.sync==="LOCAL"?"Local · not synced":doc.sync],
 ].map(([k,v])=>'<div><dt>'+esc(k)+'</dt><dd>'+esc(v)+'</dd></div>').join("");
 const history=doc.revisions.slice().reverse().map(r=>'<li><button type="button" class="docs-revision" data-doc-revision="'+r.number+'" aria-current="'+(r.number===shown.number)+'"><span><strong>Revision '+r.number+'</strong>'+(r.approved_at?chip("Approved","APPROVED"):"")+'</span><small>'+esc(r.author)+(r.actor==="RUNTIME"?" · agent":"")+' · '+esc(when(r.created_at))+'</small>'+(r.note?'<small>'+esc(r.note)+'</small>':"")+'</button></li>').join("");
 const issues=doc.issues.length?doc.issues.map(i=>'<li><button type="button" class="docs-link" data-doc-issue="'+i.id+'" data-doc-issue-project="'+doc.project_id+'"><span><strong>'+esc(i.key)+'</strong> '+esc(i.title)+'</span><small>'+esc(i.status)+' · revision '+i.revision+(i.depends_on?.length?' · after '+esc(i.depends_on.join(", ")):"")+'</small></button></li>').join(""):'<li><small>No issues yet. After approval the Lead breaks the plan into issues.</small></li>';
 const conversations=doc.conversations.length?doc.conversations.map(c=>'<li><button type="button" class="docs-link" data-doc-chat="'+c.id+'" data-doc-chat-agent="'+c.agent_id+'" data-doc-chat-project="'+c.project_id+'"><span>Conversation '+c.id+(c.id===doc.conversation_id?" · origin":"")+'</span><small>Revision '+c.revision+' · '+esc(when(c.created_at))+'</small></button></li>').join(""):'<li><small>Not discussed in a conversation.</small></li>';
 return '<section class="docs-detail" aria-label="'+esc(doc.key)+'"><header class="docs-detail-head"><div><small>'+esc(doc.key)+' · '+esc(typeLabel(doc.type))+'</small><h2>'+esc(shown.title||doc.title)+'</h2>'+status+'</div><div class="docs-actions">'+actions+
  (origin?'<button type="button" data-doc-chat="'+origin.id+'" data-doc-chat-agent="'+origin.agent_id+'" data-doc-chat-project="'+origin.project_id+'">Open chat</button>':"")+'</div></header>'+notice()+
  '<div class="docs-body"><article class="group-body markdown docs-rendered">'+renderMarkdown(shown.content||"*Empty document*")+'</article>'+
  '<aside class="docs-side"><dl class="docs-facts">'+facts+'</dl><h3>Revisions</h3><ol class="docs-history">'+history+'</ol><h3>Issues</h3><ul class="docs-links">'+issues+'</ul><h3>Conversations</h3><ul class="docs-links">'+conversations+'</ul></aside></div></section>';
}

export function renderDocuments(ctx:ViewContext):string{
 const project=documentsProject(ctx);
 if(!project)return '<div class="docs-page"><div class="docs-empty-page"><strong>No project yet</strong><small>Create a project to keep its plans and decisions here.</small></div></div>';
 loadList(project);
 if(view.mode==="view")loadDocument();
 if(view.mode==="create")loadTemplates();
 const name=ctx.state.projects.find(p=>p.id===project)?.name??"";
 const head='<header class="desk-page-head"><div><h1>Project documents</h1><small>Plans, designs and decisions of '+esc(name)+' · stored in Antra, not in the repository</small></div><button type="button" data-doc-new>New document</button></header>';
 const detail=view.mode==="create"?renderCreate():view.mode==="edit"&&view.doc?renderEdit(view.doc):view.doc&&view.doc.id===view.selected?renderDetail(view.doc):view.docError?'<section class="docs-detail"><div class="docs-error" role="alert">'+esc(view.docError)+'</div></section>':view.selected?'<section class="docs-detail"><small class="docs-empty">Loading…</small></section>':'<section class="docs-detail"><small class="docs-empty">Select a document.</small></section>';
 return '<div class="docs-page" data-documents>'+head+'<div class="docs-split">'+renderList(project,ctx)+detail+'</div></div>';
}

/** applyTemplate puts the chosen template, titled, into the draft. */
function applyTemplate(){
 const d=view.draft,t=view.templates.find(t=>t.name===d.template&&(t.type===d.type||t.custom));
 d.content=t?t.content.replace(/^# .*$/m,"# "+(d.title||"Untitled")):"";
}

function openDocument(id:number,revision=0){view.selected=id;view.revision=revision;view.mode="view";view.notice="";view.kickoff=undefined;}

/** showDocument opens a document from elsewhere, such as a plan card. */
export function showDocument(target:{id:number;revision?:number;edit?:boolean}){
 openDocument(target.id,target.edit?0:target.revision??0);
 view.docKey="";
 if(target.edit)void getDocument(target.id,0).then(doc=>{view.doc=doc;view.docKey=doc.id+":0";startEdit(doc);rerender();}).catch(error=>fail(error,"open the document"));
}

function startEdit(doc:ProjectDocument){
 view.mode="edit";view.notice="";
 view.draft={...view.draft,title:doc.shown.title||doc.title,content:doc.shown.content??"",note:"",base:doc.shown.number};
}

/** approveRevision approves a revision and marks the view stale. */
export async function approveRevision(id:number,revision:number):Promise<ProjectDocument>{
 const doc=await approveDocument(id,revision);
 reloadDocuments();
 return doc;
}

/** installDocumentActions wires the view's controls. refresh renders the
 * page again; chat sends the kickoff message to the Lead. */
export function installDocumentActions(root:HTMLElement,ctx:ViewContext,refresh:()=>void){
 rerender=refresh;
 root.addEventListener("click",event=>{
  if(!(event.target instanceof Element))return;
  const el=event.target.closest<HTMLElement>("button");
  if(!el||!el.closest("[data-documents]"))return;
  const data=el.dataset;
  if(data.docSelect){openDocument(Number(data.docSelect));refresh();return;}
  if(data.docRevision!==undefined){view.revision=Number(data.docRevision);view.notice="";refresh();return;}
  if("docNew" in data){view.mode="create";view.notice="";view.draft={title:"",content:"",note:"",base:0,type:view.type==="ALL"?"PLAN":view.type,template:""};loadTemplates();refresh();return;}
  if("docCancel" in data){view.mode="view";view.notice="";refresh();return;}
  if("docEdit" in data&&view.doc){startEdit(view.doc);refresh();return;}
  if("docCreate" in data){
   const d=view.draft,project=dbId(documentsProject(ctx));
   if(!d.title.trim()){view.notice="Give the document a title.";refresh();return;}
   view.busy=true;refresh();
   createDocument(project,d.type,d.title.trim(),d.content).then(doc=>{view.busy=false;reloadDocuments();openDocument(doc.id);refresh();}).catch(error=>fail(error,"create the document"));
   return;
  }
  if("docSave" in data&&view.doc){
   const d=view.draft,doc=view.doc;
   view.busy=true;refresh();
   updateDocument(doc.id,d.base,d.title.trim(),d.content,d.note.trim()).then(saved=>{
    view.busy=false;reloadDocuments();openDocument(saved.id);
    view.notice=saved.shown.number===d.base?"Nothing changed; revision "+d.base+" is kept.":"Saved revision "+saved.shown.number+".";refresh();
   }).catch(error=>fail(error,"save the revision"));
   return;
  }
  if(data.docApprove&&view.doc){
   const doc=view.doc,revision=Number(data.docApprove);
   view.busy=true;refresh();
   approveRevision(doc.id,revision).then(approved=>{
    view.busy=false;openDocument(approved.id);
    const origin=approved.conversations.find(c=>c.id===approved.conversation_id);
    view.notice="Approved revision "+revision+" of "+approved.key+"."+(approved.type==="PLAN"?origin?" The Lead starts when you ask it to.":" Ask the Lead in Chat to break it into issues.":"");
    view.kickoff=approved.type==="PLAN"&&origin?{agent:String(origin.agent_id),project:String(origin.project_id),conversation:String(origin.id),key:approved.key,revision}:undefined;
    refresh();
   }).catch(error=>fail(error,"approve the revision"));
   return;
  }
  if(data.docKickoff!==undefined&&view.kickoff){
   const k=view.kickoff;view.kickoff=undefined;view.notice="";
   navigateDocuments({kind:"chat",agent:k.agent,project:k.project,conversation:k.conversation,send:kickoffText(k.key,k.revision)});
   return;
  }
  if(data.docOrchestrate&&view.doc){
   const state=data.docOrchestrate as "RUNNING"|"PAUSED"|"STOPPED",doc=view.doc;
   view.busy=true;refresh();
   orchestratePlan(doc.id,state).then(()=>{view.busy=false;reloadDocuments();view.notice=state==="STOPPED"?"Stopped. Running executions of this plan were stopped; nothing restarts until you resume.":state==="PAUSED"?"Paused. Running executions finish; no new issue starts.":"Resumed. Ready issues start as their dependencies finish.";refresh();}).catch(error=>fail(error,"change the orchestration"));
   return;
  }
  if(data.docIssue){window.dispatchEvent(new CustomEvent("ae:productivity-navigate",{detail:{kind:"issue",id:data.docIssue,project:data.docIssueProject}}));return;}
  if(data.docChat){navigateDocuments({kind:"chat",agent:data.docChatAgent??"",project:data.docChatProject??"",conversation:data.docChat});return;}
 });
 root.addEventListener("input",event=>{
  const el=event.target;
  if(!(el instanceof HTMLInputElement||el instanceof HTMLTextAreaElement)||!el.closest("[data-documents]"))return;
  if(el.dataset.docDraft){
   const field=el.dataset.docDraft as "title"|"content"|"note";
   const before=view.draft.title;
   view.draft[field]=el.value;
   // A templated draft follows its title until the Owner edits the body.
   if(field==="title"&&view.mode==="create"&&view.draft.template&&view.draft.content.includes("# "+(before||"Untitled"))){view.draft.content=view.draft.content.replace("# "+(before||"Untitled"),"# "+(el.value||"Untitled"));const body=root.querySelector<HTMLTextAreaElement>('[data-doc-draft="content"]');if(body)body.value=view.draft.content;}
   return;
  }
  if(el.hasAttribute("data-doc-search")){
   view.query=el.value;
   clearTimeout(searchTimer);
   searchTimer=setTimeout(()=>{refresh();const box=root.querySelector<HTMLInputElement>("[data-doc-search]");if(box){box.focus();box.setSelectionRange(box.value.length,box.value.length);}},250);
  }
 });
 root.addEventListener("change",event=>{
  const el=event.target;
  if(!(el instanceof HTMLSelectElement)||!el.closest("[data-documents]"))return;
  if(el.hasAttribute("data-doc-type")){view.type=el.value;view.selected=0;view.doc=undefined;refresh();return;}
  if(el.hasAttribute("data-doc-project")){view.project=el.value;view.selected=0;view.doc=undefined;refresh();return;}
  if(el.hasAttribute("data-doc-draft-type")){view.draft.type=el.value;view.draft.template="";view.draft.content="";refresh();return;}
  if(el.hasAttribute("data-doc-template")){view.draft.template=el.value;applyTemplate();refresh();}
 });
}
let searchTimer:ReturnType<typeof setTimeout>|undefined;

/** installPlanCardActions wires the cards in Chat. send asks the Lead in the
 * card's conversation to start the approved plan. */
export function installPlanCardActions(root:HTMLElement,refresh:()=>void,send:(agent:string,project:string,text:string)=>void){
 root.addEventListener("click",event=>{
  if(!(event.target instanceof Element))return;
  const el=event.target.closest<HTMLElement>("button");
  const card=el?.closest<HTMLElement>(".plan-card");
  if(!el||!card)return;
  const data=el.dataset;
  if(data.planExpand){
   const key=data.planExpand,open=!expandedPlanCards.has(key);
   if(open)expandedPlanCards.add(key);else expandedPlanCards.delete(key);
   card.querySelector(".plan-card-preview")?.classList.toggle("compact",!open);
   el.setAttribute("aria-expanded",String(open));
   el.textContent=open?"Show less":"Show full "+(card.querySelector(".plan-card-type")?.textContent==="Plan"?"plan":"document");
   return;
  }
  if(data.openDocument){
   const project=card.dataset.documentProject??"";
   navigateDocuments({kind:"documents",project,id:Number(data.openDocument),revision:Number(data.documentRevision||0),edit:"documentEdit" in data});
   return;
  }
  if(data.planApprove){
   const id=Number(data.planApprove),revision=Number(data.planRevision);
   el.setAttribute("disabled","");el.textContent="Approving…";
   approveRevision(id,revision).then(()=>{
    if(data.planConversation)refreshCards(data.planConversation);
    if(data.planType==="PLAN"&&data.planAgent)send(data.planAgent,data.planProject??"all",kickoffText(data.planKey??"",revision));
    refresh();
   }).catch(error=>{el.removeAttribute("disabled");el.textContent="Approve";card.querySelector(".plan-card-error")?.remove();card.insertAdjacentHTML("beforeend",'<div class="plan-card-error" role="alert">'+esc(documentError(error,"approve the revision"))+'</div>');});
  }
 });
}
