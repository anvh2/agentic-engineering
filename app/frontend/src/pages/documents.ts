// Documents: the project's plans, designs, decisions and other Markdown
// documents. A compact navigator on the left, the document on the right with
// Document, Activity and History views, and properties on demand. Documents
// are stored by Antra, never in the repository.
import "../components/documents.css";
import {ClipboardSetText} from "../wailsjs/runtime/runtime";
import {escapeHTML as esc} from "../components/primitives";
import {renderMarkdown} from "../services/markdown";
import {dbId} from "../services/views";
import {agentChatAvatar} from "../services/chat-conversation";
import {renderChatAvatar} from "../components/chat-view";
import {followUpUnread,planFollowUp,retryFollowUp,setFollowUps} from "../services/follow-ups";
import {orchestrationOf} from "../services/orchestration";
import {renderOrchestrationCard} from "../components/orchestration-card";
import {PlanFollowUp,PlanHomeOptions,SetPlanHome} from "../wailsjs/go/cmd/ProjectDocuments";
import type {document as models} from "../wailsjs/go/models";
import {approval,approveDocument,createDocument,documentError,documentTemplates,documentTypes,getDocument,kickoffText,listDocuments,orchestratePlan,orchestrationLabel,refreshCards,typeLabel,updateDocument,type DocumentSummary,type DocumentTemplate,type ProjectDocument} from "../services/documents";
import {expandedPlanCards} from "../components/plan-card";
import type {ViewContext} from "../view-context";

type Mode="view"|"edit"|"create";
type Tab="document"|"activity"|"history";
interface Draft {title:string;content:string;note:string;base:number;type:string;template:string;preview:boolean}

const navigatorKey="antra.documents.navigator";
function readNavigator():{width:number;collapsed:string[]}{
 try{
  const saved=JSON.parse(window.localStorage.getItem(navigatorKey)??"null");
  return {width:typeof saved?.width==="number"&&Number.isFinite(saved.width)?Math.max(200,Math.min(420,saved.width)):272,collapsed:Array.isArray(saved?.collapsed)?saved.collapsed.filter((v:unknown)=>typeof v==="string"):[]};
 }catch{return {width:272,collapsed:[]};}
}
const savedNavigator=readNavigator();
const groups=[["PLAN","Plans"],["DESIGN","Designs"],["DECISION","Decisions"],["SPECIFICATION","Specifications"],["GUIDELINE","Guidelines"],["RETROSPECTIVE","Retrospectives"],["REPORT","Reports"],["GENERAL","General"]] as const;
const groupType=(type:string)=>groups.some(([key])=>key===type)?type:"GENERAL";
function saveNavigator(){try{window.localStorage.setItem(navigatorKey,JSON.stringify({width:view.navWidth,collapsed:[...view.collapsedGroups]}));}catch{/* Preferences are optional when storage is unavailable. */}}

/** The view's state, kept across renders like the other pages. */
export const documentsView={
 type:"ALL",query:"",project:"",
 list:[] as DocumentSummary[],listKey:"",listProject:"",loading:false,loaded:false,error:"",
 selected:0,revision:0,doc:undefined as ProjectDocument|undefined,docKey:"",docError:"",docLoading:false,
 mode:"view" as Mode,tab:"document" as Tab,
 draft:{title:"",content:"",note:"",base:0,type:"PLAN",template:"",preview:false} as Draft,
 templates:[] as DocumentTemplate[],templatesLoaded:false,
 navCollapsed:false,navWidth:savedNavigator.width,collapsedGroups:new Set(savedNavigator.collapsed),expandSelected:false,propertiesOpen:false,
 busy:false,notice:"",kickoff:undefined as {agent:string;project:string;conversation:string;key:string;revision:number}|undefined,
 // The homes a plan can be given, while the Owner chooses one.
 homeChoice:undefined as {id:number;options?:models.HomeOptions}|undefined,
 // The document a list reload was already asked for, so a document missing
 // from the list is looked for once, not on every render.
 recheck:"",
};
const view=documentsView;
const navLimits={min:200,max:420};

