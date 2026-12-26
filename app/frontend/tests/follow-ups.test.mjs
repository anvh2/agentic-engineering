// Lead follow-ups (ADR-024): a due follow-up becomes one Lead turn in the
// plan's conversation, carrying its notes; a second event while it runs
// launches nothing more; the Owner's screen is never pulled to it; a provider
// limit holds follow-ups; and notes the Lead was not given go with the
// Owner's next message. Runs against bridges that store messages like Go.
import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";

const settle=async(n=20)=>{for(let i=0;i<n;i++)await new Promise(r=>setTimeout(r,0));};
const stored=[{id:1,agent_id:1,project_id:1,title:"Plan",archived:false,messages:[]},{id:2,agent_id:1,project_id:1,title:"Other",archived:false,messages:[]},{id:3,agent_id:2,project_id:1,title:"Andrew",archived:false,messages:[]}];
const key=k=>JSON.stringify([k.agent_id,k.project_id]);
const find=k=>stored.find(c=>c.id===k.conversation_id&&key(c)===key(k));
const calls={run:[],steer:[],held:[]};
const turns=[];
let turnError="";
let capacity=3;
const harness={
 ChatConversations:async k=>stored.filter(c=>key(c)===key(k)).map(c=>({id:c.id,title:c.title,archived:false,messages:c.messages.length,updated_at:"2026-12-26T01:00:00Z"})),
 NewChatConversation:async()=>{throw new Error("no new conversation expected")},
 ChatHistory:async k=>{const c=find(k);return {conversation_id:c.id,archived:false,messages:c.messages}},
 RecordChatNote:async()=>{},
 RunAgentContextChat:(...args)=>{
  calls.run.push(args);
  const c=stored.find(c=>c.id===args[5]);
  c.messages.push({sender_type:"HUMAN",sender:"human",content:args[8],metadata:{follow_up:args[10]??undefined}});
  return new Promise(resolve=>turns.push(()=>{
   const error=turnError;
   c.messages.push({sender_type:"AGENT",sender:"Alex",content:error?"":"Integrated AEP-41.",metadata:error?{error}:{}});
   resolve({output:"",error,commands:[]});
  }));
 },
 SteerAgentChat:async(k,prompt,attachments,followUp)=>{calls.steer.push({k,prompt,followUp});},
 StopPrompt:async()=>{},
 StopChat:async()=>{},
 ChatCapacity:async()=>capacity,
};
const note={key:"p:41:410:reviewed",issue:"AEP-41",kind:"reviewed",text:"AEP-PLAN-2: AEP-41 passed independent review (round 1).",at:"2026-12-26T01:00:00Z"};
const base={document_id:9,plan:"AEP-PLAN-2",state:"ON",orchestration:"RUNNING",project_id:1,conversation_id:1,agent_id:1,notes:[note],today:0,cap:12,due:true};
let due=[base];
// Like the Go service, a note carried by a stored prompt is not due again.
const carried=()=>new Set(stored.flatMap(c=>c.messages.flatMap(x=>x.metadata?.follow_up?.carries??[])));
const dueNow=()=>due.map(f=>({...f,notes:f.notes.filter(n=>!carried().has(n.key))})).filter(f=>f.notes.length);
const handlers={};
const documents={
 DueFollowUps:async()=>dueNow(),
 PlanFollowUp:async id=>({...base,document_id:id,state:"OFF",due:false,notes:[{...note,key:"p:42:420:failed",issue:"AEP-42",text:"AEP-PLAN-2: AEP-42 failed (attempt 1, 2 left)."}]}),
 SetPlanFollowUps:async(id,state)=>{calls.held.push([id,state]);return {}},
 ConversationDocuments:async()=>[{id:9,key:"AEP-PLAN-2",type:"PLAN",project_id:1,revision:1,approved_revision:1,orchestration:"RUNNING",shown:{number:1,content:"# Plan"},at:"2026-12-26T00:00:00Z"}],
 GetDocument:async()=>({id:9,key:"AEP-PLAN-2",issues:[],conversations:[]}),
};
globalThis.window={go:{cmd:{HarnessConsole:harness,ProjectDocuments:documents,IssueRuntime:{}}},runtime:{EventsOnMultiple:(name,cb)=>{(handlers[name]??=[]).push(cb);return ()=>{}}},addEventListener(){}};

const {outputFiles:[out]}=await build({stdin:{contents:'export * from "./src/services/follow-ups.ts";export * from "./src/services/agent-chat.ts";export * from "./src/services/documents.ts";export {loadChatCap} from "./src/services/harness-console.ts";',resolveDir:new URL("..",import.meta.url).pathname,loader:"ts"},bundle:true,platform:"node",format:"esm",write:false,logLevel:"error",loader:{".css":"empty"}});
const m=await import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));
const state={projects:[],repos:[],knowledgePack:{root:"/pack"},agentProfiles:{"1":{name:"Alex",username:"alex",role:"Lead",harness:"CLAUDE",model:""},"2":{name:"Andrew",username:"andrew",role:"Developer",harness:"CLAUDE",model:""}},agentLanguages:{},agentKnowledge:{}};
let viewing=false;

