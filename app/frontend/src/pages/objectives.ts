// Objectives, a view of Working: the goals of a project. A list on the left,
// what waits for the Owner first; on the right one Overview to approve the
// work, follow it and accept the result. Its documents open in Documents, its
// conversation in Chat and its issues in Working; nothing is shown twice. What
// only sets up how the agents work is folded until it is asked for.
import "../components/documents.css";
import {escapeHTML as esc} from "../components/primitives";
import {approveButton,type SendToLead} from "../components/objective-actions";
import {controlButtons,controls,followUpControl,issueRow,objectiveState,objectiveStateLabel,percent,progressText} from "../components/orchestration-card";
import {renderMarkdown} from "../services/markdown";
import {acceptObjective,acceptance,approvable,byAttention,conversationOptions,createObjective,moveConversation,needsApproval,objectiveDetail,objectiveList,ownerAsk,planEvidence,planOf,reasonOf,reportOf,stageLabel,updateObjective,type ConversationOptions,type Evidence,type Objective,type ObjectiveDocument,type ObjectiveSummary} from "../services/objectives";
import {byReadingOrder,typeLabel} from "../services/documents";
import {orchestrationView} from "../services/orchestration";
import {dbId} from "../services/views";
import {ago,chip,conversationAvatar,documentsView,navigateDocuments,plainTitle,when} from "./documents";
import {navigateProductivity} from "../daily/navigation";
import type {ViewContext} from "../view-context";

interface Draft {title:string;description:string;scope:string}
const empty=():Draft=>({title:"",description:"",scope:""});
/** The view's state, kept across renders and while an issue is open. */
export const objectivesView={
 selected:0,
 mode:"view" as "view"|"create"|"edit",project:"",shown:0,draft:empty(),note:"",busy:false,notice:"",
 // The conversations an objective can be given, while the Owner chooses one;
 // ask sends its Lead the request for a plan once it has one.
 choice:undefined as {id:number;ask:boolean;options?:ConversationOptions}|undefined,
 // The folded parts the Owner opened or closed, by name.
 open:new Map<string,boolean>(),accepted:undefined as boolean|undefined,
};
const view=objectivesView;
let rerender=()=>{};

/** showObjective selects an objective, such as one linked from an issue. */
export function showObjective(id:number){view.selected=id;view.mode="view";view.notice="";}

export function objectivesProject(ctx:ViewContext):string{
 if(ctx.nav.projectFilter!=="all")return ctx.nav.projectFilter;
 return ctx.state.projects.some(p=>p.id===view.project)?view.project:ctx.state.projects[0]?.id??"";
}
const selected=(rows:ObjectiveSummary[])=>rows.find(o=>o.id===view.selected)??byAttention(rows)[0];
const current=(ctx:ViewContext):Objective|undefined=>{
 const row=selected(objectiveList(objectivesProject(ctx)).value??[]);
 return row&&objectiveDetail(row.id).value;
};

/** summaryLabel is the state of an objective in the list, which has no
 * issues to derive more from. */
const summaryLabel=(o:ObjectiveSummary)=>ownerAsk(o)||(o.stage==="IN_PROGRESS"&&(o.orchestration==="PAUSED"||o.orchestration==="STOPPED")?(o.orchestration==="PAUSED"?"Paused":"Stopped"):stageLabel(o.stage));

