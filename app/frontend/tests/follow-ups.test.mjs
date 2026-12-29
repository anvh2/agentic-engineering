// Lead follow-ups (ADR-024): a due follow-up becomes one Lead turn in the
// objective's primary conversation, carrying its notes; a second event while it runs
// launches nothing more; the Owner's screen is never moved to it; objectives run
// independently; a provider limit holds follow-ups; and notes the Lead was not
// given go with the Owner's next message. Runs against bridges that store
// messages like Go.
import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";

const settle=async(n=20)=>{for(let i=0;i<n;i++)await new Promise(r=>setTimeout(r,0));};
const stored=[{id:1,agent_id:1,project_id:1,title:"Plan",archived:false,messages:[]},{id:2,agent_id:1,project_id:1,title:"Other",archived:false,messages:[]},{id:3,agent_id:2,project_id:1,title:"Andrew",archived:false,messages:[]}];
const key=k=>JSON.stringify([k.agent_id,k.project_id]);
const find=k=>stored.find(c=>c.id===k.conversation_id&&key(c)===key(k));
const calls={run:[],steer:[],held:[]};
const turns=[];
let turnError="",steerError="";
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
 SteerAgentChat:async(k,prompt,attachments,followUp)=>{calls.steer.push({k,prompt,followUp});if(steerError)throw new Error(steerError);},
 StopPrompt:async()=>{},
 StopChat:async()=>{},
 ChatCapacity:async()=>capacity,
};
const note={key:"p:41:410:reviewed",issue:"AEP-41",kind:"reviewed",text:"AEP-OBJ-2: AEP-41 passed independent review (round 1).",at:"2026-12-26T01:00:00Z"};
const base={objective_id:9,objective:"AEP-OBJ-2",state:"ON",orchestration:"RUNNING",project_id:1,conversation_id:1,agent_id:1,notes:[note],today:0,cap:12,due:true};
let due=[base];
// Like the Go service, a note carried by a stored prompt is not due again.
const carried=()=>new Set(stored.flatMap(c=>c.messages.flatMap(x=>x.metadata?.follow_up?.carries??[])));
const dueNow=()=>due.map(f=>({...f,notes:f.notes.filter(n=>!carried().has(n.key))})).filter(f=>f.notes.length);
const handlers={};
const emit=()=>{for(const cb of handlers["project-objectives"]??[])cb();};
// Conversation 1 is the primary one of two objectives; a third lives in 2.
const listed=(id,objectiveKey,conversation)=>({id,key:objectiveKey,title:"Work",project_id:1,version:1,stage:"IN_PROGRESS",orchestration:"RUNNING",conversation_id:conversation,plan:"",change_pending:false,progress:{total:0,done:0,reviewed:0,integrated:0,active:0}});
const waiting={9:{objective:"AEP-OBJ-2",key:"p:42:420:failed",issue:"AEP-42"},10:{objective:"AEP-OBJ-3",key:"q:51:510:failed",issue:"AEP-51"}};
const asked=[];
const objectives={
 DueFollowUps:async()=>dueNow(),
 ObjectiveFollowUp:async id=>{asked.push(id);const w=waiting[id];return {...base,objective_id:id,objective:w.objective,state:"OFF",due:false,notes:[{...note,key:w.key,issue:w.issue,text:w.objective+": "+w.issue+" failed (attempt 1, 2 left)."}]}},
 SetObjectiveFollowUps:async(id,state)=>{calls.held.push([id,state]);return {}},
 ListObjectives:async()=>[listed(9,"AEP-OBJ-2",1),listed(10,"AEP-OBJ-3",1),listed(11,"AEP-OBJ-4",2)],
};
globalThis.window={go:{cmd:{HarnessConsole:harness,ProjectObjectives:objectives,ProjectDocuments:{ConversationDocuments:async()=>[]},IssueRuntime:{}}},runtime:{EventsOnMultiple:(name,cb)=>{(handlers[name]??=[]).push(cb);return ()=>{}}},addEventListener(){}};

const {outputFiles:[out]}=await build({stdin:{contents:'export * from "./src/services/follow-ups.ts";export * from "./src/services/agent-chat.ts";export * from "./src/services/documents.ts";export {loadChatCap} from "./src/services/harness-console.ts";',resolveDir:new URL("..",import.meta.url).pathname,loader:"ts"},bundle:true,platform:"node",format:"esm",write:false,logLevel:"error",loader:{".css":"empty"}});
const m=await import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));
const state={projects:[{id:"1",name:"Antra"}],repos:[],knowledgePack:{root:"/pack"},agentProfiles:{"1":{name:"Alex",username:"alex",role:"Lead",harness:"CLAUDE",model:""},"2":{name:"Andrew",username:"andrew",role:"Developer",harness:"CLAUDE",model:""}},agentLanguages:{},agentKnowledge:{}};

test("prompt and limit helpers",()=>{
 const prompt=m.followUpPrompt({objective:"AEP-OBJ-2",notes:[note],today:2,cap:12});
 assert.match(prompt,/Automatic follow-up on AEP-OBJ-2 \(3 of 12 today\)/);
 assert.match(prompt,/- AEP-OBJ-2: AEP-41 passed independent review/);
 assert.match(prompt,/antra objective status AEP-OBJ-2/);
 assert.ok(m.limited("You've hit your usage limit · resets 3am"));
 // Claude's wording on 2026-12-26, which the first version missed.
 assert.ok(m.limited("Claude reported an error (code -32603): Internal error: You've hit your 5-hour limit · resets 4:50am (Asia/Saigon)"));
 assert.ok(!m.limited("go test failed"));
});

