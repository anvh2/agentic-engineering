import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"chat-trace-ref-"));
try{
 const outfile=join(dir,"chat-ref.mjs");
 await build({entryPoints:[join(root,"src/observability/chat-ref.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const r=await import(pathToFileURL(outfile).href);

 // A chat trace ref names its project, agent and conversation; zero is no project.
 assert.equal(r.chatTraceRef(3,7,42),"chat:3:7:42");
 assert.equal(r.chatTraceRef("all","7","42"),"chat:0:7:42");
 assert.deepEqual(r.parseChatTraceRef("chat:0:7:42"),{projectId:0,agentId:7,conversationId:42});
 assert.equal(r.parseChatTraceRef("chat:3:0:42"),null,"a ref without an agent opens nothing");
 assert.equal(r.parseChatTraceRef("chat:3:7:0"),null,"a ref without a conversation opens nothing");
 assert.equal(r.parseChatTraceRef("chat:3:7:42/../1"),null);
 assert.equal(r.isChatTraceRef("chat:3:7:42"),true);
 assert.equal(r.isChatTraceRef("128"),false,"an issue ID stays an issue trace");

 // View trace appears only for a stored conversation with at least one reply.
 assert.equal(r.chatTraceTarget("all","7","42",true),"chat:0:7:42");
 assert.equal(r.chatTraceTarget("3","7","42",true),"chat:3:7:42");
 assert.equal(r.chatTraceTarget("3","7","42",false),null,"no reply yet, nothing to trace");
 assert.equal(r.chatTraceTarget("3","7","",true),null,"no stored conversation yet");
 assert.equal(r.chatTraceTarget("3","CLAUDE","42",true),null,"the harness console is not a stored agent conversation");

 // The origin filter keeps issue and chat traces apart.
 assert.equal(r.originMatches({origin:"CHAT"},"All origins"),true);
 assert.equal(r.originMatches({origin:"CHAT"},"Direct chat"),true);
 assert.equal(r.originMatches({origin:"CHAT"},"Issue"),false);
 assert.equal(r.originMatches({origin:"ISSUE"},"Issue"),true);
 assert.equal(r.originMatches({},"Issue"),true,"a row from an older build counts as an issue trace");
 assert.equal(r.originLabel({origin:"CHAT"}),"Direct chat");
 assert.equal(r.originLabel({origin:"ISSUE"}),"Issue");
}finally{await rm(dir,{recursive:true,force:true});}