function renderList(ctx:ViewContext,project:string,rows:ObjectiveSummary[],open:number|undefined):string{
 const entry=objectiveList(project);
 const projects=ctx.nav.projectFilter==="all"&&ctx.state.projects.length>1?'<div class="docs-nav-tools"><select class="docs-nav-project" aria-label="Project" data-objective-choose-project>'+ctx.state.projects.map(p=>'<option value="'+esc(p.id)+'"'+(p.id===project?" selected":"")+'>'+esc(p.name)+'</option>').join("")+'</select></div>':"";
 const row=(o:ObjectiveSummary)=>'<button type="button" class="docs-row" data-objective-select="'+o.id+'" aria-current="'+(o.id===open&&view.mode!=="create")+'">'+
  '<span class="docs-row-title"><span class="docs-dot" data-state="'+(needsApproval(o)||o.stage==="DRAFT"?"PENDING":"APPROVED")+'"></span><span>'+esc(o.title)+'</span></span>'+
  '<small'+(ownerAsk(o)?' data-waiting':"")+'>'+esc([o.key,summaryLabel(o),o.progress.total?(o.progress.done+o.progress.reviewed)+"/"+o.progress.total:""].filter(Boolean).join(" · "))+'</small></button>';
 const ordered=byAttention(rows),accepted=ordered.filter(o=>o.stage==="ACCEPTED"),expanded=view.accepted??accepted.some(o=>o.id===open);
 const list=ordered.filter(o=>o.stage!=="ACCEPTED").map(row).join("")+(accepted.length?'<section class="docs-group"><button type="button" class="docs-group-toggle" data-objective-accepted aria-expanded="'+expanded+'"><span>Accepted</span><small>'+accepted.length+'</small></button>'+(expanded?accepted.map(row).join(""):"")+'</section>':"");
 const note=entry.error?'<p class="docs-nav-note" role="alert">'+esc(entry.error)+'</p>':!entry.loaded?'<p class="docs-nav-note">Loading…</p>':!rows.length?'<p class="docs-nav-note">No objectives yet.</p>':"";
 return '<nav class="docs-nav" aria-label="Objectives">'+projects+'<div class="docs-nav-list">'+list+note+'</div></nav>'+
  '<div class="docs-resize" role="separator" aria-orientation="vertical" aria-label="Resize objectives" tabindex="0" data-doc-resize></div>';
}

const notice=()=>view.notice?'<div class="docs-notice" role="status"><span>'+esc(view.notice)+'</span><button type="button" class="docs-icon" data-objective-dismiss aria-label="Dismiss">×</button></div>':"";
const off=()=>view.busy?" disabled":"";

function renderForm(o?:Objective):string{
 const d=view.draft;
 const text=(name:"description"|"scope",label:string,placeholder:string)=>'<label class="objective-label">'+label+'<textarea class="docs-markdown objective-text" data-objective-draft="'+name+'" placeholder="'+esc(placeholder)+'">'+esc(d[name])+'</textarea></label>';
 return '<div class="docs-main-scroll"><div class="docs-sheet docs-editor"><header class="docs-head"><div class="docs-meta">'+(o?esc(o.key)+(o.approval_id?" · a new scope needs your approval again":""):"New objective")+'</div>'+
  '<input class="docs-title-input" data-objective-draft="title" value="'+esc(d.title)+'" maxlength="200" placeholder="What should be true when this is done?" aria-label="Title"></header>'+
  text("description","Description","Why this matters and what the result is. Markdown.")+text("scope","Scope","What is in and what is out. Markdown.")+notice()+
  '<footer class="docs-editor-actions"><button type="button" data-objective-cancel>Cancel</button><button type="button" class="primary" data-objective-save'+off()+'>'+(o?"Save":"Create objective")+'</button></footer></div></div>';
}

/** covers lists exactly what an approval records. */
function covers(o:Objective):string{
 const before=o.approval?.metadata;
 const text=!before?"Title, description and scope as shown below":before.scope!==o.scope?"The scope, which changed since you approved it":"";
 return '<ul>'+(text?'<li>'+text+'</li>':"")+approvable(o).map(d=>'<li><button type="button" class="docs-link-button" data-objective-document="'+d.id+'">'+esc(d.key+" revision "+d.revision+" · "+d.title)+'</button>'+(before?d.approved_revision===d.revision?" (unchanged)":d.approved_revision?" (revision "+d.approved_revision+" is approved)":" (new)":"")+(d.supersedes&&d.approved_revision!==d.revision?", which replaces "+esc(d.supersedes):"")+'</li>').join("")+'</ul>';
}

// What an Accept button covers, so a click accepts what was on screen.
const acceptanceShown=(o:Objective)=>JSON.stringify(acceptance(o));

/** renderDecision is what waits for the Owner now: a plan to ask for, an
 * approval, or the acceptance. There is never more than one. */
