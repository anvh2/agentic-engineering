// Checks the token figures the Tracer shows: input excluding cache reads and
// output per span and per model request, an expanded parent as a subtotal,
// and partial or unknown usage never shown as complete or as zero.
// Run from app/frontend: node tests/tracer-usage.test.mjs
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"tracer-usage-"));
try{
 const outfile=join(dir,"usage-view.mjs");
 await build({entryPoints:[join(root,"src/observability/usage-view.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const v=await import(pathToFileURL(outfile).href);

 // AEP-28's Claude turn: 6 uncached, 34,896 cache creation, 66,153 cache read, 756 output.
 const claude={records:1,costedRecords:1,uncachedInputTokens:6,cacheReadTokens:66153,cacheCreationTokens:34896,outputTokens:756,reasoningTokens:0,costMicroUsd:153771,costCoverage:"COMPLETE",simulated:false};
 assert.equal(v.formatFigure(v.inputExcludingCacheReads(claude)),"34,902");
 assert.equal(v.formatFigure(v.output(claude)),"756");
 assert.equal(v.formatFigure(v.nonCacheRead(claude)),"35,658");
 assert.equal(v.formatFigure(v.cumulative(claude)),"101,811");
 // Partial coverage or an unreported component is a lower bound; nothing reported is unknown.
 assert.equal(v.formatFigure(v.nonCacheRead(claude,true)),"≥35,658");
 assert.equal(v.formatFigure(v.cumulative({...claude,cacheCreationTokens:null})),"≥66,915");
 const none={...claude,uncachedInputTokens:null,cacheReadTokens:null,cacheCreationTokens:null,outputTokens:null};
 assert.equal(v.formatFigure(v.inputExcludingCacheReads(none)),"—");

 // A request: input excluding cache reads is uncached input plus cache creation.
 const request={input_tokens:"2",cache_creation_tokens:"2863",cache_read_tokens:"31645",prompt_tokens:"34510",output_tokens:"302",output_evidence:"FINAL"};
 assert.equal(v.formatFigure(v.requestInput(request)),"2,865");
 assert.equal(v.formatFigure(v.requestOutput(request)),"302");
 assert.equal(v.formatFigure(v.requestCumulative(request)),"34,812");
 // A streamed Claude count bounds the output from below; an older unmarked event is shown as recorded.
 assert.equal(v.formatFigure(v.requestOutput({...request,output_tokens:"16",output_evidence:"STREAM_LOWER_BOUND"})),"≥16");
 assert.equal(v.formatFigure(v.requestOutput({output_tokens:"16"})),"16");
 assert.equal(v.formatFigure(v.requestInput({input_tokens:"2"})),"—");

 // Every span shows its total: an expanded parent as a subtotal of the rows
 // below, a collapsed parent or a leaf as its total.
 assert.equal(v.rowUsage({records:2,hasChildren:true,expanded:true}),"SUBTOTAL");
 assert.equal(v.rowUsage({records:2,hasChildren:true,expanded:false}),"TOTAL");
 assert.equal(v.rowUsage({records:1,hasChildren:false,expanded:true}),"TOTAL");
 // A step without usage (a command, a workspace bind) gets none assigned.
 assert.equal(v.rowUsage({records:0,hasChildren:true,expanded:false}),"NONE");
 console.log("tracer usage ok");
}finally{
 await rm(dir,{recursive:true,force:true});
}
