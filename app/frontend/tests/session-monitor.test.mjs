import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"session-monitor-"));
try{
 const outfile=join(dir,"session-monitor.mjs");
 await build({entryPoints:[join(root,"src/services/session-monitor.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {sessionMonitor}=await import(pathToFileURL(outfile).href);
 const rows=view=>Object.fromEntries(view.rows);
 const last={sessionId:"old-session",acpUsage:{inputTokens:1200,outputTokens:80,cachedReadTokens:9000,totalTokens:10280},acpContext:{used:40000,size:200000,cost:{amount:0.12,currency:"USD"}}};

 // A running turn shows only what this turn reported, never the last turn's figures.
 let view=sessionMonitor({running:true,live:{},last});
 assert.equal(view.status,"Running");
 assert.equal(view.percent,undefined);
 assert.equal(view.sessionLabel,"Session ID");
 assert.equal(view.sessionId,"Starting…","the previous turn's session is not shown as the running one");
 assert.equal(rows(view)["Context"],"Waiting for the agent's first report");
 assert.equal(rows(view)["Input / output"],"Reported when the turn ends");
 assert.equal(rows(view)["Cache read / write"],"Reported when the turn ends");
 assert.equal(rows(view)["Reported cost (session)"],"Waiting for the agent's first report");

 view=sessionMonitor({running:true,live:{sessionId:"live-session",acpContext:{used:50000,size:200000,cost:{amount:0.2,currency:"USD"}}},last});
 assert.equal(view.sessionId,"live-session");
 assert.equal(view.percent,25);
 assert.equal(rows(view)["Context"],"50,000 / 200,000");
 assert.equal(rows(view)["Reported cost (session)"],"0.2 USD");

 // After the turn, the result's figures show; a cache count the agent did not report stays missing, not zero.
 view=sessionMonitor({running:false,last});
 assert.equal(view.status,"Last session");
 assert.equal(view.sessionLabel,"Last session ID");
 assert.equal(view.sessionId,"old-session");
 assert.equal(rows(view)["Input / output"],"1,200 / 80");
 assert.equal(rows(view)["Cache read / write"],"9,000 / Not reported");
 assert.equal(rows(view)["Context"],"40,000 / 200,000");

 view=sessionMonitor({running:false,last:{sessionId:"s",acpUsage:{inputTokens:5,outputTokens:1,totalTokens:6}}});
 assert.equal(rows(view)["Cache read / write"],"Not reported");
 assert.equal(rows(view)["Context"],"Not reported");
 assert.equal(rows(view)["Reported cost (session)"],"Not reported");
 assert.ok(!view.rows.some(([,value])=>value==="0"||value==="0 / 0"),"nothing missing is shown as zero");

 assert.equal(sessionMonitor({running:false}).status,"Ready");
}finally{await rm(dir,{recursive:true,force:true});}