test("a due follow-up is one Lead turn in the objective's conversation; a second event while it runs adds none",async()=>{
 m.installFollowUps(state,{update:()=>()=>{}});
 await settle(60);
 assert.equal(calls.run.length,1);
 const args=calls.run[0];
 assert.equal(args[5],1,"the primary conversation");
 assert.match(args[8],/AEP-41 passed independent review/);
 assert.deepEqual(args[10],{objective:"AEP-OBJ-2",automatic:true,carries:[note.key]});
 emit();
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
 emit();
 await settle(60);
 assert.equal(calls.run.length,2);
 turns.shift()();
 await settle(60);
 assert.deepEqual(calls.held.at(-1),[9,"HELD"]);
 turnError="";
});

test("a follow-up goes to its objective's conversation while the Owner reads another, which stays on screen",async()=>{
 due=[{...base,notes:[{...note,key:"p:44:440:reviewed"}]}];
 m.thread("1","1").selected="2";
 m.agentChatDrafts.set(JSON.stringify(["1","1","1"]),"half typed");
 const before=calls.run.length;
 emit();
 await settle(60);
 assert.equal(calls.run.length,before+1);
 assert.equal(calls.run.at(-1)[5],1,"sent by the conversation's id");
 assert.equal(m.thread("1","1").selected,"2","the screen does not move");
 assert.equal(m.agentChatDrafts.get(JSON.stringify(["1","1","1"])),"half typed","what the Owner typed there is kept");
 turns.shift()();
 await settle(60);
});

test("one objective's follow-up turn does not hold back another's",async()=>{
 due=[{...base,notes:[{...note,key:"p:45:450:reviewed"}]},{...base,objective_id:10,objective:"AEP-OBJ-3",conversation_id:2,notes:[{...note,key:"q:52:520:reviewed"}]}];
 const before=calls.run.length;
 emit();
 await settle(60);
 assert.deepEqual(calls.run.slice(before).map(a=>a[5]).sort(),[1,2],"both run at once");
 turns.shift()();turns.shift()();
 await settle(60);
});

test("the Owner's message delivers the notes of every objective it is the primary conversation of, each once",async()=>{
 due=[];
 m.thread("1","1").selected="1";
 const sending=m.sendAgentChat(state,"1","What is left?",()=>{},"1");
 await settle(60);
 const args=calls.run.at(-1);
 assert.match(args[8],/^What is left\?\n\n\(From Antra: AEP-OBJ-2 events since your last turn\)\n- AEP-OBJ-2: AEP-42 failed[^\n]*\n\n\(From Antra: AEP-OBJ-3 events since your last turn\)\n- AEP-OBJ-3: AEP-51 failed/);
 assert.deepEqual(args[10],{objective:"AEP-OBJ-2",carries:["p:42:420:failed","q:51:510:failed"]});
 assert.deepEqual(asked,[9,10],"an objective of another conversation gives no notes");
 turns.shift()();
 await sending;
});

test("a conversation made after the list was read is found, and a missing one is never replaced",async()=>{
 stored.push({id:4,agent_id:1,project_id:1,title:"AEP-OBJ-3 · Search",archived:false,messages:[]});
 m.thread("1","1").selected="1";
 m.selectConversation("1","1","4",()=>{});
 await settle(40);
 assert.equal(m.thread("1","1").selected,"4");
 assert.equal(m.conversationOf("1","1","4").error,"");

 m.selectConversation("1","1","99",()=>{});
 await settle(40);
 assert.equal(m.thread("1","1").selected,"99","no other conversation takes its place");
 assert.equal(m.conversationOf("1","1","99").error,m.cannotOpen);
 const before=calls.run.length;
 await m.sendAgentChat(state,"1","Start.",()=>{},"1",undefined,undefined,"99");
 assert.equal(calls.run.length,before,"nothing is sent to a conversation that cannot be opened");

 stored.push({id:5,agent_id:1,project_id:1,title:"AEP-OBJ-2 · Retry",archived:false,messages:[]});
 due=[{...base,conversation_id:5,notes:[{...note,key:"p:46:460:reviewed"}]}];
 emit();
 await settle(60);
 assert.equal(calls.run.at(-1)[5],5,"a follow-up reaches a conversation made after the list was read");
 turns.shift()();
 await settle(60);
});

test("a follow-up the running turn cannot take is not held as the Owner's message, and goes later",async t=>{
 const immediate=async()=>{for(let i=0;i<60;i++)await new Promise(r=>setImmediate(r));};
 due=[];
 m.thread("1","1").selected="1";
 const owner=m.sendAgentChat(state,"1","Status?",()=>{},"1");
 await settle(60);
 t.mock.timers.enable({apis:["setTimeout"]});
 steerError="this agent does not take messages while it works";
 due=[{...base,notes:[{...note,key:"p:47:470:reviewed"}]}];
 const steered=calls.steer.length;
 emit();
 await immediate();
 const c=m.conversationOf("1","1","1");
 assert.equal(calls.steer.length,steered+1);
 assert.ok(!c.held?.length&&!c.messages.some(x=>x.queued),"not held for the next turn");
 assert.equal(m.agentChatDrafts.get(JSON.stringify(["1","1","1"]))??"","","not put in the composer");
 turns.shift()();
 await owner;
 steerError="";
 t.mock.timers.tick(60_000);
 await immediate();
 assert.deepEqual(calls.run.at(-1)[10],{objective:"AEP-OBJ-2",automatic:true,carries:["p:47:470:reviewed"]},"launched again a minute later");
 turns.shift()();
 await immediate();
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