function renderDecision(o:Objective,ctx:ViewContext):string{
 const box=(title:string,body:string,actions:string)=>'<section class="objective-decision" aria-label="'+esc(title)+'"><header><strong>'+esc(title)+'</strong></header>'+body+(actions?'<footer><span class="docs-grow"></span>'+actions+'</footer>':"")+'</section>';
 if(needsApproval(o))return box(o.approval_id?"A change awaits your approval":"Awaiting your approval",covers(o)+'<p class="docs-quiet">'+(o.approval_id?"Issues already planned go on; new ones wait for this approval.":"After you approve, the Lead breaks the plan into issues and Antra runs them. You are asked again only for a material change, and to accept the result.")+'</p>',approveButton(o));
 if(o.stage==="DRAFT")return box("No plan yet",'<p class="docs-quiet">The Lead writes the plan from the description and scope; you approve it here.</p>','<button type="button" class="primary" data-objective-ask'+off()+'>Ask the Lead for a plan</button>')+(view.choice?.ask?renderChoice(o,ctx):"");
 if(o.stage!=="DELIVERY_REVIEW")return "";
 const outside=(o.issues??[]).filter(i=>i.planned&&i.reviewed&&!i.integrated).map(i=>i.key),report=reportOf(o);
 const warning=outside.length?'<p class="docs-quiet" role="alert">Antra has not found the reviewed change of '+esc(outside.join(", "))+' in the target branch.</p>':"";
 if(o.blockers?.length)return box("Not ready to accept",'<ul>'+o.blockers.map(b=>'<li>'+esc(b[0].toUpperCase()+b.slice(1))+'</li>').join("")+'</ul>'+warning,"");
 return box("Ready for you to accept",'<p class="docs-quiet">'+esc(report?report.key+" revision "+report.revision+" says "+(report.verdict==="LIMITATIONS"?"the delivery is ready with known limitations":"the delivery is ready")+". Accepting also accepts every reviewed issue below.":"")+'</p>'+warning+
  '<textarea data-objective-note maxlength="2000" placeholder="Note (optional)" aria-label="Acceptance note">'+esc(view.note)+'</textarea>',
  (report?'<button type="button" data-objective-document="'+report.id+'">Read the report</button>':"")+'<button type="button" class="primary" data-objective-accept="'+esc(acceptanceShown(o))+'"'+off()+'>Accept objective</button>');
}

const prose=(title:string,text:string)=>text?'<section class="docs-section"><h3>'+title+'</h3><article class="docs-prose">'+renderMarkdown(text,{document:true})+'</article></section>':"";

function renderDocuments(o:Objective):string{
 const status=(d:ObjectiveDocument)=>d.type==="REPORT"?({READY:"Ready",LIMITATIONS:"Ready with limitations",NOT_READY:"Not ready"} as Record<string,string>)[d.verdict??""]??"No verdict":
  d.type==="RETROSPECTIVE"?"":!d.approved_revision?"Not approved":d.approved_revision===d.revision?"Approved":d.material?"Change awaits approval":"Minor change";
 const rows=[...(o.documents??[])].sort(byReadingOrder);
 return '<section class="docs-section"><h3>Documents<span class="docs-grow"></span><button type="button" class="docs-link-button" data-objective-add-document>Add</button></h3>'+(rows.length?rows.map(d=>'<button type="button" class="objective-document" data-objective-document="'+d.id+'"><span>'+esc(d.type==="REPORT"?"Delivery report":typeLabel(d.type))+'</span><strong title="'+esc(d.title)+'">'+esc(d.title)+'</strong><small>'+esc([d.key,"revision "+d.revision,status(d)].filter(Boolean).join(" · "))+'</small></button>').join(""):'<p class="docs-quiet">None yet.</p>')+'</section>';
}

function renderIssues(o:Objective,ctx:ViewContext):string{
 const {objective,issues}=orchestrationView(ctx.state,o),p=o.progress;
 return '<section class="docs-section"><h3>Issues'+(p.total?'<small>'+esc(progressText(p))+'</small>':"")+'<span class="docs-grow"></span>'+(o.stage==="ACCEPTED"?"":'<button type="button" class="docs-link-button" data-objective-new-issue>New issue</button>')+'</h3>'+
  (p.total?'<div class="orchestration-progress" role="progressbar" aria-valuemin="0" aria-valuemax="'+p.total+'" aria-valuenow="'+(p.done+p.reviewed)+'" aria-label="Work done or reviewed"><span style="width:'+percent(p)+'%"></span></div>':"")+
  (issues.length?'<ul class="orchestration-list">'+issues.map(i=>issueRow(i,objective.project)).join("")+'</ul>':'<p class="docs-quiet">'+(o.approval_id?"The Lead creates them from the approved plan.":"After you approve, the Lead breaks the plan into issues.")+'</p>')+'</section>';
}

