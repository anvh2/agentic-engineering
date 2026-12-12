// Monitoring commands of an issue conversation: /status, /usage and /context.
// They read what Agentic Engineering recorded about a participant's turns. They
// never run the provider's own command and are never sent to an agent as a
// prompt, so a figure here is always labelled as recorded, or as unavailable
// with the reason.
import type {workflow as Model} from "../wailsjs/go/models";
import {totals,tokens,money} from "./issue-runtime";

export const monitoringCommands=[
 {name:"status",description:"Recorded session status · from app records"},
 {name:"usage",description:"Reported tokens and cost · from app records"},
 {name:"context",description:"Recorded context metrics · from app records"}
] as const;

export type RowSource="recorded"|"unavailable";
export interface CommandRow {label:string;value:string;source:RowSource}
export interface CommandResult {
 command:string;
 title:string;
 rows:CommandRow[];
 notes:string[];
 /** Set when the command could not run; rows are then empty. */
 problem?:string;
}

const supported=new Set<string>(monitoringCommands.map(c=>c.name));
const recorded=(label:string,value:string):CommandRow=>({label,value,source:"recorded"});
const unavailable=(label:string,reason:string):CommandRow=>({label,value:"Unavailable — "+reason,source:"unavailable"});
const optional=(label:string,value:string|undefined|null,reason:string):CommandRow=>value?recorded(label,value):unavailable(label,reason);
const bytes=(label:string,n:number|undefined,reason:string):CommandRow=>n==null?unavailable(label,reason):recorded(label,n.toLocaleString()+" bytes");

const refused=(command:string,problem:string):CommandResult=>({command,title:command,rows:[],notes:[],problem});

/** Finds the participant a handle names: a username, or a harness when only one participant runs it. */
function resolve(run:Model.Execution,handle:string):{participant?:Model.AgentRef;problem?:string}{
 const all=[run.assignee,run.reviewer].filter((p):p is Model.AgentRef=>Boolean(p?.id));
 const wanted=handle.toLowerCase();
 const named=all.find(p=>p.username.toLowerCase()===wanted);
 if(named)return {participant:named};
 const byHarness=all.filter(p=>p.harness.toLowerCase()===wanted);
 if(byHarness.length===1)return {participant:byHarness[0]};
 const list=all.map(p=>"@"+p.username+" ("+p.name+")").join(", ");
 if(byHarness.length>1)return {problem:"@"+handle+" matches more than one participant. Name one: "+byHarness.map(p=>"@"+p.username).join(" or ")+"."};
 return {problem:"No participant matches @"+handle+". Participants: "+(list||"none yet")+"."};
}

/**
 * Runs a monitoring command against the execution's current attempt, or its
 * latest when none is active. Anything else that starts with a slash is
 * refused; it is never turned into a prompt for an agent.
 */
