// Deterministic check that run usage keeps processed input, cache use and peak
// request context apart (D-18). Run from app/frontend: node tests/usage-totals.test.mjs
// It bundles src/services/usage-totals.ts with the esbuild that Vite installs.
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
 const {totals,cacheShare}=await import(pathToFileURL(outfile).href);

 // Two Claude turns: processed input sums requests, the peak is the largest
 // single request and never a sum.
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

 // Percentages require paired counters. A lost cumulative baseline can
 // leave cache reads known while processed input is unknown.
 for(const incomplete of [
  {cacheRead:900,partial:true},
  {inputTokens:100},
  {inputTokens:100,cacheRead:90,partial:true},
 ]){
  const mixed=totals([{usage:[{inputTokens:100,cacheRead:80},incomplete]}]);
  assert.equal(cacheShare(mixed),"Unavailable");
 }

 // Nothing reported stays unavailable rather than zero.
 const none=totals([{usage:[{model:"x"}]}]);
 assert.deepEqual([none.input,none.cacheRead,none.peakContext,none.cost],[null,null,null,null]);
 assert.equal(cacheShare(none),"Unavailable");
 console.log("usage totals ok");
}finally{
 await rm(dir,{recursive:true,force:true});
}
