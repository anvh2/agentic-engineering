// A role name is one namespace whatever its letter case.
// Run from app/frontend: node --test tests/roles.test.mjs
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import test from "node:test";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"roles-"));
try{
 const outfile=join(dir,"roles.mjs");
 await build({entryPoints:[join(root,"src/services/roles.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {roleNamed}=await import(pathToFileURL(outfile).href);
 const roles={Developer:"a",Reviewer:"b"};

 test("a role is found under any letter case and reports its stored spelling",()=>{
  assert.equal(roleNamed(roles,"Developer"),"Developer");
  assert.equal(roleNamed(roles,"developer"),"Developer");
  assert.equal(roleNamed(roles,"REVIEWER"),"Reviewer");
 });

 test("a new name is not taken",()=>{
  assert.equal(roleNamed(roles,"Tester"),undefined);
  assert.equal(roleNamed({},"Developer"),undefined);
 });
}finally{
 await rm(dir,{recursive:true,force:true});
}
