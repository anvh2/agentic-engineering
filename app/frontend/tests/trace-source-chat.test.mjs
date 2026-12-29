import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"trace-source-chat-"));
try{
 const outfile=join(dir,"source.mjs");
 await build({entryPoints:[join(root,"src/observability/source.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error",define:{"import.meta.env":"{\"DEV\":false}"}});
 const s=await import(pathToFileURL(outfile).href);

 const totals={records:1,costedRecords:0,uncachedInputTokens:10,cacheReadTokens:null,cacheCreationTokens:null,outputTokens:5,reasoningTokens:null,costMicroUsd:null,costCoverage:"NONE",simulated:false};
 const summary={attempt:0,status:"SUCCEEDED",finalized:true,startedAt:"2026-12-18T10:00:00Z",endedAt:"2026-12-18T10:01:00Z",durationMs:60000,spanCount:4,totals};
 const rows=s.chatRows([
  {chat:{projectId:3,agentId:7,conversationId:42,agent:"Dev",harness:"CLAUDE",title:"Fix the README"},summary},
  {chat:{projectId:0,agentId:8,conversationId:9,agent:"",harness:"CODEX",title:""},summary},
 ]);
 // Each chat row opens its own conversation's trace and is marked as a chat.
 assert.equal(rows[0].issueId,"chat:3:7:42");
 assert.equal(rows[0].origin,"CHAT");
 assert.equal(rows[0].issueKey,"Dev");
 assert.equal(rows[0].title,"Fix the README");
 assert.equal(rows[0].totals.costMicroUsd,null,"an unreported cost stays unknown, never zero");
 assert.equal(rows[1].issueId,"chat:0:8:9");
 // The origin column already says "Direct chat"; a missing agent is not named after it.
 assert.equal(rows[1].issueKey,"Unknown agent");
 assert.equal(rows[1].title,"Untitled conversation");
 assert.equal(s.isChatTraceRef(rows[0].issueId),true);
}finally{await rm(dir,{recursive:true,force:true});}
