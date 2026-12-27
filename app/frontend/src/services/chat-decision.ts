import type {ChatBlock,DecisionBlock,DecisionField} from "./chat-conversation";

interface DecisionEvent {id?:string;title?:string;message?:string;fields?:DecisionField[];expires_at?:string;outcome?:string;action?:string;confirm?:boolean}

/** Applies a native "decision" or "decision-resolved" event to a live turn.
 * A form is added once; a resolution only updates a known form. */
export function decisionEvent(c:{blocks:ChatBlock[];activity:string},kind:string,body:string){
 try{
  const value=JSON.parse(body) as DecisionEvent;
  if(!value?.id)return;
  if(kind==="decision"){
   if(c.blocks.some(b=>b.kind==="decision"&&b.id===value.id))return;
   const fields=(value.fields??[]).map(f=>({...f,options:f.options??[]}));
   const values:Record<string,string[]>={};
   for(const f of fields)if(f.default?.length)values[f.key]=[...f.default];
   c.blocks.push({kind:"decision",id:value.id,title:value.title,message:value.message??"",fields,expiresAt:value.expires_at,status:"pending",values,confirm:value.confirm});
   c.activity="Waiting for your answer";
   return;
  }
  const block=c.blocks.find((b):b is DecisionBlock=>b.kind==="decision"&&b.id===value.id);
  if(!block)return;
  block.status=value.outcome||"stopped";block.action=value.action;block.error="";
  if(/waiting for your answer/i.test(c.activity))c.activity="Continuing…";
 }catch{return}
}

/** Records one input of the Owner's draft. A single choice replaces the
 * previous one, a multi choice toggles, and a blank text clears the field. */
export function editDecision(block:DecisionBlock,key:string,value:string,checked:boolean){
 if(block.status!=="pending")return;
 const field=block.fields.find(f=>f.key===key);
 if(field?.kind==="single")block.values[key]=checked?[value]:[];
 else if(field?.kind==="multi"){
  const kept=(block.values[key]??[]).filter(v=>v!==value);
  block.values[key]=checked?[...kept,value]:kept;
 }else if(field?.kind==="boolean")block.values[key]=[checked?"true":"false"];
 else block.values[key]=value.trim()===""?[]:[value];
 block.error="";
}

const filled=(values?:string[])=>(values??[]).filter(v=>v.trim()!=="");

/** The form can be sent when every required question has an answer, either a
 * choice or its own "Other" text, and the Owner answered at least one. */
export function decisionAnswerable(block:DecisionBlock){
 let any=false;
 for(const f of block.fields){
  const given=filled(block.values[f.key]).length>0||(!!f.custom&&filled(block.values[f.custom.key]).length>0);
  if(given)any=true;
  if(f.required&&!given)return false;
 }
 return block.fields.length===0||any;
}

/** The values to send: only questions the Owner answered. */
export function decisionValues(block:DecisionBlock){
 const out:Record<string,string[]>={};
 for(const f of block.fields){
  for(const key of [f.key,f.custom?.key]){
   if(!key)continue;
   const given=filled(block.values[key]);
   if(given.length)out[key]=given;
  }
 }
 return out;
}
