// Direct Chat while the agent works: a message goes into the running turn,
// one the agent cannot take is held for the next turn (or returned to the
// composer after Stop), and attached files travel with the message. Runs
// against a desktop bridge that stores messages like the Go chat service.
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"chat-steering-"));
const failures=[];
const check=(name,fn)=>{try{fn();console.log("ok  ",name)}catch(e){failures.push(name);console.log("FAIL",name,"\n     ",e.message.split("\n")[0])}};
const settle=()=>new Promise(resolve=>setTimeout(resolve,0));
try{
 const stored=[];let next=1;
 const calls={run:[],steer:[],side:[],stop:[]};
 let steerError="";
 // Each run waits until the test finishes it, like a native turn.
 const turns=[];
 const key=k=>JSON.stringify([k.agent_id,k.project_id]);
 const summary=c=>({id:c.id,title:c.title||"New conversation",archived:c.archived,messages:c.messages.length,updated_at:"2026-12-25T10:00:00Z"});
 const find=k=>stored.find(c=>c.id===k.conversation_id&&key(c)===key(k));
 const bridge={
  ChatConversations:async k=>stored.filter(c=>key(c)===key(k)).map(summary).reverse(),
  NewChatConversation:async k=>{const c={id:next++,agent_id:k.agent_id,project_id:k.project_id,title:"",archived:false,messages:[]};stored.push(c);return summary(c)},
  ChatHistory:async k=>{const c=find(k);if(!c)throw new Error("unknown conversation");return {conversation_id:c.id,archived:c.archived,messages:c.messages,latest_session:c.session}},
  RecordChatNote:async()=>{},
  RunAgentContextChat:(...args)=>{
   calls.run.push(args);
   const c=stored.find(c=>c.id===args[5]);
   c.messages.push({sender_type:"HUMAN",sender:"human",content:args[8],metadata:{attachments:args[9].map(a=>({name:a.name,mime_type:a.mime_type,size:3}))}});
   return new Promise(resolve=>turns.push(()=>{
    c.messages.push({sender_type:"AGENT",sender:"Emma",content:"Done."});
    c.session={session_id:"native-1",commands:[{name:"compact",description:"Compact",hint:"instructions"}]};
    resolve({output:"Done.",error:"",session_id:"native-1",commands:[{name:"compact",description:"Compact"}]});
   }));
  },
  SteerAgentChat:async(k,prompt,attachments)=>{
   calls.steer.push({key:k,prompt,attachments});
   if(steerError)throw new Error(steerError);
   find(k).messages.push({sender_type:"HUMAN",sender:"human",content:prompt,metadata:{steered:true}});
  },
  AskAgentSide:async(...args)=>{calls.side.push(args);return {output:"Because the module path changed.",error:"",commands:[]}},
  StopChat:async k=>{calls.stop.push(k);turns.shift()?.()},
 };
 globalThis.window={go:{cmd:{HarnessConsole:bridge,IssueRuntime:{}}},runtime:undefined,addEventListener(){}};
 const outfile=join(dir,"agent-chat.mjs");
 await build({stdin:{contents:'export * from "./src/services/agent-chat.ts";export * from "./src/services/chat-attachments.ts";',resolveDir:root,loader:"ts"},bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const chat=await import(pathToFileURL(outfile).href);
 const state={projects:[],repos:[],knowledgePack:{root:"/pack"},agentProfiles:{"7":{name:"Emma",username:"emma",role:"Developer",harness:"CLAUDE",model:""}},agentLanguages:{},agentKnowledge:{}};
 const render=()=>{};const agent="7",project="all";

 // A first message with a file starts a turn and carries the file.
 const draft=()=>chat.agentDraftKey(agent,project);
 chat.pendingAttachments.set(draft(),[{id:"a1",name:"shot.png",mime:"image/png",size:3,data:"cG5n",preview:"data:image/png;base64,cG5n"}]);
 const first=chat.sendAgentChat(state,agent,"What is in this screenshot?",render,project);
 for(let i=0;i<20&&!calls.run.length;i++)await settle();
 check("attachments travel with the message",()=>assert.deepEqual(calls.run[0]?.[9],[{name:"shot.png",mime_type:"image/png",data:"cG5n"}]));
 check("sent attachments leave the composer",()=>assert.equal(chat.pendingAttachments.get(draft()),undefined));
 const c=chat.conversation(agent,project);
 check("the turn is running",()=>assert.ok(c.running));

 // While it runs, the Owner sends another message: it goes into the turn.
 chat.agentChatDrafts.set(draft(),"also check the logs");
 await chat.sendAgentChat(state,agent,"also check the logs",render,project);
 check("a message sent while the agent works goes into the running turn",()=>{
  assert.equal(calls.steer.length,1);
  assert.equal(calls.steer[0].prompt,"also check the logs");
  assert.equal(calls.steer[0].key.conversation_id,calls.run[0][5]);
  assert.equal(calls.run.length,1,"no second turn was started");
 });
 check("it shows as sent during the turn and leaves the composer",()=>{
  assert.ok(c.messages.some(m=>m.body==="also check the logs"&&m.steered));
  assert.equal(chat.agentChatDrafts.get(draft()),undefined);
 });

 // A side question while the agent works runs on its own and is not stored.
 await chat.sendAgentChat(state,agent,"/btw why go.mod?",render,project);
 check("/btw asks in a session of its own while the turn runs",()=>{
  assert.equal(calls.side.length,1);
  assert.equal(calls.side[0][8],"why go.mod?");
  assert.equal(calls.steer.length,1,"the side question did not go into the turn");
  assert.equal(calls.run.length,1,"nor start a turn");
 });
 check("/btw shows its answer only in this view",()=>{
  assert.equal(c.side?.[0]?.answer,"Because the module path changed.");
  assert.ok(!c.messages.some(m=>m.body.includes("why go.mod")),"not in the transcript");
 });

 // An agent that cannot take it now: the message is held for the next turn.
 steerError="this agent does not take messages while it works";
 await chat.sendAgentChat(state,agent,"and summarise",render,project);
 check("a message the agent cannot take is held, not lost",()=>assert.ok(c.messages.some(m=>m.body==="and summarise"&&m.queued)));
 turns.shift()();
 await first;
 for(let i=0;i<20&&calls.run.length<2;i++)await settle();
 check("held messages are sent as the next turn",()=>assert.equal(calls.run[1]?.[8],"and summarise"));
 check("the stored commands with their hints are offered",()=>assert.deepEqual(c.lastResult?.commands,[{name:"compact",description:"Compact",hint:"instructions"}]));

 // Stop ends the turn; a held message goes back to the composer instead.
 await chat.sendAgentChat(state,agent,"one more thing",render,project);
 check("held again while the second turn runs",()=>assert.ok(c.messages.some(m=>m.body==="one more thing"&&m.queued)));
 await chat.stopAgentChat(agent,project);
 check("Stop names the conversation it was pressed in",()=>assert.deepEqual(calls.stop,[{agent_id:7,harness:"",project_id:0,conversation_id:calls.run[0][5]}]));
 for(let i=0;i<20&&c.running;i++)await settle();
 check("after Stop a held message returns to the composer",()=>{
  assert.equal(calls.run.length,2,"nothing was sent after the stop");
  assert.equal(chat.agentChatDrafts.get(draft()),"one more thing");
  assert.ok(!c.messages.some(m=>m.queued));
 });

 // A refused steer (not a wait) puts the text and files back.
 steerError="";
 const third=chat.sendAgentChat(state,agent,"start again",render,project);
 for(let i=0;i<20&&calls.run.length<3;i++)await settle();
 steerError="the attachments together are larger than 40 MB";
 chat.agentChatDrafts.set(draft(),"big files");
 chat.pendingAttachments.set(draft(),[{id:"a2",name:"big.bin",mime:"application/octet-stream",size:3,data:"YmlnCg=="}]);
 await chat.sendAgentChat(state,agent,"big files",render,project);
 check("a refused message and its files return to the composer",()=>{
  assert.match(chat.agentChatDrafts.get(draft())??"",/big files/);
  assert.equal(chat.pendingAttachments.get(draft())?.[0]?.name,"big.bin");
  assert.match(c.error,/larger than 40 MB/);
 });
 turns.shift()();
 await third;
 const before=chat.thread(agent,project).selected;
 await chat.sendAgentChat(state,agent,"/clear",render,project);
 check("/clear opens a new conversation",()=>assert.notEqual(chat.thread(agent,project).selected,before));
 if(failures.length){console.log(failures.length+" failing");process.exitCode=1;}
}finally{await rm(dir,{recursive:true,force:true})}
