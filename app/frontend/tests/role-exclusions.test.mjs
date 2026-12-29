import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"role-exclusions-"));
try{
 const outfile=join(dir,"role-exclusions.mjs");
 await build({entryPoints:[join(root,"src/services/role-exclusions.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {savedExclusionsHTML}=await import(pathToFileURL(outfile).href);
 const set=(...names)=>new Set(names);
 const removeButtons=html=>[...html.matchAll(/data-exclusion-remove="([^"]*)"/g)].map(match=>match[1]);

 let html=savedExclusionsHTML("CODEX",set("comfy","ui-ux-pro-max","not-in-this-workspace"),set("comfy","ui-ux-pro-max","not-in-this-workspace"));
 assert.deepEqual(removeButtons(html),["comfy","not-in-this-workspace","ui-ux-pro-max"]);
 assert.match(html,/Saved exclusions \(3\)/);
 assert.match(html,/data-exclusion-clear >Clear all/);
 assert.match(html,/Codex cannot enforce skill exclusions/);
 assert.match(html,/still run/);
 assert.doesNotMatch(html,/refused/);
 assert.doesNotMatch(html,/unsaved/);

 html=savedExclusionsHTML("CODEX",set("comfy"),set("comfy","ui-ux-pro-max"));
 assert.deepEqual(removeButtons(html),["comfy"]);
 assert.match(html,/1 removal not saved yet/);

 html=savedExclusionsHTML("CODEX",set(),set("comfy","ui-ux-pro-max"));
 assert.deepEqual(removeButtons(html),[]);
 assert.match(html,/data-exclusion-clear disabled/);
 assert.match(html,/2 removals not saved yet/);
 assert.doesNotMatch(html,/Codex cannot enforce/);
 assert.match(html,/inherits native skill defaults/);

 html=savedExclusionsHTML("CLAUDE",set("comfy","fresh"),set("comfy"));
 assert.doesNotMatch(html,/Codex cannot enforce/);
 assert.match(html,/fresh <small>\(unsaved\)<\/small>/);
 assert.doesNotMatch(html,/comfy <small>/);

 html=savedExclusionsHTML("CLAUDE",set('x"><img src=x onerror=alert(1)>'),set());
 assert.doesNotMatch(html,/<img/);
 assert.match(html,/&lt;img/);
 console.log("role exclusions: ok");
}finally{
 await rm(dir,{recursive:true,force:true});
}