const evidenceKind:Record<string,string>={CI:"CI",CHECK:"Check",SCREENSHOT:"Screenshot",NOTE:"Note"};
// The records shown; the acceptance rests on the latest ones.
const evidenceShown=10;
// Evidence says who observed it: Antra read it itself, or an agent reported it.
function evidenceRow(e:Evidence):string{
 const exit=e.detail?.exit_code,result=e.kind==="CHECK"&&exit!=null?chip(exit===0?"Passed":"Failed, exit "+exit,exit===0?"PASSED":"FAILED"):"";
 const from=[e.key,e.provenance==="ANTRA"?"read by Antra":"reported by "+e.recorded_by+" ("+e.role+")",e.commit_sha?(e.repository?e.repository+" ":"")+e.commit_sha.slice(0,8)+(e.dirty?" with uncommitted changes":""):"",when(e.created_at)].filter(Boolean).join(" · ");
 const more=[e.detail?.scenario?'<p class="docs-quiet">'+esc(e.detail.scenario)+'</p>':"",e.output?'<pre>'+esc(e.output)+'</pre>':""].join("");
 const text='<span class="docs-revision-head"><span class="objective-evidence-kind">'+esc(evidenceKind[e.kind]??e.kind)+'</span><strong>'+esc(e.summary)+'</strong><span class="docs-grow"></span>'+result+'</span><small>'+esc(from)+(more?' · <u>'+(e.output?"output":"scenario")+'</u>':"")+'</small>';
 return '<li class="docs-revision objective-evidence">'+(more?'<details><summary>'+text+'</summary>'+more+'</details>':text)+'</li>';
}
// Folded parts stay as the Owner left them while the page renders again.
const folded=(name:string,title:string,body:string,open=false)=>'<details class="docs-section" data-objective-fold="'+name+'"'+(view.open.get(name)??open?" open":"")+'><summary>'+title+'</summary>'+body+'</details>';
function renderEvidence(o:Objective):string{
 const plan=planOf(o);
 if(!plan)return "";
 const entry=planEvidence(plan.id),rows=[...(entry.value??[])].reverse(),shown=rows.slice(0,evidenceShown);
 const body=entry.error?'<p class="docs-notice" role="alert">Could not read the evidence. '+esc(entry.error)+'</p>':!entry.loaded?'<p class="docs-quiet">Loading…</p>':
  rows.length?'<ol class="docs-history">'+shown.map(evidenceRow).join("")+'</ol>':'<p class="docs-quiet">None recorded. Agents record the checks they ran and Antra the CI results it read.</p>';
 return folded("evidence","Evidence"+(rows.length>shown.length?'<small>latest '+shown.length+' of '+rows.length+'</small>':rows.length?" · "+rows.length:""),body,Boolean(entry.error)||o.stage==="DELIVERY_REVIEW");
}

// How the agents work on it: the primary conversation, which its notes and
// follow-ups go to, and stopping what runs.
function renderAutomation(o:Objective,ctx:ViewContext):string{
 const c=o.conversation?.id?o.conversation:undefined,{objective}=orchestrationView(ctx.state,o);
 const state=c?'<p class="docs-quiet">Its Lead is '+esc(conversationAvatar(c,ctx).name)+', in “'+esc(plainTitle(c.title)||"a conversation")+'”'+(c.archived?" (archived)":"")+'. Antra reports there.'+(o.shared_with?.length?' It is shared with '+esc(o.shared_with.join(", "))+'.':"")+'</p>':'<p class="docs-quiet">No Lead yet: nobody plans it, and Antra reports nowhere.</p>';
 const buttons=o.stage==="ACCEPTED"?"":'<div class="docs-home-actions">'+(c?'<button type="button" data-objective-move'+off()+'>Move to a new conversation</button>':'<button type="button" data-objective-start'+off()+'>Start a conversation</button>')+'<button type="button" data-objective-choose'+off()+'>Choose a conversation</button></div>';
 const choosing=view.choice?.id===o.id&&!view.choice.ask,stop=controls(objective).filter(target=>target==="STOPPED");
 const follow=c&&o.stage!=="ACCEPTED"&&o.stage!=="DRAFT"?followUpControl(objective):"";
 const run=follow||stop.length?'<div class="orchestration-follow-up-row">'+follow+'<span class="docs-grow"></span>'+(stop.length?'<small>Stops running work too</small>'+controlButtons(objective,stop):"")+'</div>':"";
 const body=state+buttons+(choosing?renderChoice(o,ctx):"")+run;
 return choosing?'<details class="docs-section" open><summary>Lead and automation</summary>'+body+'</details>':folded("automation","Lead and automation",body,!c&&o.stage!=="ACCEPTED"&&o.stage!=="DRAFT");
}

