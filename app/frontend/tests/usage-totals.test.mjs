import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"usage-totals-"));
try{
 const outfile=join(dir,"usage-totals.mjs");
 await build({entryPoints:[join(root,"src/services/usage-totals.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {totals,cacheShare,nonCacheReadTokens,reportedContextWindow}=await import(pathToFileURL(outfile).href);

 const runs=[
  {usage:[{inputTokens:244704,uncachedInput:8,cacheRead:238345,cacheWrite:6351,outputTokens:900,costUsd:0.0211,peakContext:56090}]},
  {usage:[{inputTokens:120000,uncachedInput:12,cacheRead:118000,cacheWrite:1988,outputTokens:300,costUsd:null,peakContext:65410}]},
  {usage:[]},
 ];
 const sum=totals(runs);
 assert.equal(sum.input,364704);
 assert.equal(sum.uncached,20);
 assert.equal(sum.cacheRead,356345);
 assert.equal(sum.cacheWrite,8339);
 assert.equal(sum.peakContext,65410);
 assert.equal(sum.output,1200);
 assert.equal(sum.cost,0.0211);
 assert.deepEqual([sum.inputRuns,sum.outputRuns,sum.costRuns,sum.peakRuns,sum.runs],[2,2,1,2,3]);
 assert.equal(cacheShare(sum),"98%");
 assert.equal(sum.nonCacheRead,8+6351+900+12+1988+300);
 assert.deepEqual([sum.nonCacheReadRuns,sum.nonCacheReadPartial,nonCacheReadTokens(sum)],[2,false,"9,559"]);
 const partial=totals([{usage:[{uncachedInput:6,cacheWrite:34896,outputTokens:756,partial:true}]},{usage:[{uncachedInput:5,outputTokens:1}]}]);
 assert.deepEqual([partial.nonCacheRead,partial.nonCacheReadRuns,nonCacheReadTokens(partial)],[35658,1,"≥35,658"]);

 for(const incomplete of [
  {cacheRead:900,partial:true},
  {inputTokens:100},
  {inputTokens:100,cacheRead:90,partial:true},
 ]){
  const mixed=totals([{usage:[{inputTokens:100,cacheRead:80},incomplete]}]);
  assert.equal(cacheShare(mixed),"Unavailable");
 }

 const none=totals([{usage:[{model:"x"}]}]);
 assert.deepEqual([none.input,none.cacheRead,none.peakContext,none.cost,none.nonCacheRead],[null,null,null,null,null]);
 assert.equal(nonCacheReadTokens(none),"Unavailable");
 assert.equal(cacheShare(none),"Unavailable");
 console.log("usage totals ok");
 // The issue monitor's window is the latest one a harness reported, never a guess.
 assert.equal(reportedContextWindow([{usage:[{contextWindow:200000}]},{usage:[{contextWindow:null}]},{usage:[]}]),200000);
 assert.equal(reportedContextWindow([{usage:[{contextWindow:200000}]},{usage:[{contextWindow:1000000}]}]),1000000);
 assert.equal(reportedContextWindow([{usage:[]},{usage:[{}]}]),undefined);
}finally{
 await rm(dir,{recursive:true,force:true});
}
