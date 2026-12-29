import {escapeHTML} from "./primitives";
import {decisionAnswerable} from "../services/chat-decision";
import type {DecisionBlock,DecisionField} from "../services/chat-conversation";

const has=(block:DecisionBlock,key:string,value:string)=>(block.values[key]??[]).includes(value);

function renderField(b:DecisionBlock,f:DecisionField,locked:boolean){
 const name=escapeHTML(b.id+":"+f.key),key=escapeHTML(f.key),off=locked?" disabled":"";
 const label=f.title||(f.kind==="boolean"?"":f.key);
 let control="";
 if(f.kind==="single"||f.kind==="multi"){
  const type=f.kind==="single"?"radio":"checkbox";
  control='<div class="chat-decision-options">'+(f.options??[]).map(o=>'<label class="chat-decision-option decision-option"><input type="'+type+'" name="'+name+'" data-decision-field="'+key+'" data-decision-value="'+escapeHTML(o.value)+'"'+(has(b,f.key,o.value)?" checked":"")+off+'><span>'+escapeHTML(o.label)+(o.description&&o.description!==o.label?'<small>'+escapeHTML(o.description)+'</small>':"")+'</span></label>').join("")+'</div>';
  if(f.custom)control+='<input type="text" class="chat-decision-text" data-decision-field="'+escapeHTML(f.custom.key)+'" aria-label="'+escapeHTML(f.custom.title||"Other")+'" placeholder="'+escapeHTML(f.custom.description||f.custom.title||"Other")+'" value="'+escapeHTML(b.values[f.custom.key]?.[0]??"")+'"'+off+'>';
 }else if(f.kind==="boolean"){
  control='<label class="chat-decision-option decision-option"><input type="checkbox" data-decision-field="'+key+'"'+(has(b,f.key,"true")?" checked":"")+off+'><span>'+escapeHTML(f.title||f.key)+'</span></label>';
 }else{
  const number=f.kind==="number";
  control='<input type="'+(number?"number":"text")+'" class="chat-decision-text" data-decision-field="'+key+'" aria-label="'+escapeHTML(label||f.key)+'"'+(number?(f.integer?' step="1"':' step="any"')+(f.min!==undefined?' min="'+f.min+'"':"")+(f.max!==undefined?' max="'+f.max+'"':""):(f.max!==undefined?' maxlength="'+f.max+'"':""))+' value="'+escapeHTML(b.values[f.key]?.[0]??"")+'"'+off+'>';
 }
 const caption=f.kind==="boolean"?"":label;
 return '<fieldset class="chat-decision-field"'+(locked?" disabled":"")+'>'+(caption?'<legend>'+escapeHTML(caption)+(f.required?' <span aria-hidden="true">*</span>':"")+'</legend>':"")+(f.description&&f.description!==caption?'<small>'+escapeHTML(f.description)+'</small>':"")+control+'</fieldset>';
}

function answerSummary(b:DecisionBlock){
 const lines:string[]=[];
 for(const f of b.fields){
  const parts=[...(b.values[f.key]??[]),...(f.custom?(b.values[f.custom.key]??[]):[])].map(v=>v.trim()).filter(Boolean);
  if(!parts.length)continue;
  const shown=f.kind==="boolean"?(parts[0]==="true"?"Yes":"No"):f.kind==="single"||f.kind==="multi"?parts.map(v=>f.options?.find(o=>o.value===v)?.label??v).join(", "):parts.join(", ");
  lines.push((f.title||f.key)+": "+shown);
 }
 return lines;
}

export function decisionOutcome(b:DecisionBlock){
 switch(b.status){
  case "pending":return b.error||"";
  case "answering":return b.confirm?"Sending your decision…":"Sending your answer…";
  case "selected":if(b.confirm)return b.action==="decline"?"Rejected · nothing was changed":"Approved";return b.action==="decline"?"Skipped · the agent continues without an answer":"Answered";
  case "timed_out":return b.confirm?"No decision in time · nothing was approved":"No answer in time · the agent stopped this turn";
  case "disconnected":return "The agent disconnected before an answer";
  case "failed":return b.error||"Your answer could not be delivered";
  default:return b.confirm?"Stopped · nothing was approved":"Stopped · no answer was sent";
 }
}

// Live form from the native agent. It reuses the permission card's frame; the
// buttons carry only the form id, and the Owner's draft stays in the block.
export function renderDecision(b:DecisionBlock){
 const pending=b.status==="pending"||b.status==="answering",locked=b.status==="answering";
 const id=escapeHTML(b.id),outcome=decisionOutcome(b);
 if(!pending){
  // A settled form folds into one line; its answers open on demand.
  const answers=b.status==="selected"&&b.action!=="decline"?answerSummary(b):[];
  const brief=answers.length?answers.join(" · "):outcome;
  return '<details class="chat-permission chat-decision done" data-decision-id="'+id+'" aria-label="Decision request"><summary><span aria-hidden="true">◇</span> <strong>'+(b.confirm?escapeHTML(b.title||"Approval"):answers.length?"Answered":"Decision")+'</strong> <small title="'+escapeHTML(brief)+'">'+escapeHTML(brief)+'</small></summary>'+(b.message?'<p'+(b.confirm?' class="chat-decision-scope"':"")+'>'+escapeHTML(b.message)+'</p>':"")+answers.map(l=>'<p class="chat-decision-answer">'+escapeHTML(l)+'</p>').join("")+(answers.length&&outcome!=="Answered"?'<small class="chat-permission-outcome">'+escapeHTML(outcome)+'</small>':"")+'</details>';
 }
 const actions='<div class="chat-permission-actions"><button type="button" class="primary" data-decision-submit="'+id+'"'+(locked||!decisionAnswerable(b)?" disabled":"")+'>'+(b.confirm?"Approve":"Send answer")+'</button><button type="button" class="secondary" data-decision-skip="'+id+'"'+(locked?" disabled":"")+'>'+(b.confirm?"Reject":"Skip")+'</button></div>';
 return '<section class="chat-permission chat-decision'+(b.status==="pending"?" waiting":"")+'" data-decision-id="'+id+'" role="group" aria-label="Decision request"><header><span aria-hidden="true">◇</span> <strong>'+(b.confirm?"Your approval is needed":"Decision needed")+'</strong>'+(b.title?'<small>'+escapeHTML(b.title)+'</small>':"")+'</header>'+(b.message?'<p'+(b.confirm?' class="chat-decision-scope"':"")+'>'+escapeHTML(b.message)+'</p>':"")+b.fields.map(f=>renderField(b,f,locked)).join("")+actions+(outcome?'<small class="chat-permission-outcome" role="status">'+escapeHTML(outcome)+'</small>':"")+'</section>';
}
