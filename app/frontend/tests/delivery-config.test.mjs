// Deterministic check of the project's delivery dependency text format.
// Run from app/frontend: node tests/delivery-config.test.mjs
// It bundles src/services/delivery-config.ts with the esbuild that Vite installs.
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"delivery-config-"));
try{
 const outfile=join(dir,"delivery-config.mjs");
 await build({entryPoints:[join(root,"src/services/delivery-config.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {parseDependencies,formatDependencies}=await import(pathToFileURL(outfile).href);
 const repos=[{id:"r-lib",name:"lib",path:"/w/lib"},{id:"r-api",name:"api",path:"/w/api"},{id:"r-web",name:"web",path:"/w/web"}];

 // A plain edge is an upstream merge gate only.
 let result=parseDependencies("lib -> api",repos);
 assert.equal(result.error,"");
 assert.deepEqual(result.dependencies,[{upstream:"r-lib",downstream:"r-api",kinds:["UPSTREAM_MERGE"],module:"",version:""}]);

 // Package gates are separate kinds and need a module and version.
 result=parseDependencies("lib -> api | PACKAGE_PUBLISHED,VERSION_AVAILABLE | example.com/lib@v1.2.3\n\napi -> web",repos);
 assert.equal(result.error,"");
 assert.deepEqual(result.dependencies[0].kinds,["UPSTREAM_MERGE","PACKAGE_PUBLISHED","VERSION_AVAILABLE"]);
 assert.equal(result.dependencies[0].module,"example.com/lib");
 assert.equal(result.dependencies[0].version,"v1.2.3");
 assert.equal(result.dependencies.length,2);

 // The format round-trips.
 const text=formatDependencies(result.dependencies,repos);
 assert.equal(text,"lib -> api | PACKAGE_PUBLISHED,VERSION_AVAILABLE | example.com/lib@v1.2.3\napi -> web");
 assert.deepEqual(parseDependencies(text,repos).dependencies,result.dependencies);

 // Nothing is guessed: each malformed line is refused and names itself.
 for(const [input,pattern] of [
  ["lib api",/Line 1: write upstream -> downstream/],
  ["lib -> ghost",/no linked repository is named "ghost"/],
  ["lib -> api | WISHFUL | x@v1",/unknown gate WISHFUL/],
  ["lib -> api | PACKAGE_PUBLISHED",/need module@version/],
  ["lib -> api | PACKAGE_PUBLISHED | nover@",/need module@version/],
  ["lib -> api\napi -> nope",/Line 2: no linked repository/],
  // D-05: a declaration that could never deliver is refused before saving.
  ["lib -> api\napi -> lib",/cycle through api, lib/],
  ["lib -> api\napi -> web\nweb -> lib",/cycle through api, lib, web/],
  ["lib -> lib",/Line 1: a repository cannot depend on itself/],
  ["lib -> api\nlib -> api",/Line 2: lib -> api is declared twice/],
 ]){
  const refused=parseDependencies(input,repos);
  assert.match(refused.error,pattern,input);
  assert.deepEqual(refused.dependencies,[]);
 }
 const twins=[{id:"a",name:"svc",path:"/a"},{id:"b",name:"svc",path:"/b"},{id:"c",name:"api",path:"/c"}];
 assert.match(parseDependencies("svc -> api",twins).error,/several repositories are named "svc"/);
 console.log("delivery config ok");
}finally{
 await rm(dir,{recursive:true,force:true});
}