function renderChoice(o:Objective,ctx:ViewContext):string{
 if(view.choice?.id!==o.id)return "";
 const options=view.choice.options;
 if(!options)return '<p class="docs-quiet">Reading the conversations…</p>';
 const leads=(options.leads??[]).map(l=>'<li><button type="button" class="docs-conversation" data-objective-lead="'+l.id+'">New conversation with '+esc(l.name)+'</button></li>').join("");
 const existing=(options.conversations??[]).filter(c=>c.id!==o.conversation?.id).map(c=>{
  const who=conversationAvatar(c,ctx);
  return '<li><button type="button" class="docs-conversation" data-objective-conversation="'+c.id+'">'+who.html+'<span class="docs-conversation-text"><strong>'+esc(plainTitle(c.title)||"Conversation with "+who.name)+'</strong><small>'+esc(who.name)+'</small></span></button></li>';
 }).join("");
 return (leads||existing?'<ul class="docs-conversations" aria-label="Conversations for this objective">'+leads+existing+'</ul>':'<p class="docs-quiet">No Lead is available. Add an active agent with the Lead role.</p>')+
  '<button type="button" class="docs-link-button" data-objective-choose-cancel>Cancel</button>';
}

const eventLabel:Record<string,string>={CREATED:"Created",IMPORTED:"Imported from its plan",UPDATED:"Updated",APPROVED:"Approved",ACCEPTED:"Accepted",MEMBER_ADDED:"Added",MEMBER_REMOVED:"Removed"};
function renderHistory(o:Objective):string{
 const events=[...(o.events??[])].reverse();
 return folded("history","History · "+events.length,'<ol class="docs-history">'+events.map(e=>{
  const m=e.metadata,member=m?.member?.key??"",covered=(m?.documents??[]).map(d=>d.key+" revision "+d.revision).join(", ");
  return '<li class="docs-revision"><span class="docs-revision-head"><strong>'+esc((eventLabel[e.kind]??e.kind)+(member?" "+member:""))+'</strong><span class="docs-grow"></span><small>'+esc(when(e.created_at))+'</small></span><small>'+esc([e.author+(e.actor==="RUNTIME"?" (agent)":""),covered,m?.reason].filter(Boolean).join(" · "))+'</small></li>';
 }).join("")+'</ol>');
}

function renderOverview(o:Objective,ctx:ViewContext):string{
 const {objective,issues}=orchestrationView(ctx.state,o),state=objectiveState(objective,issues),plan=planOf(o);
 const actions=(plan?'<button type="button" data-objective-document="'+plan.id+'">Read the plan</button>':"")+(o.conversation?.id?'<button type="button" data-objective-chat>Chat with Lead</button>':"")+controlButtons(objective,controls(objective).filter(target=>target!=="STOPPED"))+(o.stage==="ACCEPTED"?"":'<button type="button" data-objective-edit>Edit</button>');
 // Before the approval the goal is what there is to read; after it, the work.
 const goal=prose("Description",o.description)+prose("Scope",o.scope),work=renderIssues(o,ctx),documents=renderDocuments(o);
 return '<div class="docs-main-scroll" data-shown="objective:'+o.id+'"><div class="docs-sheet"><header class="docs-head"><div class="docs-meta"><span>'+esc(o.key)+'</span>'+chip(objectiveStateLabel(state),state)+'<span class="docs-grow"></span><span class="docs-actions">'+actions+'</span></div>'+
  '<h1 class="docs-title">'+esc(o.title)+'</h1><p class="docs-byline">'+esc([o.author,"updated "+ago(o.updated_at),o.approved_at?"approved "+ago(o.approved_at):"",o.accepted_at?"accepted "+ago(o.accepted_at):""].filter(Boolean).join(" · "))+'</p></header>'+
  notice()+renderDecision(o,ctx)+'<div class="objective-overview">'+(o.stage==="DRAFT"?goal+documents+work:work+documents+goal)+renderEvidence(o)+renderAutomation(o,ctx)+renderHistory(o)+'</div></div></div>';
}

