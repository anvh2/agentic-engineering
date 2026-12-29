// Documents: the plans, designs, decisions and other Markdown documents of a
// project. A compact navigator on the left keeps the documents of an objective
// together, its plan first; on the right is the document with Document,
// Activity and History views, and properties on demand. Documents
// are stored by Antra, never in the repository.
import "../components/documents.css";
import {ClipboardSetText} from "../wailsjs/runtime/runtime";
import {escapeHTML as esc} from "../components/primitives";
import {renderMarkdown} from "../services/markdown";
import {dbId} from "../services/views";
import {agentChatAvatar} from "../services/chat-conversation";
import {renderChatAvatar} from "../components/chat-view";
import {byAttention,needsApproval,objectiveDetail,objectiveOf,objectivesOf,ownerAsk,reasonOf,setDocumentObjective} from "../services/objectives";
import {approval,approveDocument,byReadingOrder,createDocument,documentError,documentOrder,documentTemplates,documentTypes,getDocument,listDocuments,refreshCards,typeLabel,updateDocument,type DocumentSummary,type DocumentTemplate,type ProjectDocument} from "../services/documents";
import {expandedPlanCards} from "../components/plan-card";
import type {ViewContext} from "../view-context";

type Mode="view"|"edit"|"create";
type Tab="document"|"activity"|"history";
interface Draft {title:string;content:string;note:string;base:number;type:string;template:string;preview:boolean;objective:string}

const navigatorKey="antra.documents.navigator";
const projectGroup="project";
const groupOf=(d:{objective_id?:number})=>d.objective_id?"objective:"+d.objective_id:projectGroup;
function readNavigator():{width:number;collapsed:string[]}{
 try{
  const saved=JSON.parse(window.localStorage.getItem(navigatorKey)??"null");
  return {width:typeof saved?.width==="number"&&Number.isFinite(saved.width)?Math.max(200,Math.min(420,saved.width)):272,collapsed:Array.isArray(saved?.collapsed)?saved.collapsed.filter((v:unknown)=>typeof v==="string"&&(v===projectGroup||v.startsWith("objective:"))):[]};
 }catch{return {width:272,collapsed:[]};}
}
const savedNavigator=readNavigator();
function saveNavigator(){try{window.localStorage.setItem(navigatorKey,JSON.stringify({width:view.navWidth,collapsed:[...view.collapsedGroups]}));}catch{/* Preferences are optional when storage is unavailable. */}}

/** The view's state, kept across renders like the other pages. */
export const documentsView={
 type:"ALL",query:"",project:"",
 list:[] as DocumentSummary[],listKey:"",listProject:"",loading:false,loaded:false,error:"",
 selected:0,revision:0,doc:undefined as ProjectDocument|undefined,docKey:"",docError:"",docLoading:false,
 mode:"view" as Mode,tab:"document" as Tab,
 draft:{title:"",content:"",note:"",base:0,type:"PLAN",template:"",preview:false,objective:""} as Draft,
 templates:[] as DocumentTemplate[],templatesLoaded:false,
 navCollapsed:false,navWidth:savedNavigator.width,collapsedGroups:new Set(savedNavigator.collapsed),expandSelected:false,propertiesOpen:false,
 busy:false,notice:"",
 // The document a list reload was already asked for, so a document missing
 // from the list is looked for once, not on every render.
 recheck:"",
};
const view=documentsView;
const navLimits={min:200,max:420};

/** Where the Owner goes from a document or an objective: a document, a new one
 * for an objective, or a conversation. */
export type DocumentsTarget=
 | {kind:"documents";project:string;id:number;revision?:number;edit?:boolean}
 | {kind:"new-document";project:string;objective:string;type:string}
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
 if(view.listProject!==project){view.list=[];view.loaded=false;view.selected=0;view.doc=undefined;view.docKey="";}
 view.listKey=key;view.listProject=project;view.loading=true;
 listDocuments(dbId(project),view.type,view.query).then(rows=>{
  if(view.listKey!==key)return;
  view.list=rows;view.error="";view.loaded=true;
  if(!view.selected&&rows.length&&view.mode==="view")view.selected=rows[0].id;
 }).catch(error=>{if(view.listKey===key)view.error=documentError(error,"load the documents")}).finally(()=>{if(view.listKey===key){view.loading=false;rerender();}});
}

function loadDocument(){
 const key=view.selected+":"+view.revision;
 if(!view.selected||view.docKey===key)return;
 view.docKey=key;view.docLoading=true;
 getDocument(view.selected,view.revision).then(doc=>{if(view.docKey===key){view.doc=doc;view.docError="";if(view.expandSelected){view.collapsedGroups.delete(groupOf(doc));view.expandSelected=false;saveNavigator();}}}).catch(error=>{if(view.docKey===key){view.doc=undefined;view.docError=documentError(error,"open the document")}}).finally(()=>{if(view.docKey===key){view.docLoading=false;rerender();}});
}

