import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {after,test} from "node:test";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"context-view-"));
after(()=>rm(dir,{recursive:true,force:true}));
const outfile=join(dir,"context-view.mjs");
await build({entryPoints:[join(root,"src/observability/context-view.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
const v=await import(pathToFileURL(outfile).href);

const span=(id,kind,name,durationMs,attributes={})=>({id,parentId:"",name,kind,status:"SUCCEEDED",source:"AE_RUNTIME",startMs:0,durationMs,attributes});
const item=(spanId,kind)=>({id:"c-"+spanId,spanId,key:"k",kind,action:"RETRIEVED",loadPolicy:"ON_DEMAND",bytes:10,estimatedTokens:3,reason:"",source:"AE_RUNTIME"});
const spans=[
 span("turn","TURN","agent.turn",5000),
 span("stage","CONTEXT","context.discovery",60),
 span("search","CONTEXT","context.search",0),
 span("map","CONTEXT","context.map",40,{latency_ms:"40"}),
 span("nav","CONTEXT","context.nav",0),
];

test("a call shows its recorded time, and an unmeasured one is unknown, not zero",()=>{
 assert.equal(v.callLatency(item("search","MEMORY"),spans),0);
 assert.equal(v.callLatency(item("map","REPOSITORY"),spans),40);
 assert.equal(v.callLatency(item("nav","REPOSITORY"),spans),null);
});

test("text that no call produced has no time",()=>{
 assert.equal(v.callLatency(item("turn","MEMORY"),spans),undefined);
 assert.equal(v.callLatency(item("gone","KNOWLEDGE"),spans),undefined);
});

test("the three components are named; other kinds keep their own words",()=>{
 assert.deepEqual(["KNOWLEDGE","MEMORY","REPOSITORY","PROMPT"].map(v.componentLabel),["Engineering Knowledge","Project Memory","Repository Intelligence",""]);
});

test("an older trace has no discovery",()=>{
 assert.equal(v.discoveryRecorded(spans),true);
 assert.equal(v.discoveryRecorded(spans.slice(0,1)),false);
});
