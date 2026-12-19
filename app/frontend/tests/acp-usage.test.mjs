import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"acp-usage-"));
try{
 const outfile=join(dir,"acp-usage.mjs");
 await build({entryPoints:[join(root,"src/services/acp-usage.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const m=await import(pathToFileURL(outfile).href);

 // A cached Claude request: 2 uncached input tokens is not the turn's input.
 const cached={inputTokens:2,outputTokens:218,cachedReadTokens:9000,cachedWriteTokens:2350,totalTokens:11570};
 assert.equal(m.totalInput(cached),11352);
 assert.equal(m.turnInputOutputLabel(cached),"11,352 / 218");
 assert.equal(m.turnCacheLabel(cached),"9,000 / 2,350");

 // An uncached request: input is all uncached and the caches report zero.
 const uncached={inputTokens:4000,outputTokens:30,cachedReadTokens:0,cachedWriteTokens:0,totalTokens:4030};
 assert.equal(m.turnInputOutputLabel(uncached),"4,000 / 30");
 assert.equal(m.turnCacheLabel(uncached),"0 / 0");

 // A cache count the adapter did not send is unavailable, not zero.
 const partial={inputTokens:50,outputTokens:5,totalTokens:55};
 assert.equal(m.totalInput(partial),undefined);
 assert.equal(m.turnInputOutputLabel(partial),"50 uncached / 5");
 assert.equal(m.turnCacheLabel({...partial,cachedReadTokens:7}),"7 / Unavailable");
 assert.equal(m.turnInputOutputLabel(undefined),"Unavailable");

 // Cost is rounded for display; a tiny cost is not shown as $0.0000.
 assert.equal(m.costLabel({amount:0.046859700000000004,currency:"USD"}),"$0.0469");
 assert.equal(m.costLabel({amount:0,currency:"USD"}),"$0.0000");
 assert.equal(m.costLabel({amount:0.00003,currency:"USD"}),"<$0.0001");
 assert.equal(m.costLabel({amount:1.5,currency:"EUR"}),"1.5000 EUR");
 assert.equal(m.costLabel(undefined),"Unavailable");

 assert.equal(m.contextLabel({used:11570,size:1000000}),"11,570 / 1,000,000");
 assert.equal(m.contextLabel(undefined),"Unavailable");
 assert.equal(m.reportedModel({used:1,size:2,_meta:{"_claude/model":"claude-sonnet-4-5"}}),"claude-sonnet-4-5");
 assert.equal(m.reportedModel({used:1,size:2}),"Unavailable");
}finally{await rm(dir,{recursive:true,force:true});}
