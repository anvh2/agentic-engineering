import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"first-run-"));
try{
 const outfile=join(dir,"first-run.mjs");
 await build({entryPoints:[join(root,"src/services/first-run.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {setupSteps,optionalHarnesses,newAgentRoles}=await import(pathToFileURL(outfile).href);

 const fresh=setupSteps({repositoryLinked:false,knowledgeConnected:false,agentCount:0,issueCount:0});
 assert.deepEqual(fresh.map(s=>s.id),["repository","knowledge","team","issue"],"knowledge comes before the team: roles are imported from it");
 assert.ok(fresh.every(s=>!s.done));

 const oneAgent=setupSteps({repositoryLinked:true,knowledgeConnected:true,agentCount:1,issueCount:0});
 assert.equal(oneAgent.find(s=>s.id==="team").done,false,"one agent cannot start an issue: assignee and reviewer must differ");
 assert.equal(setupSteps({repositoryLinked:true,knowledgeConnected:true,agentCount:2,issueCount:1}).every(s=>s.done),true);

 assert.equal(optionalHarnesses([{name:"CLAUDE",ready:true},{name:"CODEX",ready:true}]),null,"nothing to show when both are ready");
 assert.equal(optionalHarnesses([{name:"CLAUDE",ready:false},{name:"CODEX",ready:false}]),null,"the full checklist when none is ready");
 assert.deepEqual(optionalHarnesses([{name:"CLAUDE",ready:true},{name:"CODEX",ready:false}]),["CODEX"]);

 assert.deepEqual(newAgentRoles([],[]),[],"no roles: the form shows the Connect knowledge hint");
 assert.deepEqual(newAgentRoles(["Developer"],["Developer","Reviewer"]),["Developer","Reviewer"]);
}finally{await rm(dir,{recursive:true,force:true});}
