// R-1 (ADR-026): every conversation has its own live output. Events route by
// the conversation key, a permission answer carries that key, Stop names one
// conversation, the Owner-facing counts add up across conversations, and a
// message over the cap waits until a turn ends.
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"chat-live-"));
try{
 const sent={permission:[],stop:[],stopConsole:[]},finish=[];
 let capacity=2,onEvent;
 globalThis.window={
  go:{cmd:{HarnessConsole:{
   RunAgentContextChat:()=>new Promise(resolve=>finish.push(()=>resolve({output:"",error:"",commands:[]}))),
   RespondPermission:async(key,id,option)=>{sent.permission.push({key,id,option})},
   StopChat:async key=>{sent.stop.push(key)},
   StopPrompt:async name=>{sent.stopConsole.push(name)},
   ChatCapacity:async()=>capacity,
  }}},
  runtime:{EventsOn:(name,cb)=>{if(name==="native-chat")onEvent=cb}},
 };
 const outfile=join(dir,"console.mjs");
 await build({entryPoints:[join(root,"src/services/harness-console.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error",loader:{".svg":"text",".png":"dataurl"}});
 const m=await import(pathToFileURL(outfile).href);
 await m.loadChatCap();
 const context=(agent,conversation)=>({request:{agentId:String(agent),root:"/pack",role:"Lead",languages:[],assigned:[],task:""},model:"",author:"Emma",projectId:"1",conversationId:String(conversation)});
 const updates=[];
 m.subscribeChat((live,harness)=>updates.push([live,harness]));
 const permission=id=>JSON.stringify({id,title:"Run go test",options:[{id:"a",name:"Allow once",kind:"allow_once"}]});

 // Two conversations of one harness run at the same time.
 const first=m.runPrompt("CLAUDE","one",context(7,10)),second=m.runPrompt("CLAUDE","two",context(8,11));
 assert.equal(m.runningChats().length,2,"both turns run");
 assert.equal(m.runningCount(),2);
 assert.ok(m.atCapacity(),"the runtime's cap of 2 is reached");

 // Output and permission blocks land in the conversation the event names.
 onEvent({name:"CLAUDE",kind:"text",body:"hello",key:{agent_id:7,project_id:1,conversation_id:10}});
 onEvent({name:"CLAUDE",kind:"permission",body:permission("p1"),key:{agent_id:8,project_id:1,conversation_id:11}});
 assert.equal(m.liveChat("7","1","10").output,"hello");
 assert.equal(m.liveChat("8","1","11").output,"");
 assert.equal(m.pendingBlocks(m.liveChat("7","1","10")).length,0);
 assert.equal(m.pendingBlocks(m.liveChat("8","1","11")).length,1);
 assert.equal(m.consoles.CLAUDE.output,"","the harness console is untouched");
 assert.deepEqual(updates.at(-1),[m.chatLiveId(8,1,11),"CLAUDE"]);

 // Counts add up across conversations (status bar, Daily).
 assert.equal(m.runningLive().filter(l=>l.harness==="CLAUDE").length,2);
 assert.equal(m.runningTurns().reduce((n,c)=>n+m.pendingBlocks(c).length,0),1);

 // The answer carries the key of its own conversation.
 await m.respondPermission(m.chatLiveId(8,1,11),"p1","a",()=>{});
 assert.deepEqual(sent.permission,[{key:{agent_id:8,harness:"",project_id:1,conversation_id:11},id:"p1",option:"a"}]);

 // Stop names one conversation; the console keeps its harness stop.
 await m.stopChat("7","1","10");
 assert.deepEqual(sent.stop,[{agent_id:7,harness:"",project_id:1,conversation_id:10}]);
 await m.stopLive(m.runningLive().find(l=>l.id===m.chatLiveId(8,1,11)));
 assert.equal(sent.stop.length,2);
 assert.equal(sent.stopConsole.length,0);
 await m.stopPrompt("CLAUDE");
 assert.deepEqual(sent.stopConsole,["CLAUDE"]);

 // A message over the cap waits and is sent when a turn ends.
 let sentLate=false;
 m.whenCapacity(()=>{sentLate=true});
 assert.equal(sentLate,false,"over the cap it waits");
 finish[0]();await first;
 await new Promise(r=>setTimeout(r,0));
 assert.equal(sentLate,true,"sent once a turn ended");
 assert.equal(m.runningChats().length,1,"the other conversation still runs");
 finish[1]();await second;
 console.log("chat live conversations ok");
}finally{await rm(dir,{recursive:true,force:true})}
