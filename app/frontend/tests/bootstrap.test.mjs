import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"bootstrap-"));
try{
 const outfile=join(dir,"bootstrap.mjs");
 await build({entryPoints:[join(root,"src/bootstrap.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {openWithin,StartupTimeout,describeStartupFailure,renderStartup}=await import(pathToFileURL(outfile).href);

 let calls=0;
 await openWithin(async()=>{ if(++calls<3) throw new Error("desktop is not ready"); },1000,1);
 assert.equal(calls,3,"retries while the backend is not ready");

 calls=0;
 await assert.rejects(openWithin(async()=>{ calls++; throw new Error("issue execution failed; see application diagnostics"); },1000,1),/issue execution failed/);
 assert.equal(calls,1,"does not retry a real failure");

 const started=Date.now();
 await assert.rejects(openWithin(()=>new Promise(()=>{}),50,1),StartupTimeout);
 assert.ok(Date.now()-started<1000,"a call that never answers ends at the deadline");

 await assert.rejects(openWithin(async()=>{ throw new Error("desktop is not ready"); },50,5),StartupTimeout);

 assert.match(describeStartupFailure(new StartupTimeout(30000)),/did not answer within 30 seconds/);
 assert.equal(describeStartupFailure(new Error("issue execution failed; see application diagnostics")),"issue execution failed; see application diagnostics");
 assert.match(describeStartupFailure("Error: desktop is not ready"),/still not ready/);

 const dom=new JSDOM("<div id=root></div>");
 globalThis.document=dom.window.document;
 const mount=document.getElementById("root");
 renderStartup(mount,{phase:"starting"});
 assert.equal(mount.querySelector("h1").textContent,"Starting Antra…");
 assert.equal(mount.querySelector("button"),null);
 let retried=0;
 renderStartup(mount,{phase:"failed",message:"boom",retry:()=>{retried++;}});
 assert.equal(mount.querySelector("h1").textContent,"Antra could not start");
 assert.equal(mount.querySelector("p").textContent,"boom");
 assert.equal(mount.firstChild.getAttribute("role"),"alert");
 mount.querySelector("button").click();
 assert.equal(retried,1);
 console.log("bootstrap ok");
}finally{
 await rm(dir,{recursive:true,force:true});
}
