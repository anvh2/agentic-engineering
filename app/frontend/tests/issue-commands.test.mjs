// Deterministic check of the issue conversation monitoring commands.
// Run from app/frontend: node tests/issue-commands.test.mjs
// It bundles src/services/issue-commands.ts with the esbuild that Vite installs
// and exercises it with in-memory executions. It starts no app and no agent.
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"issue-commands-"));
try{
 const outfile=join(dir,"issue-commands.mjs");
 await build({entryPoints:[join(root,"src/services/issue-commands.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {inspectIssueCommand}=await import(pathToFileURL(outfile).href);

 const dev={id:"a1",name:"Dev",username:"dev",duty:"ASSIGNEE",harness:"CLAUDE"};
 const rev={id:"a2",name:"Rev",username:"rev",duty:"REVIEWER",harness:"CODEX"};
 const run=(runs,extra={})=>({attempt:2,phase:"IN_REVIEW",active:false,assignee:dev,reviewer:rev,runs,...extra});
 const turn=(over)=>({agentId:"a1",attempt:2,startedAt:"2026-12-06T08:00:00Z",state:"succeeded",purpose:"implement",nativeSessionId:"s-1",usage:[],
  context:{knowledgeBytes:1200,phasePromptBytes:300,roleBytes:50,indexBytes:20,selectedDocuments:2,availableDocuments:5,injectedDocuments:1,resumed:true},...over});

 // Unsupported and state-changing commands are refused. They are never turned into prompts.
 for(const body of ["/compact","/compact @dev","/model sonnet","/unknown"]){
  const result=inspectIssueCommand(run([]),body);
  assert.ok(result.problem&&/not available in Working/.test(result.problem)&&result.rows.length===0,body);
  assert.match(result.problem,/no command is sent to an agent as a prompt/);
 }

 // A participant is required, and the choices are named.
 assert.match(inspectIssueCommand(run([]),"/status").problem,/needs one participant.*@dev or @rev/);
 assert.match(inspectIssueCommand(undefined,"/status @dev").problem,/no execution yet/);
 assert.match(inspectIssueCommand(run([]),"/status @dev extra").problem,/needs one participant/);

 // Participants resolve by username and by a harness that only one participant runs.
 assert.match(inspectIssueCommand(run([]),"/status @DEV").title,/Dev · attempt 2/);
 assert.match(inspectIssueCommand(run([]),"/status @claude").title,/Dev/);
 assert.match(inspectIssueCommand(run([]),"/status @codex").title,/Rev/);
 const sameHarness={...run([]),reviewer:{...rev,harness:"CLAUDE"}};
 assert.match(inspectIssueCommand(sameHarness,"/status @claude").problem,/more than one participant.*@dev or @rev/);
 assert.match(inspectIssueCommand(run([]),"/status @ghost").problem,/No participant matches @ghost/);

 // Without a recorded turn every figure says so, instead of showing a zero.
 let result=inspectIssueCommand(run([]),"/status @dev");
 assert.ok(result.rows.filter(row=>row.source==="unavailable").length>=4);
 assert.ok(result.rows.some(row=>/no turn is recorded/.test(row.value)));
 result=inspectIssueCommand(run([]),"/usage @dev");
 const figures=result.rows.filter(row=>row.label.endsWith("tokens")||row.label==="Reported cost");
 assert.equal(figures.length,3);
 assert.ok(figures.every(row=>row.source==="unavailable"));

 // Recorded values are labelled as recorded, with coverage; the provider's own command is stated as not run.
 const usage=[{inputTokens:100,outputTokens:20,costUsd:0.5}];
 result=inspectIssueCommand(run([turn({usage}),turn({usage:[],startedAt:"2026-12-06T09:00:00Z"})]),"/usage @dev");
 assert.match(result.rows.find(row=>row.label==="Input tokens").value,/100.*1 of 2 turns/);
 assert.match(result.rows.find(row=>row.label==="Reported cost").value,/\$0\.5000.*1 of 2 turns/);
 assert.match(result.notes[0],/provider's own \/usage was not run/);
 result=inspectIssueCommand(run([turn({})]),"/context @dev");
 assert.match(result.rows.find(row=>row.label==="Context window").value,/^Unavailable — /);
 assert.equal(result.rows.find(row=>row.label==="Knowledge").value,"1,200 bytes");
 assert.equal(result.rows.find(row=>row.label==="Session").value,"Resumed");

 // Another attempt's or another participant's turns never count.
 result=inspectIssueCommand(run([turn({attempt:1,usage}),turn({agentId:"a2",usage})]),"/usage @dev");
 assert.ok(result.rows.some(row=>row.source==="unavailable"));
 assert.ok(!result.rows.some(row=>/100/.test(row.value)));

 // The Transport reason names what is missing: a turn, or only its transport.
 const transport=runs=>inspectIssueCommand(run(runs),"/status @dev").rows.find(row=>row.label==="Transport");
 assert.match(transport([]).value,/no turn is recorded/);
 assert.match(transport([turn({state:"SUCCEEDED"})]).value,/harness adapter reported none for the latest turn/);
 assert.doesNotMatch(transport([turn({state:"SUCCEEDED"})]).value,/no turn is recorded/);
 assert.match(transport([turn({state:"RUNNING"})]).value,/recorded when the running turn ends/);
 assert.deepEqual(transport([turn({transport:"PERSISTENT"})]),{label:"Transport",value:"PERSISTENT",source:"recorded"});

 // A turn in progress is flagged.
 result=inspectIssueCommand(run([turn({state:"running"})],{active:true}),"/status @dev");
 assert.ok(result.notes.some(note=>/turn is in progress/.test(note)));

 console.log("issue-commands: all checks passed");
}finally{
 await rm(dir,{recursive:true,force:true});
}
