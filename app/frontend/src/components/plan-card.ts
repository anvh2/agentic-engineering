// The inline card of a document revision shown in a direct conversation. It
// renders the stored revision it refers to; the chat message keeps no copy.
import {escapeHTML as esc} from "./primitives";
import {renderMarkdown} from "../services/markdown";
import {typeLabel,type ShownRevision} from "../services/documents";
import {approvable,needsApproval,type Objective} from "../services/objectives";
import {approveButton} from "./objective-actions";

/** Cards the Owner expanded to the full Markdown, by card key. */
export const expandedPlanCards=new Set<string>();

export const planCardKey=(shown:ShownRevision)=>shown.id+":"+shown.shown.number;

/** The conversation a card is shown in, whose cards an approval refreshes. */
export interface PlanCardScope {conversation:string}

/** cardStatus is where the card's revision stands against the document. */
export function cardStatus(shown:ShownRevision):{label:string;state:"APPROVED"|"PENDING"|"SUPERSEDED"|"RECORD"}{
 if(shown.type==="REPORT"||shown.type==="RETROSPECTIVE")return {label:"Record",state:"RECORD"};
 if(shown.shown.approved_at)return {label:"Approved",state:"APPROVED"};
 if(shown.shown.number<shown.revision)return {label:"Revision "+shown.revision+" is the latest",state:"SUPERSEDED"};
 if(shown.approved_revision&&shown.shown.impact==="MINOR")return {label:"Minor change · needs no approval",state:"RECORD"};
 return {label:"Awaiting your approval",state:"PENDING"};
}

// Long Markdown is shown compact until the Owner expands the card.
const compactLines=14;

/** The card approves an objective in place only when it shows all that the
 * approval covers: this plan revision, and no description, scope or other
 * document. Otherwise it leads to the Overview, which shows the rest. */
function objectiveApproval(shown:ShownRevision,o:Objective|undefined):string{
 if(!o||!needsApproval(o))return "";
 const covered=approvable(o),only=covered.length===1&&covered[0].id===shown.id&&covered[0].revision===shown.shown.number&&!covered[0].supersedes;
 if(only&&!o.description&&!o.scope)return approveButton(o);
 return '<button type="button" class="plan-card-approve" data-open-objective="'+o.id+'" data-objective-project="'+o.project_id+'">Review and approve</button>';
}

export function renderPlanCard(shown:ShownRevision,scope:PlanCardScope,o?:Objective):string{
 const key=planCardKey(shown),status=cardStatus(shown),expanded=expandedPlanCards.has(key);
 const content=shown.shown.content??"",long=content.split("\n").length>compactLines||content.length>1400;
 const meta=[shown.key,"Revision "+shown.shown.number+(shown.revision>shown.shown.number?" of "+shown.revision:""),shown.shown.author].filter(Boolean).map(esc).join(" · ");
 const approve=status.state!=="PENDING"?"":shown.objective_id?objectiveApproval(shown,o):
  '<button type="button" class="plan-card-approve" data-document-approve="'+shown.id+'" data-document-revision="'+shown.shown.number+'" data-document-conversation="'+esc(scope.conversation)+'">Approve</button>';
 const open='<button type="button" data-open-document="'+shown.id+'" data-document-revision="'+shown.shown.number+'">Open</button>';
 const edit=status.state!=="SUPERSEDED"&&shown.revision===shown.shown.number&&shown.type!=="REPORT"?'<button type="button" data-open-document="'+shown.id+'" data-document-edit>Edit Markdown</button>':"";
 const toggle=long?'<button type="button" class="plan-card-toggle" data-plan-expand="'+esc(key)+'" aria-expanded="'+expanded+'">'+(expanded?"Show less":"Show all")+'</button>':"";
 const objective=shown.objective_id?'<button type="button" data-open-objective="'+shown.objective_id+'" data-objective-project="'+shown.project_id+'">'+esc(shown.objective_key||"Objective")+'</button>':"";
 return '<section class="plan-card" data-plan-card="'+esc(key)+'" data-state="'+status.state+'" data-document-project="'+shown.project_id+'" aria-label="'+esc(typeLabel(shown.type)+" "+shown.key)+'">'+
  '<header class="plan-card-header"><span class="plan-card-type">'+esc(typeLabel(shown.type))+'</span><strong class="plan-card-title">'+esc(shown.shown.title||shown.title)+'</strong>'+
  '<span class="plan-card-status" data-state="'+status.state+'">'+esc(status.label)+'</span></header>'+
  '<small class="plan-card-meta">'+meta+'</small>'+
  '<div class="plan-card-preview group-body markdown'+(long&&!expanded?" compact":"")+'">'+renderMarkdown(content||"*Empty document*")+'</div>'+
  '<footer class="plan-card-actions">'+toggle+'<span class="plan-card-grow"></span>'+objective+open+edit+approve+'</footer></section>';
}

/** interleave places each card after the agent reply of the turn that showed
 * it, or before the next message of the Owner; cards of a running turn come
 * last, above its live output. */
export function interleave(messages:{at?:string;author:string}[],rendered:string[],shown:ShownRevision[],card:(s:ShownRevision)=>string):string{
 const after=new Map<number,string[]>(),before=new Map<number,string[]>(),tail:string[]=[];
 for(const s of shown){
  const at=Date.parse(String(s.at));
  const index=messages.findIndex(m=>m.at!==undefined&&Date.parse(m.at)>=at);
  if(index<0){tail.push(card(s));continue;}
  const target=messages[index].author==="You"?before:after;
  target.set(index,[...(target.get(index)??[]),card(s)]);
 }
 return rendered.map((html,i)=>(before.get(i)??[]).join("")+html+(after.get(i)??[]).join("")).join("")+tail.join("");
}
