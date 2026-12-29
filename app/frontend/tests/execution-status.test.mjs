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
export const status=(run,budgetCents,issue={},agentProfiles={})=>renderToStaticMarkup(<ExecutionStatus issue={{id:"i1",status:"IN_PROGRESS",project:"p",...issue}} run={run} state={{settings:{budgetCents},projects:[],agentProfiles}} notice=""/>);
export const log=run=>renderToStaticMarkup(<AgentLog run={run} duty="assignee">Dev</AgentLog>);`);
 await build({entryPoints:[entry],bundle:true,platform:"node",format:"cjs",outfile,logLevel:"error",jsx:"automatic",loader:{".css":"empty"}});
 const {status,log}=(await import(pathToFileURL(outfile).href)).default;

 const turn=(turnId,current,usage,extra={})=>({turnId,current,attempt:current?2:1,duty:"ASSIGNEE",agentName:"Dev",purpose:"implement",harness:"claude",state:"SUCCEEDED",startedAt:"2026-12-12T00:00:00Z",usage,...extra});
 const run={issueId:"i1",phase:"FAILED",attempt:2,reviewRounds:1,maxReviewRounds:3,active:false,error:"the native turn failed; see the run evidence",
  assignee:{name:"Dev",username:"dev"},reviewer:{name:"Rev",username:"rev"},repositories:[],reviews:[],
  messages:[{seq:1,from:"system",to:"human",body:"old outcome",at:""},{seq:2,from:"system",to:"human",body:"Outcome: FAILED after 2 turns",at:""}],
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

 const unknown=text(status({...run,runs:[turn("t3",true,[])]},1000));
 assert.match(unknown,/Non-cache-read tokens: Unavailable · Peak request context: Unavailable · Cache hit rate: Unavailable · Est\. cost: Unavailable/);
 assert.match(text(log(run)),/600 uncached · 100 cache read · 500 cache creation · 340 out[\s\S]*1,540 cumulative processed/);
 assert.match(unknown,/Budget: \$10\.0000 limit; no run reported a cost/);
 assert.doesNotMatch(text(status(undefined,1000)),/This attempt|Budget:|Execution summary/);

 assert.match(text(log(run)),/attempt 1[\s\S]*earlier failure/);

 for(const [cause,title] of [["PROVIDER_LIMIT","Provider limit reached"],["PROVIDER_ERROR","Provider unavailable"]]){
  const interrupted=text(status({...run,cause},1000));
  assert.match(interrupted,new RegExp(`<strong>${title}</strong>`));
  assert.match(interrupted,/data-interrupted/);
 }
 assert.match(text(status({...run,phase:"STOPPED",cause:"OWNER_STOP"},1000)),/data-interrupted/);

 const bound={...run,assignee:{id:"1",name:"Dev",username:"dev",harness:"CLAUDE"},reviewer:{id:"2",name:"Rev",username:"rev",harness:"CODEX"},attemptsLeft:2,repositories:[{id:"r1",name:"api",path:"/api",assigneeDir:"/work/api",files:[]}]};
 const team={1:{username:"dev",harness:"CLAUDE"},2:{username:"rev",harness:"CODEX"},3:{name:"Dev Two",username:"dev2",harness:"CODEX"}};
 const start=(run,assignee="1",profiles=team)=>text(status(run,1000,{assignee,reviewer:"2"},profiles));
 assert.match(start(bound),/Retry execution/);
 assert.doesNotMatch(start(bound),/data-continues|Continue execution/);
 assert.match(start(bound,"3"),/data-continues[^>]*>Dev Two takes over from Dev\. Continue keeps the worktrees[\s\S]*Continue execution/);
 assert.match(start(bound,"1",{...team,1:{username:"dev",harness:"CODEX"}}),/dev continues on another harness\.[\s\S]*Continue execution/);
 assert.match(start({...bound,attemptsLeft:0}),/used up its attempts\.[\s\S]*Continue execution/);
 assert.match(start({...bound,repositories:[]},"3"),/Retry execution/);
 assert.match(start({...bound,phase:"ACCEPTED"},"3"),/^(?![\s\S]*data-continues)/);

 const review=(tests,checks=[],unobserved=[])=>text(status({...run,phase:"IN_REVIEW",verification:{tests,checks,unobserved,incomplete:false}},1000));
 const failed=review("FAILED",[{command:"go test ./...",result:"FAILED",stale:false,test:true,duty:"ASSIGNEE"},{command:"go vet ./...",result:"PASSED",stale:false,test:false,duty:"ASSIGNEE"}],["npm test"]);
 assert.match(failed,/data-observed-tests="FAILED"[\s\S]*The last test run the runtime observed failed\./);
 assert.match(failed,/1 test command observed[\s\S]*go test \.\/\.\.\.<\/code> · failed · assignee/);
 assert.match(failed,/Named in the handoff but not observed: npm test/);
 assert.match(review("PASSED"),/The last test runs the runtime observed passed\./);
 assert.match(review("STALE",[{command:"go test ./...",result:"PASSED",stale:true,test:true,duty:"ASSIGNEE"}]),/passed, stale/);
 assert.match(review("MISSING"),/observed no test run/);
 assert.doesNotMatch(text(status({...run,phase:"IN_REVIEW"},1000)),/data-observed-tests/);
 assert.match(shown,/<strong>Execution failed<\/strong>/);
 assert.doesNotMatch(shown,/data-interrupted/);
}finally{await rm(dir,{recursive:true,force:true})}
console.log("execution status: ok");