/** Where the Owner goes from a document: back to its chat, or into a plan. */
export type DocumentsTarget=
 | {kind:"documents";project:string;id:number;revision?:number;edit?:boolean;tab?:"activity"}
 | {kind:"chat";agent:string;project:string;conversation:string;send?:string};
export const navigateDocuments=(target:DocumentsTarget)=>window.dispatchEvent(new CustomEvent("ae:documents-navigate",{detail:target}));

/** openPlanHome opens a plan's home conversation. It answers false when the
 * plan has none, and rejects when that cannot be read. */
export async function openPlanHome(id:number):Promise<boolean>{
 const {home}=await PlanFollowUp(id);
 if(!home?.id)return false;
 navigateDocuments({kind:"chat",agent:String(home.agent_id),project:String(home.project_id||""),conversation:String(home.id)});
 return true;
}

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
 getDocument(view.selected,view.revision).then(doc=>{if(view.docKey===key){view.doc=doc;view.docError="";if(view.expandSelected){view.collapsedGroups.delete(groupType(doc.type));view.expandSelected=false;saveNavigator();}}}).catch(error=>{if(view.docKey===key){view.doc=undefined;view.docError=documentError(error,"open the document")}}).finally(()=>{if(view.docKey===key){view.docLoading=false;rerender();}});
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

