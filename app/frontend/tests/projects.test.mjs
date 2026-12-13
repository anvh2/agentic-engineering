// Project settings: the list of repositories linked one by one.
// Run from app/frontend: node tests/projects.test.mjs
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"projects-"));
try{
 const outfile=join(dir,"projects.mjs");
 await build({entryPoints:[join(root,"src/pages/projects.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {linkedOutsideFolders}=await import(pathToFileURL(outfile).href);
 const list=ids=>ids.length?ids.join(","):"No repositories linked.";

 assert.equal(linkedOutsideFolders([],{},list),"No repositories linked.");
 // Every repository came from a scanned folder: nothing is listed twice and
 // nothing claims that the project has none.
 assert.equal(linkedOutsideFolders(["a","b"],{"/work":["a","b"]},list),"");
 assert.equal(linkedOutsideFolders(["a","c"],{"/work":["a"]},list),"c");
 assert.equal(linkedOutsideFolders([],{"/empty":[]},list),"No repositories linked.");
}finally{await rm(dir,{recursive:true,force:true});}