test("prompt and limit helpers",()=>{
 const prompt=m.followUpPrompt({plan:"AEP-PLAN-2",notes:[note],today:2,cap:12});
 assert.match(prompt,/Automatic follow-up on AEP-PLAN-2 \(3 of 12 today\)/);
 assert.match(prompt,/- AEP-PLAN-2: AEP-41 passed independent review/);
 assert.match(prompt,/antra documents status AEP-PLAN-2/);
 assert.ok(m.limited("You've hit your usage limit · resets 3am"));
 // Claude's wording on 2026-12-26, which the first version missed.
 assert.ok(m.limited("Claude reported an error (code -32603): Internal error: You've hit your 5-hour limit · resets 4:50am (Asia/Saigon)"));
 assert.ok(!m.limited("go test failed"));
});

test("a due follow-up is one Lead turn in the plan's conversation; a second event while it runs adds none",async()=>{
 m.installFollowUps(state,{viewing:()=>viewing,update:()=>()=>{}});
 await settle(60);
 assert.equal(calls.run.length,1);
 const args=calls.run[0];
 assert.equal(args[5],1,"the plan's conversation");
 assert.match(args[8],/AEP-41 passed independent review/);
 assert.deepEqual(args[10],{plan:"AEP-PLAN-2",automatic:true,carries:[note.key]});
 for(const cb of handlers["project-documents"]??[])cb();
 await settle(60);
 assert.equal(calls.run.length,1,"in flight: no second turn");
 const shown=m.conversationOf("1","1","1").messages.find(x=>x.author==="Antra · follow-up");
 assert.ok(shown,"the automatic prompt is shown as Antra's, not the Owner's");
 turns.shift()();
 await settle(60);
});

test("a follow-up that ends on a provider limit holds follow-ups",async()=>{
 turnError="Claude reported an error (code -32603): Internal error: You've hit your 5-hour limit · resets 4:50am";
 due=[{...base,notes:[{...note,key:"p:43:430:reviewed"}]}];
 for(const cb of handlers["project-documents"]??[])cb();
 await settle(60);
 assert.equal(calls.run.length,2);
 turns.shift()();
 await settle(60);
 assert.deepEqual(calls.held.at(-1),[9,"HELD"]);
 turnError="";
});

test("the Owner looking at another conversation of the Lead is never pulled away",async()=>{
 due=[{...base,notes:[{...note,key:"p:44:440:reviewed"}]}];
 m.thread("1","1").selected="2";viewing=true;
 for(const cb of handlers["project-documents"]??[])cb();
 await settle(60);
 assert.equal(calls.run.length,2,"no turn while the Owner reads another conversation");
 viewing=false;
});

test("notes the Lead was not given go with the Owner's own message",async()=>{
 due=[];
 m.thread("1","1").selected="1";
 await m.loadCards("1");
 const sending=m.sendAgentChat(state,"1","What is left?",()=>{},"1");
 await settle(60);
 const args=calls.run.at(-1);
 assert.match(args[8],/^What is left\?\n\n\(From Antra: AEP-PLAN-2 events since your last turn\)\n- AEP-PLAN-2: AEP-42 failed/);
 assert.deepEqual(args[10],{plan:"AEP-PLAN-2",carries:["p:42:420:failed"]});
 turns.shift()();
 await sending;
});

test("a second conversation of the same harness runs at once, under the cap",async()=>{
 due=[];
 m.thread("1","1").selected="1";
 const alex=m.sendAgentChat(state,"1","Status?",()=>{},"1");
 await settle(60);
 const before=calls.run.length;
 m.thread("2","1").selected="3";
 const andrew=m.sendAgentChat(state,"2","Andrew, rebase on main.",()=>{},"1");
 await settle(60);
 assert.equal(calls.run.length,before+1,"Andrew's turn started while Alex's runs");
 assert.ok(!m.conversationOf("2","1","3").messages.some(x=>x.waiting));
 turns.shift()();turns.shift()();
 await alex;await andrew;
 await settle(40);
});

test("a message over the cap waits and is sent when a turn ends",async()=>{
 due=[];capacity=1;await m.loadChatCap();
 m.thread("1","1").selected="1";
 m.thread("1","1").selected="1";
 const alex=m.sendAgentChat(state,"1","Status?",()=>{},"1");
 await settle(60);
 const before=calls.run.length;
 m.thread("2","1").selected="3";
 await m.sendAgentChat(state,"2","Andrew, rebase on main.",()=>{},"1");
 await settle(20);
 assert.equal(calls.run.length,before,"nothing is sent while Claude runs Alex's turn");
 const waiting=m.conversationOf("2","1","3").messages.find(x=>x.waiting);
 assert.ok(waiting&&/1 chats are running; sent when one ends/.test(waiting.waiting),"the message shows it waits for the cap");
 turns.shift()();
 await alex;
 await settle(80);
 assert.equal(calls.run.length,before+1);
 assert.equal(calls.run.at(-1)[5],3,"sent to Andrew's conversation");
 capacity=3;await m.loadChatCap();
 assert.match(calls.run.at(-1)[8],/^Andrew, rebase on main\./);
 assert.ok(!m.conversationOf("2","1","3").messages.some(x=>x.waiting),"the waiting mark is gone");
 turns.shift()();
 await settle(40);
});