export function renderObjectives(ctx:ViewContext):string{
 const project=objectivesProject(ctx);
 const page=(main:string,nav="")=>'<div class="docs-workspace" data-objectives style="--docs-nav-width:'+documentsView.navWidth+'px">'+nav+'<div class="docs-main">'+main+'</div></div>';
 if(!project)return page('<div class="docs-empty"><strong>No project yet</strong><p>Create a project to give your agents an objective.</p></div>');
 const entry=objectiveList(project),rows=entry.value??[],row=selected(rows);
 if(!view.selected&&row)view.selected=row.id;
 // What the Owner typed or was told belongs to one objective.
 if(row?.id!==view.shown){view.shown=row?.id??0;view.note="";view.choice=undefined;view.open.clear();if(view.mode==="edit")view.mode="view";}
 const detail=row?objectiveDetail(row.id):undefined,o=detail?.value;
 const main=view.mode==="create"?renderForm():view.mode==="edit"&&o?renderForm(o):o?renderOverview(o,ctx):
  detail?.error?'<div class="docs-empty"><p role="alert">'+esc(detail.error)+'</p></div>':row||!entry.loaded?'<div class="docs-empty"><p>Loading…</p></div>':
  '<div class="docs-empty"><strong>No objectives in '+esc(ctx.state.projects.find(p=>p.id===project)?.name??"this project")+'</strong><p>An objective is a goal your team works towards: you approve its plan once and accept the result once. Ask the Lead in Chat, or write one yourself.</p><button type="button" data-objective-new>New objective</button></div>';
 return page(main,renderList(ctx,project,rows,row?.id));
}

/** change runs a write of the page: its button is off meanwhile, and a
 * refusal says why. */
function change<T>(action:string,write:Promise<T>,then:(value:T)=>void){
 view.busy=true;view.notice="";rerender();
 write.then(value=>{view.busy=false;then(value);}).catch(error=>{view.busy=false;view.notice="Could not "+action+". "+reasonOf(error);}).finally(rerender);
}

const planRequest=(o:Objective)=>"Write the plan of "+o.key+" (`antra objective get "+o.key+"`): `antra guide lead-planning` says how. Store it with `antra documents create --type plan --objective "+o.key+"`, then tell me in a few lines what you propose and what I must decide.";

/** move gives an objective its primary conversation: an existing one, or a
 * new one with agent, or with its current Lead when both are zero. */
function move(o:Objective,conversation:number,agent:number,ask:boolean,send:SendToLead){
 view.choice=undefined;
 change("move the objective",moveConversation(o,conversation,agent),moved=>{
  if(ask)askPlan(moved,send);else view.notice="Antra now reports in that conversation.";
 });
}
function askPlan(o:Objective,send:SendToLead){
 const c=o.conversation;
 if(!c?.id){choose(o,true,true,send);return}
 send(String(c.agent_id),c.project_id?String(c.project_id):"all",String(c.id),planRequest(o));
 view.notice="Asked "+(c.agent_name||"the Lead")+" for a plan. It appears here for your approval.";
}
/** choose reads the conversations an objective can have. With start, the only
 * Lead gets a new one at once. */
function choose(o:Objective,start:boolean,ask:boolean,send:SendToLead){
 const choice:NonNullable<typeof view.choice>={id:o.id,ask};
 view.choice=choice;view.notice="";rerender();
 conversationOptions(o.id).then(options=>{
  if(view.choice!==choice)return;
  if(start&&options.leads?.length===1){move(o,0,options.leads[0].id,ask,send);return}
  choice.options=options;rerender();
 }).catch(error=>{if(view.choice===choice){view.choice=undefined;view.notice="Could not read the conversations. "+reasonOf(error);rerender();}});
}

