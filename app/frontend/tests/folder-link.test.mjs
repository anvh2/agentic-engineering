import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"folder-link-"));
try{
 const outfile=join(dir,"folder-link.mjs");
 await build({entryPoints:[join(root,"src/services/folder-link.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {folderRepositories,vanished}=await import(pathToFileURL(outfile).href);
 const deps=(scan,answers=[])=>{
  const calls=[];
  return {calls,messages:[],scan:async()=>scan,confirm:async function(message,label){calls.push(label);this.messages.push(message);return answers.shift()??false},
   initialize:async path=>{calls.push("init:"+path);return {root:path,files:3,excluded:path==="/keys"?[".env","id_rsa","node_modules/"]:[]}},commit:async root=>{calls.push("commit:"+root);return "abc"}};
 };

 let d=deps({repositories:["/src/api","/src/web"],enclosing:"",skipped:["/src/locked"],truncated:false});
 let link=await folderRepositories("/src",d);
 assert.deepEqual(link.paths,["/src/api","/src/web"]);
 assert.equal(link.complete,true);
 assert.match(link.notes[0],/Skipped 1 folder .*\/src\/locked/,"a skipped folder is reported, not fatal");
 assert.deepEqual(d.calls,[],"nothing is asked when repositories were found");

 // QA-017: a linked repository with no commit (its first commit failed) is
 // offered the first commit again, naming what it leaves out.
 d=deps({repositories:["/notes"],enclosing:"",skipped:[],truncated:false,uncommitted:[{root:"/notes",files:2,excluded:[".env"]}]},[true]);
 link=await folderRepositories("/notes",d);
 assert.deepEqual(link.paths,["/notes"]);
 assert.deepEqual(d.calls,["Commit files","commit:/notes"]);
 assert.match(d.messages[0],/has no commit yet.*Record the 2 files.*\.env/s);
 d=deps({repositories:["/notes"],enclosing:"",skipped:[],truncated:false,uncommitted:[{root:"/notes",files:2,excluded:[]}]},[false]);
 link=await folderRepositories("/notes",d);
 assert.deepEqual(d.calls,["Commit files"],"declining commits nothing");
 assert.match(link.notes.at(-1),/no commit yet/);
 // A first commit that fails again leaves the other repositories linked.
 d=deps({repositories:["/src/a","/src/b"],enclosing:"",skipped:[],truncated:false,uncommitted:[{root:"/src/a",files:1,excluded:[]},{root:"/src/b",files:1,excluded:[]}]},[true,true]);
 d.commit=async root=>{d.calls.push("commit:"+root);if(root==="/src/a")throw new Error("Git has no identity");return "abc"};
 link=await folderRepositories("/src",d);
 assert.deepEqual(link.paths,["/src/a","/src/b"]);
 assert.deepEqual(d.calls,["Commit files","commit:/src/a","Commit files","commit:/src/b"],"the second repository is still offered its commit");
 assert.match(link.notes.at(-1),/first commit of \/src\/a failed: Git has no identity/);

 d=deps({repositories:["/big/a"],enclosing:"",skipped:[],truncated:true});
 link=await folderRepositories("/big",d);
 assert.deepEqual(link.paths,["/big/a"]);
 assert.equal(link.complete,false,"a truncated scan is not complete, so a rescan must not report vanished repositories");
 assert.match(link.notes[0],/too large/);

 d=deps({repositories:[],enclosing:"/src/api",skipped:[],truncated:false},[true]);
 link=await folderRepositories("/src/api/pkg",d);
 assert.deepEqual(link.paths,["/src/api"],"a subfolder links the repository around it after a yes");
 d=deps({repositories:[],enclosing:"/src/api",skipped:[],truncated:false},[false]);
 assert.deepEqual((await folderRepositories("/src/api/pkg",d)).paths,[]);

 d=deps({repositories:[],enclosing:"",skipped:[],truncated:false},[false]);
 link=await folderRepositories("/notes",d);
 assert.deepEqual(link.paths,[]);
 assert.deepEqual(d.calls,["Initialize Git"],"declining git init writes nothing");
 assert.deepEqual(link.notes,["No Git repositories found."]);

 d=deps({repositories:[],enclosing:"",skipped:[],truncated:false},[true,false]);
 link=await folderRepositories("/notes",d);
 assert.deepEqual(d.calls,["Initialize Git","init:/notes","Commit files"],"the first commit is asked separately");
 assert.deepEqual(link.paths,["/notes"]);
 assert.match(link.notes[0],/no commit yet/);

 d=deps({repositories:[],enclosing:"",skipped:[],truncated:false},[true,true]);
 link=await folderRepositories("/notes",d);
 assert.deepEqual(d.calls,["Initialize Git","init:/notes","Commit files","commit:/notes"]);
 assert.deepEqual(link.notes,[]);

 d=deps({repositories:[],enclosing:"",skipped:[],truncated:false},[true,false]);
 await folderRepositories("/keys",d);
 assert.match(d.messages[1],/Left out because they look like secrets .*: \.env, id_rsa\./,"the first-commit question names the secret-looking files it leaves out");
 assert.match(d.messages[1],/Left out as dependency or build output .*: node_modules\/\./,"generated folders are named apart from secrets");
 assert.doesNotMatch(deps({}).messages.join(""),/secrets/);

 assert.deepEqual(vanished(["/src/a","/src/b"],["/src/b","/src/c"]),["/src/a"]);
}finally{await rm(dir,{recursive:true,force:true})}
