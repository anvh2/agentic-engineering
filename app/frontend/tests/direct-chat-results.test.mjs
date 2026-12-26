// Direct Chat: harness commands and usage reach the Owner (U-02), a refused
// prompt is not lost (U-05), no stale draft returns (U-07). Runs against a desktop bridge that keeps
// conversations the way the Go chat service does (the human prompt is stored
// before the run; a run the backend refuses stores nothing).
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"audit-u-chat-"));
const failures=[];
const check=(name,fn)=>{try{fn();console.log("ok  ",name)}catch(e){failures.push(name);console.log("FAIL",name,"\n     ",e.message.split("\n")[0])}};
try{
 const stored=[];let next=1,refuse="";
 const calls={run:[],note:[]};
 const key=k=>JSON.stringify([k.agent_id,k.project_id]);
 const summary=c=>({id:c.id,title:c.title||"New conversation",archived:c.archived,messages:c.messages.length,updated_at:"2026-12-17T10:00:00Z"});
 const find=k=>stored.find(c=>c.id===k.conversation_id&&key(c)===key(k));
 const console_={
  ChatConversations:async k=>stored.filter(c=>key(c)===key(k)).map(summary).reverse(),
  NewChatConversation:async k=>{const c={id:next++,agent_id:k.agent_id,project_id:k.project_id,title:"",archived:false,messages:[]};stored.push(c);return summary(c)},
  ChatHistory:async k=>{const c=find(k);if(!c)throw new Error("unknown conversation");return {conversation_id:c.id,archived:c.archived,messages:c.messages,latest_session:c.session}},
  RecordChatNote:async(k,prompt,reply)=>{calls.note.push([prompt,reply]);find(k).messages.push({sender_type:"HUMAN",sender:"human",content:prompt},{sender_type:"SYSTEM",sender:"system",content:reply})},
  ArchiveChatConversation:async k=>{find(k).archived=true},
  RestoreChatConversation:async k=>{find(k).archived=false},
  RunAgentContextChat:async(...args)=>{
   calls.run.push(args[8]);
   if(refuse)return {output:"",error:refuse,commands:[]};
   const c=stored.find(c=>c.id===args[5]);
   c.messages.push({sender_type:"HUMAN",sender:"human",content:args[8]},{sender_type:"AGENT",sender:"Emma",content:"Done."});
   c.session={session_id:"native-1",context_size:200000,context_used:1000};
   // What the Go service returns for a turn: the harness's advertised
   // commands and the ACP usage it reported (collaboration.ChatResult).
   return {output:"Done.",error:"",session_id:"native-1",commands:[{name:"compact",description:"Compact the conversation"},{name:"context",description:"Show context"}],acp_usage:{inputTokens:1200,outputTokens:300,totalTokens:1500},acp_context:{used:1000,size:200000,cost:{amount:0.02,currency:"USD"}}};
  },
  StopPrompt:async()=>{},
  StopChat:async()=>{},
 };
 globalThis.window={go:{cmd:{HarnessConsole:console_,IssueRuntime:{}}},runtime:undefined,addEventListener(){}};
 const outfile=join(dir,"agent-chat.mjs");
 await build({entryPoints:[join(root,"src/services/agent-chat.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const chat=await import(pathToFileURL(outfile).href);
 const state={projects:[],repos:[],knowledgePack:{root:"/pack"},agentProfiles:{"7":{name:"Emma",username:"emma",role:"Developer",harness:"CLAUDE",model:""}},agentLanguages:{},agentKnowledge:{}};
 const render=()=>{};const agent="7",project="all";

 // U-07: a draft typed before the agent has any conversation is kept under
 // the empty selection and is not cleared when the message is sent.
 chat.agentChatDrafts.set(chat.agentDraftKey(agent,project),"first question");
 await chat.sendAgentChat(state,agent,"first question",render,project);
 assert.equal(calls.run.length,1);

 // U-02: after a turn, the harness's own slash commands are offered and sent.
 await chat.sendAgentChat(state,agent,"/compact",render,project);
 check("U-02 a native slash command the harness advertised reaches the harness",()=>assert.equal(calls.run.at(-1),"/compact",`RunAgentContextChat got ${JSON.stringify(calls.run)}; local note: ${JSON.stringify(calls.note.at(-1))}`));
 await chat.sendAgentChat(state,agent,"/usage",render,project);
 check("U-02 /usage shows the usage the last turn reported",()=>{
  const note=calls.note.at(-1)?.[1]??"";
  // No cache counts were reported, so input is labelled uncached and the cache is unavailable, not 0.
  assert.match(note,/Last turn input \/ output: 1,200 uncached \/ 300/,`note was: ${JSON.stringify(calls.note.at(-1))}`);
  assert.match(note,/cache read \/ write: Unavailable \/ Unavailable/);
  assert.match(note,/Session cost \(API estimate\): \$0\.0200/);
 });
 await chat.sendAgentChat(state,agent,"/help",render,project);
 check("U-02 /help lists the harness's commands",()=>assert.match(calls.note.at(-1)?.[1]??"",/\/compact/,`note was: ${JSON.stringify(calls.note.at(-1))}`));

 // U-05: a prompt the backend refuses before storing it is not lost.
 const typed="please keep this long explanation of the failure";
 chat.agentChatDrafts.set(chat.agentDraftKey(agent,project),typed);
 refuse="The message could not be saved, so it was not sent";
 await chat.sendAgentChat(state,agent,typed,render,project);
 refuse="";
 const c=chat.conversation(agent,project);
 const visible=c.messages.some(m=>m.body===typed)||chat.agentChatDrafts.get(chat.agentDraftKey(agent,project))===typed;
 check("U-05 a refused prompt stays in the composer or transcript",()=>assert.ok(visible,"error shown: "+JSON.stringify(c.error)+"; the typed text is in neither the transcript nor the draft"));

 // U-07: archive every conversation; the empty selection must not resurrect
 // the first, already-sent draft.
 for(const s of chat.thread(agent,project).list)await chat.archiveThread(agent,project,s.id,render);
 check("U-07 no stale draft reappears once no conversation is selected",()=>assert.equal(chat.agentChatDrafts.get(chat.agentDraftKey(agent,project)),undefined,"composer would show: "+JSON.stringify(chat.agentChatDrafts.get(chat.agentDraftKey(agent,project)))));
 if(failures.length){console.log(failures.length+" failing");process.exitCode=1;}
}finally{await rm(dir,{recursive:true,force:true})}
