import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"agent-conversations-"));
const bundle=async(entry,name)=>{
 const outfile=join(dir,name+".mjs");
 await build({entryPoints:[join(root,entry)],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error",loader:{".svg":"text",".png":"dataurl"}});
 return import(pathToFileURL(outfile).href);
};
try{
 // The desktop bridge the runtime binds. It keeps conversations the way the
 // backend does: an agent and project scope holds several, each with its own
 // messages, and a title comes from the first prompt.
 const stored=[],calls={run:[],rename:[],archive:[],restore:[],delete:[],history:[]};
 let next=1;
 const key=k=>JSON.stringify([k.agent_id,k.project_id]);
 const summary=c=>({id:c.id,agent_id:c.agent_id,project_id:c.project_id,title:c.title||"New conversation",archived:c.archived,messages:c.messages.length,updated_at:"2026-12-17T10:00:00Z"});
 const find=k=>stored.find(c=>c.id===k.conversation_id&&key(c)===key(k));
 const console_={
  ChatConversations:async k=>stored.filter(c=>key(c)===key(k)).map(summary).reverse(),
  NewChatConversation:async k=>{const empty=stored.find(c=>key(c)===key(k)&&!c.archived&&!c.messages.length);if(empty)return summary(empty);const c={id:next++,agent_id:k.agent_id,project_id:k.project_id,title:"",archived:false,messages:[]};stored.push(c);return summary(c)},
  ChatHistory:async k=>{calls.history.push(k);const c=find(k);if(!c)throw new Error("unknown conversation");return {agent_id:c.agent_id,harness:"",project_id:c.project_id,conversation_id:c.id,archived:c.archived,repository_dir:"",messages:c.messages}},
  RenameChatConversation:async(k,title)=>{calls.rename.push([k,title]);find(k).title=title},
  ArchiveChatConversation:async k=>{calls.archive.push(k);find(k).archived=true},
  RestoreChatConversation:async k=>{calls.restore.push(k);find(k).archived=false},
  DeleteChatConversation:async k=>{calls.delete.push(k);const c=find(k);if(!c)throw Error("unknown conversation");stored.splice(stored.indexOf(c),1)},
  RecordChatNote:async()=>{},
  SaveChatRepository:async()=>{},
  RunAgentContextChat:async(...args)=>{
   calls.run.push(args);
   const c=stored.find(c=>c.id===args[5]);
   if(!c)return {output:"",error:"This conversation no longer exists. Start a new one.",commands:[]};
   if(c.archived)return {output:"",error:"archived",commands:[]};
   c.title||=args[8];
   c.messages.push({sender_type:"HUMAN",sender:"human",content:args[8],created_at:"2026-12-17T10:00:00Z"},{sender_type:"AGENT",sender:"Emma",content:"Done.",created_at:"2026-12-17T10:00:01Z"});
   return {output:"Done.",error:"",session_id:"native-"+c.id,commands:[]};
  },
  StopPrompt:async()=>{},
  StopChat:async()=>{},
 };
 globalThis.window={go:{cmd:{HarnessConsole:console_,IssueRuntime:{}}},runtime:undefined,addEventListener(){},localStorage:{getItem:()=>null,setItem(){}}};
 globalThis.localStorage=window.localStorage;
 const chat=await bundle("src/services/agent-chat.ts","agent-chat");

 const state={projects:[],repos:[],knowledgePack:{root:"/pack"},agentProfiles:{"7":{name:"Emma",username:"emma",role:"Developer",harness:"CLAUDE",model:""}},agentLanguages:{},agentKnowledge:{}};
 const render=()=>{};
 const agent="7",project="all";

 // Nothing exists yet: the first message starts the conversation, and the
 // runtime is told which one, and the message's files as the tenth argument.
 await chat.sendAgentChat(state,agent,"Why does the import fail?",render,project);
 assert.equal(calls.run.length,1);
 assert.equal(calls.run[0].length,11,"RunAgentContextChat takes eleven arguments");
 assert.deepEqual(calls.run[0][9],[],"a message without files sends none");
 assert.equal(calls.run[0][10],null,"a message that carries no plan events sends no follow-up");
 assert.equal(calls.run[0][5],1,"the conversation ID is passed");
 assert.equal(calls.run[0][3],7);
 assert.equal(chat.thread(agent,project).selected,"1");
 assert.equal(chat.selectedSummary(agent,project).title,"Why does the import fail?");
 assert.equal(chat.conversation(agent,project).messages.length,2);

 // A second conversation is its own: the first one's messages stay behind.
 await chat.newConversation(agent,project,render);
 assert.equal(chat.thread(agent,project).selected,"2");
 assert.equal(chat.conversation(agent,project).messages.length,0);
 await chat.sendAgentChat(state,agent,"Something else",render,project);
 assert.equal(calls.run[1][5],2,"the second conversation has its own ID");
 assert.equal(chat.conversation(agent,project).messages.length,2);
 chat.selectConversation(agent,project,"1",render);
 await chat.loadConversation(agent,project,render);
 assert.equal(chat.conversation(agent,project).messages[0].body,"Why does the import fail?");

 // An unsent draft belongs to its conversation.
 chat.agentChatDrafts.set(chat.agentDraftKey(agent,project),"half a thought");
 chat.selectConversation(agent,project,"2",render);
 assert.equal(chat.agentChatDrafts.get(chat.agentDraftKey(agent,project)),undefined);
 chat.selectConversation(agent,project,"1",render);
 assert.equal(chat.agentChatDrafts.get(chat.agentDraftKey(agent,project)),"half a thought");

 // Rename, archive and restore reach the runtime with the conversation named.
 await chat.renameThread(agent,project,"1","Import failure",render);
 assert.deepEqual(calls.rename[0][0].conversation_id,1);
 assert.equal(chat.selectedSummary(agent,project).title,"Import failure");
 await chat.archiveThread(agent,project,"1",render);
 assert.equal(calls.archive[0].conversation_id,1);
 assert.equal(chat.thread(agent,project).selected,"2","the archived conversation leaves the screen");
 chat.selectConversation(agent,project,"1",render);
 await chat.sendAgentChat(state,agent,"are you there",render,project);
 assert.equal(calls.run.length,2,"an archived conversation sends nothing");
 assert.match(chat.conversation(agent,project).error,/archived/i);
 await chat.restoreThread(agent,project,"1",render);
 assert.equal(chat.selectedSummary(agent,project).archived,false);
 await chat.sendAgentChat(state,agent,"back",render,project);
 assert.equal(calls.run.length,3);
 assert.equal(calls.run[2][5],1);

 // Delete an archived conversation and keep the selected conversation, drafts
 // and messages of other threads intact. No inference is involved.
 await chat.archiveThread(agent,project,"1",render);
 chat.agentChatDrafts.set(JSON.stringify([project,agent,"1"]),"junk");
 await chat.deleteThread(agent,project,"1",render);
 assert.equal(calls.delete[0].conversation_id,1);
 assert.equal(chat.agentChatDrafts.has(JSON.stringify([project,agent,"1"])),false);
 assert.equal(chat.thread(agent,project).selected,"2");
 assert.deepEqual(chat.thread(agent,project).list.map(c=>c.id),["2"]);
 assert.equal(chat.conversation(agent,project).messages.length,2);
 const selected=chat.conversation(agent,project);
 selected.running=true;
 await chat.deleteThread(agent,project,"2",render);
 assert.equal(calls.delete.length,1,"running conversations cannot be deleted");
 selected.running=false;
 assert.equal(calls.run.length,3,"deletion never starts an agent");
 // Another project's scope is another set of conversations.
 assert.equal(chat.thread(agent,"3").list.length,0);
}finally{await rm(dir,{recursive:true,force:true})}

