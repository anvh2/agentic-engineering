import {escapeHTML} from "./primitives";

export interface DecisionQuestion {
 id:string;
 label:string;
 description?:string;
 multiple?:boolean;
 options:{id:string;label:string}[];
 allowCustom?:boolean;
}
export interface DecisionCard {
 id:string;
 title:string;
 questions:DecisionQuestion[];
 status:"pending"|"answering"|"answered"|"cancelled"|"failed";
 outcome?:string;
}
export interface DecisionAnswer {questionId:string;optionIds:string[];custom?:string}

export function renderDecisionCard(card:DecisionCard):string {
 const pending=card.status==="pending";
 const questions=card.questions.map((q,i)=>{
  const name=escapeHTML(card.id+"-"+i);
  return '<fieldset data-decision-question="'+escapeHTML(q.id)+'"'+(pending?"":" disabled")+'><legend>'+escapeHTML(q.label)+'</legend>'+(q.description?'<p>'+escapeHTML(q.description)+'</p>':"")+q.options.map(o=>'<label class="decision-option"><input type="'+(q.multiple?"checkbox":"radio")+'" name="'+name+'" value="'+escapeHTML(o.id)+'" data-decision-option> <span>'+escapeHTML(o.label)+'</span></label>').join("")+(q.allowCustom?'<label class="decision-custom">Other answer<input type="text" data-decision-custom autocomplete="off"></label>':"")+'</fieldset>';
 }).join("");
 return '<section class="chat-permission chat-decision" data-decision-id="'+escapeHTML(card.id)+'" aria-label="Agent decision request"><header><strong>'+escapeHTML(card.title)+'</strong></header>'+ (pending?questions+'<button type="button" class="primary" data-decision-submit="'+escapeHTML(card.id)+'">Submit answer</button>':'<p role="status">'+escapeHTML(card.outcome||card.status)+'</p>')+'</section>';
}

export function readDecisionAnswers(card:HTMLElement):DecisionAnswer[] {
 return Array.from(card.querySelectorAll<HTMLElement>("[data-decision-question]")).map(q=>{
  const custom=q.querySelector<HTMLInputElement>("[data-decision-custom]")?.value.trim();
  return {questionId:q.dataset.decisionQuestion!,optionIds:Array.from(q.querySelectorAll<HTMLInputElement>("[data-decision-option]:checked")).map(o=>o.value),...(custom?{custom}:{})};
 });
}
