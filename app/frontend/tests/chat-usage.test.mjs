// Chat usage is shown apart from issue executions, and an unknown cost is never
// a figure (#199). Run from app/frontend: node tests/chat-usage.test.mjs
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"chat-usage-"));
try{
 const outfile=join(dir,"chat-usage.mjs");
 await build({entryPoints:[join(root,"src/services/chat-usage.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {chatCostLabel,renderChatUsage,loadChatUsage,hasChatUsage}=await import(pathToFileURL(outfile).href);

 const claude={provider:"Claude",replies:3,inputTokens:6000,cacheReadTokens:4000,cacheWriteTokens:0,outputTokens:300,costReplies:3,costUsd:0.045};
 const codex={provider:"Codex",replies:2,inputTokens:900,cacheReadTokens:0,cacheWriteTokens:0,outputTokens:60,costReplies:0,costUsd:0};
 assert.equal(chatCostLabel(claude),"$0.0450");
 assert.equal(chatCostLabel(codex),"Not reported","a harness that reports no cost shows none, not $0");
 assert.match(chatCostLabel({...claude,costReplies:1}),/1 of 3 replies reported a cost/);

 // Before anything loads, or with no chat usage, nothing is drawn.
 assert.equal(hasChatUsage(),false);
 assert.equal(renderChatUsage(),"");

 globalThis.window={go:{cmd:{HarnessConsole:{ChatUsage:async()=>({providers:[claude,codex],unrecorded:2})}}}};
 await loadChatUsage();
 assert.equal(hasChatUsage(),true);
 const html=renderChatUsage();
 assert.match(html,/Director Chat/);
 assert.match(html,/Not reported/);
 assert.match(html,/never added to execution totals/);
 assert.match(html,/2 chat replies have no usage record/);

 globalThis.window={go:{cmd:{HarnessConsole:{ChatUsage:async()=>{throw new Error("closed");}}}}};
 await loadChatUsage();
 assert.match(renderChatUsage(),/could not be read/,"a failed read is stated, not shown as no usage");
}finally{await rm(dir,{recursive:true,force:true});}