function loadTemplates(){
 if(view.templatesLoaded)return;
 view.templatesLoaded=true;
 documentTemplates().then(rows=>{view.templates=rows;rerender();}).catch(()=>{view.templatesLoaded=false;});
}

/** reloadDocuments marks the list and the open document stale; the next
 * render reads both again. It is called on every document change, also
 * while another page is shown, so the list never trails the document. */
export function reloadDocuments(){view.listKey="";view.docKey="";}

export const when=(value:unknown)=>{const at=Date.parse(String(value??""));return Number.isFinite(at)?new Date(at).toLocaleString(undefined,{dateStyle:"medium",timeStyle:"short"}):"";};
export function ago(value:unknown):string{
 const at=Date.parse(String(value??""));
 if(!Number.isFinite(at))return "";
 const minutes=Math.round((Date.now()-at)/60000);
 if(minutes<1)return "just now";
 if(minutes<60)return minutes+" min ago";
 if(minutes<60*24)return Math.round(minutes/60)+" h ago";
 if(minutes<60*24*7)return Math.round(minutes/(60*24))+" d ago";
 return new Date(at).toLocaleDateString(undefined,{dateStyle:"medium"});
}
export const chip=(label:string,state:string)=>'<span class="docs-chip" data-state="'+esc(state)+'">'+esc(label)+'</span>';
const icon=(path:string)=>'<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">'+path+'</svg>';
export const icons={
 plus:icon('<path d="M12 5v14M5 12h14"/>'),
 collapse:icon('<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/>'),
 properties:icon('<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M15 4v16"/>'),
 search:icon('<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 5 5"/>'),
 doc:icon('<path d="M5 3h11l3 3v15H5zM15 3v4h4M8 11h8m-8 4h8"/>'),
};

// A document usually starts with "# <title>"; the header already shows the
// title, so the reader leaves that first line out.
export function withoutTitle(content:string,title:string):string{
 const match=/^\s*#\s+(.+?)\s*#*\s*(?:\n|$)/.exec(content);
 if(match&&match[1].trim().toLowerCase()===title.trim().toLowerCase())return content.slice(match[0].length);
 return content;
}

/** plainTitle shows a conversation title without the Markdown marks its
 * first message may start with, such as "# " or "> ". */
