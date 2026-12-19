// A stored conversation shows each permission or Decision card the Owner
// answered, as a block with what was asked and what the Owner chose.
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"chat-approval-"));
try{
 globalThis.window={go:{cmd:{HarnessConsole:{ChatHistory:async()=>({conversation_id:3,messages:[{sender_type:"AGENT",sender:"Emma",content:"Done.",created_at:"2026-12-17T10:00:00Z",metadata:{blocks:[
  {kind:"TEXT",text:"Running the tests."},
  {kind:"APPROVAL",id:"permission:p1",label:"Permission: Bash: go test ./...",status:"COMPLETED",output:"The Owner allowed it once."},
 ]}}]})},IssueRuntime:{}}},addEventListener(){}};
 const outfile=join(dir,"chat-history.mjs");
 await build({entryPoints:[join(root,"src/services/chat-history.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {readConversation}=await import(pathToFileURL(outfile).href);
 const stored=await readConversation({agent_id:1,project_id:0,conversation_id:3});
 const blocks=stored.messages[0].blocks;
 assert.equal(blocks.length,2);
 assert.deepEqual(blocks[1],{kind:"tool",id:"permission:p1",label:"Permission: Bash: go test ./...",status:"completed",output:"The Owner allowed it once."});
}finally{await rm(dir,{recursive:true,force:true});}
