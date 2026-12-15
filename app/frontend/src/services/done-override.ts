
export interface StatusChange {from:string;to:string;actor:string;at:string;override?:boolean;reason?:string}
export interface OverrideState {
 phase:string;
 active:boolean;
 approvedReview?:string;
 delivery?:{status:string;repositories?:{status:string}[]};
}

const words=(value:string)=>value.toLowerCase().replaceAll("_"," ");
const label=(value:string)=>words(value).replace(/\b\w/g,c=>c.toUpperCase());

export function overrideStop(s:OverrideState):"NONE"|"STOP"|"WAIT"{
 if(!s.active)return "NONE";
 return s.phase==="ACCEPTING"?"WAIT":"STOP";
}

export function doneWarnings(s:OverrideState):string[]{
 const out:string[]=[];
 switch(s.phase){
  case "":return out;
  case "FAILED":out.push("The execution failed.");break;
  case "STOPPED":out.push("The execution was stopped.");break;
  case "INTERRUPTED":out.push("The execution was interrupted.");break;
  case "IN_REVIEW":out.push("The reviewed result waits for your acceptance and stays unaccepted.");break;
  case "ACCEPTED":break;
  default:if(s.active)out.push("The execution is running ("+words(s.phase)+").");
 }
 if(s.phase!=="ACCEPTED"&&s.phase!=="IN_REVIEW"&&!s.approvedReview)out.push("No independent review approved this result.");
 if(s.phase==="ACCEPTED"&&s.delivery&&s.delivery.status!=="COMPLETED"){
  const repositories=s.delivery.repositories??[];
  const open=repositories.filter(r=>r.status!=="COMPLETED").length;
  out.push("Delivery is "+words(s.delivery.status)+(repositories.length?": "+open+" of "+repositories.length+" repositories not completed.":"."));
 }
 return out;
}

export function manualDone(issue:{status:string;history?:StatusChange[]}):StatusChange|undefined{
 if(issue.status!=="DONE")return undefined;
 const last=[...(issue.history??[])].reverse().find(c=>c.to==="DONE");
 return last?.override?last:undefined;
}

export function historyLine(change:StatusChange):{actor:string;text:string}{
 const actor=change.actor==="Director"?"You":change.actor;
 let text="moved this issue from "+label(change.from)+" to "+label(change.to);
 if(change.override)text+=change.reason?" by manual override: "+change.reason:" by manual override";
 return {actor,text};
}
