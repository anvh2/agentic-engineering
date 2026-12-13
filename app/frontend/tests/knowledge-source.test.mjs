// Which knowledge documents an agent's preview reports.
// Run from app/frontend: node tests/knowledge-source.test.mjs
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"knowledge-source-"));
try{
 const outfile=join(dir,"knowledge-source.mjs");
 await build({entryPoints:[join(root,"src/services/knowledge-source.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {knowledgeForAgent}=await import(pathToFileURL(outfile).href);
 const pack={entries:[
  {id:"dna",kind:"engineering",load:"bootstrap"},
  {id:"developer",kind:"roles",load:"bootstrap",roles:["developer"]},
  {id:"testing",kind:"standards",load:"on-demand"},
 ]};
 const ids=own=>knowledgeForAgent(pack,"developer",["testing"],[],[],own).map(e=>e.id);

 assert.deepEqual(ids(false),["dna","developer","testing"]);
 // The role has its own instructions: the pack's role document is not sent.
 assert.deepEqual(ids(true),["dna","testing"]);
}finally{await rm(dir,{recursive:true,force:true});}
console.log("knowledge-source-ok");