/** installObjectivePage wires the view. refresh renders it again. */
export function installObjectivePage(root:HTMLElement,ctx:ViewContext,refresh:()=>void,send:SendToLead){
 rerender=refresh;
 root.addEventListener("click",event=>{
  const el=event.target instanceof Element?event.target.closest<HTMLElement>("button"):null;
  if(!el)return;
  const data=el.dataset;
  // This one stands in the header of Working.
  if("objectiveNew" in data){view.mode="create";view.draft=empty();view.notice="";refresh();return;}
  if(!el.closest("[data-objectives]"))return;
  const o=current(ctx);
  if(data.objectiveSelect){showObjective(Number(data.objectiveSelect));refresh();return;}
  if("objectiveAccepted" in data){view.accepted=el.getAttribute("aria-expanded")!=="true";refresh();return;}
  if("objectiveCancel" in data){view.mode="view";view.notice="";refresh();return;}
  if("objectiveDismiss" in data){view.notice="";refresh();return;}
  if("objectiveSave" in data){
   const d=view.draft,title=d.title.trim();
   if(!title){view.notice="Give the objective a title.";refresh();return;}
   if(view.mode==="edit"&&o)change("save the objective",updateObjective(o,title,d.description.trim(),d.scope.trim()),()=>{view.mode="view";});
   else change("create the objective",createObjective(dbId(objectivesProject(ctx)),title,d.description.trim(),d.scope.trim()),saved=>{showObjective(saved.id);});
   return;
  }
  if(!o)return;
  const project=String(o.project_id);
  if("objectiveEdit" in data){view.mode="edit";view.notice="";view.draft={title:o.title,description:o.description,scope:o.scope};refresh();return;}
  if("objectiveAsk" in data){askPlan(o,send);refresh();return;}
  if(data.objectiveAccept){
   if(data.objectiveAccept!==acceptanceShown(o)){view.notice="The report or a review changed since it was shown. Look at it again before accepting.";refresh();return;}
   change("accept the objective",acceptObjective(o,view.note.trim()),accepted=>{view.note="";view.notice="Accepted "+accepted.key+".";});
   return;
  }
  if("objectiveChat" in data){const c=o.conversation;navigateDocuments({kind:"chat",agent:String(c.agent_id),project:String(c.project_id||""),conversation:String(c.id)});return;}
  if(data.objectiveDocument){navigateDocuments({kind:"documents",project,id:Number(data.objectiveDocument)});return;}
  if("objectiveAddDocument" in data){navigateDocuments({kind:"new-document",project,objective:String(o.id),type:planOf(o)?"DESIGN":"PLAN"});return;}
  if("objectiveNewIssue" in data){navigateProductivity({kind:"new-issue",project,status:"TODO",objective:String(o.id)});return;}
  if("objectiveMove" in data){move(o,0,0,false,send);return;}
  if("objectiveStart" in data){choose(o,true,false,send);return;}
  if("objectiveChoose" in data){choose(o,false,false,send);return;}
  if("objectiveChooseCancel" in data){view.choice=undefined;refresh();return;}
  if(data.objectiveConversation){move(o,Number(data.objectiveConversation),0,Boolean(view.choice?.ask),send);return;}
  if(data.objectiveLead)move(o,0,Number(data.objectiveLead),Boolean(view.choice?.ask),send);
 });
 // toggle does not bubble.
 root.addEventListener("toggle",event=>{
  const el=event.target;
  if(el instanceof HTMLDetailsElement&&el.isConnected&&el.dataset.objectiveFold)view.open.set(el.dataset.objectiveFold,el.open);
 },true);
 root.addEventListener("input",event=>{
  const el=event.target;
  if(!(el instanceof HTMLInputElement||el instanceof HTMLTextAreaElement)||!el.closest("[data-objectives]"))return;
  if(el.dataset.objectiveDraft)view.draft[el.dataset.objectiveDraft as keyof Draft]=el.value;
  else if(el.hasAttribute("data-objective-note"))view.note=el.value;
 });
 root.addEventListener("change",event=>{
  const el=event.target;
  if(el instanceof HTMLSelectElement&&el.hasAttribute("data-objective-choose-project")){view.project=el.value;showObjective(0);refresh();}
 });
}
