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
 const {chatCostLabel,renderChatUsage,loadChatUsage,hasChatUsage,providerUsage}=await import(pathToFileURL(outfile).href);

 // Rows as the desktop binding returns them (Go's ChatUsageRow JSON).
 const claudeRow={harness:"CLAUDE",replies:3,token_replies:3,input:6000,cache_read:4000,cache_write:0,output:300,cost_replies:3,cost_micro_usd:45000};
 const codexRow={harness:"CODEX",replies:2,token_replies:2,input:900,cache_read:0,cache_write:0,output:60,cost_replies:0,cost_micro_usd:0};
 const claude=providerUsage(claudeRow),codex=providerUsage(codexRow);
 assert.equal(claude.provider,"CLAUDE");
 assert.equal(claude.costUsd,0.045);
 assert.equal(chatCostLabel(claude),"$0.0450");
 assert.equal(chatCostLabel(codex),"Not reported","a harness that reports no cost shows none, not $0");
 assert.match(chatCostLabel({...claude,costReplies:1}),/1 of 3 replies reported a cost/);

 assert.equal(hasChatUsage(),false);
 assert.equal(renderChatUsage(),"");

 globalThis.window={go:{cmd:{HarnessConsole:{ChatUsage:async()=>({providers:[claudeRow,codexRow,{...claudeRow,harness:"OTHER",token_replies:0,input:0,cache_read:0,cache_write:0,output:0,replies:1,cost_replies:1,cost_micro_usd:100}],unrecorded:2})}}}};
 await loadChatUsage();
 assert.equal(hasChatUsage(),true);
 const html=renderChatUsage();
 assert.match(html,/Director Chat/);
 assert.match(html,/Not reported/);
 assert.match(html,/6,000/,"Go's snake_case rows are mapped, not read as undefined");
 assert.match(html,/\$0\.0450/);
 assert.match(html,/Uncached input/);
 assert.match(html,/0 reported tokens/,"replies without token counts are not shown as zero tokens");
 assert.match(html,/never added to execution totals/);
 assert.match(html,/2 chat replies have no usage record/);

 globalThis.window={go:{cmd:{HarnessConsole:{ChatUsage:async()=>({providers:null,unrecorded:0})}}}};
 await loadChatUsage();
 assert.equal(hasChatUsage(),false,"no rows is no usage");

 globalThis.window={go:{cmd:{HarnessConsole:{ChatUsage:async()=>{throw new Error("closed");}}}}};
 await loadChatUsage();
 assert.match(renderChatUsage(),/could not be read/,"a failed read is stated, not shown as no usage");
}finally{await rm(dir,{recursive:true,force:true});}
