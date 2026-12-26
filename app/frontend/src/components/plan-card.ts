// The inline card of a document revision shown in a direct conversation. It
// renders the stored revision it refers to; the chat message keeps no copy.
import {escapeHTML as esc} from "./primitives";
import {renderMarkdown} from "../services/markdown";
import {typeLabel,type ShownRevision} from "../services/documents";

/** Cards the Owner expanded to the full Markdown, by card key. */
export const expandedPlanCards=new Set<string>();

export const planCardKey=(shown:ShownRevision)=>shown.id+":"+shown.shown.number;

/** The conversation a card is shown in, for the message sent on approval. */
export interface PlanCardScope {agent:string;project:string;conversation:string}

/** cardStatus is where the card's revision stands against the document. */
export function cardStatus(shown:ShownRevision):{label:string;state:"APPROVED"|"PENDING"|"SUPERSEDED"}{
 if(shown.shown.approved_at)return {label:"Approved",state:"APPROVED"};
 if(shown.shown.number<shown.revision)return {label:"Revision "+shown.revision+" is the latest",state:"SUPERSEDED"};
 return {label:"Awaiting your approval",state:"PENDING"};
}

// Long Markdown is shown compact until the Owner expands the card.
const compactLines=14;

export function renderPlanCard(shown:ShownRevision,scope:PlanCardScope):string{
 const key=planCardKey(shown),status=cardStatus(shown),expanded=expandedPlanCards.has(key);
 const content=shown.shown.content??"",long=content.split("\n").length>compactLines||content.length>1400;
 const plan=shown.type==="PLAN";
 const meta=[shown.key,"Revision "+shown.shown.number+(shown.revision>shown.shown.number?" of "+shown.revision:""),shown.shown.author].filter(Boolean).map(esc).join(" · ");
 const approve=status.state==="PENDING"?'<button type="button" class="plan-card-approve" data-plan-approve="'+shown.id+'" data-plan-revision="'+shown.shown.number+'" data-plan-key="'+esc(shown.key)+'" data-plan-type="'+esc(shown.type)+'" data-plan-agent="'+esc(scope.agent)+'" data-plan-project="'+esc(scope.project)+'" data-plan-conversation="'+esc(scope.conversation)+'">'+(plan?"Approve plan":"Approve")+'</button>':"";
 const open='<button type="button" data-open-document="'+shown.id+'" data-document-revision="'+shown.shown.number+'">Open</button>';
 const edit=status.state==="APPROVED"&&shown.revision===shown.shown.number||status.state==="PENDING"?'<button type="button" data-open-document="'+shown.id+'" data-document-edit>Edit Markdown</button>':"";
 const toggle=long?'<button type="button" class="plan-card-toggle" data-plan-expand="'+esc(key)+'" aria-expanded="'+expanded+'">'+(expanded?"Show less":"Show full "+(plan?"plan":"document"))+'</button>':"";
 // A plan shown outside its home links to it: its notes and orchestration are there.
 const home=plan&&String(shown.conversation_id)!==scope.conversation?'<button type="button" data-plan-home="'+shown.id+'">'+(shown.conversation_id?"Open plan conversation":"Give it a conversation")+'</button>':"";
 return '<section class="plan-card" data-plan-card="'+esc(key)+'" data-state="'+status.state+'" data-document-project="'+shown.project_id+'" aria-label="'+esc(typeLabel(shown.type)+" "+shown.key)+'">'+
  '<header class="plan-card-header"><span class="plan-card-type">'+esc(typeLabel(shown.type))+'</span><strong class="plan-card-title">'+esc(shown.shown.title||shown.title)+'</strong>'+
  '<span class="plan-card-status" data-state="'+status.state+'">'+esc(status.label)+'</span></header>'+
  '<small class="plan-card-meta">'+meta+'</small>'+
  '<div class="plan-card-preview group-body markdown'+(long&&!expanded?" compact":"")+'">'+renderMarkdown(content||"*Empty document*")+'</div>'+
  '<footer class="plan-card-actions">'+toggle+'<span class="plan-card-grow"></span>'+home+open+edit+approve+'</footer></section>';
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