const when=(value:unknown)=>{const at=Date.parse(String(value??""));return Number.isFinite(at)?new Date(at).toLocaleString(undefined,{dateStyle:"medium",timeStyle:"short"}):"";};
function ago(value:unknown):string{
 const at=Date.parse(String(value??""));
 if(!Number.isFinite(at))return "";
 const minutes=Math.round((Date.now()-at)/60000);
 if(minutes<1)return "just now";
 if(minutes<60)return minutes+" min ago";
 if(minutes<60*24)return Math.round(minutes/60)+" h ago";
 if(minutes<60*24*7)return Math.round(minutes/(60*24))+" d ago";
 return new Date(at).toLocaleDateString(undefined,{dateStyle:"medium"});
}
const chip=(label:string,state:string)=>'<span class="docs-chip" data-state="'+esc(state)+'">'+esc(label)+'</span>';
const icon=(path:string)=>'<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">'+path+'</svg>';
const icons={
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

/** progressOf counts a plan's issues by state; it is derived from the issues
 * themselves, nothing else stores progress. */
export function progressOf(issues:{status:string}[]){
 const done=issues.filter(i=>i.status==="DONE").length;
 const active=issues.filter(i=>i.status==="IN_PROGRESS"||i.status==="IN_REVIEW").length;
 return {total:issues.length,done,active,waiting:issues.length-done-active,percent:issues.length?Math.round(done/issues.length*100):0};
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

const statusLabel=(status:string)=>({BACKLOG:"Backlog",TODO:"To do",IN_PROGRESS:"In progress",IN_REVIEW:"In review",DONE:"Done",CANCELLED:"Cancelled"} as Record<string,string>)[status]||status;

function conversationAvatar(c:{agent_id:number;agent_name?:string;agent_harness?:string},ctx:ViewContext){
 const profile=ctx.state.agentProfiles?.[String(c.agent_id)];
 const name=c.agent_name||profile?.name||profile?.username||"Agent";
 return {name,html:renderChatAvatar(agentChatAvatar(name,c.agent_harness||profile?.harness,undefined,String(c.agent_id)),"chat-avatar")};
}

function renderNavigator(project:string,ctx:ViewContext):string{
 const projects=ctx.nav.projectFilter==="all"&&ctx.state.projects.length>1?'<select class="docs-nav-project" aria-label="Project" data-doc-project>'+ctx.state.projects.map(p=>'<option value="'+esc(p.id)+'"'+(p.id===project?" selected":"")+'>'+esc(p.name)+'</option>').join("")+'</select>':"";
 const head='<header class="docs-nav-head"><strong>Documents</strong>'+(view.loaded?'<small class="docs-nav-count">'+view.list.length+'</small>':"")+'<span class="docs-grow"></span>'+
  '<button type="button" class="docs-icon" data-doc-new aria-label="New document" title="New document">'+icons.plus+'</button>'+
  '<button type="button" class="docs-icon" data-doc-nav-toggle aria-label="Hide documents" title="Hide documents">'+icons.collapse+'</button></header>';
 const tools='<div class="docs-nav-tools">'+projects+'<label class="docs-search">'+icons.search+'<input type="search" placeholder="Search" aria-label="Search documents" data-doc-search value="'+esc(view.query)+'"></label>'+
  '<select aria-label="Document type" data-doc-type>'+["ALL",...documentTypes].map(t=>'<option value="'+t+'"'+(t===view.type?" selected":"")+'>'+(t==="ALL"?"All types":typeLabel(t))+'</option>').join("")+'</select></div>';
 const rows=groups.map(([type,label])=>{
  const documents=view.list.filter(d=>groupType(d.type)===type);
  if(!documents.length)return "";
  const expanded=Boolean(view.query.trim())||!view.collapsedGroups.has(type);
  return '<section class="docs-group"><button type="button" class="docs-group-toggle" data-doc-group="'+type+'" aria-expanded="'+expanded+'"><span>'+label+'</span><small>'+documents.length+'</small></button>'+(expanded?documents.map(d=>{
  const state=approval(d),current=d.id===view.selected&&view.mode!=="create";
  return '<button type="button" class="docs-row" data-doc-select="'+d.id+'" aria-current="'+current+'">'+
   '<span class="docs-row-title"><span class="docs-dot" data-state="'+state.status+'" title="'+esc(state.label)+'"></span><span>'+esc(d.title)+'</span></span>'+
   '<small>'+esc(d.key)+' · '+esc(typeLabel(d.type))+' · '+esc(ago(d.updated_at))+'</small>'+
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
 const kickoff=view.kickoff?'<button type="button" data-doc-kickoff>Ask the Lead to start</button>':"";
 return '<div class="docs-notice" role="status"><span>'+esc(view.notice)+'</span>'+kickoff+'<button type="button" class="docs-icon" data-doc-dismiss aria-label="Dismiss">×</button></div>';
}

function renderCreate():string{
 const d=view.draft;
 const templates=view.templates.filter(t=>t.type===d.type||t.custom&&t.type==="GENERAL");
 return '<div class="docs-main-scroll"><div class="docs-sheet docs-editor"><header class="docs-head"><div class="docs-meta">New document · stored by Antra for the project, not in the repository</div>'+
  '<input class="docs-title-input" data-doc-draft="title" value="'+esc(d.title)+'" maxlength="200" placeholder="Untitled" aria-label="Title">'+
  '<div class="docs-form-row"><label>Type <select data-doc-draft-type>'+documentTypes.map(t=>'<option value="'+t+'"'+(t===d.type?" selected":"")+'>'+typeLabel(t)+'</option>').join("")+'</select></label>'+
  '<label>Template <select data-doc-template><option value="">Blank</option>'+templates.map(t=>'<option value="'+esc(t.name)+'"'+(t.name===d.template?" selected":"")+'>'+esc(t.name)+(t.custom?" (custom)":"")+'</option>').join("")+'</select></label></div></header>'+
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
 return banner+'<article class="docs-prose">'+renderMarkdown(withoutTitle(shown.content??"",shown.title||doc.title)||"*This document is empty.*",{document:true})+'</article>';
}

// The plan's home: the one conversation its notes and follow-ups go to.
function renderPlanHome(doc:ProjectDocument,ctx:ViewContext):string{
 const f=planFollowUp(doc.id),home=f?.home?.id?f.home:undefined;
 const move=(attribute:string,label:string)=>'<button type="button" '+attribute+(view.busy?" disabled":"")+'>'+label+'</button>';
 let state='<p class="docs-quiet">Reading…</p>',moves="";
 if(followUpUnread(doc.id))state='<p class="docs-quiet" role="alert">The plan\'s conversation could not be read. <button type="button" class="docs-link-button" data-doc-home-retry>Retry</button></p>';
 else if(home){
  state='<p class="docs-quiet">Its notes and follow-ups go to “'+esc(plainTitle(home.title)||"a conversation")+'” with '+esc(conversationAvatar(home,ctx).name)+(home.archived?" (archived)":"")+'.</p>';
  moves=move("data-doc-move","Move to its own conversation")+move("data-doc-choose","Choose conversation");
 }else if(f){
  state='<p class="docs-quiet">This plan has no conversation, so it gets no notes and no follow-ups.</p>';
  moves=move("data-doc-start","Start a conversation")+move("data-doc-choose","Choose conversation");
 }
 return '<section class="docs-section"><h3>Plan conversation</h3>'+state+(moves?'<div class="docs-home-actions">'+moves+'</div>':"")+renderHomeChoice(doc.id,home?.id,ctx)+'</section>';
}

function renderHomeChoice(id:number,current:number|undefined,ctx:ViewContext):string{
 if(view.homeChoice?.id!==id)return "";
 const options=view.homeChoice.options;
 if(!options)return '<p class="docs-quiet">Reading the conversations…</p>';
 const leads=(options.leads??[]).map(l=>'<li><button type="button" class="docs-conversation" data-doc-move-lead="'+l.id+'">New conversation with '+esc(l.name)+'</button></li>').join("");
 const existing=(options.conversations??[]).filter(c=>c.id!==current).map(c=>{
  const who=conversationAvatar(c,ctx);
  return '<li><button type="button" class="docs-conversation" data-doc-move-to="'+c.id+'">'+who.html+'<span class="docs-conversation-text"><strong>'+esc(plainTitle(c.title)||"Conversation with "+who.name)+'</strong><small>'+esc(who.name)+'</small></span></button></li>';
 }).join("");
 return (leads||existing?'<ul class="docs-conversations" aria-label="Conversations the plan can move to">'+leads+existing+'</ul>':'<p class="docs-quiet">No Lead is available. Add an active agent with the Lead role.</p>')+
  '<button type="button" class="docs-link-button" data-doc-choose-cancel>Cancel</button>';
}

function renderActivityTab(doc:ProjectDocument,ctx:ViewContext):string{
 const plan=doc.type==="PLAN",progress=progressOf(doc.issues);
 const byKey=new Map(doc.issues.map(i=>[i.key,i]));
 const card=plan?orchestrationOf(ctx.state,doc.id):undefined;
 const orchestration=plan?'<section class="docs-section"><h3>Orchestration</h3><p class="docs-quiet">'+esc(orchestrationLabel(doc.orchestration))+' · '+
  (doc.approved_revision?"Antra starts each assigned issue of the approved revision when its dependencies are done.":"Nothing runs until you approve a revision.")+'</p>'+
  (card?renderOrchestrationCard(card.plan,card.issues):"")+'</section>'+renderPlanHome(doc,ctx):"";
 const issues=!plan&&!doc.issues.length?"":'<section class="docs-section"><h3>Issues'+(progress.total?'<small>'+progress.done+' of '+progress.total+' done</small>':"")+'</h3>'+
  (progress.total?'<div class="docs-progress" role="progressbar" aria-valuemin="0" aria-valuemax="'+progress.total+'" aria-valuenow="'+progress.done+'" aria-label="Issues done"><span style="width:'+progress.percent+'%"></span></div>'+
   '<p class="docs-quiet">'+[progress.done+" done",progress.active+" in progress or review",progress.waiting+" waiting"].join(" · ")+'</p>'+
   '<ul class="docs-issues">'+doc.issues.map(i=>{
    const blocked=(i.depends_on??[]).filter(k=>byKey.get(k)?.status!=="DONE");
    return '<li><button type="button" class="docs-issue" data-doc-issue="'+i.id+'" data-doc-issue-project="'+doc.project_id+'"><span class="docs-issue-status" data-status="'+esc(i.status)+'">'+esc(statusLabel(i.status))+'</span><span class="docs-issue-title"><strong>'+esc(i.key)+'</strong> '+esc(i.title)+'</span>'+
     '<small>'+(i.depends_on?.length?(blocked.length&&i.status!=="DONE"?"waits for "+esc(blocked.join(", ")):"after "+esc(i.depends_on.join(", "))):"no dependencies")+' · revision '+i.revision+'</small></button></li>';
   }).join("")+'</ul>':'<p class="docs-quiet">'+(doc.approved_revision?"No issues yet. The Lead creates them from the approved revision.":"No issues yet. After you approve a revision, the Lead breaks the plan into issues.")+'</p>')+'</section>';
 const linked=conversationsOf(doc);
 const conversations='<section class="docs-section"><h3>Conversations</h3>'+(linked.length?'<ul class="docs-conversations">'+linked.map(c=>{
  const who=conversationAvatar(c,ctx);
  return '<li><button type="button" class="docs-conversation" data-doc-chat="'+c.id+'" data-doc-chat-agent="'+c.agent_id+'" data-doc-chat-project="'+c.project_id+'">'+who.html+
   '<span class="docs-conversation-text"><strong>'+esc(plainTitle(c.title)||"Conversation with "+who.name)+'</strong><small>'+esc(who.name)+' · '+esc(ago(c.created_at))+' · '+(c.revisions.length>1?"revisions "+c.revisions.join(", "):"revision "+c.revision)+'</small></span>'+(c.id===doc.conversation_id?chip(plan?"Home":"Origin","ORIGIN"):"")+'</button></li>';
 }).join("")+'</ul>':'<p class="docs-quiet">Not discussed in a conversation.</p>')+'</section>';
 return '<div class="docs-activity">'+orchestration+issues+conversations+'</div>';
}

function renderHistoryTab(doc:ProjectDocument):string{
 return '<ol class="docs-history">'+doc.revisions.slice().reverse().map(r=>'<li><button type="button" class="docs-revision" data-doc-revision="'+r.number+'" aria-current="'+(r.number===doc.shown.number)+'">'+
  '<span class="docs-revision-head"><strong>Revision '+r.number+'</strong>'+(r.approved_at?chip("Approved","APPROVED"):r.number===doc.revision?chip("Latest","PENDING"):"")+'<span class="docs-grow"></span><small>'+esc(when(r.created_at))+'</small></span>'+
  '<small>'+esc(r.author)+(r.actor==="RUNTIME"?" (agent)":"")+(r.base&&r.base!==r.number-1?" · edited from revision "+r.base:"")+(r.approved_at?" · approved by "+esc(r.approved_by||"Owner")+" "+esc(ago(r.approved_at)):"")+'</small>'+
  (r.note?'<span class="docs-revision-note">'+esc(r.note)+'</span>':"")+'</button></li>').join("")+'</ol>';
}

function renderProperties(doc:ProjectDocument,ctx:ViewContext):string{
 const shown=doc.shown,project=ctx.state.projects.find(p=>p.id===String(doc.project_id))?.name;
 const facts:[string,string][]=[
  ["Type",typeLabel(doc.type)],["Key",doc.key],["Project",project||doc.project_key],["Revision",shown.number+" of "+doc.revision],["Approval",approval(doc).label],
  ...(doc.type==="PLAN"?[["Orchestration",orchestrationLabel(doc.orchestration)] as [string,string]]:[]),
  ["Author",doc.author],["Created",when(doc.created_at)],["Updated",when(doc.updated_at)],["Sync",doc.sync==="LOCAL"?"Local · not synced":doc.sync],["ID",doc.uid],
 ];
 return '<aside class="docs-properties" aria-label="Properties"><header><strong>Properties</strong><button type="button" class="docs-icon" data-doc-properties aria-label="Close properties">×</button></header><dl>'+facts.map(([k,v])=>'<div><dt>'+esc(k)+'</dt><dd title="'+esc(v)+'">'+esc(v)+'</dd></div>').join("")+'</dl></aside>';
}

function renderDocument(doc:ProjectDocument,ctx:ViewContext):string{
 const shown=doc.shown,latest=shown.number===doc.revision,plan=doc.type==="PLAN";
 const status=shown.approved_at?chip("Approved","APPROVED"):latest?chip("Awaiting approval","PENDING"):chip("Superseded","SUPERSEDED");
 const origin=doc.conversations.find(c=>c.id===doc.conversation_id);
 // A plan's conversation is its home now, which may not be where it was written.
 const originText=origin?(plan?' · in ':' · from ')+'<button type="button" class="docs-link-button" data-doc-chat="'+origin.id+'" data-doc-chat-agent="'+origin.agent_id+'" data-doc-chat-project="'+origin.project_id+'">'+esc(plainTitle(origin.title)||"a conversation")+'</button>':"";
 const actions=[
  plan?'<button type="button" data-doc-home>Open conversation</button>':"",
  '<button type="button" data-doc-copy'+(!documentReady()? " disabled":"")+'>Copy</button>',
  plan&&doc.approved_revision&&doc.orchestration==="RUNNING"?'<button type="button" data-doc-orchestrate="PAUSED">Pause</button><button type="button" data-doc-orchestrate="STOPPED">Stop</button>':"",
  plan&&doc.approved_revision&&(doc.orchestration==="PAUSED"||doc.orchestration==="STOPPED")?'<button type="button" data-doc-orchestrate="RUNNING">Resume</button>':"",
  latest?'<button type="button" data-doc-edit>Edit</button>':"",
  latest&&!shown.approved_at?'<button type="button" class="primary" data-doc-approve="'+shown.number+'"'+(view.busy?" disabled":"")+'>Approve revision '+shown.number+'</button>':"",
  '<button type="button" class="docs-icon" data-doc-properties aria-pressed="'+view.propertiesOpen+'" aria-label="Properties" title="Properties">'+icons.properties+'</button>',
 ].join("");
 const counts={activity:doc.issues.length+new Set(doc.conversations.map(c=>c.id)).size,history:doc.revisions.length};
 const tab=(key:Tab,label:string,count?:number)=>'<button type="button" role="tab" aria-selected="'+(view.tab===key)+'" data-doc-tab="'+key+'">'+label+(count?'<small>'+count+'</small>':"")+'</button>';
 const body=view.tab==="activity"?renderActivityTab(doc,ctx):view.tab==="history"?renderHistoryTab(doc):renderDocumentTab(doc);
 return '<div class="docs-main-scroll"><div class="docs-sheet"><header class="docs-head">'+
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
 const main=view.mode==="create"?renderCreate():view.mode==="edit"&&view.doc?renderEdit(view.doc):doc?renderDocument(doc,ctx):emptyMain(project,ctx);
 const reopen=view.navCollapsed?'<button type="button" class="docs-icon docs-nav-reopen" data-doc-nav-toggle aria-label="Show documents" title="Show documents">'+icons.collapse+'</button>':"";
 return '<div class="docs-workspace'+(view.navCollapsed?" nav-collapsed":"")+'" data-documents style="--docs-nav-width:'+view.navWidth+'px">'+(view.navCollapsed?"":renderNavigator(project,ctx))+'<div class="docs-main">'+reopen+main+'</div></div>';
}

/** applyTemplate puts the chosen template, titled, into the draft. */
function applyTemplate(){
 const d=view.draft,t=view.templates.find(t=>t.name===d.template&&(t.type===d.type||t.custom));
 d.content=t?t.content.replace(/^# .*$/m,"# "+(d.title||"Untitled")):"";
}

const documentReady=()=>!view.docLoading&&view.doc?.id===view.selected&&view.docKey===view.selected+":"+view.revision&&!view.docError&&(view.revision===0?view.doc.shown.number===view.doc.revision:view.doc.shown.number===view.revision);

function openDocument(id:number,revision=0){view.selected=id;view.revision=revision;view.mode="view";view.notice="";view.kickoff=undefined;view.homeChoice=undefined;}

const reason=(error:unknown)=>String(error instanceof Error?error.message:error).replace(/^Error:\s*/,"");

/** movePlan gives a plan a home: an existing conversation, or a new one with
 * agent, or with the Lead it has when both are zero. */
function movePlan(doc:ProjectDocument,conversation:number,agent:number){
 view.busy=true;view.homeChoice=undefined;view.notice="";rerender();
 SetPlanHome(doc.id,doc.version,conversation,agent).then(()=>{view.notice="The plan's notes and follow-ups now go to that conversation."})
  .catch(error=>{view.notice="Could not move the plan. "+reason(error)})
  // Either way the plan is read again: a refusal may mean it changed.
  .finally(()=>{view.busy=false;retryFollowUp(doc.id);reloadDocuments();rerender();});
}

/** chooseHome reads the homes a plan can be given. With start, the only Lead
 * gets a new conversation at once. */
function chooseHome(doc:ProjectDocument,start:boolean){
 const choice:NonNullable<typeof view.homeChoice>={id:doc.id};
 view.homeChoice=choice;view.notice="";rerender();
 PlanHomeOptions(doc.id).then(options=>{
  if(view.homeChoice!==choice)return;
  if(start&&options.leads?.length===1){movePlan(doc,0,options.leads[0].id);return}
  choice.options=options;rerender();
 }).catch(error=>{if(view.homeChoice===choice){view.homeChoice=undefined;view.notice="Could not read the conversations. "+reason(error);rerender();}});
}

/** showDocument opens a document from elsewhere, such as a plan card. */
export function showDocument(target:{id:number;revision?:number;edit?:boolean;tab?:"activity"}){
 openDocument(target.id,target.edit?0:target.revision??0);
 view.expandSelected=true;
 view.tab=target.tab??"document";
 reloadDocuments();
 if(target.edit)void getDocument(target.id,0).then(doc=>{view.doc=doc;view.docKey=doc.id+":0";startEdit(doc);rerender();}).catch(error=>fail(error,"open the document"));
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
  if("docDismiss" in data){view.notice="";view.kickoff=undefined;refresh();return;}
  if("docClear" in data){view.query="";view.type="ALL";refresh();return;}
  if(data.docPreview!==undefined){view.draft.preview=data.docPreview==="1";refresh();return;}
  if("docNew" in data){view.mode="create";view.notice="";view.draft={title:"",content:"",note:"",base:0,type:view.type==="ALL"?"PLAN":view.type,template:"",preview:false};loadTemplates();refresh();return;}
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
    if(approved.conversation_id)refreshCards(String(approved.conversation_id));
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
  if("docHome" in data&&view.doc){
   openPlanHome(view.doc.id).then(open=>{
    if(open)return;
    view.tab="activity";view.notice="This plan has no conversation yet. Start or choose one below.";refresh();
   }).catch(error=>{view.notice="Could not open the conversation. "+reason(error);refresh();});
   return;
  }
  if("docHomeRetry" in data&&view.doc){retryFollowUp(view.doc.id);return;}
  if("docMove" in data&&view.doc){movePlan(view.doc,0,0);return;}
  if("docStart" in data&&view.doc){chooseHome(view.doc,true);return;}
  if("docChoose" in data&&view.doc){chooseHome(view.doc,false);return;}
  if("docChooseCancel" in data){view.homeChoice=undefined;refresh();return;}
  if(data.docMoveTo&&view.doc){movePlan(view.doc,Number(data.docMoveTo),0);return;}
  if(data.docMoveLead&&view.doc){movePlan(view.doc,0,Number(data.docMoveLead));return;}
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
  if(el?.closest(".orchestration-card,.orchestration-monitor")){orchestrationAction(el,refresh);return;}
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
  if(data.planHome){
   const id=Number(data.planHome),project=card.dataset.documentProject??"";
   openPlanHome(id).then(open=>{if(!open)navigateDocuments({kind:"documents",project,id,tab:"activity"})})
    .catch(error=>{card.querySelector(".plan-card-error")?.remove();card.insertAdjacentHTML("beforeend",'<div class="plan-card-error" role="alert">'+esc(documentError(error,"open the conversation"))+'</div>');});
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
   approveRevision(id,revision).then(approved=>{
    if(data.planConversation)refreshCards(data.planConversation);
    if(data.planType==="PLAN"&&data.planAgent){
     // The Lead is asked in the plan's home, where its notes will arrive.
     const home=approved.conversations?.find(c=>c.id===approved.conversation_id),text=kickoffText(data.planKey??"",revision);
     if(home&&String(home.id)!==data.planConversation)navigateDocuments({kind:"chat",agent:String(home.agent_id),project:String(home.project_id||""),conversation:String(home.id),send:text});
     else send(data.planAgent,data.planProject??"all",text);
    }
    refresh();
   }).catch(error=>{el.removeAttribute("disabled");el.textContent="Approve";card.querySelector(".plan-card-error")?.remove();card.insertAdjacentHTML("beforeend",'<div class="plan-card-error" role="alert">'+esc(documentError(error,"approve the revision"))+'</div>');});
  }
 });
}

// A Stop asks once more on the same button before it stops running work.
const stopArmed=new WeakSet<HTMLElement>();
const orchestrationNotice=(state:string)=>state==="STOPPED"?"Stopped. Running executions of this plan were stopped; nothing restarts until you resume.":state==="PAUSED"?"Paused. Running executions finish; no new issue starts.":"Resumed. Ready issues start as their dependencies finish.";

/** orchestrationAction handles the orchestration card and the plan section
 * of Session Monitor: navigation and the Owner's Pause, Resume and Stop. */
function orchestrationAction(el:HTMLElement,refresh:()=>void){
 const data=el.dataset;
 if(data.planIssue){window.dispatchEvent(new CustomEvent("ae:productivity-navigate",{detail:{kind:"issue",id:data.planIssue,project:data.planIssueProject}}));return;}
 if(data.planWorking!==undefined){window.dispatchEvent(new CustomEvent("ae:productivity-navigate",{detail:{kind:"page",page:"Objectives"}}));return;}
 if(data.openPlan){navigateDocuments({kind:"documents",project:data.planProject??"",id:Number(data.openPlan)});return;}
 if(data.planFollowUps){
  el.setAttribute("disabled","");
  void setFollowUps(Number(data.planId),data.planFollowUps as "ON"|"OFF").then(refresh).catch(error=>{
   el.removeAttribute("disabled");
   el.closest(".orchestration-card")?.insertAdjacentHTML("beforeend",'<div class="orchestration-error plan-card-error" role="alert">'+esc(documentError(error,"change the follow-ups"))+'</div>');
  });
  return;
 }
 if(data.planFollowUpsRetry){retryFollowUp(Number(data.planFollowUpsRetry));return;}
 if(!data.planOrchestrate)return;
 const state=data.planOrchestrate as "RUNNING"|"PAUSED"|"STOPPED";
 if(state==="STOPPED"&&!stopArmed.has(el)){
  stopArmed.add(el);el.textContent="Confirm stop";el.setAttribute("aria-label","Confirm: stop the plan and its running executions");
  setTimeout(()=>{if(el.isConnected){stopArmed.delete(el);el.textContent="Stop";el.removeAttribute("aria-label");}},5000);
  return;
 }
 const section=el.closest<HTMLElement>(".orchestration-card,.orchestration-monitor");
 section?.querySelectorAll("button[data-plan-orchestrate]").forEach(b=>b.setAttribute("disabled",""));
 orchestratePlan(Number(data.planId),state).then(()=>{
  section?.querySelector(".orchestration-error")?.remove();
  section?.insertAdjacentHTML("beforeend",'<small class="orchestration-notice" role="status">'+esc(orchestrationNotice(state))+'</small>');
  reloadDocuments();refresh();
 }).catch(error=>{
  section?.querySelectorAll("button[data-plan-orchestrate]").forEach(b=>b.removeAttribute("disabled"));
  section?.querySelector(".orchestration-error")?.remove();
  section?.insertAdjacentHTML("beforeend",'<div class="orchestration-error plan-card-error" role="alert">'+esc(documentError(error,"change the orchestration"))+'</div>');
 });
}