export function inspectIssueCommand(run:Model.Execution|undefined,body:string):CommandResult{
 const parsed=/^\/([a-z][\w-]*)(?:\s+(.*))?$/i.exec(body.trim());
 const name=parsed?.[1]?.toLowerCase()??"";
 if(!parsed||!supported.has(name)){
  return refused("/"+(name||"command"),"/"+(name||"…")+" is not available in Working. Working conversations support /status, /usage and /context, which read recorded metadata. Commands that change a native session, such as /compact, are not supported yet, and no command is sent to an agent as a prompt.");
 }
 const command="/"+name;
 if(!run)return refused(command,"This issue has no execution yet. Start it to record a session.");
 const target=/^@([a-z][a-z0-9_-]*)$/i.exec((parsed[2]??"").trim());
 if(!target){
  const names=[run.assignee,run.reviewer].filter(p=>p?.id).map(p=>"@"+p.username).join(" or ");
  return refused(command,command+" needs one participant: "+command+" "+(names||"@participant")+".");
 }
 const found=resolve(run,target[1]);
 if(!found.participant)return refused(command,found.problem??"Participant unavailable.");
 const p=found.participant;
 const runs=(run.runs??[]).filter(r=>r.agentId===p.id&&r.attempt===run.attempt).sort((a,b)=>Date.parse(a.startedAt)-Date.parse(b.startedAt));
 const last=runs[runs.length-1];
 const sum=totals(runs);
 const none="no turn is recorded for this participant in attempt "+run.attempt;
 const scope=p.name+" · attempt "+run.attempt;
 const live=Boolean(run.active&&last?.state==="running");
 const notes=[
  "Recorded by Agentic Engineering from this attempt's turns. The provider's own "+command+" was not run, so provider-side values that the application does not record are shown as unavailable.",
  ...(live?["A turn is in progress. Figures cover the turns recorded so far."]:[])
 ];
 const common=[recorded("Participant",p.name+" · "+p.duty+" · "+p.harness),recorded("Attempt",String(run.attempt)+" · "+run.phase)];
 switch(name){
 case "status":{
  const sessions=[...new Set(runs.map(r=>r.nativeSessionId).filter(Boolean))];
  return {command,title:command+" · "+scope,notes,rows:[...common,
   last?recorded("Latest turn",last.state+" · "+last.purpose+" · "+last.startedAt):unavailable("Latest turn",none),
   optional("Native session",last?.nativeSessionId,last?"the provider reported no session ID for the latest turn":none),
   sessions.length?recorded("Recorded sessions",sessions.length+" ("+(last?.context?.resumed?"latest turn resumed one":"latest turn started a new one")+")"):unavailable("Recorded sessions",none),
   // A recorded turn without a transport is not the same as no turn at all.
   optional("Transport",last?.transport,!last?none:last.state.toUpperCase()==="RUNNING"?"it is recorded when the running turn ends":"the harness adapter reported none for the latest turn"),
   optional("Process route",last?.processRoute,"only recorded for persistent sessions"),
   optional("Model",last?[last.requestedModel?"requested "+last.requestedModel:"",last.effectiveModel?"effective "+last.effectiveModel:""].filter(Boolean).join(" · "):"",last?"the harness default was used and no model was reported":none)]};
 }
 case "usage":{
  const coverage=(n:number)=>n+" of "+sum.runs+" turns";
  return {command,title:command+" · "+scope,notes:[...notes,...(runs.some(r=>r.usageUnverified)?["Some turns have usage whose reporting scope could not be verified."]:[])],rows:[...common,
   sum.runs?(sum.input==null?unavailable("Input tokens","the provider reported none"):recorded("Input tokens",tokens(sum.input)+" ("+coverage(sum.inputRuns)+")")):unavailable("Input tokens",none),
   sum.runs?(sum.output==null?unavailable("Output tokens","the provider reported none"):recorded("Output tokens",tokens(sum.output)+" ("+coverage(sum.outputRuns)+")")):unavailable("Output tokens",none),
   sum.runs?(sum.cost==null?unavailable("Reported cost","the provider reported none"):recorded("Reported cost",money(sum.cost)+" ("+coverage(sum.costRuns)+")")):unavailable("Reported cost",none)]};
 }
 default:{
  const c=last?.context;
  const why=last?"not recorded for the latest turn":none;
  return {command,title:command+" · "+scope,notes,rows:[...common,
   unavailable("Context window","the provider's window size and usage are native-session values that Working does not record"),
   bytes("Knowledge",c?.knowledgeBytes,why),
   bytes("Phase prompt",c?.phasePromptBytes,why),
   bytes("Role instructions",c?.roleBytes,why),
   bytes("Knowledge index",c?.indexBytes,why),
   c?recorded("Documents",c.selectedDocuments+" selected · "+c.availableDocuments+" available · "+c.injectedDocuments+" injected"):unavailable("Documents",why),
   c?recorded("Session",c.resumed?"Resumed":"New"):unavailable("Session",why)]};
 }
 }
}
