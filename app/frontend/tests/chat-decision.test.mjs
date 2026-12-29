import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"chat-decision-"));
const bundle=async(entry,name)=>{
 const outfile=join(dir,name+".mjs");
 await build({entryPoints:[join(root,entry)],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error",loader:{".svg":"text",".png":"dataurl"}});
 return import(pathToFileURL(outfile).href);
};
try{
 // The desktop bridge the runtime binds; it records what the Owner sent.
 const sent=[];
 let refuse;
 globalThis.window={go:{cmd:{HarnessConsole:{RespondDecision:async(key,id,answer)=>{if(refuse)throw new Error(refuse);sent.push({key,id,answer})}}}},runtime:undefined};
 const {consoles,respondDecision,editDecisionField}=await bundle("src/services/harness-console.ts","console");
 const {renderChatView}=await bundle("src/components/chat-view.ts","view");
 const {decisionEvent}=await bundle("src/services/chat-decision.ts","decision");

 // The form claude-agent-acp builds for AskUserQuestion, as the runtime streams it.
 const form={id:"d1",message:"Please answer the following questions.",expires_at:"2026-12-17T16:00:00Z",fields:[
  {key:"question_0",title:"Approach <b>",description:"Which approach?",kind:"single",required:true,options:[{value:"Fast",label:"Fast",description:"Quick & dirty"},{value:"Safe",label:"Safe"}],custom:{key:"question_0_custom",title:"Other",description:"Type your own answer"}},
  {key:"question_1",title:"Checks",kind:"multi",options:[{value:"Unit",label:"Unit"},{value:"Race",label:"Race"}]},
  {key:"question_10",title:"Tell the team",kind:"boolean"},
 ]};
 const c=consoles.CLAUDE;
 c.running=true;c.chatKey={agent_id:7,harness:"",project_id:3};c.blocks=[];c.activity="Thinking…";

 decisionEvent(c,"decision",JSON.stringify(form));
 decisionEvent(c,"decision",JSON.stringify(form));
 assert.equal(c.blocks.length,1,"a form is shown once");
 assert.equal(c.activity,"Waiting for your answer");
 const card=()=>renderChatView({messages:[],composer:"",live:[{agent:"CLAUDE",body:"",activity:c.activity,blocks:c.blocks}]});
 let html=card();
 assert.match(html,/Decision needed/);
 assert.match(html,/type="radio" name="d1:question_0" data-decision-field="question_0" data-decision-value="Fast"/);
 assert.match(html,/type="checkbox" name="d1:question_1" data-decision-field="question_1" data-decision-value="Race"/);
 assert.match(html,/data-decision-field="question_0_custom"/);
 assert.ok(!html.includes("<b>"),"titles are escaped");
 assert.match(html,/data-decision-submit="d1" disabled/,"a required question blocks sending until answered");
 assert.match(html,/chat-native-activity waiting/,"the activity mark holds still while waiting");

 // The Owner fills the form; nothing is sent until they press Send.
 editDecisionField("CLAUDE","d1","question_0","Safe",true);
 editDecisionField("CLAUDE","d1","question_1","Unit",true);
 editDecisionField("CLAUDE","d1","question_1","Race",true);
 editDecisionField("CLAUDE","d1","question_1","Unit",false);
 editDecisionField("CLAUDE","d1","question_0_custom","  slowly ",true);
 editDecisionField("CLAUDE","d1","question_10","",true);
 assert.equal(sent.length,0);
 html=card();
 assert.match(html,/data-decision-value="Safe" checked/);
 assert.match(html,/data-decision-value="Race" checked/);
 assert.ok(!/data-decision-value="Unit" checked/.test(html));
 assert.match(html,/value="  slowly "/,"the draft survives a re-render");
 assert.ok(!/data-decision-submit="d1" disabled/.test(html),"an answered form can be sent");

 // A refused answer keeps the form open with the reason so it can be corrected.
 refuse="the answer does not fit the question: question_1: at most 1 expected";
 let updates=0;
 await respondDecision("CLAUDE","d1","accept",()=>{updates++});
 assert.equal(c.blocks[0].status,"pending");
 assert.match(c.blocks[0].error,/at most 1/);
 assert.match(card(),/at most 1 expected/);

 refuse=undefined;
 await respondDecision("CLAUDE","d1","accept",()=>{updates++});
 assert.equal(sent.length,1);
 assert.deepEqual(sent[0].key,{agent_id:7,harness:"",project_id:3});
 assert.equal(sent[0].id,"d1");
 assert.deepEqual(sent[0].answer,{action:"accept",values:{question_0:["Safe"],question_0_custom:["  slowly "],question_1:["Race"],question_10:["true"]}});
 assert.equal(c.blocks[0].status,"answering");
 assert.match(card(),/Sending your answer/);
 assert.ok(/fieldset class="chat-decision-field" disabled/.test(card()),"inputs are locked while sending");
 await respondDecision("CLAUDE","d1","accept",()=>{});
 assert.equal(sent.length,1,"an answer already sent is not sent twice");

 // The runtime reports the outcome; the card keeps a read-only summary.
 decisionEvent(c,"decision-resolved",JSON.stringify({id:"unknown",outcome:"selected",action:"accept"}));
 assert.equal(c.blocks[0].status,"answering","an unknown resolution is ignored");
 decisionEvent(c,"decision-resolved",JSON.stringify({id:"d1",outcome:"selected",action:"accept"}));
 html=card();
 assert.match(html,/Answered/);
 assert.match(html,/Approach &lt;b&gt;: Safe, slowly/);
 assert.match(html,/Checks: Race/);
 assert.match(html,/Tell the team: Yes/);
 assert.ok(!/data-decision-(submit|skip|field)/.test(html),"a resolved form has no controls");
 assert.equal(c.activity,"Continuing…");
 await respondDecision("CLAUDE","d1","decline",()=>{});
 assert.equal(sent.length,1,"a resolved form cannot be answered");

 // Skipping, stopping and timeouts.
 c.blocks=[];
 decisionEvent(c,"decision",JSON.stringify({...form,id:"d2"}));
 await respondDecision("CLAUDE","d2","decline",()=>{});
 assert.deepEqual(sent[1].answer,{action:"decline"});
 decisionEvent(c,"decision-resolved",JSON.stringify({id:"d2",outcome:"selected",action:"decline"}));
 assert.match(card(),/Skipped/);
 for(const [outcome,text] of [["timed_out","No answer in time"],["stopped","no answer was sent"],["disconnected","disconnected"]]){
  c.blocks=[];decisionEvent(c,"decision",JSON.stringify({...form,id:"x"}));
  decisionEvent(c,"decision-resolved",JSON.stringify({id:"x",outcome}));
  assert.match(card(),new RegExp(text));
 }

 // A form the turn no longer waits for is reported, not retried.
 c.blocks=[];decisionEvent(c,"decision",JSON.stringify({...form,id:"d3"}));
 refuse="this request is no longer waiting: it was already answered, expired or the turn ended";
 await respondDecision("CLAUDE","d3","decline",()=>{});
 assert.equal(c.blocks[0].status,"failed");
 refuse=undefined;

 // A conversation that is not running answers nothing.
 c.running=false;c.blocks=[];decisionEvent(c,"decision",JSON.stringify({...form,id:"d4"}));
 const before=sent.length;
 await respondDecision("CLAUDE","d4","decline",()=>{});
 assert.equal(sent.length,before);
 decisionEvent(c,"decision","not json");
 console.log("chat decision ok");

 // Antra's own card: it lists what an approval does and has nothing to fill.
 c.running=true;c.chatKey={agent_id:7,harness:"",project_id:3};c.blocks=[];
 const earlier=sent.length,ask=(id)=>decisionEvent(c,"decision",JSON.stringify({id,confirm:true,title:"Close 2 issues",message:"Move to Done:\n• AEP-3 <i>Index</i>",fields:null}));
 ask("ok");html=card();
 assert.match(html,/Your approval is needed/);
 assert.match(html,/class="chat-decision-scope">Move to Done:\n• AEP-3 &lt;i&gt;Index/,"the scope keeps its lines and is escaped");
 assert.match(html,/data-decision-submit="ok">Approve</,"an approval needs no input");
 assert.match(html,/data-decision-skip="ok">Reject</);
 assert.equal(sent.length,earlier,"showing the card approves nothing");
 await respondDecision("CLAUDE","ok","accept",()=>{});
 await respondDecision("CLAUDE","ok","accept",()=>{});
 assert.equal(sent.length,earlier+1,"one approval is sent once");
 assert.deepEqual(sent[earlier].answer,{action:"accept",values:{}});
 decisionEvent(c,"decision-resolved",JSON.stringify({id:"ok",outcome:"selected",action:"accept",confirm:true}));
 assert.match(card(),/Close 2 issues<\/strong> <small title="Approved">/);
 ask("no");
 await respondDecision("CLAUDE","no","decline",()=>{});
 decisionEvent(c,"decision-resolved",JSON.stringify({id:"no",outcome:"selected",action:"decline",confirm:true}));
 assert.match(card(),/Rejected · nothing was changed/);
 ask("late");
 decisionEvent(c,"decision-resolved",JSON.stringify({id:"late",outcome:"timed_out",confirm:true}));
 assert.match(card(),/No decision in time · nothing was approved/);
}finally{
 await rm(dir,{recursive:true,force:true});
}
