// Renders the Execution tab from a run view. It holds what the removed
// Execution Report showed: usage with its coverage, the budget comparison and
// the persisted summary. Run from app/frontend.
import assert from "node:assert/strict";
import {mkdtemp,rm,writeFile} from "node:fs/promises";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(root,"node_modules",".execution-status-"));
try{
 const entry=join(dir,"entry.tsx"),outfile=join(dir,"out.cjs");
 await writeFile(entry,`import React from "react";import {renderToStaticMarkup} from "react-dom/server";
import {ExecutionStatus,AgentLog} from "../../src/work/execution";
export const status=(run,budgetCents)=>renderToStaticMarkup(<ExecutionStatus issue={{id:"i1",status:"IN_PROGRESS",project:"p"}} run={run} state={{settings:{budgetCents},projects:[]}} notice=""/>);
export const log=run=>renderToStaticMarkup(<AgentLog run={run} duty="assignee">Dev</AgentLog>);`);
 await build({entryPoints:[entry],bundle:true,platform:"node",format:"cjs",outfile,logLevel:"error",jsx:"automatic",loader:{".css":"empty"}});
 const {status,log}=(await import(pathToFileURL(outfile).href)).default;

 const turn=(turnId,current,usage,extra={})=>({turnId,current,attempt:current?2:1,duty:"ASSIGNEE",agentName:"Dev",purpose:"implement",harness:"claude",state:"SUCCEEDED",startedAt:"2026-12-12T00:00:00Z",events:1,usage,...extra});
 const run={issueId:"i1",phase:"FAILED",attempt:2,reviewRounds:1,maxReviewRounds:3,active:false,error:"the native turn failed; see the run evidence",
  assignee:{name:"Dev",username:"dev"},reviewer:{name:"Rev",username:"rev"},repositories:[],reviews:[],messages:[],
  activity:[{seq:1,kind:"summary",actor:"Runtime",text:"old outcome"},{seq:2,kind:"summary",actor:"Runtime",text:"Outcome: FAILED after 2 turns"}],
  commands:[],
  runs:[turn("t1",false,[{inputTokens:999,outputTokens:9,costUsd:1}],{error:"earlier failure"}),
   turn("t2",true,[{inputTokens:1200,uncachedInput:600,cacheRead:100,cacheWrite:500,outputTokens:340,costUsd:0.5,peakContext:900}]),turn("t3",true,[])]};

 const text=html=>html.replace(/<!-- -->/g,"");
 const shown=text(status(run,1000));
 assert.match(shown,/This attempt · Non-cache-read tokens: 1,440 \(1\/2 runs\) · Peak request context: 900 \(1\/2 runs\) · Cache hit rate: 8% · Est\. cost: \$0\.5000 \(1\/2 runs\)/);
 assert.match(shown,/Budget: \$1\.5000 of \$10\.0000 estimated \(cost reported by 2 of 3 runs\)/);
 assert.match(shown,/Execution summary<\/summary><p[^>]*>Outcome: FAILED after 2 turns</);
 assert.match(shown,/the native turn failed; see the run evidence/);
 assert.match(shown,/View trace/);
 assert.doesNotMatch(shown,/View report/);

 // Unreported usage is unknown, not zero, and is no budget comparison.
 const unknown=text(status({...run,runs:[turn("t3",true,[])]},1000));
 assert.match(unknown,/Non-cache-read tokens: Unavailable · Peak request context: Unavailable · Cache hit rate: Unavailable · Est\. cost: Unavailable/);
 // A run's detail keeps every component and the cumulative processed figure.
 assert.match(text(log(run)),/600 uncached · 100 cache read · 500 cache creation · 340 out[\s\S]*1,540 cumulative processed/);
 assert.match(unknown,/Budget: \$10\.0000 limit; no run reported a cost/);
 assert.doesNotMatch(text(status(undefined,1000)),/This attempt|Budget:|Execution summary/);

 // Earlier attempts and their errors stay listed.
 assert.match(text(log(run)),/attempt 1[\s\S]*earlier failure/);
}finally{await rm(dir,{recursive:true,force:true})}
console.log("execution status: ok");