export const plainTitle=(title:string)=>title.replace(/^\s*(?:#{1,6}\s+|>\s*|[-*+]\s+)/,"").replace(/\*\*|__|`/g,"").trim();

type Conversation=Omit<ProjectDocument["conversations"][number],"convertValues">;
/** conversationsOf lists each conversation once, origin first, then the
 * most recent; a conversation that showed several revisions names them all. */
export function conversationsOf(doc:Pick<ProjectDocument,"conversations"|"conversation_id">):(Conversation&{revisions:number[]})[]{
 const byID=new Map<number,Conversation&{revisions:number[]}>();
 for(const c of doc.conversations){
  const seen=byID.get(c.id);
  if(!seen){byID.set(c.id,{...c,revisions:[c.revision]});continue;}
  if(!seen.revisions.includes(c.revision))seen.revisions.push(c.revision);
  if(c.revision>seen.revision||Date.parse(String(c.created_at))>Date.parse(String(seen.created_at)))Object.assign(seen,{revision:Math.max(seen.revision,c.revision),created_at:c.created_at});
 }
 const at=(c:Conversation)=>Date.parse(String(c.created_at))||0;
 return [...byID.values()].map(c=>({...c,revisions:c.revisions.sort((a,b)=>a-b)})).sort((a,b)=>Number(b.id===doc.conversation_id)-Number(a.id===doc.conversation_id)||at(b)-at(a));
}

export function conversationAvatar(c:{agent_id:number;agent_name?:string;agent_harness?:string},ctx:ViewContext){
 const profile=ctx.state.agentProfiles?.[String(c.agent_id)];
 const name=c.agent_name||profile?.name||profile?.username||"Agent";
 return {name,html:renderChatAvatar(agentChatAvatar(name,c.agent_harness||profile?.harness,undefined,String(c.agent_id)),"chat-avatar")};
}

interface Group {key:string;label:string;hint:string;documents:DocumentSummary[]}
/** groupsOf puts the listed documents under their objectives, in the order the
 * Owner works through those, with the project's own documents before what is
 * accepted. */
function groupsOf(project:string,list:DocumentSummary[]):Group[]{
 const objectives=byAttention(objectivesOf(project)),of=(key:string)=>list.filter(d=>groupOf(d)===key).sort(byReadingOrder);
 const named=(rows:typeof objectives)=>rows.map(o=>({key:groupOf({objective_id:o.id}),label:o.title,hint:o.key,documents:of(groupOf({objective_id:o.id}))}));
 // An objective that is not read yet is named by its key.
 const unread=[...new Set(list.map(groupOf))].filter(key=>key!==projectGroup&&!objectives.some(o=>groupOf({objective_id:o.id})===key)).map(key=>{const documents=of(key);return {key,label:documents[0].objective_key||"Objective",hint:"",documents};});
 return [...named(objectives.filter(o=>o.stage!=="ACCEPTED")),...unread,{key:projectGroup,label:"Project documents",hint:"",documents:of(projectGroup)},...named(objectives.filter(o=>o.stage==="ACCEPTED"))].filter(g=>g.documents.length);
}

function renderNavigator(project:string,ctx:ViewContext):string{
 const projects=ctx.nav.projectFilter==="all"&&ctx.state.projects.length>1?'<select class="docs-nav-project" aria-label="Project" data-doc-project>'+ctx.state.projects.map(p=>'<option value="'+esc(p.id)+'"'+(p.id===project?" selected":"")+'>'+esc(p.name)+'</option>').join("")+'</select>':"";
 const head='<header class="docs-nav-head"><strong>Documents</strong>'+(view.loaded?'<small class="docs-nav-count">'+view.list.length+'</small>':"")+'<span class="docs-grow"></span>'+
  '<button type="button" class="docs-icon" data-doc-new aria-label="New document" title="New document">'+icons.plus+'</button>'+
  '<button type="button" class="docs-icon" data-doc-nav-toggle aria-label="Hide documents" title="Hide documents">'+icons.collapse+'</button></header>';
 const tools='<div class="docs-nav-tools">'+projects+'<label class="docs-search">'+icons.search+'<input type="search" placeholder="Search" aria-label="Search documents" data-doc-search value="'+esc(view.query)+'"></label>'+
  '<select aria-label="Document type" data-doc-type>'+["ALL",...documentOrder].map(t=>'<option value="'+t+'"'+(t===view.type?" selected":"")+'>'+(t==="ALL"?"All types":typeLabel(t))+'</option>').join("")+'</select></div>';
 const rows=groupsOf(project,view.list).map(({key,label,hint,documents})=>{
  const expanded=Boolean(view.query.trim())||!view.collapsedGroups.has(key);
  return '<section class="docs-group"><button type="button" class="docs-group-toggle" data-doc-group="'+esc(key)+'" aria-expanded="'+expanded+'" title="'+esc([hint,label].filter(Boolean).join(" · "))+'"><span>'+esc(label)+'</span><small>'+documents.length+'</small></button>'+(expanded?documents.map(d=>{
  const state=approval(d),current=d.id===view.selected&&view.mode!=="create";
  return '<button type="button" class="docs-row" data-doc-select="'+d.id+'" aria-current="'+current+'">'+
   '<span class="docs-row-title"><span class="docs-dot" data-state="'+state.status+'" title="'+esc(state.label)+'"></span><span>'+esc(d.title)+'</span></span>'+
   '<small>'+esc([typeLabel(d.type),d.key,ago(d.updated_at)].filter(Boolean).join(" · "))+'</small>'+
   (d.snippet?'<small class="docs-snippet">'+esc(d.snippet)+'</small>':"")+'</button>';
 }).join(""):"")+'</section>';
 }).join("");
 const filtered=Boolean(view.query.trim()||view.type!=="ALL");
 const empty=!view.loaded&&view.loading?'<p class="docs-nav-note">Loading…</p>':view.error?'<p class="docs-nav-note" role="alert">'+esc(view.error)+'</p>':
  view.loaded&&!view.list.length?(filtered?'<p class="docs-nav-note">No documents match'+(view.query.trim()?' “'+esc(view.query.trim())+'”':"")+'. <button type="button" class="docs-link-button" data-doc-clear>Clear filters</button></p>':'<p class="docs-nav-note">No documents yet.</p>'):"";
 return '<nav class="docs-nav" aria-label="Documents">'+head+tools+'<div class="docs-nav-list">'+rows+empty+'</div></nav>'+
  '<div class="docs-resize" role="separator" aria-orientation="vertical" aria-label="Resize documents" tabindex="0" data-doc-resize></div>';
}

function emptyMain(project:string,ctx:ViewContext):string{
 const name=ctx.state.projects.find(p=>p.id===project)?.name??"this project";
 const filtered=Boolean(view.query.trim()||view.type!=="ALL");
 if(view.loaded&&!view.list.length&&!filtered)return '<div class="docs-empty">'+icons.doc+'<strong>No documents in '+esc(name)+'</strong><p>Plans, designs and decisions live here, stored by Antra for the whole project. Ask the Lead in Chat for a plan, or write one yourself.</p><button type="button" data-doc-new>New document</button></div>';
 if(view.loaded&&!view.list.length)return '<div class="docs-empty"><strong>No matching documents</strong><p>Change the search or the type filter.</p><button type="button" data-doc-clear>Clear filters</button></div>';
 if(view.docError)return '<div class="docs-empty"><p role="alert">'+esc(view.docError)+'</p></div>';
 return '<div class="docs-empty"><p>'+(view.selected||view.loading?"Loading…":"Select a document.")+'</p></div>';
}

function noticeBar():string{
 if(!view.notice)return "";
 return '<div class="docs-notice" role="status"><span>'+esc(view.notice)+'</span><button type="button" class="docs-icon" data-doc-dismiss aria-label="Dismiss">×</button></div>';
}

/** objectiveChoice is a select of the project's objectives a document or an
 * issue can still join. */
export function objectiveChoice(project:string,selected:string,attribute:string,none:string):string{
 const rows=objectivesOf(project).filter(o=>o.stage!=="ACCEPTED"||String(o.id)===selected);
 return '<select '+attribute+' aria-label="Objective"><option value="">'+esc(none)+'</option>'+rows.map(o=>'<option value="'+o.id+'"'+(String(o.id)===selected?" selected":"")+'>'+esc(o.key+" · "+o.title)+'</option>').join("")+'</select>';
}

function renderCreate(project:string):string{
 const d=view.draft;
 const templates=view.templates.filter(t=>t.type===d.type||t.custom&&t.type==="GENERAL");
 return '<div class="docs-main-scroll"><div class="docs-sheet docs-editor"><header class="docs-head"><div class="docs-meta">New document · stored by Antra for the project, not in the repository</div>'+
  '<input class="docs-title-input" data-doc-draft="title" value="'+esc(d.title)+'" maxlength="200" placeholder="Untitled" aria-label="Title">'+
  '<div class="docs-form-row"><label>Type <select data-doc-draft-type>'+documentTypes.map(t=>'<option value="'+t+'"'+(t===d.type?" selected":"")+'>'+typeLabel(t)+'</option>').join("")+'</select></label>'+
  '<label>Template <select data-doc-template><option value="">Blank</option>'+templates.map(t=>'<option value="'+esc(t.name)+'"'+(t.name===d.template?" selected":"")+'>'+esc(t.name)+(t.custom?" (custom)":"")+'</option>').join("")+'</select></label>'+
  '<label>Objective '+objectiveChoice(project,d.objective,"data-doc-draft-objective",d.type==="PLAN"?"New objective":"None")+'</label></div></header>'+
  editorBody()+noticeBar()+'<footer class="docs-editor-actions"><button type="button" data-doc-cancel>Cancel</button><button type="button" class="primary" data-doc-create'+(view.busy?" disabled":"")+'>Create document</button></footer></div></div>';
}

function editorBody():string{
 const d=view.draft;
 const toggle='<div class="docs-segment" role="tablist" aria-label="Editor"><button type="button" role="tab" aria-selected="'+!d.preview+'" data-doc-preview="0">Write</button><button type="button" role="tab" aria-selected="'+d.preview+'" data-doc-preview="1">Preview</button></div>';
 return toggle+(d.preview?'<article class="docs-prose docs-preview">'+renderMarkdown(withoutTitle(d.content,d.title)||"*Nothing to preview*",{document:true})+'</article>':
  '<textarea class="docs-markdown" spellcheck="false" aria-label="Markdown" data-doc-draft="content" placeholder="Write Markdown…">'+esc(d.content)+'</textarea>');
}

function renderEdit(doc:ProjectDocument):string{
 const d=view.draft;
 return '<div class="docs-main-scroll"><div class="docs-sheet docs-editor"><header class="docs-head"><div class="docs-meta">'+esc(doc.key)+' · new revision based on revision '+d.base+(doc.approved_revision?" · needs your approval again":"")+'</div>'+
  '<input class="docs-title-input" data-doc-draft="title" value="'+esc(d.title)+'" maxlength="200" aria-label="Title"></header>'+
  editorBody()+'<input class="docs-note" data-doc-draft="note" value="'+esc(d.note)+'" maxlength="2000" placeholder="What changed? (optional, shown in History)" aria-label="What changed">'+
  noticeBar()+'<footer class="docs-editor-actions"><button type="button" data-doc-cancel>Cancel</button><button type="button" class="primary" data-doc-save'+(view.busy?" disabled":"")+'>Save revision</button></footer></div></div>';
}

function renderDocumentTab(doc:ProjectDocument):string{
 const shown=doc.shown,latest=shown.number===doc.revision;
 const banner=latest?"":'<div class="docs-banner">Revision '+shown.number+(shown.approved_at?", approved":"")+'. Revision '+doc.revision+' is the latest. <button type="button" class="docs-link-button" data-doc-revision="0">View latest</button></div>';
 const standing=doc.superseded_by?doc.superseded_by+" replaced this document.":doc.supersedes?(doc.approved_revision?"This document replaced ":"Your approval of this document replaces ")+doc.supersedes+".":"";
 return banner+(standing?'<div class="docs-banner">'+esc(standing)+'</div>':"")+'<article class="docs-prose">'+renderMarkdown(withoutTitle(shown.content??"",shown.title||doc.title)||"*This document is empty.*",{document:true})+'</article>';
}

function renderActivityTab(doc:ProjectDocument,ctx:ViewContext):string{
 const linked=conversationsOf(doc);
 return '<div class="docs-activity"><section class="docs-section"><h3>Conversations</h3>'+(linked.length?'<ul class="docs-conversations">'+linked.map(c=>{
  const who=conversationAvatar(c,ctx);
  return '<li><button type="button" class="docs-conversation" data-doc-chat="'+c.id+'" data-doc-chat-agent="'+c.agent_id+'" data-doc-chat-project="'+c.project_id+'">'+who.html+
   '<span class="docs-conversation-text"><strong>'+esc(plainTitle(c.title)||"Conversation with "+who.name)+'</strong><small>'+esc(who.name)+' · '+esc(ago(c.created_at))+' · '+(c.revisions.length>1?"revisions "+c.revisions.join(", "):"revision "+c.revision)+'</small></span>'+(c.id===doc.conversation_id?chip("Origin","ORIGIN"):"")+'</button></li>';
 }).join("")+'</ul>':'<p class="docs-quiet">Not discussed in a conversation.</p>')+'</section></div>';
}

function renderHistoryTab(doc:ProjectDocument):string{
 return '<ol class="docs-history">'+doc.revisions.slice().reverse().map(r=>'<li><button type="button" class="docs-revision" data-doc-revision="'+r.number+'" aria-current="'+(r.number===doc.shown.number)+'">'+
  '<span class="docs-revision-head"><strong>Revision '+r.number+'</strong>'+(r.approved_at?chip("Approved","APPROVED"):r.number===doc.revision?chip("Latest","PENDING"):"")+'<span class="docs-grow"></span><small>'+esc(when(r.created_at))+'</small></span>'+
  '<small>'+esc(r.author)+(r.actor==="RUNTIME"?" (agent)":"")+(r.base&&r.base!==r.number-1?" · edited from revision "+r.base:"")+(r.approved_at?" · approved by "+esc(r.approved_by||"Owner")+" "+esc(ago(r.approved_at)):"")+'</small>'+
  (r.note?'<span class="docs-revision-note">'+esc(r.note)+'</span>':"")+'</button></li>').join("")+'</ol>';
}

// A plan and a report stay with their objective; other documents can move.
function objectiveField(doc:ProjectDocument):string{
 if(doc.type==="PLAN"||doc.type==="REPORT")return esc(doc.objective_key||"None");
 return objectiveChoice(String(doc.project_id),String(doc.objective_id??""),"data-doc-objective","None");
}

function renderProperties(doc:ProjectDocument,ctx:ViewContext):string{
 const shown=doc.shown,project=ctx.state.projects.find(p=>p.id===String(doc.project_id))?.name;
 const facts:[string,string][]=[
  ["Type",typeLabel(doc.type)],["Key",doc.key],["Project",project||doc.project_key],["Revision",shown.number+" of "+doc.revision],["Approval",approval(doc).label],
  ["Author",doc.author],["Created",when(doc.created_at)],["Updated",when(doc.updated_at)],["Sync",doc.sync==="LOCAL"?"Local · not synced":doc.sync],["ID",doc.uid],
 ];
 return '<aside class="docs-properties" aria-label="Properties"><header><strong>Properties</strong><button type="button" class="docs-icon" data-doc-properties aria-label="Close properties">×</button></header><dl>'+facts.map(([k,v])=>'<div><dt>'+esc(k)+'</dt><dd title="'+esc(v)+'">'+esc(v)+'</dd></div>').join("")+'<div><dt>Objective</dt><dd>'+objectiveField(doc)+'</dd></div></dl></aside>';
}

/** objectiveActions lead from a document to its objective, saying what waits
 * there for the Owner, and to the conversation with its Lead. */
function objectiveActions(doc:ProjectDocument):string{
 if(!doc.objective_id)return "";
 const project=String(doc.project_id),o=objectiveOf(project,doc.objective_id),ask=o?ownerAsk(o):"",lead=objectiveDetail(doc.objective_id).value?.conversation;
 return '<button type="button"'+(ask?' class="primary"':"")+' data-open-objective="'+doc.objective_id+'" data-objective-project="'+esc(project)+'" title="'+esc([doc.objective_key,o?.title,ask].filter(Boolean).join(" · "))+'">'+(!ask||!o?"Open objective":needsApproval(o)?"Review and approve":"Review and accept")+'</button>'+
  (lead?.id?'<button type="button" data-doc-chat="'+lead.id+'" data-doc-chat-agent="'+lead.agent_id+'" data-doc-chat-project="'+(lead.project_id||"")+'">Chat with Lead</button>':"");
}

function renderDocument(doc:ProjectDocument,ctx:ViewContext):string{
 const shown=doc.shown,latest=shown.number===doc.revision,stands=approval(doc);
 const status=doc.superseded_by?chip("Superseded","SUPERSEDED"):stands.status==="RECORD"?chip(stands.label,"RECORD"):shown.approved_at?chip("Approved","APPROVED"):latest?chip("Awaiting approval","PENDING"):chip("Superseded","SUPERSEDED");
 const origin=doc.conversations.find(c=>c.id===doc.conversation_id);
 const originText=origin?' · from '+'<button type="button" class="docs-link-button" data-doc-chat="'+origin.id+'" data-doc-chat-agent="'+origin.agent_id+'" data-doc-chat-project="'+origin.project_id+'">'+esc(plainTitle(origin.title)||"a conversation")+'</button>':"";
 const actions=[
  objectiveActions(doc),
  '<button type="button" data-doc-copy'+(!documentReady()? " disabled":"")+'>Copy</button>',
  latest&&doc.type!=="REPORT"?'<button type="button" data-doc-edit>Edit</button>':"",
  latest&&!doc.objective_id&&stands.status==="PENDING"?'<button type="button" class="primary" data-doc-approve="'+shown.number+'"'+(view.busy?" disabled":"")+'>Approve revision '+shown.number+'</button>':"",
  '<button type="button" class="docs-icon" data-doc-properties aria-pressed="'+view.propertiesOpen+'" aria-label="Properties" title="Properties">'+icons.properties+'</button>',
 ].join("");
 const counts={activity:new Set(doc.conversations.map(c=>c.id)).size,history:doc.revisions.length};
 const tab=(key:Tab,label:string,count?:number)=>'<button type="button" role="tab" aria-selected="'+(view.tab===key)+'" data-doc-tab="'+key+'">'+label+(count?'<small>'+count+'</small>':"")+'</button>';
 const body=view.tab==="activity"?renderActivityTab(doc,ctx):view.tab==="history"?renderHistoryTab(doc):renderDocumentTab(doc);
 return '<div class="docs-main-scroll" data-shown="document:'+doc.id+":"+shown.number+":"+view.tab+'"><div class="docs-sheet"><header class="docs-head">'+
  '<div class="docs-meta"><span>'+esc(doc.key)+'</span><span>'+esc(typeLabel(doc.type))+'</span>'+status+'<span class="docs-grow"></span><span class="docs-actions">'+actions+'</span></div>'+
  '<h1 class="docs-title">'+esc(shown.title||doc.title)+'</h1>'+
  '<p class="docs-byline">Revision '+shown.number+(doc.revision>1?" of "+doc.revision:"")+' · '+esc(shown.author)+(shown.actor==="RUNTIME"?" (agent)":"")+' · '+esc(ago(shown.created_at))+originText+'</p>'+
  '<div class="docs-tabs" role="tablist" aria-label="Document views">'+tab("document","Document")+tab("activity","Activity",counts.activity)+tab("history","History",counts.history)+'</div></header>'+
  noticeBar()+body+'</div></div>'+(view.propertiesOpen?renderProperties(doc,ctx):"");
}

export function renderDocuments(ctx:ViewContext):string{
 const project=documentsProject(ctx);
 if(!project)return '<div class="docs-workspace"><div class="docs-main"><div class="docs-empty">'+icons.doc+'<strong>No project yet</strong><p>Create a project to keep its plans and decisions here.</p></div></div></div>';
 loadList(project);
 if(view.mode==="view")loadDocument();
 if(view.mode==="create")loadTemplates();
 // A document open from elsewhere that the list does not show yet means the
 // list is behind: read it again, once.
 const doc=view.doc&&view.doc.id===view.selected?view.doc:undefined;
 if(doc&&view.loaded&&!view.loading&&!view.list.some(d=>d.id===doc.id)&&String(doc.project_id)===project&&!view.query.trim()&&(view.type==="ALL"||view.type===doc.type)&&view.recheck!==String(doc.id)){view.recheck=String(doc.id);view.listKey="";loadList(project);}
 const main=view.mode==="create"?renderCreate(project):view.mode==="edit"&&view.doc?renderEdit(view.doc):doc?renderDocument(doc,ctx):emptyMain(project,ctx);
 const reopen=view.navCollapsed?'<button type="button" class="docs-icon docs-nav-reopen" data-doc-nav-toggle aria-label="Show documents" title="Show documents">'+icons.collapse+'</button>':"";
 return '<div class="docs-workspace'+(view.navCollapsed?" nav-collapsed":"")+'" data-documents style="--docs-nav-width:'+view.navWidth+'px">'+(view.navCollapsed?"":renderNavigator(project,ctx))+'<div class="docs-main">'+reopen+main+'</div></div>';
}

/** applyTemplate puts the chosen template, titled, into the draft. */
function applyTemplate(){
 const d=view.draft,t=view.templates.find(t=>t.name===d.template&&(t.type===d.type||t.custom));
 d.content=t?t.content.replace(/^# .*$/m,"# "+(d.title||"Untitled")):"";
}

const documentReady=()=>!view.docLoading&&view.doc?.id===view.selected&&view.docKey===view.selected+":"+view.revision&&!view.docError&&(view.revision===0?view.doc.shown.number===view.doc.revision:view.doc.shown.number===view.revision);

function openDocument(id:number,revision=0){view.selected=id;view.revision=revision;view.mode="view";view.notice="";}

/** showDocument opens a document from elsewhere, such as a plan card. */
export function showDocument(target:{id:number;project?:string;revision?:number;edit?:boolean}){
 // The first list of a project chooses a document only when none was asked for.
 if(target.project&&view.listProject!==target.project){view.listProject=target.project;view.list=[];view.loaded=false;view.doc=undefined;}
 openDocument(target.id,target.edit?0:target.revision??0);
 view.expandSelected=true;
 view.tab="document";
 reloadDocuments();
 if(target.edit)void getDocument(target.id,0).then(doc=>{view.doc=doc;view.docKey=doc.id+":0";startEdit(doc);rerender();}).catch(error=>fail(error,"open the document"));
}

/** newDocument starts a document of type for an objective. */
export function newDocument(objective:string,type:string){
 view.mode="create";view.notice="";
 view.draft={title:"",content:"",note:"",base:0,type,template:"",preview:false,objective};
 loadTemplates();
}

function startEdit(doc:ProjectDocument){
 view.mode="edit";view.notice="";
 view.draft={...view.draft,title:doc.shown.title||doc.title,content:doc.shown.content??"",note:"",base:doc.shown.number,preview:false};
}

/** approveRevision approves a revision and marks the view stale. */
export async function approveRevision(id:number,revision:number):Promise<ProjectDocument>{
 const doc=await approveDocument(id,revision);
 reloadDocuments();
 return doc;
}

// The navigator is resized by dragging its edge or with the arrow keys; the
// width and collapsed groups are saved together across sessions.
function installResize(root:HTMLElement){
 const apply=(handle:Element,width:number)=>{view.navWidth=Math.max(navLimits.min,Math.min(navLimits.max,width));handle.closest<HTMLElement>(".docs-workspace")?.style.setProperty("--docs-nav-width",view.navWidth+"px");saveNavigator();};
 root.addEventListener("pointerdown",event=>{
  const handle=event.target instanceof Element?event.target.closest<HTMLElement>("[data-doc-resize]"):null;
  if(!handle)return;
  event.preventDefault();
  const start=event.clientX,width=view.navWidth;
  const move=(e:PointerEvent)=>apply(handle,width+e.clientX-start);
  const up=()=>{window.removeEventListener("pointermove",move);window.removeEventListener("pointerup",up);};
  window.addEventListener("pointermove",move);window.addEventListener("pointerup",up);
 });
 root.addEventListener("keydown",event=>{
  const handle=event.target instanceof Element?event.target.closest<HTMLElement>("[data-doc-resize]"):null;
  if(!handle||(event.key!=="ArrowLeft"&&event.key!=="ArrowRight"))return;
  event.preventDefault();
  apply(handle,view.navWidth+(event.key==="ArrowLeft"?-16:16));
 });
}

/** installDocumentActions wires the view's controls. refresh renders the
 * page again. */
export function installDocumentActions(root:HTMLElement,ctx:ViewContext,refresh:()=>void){
 rerender=refresh;
 installResize(root);
 root.addEventListener("click",event=>{
  if(!(event.target instanceof Element))return;
  const el=event.target.closest<HTMLElement>("button");
  if(!el||!el.closest("[data-documents]"))return;
  const data=el.dataset;
  if(data.docGroup){
   if(view.query.trim())return;
   if(view.collapsedGroups.has(data.docGroup))view.collapsedGroups.delete(data.docGroup);else view.collapsedGroups.add(data.docGroup);
   saveNavigator();refresh();root.querySelector<HTMLButtonElement>('[data-doc-group="'+data.docGroup+'"]')?.focus();return;
  }
  if("docCopy" in data){
   if(!documentReady()||view.mode!=="view"||!view.doc)return;
   const doc=view.doc,shown=doc.shown;
   void (async()=>{
    try{
     if("runtime" in window){if(!await ClipboardSetText(shown.content))throw new Error("Clipboard refused the text.");}
     else await window.navigator.clipboard.writeText(shown.content);
     if(view.doc===doc&&documentReady()&&view.mode==="view"){view.notice="Copied revision "+shown.number;refresh();}
    }catch(error){if(view.doc===doc&&documentReady()&&view.mode==="view"){view.notice=documentError(error,"copy the revision");refresh();}}
   })();
   return;
  }
  if(data.docSelect){openDocument(Number(data.docSelect));refresh();return;}
  if(data.docRevision!==undefined){view.revision=Number(data.docRevision);view.tab="document";view.notice="";refresh();return;}
  if(data.docTab){view.tab=data.docTab as Tab;refresh();return;}
  if("docNavToggle" in data){view.navCollapsed=!view.navCollapsed;refresh();return;}
  if("docProperties" in data){view.propertiesOpen=!view.propertiesOpen;refresh();return;}
  if("docDismiss" in data){view.notice="";refresh();return;}
  if("docClear" in data){view.query="";view.type="ALL";refresh();return;}
  if(data.docPreview!==undefined){view.draft.preview=data.docPreview==="1";refresh();return;}
  if("docNew" in data){newDocument("",view.type==="ALL"||view.type==="REPORT"?"PLAN":view.type);refresh();return;}
  if("docCancel" in data){view.mode="view";view.notice="";refresh();return;}
  if("docEdit" in data&&view.doc){startEdit(view.doc);refresh();return;}
  if("docCreate" in data){
   const d=view.draft,project=dbId(documentsProject(ctx));
   if(!d.title.trim()){view.notice="Give the document a title.";refresh();return;}
   view.busy=true;refresh();
   createDocument(project,Number(d.objective),d.type,d.title.trim(),d.content).then(doc=>{view.busy=false;reloadDocuments();openDocument(doc.id);refresh();}).catch(error=>fail(error,"create the document"));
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
    if(approved.conversation_id)refreshCards(String(approved.conversation_id));
    view.notice="Approved revision "+revision+" of "+approved.key+".";
    refresh();
   }).catch(error=>fail(error,"approve the revision"));
   return;
  }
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
  if(el.hasAttribute("data-doc-draft-objective")){view.draft.objective=el.value;return;}
  if(el.hasAttribute("data-doc-objective")&&view.doc){
   const doc=view.doc;
   setDocumentObjective(doc.id,Number(el.value)).then(()=>{reloadDocuments();refresh();}).catch(error=>{view.notice="Could not move the document. "+reasonOf(error);refresh();});
   return;
  }
  if(el.hasAttribute("data-doc-template")){view.draft.template=el.value;applyTemplate();refresh();}
 });
}
let searchTimer:ReturnType<typeof setTimeout>|undefined;

/** installPlanCardActions wires what a card in Chat does with its document;
 * what it does with the objective is in objective-actions. */
export function installPlanCardActions(root:HTMLElement,refresh:()=>void){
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
   el.textContent=open?"Show less":"Show all";
   return;
  }
  if(data.openDocument){
   const project=card.dataset.documentProject??"";
   navigateDocuments({kind:"documents",project,id:Number(data.openDocument),revision:Number(data.documentRevision||0),edit:"documentEdit" in data});
   return;
  }
  if(data.documentApprove){
   const id=Number(data.documentApprove),revision=Number(data.documentRevision);
   el.setAttribute("disabled","");el.textContent="Approving…";
   approveRevision(id,revision).then(()=>{
    if(data.documentConversation)refreshCards(data.documentConversation);
    refresh();
   }).catch(error=>{el.removeAttribute("disabled");el.textContent="Approve";card.querySelector(".plan-card-error")?.remove();card.insertAdjacentHTML("beforeend",'<div class="plan-card-error" role="alert">'+esc(documentError(error,"approve the revision"))+'</div>');});
  }
 });
}
